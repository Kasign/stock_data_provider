package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/risk"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

var (
	quantRiskTestResultID             = "quant_result:sha256:" + strings.Repeat("f", 64)
	quantRiskTestSnapshotRef          = "data_snapshot:sha256:" + strings.Repeat("c", 64)
	quantRiskTestAuthRef              = "data_authorization:opaque-token"
	quantRiskTestLimitPoolSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("e", 64)
	quantRiskTestLimitPoolAuthRef     = "data_authorization:limit-pool-opaque"
	quantRiskTestOrderBookSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("d", 64)
	quantRiskTestOrderBookAuthRef     = "data_authorization:order-book-opaque-token"
	quantRiskTestRefs                 = []string{
		quantRiskTestSnapshotRef, quantRiskTestAuthRef,
		quantRiskTestOrderBookSnapshotRef, quantRiskTestOrderBookAuthRef,
		quantRiskTestLimitPoolSnapshotRef, quantRiskTestLimitPoolAuthRef,
	}
)

type quantRiskStageAdapterStub struct {
	request quantstage.RiskRequest
	output  quantstage.RiskOutput
	quality quantstage.RiskQualitySummary
	err     error
	calls   int
}

func (stub *quantRiskStageAdapterStub) Execute(_ context.Context, request quantstage.RiskRequest) (quantstage.RiskOutput, quantstage.RiskQualitySummary, error) {
	stub.calls++
	stub.request = request
	return stub.output, stub.quality, stub.err
}

func validQuantRiskStageAdapterStub() *quantRiskStageAdapterStub {
	return &quantRiskStageAdapterStub{
		output: quantstage.RiskOutput{
			SchemaVersion:      quantstage.RiskSchemaVersion,
			ResultID:           quantRiskTestResultID,
			ResultStatus:       "rejected",
			MissingFacts:       []string{},
			MissingFactReasons: []string{},
			BlockingFacts:      []string{"risk_warning_status"},
			Decision: risk.Decision{
				DecisionID:     "risk_decision_1",
				Status:         risk.DecisionReject,
				RuleSetVersion: risk.TradabilityRuleSetVersion,
				EvaluatedAt:    "2026-11-25T15:00:00Z",
				SystemAsOf:     "2026-11-25T15:00:00Z",
				Reasons: []risk.Reason{{
					Code: risk.TradabilityGateCode, Severity: risk.SeverityBlock, Status: risk.ReasonTriggered,
					SafeMessage:  "已核验的风险警示事实触发不可交易门禁",
					EvidenceRefs: append([]string{}, quantRiskTestRefs...),
				}},
				InputRefs: append([]string{}, quantRiskTestRefs...),
			},
		},
		quality: quantstage.RiskQualitySummary{
			SchemaVersion: quantstage.RiskQualitySchemaVersion, RuleSetVersion: risk.TradabilityRuleSetVersion,
			QualityStatus: "valid", DecisionStatus: "reject", ResultStatus: "rejected",
			MissingFacts: []string{}, MissingFactReasons: []string{}, BlockingFacts: []string{"risk_warning_status"},
		},
	}
}

func validQuantRiskStageParameters() json.RawMessage {
	return json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-11-25"}`)
}

func TestQuantRiskStageExecutorProducesTraceableRejection(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.calls != 1 || adapter.request.Symbol != "600519.SH" || adapter.request.TradeDate != "2026-11-25" {
		t.Fatalf("Risk adapter did not receive the frozen Stage inputs: %+v", adapter)
	}
	// 拒绝不是 Stage 失败：评估完成即成功，结论在 payload 里。
	if result.AttemptStatus != stageport.AttemptSucceeded ||
		result.StageStatus != stageport.StageSucceeded ||
		len(result.ReasonCodes) != 0 || result.ProviderResult == nil {
		t.Fatalf("unexpected Risk Stage result: %+v", result)
	}
	if result.ProviderResult.OutputType != quantstage.RiskOutputType ||
		result.ProviderResult.SchemaVersion != quantstage.RiskSchemaVersion {
		t.Fatalf("Risk Stage Output type/version drifted: %+v", result.ProviderResult)
	}
	if err := quantstage.ValidateRiskStageOutputJSON(result.ProviderResult.Payload); err != nil {
		t.Fatalf("Risk Stage payload failed its validator: %v", err)
	}
	if err := quantstage.ValidateRiskQualitySummaryJSON(result.ProviderResult.QualitySummary); err != nil {
		t.Fatalf("Risk Stage quality summary failed its validator: %v", err)
	}
	var payload quantstage.RiskOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Status != risk.DecisionReject || payload.DecisionID != "risk_decision_1" ||
		len(payload.MissingFacts) != 0 || len(payload.BlockingFacts) != 1 || payload.BlockingFacts[0] != "risk_warning_status" ||
		payload.ResultStatus != "rejected" {
		t.Fatalf("Risk Stage payload lost its decision: %+v", payload)
	}
}

