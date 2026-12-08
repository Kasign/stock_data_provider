package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

type researchflowReportReadStub struct {
	record  researchflowbootstrap.RunResultRecord
	err     error
	calls   int
	runRefs []string
}

func (s *researchflowReportReadStub) GetRunResult(_ context.Context, runRef string) (researchflowbootstrap.RunResultRecord, error) {
	s.calls++
	s.runRefs = append(s.runRefs, runRef)
	return s.record, s.err
}

func newReportRouteTestHandler(t *testing.T, stub *researchflowReportReadStub) (http.Handler, *http.Cookie) {
	t.Helper()
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	now := time.Date(2026, time.December, 5, 6, 0, 0, 0, time.UTC)
	run := func(ref, status string) researchflowbootstrap.RunSnapshot {
		return researchflowbootstrap.RunSnapshot{
			SchemaVersion: "1.0.0", RunRef: ref, Status: status, Version: 1,
			SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "report.research",
			TemplateVersion: "2.0.0", TemplateFingerprint: strings.Repeat("a", 64),
			InputSnapshotRefs: []string{}, CorrelationID: "corr_report", CreatedAt: now,
		}
	}
	owner := &ownerSessionComposition{
		authenticator: fakeSessionRequestAuthenticator{cookie: cookie},
		cookie:        platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{
			createRun: &researchflowHTTPCreateRunStub{result: researchflowbootstrap.CreateRunResult{
				Run: run("run_created", researchflowbootstrap.RunStatusCreated), Stages: []researchflowbootstrap.StageSnapshot{},
			}},
			getRun: &researchflowHTTPGetRunStub{result: researchflowbootstrap.CreateRunResult{
				Run: run("run_get", researchflowbootstrap.RunStatusRunning), Stages: []researchflowbootstrap.StageSnapshot{},
			}},
			cancelRun: &researchflowHTTPCancelRunStub{result: researchflowbootstrap.CancelRunResult{
				Run: run("run_cancel", researchflowbootstrap.RunStatusCancelling), Stages: []researchflowbootstrap.StageSnapshot{},
			}},
			getRunResult: stub,
		},
	}
	handler, err := newResearchflowHTTPHandler(owner)
	if err != nil {
		t.Fatalf("newResearchflowHTTPHandler: %v", err)
	}
	return handler, cookie
}

func TestResearchflowReportRouteReturnsPersistedReportVerbatim(t *testing.T) {
	payload := json.RawMessage(`{"schema_version":"2.0.0","run_ref":"run_report",` +
		`"system_as_of":"2026-12-05T06:00:00Z","conclusion":{"text":"x"},"explanation_status":"unconfigured"}`)
	stub := &researchflowReportReadStub{record: researchflowbootstrap.RunResultRecord{
		ResultRef: "run_result_01", RunRef: "run_report", SchemaVersion: "2.0.0", Payload: payload,
	}}
	handler, cookie := newReportRouteTestHandler(t, stub)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_report/result", nil)
	addResearchflowOwnerCookie(request, cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if stub.calls != 1 || stub.runRefs[0] != "run_report" {
		t.Fatalf("report use case calls = %d refs = %v", stub.calls, stub.runRefs)
	}
	var body struct {
		SchemaVersion       string          `json:"schema_version"`
		RunRef              string          `json:"run_ref"`
		ResultRef           string          `json:"result_ref"`
		ResultSchemaVersion string          `json:"result_schema_version"`
		Report              json.RawMessage `json:"report"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, response.Body.String())
	}
	if body.SchemaVersion != "1.0.0" || body.RunRef != "run_report" ||
		body.ResultRef != "run_result_01" || body.ResultSchemaVersion != "2.0.0" {
		t.Fatalf("report envelope identity = %+v", body)
	}
	// The report body must be the persisted bytes, not a re-serialized struct.
	if string(body.Report) != string(payload) {
		t.Fatalf("report payload was reshaped:\n got: %s\nwant: %s", body.Report, payload)
	}
}

func TestResearchflowReportRouteMapsMissingReportAndDenial(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name: "no report", err: researchflowbootstrap.ErrRunResultNotFound,
			wantStatus: http.StatusNotFound, wantCode: "researchflow.run_result_not_found",
		},
		{
			name: "access denied", err: researchflowbootstrap.ErrRunAccessDenied,
			wantStatus: http.StatusForbidden, wantCode: "researchflow.run_access_denied",
		},
		{
			name: "unauthenticated", err: researchflowbootstrap.ErrUnauthenticated,
			wantStatus: http.StatusUnauthorized, wantCode: "server.session_unauthenticated",
		},
		{
			name: "wrapped not found", err: errors.Join(errors.New("context"), researchflowbootstrap.ErrRunResultNotFound),
			wantStatus: http.StatusNotFound, wantCode: "researchflow.run_result_not_found",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stub := &researchflowReportReadStub{err: test.err}
			handler, cookie := newReportRouteTestHandler(t, stub)
			request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_missing/result", nil)
			addResearchflowOwnerCookie(request, cookie)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantCode) {
				t.Fatalf("mapping = %d %s, want %d %s", response.Code, response.Body.String(), test.wantStatus, test.wantCode)
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("report response must not be cached: %q", response.Header().Get("Cache-Control"))
			}
		})
	}
}

func TestResearchflowReportRouteRejectsBearerCredentials(t *testing.T) {
	stub := &researchflowReportReadStub{record: researchflowbootstrap.RunResultRecord{
		ResultRef: "run_result_01", RunRef: "run_report", SchemaVersion: "2.0.0",
		Payload: json.RawMessage(`{"schema_version":"2.0.0","run_ref":"run_report"}`),
	}}
	handler, _ := newReportRouteTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_report/result", nil)
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 43))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || stub.calls != 0 {
		t.Fatalf("Bearer-authenticated report read = %d, calls = %d", response.Code, stub.calls)
	}
}
