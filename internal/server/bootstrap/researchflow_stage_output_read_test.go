package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type stageOutputGetRunStub struct {
	result researchflowbootstrap.CreateRunResult
	err    error
	calls  int
}

func (stub *stageOutputGetRunStub) GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error) {
	stub.calls++
	return stub.result, stub.err
}

type stageOutputAssociationReaderStub struct {
	resource    researchflowbootstrap.StageOutputResource
	err         error
	calls       int
	expectation researchflowbootstrap.StageOutputExpectation
	runRef      string
}

func (stub *stageOutputAssociationReaderStub) Read(
	_ context.Context, runRef string, expectation researchflowbootstrap.StageOutputExpectation,
) (researchflowbootstrap.StageOutputResource, error) {
	stub.calls++
	stub.runRef = runRef
	stub.expectation = expectation
	return stub.resource, stub.err
}

func TestResearchflowStageOutputReadAuthorizesRunAndReadsPersistedStrategyOutput(t *testing.T) {
	outputRef, qualityRef := "output_strategy", "quality_strategy"
	runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: researchflowbootstrap.RunSnapshot{RunRef: "run_strategy"},
		Stages: []researchflowbootstrap.StageSnapshot{{
			RunRef: "run_strategy", StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusDegraded, OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
		}},
	}}
	reader := &stageOutputAssociationReaderStub{resource: researchflowbootstrap.StageOutputResource{
		Ref: outputRef, RunRef: "run_strategy", StageRef: "stage_strategy",
		Content: []byte(`{"status":"not_evaluable"}`),
	}}
	entry := stageport.OutputEntry{
		StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "strategy-output.schema.json",
		QualitySummarySchemaRef: "strategy-quality.schema.json",
		PayloadValidator: func(raw json.RawMessage) error {
			if !json.Valid(raw) {
				return errors.New("invalid payload")
			}
			return nil
		},
		QualitySummaryValidator: func(raw json.RawMessage) error {
			if !json.Valid(raw) {
				return errors.New("invalid quality summary")
			}
			return nil
		},
	}
	service, err := newResearchflowRunStageOutputReadService(runs, reader, entry)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.ReadStageOutput(context.Background(), "run_strategy", "quant.strategy.evaluate")
	if err != nil {
		t.Fatalf("ReadStageOutput() error = %v", err)
	}
	if runs.calls != 1 || reader.calls != 1 || reader.runRef != "run_strategy" ||
		reader.expectation.ExpectedStageRef != "stage_strategy" ||
		reader.expectation.ExpectedOutputRef != outputRef ||
		reader.expectation.ExpectedQualitySummaryRef != qualityRef {
		t.Fatalf("Run/Stage association was not used for the read: runs=%+v reader=%+v", runs, reader)
	}
	if result.RunRef != "run_strategy" || result.StageCode != entry.StageCode ||
		result.OutputType != entry.OutputType || result.SchemaVersion != entry.SchemaVersion ||
		string(result.Payload) != `{"status":"not_evaluable"}` {
		t.Fatalf("Stage Output projection = %+v", result)
	}
}

func TestResearchflowStageOutputReadVerifiesPersistedPayloadAfterAssociationRead(t *testing.T) {
	outputRef, qualityRef := "output_backtest", "quality_backtest"
	runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: researchflowbootstrap.RunSnapshot{RunRef: "run_backtest"},
		Stages: []researchflowbootstrap.StageSnapshot{{
			RunRef: "run_backtest", StageRef: "stage_backtest", StageCode: "quant.backtest",
			Status: researchflowbootstrap.StageStatusSucceeded, OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
		}},
	}}
	raw := []byte(`{"snapshot_ref":"data_snapshot:sha256:test"}`)
	reader := &stageOutputAssociationReaderStub{resource: researchflowbootstrap.StageOutputResource{
		Ref: outputRef, RunRef: "run_backtest", StageRef: "stage_backtest", Content: raw,
	}}
	verified := false
	service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
		StageCode: "quant.backtest", OutputType: "quant.daily_backtest",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	service.(*researchflowRunStageOutputReadService).verifyPayload = func(_ context.Context, got json.RawMessage) error {
		verified = string(got) == string(raw)
		if !verified {
			return errors.New("unexpected payload")
		}
		return nil
	}
	if _, err := service.ReadStageOutput(context.Background(), "run_backtest", "quant.backtest"); err != nil {
		t.Fatalf("ReadStageOutput() error = %v", err)
	}
	if !verified || runs.calls != 1 || reader.calls != 1 {
		t.Fatalf("payload verification did not run after authorized read: verified=%v runs=%d reader=%d", verified, runs.calls, reader.calls)
	}
}

