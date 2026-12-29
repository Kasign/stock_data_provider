package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type strategyEvaluationUseCaseStub struct {
	result      quantapplication.StrategyEvaluationResult
	err         error
	runRef      string
	stageRef    string
	strategyRef string
	version     uint64
	definition  string
}

func (stub *strategyEvaluationUseCaseStub) ExecuteForStageWithDefinition(
	_ context.Context, runRef, stageRef, strategyRef string, version uint64, definition quantstrategy.Definition,
) (quantapplication.StrategyEvaluationResult, error) {
	stub.runRef, stub.stageRef, stub.strategyRef, stub.version = runRef, stageRef, strategyRef, version
	stub.definition = definition.Name
	return stub.result, stub.err
}

func mustMarshalStrategyDefinition(t *testing.T, definition quantstrategy.Definition) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestStrategyEvaluationStageExecutorPersistsNotEvaluableAsDegradedOutput(t *testing.T) {
	stub := &strategyEvaluationUseCaseStub{result: quantapplication.StrategyEvaluationResult{
		RunRef: "run_test", StrategyRef: "strategy_test", StrategyVersion: 1,
		SecurityID: "600036.SH", TradeDate: "2026-12-22", SystemAsOf: "2026-12-22T15:00:00Z",
		Status:      quantapplication.StrategyEvaluationNotEvaluable,
		EntryStatus: quantapplication.StrategyEvaluationNotEvaluable,
		ExitStatus:  quantapplication.StrategyEvaluationNotEvaluable,
		RuleResults: []quantapplication.StrategyRuleResult{
			{Group: "entry", RuleID: "entry_r1", Status: quantapplication.StrategyRuleNotEvaluable},
			{Group: "exit", RuleID: "exit_r1", Status: quantapplication.StrategyRuleNotEvaluable},
		},
	}}
	executor := strategyEvaluationStageExecutor{evaluator: stub}
	definition := quantstrategy.Definition{
		Name: "test", RuleSetVersion: quantstrategy.RuleSetVersionV2, AlgorithmVersion: quantstrategy.AlgorithmVersionV2,
		Rules:           json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry_r1","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_r1","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`),
		ParameterSchema: json.RawMessage(`{}`), DefaultParameters: json.RawMessage(`{}`),
	}
	parameters, _ := json.Marshal(strategyEvaluationStageParameters{StrategyRef: "strategy_test", StrategyVersion: 1, StrategyDefinition: mustMarshalStrategyDefinition(t, definition)})
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantStrategyEvaluationStageCode,
		Parameters: parameters,
	})
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.AttemptStatus != stageport.AttemptDegraded || result.StageStatus != stageport.StageDegraded ||
		result.ProviderResult == nil || result.ProviderResult.OutputType != quantStrategyEvaluationOutputType {
		t.Fatalf("not_evaluable result was not retained as a degraded Stage Output: %+v", result)
	}
	if stub.runRef != "run_test" || stub.stageRef != "stage_test" ||
		stub.strategyRef != "strategy_test" || stub.version != 1 || stub.definition != "test" {
		t.Fatalf("Stage did not pass the selected Run and strategy version to Quant: %+v", stub)
	}
}

func TestStrategyEvaluationStageExecutorRejectsMissingStrategySelection(t *testing.T) {
	executor := strategyEvaluationStageExecutor{evaluator: &strategyEvaluationUseCaseStub{}}
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantStrategyEvaluationStageCode,
		Parameters: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.StageStatus != stageport.StageFailed || result.ProviderResult != nil {
		t.Fatalf("missing strategy selection should fail the executor input, got %+v", result)
	}
}

func TestStrategyEvaluationStageExecutorRejectsUnknownOrTrailingParameters(t *testing.T) {
	executor := strategyEvaluationStageExecutor{evaluator: &strategyEvaluationUseCaseStub{}}
	cases := []struct {
		name       string
		parameters json.RawMessage
	}{
		{name: "unknown field", parameters: json.RawMessage(`{"strategy_ref":"strategy_test","strategy_version":1,"strategy_verison":1}`)},
		{name: "trailing JSON", parameters: json.RawMessage(`{"strategy_ref":"strategy_test","strategy_version":1} {}`)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
				RunRef: "run_test", StageRef: "stage_test", StageCode: QuantStrategyEvaluationStageCode,
				Parameters: testCase.parameters,
			})
			if err != nil {
				t.Fatalf("ExecuteStage() error = %v", err)
			}
			if result.StageStatus != stageport.StageFailed || result.ProviderResult != nil {
				t.Fatalf("malformed strategy parameters must fail before evaluation: %+v", result)
			}
		})
	}
}

// TestStrategyEvaluationOutputDescriptorUsesStrongValidators 防止 Stage Output Registry 退化为仅检查 JSON 可解析。
func TestStrategyEvaluationOutputDescriptorUsesStrongValidators(t *testing.T) {
	descriptor := StrategyEvaluationOutputDescriptor()
	if len(descriptor.Entries) != 1 {
		t.Fatalf("strategy output registry entries = %d, want 1", len(descriptor.Entries))
	}
	entry := descriptor.Entries[0]
	if entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		t.Fatal("strategy output registry validators are required")
	}
	if err := entry.PayloadValidator(json.RawMessage(`{"status":"matched"}`)); err == nil {
		t.Fatal("incomplete strategy payload unexpectedly passed")
	}
	if err := entry.QualitySummaryValidator(json.RawMessage(`{"status":"matched","rules":0}`)); err == nil {
		t.Fatal("invalid strategy quality summary unexpectedly passed")
	}
}
