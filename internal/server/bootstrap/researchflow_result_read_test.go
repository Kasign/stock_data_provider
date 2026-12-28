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

	factorpkg "example.com/stock-analysis-flow/internal/quant/factor"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

func resultReadFactorPayload(t *testing.T) quantresult.FactorPayload {
	t.Helper()
	systemAsOf, err := time.Parse(time.RFC3339, "2026-11-20T08:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	metric, err := factorpkg.NewDecimalQuantMetric(factorpkg.DecimalResult{
		Code: "ma20_distance", Value: "0.1234", Status: factorpkg.StatusAvailable, SampleCount: 20,
	}, systemAsOf, factorpkg.QualityValid, "1.0.0")
	if err != nil {
		t.Fatalf("build factor metric: %v", err)
	}
	payload, err := quantresult.NewFactorPayload(metric)
	if err != nil {
		t.Fatalf("build factor payload: %v", err)
	}
	return payload
}

func resultReadEnvelope(resultType string, payload quantresult.Payload) quantresult.Envelope {
	resultStatus := "completed"
	if resultType == "risk" {
		// 真实 CreateRiskService 把决策 reject 映射为 Manifest result_status=rejected。
		resultStatus = "rejected"
	}
	return quantresult.Envelope{
		SchemaVersion:        "1.0.0",
		ResultID:             "quant_result:sha256:" + strings.Repeat("a", 64),
		ResultType:           resultType,
		Scope:                "security",
		SecurityID:           "000001.SZ",
		SystemAsOf:           "2026-11-20T08:00:00Z",
		Period:               "20d",
		QualityStatus:        "valid",
		ResultStatus:         resultStatus,
		AuthorizationRef:     "quant_auth:sha256:" + strings.Repeat("b", 64),
		PayloadSchemaVersion: "1.0.0",
		Payload:              payload,
	}
}

func TestProjectQuantResultForReadExcludesRiskDecisionPayload(t *testing.T) {
	envelope := resultReadEnvelope("risk", nil)
	item, err := projectQuantResultForRead(envelope)
	if err != nil {
		t.Fatalf("project risk result: %v", err)
	}
	if len(item.Payload) != 0 {
		t.Fatalf("risk result must not expose RiskDecision payload, got %s", item.Payload)
	}
	if item.ResultID != envelope.ResultID || item.AuthorizationRef != envelope.AuthorizationRef {
		t.Fatalf("metadata projection = %+v", item)
	}
	var raw map[string]any
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["reasons"]; exists {
		t.Fatal("risk projection leaked reasons")
	}
	if _, exists := raw["input_refs"]; exists {
		t.Fatal("risk projection leaked input_refs")
	}
}

func TestProjectQuantResultForReadIncludesAuthorizedFactorPayload(t *testing.T) {
	envelope := resultReadEnvelope("factor", resultReadFactorPayload(t))
	item, err := projectQuantResultForRead(envelope)
	if err != nil {
		t.Fatalf("project factor result: %v", err)
	}
	if len(item.Payload) == 0 {
		t.Fatal("factor payload must be projected")
	}
	var decoded map[string]any
	if err := json.Unmarshal(item.Payload, &decoded); err != nil {
		t.Fatalf("factor payload is not valid JSON: %v", err)
	}
	if decoded["metric_code"] != "ma20_distance" {
		t.Fatalf("factor payload = %s", item.Payload)
	}
}

func TestProjectQuantResultForReadIncludesFactorResearchResultTypes(t *testing.T) {
	for _, resultType := range []string{"factor_research", "factor_research_series"} {
		t.Run(resultType, func(t *testing.T) {
			item, err := projectQuantResultForRead(resultReadEnvelope(resultType, nil))
			if err != nil {
				t.Fatalf("project %s result: %v", resultType, err)
			}
			if item.ResultType != resultType || item.ResultID == "" {
				t.Fatalf("projected item = %+v", item)
			}
		})
	}
}

func TestProjectQuantResultForReadRejectsUnsupportedType(t *testing.T) {
	if _, err := projectQuantResultForRead(resultReadEnvelope("unknown_type", nil)); !errors.Is(err, errResearchflowResultTypeNotExposed) {
		t.Fatalf("error = %v, want Server result type exposure error", err)
	}
}

