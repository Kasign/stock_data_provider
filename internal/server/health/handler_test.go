package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
	serverdiagnostics "example.com/stock-analysis-flow/internal/server/diagnostics"
)

type fakeReadinessChecker struct {
	report serverdiagnostics.Report
	err    error
	calls  int
}

func (f *fakeReadinessChecker) Run(context.Context) (serverdiagnostics.Report, error) {
	f.calls++
	return f.report, f.err
}

func TestRootPathAdvertisesCurrentAPIWithoutVersionPrefix(t *testing.T) {
	handler, err := NewHandler(&fakeReadinessChecker{})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode root response: %v", err)
	}
	if _, exists := body["api_version"]; exists {
		t.Fatalf("root response still exposes api_version: %v", body)
	}
	if body["researchflow"] != "/api/researchflow/runs" {
		t.Fatalf("researchflow path = %v, want /api/researchflow/runs", body["researchflow"])
	}
}

func TestHealthzDoesNotDependOnStorageReadiness(t *testing.T) {
	checker := &fakeReadinessChecker{err: errors.New("dependency unavailable")}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if checker.calls != 0 {
		t.Fatalf("readiness checker calls = %d, want 0", checker.calls)
	}
}

func TestDiagnosticsReturnsStructuredReportWhenChecksComplete(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{
		Readiness: serverdiagnostics.Readiness{Ready: false, ReasonCode: "server.readiness.required_check_unhealthy", SafeMessage: "dependency unavailable"},
	}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/diagnostics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !contains(response.Body.String(), "readiness") || !contains(response.Body.String(), "dependency unavailable") {
		t.Fatalf("structured diagnostics report missing: %s", response.Body.String())
	}
}

func TestDiagnosticsHidesRunnerErrors(t *testing.T) {
	checker := &fakeReadinessChecker{err: errors.New("sensitive database connection details")}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/diagnostics", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if contains(response.Body.String(), "sensitive") {
		t.Fatalf("diagnostics response leaked internal error: %s", response.Body.String())
	}
}

func TestReadyzReturnsServiceUnavailableWhenNotReady(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{
		Readiness: serverdiagnostics.Readiness{
			Ready: false, ReasonCode: "server.readiness.required_check_unhealthy",
			SafeMessage: "Required dependency is unavailable",
		},
	}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestReadyzHidesInternalDiagnosticsError(t *testing.T) {
	checker := &fakeReadinessChecker{err: errors.New("sensitive database connection details")}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if response.Body.String() == "" || contains(response.Body.String(), "sensitive") {
		t.Fatalf("unexpected readiness response: %s", response.Body.String())
	}
}

func TestHealthHandlerRejectsUnsupportedMethod(t *testing.T) {
	handler, err := NewHandler(&fakeReadinessChecker{})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func contains(value, fragment string) bool {
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func TestReadyzPreservesExistingResponseShapeWhenReady(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{
		Readiness: serverdiagnostics.Readiness{Ready: true, SafeMessage: "ready"},
		Diagnostics: platformdiagnostics.Report{Results: []platformdiagnostics.Result{
			{CheckID: "server.storage.mariadb", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy}},
			{CheckID: "server.storage.redis", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy}},
		}},
	}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !contains(response.Body.String(), "ready") ||
		!contains(response.Body.String(), "mariadb") ||
		!contains(response.Body.String(), "redis") {
		t.Fatalf("unexpected readiness response: %s", response.Body.String())
	}
}

func TestReadyzFailsImmediatelyWhenDraining(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{Readiness: serverdiagnostics.Readiness{Ready: true}}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	handler.MarkDraining()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if checker.calls != 0 {
		t.Fatalf("readiness checker calls = %d, want 0", checker.calls)
	}
}

func TestReadyzReportsRegisteredCheckStatuses(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{
		Readiness: serverdiagnostics.Readiness{Ready: true, SafeMessage: "ready"},
		Diagnostics: platformdiagnostics.Report{
			Results: []platformdiagnostics.Result{
				{CheckID: "server.storage.mariadb", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy}},
				{CheckID: "server.storage.redis", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy}},
				{CheckID: "module.news.ingestion", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy}},
				{CheckID: "module.notification.dispatch", Observation: platformdiagnostics.Observation{Status: platformdiagnostics.StatusDegraded}},
			},
		},
	}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	for _, id := range []string{"server.storage.mariadb", "server.storage.redis", "module.news.ingestion"} {
		if body.Dependencies[id] != "healthy" {
			t.Fatalf("dependency %q status = %q, want healthy; all=%v", id, body.Dependencies[id], body.Dependencies)
		}
	}
	if body.Dependencies["module.notification.dispatch"] != "degraded" {
		t.Fatalf("optional degraded check status = %q, want degraded; all=%v", body.Dependencies["module.notification.dispatch"], body.Dependencies)
	}
}

func TestHealthHandlerHeadRequestsKeepStatusHeadersAndExecuteReadiness(t *testing.T) {
	checker := &fakeReadinessChecker{report: serverdiagnostics.Report{
		Readiness: serverdiagnostics.Readiness{Ready: true, SafeMessage: "ready"},
	}}
	handler, err := NewHandler(checker)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	for _, path := range []string{"/healthz", "/readyz", "/diagnostics"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodHead, path, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			if response.Body.Len() != 0 {
				t.Fatalf("HEAD response body must be empty, got %q", response.Body.String())
			}
			if response.Header().Get("Content-Type") != "application/json; charset=utf-8" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("missing GET-equivalent response headers: %v", response.Header())
			}
		})
	}
	if checker.calls != 2 {
		t.Fatalf("readiness checker calls = %d, want 2 (readyz + diagnostics)", checker.calls)
	}
}

type healthFixedClock struct {
	now time.Time
}

func (c healthFixedClock) Now() time.Time { return c.now }

func TestHealthzUsesInjectedPlatformClock(t *testing.T) {
	now := time.Date(2026, 11, 17, 9, 30, 0, 0, time.UTC)
	handler, err := NewHandlerWithClock(&fakeReadinessChecker{}, healthFixedClock{now: now})
	if err != nil {
		t.Fatalf("NewHandlerWithClock() error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	var body struct {
		Time time.Time `json:"time"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if !body.Time.Equal(now) {
		t.Fatalf("health response time = %s, want %s", body.Time, now)
	}
}
