package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/platform/observability"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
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
	run := researchflowbootstrap.RunSnapshot{
		RunRef: "run_test", SchemaVersion: "1.0.0", Status: researchflowbootstrap.RunStatusCreated, Version: 1,
		SystemAsOf: now, DeadlineAt: now.Add(30 * time.Minute), TemplateRef: "news.search",
		TemplateVersion: "1.0.0", TemplateFingerprint: strings.Repeat("a", 64),
		InputSnapshotRefs: []string{}, CorrelationID: "cor_test", CreatedAt: now,
	}
	stage := researchflowbootstrap.StageSnapshot{
		StageRef: "stage_test", RunRef: run.RunRef, StageCode: "news.search", Status: researchflowbootstrap.StageStatusPending,
		Version: 1, Required: true, DependencyStageRefs: []string{}, RetryPolicyRef: "retry.news-search.v1",
		DiagnosticRefs: []string{}, ReasonCodes: []string{}, CreatedAt: now,
	}

	response := httptest.NewRecorder()
	(&researchflowHTTPHandler{}).writeAggregate(response, http.StatusOK, researchflowbootstrap.RunReadModel{
		Run: run, Stages: []researchflowbootstrap.StageSnapshot{stage},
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

func TestResearchflowHTTPGenericFailureLogsRequestContextAndInternalError(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	previousLogger := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", nil)
	request = request.WithContext(observability.WithRequestID(request.Context(), "req_researchflow_test"))
	response := httptest.NewRecorder()

	(&researchflowHTTPHandler{}).writeError(response, request, errors.New("database transaction failed"))

	if response.Code != http.StatusInternalServerError ||
		!strings.Contains(response.Body.String(), "server.researchflow_request_failed") {
		t.Fatalf("generic error response changed: status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{
		"Researchflow HTTP 请求失败",
		"req_researchflow_test",
		"POST",
		"/api/v1/researchflow/runs",
		"database transaction failed",
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("structured error log is missing %q: %s", expected, logs.String())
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
		{name: "run not found", err: researchflowbootstrap.ErrRunNotFound, wantStatus: http.StatusNotFound, wantCode: "researchflow.run_not_found"},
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

type researchflowHTTPCreateRunStub struct {
	result  researchflowbootstrap.CreateRunResult
	err     error
	calls   int
	command researchflowbootstrap.CreateRunCommand
	order   *[]string
}

func (s *researchflowHTTPCreateRunStub) CreateRun(_ context.Context, command researchflowbootstrap.CreateRunCommand) (researchflowbootstrap.CreateRunResult, error) {
	s.calls++
	if s.order != nil {
		*s.order = append(*s.order, "create")
	}
	s.command = command
	return s.result, s.err
}

type researchflowHTTPGetRunStub struct {
	result researchflowbootstrap.CreateRunResult
	err    error
	calls  int
	runRef string
}

func (s *researchflowHTTPGetRunStub) GetRun(_ context.Context, runRef string) (researchflowbootstrap.CreateRunResult, error) {
	s.calls++
	s.runRef = runRef
	return s.result, s.err
}

type researchflowHTTPCancelRunStub struct {
	result researchflowbootstrap.CancelRunResult
	err    error
	calls  int
	runRef string
}

func (s *researchflowHTTPCancelRunStub) CancelRun(_ context.Context, runRef string) (researchflowbootstrap.CancelRunResult, error) {
	s.calls++
	s.runRef = runRef
	return s.result, s.err
}

func newResearchflowHTTPRouteTestHandler(t *testing.T) (http.Handler, *http.Cookie, *researchflowHTTPCreateRunStub, *researchflowHTTPGetRunStub, *researchflowHTTPCancelRunStub) {
	t.Helper()
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	now := time.Date(2026, time.December, 2, 7, 0, 0, 0, time.UTC)
	run := func(ref, status string) researchflowbootstrap.RunSnapshot {
		return researchflowbootstrap.RunSnapshot{
			SchemaVersion: "1.0.0", RunRef: ref, Status: status, Version: 1,
			SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily",
			TemplateVersion: "1.0.0", TemplateFingerprint: strings.Repeat("a", 64),
			InputSnapshotRefs: []string{}, CorrelationID: "corr_http", CreatedAt: now,
		}
	}
	create := &researchflowHTTPCreateRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: run("run_created", researchflowbootstrap.RunStatusCreated), Stages: []researchflowbootstrap.StageSnapshot{},
	}}
	get := &researchflowHTTPGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: run("run_get", researchflowbootstrap.RunStatusRunning), Stages: []researchflowbootstrap.StageSnapshot{},
	}}
	cancel := &researchflowHTTPCancelRunStub{result: researchflowbootstrap.CancelRunResult{
		Run: run("run_cancel", researchflowbootstrap.RunStatusCancelling), Stages: []researchflowbootstrap.StageSnapshot{},
		Started: true,
	}}
	owner := &ownerSessionComposition{
		authenticator: fakeSessionRequestAuthenticator{cookie: cookie},
		cookie:        platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{
			createRun: create, getRun: get, cancelRun: cancel,
		},
	}
	handler, err := newResearchflowHTTPHandler(owner)
	if err != nil {
		t.Fatalf("newResearchflowHTTPHandler: %v", err)
	}
	return handler, cookie, create, get, cancel
}

func addResearchflowOwnerCookie(request *http.Request, cookie *http.Cookie) {
	request.AddCookie(cookie)
}

func assertResearchflowRunResponse(t *testing.T, response *httptest.ResponseRecorder, wantRunRef string) {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("response headers do not preserve the HTTP contract: %#v", response.Header())
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	run, ok := payload["run"].(map[string]any)
	if !ok || run["run_ref"] != wantRunRef {
		t.Fatalf("run_ref = %#v, want %q; payload=%#v", run["run_ref"], wantRunRef, payload)
	}
	stages, ok := payload["stages"].([]any)
	if !ok || len(stages) != 0 {
		t.Fatalf("empty Stage collection must remain an array: %#v", payload["stages"])
	}
	if value, exists := run["result_summary_ref"]; !exists || value != nil {
		t.Fatalf("result_summary_ref must remain explicit null: %#v", run["result_summary_ref"])
	}
	if value, exists := payload["result_summary"]; !exists || value != nil {
		t.Fatalf("result_summary must remain explicit null: %#v", payload["result_summary"])
	}
}

func TestResearchflowHTTPRoutesExecuteApplicationUseCases(t *testing.T) {
	handler, cookie, create, get, cancel := newResearchflowHTTPRouteTestHandler(t)

	createBody := `{"schema_version":"1.0.0","idempotency_key":"idem_http","template_ref":"daily","template_version":"1.0.0","input_snapshot_refs":[],"parameters":{}}`
	createRequest := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(createBody))
	createRequest.Header.Set("Content-Type", "application/json")
	addResearchflowOwnerCookie(createRequest, cookie)
	createResponse := httptest.NewRecorder()
	handler.ServeHTTP(createResponse, createRequest)
	assertResearchflowRunResponse(t, createResponse, "run_created")
	if create.calls != 1 || create.command.IdempotencyKey != "idem_http" ||
		create.command.TemplateRef != "daily" || create.command.InputSnapshotRefs == nil ||
		len(create.command.InputSnapshotRefs) != 0 || string(create.command.Parameters) != "{}" {
		t.Fatalf("CreateRun Application command was not preserved: calls=%d command=%+v", create.calls, create.command)
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_get", nil)
	addResearchflowOwnerCookie(getRequest, cookie)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	assertResearchflowRunResponse(t, getResponse, "run_get")
	if get.calls != 1 || get.runRef != "run_get" {
		t.Fatalf("GetRun use case input mismatch: calls=%d run_ref=%q", get.calls, get.runRef)
	}

	cancelRequest := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs/run_cancel/cancel", nil)
	addResearchflowOwnerCookie(cancelRequest, cookie)
	cancelResponse := httptest.NewRecorder()
	handler.ServeHTTP(cancelResponse, cancelRequest)
	assertResearchflowRunResponse(t, cancelResponse, "run_cancel")
	if cancel.calls != 1 || cancel.runRef != "run_cancel" {
		t.Fatalf("CancelRun use case input mismatch: calls=%d run_ref=%q", cancel.calls, cancel.runRef)
	}
}

func TestResearchflowCreateRouteRejectsInvalidJSONRequests(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
	}{
		{name: "missing content type", body: `{"schema_version":"1.0.0"}`},
		{name: "unknown field", contentType: "application/json", body: `{"schema_version":"1.0.0","unknown":true}`},
		{name: "invalid JSON", contentType: "application/json", body: `{"schema_version":`},
		{name: "multiple JSON values", contentType: "application/json", body: `{"schema_version":"1.0.0"} {"schema_version":"1.0.0"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, cookie, create, _, _ := newResearchflowHTTPRouteTestHandler(t)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(test.body))
			if test.contentType != "" {
				request.Header.Set("Content-Type", test.contentType)
			}
			addResearchflowOwnerCookie(request, cookie)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "server.invalid_researchflow_create_request") {
				t.Fatalf("invalid request mapping mismatch: status=%d body=%s", response.Code, response.Body.String())
			}
			if create.calls != 0 {
				t.Fatalf("invalid request reached CreateRun use case %d times", create.calls)
			}
		})
	}
}

func TestResearchflowHTTPRoutesMapApplicationErrors(t *testing.T) {
	handler, cookie, _, get, cancel := newResearchflowHTTPRouteTestHandler(t)
	get.err = researchflowbootstrap.ErrRunAccessDenied
	getRequest := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_denied", nil)
	addResearchflowOwnerCookie(getRequest, cookie)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusForbidden || !strings.Contains(getResponse.Body.String(), "researchflow.run_access_denied") {
		t.Fatalf("GetRun error mapping mismatch: status=%d body=%s", getResponse.Code, getResponse.Body.String())
	}

	cancel.err = researchflowbootstrap.ErrRunNotFound
	cancelRequest := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs/run_missing/cancel", nil)
	addResearchflowOwnerCookie(cancelRequest, cookie)
	cancelResponse := httptest.NewRecorder()
	handler.ServeHTTP(cancelResponse, cancelRequest)
	if cancelResponse.Code != http.StatusNotFound || !strings.Contains(cancelResponse.Body.String(), "researchflow.run_not_found") {
		t.Fatalf("CancelRun error mapping mismatch: status=%d body=%s", cancelResponse.Code, cancelResponse.Body.String())
	}
}

func TestResearchflowHTTPRouteRejectsBearerAuthentication(t *testing.T) {
	handler, cookie, _, _, _ := newResearchflowHTTPRouteTestHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_1", nil)
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 43))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "server.session_unauthenticated") {
		t.Fatalf("Bearer authentication was not rejected by the route middleware: status=%d body=%s", response.Code, response.Body.String())
	}

	ambiguous := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run_1", nil)
	ambiguous.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 43))
	addResearchflowOwnerCookie(ambiguous, cookie)
	ambiguousResponse := httptest.NewRecorder()
	handler.ServeHTTP(ambiguousResponse, ambiguous)
	if ambiguousResponse.Code != http.StatusBadRequest || !strings.Contains(ambiguousResponse.Body.String(), "server.ambiguous_authentication") {
		t.Fatalf("ambiguous authentication was not rejected: status=%d body=%s", ambiguousResponse.Code, ambiguousResponse.Body.String())
	}
}

func TestResearchflowCancelRouteRejectsRequestBody(t *testing.T) {
	handler, cookie, _, _, cancel := newResearchflowHTTPRouteTestHandler(t)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/researchflow/runs/run_cancel/cancel",
		strings.NewReader(`{"reason":"user_cancelled"}`),
	)
	addResearchflowOwnerCookie(request, cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "server.invalid_researchflow_cancel_request") {
		t.Fatalf("CancelRun body rejection mismatch: status=%d body=%s", response.Code, response.Body.String())
	}
	if cancel.calls != 0 {
		t.Fatalf("CancelRun use case must not run when a request body is supplied; calls=%d", cancel.calls)
	}
}

type researchflowHTTPRunInputPreparerStub struct {
	calls int
	order *[]string
	err   error
}

func (s *researchflowHTTPRunInputPreparerStub) PrepareRunInputs(_ context.Context, _ json.RawMessage) error {
	s.calls++
	if s.order != nil {
		*s.order = append(*s.order, "prepare")
	}
	return s.err
}

func TestResearchflowCreatePreparesRiskFactsBeforeCreateRun(t *testing.T) {
	order := []string{}
	create := &researchflowHTTPCreateRunStub{order: &order}
	preparer := &researchflowHTTPRunInputPreparerStub{order: &order}
	handler := &researchflowHTTPHandler{
		composition: &researchflowOwnerComposition{
			createRun: create, prepareRunInputs: preparer,
		},
	}
	body := `{"schema_version":"1.1.0","idempotency_key":"idem_preflight","template_ref":"quant.research","template_version":"1.0.0","input_snapshot_refs":[],"parameters":{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.create(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("CreateRun status = %d, body=%s", response.Code, response.Body.String())
	}
	if preparer.calls != 1 || create.calls != 1 {
		t.Fatalf("preparer/create calls = %d/%d, want 1/1", preparer.calls, create.calls)
	}
	if strings.Join(order, ",") != "prepare,create" {
		t.Fatalf("CreateRun order = %v, want prepare before create", order)
	}
}

func TestResearchflowCreateContinuesWhenRiskFactPreparationFails(t *testing.T) {
	order := []string{}
	create := &researchflowHTTPCreateRunStub{order: &order}
	preparer := &researchflowHTTPRunInputPreparerStub{
		order: &order, err: errors.New("Data Provider unavailable"),
	}
	handler := &researchflowHTTPHandler{
		composition: &researchflowOwnerComposition{
			createRun: create, prepareRunInputs: preparer,
		},
	}
	body := `{"schema_version":"1.1.0","idempotency_key":"idem_preflight_failure","template_ref":"quant.research","template_version":"1.0.0","input_snapshot_refs":[],"parameters":{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.create(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("ordinary preparation failure must not block Run creation: status=%d body=%s", response.Code, response.Body.String())
	}
	if preparer.calls != 1 || create.calls != 1 {
		t.Fatalf("preparer/create calls = %d/%d, want 1/1", preparer.calls, create.calls)
	}
	if strings.Join(order, ",") != "prepare,create" {
		t.Fatalf("Run creation order = %v, want preparation before create", order)
	}
}

func TestResearchflowCreateContinuesWhenProviderPreparationDeadlineIsLocal(t *testing.T) {
	order := []string{}
	create := &researchflowHTTPCreateRunStub{order: &order}
	preparer := &researchflowHTTPRunInputPreparerStub{
		order: &order, err: context.DeadlineExceeded,
	}
	handler := &researchflowHTTPHandler{
		composition: &researchflowOwnerComposition{
			createRun: create, prepareRunInputs: preparer,
		},
	}
	body := `{"schema_version":"1.1.0","idempotency_key":"idem_preflight_provider_timeout","template_ref":"quant.research","template_version":"1.0.0","input_snapshot_refs":[],"parameters":{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.create(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("provider-local deadline must not block Run creation: status=%d body=%s", response.Code, response.Body.String())
	}
	if preparer.calls != 1 || create.calls != 1 {
		t.Fatalf("preparer/create calls = %d/%d, want 1/1", preparer.calls, create.calls)
	}
}

func TestResearchflowCreateStopsWhenRunContextIsCancelled(t *testing.T) {
	order := []string{}
	create := &researchflowHTTPCreateRunStub{order: &order}
	preparer := &researchflowHTTPRunInputPreparerStub{
		order: &order, err: context.Canceled,
	}
	handler := &researchflowHTTPHandler{
		composition: &researchflowOwnerComposition{
			createRun: create, prepareRunInputs: preparer,
		},
	}
	body := `{"schema_version":"1.1.0","idempotency_key":"idem_preflight_cancelled","template_ref":"quant.research","template_version":"1.0.0","input_snapshot_refs":[],"parameters":{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}}`
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/researchflow/runs", strings.NewReader(body)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.create(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("cancelled Run context status = %d, want %d; body=%s", response.Code, http.StatusInternalServerError, response.Body.String())
	}
	if preparer.calls != 1 || create.calls != 0 {
		t.Fatalf("preparer/create calls = %d/%d, want 1/0", preparer.calls, create.calls)
	}
}

type researchflowHTTPStageOutputReadStub struct {
	record    researchflowStageOutputReadRecord
	err       error
	calls     int
	runRef    string
	stageCode string
}

func (stub *researchflowHTTPStageOutputReadStub) ReadStageOutput(
	_ context.Context, runRef, stageCode string,
) (researchflowStageOutputReadRecord, error) {
	stub.calls++
	stub.runRef = runRef
	stub.stageCode = stageCode
	return stub.record, stub.err
}

// 验证 HTTP 只投影已登记 Stage 的持久化 Payload，并禁止浏览器缓存历史结果。
func TestResearchflowGetStageOutputReturnsPersistedStrategyPayload(t *testing.T) {
	payload := json.RawMessage(`{"run_ref":"run_strategy","strategy_ref":"strategy_1","strategy_version":2,"security_id":"600000.SH","trade_date":"2026-12-22","system_as_of":"2026-12-22T08:00:00Z","status":"matched","rule_results":[]}`)
	reader := &researchflowHTTPStageOutputReadStub{record: researchflowStageOutputReadRecord{
		RunRef: "run_strategy", StageCode: "quant.strategy.evaluate",
		OutputType: "quant.strategy_evaluation", SchemaVersion: "2.0.0", Payload: payload,
	}}
	handler := &researchflowHTTPHandler{stageOutputRead: reader}
	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/researchflow/runs/run_strategy/stages/quant.strategy.evaluate/output", nil)
	request.SetPathValue("run_ref", "run_strategy")
	request.SetPathValue("stage_code", "quant.strategy.evaluate")
	response := httptest.NewRecorder()

	handler.getStageOutput(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("Stage Output read status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("Stage Output response security headers = %v", response.Header())
	}
	var result researchflowStageOutputResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode Stage Output response: %v", err)
	}
	if reader.calls != 1 || reader.runRef != "run_strategy" || reader.stageCode != "quant.strategy.evaluate" {
		t.Fatalf("Stage Output reader request = %+v", reader)
	}
	if result.SchemaVersion != "1.1.0" || result.RunRef != "run_strategy" ||
		result.StageCode != "quant.strategy.evaluate" || result.OutputType != "quant.strategy_evaluation" ||
		result.OutputSchemaVersion != "2.0.0" || string(result.Payload) != string(payload) {
		t.Fatalf("Stage Output HTTP projection = %+v", result)
	}
}
