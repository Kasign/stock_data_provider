package bootstrap

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

var (
	quantFactorTestResultID    = "quant_result:sha256:" + strings.Repeat("a", 64)
	quantFactorTestSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("b", 64)
)

type quantFactorStageAdapterStub struct {
	request quantstage.FactorBatchRequest
	outputs []quantstage.FactorOutput
	qualities []quantstage.FactorQualitySummary
	err     error
	calls   int
}

func (stub *quantFactorStageAdapterStub) ExecuteBatch(
	_ context.Context, request quantstage.FactorBatchRequest,
) ([]quantstage.FactorOutput, []quantstage.FactorQualitySummary, error) {
	stub.calls++
	stub.request = request
	return stub.outputs, stub.qualities, stub.err
}

func validQuantFactorStageAdapterStub() *quantFactorStageAdapterStub {
	return &quantFactorStageAdapterStub{
		outputs: []quantstage.FactorOutput{{
			SchemaVersion:      quantstage.FactorSchemaVersion,
			ResultID:           quantFactorTestResultID,
			SnapshotRef:        quantFactorTestSnapshotRef,
			MetricCode:         "ma20_distance",
			Value:              json.RawMessage(`"0.904761904762"`),
			Unit:               "ratio",
			Period:             "20d",
			MetricStatus:       "available",
			SampleCount:        20,
			TradeDate:          "2026-10-30",
			SystemAsOf:         "2026-11-20T08:00:00Z",
			QualityStatus:      "valid",
			ResultStatus:       "completed",
			CalculationVersion: "1.0.0",
		}},
		qualities: []quantstage.FactorQualitySummary{{
			SchemaVersion:         quantstage.FactorQualitySchemaVersion,
			MetricCode:            "ma20_distance",
			QualityStatus:         "valid",
			CalendarQualityStatus: "valid",
			ExpectedTradingDays:   20,
			ObservedBars:          20,
			MinimumRequiredBars:   20,
			CoverageSufficient:    true,
		}},
	}
}

func validQuantFactorStagePolicy() stageport.ResourcePolicySnapshot {
	return stageport.ResourcePolicySnapshot{
		PolicyRef:            stageport.QuantDailyBarsProvidersRef,
		PolicyFingerprint:    strings.Repeat("a", 64),
		AllowedProviderCodes: []string{"eastmoney", "pytdx"},
	}
}

func validQuantFactorResearchflowPolicy() resourcepolicy.Snapshot {
	return resourcepolicy.Snapshot{
		PolicyRef:            stageport.QuantDailyBarsProvidersRef,
		PolicyFingerprint:    strings.Repeat("a", 64),
		AllowedProviderCodes: []string{"eastmoney", "pytdx"},
	}
}

