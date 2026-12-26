package stage

import (
	"encoding/json"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/backtest"
)

func TestValidateDailyBacktestOutputJSONAcceptsCompletePersistableLedger(t *testing.T) {
	config := backtest.Config{
		InitialCash: "10000", TradeUnit: 100,
		BuyFeeRate: "0.0003", SellFeeRate: "0.0003",
		SellTaxRate: "0.0005", SlippageRate: "0.001", MinimumFee: "5",
	}
	bars := []backtest.Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10.2"},
		{TradeDate: "2026-01-06", Open: "10.5", Close: "10.6"},
	}
	evaluations := []backtest.RuleGroupEvaluation{
		{TradeDate: "2026-01-05", EntryStatus: backtest.EvaluationNotEvaluable, ExitStatus: backtest.EvaluationNotEvaluable},
		{TradeDate: "2026-01-06", EntryStatus: backtest.EvaluationNotEvaluable, ExitStatus: backtest.EvaluationNotEvaluable},
	}
	result, err := backtest.RunWithRuleGroups(bars, evaluations, config)
	if err != nil {
		t.Fatal(err)
	}
	output := DailyBacktestOutput{
		SchemaVersion: DailyBacktestSchemaVersion, RunRef: "run_test",
		StrategyRef: "strategy_0123456789abcdef", StrategyVersion: 1,
		Symbol: "600036.SH", StartDate: "2026-01-05", EndDate: "2026-01-06",
		SystemAsOf: "2026-01-07T00:00:00Z", SnapshotRef: "snapshot_test",
		ManifestFingerprint: "manifest-fingerprint", PayloadFingerprint: "payload-fingerprint",
		Sources:         []DailyBacktestSource{{SourceRef: "eastmoney", ProviderInterfaceVersion: "1.0.0"}},
		AdjustmentBasis: "none", QualityStatus: "valid",
		CoverageEvidence: DailyBacktestCoverage{
			CalendarQualityStatus: "valid", ExpectedTradingDays: 2, RequestedLimit: 100,
			MinimumRequiredBars: 1, CoverageBasis: "trading_calendar",
			CoverageSufficient: true, Warnings: []string{},
		},
		ExcludedBars: []DailyBacktestExcludedBar{},
		Warnings:     []string{}, Config: config, Result: result,
	}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(raw); err != nil {
		t.Fatalf("valid backtest output rejected: %v", err)
	}

	// 覆盖不足或存在被排除日线时，输出不能仍标记为 valid。
	output.CoverageEvidence.CoverageSufficient = false
	raw, err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(raw); err == nil {
		t.Fatal("valid quality status must be rejected when coverage is insufficient")
	}

	output.CoverageEvidence.CoverageSufficient = true
	output.ExcludedBars = append(output.ExcludedBars, DailyBacktestExcludedBar{TradeDate: "2026-01-05", Reason: "invalid_ohlc"})
	raw, err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(raw); err == nil {
		t.Fatal("valid quality status must be rejected when excluded bars exist")
	}

	output.QualityStatus = "degraded"
	raw, err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(raw); err != nil {
		t.Fatalf("degraded output with disclosed exclusions should be accepted: %v", err)
	}
}

func TestValidateDailyBacktestOutputJSONRejectsMissingSnapshotEvidence(t *testing.T) {
	raw := json.RawMessage(`{"schema_version":"1.0.0","run_ref":"run_test","strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"symbol":"600036.SH","start_date":"2026-01-05","end_date":"2026-01-06","system_as_of":"2026-01-07T00:00:00Z","adjustment_basis":"none","quality_status":"valid"}`)
	if err := ValidateDailyBacktestOutputJSON(raw); err == nil {
		t.Fatal("output without authorized snapshot evidence must be rejected")
	}
}
