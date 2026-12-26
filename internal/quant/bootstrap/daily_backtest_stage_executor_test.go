package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// 这些未配置端口仅用于证明失败前不会触发 Data 或策略读取。
type uncalledDailyBacktestCreator struct {
	quantcontract.DailyBarsBacktestSnapshotCreator
}

type uncalledDailyBacktestReader struct {
	quantcontract.DailyBarsBacktestSnapshotReader
}

type uncalledDailyBacktestStrategies struct {
	quantcontract.StrategyDefinitions
}

func TestDailyBacktestStageExecutorRejectsMissingResourcePolicyBeforeExternalReads(t *testing.T) {
	executor := dailyBacktestStageExecutor{
		creator:    uncalledDailyBacktestCreator{},
		reader:     uncalledDailyBacktestReader{},
		strategies: uncalledDailyBacktestStrategies{},
		evaluator:  &quantapplication.StrategyEvaluator{},
	}
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantDailyBacktestStageCode,
		Parameters: json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-01-01","end_date":"2026-01-31","limit":100,"strategy_ref":"strategy_test","strategy_version":1}`),
	})
	if err != nil {
		t.Fatalf("invalid ResourcePolicy should be retained as a failed Stage result: %v", err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageFailed ||
		result.ProviderResult != nil || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "quant_backtest_resource_policy_invalid" {
		t.Fatalf("missing ResourcePolicy should fail closed before external reads: %+v", result)
	}
}

func TestDailyBacktestGroupReasonDoesNotMixEntryAndExitReasons(t *testing.T) {
	results := []quantapplication.StrategyRuleResult{
		{Group: "entry", RuleID: "entry_r1", Reason: "close_above_sma"},
		{Group: "exit", RuleID: "exit_r1", Reason: "momentum_reversed"},
		{Group: "entry", RuleID: "entry_r2"},
	}
	if got, want := dailyBacktestGroupReason(results, "entry"), "entry_r1:close_above_sma"; got != want {
		t.Fatalf("entry group reason = %q, want %q", got, want)
	}
	if got, want := dailyBacktestGroupReason(results, "exit"), "exit_r1:momentum_reversed"; got != want {
		t.Fatalf("exit group reason = %q, want %q", got, want)
	}
}

func TestValidQuantBacktestSymbolAcceptsSupportedAShareMarkets(t *testing.T) {
	for _, symbol := range []string{"600036.SH", "000001.SZ", "430047.BJ"} {
		if !validQuantBacktestSymbol(symbol) {
			t.Fatalf("supported A-share symbol %q was rejected", symbol)
		}
	}
	for _, symbol := range []string{"600036", "ABCDEF.SH", "600036.HK", "600036.SZ1"} {
		if validQuantBacktestSymbol(symbol) {
			t.Fatalf("invalid A-share symbol %q was accepted", symbol)
		}
	}
}

func TestDailyBacktestStageExecutorStopsBeforeResourcePolicyWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	executor := dailyBacktestStageExecutor{
		creator:    uncalledDailyBacktestCreator{},
		reader:     uncalledDailyBacktestReader{},
		strategies: uncalledDailyBacktestStrategies{},
		evaluator:  &quantapplication.StrategyEvaluator{},
	}
	result, err := executor.ExecuteStage(ctx, stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantDailyBacktestStageCode,
	})
	if err != nil {
		t.Fatalf("cancelled Stage should persist a failed result: %v", err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageFailed ||
		result.ProviderResult != nil || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "quant_backtest_cancelled" {
		t.Fatalf("cancelled Stage was not stopped before external reads: %+v", result)
	}
}