func validQuantFactorStageParameters() json.RawMessage {
	return json.RawMessage(`{"factor_codes":["ma20_distance"],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
}

func TestQuantFactorStageExecutorPersistsOutputContractForProductionFactor(t *testing.T) {
	adapter := validQuantFactorStageAdapterStub()
	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:      quantstage.FactorStageCode,
			Parameters:     validQuantFactorStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorStagePolicy(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.calls != 1 || !reflect.DeepEqual(adapter.request.FactorCodes, []string{"ma20_distance"}) ||
		adapter.request.Symbol != "600036.SH" || adapter.request.Limit != 20 ||
		!reflect.DeepEqual(adapter.request.AllowedProviderCodes, []string{"eastmoney", "pytdx"}) {
		t.Fatalf("Factor adapter did not receive the frozen Stage inputs: %+v", adapter)
	}
	if result.AttemptStatus != stageport.AttemptSucceeded ||
		result.StageStatus != stageport.StageSucceeded ||
		len(result.ReasonCodes) != 0 || result.ProviderResult == nil {
		t.Fatalf("unexpected successful Factor Stage result: %+v", result)
	}
	if result.ProviderResult.OutputType != quantstage.FactorOutputType ||
		result.ProviderResult.SchemaVersion != quantstage.FactorBatchSchemaVersion {
		t.Fatalf("Factor Stage Output type/version drifted: %+v", result.ProviderResult)
	}
	if err := quantstage.ValidateFactorBatchOutputJSON(result.ProviderResult.Payload); err != nil {
		t.Fatalf("Factor Stage payload failed its validator: %v", err)
	}
	if err := quantstage.ValidateFactorBatchQualitySummaryJSON(result.ProviderResult.QualitySummary); err != nil {
		t.Fatalf("Factor Stage quality summary failed its validator: %v", err)
	}
}

func TestQuantFactorStageExecutorMapsInsufficientDataToDegraded(t *testing.T) {
	adapter := validQuantFactorStageAdapterStub()
	adapter.outputs[0].MetricStatus = "insufficient_data"
	adapter.outputs[0].ResultStatus = "insufficient_data"
	adapter.outputs[0].Value = json.RawMessage("null")
	adapter.outputs[0].SampleCount = 5
	adapter.outputs[0].MetricCode = "momentum_5d"
	adapter.outputs[0].Period = "5d"
	adapter.qualities[0].MetricCode = "momentum_5d"
	adapter.qualities[0].ObservedBars = 5
	adapter.qualities[0].ExpectedTradingDays = 5
	adapter.qualities[0].MinimumRequiredBars = 1

	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:      quantstage.FactorStageCode,
			Parameters:     json.RawMessage(`{"factor_codes":["momentum_5d"],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":6}`),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorStagePolicy(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.AttemptStatus != stageport.AttemptDegraded ||
		result.StageStatus != stageport.StageDegraded ||
		!reflect.DeepEqual(result.ReasonCodes, []string{"quant_factor_insufficient_data"}) ||
		result.ProviderResult == nil {
		t.Fatalf("insufficient Factor sample was not degraded with its evidence: %+v", result)
	}
	if err := quantstage.ValidateFactorBatchOutputJSON(result.ProviderResult.Payload); err != nil {
		t.Fatalf("degraded Factor payload failed its validator: %v", err)
	}
}

func TestQuantFactorStageExecutorSkipsWhenStrategyNeedsNoFactorMetrics(t *testing.T) {
	adapter := &quantFactorStageAdapterStub{}
	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode: quantstage.FactorStageCode,
			Parameters: json.RawMessage(`{"factor_codes":[],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`),
			ResourcePolicy: validQuantFactorStagePolicy(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.calls != 0 || result.AttemptStatus != stageport.AttemptSkipped ||
		result.StageStatus != stageport.StageSkipped ||
		!reflect.DeepEqual(result.ReasonCodes, []string{"quant_factor_not_required"}) {
		t.Fatalf("empty Factor requirement should skip without calling the adapter: adapter=%+v result=%+v", adapter, result)
	}
}

func TestQuantFactorStageExecutorRejectsWrongProviderPolicyBeforeCallingAdapter(t *testing.T) {
	policy := stageport.ResourcePolicySnapshot{
		PolicyRef:         stageport.QuantDailyBarsProvidersRef,
		PolicyFingerprint: strings.Repeat("c", 64),
		// 空集合才是真正的非法策略；具体 Provider 已不再被 Quant 固定。
		AllowedProviderCodes: nil,
	}
	adapter := &quantFactorStageAdapterStub{}
	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:      quantstage.FactorStageCode,
			Parameters:     validQuantFactorStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: policy,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.calls != 0 || result.StageStatus != stageport.StageFailed ||
		!reflect.DeepEqual(result.ReasonCodes, []string{"quant_resource_policy_invalid"}) {
		t.Fatalf("invalid provider policy was not rejected before Data access: adapter=%+v result=%+v", adapter, result)
	}
}

func TestQuantFactorStageExecutorRejectsUnknownParametersAndStage(t *testing.T) {
	adapter := &quantFactorStageAdapterStub{}
	executor := quantFactorStageExecutor{adapter: adapter}
	cases := []struct {
		name       string
		stageCode  string
		parameters json.RawMessage
	}{
		{"unknown parameter", quantstage.FactorStageCode, json.RawMessage(`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20,"extra":true}`)},
		{"trailing JSON", quantstage.FactorStageCode, json.RawMessage(`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}{}`)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
				StageCode:      testCase.stageCode,
				Parameters:     testCase.parameters,
				SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
				ResourcePolicy: validQuantFactorStagePolicy(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if adapter.calls != 0 || result.StageStatus != stageport.StageFailed ||
				!reflect.DeepEqual(result.ReasonCodes, []string{"quant_factor_invalid_parameters"}) {
				t.Fatalf("invalid Factor parameters were accepted: adapter=%+v result=%+v", adapter, result)
			}
		})
	}
	if _, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode:  quantstage.SMA20StageCode,
		Parameters: validQuantFactorStageParameters(),
	}); err == nil {
		t.Fatal("Factor Stage Executor accepted a foreign Stage code")
	}
}

func TestQuantFactorStageExecutorMapsDataAuthorizationDenialToNonRetryableFailure(t *testing.T) {
	adapter := &quantFactorStageAdapterStub{err: marketdataapp.ErrAuthorizationDenied}
	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:      quantstage.FactorStageCode,
			Parameters:     validQuantFactorStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorStagePolicy(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageFailed ||
		!reflect.DeepEqual(result.ReasonCodes, []string{"data_authorization_denied"}) {
		t.Fatalf("Data authorization denial was not classified as a non-retryable Stage failure: %+v", result)
	}
}