type resultReadForRunUseCaseStub struct {
	envelopes []quantresult.Envelope
	err       error
	calls     int
	runRef    string
}

func (stub *resultReadForRunUseCaseStub) Execute(_ context.Context, runRef string) ([]quantresult.Envelope, error) {
	stub.calls++
	stub.runRef = runRef
	return append([]quantresult.Envelope(nil), stub.envelopes...), stub.err
}

type resultReadRunPortStub struct {
	result researchflowbootstrap.CreateRunResult
	err    error
	calls  int
	runRef string
}

func (stub *resultReadRunPortStub) GetRun(_ context.Context, runRef string) (researchflowbootstrap.CreateRunResult, error) {
	stub.calls++
	stub.runRef = runRef
	return stub.result, stub.err
}

func TestResultReadServiceRejectsMissingDependencies(t *testing.T) {
	if _, err := (*researchflowRunResultReadService)(nil).ReadRunResults(context.Background(), "run-1"); !errors.Is(err, errResearchflowResultReadUnavailable) {
		t.Fatalf("nil service error = %v, want Server result read unavailable", err)
	}
	if _, err := (&researchflowRunResultReadService{}).ReadRunResults(context.Background(), "run-1"); !errors.Is(err, errResearchflowResultReadUnavailable) {
		t.Fatalf("unconfigured service error = %v, want Server result read unavailable", err)
	}
}

func TestResultReadServiceAuthorizesBeforeReading(t *testing.T) {
	ctx := context.Background()
	runRef := quantAssociationTestRunRef
	errDenied := errors.New("run access denied")

	t.Run("authorization failure never reaches result reader", func(t *testing.T) {
		runs := &resultReadRunPortStub{err: errDenied}
		reads := &resultReadForRunUseCaseStub{}
		service := &researchflowRunResultReadService{
			runs: runs,
			reader: &researchflowComposition{
				quantResultsForRun: reads,
			},
		}
		if _, err := service.ReadRunResults(ctx, runRef); !errors.Is(err, errDenied) {
			t.Fatalf("error = %v, want %v", err, errDenied)
		}
		if reads.calls != 0 {
			t.Fatalf("result reader was called %d times after authorization failure", reads.calls)
		}
	})

	t.Run("Owner-authorized Run is checked before Quant reads persisted Stage associations", func(t *testing.T) {
		runs := &resultReadRunPortStub{
			result: researchflowbootstrap.CreateRunResult{
				Run: researchflowbootstrap.RunSnapshot{RunRef: runRef},
				Stages: []researchflowbootstrap.StageSnapshot{{
					StageRef: "stage_1", RunRef: runRef, StageCode: "quant.sma20",
					Status: researchflowbootstrap.StageStatusSucceeded,
				}},
			},
		}
		reads := &resultReadForRunUseCaseStub{
			envelopes: []quantresult.Envelope{resultReadEnvelope("indicator", nil)},
		}
		service := &researchflowRunResultReadService{
			runs:   runs,
			reader: &researchflowComposition{quantResultsForRun: reads},
		}
		envelopes, err := service.ReadRunResults(ctx, runRef)
		if err != nil {
			t.Fatalf("ReadRunResults: %v", err)
		}
		if len(envelopes) != 1 || reads.calls != 1 || reads.runRef != runRef ||
			runs.calls != 1 || runs.runRef != runRef {
			t.Fatalf("Owner authorization or Quant persisted association read was not performed: runs=%+v reads=%+v envelopes=%+v", runs, reads, envelopes)
		}
	})

	t.Run("run ref mismatch is integrity failure", func(t *testing.T) {
		runs := &resultReadRunPortStub{
			result: researchflowbootstrap.CreateRunResult{
				Run: researchflowbootstrap.RunSnapshot{RunRef: "run:other"},
			},
		}
		reads := &resultReadForRunUseCaseStub{}
		service := &researchflowRunResultReadService{
			runs: runs,
			reader: &researchflowComposition{
				quantResultsForRun: reads,
			},
		}
		if _, err := service.ReadRunResults(ctx, runRef); !errors.Is(err, researchflowbootstrap.ErrStageOutputIntegrity) {
			t.Fatalf("error = %v, want ErrStageOutputIntegrity", err)
		}
		if reads.calls != 0 {
			t.Fatalf("result reader was called %d times after run ref mismatch", reads.calls)
		}
	})
}

