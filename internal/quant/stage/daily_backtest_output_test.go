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
		{TradeDate: "2026-01-07", Open: "10.8", Close: "10.7"},
	}
	evaluations := []backtest.RuleGroupEvaluation{
		{TradeDate: "2026-01-05", EntryStatus: backtest.EvaluationMatched, ExitStatus: backtest.EvaluationNotEvaluable},
		{TradeDate: "2026-01-06", EntryStatus: backtest.EvaluationNotEvaluable, ExitStatus: backtest.EvaluationMatched},
		{TradeDate: "2026-01-07", EntryStatus: backtest.EvaluationNotEvaluable, ExitStatus: backtest.EvaluationNotEvaluable},
	}
	result, err := backtest.RunWithRuleGroups(bars, evaluations, config)
	if err != nil {
		t.Fatal(err)
	}
	output := DailyBacktestOutput{
		SchemaVersion: DailyBacktestSchemaVersion, RunRef: "run_test",
		StrategyRef: "strategy_0123456789abcdef", StrategyVersion: 1,
		Symbol: "600036.SH", StartDate: "2026-01-05", EndDate: "2026-01-07",
		SystemAsOf: "2026-01-07T00:00:00Z", SnapshotRef: "snapshot_test",
		ManifestFingerprint: "manifest-fingerprint", PayloadFingerprint: "payload-fingerprint",
		Sources:         []DailyBacktestSource{{SourceRef: "eastmoney", ProviderInterfaceVersion: "1.0.0"}},
		AdjustmentBasis: "none", QualityStatus: "valid",
		CoverageEvidence: DailyBacktestCoverage{
			CalendarQualityStatus: "valid", ExpectedTradingDays: 3, RequestedLimit: 100,
			MinimumRequiredBars: 1, CoverageBasis: "trading_calendar",
			CoverageSufficient: true, Warnings: []string{},
		},
		Warmup: DailyBacktestWarmupSummary{
			Status: "available", StartDate: "2025-12-01", EndDate: "2025-12-20",
			TradingCalendarRef: "calendar_test", CoverageTradingCalendarRef: "coverage_calendar_test",
			CalendarQualityStatus: "valid",
			TradingDayCount:       20, UsableBarCount: 20, ExcludedBarCount: 0,
			CoverageEvidence: DailyBacktestCoverage{
				CalendarQualityStatus: "valid", ExpectedTradingDays: 20, RequestedLimit: 20,
				MinimumRequiredBars: 1, CoverageBasis: "exchange_calendar",
				CoverageSufficient: true, Warnings: []string{},
			},
			Warnings: []string{},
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

	// 每日权益必须能由现金、持仓和收盘价复算，最终汇总必须与最后一日一致。
	invalidLedgers := []struct {
		name   string
		mutate func(*DailyBacktestOutput)
	}{
		{name: "equity does not equal cash plus market value", mutate: func(value *DailyBacktestOutput) { value.Result.Daily[0].Equity = "10000.01" }},
		{name: "market value does not match position", mutate: func(value *DailyBacktestOutput) { value.Result.Daily[0].MarketValue = "0.01" }},
		{name: "cash changed on a day without a trade", mutate: func(value *DailyBacktestOutput) {
			value.Result.Daily[0].Cash = "9999.00"
			value.Result.Daily[0].Equity = "9999.00"
		}},
		{name: "final cash does not match last daily row", mutate: func(value *DailyBacktestOutput) { value.Result.FinalCash = "9999.99" }},
		{name: "final position does not match last daily row", mutate: func(value *DailyBacktestOutput) { value.Result.FinalPosition = 100 }},
		{name: "final equity does not match last daily row", mutate: func(value *DailyBacktestOutput) { value.Result.FinalEquity = "10000.01" }},
		{name: "trade cash does not reconcile", mutate: func(value *DailyBacktestOutput) { value.Result.Trades[0].CashAfter = "0.01" }},
		{name: "trade notional does not match execution", mutate: func(value *DailyBacktestOutput) { value.Result.Trades[0].Notional = "0.01" }},
		{name: "trade execution price does not match configured slippage", mutate: func(value *DailyBacktestOutput) { value.Result.Trades[0].ExecutionPrice = "10.00" }},
		{name: "trade commission does not match configured rate", mutate: func(value *DailyBacktestOutput) { value.Result.Trades[0].Commission = "0.01" }},
		{name: "buy trade must not contain sell tax", mutate: func(value *DailyBacktestOutput) { value.Result.Trades[0].Tax = "0.01" }},
		{name: "realized pnl does not match closed trades", mutate: func(value *DailyBacktestOutput) { value.Result.RealizedNetPnL = "0.01" }},
	}
	for _, test := range invalidLedgers {
		t.Run(test.name, func(t *testing.T) {
			invalid := output
			invalid.Result.Daily = append([]backtest.DailyPoint(nil), output.Result.Daily...)
			invalid.Result.Trades = append([]backtest.Trade(nil), output.Result.Trades...)
			test.mutate(&invalid)
			invalidRaw, marshalErr := json.Marshal(invalid)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			if err := ValidateDailyBacktestOutputJSON(invalidRaw); err == nil {
				t.Fatal("inconsistent daily ledger must be rejected")
			}
		})
	}

	// Stage 对每条有效日线都会产生决策记录；删除 hold 或 not_evaluable 记录也必须被拒绝。
	missingDecision := output
	missingDecision.Result.DecisionOutcomes = append([]backtest.DecisionOutcome(nil), output.Result.DecisionOutcomes...)
	missingDecision.Result.DecisionOutcomes = missingDecision.Result.DecisionOutcomes[1:]
	missingRaw, err := json.Marshal(missingDecision)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(missingRaw); err == nil {
		t.Fatal("missing daily decision outcome must be rejected")
	}

	missingRuleGroup := output
	missingRuleGroup.Result.DecisionOutcomes = append([]backtest.DecisionOutcome(nil), output.Result.DecisionOutcomes...)
	missingRuleGroup.Result.DecisionOutcomes[0].RuleGroup = ""
	missingRuleGroupRaw, err := json.Marshal(missingRuleGroup)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(missingRuleGroupRaw); err == nil {
		t.Fatal("persisted decision without its evaluated rule group must be rejected")
	}

	wrongDecisionDate := output
	wrongDecisionDate.Result.DecisionOutcomes = append([]backtest.DecisionOutcome(nil), output.Result.DecisionOutcomes...)
	wrongDecisionDate.Result.DecisionOutcomes[1].DecisionDate = "2026-01-05"
	wrongRaw, err := json.Marshal(wrongDecisionDate)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDailyBacktestOutputJSON(wrongRaw); err == nil {
		t.Fatal("decision outcome on another trading day must be rejected")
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
	raw := json.RawMessage(`{"schema_version":"1.1.0","run_ref":"run_test","strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"symbol":"600036.SH","start_date":"2026-01-05","end_date":"2026-01-06","system_as_of":"2026-01-07T00:00:00Z","adjustment_basis":"none","quality_status":"valid"}`)
	if err := ValidateDailyBacktestOutputJSON(raw); err == nil {
		t.Fatal("output without authorized snapshot evidence must be rejected")
	}
}

func TestValidateDailyBacktestOutputJSONRejectsLegacySchemaVersion(t *testing.T) {
	raw := json.RawMessage(`{"schema_version":"1.0.0"}`)
	if err := ValidateDailyBacktestOutputJSON(raw); err == nil {
		t.Fatal("legacy 1.0 output must be rejected")
	}
}