func TestQuantRiskStageExecutorMapsDegradedFactsToDegradedStage(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	adapter.quality.QualityStatus = "degraded"
	adapter.quality.MissingFacts = []string{"trading_status"}
	adapter.quality.MissingFactReasons = []string{"quant_risk_trading_facts_unavailable"}
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.AttemptStatus != stageport.AttemptDegraded ||
		result.StageStatus != stageport.StageDegraded ||
		len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "quant_risk_degraded_facts" {
		t.Fatalf("degraded facts did not degrade the stage: %+v", result)
	}
	if result.ProviderResult == nil {
		t.Fatal("degraded facts must still persist the decision")
	}
	if len(result.DiagnosticRefs) != 1 {
		t.Fatalf("degraded Risk event must expose one structured diagnostic, got %v", result.DiagnosticRefs)
	}
	var diagnostic quantRiskStageDiagnostic
	if err := json.Unmarshal([]byte(result.DiagnosticRefs[0]), &diagnostic); err != nil {
		t.Fatalf("decode Risk diagnostic: %v", err)
	}
	if diagnostic.ReasonCode != "quant_risk_degraded_facts" ||
		diagnostic.QualityStatus != "degraded" ||
		len(diagnostic.MissingFacts) != 1 || diagnostic.MissingFacts[0] != "trading_status" ||
		len(diagnostic.MissingFactReasons) != 1 || diagnostic.MissingFactReasons[0] != "quant_risk_trading_facts_unavailable" {
		t.Fatalf("Risk diagnostic lost input-quality details: %+v", diagnostic)
	}
}

func TestQuantRiskStageExecutorFailsClosedOnUnknownDecision(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	adapter.output.Status = risk.DecisionUnknown
	adapter.output.ResultStatus = "failed"
	adapter.output.Reasons[0].Status = risk.ReasonUnknown
	adapter.quality.DecisionStatus = "unknown"
	adapter.quality.ResultStatus = "failed"
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageFailed || result.ProviderResult != nil ||
		len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "quant_risk_decision_unknown" {
		t.Fatalf("unknown decision was published as a result: %+v", result)
	}
}

func TestQuantRiskStageExecutorRejectsUnknownParametersAndStage(t *testing.T) {
	for name, request := range map[string]stageport.StageExecutionRequest{
		"unknown parameter": {
			StageCode:  quantstage.RiskStageCode,
			Parameters: json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-11-25","window":20}`),
		},
		"missing trade date": {
			StageCode:  quantstage.RiskStageCode,
			Parameters: json.RawMessage(`{"symbol":"600519.SH"}`),
		},
		"wrong stage": {
			StageCode:  quantstage.TrendStageCode,
			Parameters: validQuantRiskStageParameters(),
		},
	} {
		t.Run(name, func(t *testing.T) {
			adapter := validQuantRiskStageAdapterStub()
			result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(context.Background(), request)
			if name == "wrong stage" {
				if err == nil {
					t.Fatal("executor accepted a foreign Stage code")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if adapter.calls != 0 {
				t.Fatalf("invalid parameters reached the adapter %d times", adapter.calls)
			}
			if result.StageStatus != stageport.StageFailed ||
				len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "quant_risk_invalid_parameters" {
				t.Fatalf("unexpected invalid-parameter result: %+v", result)
			}
		})
	}
}

func TestQuantRiskStageExecutorMapsDataAuthorizationDenialToNonRetryableFailure(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	adapter.err = marketdataapplication.ErrDataAuthorizationDenied
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageFailed || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "data_authorization_denied" {
		t.Fatalf("authorization denial was not mapped: %+v", result)
	}

	adapter = validQuantRiskStageAdapterStub()
	adapter.err = quantapplication.ErrInvalidRiskSnapshot
	result, err = (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageFailed || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "quant_risk_invalid_facts_snapshot" {
		t.Fatalf("invalid facts snapshot was not mapped: %+v", result)
	}
}