type resultReadHTTPPortStub struct {
	envelopes []quantresult.Envelope
	err       error
	calls     int
	runRef    string
}

func (stub *resultReadHTTPPortStub) ReadRunResults(_ context.Context, runRef string) ([]quantresult.Envelope, error) {
	stub.calls++
	stub.runRef = runRef
	return stub.envelopes, stub.err
}

func TestResultReadHTTPHandlerProjectsOnlyRestrictedFields(t *testing.T) {
	port := &resultReadHTTPPortStub{envelopes: []quantresult.Envelope{
		resultReadEnvelope("factor", resultReadFactorPayload(t)),
		resultReadEnvelope("risk", nil),
	}}
	handler := &researchflowHTTPHandler{resultRead: port}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/results", nil)
	request.SetPathValue("run_ref", "run-1")
	response := httptest.NewRecorder()
	handler.getResults(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	var body struct {
		SchemaVersion string                       `json:"schema_version"`
		RunRef        string                       `json:"run_ref"`
		ResourceKind  string                       `json:"resource_kind"`
		Results       []researchflowResultReadItem `json:"results"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.SchemaVersion != "1.1.0" || body.RunRef != "run-1" {
		t.Fatalf("response envelope = %+v", body)
	}
	if body.ResourceKind != "authorized_domain_results" {
		t.Fatalf("resource_kind = %q must not claim full report", body.ResourceKind)
	}
	if len(body.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(body.Results))
	}
	raw := response.Body.String()
	for _, forbidden := range []string{`"reasons"`, `"input_refs"`, `"attempt_no"`, `"risk_decision"`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("response leaked forbidden field %s: %s", forbidden, raw)
		}
	}
	if port.runRef != "run-1" || port.calls != 1 {
		t.Fatalf("port call = %+v", port)
	}
}

func TestResultReadHTTPHandlerDeniedAndUnavailable(t *testing.T) {
	t.Run("access denied maps to 403", func(t *testing.T) {
		handler := &researchflowHTTPHandler{
			resultRead: &resultReadHTTPPortStub{err: researchflowbootstrap.ErrRunAccessDenied},
		}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/results", nil)
		request.SetPathValue("run_ref", "run-1")
		response := httptest.NewRecorder()
		handler.getResults(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", response.Code)
		}
	})

	t.Run("unconfigured read port maps to 404", func(t *testing.T) {
		handler := &researchflowHTTPHandler{}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/results", nil)
		request.SetPathValue("run_ref", "run-1")
		response := httptest.NewRecorder()
		handler.getResults(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", response.Code)
		}
	})

	t.Run("missing result read dependencies map to 503", func(t *testing.T) {
		handler := &researchflowHTTPHandler{resultRead: &resultReadHTTPPortStub{err: errResearchflowResultReadUnavailable}}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/results", nil)
		request.SetPathValue("run_ref", "run-1")
		response := httptest.NewRecorder()
		handler.getResults(response, request)
		if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "server.researchflow_result_read_unavailable") {
			t.Fatalf("status/body = %d %s, want 503 Server result-read-unavailable", response.Code, response.Body.String())
		}
	})

	t.Run("unsupported public result type maps to Server internal error", func(t *testing.T) {
		handler := &researchflowHTTPHandler{resultRead: &resultReadHTTPPortStub{envelopes: []quantresult.Envelope{
			resultReadEnvelope("unknown_type", nil),
		}}}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/results", nil)
		request.SetPathValue("run_ref", "run-1")
		response := httptest.NewRecorder()
		handler.getResults(response, request)
		if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "server.researchflow_result_type_not_exposed") {
			t.Fatalf("status/body = %d %s, want 500 Server result-type-not-exposed", response.Code, response.Body.String())
		}
	})
}