func TestResearchflowStageOutputReadRejectsPersistedPayloadVerificationFailure(t *testing.T) {
	outputRef, qualityRef := "output_backtest", "quality_backtest"
	runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: researchflowbootstrap.RunSnapshot{RunRef: "run_backtest"},
		Stages: []researchflowbootstrap.StageSnapshot{{
			RunRef: "run_backtest", StageRef: "stage_backtest", StageCode: "quant.backtest",
			Status: researchflowbootstrap.StageStatusSucceeded, OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
		}},
	}}
	reader := &stageOutputAssociationReaderStub{resource: researchflowbootstrap.StageOutputResource{
		Ref: outputRef, RunRef: "run_backtest", StageRef: "stage_backtest", Content: []byte(`{}`),
	}}
	service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
		StageCode: "quant.backtest", OutputType: "quant.daily_backtest",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	service.(*researchflowRunStageOutputReadService).verifyPayload = func(context.Context, json.RawMessage) error {
		return errors.New("snapshot mismatch")
	}
	if _, err := service.ReadStageOutput(context.Background(), "run_backtest", "quant.backtest"); !errors.Is(err, researchflowbootstrap.ErrStageOutputIntegrity) {
		t.Fatalf("ReadStageOutput() error = %v, want integrity failure", err)
	}
}

func TestResearchflowStageOutputReadDoesNotReadBeforeOwnerRunAuthorization(t *testing.T) {
	runs := &stageOutputGetRunStub{err: researchflowbootstrap.ErrRunAccessDenied}
	reader := &stageOutputAssociationReaderStub{}
	service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
		StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadStageOutput(context.Background(), "run_other_owner", "quant.strategy.evaluate"); !errors.Is(err, researchflowbootstrap.ErrRunAccessDenied) {
		t.Fatalf("ReadStageOutput() error = %v, want Run access denied", err)
	}
	if runs.calls != 1 || reader.calls != 0 {
		t.Fatalf("Stage Output reader was touched before Owner authorization: runs=%d reader=%d", runs.calls, reader.calls)
	}
}

func TestResearchflowStageOutputReadRejectsUnknownStageAndMissingOutput(t *testing.T) {
	outputRef, qualityRef := "output_strategy", "quality_strategy"
	for _, testCase := range []struct {
		name      string
		stageCode string
		stage     researchflowbootstrap.StageSnapshot
		wantErr   error
	}{
		{name: "unknown stage", stageCode: "quant.risk", wantErr: errResearchflowStageOutputNotExposed},
		{name: "output not ready", stageCode: "quant.strategy.evaluate", stage: researchflowbootstrap.StageSnapshot{
			StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusRunning,
		}, wantErr: errResearchflowStageOutputNotReady},
		{name: "output refs missing", stageCode: "quant.strategy.evaluate", stage: researchflowbootstrap.StageSnapshot{
			StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusSucceeded,
		}, wantErr: errResearchflowStageOutputNotReady},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
				Run:    researchflowbootstrap.RunSnapshot{RunRef: "run_strategy"},
				Stages: []researchflowbootstrap.StageSnapshot{testCase.stage},
			}}
			reader := &stageOutputAssociationReaderStub{}
			service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
				StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
				SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
				PayloadValidator:        func(json.RawMessage) error { return nil },
				QualitySummaryValidator: func(json.RawMessage) error { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = service.ReadStageOutput(context.Background(), "run_strategy", testCase.stageCode)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("ReadStageOutput() error = %v, want %v", err, testCase.wantErr)
			}
			if reader.calls != 0 {
				t.Fatalf("Stage Output Reader calls = %d, want 0", reader.calls)
			}
			_ = outputRef
			_ = qualityRef
		})
	}
}

// stageOutputHTTPReadStub 模拟 Owner HTTP Handler 调用的持久化结果读取服务。
type stageOutputHTTPReadStub struct {
	record    researchflowStageOutputReadRecord
	err       error
	calls     int
	runRef    string
	stageCode string
}

func (stub *stageOutputHTTPReadStub) ReadStageOutput(_ context.Context, runRef, stageCode string) (researchflowStageOutputReadRecord, error) {
	stub.calls++
	stub.runRef = runRef
	stub.stageCode = stageCode
	return stub.record, stub.err
}

