package bootstrap

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

func TestResearchflowHTTPHandlerRequiresOwnerSessionAndRejectsBearer(t *testing.T) {
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	handler := &researchflowHTTPHandler{
		authenticator: fakeSessionRequestAuthenticator{cookie: cookie},
		cookieName:    cookie.Name,
	}

	tests := []struct {
		name          string
		authorization string
		cookie        bool
		wantStatus    int
		wantSetCookie bool
	}{
		{name: "Owner Bearer is not accepted", authorization: "Bearer " + strings.Repeat("a", 43), wantStatus: http.StatusUnauthorized},
		{name: "ambiguous Bearer and Session are rejected", authorization: "Bearer " + strings.Repeat("a", 43), cookie: true, wantStatus: http.StatusBadRequest},
		{name: "Owner Session is authenticated", cookie: true, wantStatus: http.StatusOK, wantSetCookie: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1", nil)
			if test.authorization != "" {
				request.Header.Set("Authorization", test.authorization)
			}
			if test.cookie {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			_, authenticated := handler.authenticate(response, request)
			if authenticated != (test.wantStatus == http.StatusOK) {
				t.Fatalf("authenticated = %v, want status %d", authenticated, test.wantStatus)
			}
			if response.Code != 0 && response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if got := response.Header().Get("Set-Cookie") != ""; got != test.wantSetCookie {
				t.Fatalf("Set-Cookie present = %v, want %v", got, test.wantSetCookie)
			}
		})
	}
}

func TestResearchflowAggregateResponseProjectsOnlyFrozenSchemaFields(t *testing.T) {
	now := time.Date(2026, time.November, 23, 7, 0, 0, 0, time.UTC)
	run := researchflowapplication.RunSnapshot{
		RunRef: "run_test", SchemaVersion: "1.0.0", Status: researchflowapplication.RunStatusCreated, Version: 1,
		SystemAsOf: now, DeadlineAt: now.Add(30 * time.Minute), TemplateRef: "news.search",
		TemplateVersion: "1.0.0", TemplateFingerprint: strings.Repeat("a", 64),
		InputSnapshotRefs: []string{}, CorrelationID: "cor_test", CreatedAt: now,
	}
	stage := researchflowapplication.StageSnapshot{
		StageRef: "stage_test", RunRef: run.RunRef, StageCode: "news.search", Status: researchflowapplication.StageStatusPending,
		Version: 1, Required: true, DependencyStageRefs: []string{}, RetryPolicyRef: "retry.news-search.v1",
		DiagnosticRefs: []string{}, ReasonCodes: []string{}, CreatedAt: now,
	}

	response := httptest.NewRecorder()
	(&researchflowHTTPHandler{}).writeAggregate(response, http.StatusOK, researchflowapplication.RunReadModel{
		Run: run, Stages: []researchflowapplication.StageSnapshot{stage},
	})
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	runPayload, ok := payload["run"].(map[string]any)
	if !ok {
		t.Fatalf("run payload has type %T", payload["run"])
	}
	stagePayload := payload["stages"].([]any)[0].(map[string]any)
	if _, exists := runPayload["result_summary_ref"]; !exists || runPayload["result_summary_ref"] != nil {
		t.Fatal("non-terminal Run must expose a null result_summary_ref")
	}
	if payload["result_summary"] != nil {
		t.Fatal("non-terminal Run must expose a null top-level result_summary")
	}
	for _, field := range []string{"schema_version", "retry_at", "output_ref", "quality_summary_ref", "diagnostic_refs"} {
		if _, exists := stagePayload[field]; !exists {
			t.Fatalf("Stage response is missing required schema field %q", field)
		}
	}
	for _, field := range []string{"quality_status", "risk_decision", "attempt_no"} {
		if _, exists := stagePayload[field]; exists {
			t.Fatalf("Stage response leaked non-contract field %q", field)
		}
	}
}

func TestResearchflowHTTPErrorMappingPreservesStatusAndCode(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "unauthenticated", err: researchflowbootstrap.ErrUnauthenticated, wantStatus: http.StatusUnauthorized, wantCode: "server.session_unauthenticated"},
		{name: "run access denied", err: researchflowbootstrap.ErrRunAccessDenied, wantStatus: http.StatusForbidden, wantCode: "researchflow.run_access_denied"},
		{name: "invalid command", err: researchflowbootstrap.ErrInvalidCommand, wantStatus: http.StatusBadRequest, wantCode: "researchflow.invalid_run_command"},
		{name: "idempotency conflict", err: researchflowbootstrap.ErrIdempotencyConflict, wantStatus: http.StatusConflict, wantCode: "researchflow.idempotency_conflict"},
		{name: "run state conflict", err: researchflowbootstrap.ErrRunVersionConflict, wantStatus: http.StatusConflict, wantCode: "researchflow.run_state_conflict"},
		{name: "run not found", err: sql.ErrNoRows, wantStatus: http.StatusNotFound, wantCode: "researchflow.run_not_found"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1", nil)
			response := httptest.NewRecorder()
			(&researchflowHTTPHandler{}).writeError(response, request, test.err)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.wantStatus, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), test.wantCode) {
				t.Fatalf("error body does not contain code %q: %s", test.wantCode, response.Body.String())
			}
		})
	}
}