// TestResearchflowStageOutputHTTPHandlerReturnsPersistedStrategyPayload 验证策略 Stage Output 的 HTTP 响应契约。
// Owner Session 的认证由 Researchflow HTTP 总入口负责；这里聚焦 Handler 对已授权读取结果的投影。
func TestResearchflowStageOutputHTTPHandlerReturnsPersistedStrategyPayload(t *testing.T) {
	payload := json.RawMessage(`{"run_ref":"run_strategy","strategy_ref":"strategy_momentum","strategy_version":2,"status":"matched","rule_results":[]}`)
	reader := &stageOutputHTTPReadStub{record: researchflowStageOutputReadRecord{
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
		t.Fatalf("状态码 = %d，响应 = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("策略结果响应头不符合约定: %#v", response.Header())
	}
	if reader.calls != 1 || reader.runRef != "run_strategy" || reader.stageCode != "quant.strategy.evaluate" {
		t.Fatalf("读取服务调用参数错误: %+v", reader)
	}
	var responseBody struct {
		SchemaVersion       string          `json:"schema_version"`
		RunRef              string          `json:"run_ref"`
		StageCode           string          `json:"stage_code"`
		OutputType          string          `json:"output_type"`
		OutputSchemaVersion string          `json:"output_schema_version"`
		Payload             json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatalf("解析策略 Stage Output 响应失败: %v", err)
	}
	if responseBody.SchemaVersion != "1.1.0" || responseBody.RunRef != "run_strategy" ||
		responseBody.StageCode != "quant.strategy.evaluate" ||
		responseBody.OutputType != "quant.strategy_evaluation" ||
		responseBody.OutputSchemaVersion != "2.0.0" ||
		string(responseBody.Payload) != string(payload) {
		t.Fatalf("策略 Stage Output HTTP 响应丢失持久化结果: %+v", responseBody)
	}
}

func TestResearchflowStageOutputReadRouterDispatchesBacktestAndRejectsOtherStages(t *testing.T) {
	strategyReader := &stageOutputHTTPReadStub{}
	backtestReader := &stageOutputHTTPReadStub{record: researchflowStageOutputReadRecord{
		RunRef: "run_backtest", StageCode: "quant.backtest",
		OutputType: "quant.daily_backtest", SchemaVersion: "1.0.0",
		Payload: json.RawMessage(`{"schema_version":"1.0.0"}`),
	}}
	router := &researchflowStageOutputReadRouter{readers: map[string]researchflowStageOutputReadPort{
		"quant.strategy.evaluate": strategyReader,
		"quant.backtest":          backtestReader,
	}}
	result, err := router.ReadStageOutput(context.Background(), "run_backtest", "quant.backtest")
	if err != nil {
		t.Fatalf("backtest Stage Output read error = %v", err)
	}
	if result.StageCode != "quant.backtest" || result.OutputType != "quant.daily_backtest" ||
		backtestReader.calls != 1 || strategyReader.calls != 0 {
		t.Fatalf("backtest Stage Output routed incorrectly: result=%+v backtest=%+v strategy=%+v", result, backtestReader, strategyReader)
	}
	if _, err := router.ReadStageOutput(context.Background(), "run_backtest", "quant.risk"); !errors.Is(err, errResearchflowStageOutputNotExposed) {
		t.Fatalf("unlisted Stage Output error = %v, want not exposed", err)
	}
}


type stageOutputVersionAssociationReaderStub struct {
	resource researchflowbootstrap.StageOutputResource
	calls    []string
}

func (stub *stageOutputVersionAssociationReaderStub) Read(
	_ context.Context, _ string, expectation researchflowbootstrap.StageOutputExpectation,
) (researchflowbootstrap.StageOutputResource, error) {
	stub.calls = append(stub.calls, expectation.SchemaVersion)
	if expectation.SchemaVersion == "1.1.0" {
		return researchflowbootstrap.StageOutputResource{}, researchflowbootstrap.ErrStageOutputIntegrity
	}
	return stub.resource, nil
}

func TestResearchflowStageOutputReadFallsBackToLegacyBacktestSchema(t *testing.T) {
	outputRef, qualityRef := "output_backtest", "quality_backtest"
	runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: researchflowbootstrap.RunSnapshot{RunRef: "run_backtest"},
		Stages: []researchflowbootstrap.StageSnapshot{{
			RunRef: "run_backtest", StageRef: "stage_backtest", StageCode: "quant.backtest",
			Status: researchflowbootstrap.StageStatusSucceeded, OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
		}},
	}}
	raw := []byte(`{"schema_version":"1.0.0","snapshot_ref":"data_snapshot:sha256:legacy"}`)
	reader := &stageOutputVersionAssociationReaderStub{resource: researchflowbootstrap.StageOutputResource{
		Ref: outputRef, RunRef: "run_backtest", StageRef: "stage_backtest", Content: raw,
	}}
	current := quantbootstrap.DailyBacktestOutputDescriptor().Entries[0]
	legacy := quantbootstrap.DailyBacktestOutputLegacyDescriptor().Entries[0]
	service, err := newResearchflowRunStageOutputReadServiceWithEntries(runs, reader, []stageport.OutputEntry{current, legacy})
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.ReadStageOutput(context.Background(), "run_backtest", "quant.backtest")
	if err != nil {
		t.Fatalf("ReadStageOutput() should fall back to the stored legacy schema: %v", err)
	}
	if result.SchemaVersion != "1.0.0" || string(result.Payload) != string(raw) ||
		runs.calls != 1 || len(reader.calls) != 2 ||
		reader.calls[0] != "1.1.0" || reader.calls[1] != "1.0.0" {
		t.Fatalf("legacy schema fallback did not preserve authorization and version identity: result=%+v runs=%d versions=%v",
			result, runs.calls, reader.calls)
	}
}
