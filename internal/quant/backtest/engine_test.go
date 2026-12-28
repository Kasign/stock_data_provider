package backtest

import (
	"math/big"
	"testing"
)

func testConfig() Config {
	return Config{
		InitialCash: "10000", TradeUnit: 100,
		BuyFeeRate: "0.0003", SellFeeRate: "0.0003",
		SellTaxRate: "0.0005", SlippageRate: "0.001",
		MinimumFee: "5",
	}
}

func TestRunExecutesExplicitEntryAndExitOnNextTradingDayWithTPlusOne(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10.2"},
		{TradeDate: "2026-01-06", Open: "10.5", Close: "10.6"},
		{TradeDate: "2026-01-07", Open: "11", Close: "10.8"},
	}
	decisions := []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}
	result, err := Run(bars, decisions, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 2 || result.Trades[0].TradeDate != "2026-01-06" ||
		result.Trades[1].TradeDate != "2026-01-07" || result.Trades[0].Side != "buy" ||
		result.Trades[1].Side != "sell" || result.FinalPosition != 0 {
		t.Fatalf("unexpected next-day execution: %+v", result)
	}
	if result.Trades[0].Quantity%100 != 0 || result.Trades[0].Simulated != true {
		t.Fatalf("buy quantity or execution classification is wrong: %+v", result.Trades[0])
	}
}

func TestRunNeverInfersTradeFromMatchedOrNotMatched(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationNotMatched, Action: ActionHold},
	}, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 0 {
		t.Fatalf("non-match must not imply sell/buy: %+v", result.Trades)
	}
}

func TestRunDisclosesUnexecutedLastDecisionAndDoesNotInventNextDay(t *testing.T) {
	bars := []Bar{{TradeDate: "2026-01-05", Open: "10", Close: "10"}}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
	}, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 0 || len(result.DecisionOutcomes) != 1 ||
		result.DecisionOutcomes[0].Status != "unexecuted" {
		t.Fatalf("last decision must remain unexecuted: %+v", result)
	}
}

func TestRunRejectsInvalidDecisionAndDuplicateBars(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
	}
	if _, err := Run(bars, nil, testConfig()); err == nil {
		t.Fatal("duplicate bars must be rejected")
	}
	bars = bars[:1]
	if _, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationNotMatched, Action: ActionExit},
	}, testConfig()); err == nil {
		t.Fatal("not_matched must not carry a trade action")
	}
}

func TestRunPreservesExactExecutionPricePrecision(t *testing.T) {
	config := testConfig()
	config.SlippageRate = "0"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10.123456789", Close: "10.2"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 1 || result.Trades[0].ExecutionPrice != "10.123456789" {
		t.Fatalf("execution price precision was changed: %+v", result.Trades)
	}
}

func TestRunKeepsNotEvaluableDecisionVisibleWithoutTrading(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationNotEvaluable, Action: ActionHold, Reason: "metric_missing"},
	}, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 0 || len(result.DecisionOutcomes) != 1 ||
		result.DecisionOutcomes[0].Status != "not_evaluable" ||
		result.DecisionOutcomes[0].Reason != "metric_missing" {
		t.Fatalf("not-evaluable decision must be retained without a trade: %+v", result)
	}
}

func TestRunDoesNotSellSameDayPositionAndAllowsExitNextDay(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 2 || result.Trades[1].TradeDate != "2026-01-07" {
		t.Fatalf("T+1 exit did not execute on the next session: %+v", result.Trades)
	}
}

func TestRunPreservesExactSellExecutionPricePrecision(t *testing.T) {
	config := testConfig()
	config.SlippageRate = "0"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10.123456789", Close: "10.2"},
		{TradeDate: "2026-01-07", Open: "10.987654321", Close: "10.8"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 2 || result.Trades[1].ExecutionPrice != "10.987654321" {
		t.Fatalf("sell execution price precision was changed: %+v", result.Trades)
	}
}

func TestRunRejectsCashConfigurationWithSubCentPrecision(t *testing.T) {
	config := testConfig()
	config.InitialCash = "10000.001"
	if _, err := Run([]Bar{{TradeDate: "2026-01-05", Open: "10", Close: "10"}}, nil, config); err == nil {
		t.Fatal("initial cash with sub-cent precision must be rejected")
	}

	config = testConfig()
	config.MinimumFee = "5.001"
	if _, err := Run([]Bar{{TradeDate: "2026-01-05", Open: "10", Close: "10"}}, nil, config); err == nil {
		t.Fatal("minimum commission with sub-cent precision must be rejected")
	}
}

func TestRunHandlesMaximumShareBoundWithoutIntegerOverflow(t *testing.T) {
	config := testConfig()
	config.InitialCash = "9999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999"
	config.TradeUnit = 1
	config.BuyFeeRate = "0"
	config.MinimumFee = "0"
	config.SlippageRate = "0"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "0.0000000000000000000000000000000000001", Close: "0.0000000000000000000000000000000000001"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 1 || result.Trades[0].Quantity <= 0 {
		t.Fatalf("large but valid cash should be bounded without overflow: %+v", result.Trades)
	}
}

// 交易单位数本身可装入 int64，不代表乘以每手股数后的持仓数量也不会溢出。
func TestRunBoundsShareQuantityAfterApplyingTradeUnit(t *testing.T) {
	config := testConfig()
	config.InitialCash = "922337203685477580700"
	config.TradeUnit = 100
	config.BuyFeeRate = "0"
	config.MinimumFee = "0"
	config.SlippageRate = "0"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "1", Close: "1"},
		{TradeDate: "2026-01-06", Open: "1", Close: "1"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 1 {
		t.Fatalf("expected one bounded buy, got %+v", result.Trades)
	}
	quantity := result.Trades[0].Quantity
	if quantity <= 0 || quantity > int64(^uint64(0)>>1) || quantity%config.TradeUnit != 0 {
		t.Fatalf("share quantity overflowed or violated trade unit: %d", quantity)
	}
}

// 规则组模式必须按每个收盘时点的真实持仓选择入场或退出条件。
func TestRunWithRuleGroupsSelectsGroupFromCurrentPosition(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "11", Close: "11"},
		{TradeDate: "2026-01-08", Open: "12", Close: "12"},
	}
	evaluations := []RuleGroupEvaluation{
		{TradeDate: "2026-01-05", EntryStatus: EvaluationMatched, ExitStatus: EvaluationNotEvaluable},
		// 第二天开盘已买入；此时应忽略仍然 matched 的入场组，读取退出组。
		{TradeDate: "2026-01-06", EntryStatus: EvaluationMatched, ExitStatus: EvaluationNotMatched, ExitReason: "exit_condition_false"},
		{TradeDate: "2026-01-07", EntryStatus: EvaluationMatched, ExitStatus: EvaluationMatched},
	}
	result, err := RunWithRuleGroups(bars, evaluations, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 2 || result.Trades[0].Side != "buy" ||
		result.Trades[0].TradeDate != "2026-01-06" ||
		result.Trades[1].Side != "sell" || result.Trades[1].TradeDate != "2026-01-08" {
		t.Fatalf("rule groups were not selected from the current position: %+v", result.Trades)
	}
	if len(result.DecisionOutcomes) != 4 ||
		result.DecisionOutcomes[0].RuleGroup != "entry" ||
		result.DecisionOutcomes[1].Status != "not_matched" ||
		result.DecisionOutcomes[1].RuleGroup != "exit" ||
		result.DecisionOutcomes[1].Reason != "exit_condition_false" ||
		result.DecisionOutcomes[2].RuleGroup != "exit" ||
		result.DecisionOutcomes[3].Status != "not_evaluable" ||
		result.DecisionOutcomes[3].RuleGroup != "entry" {
		t.Fatalf("exit-group non-match was not preserved: %+v", result.DecisionOutcomes)
	}
}

func TestRunWithRuleGroupsReportsMissingDailyEvaluation(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
	}
	result, err := RunWithRuleGroups(bars, []RuleGroupEvaluation{{
		TradeDate: "2026-01-05", EntryStatus: EvaluationNotMatched, ExitStatus: EvaluationNotEvaluable,
	}}, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.DecisionOutcomes) != 2 ||
		result.DecisionOutcomes[1].Status != "not_evaluable" ||
		result.DecisionOutcomes[1].Reason != "rule_group_evaluation_missing" {
		t.Fatalf("missing daily evaluation must remain visible: %+v", result.DecisionOutcomes)
	}
}

func TestRunWithRuleGroupsRejectsDuplicateOrUnknownEvaluation(t *testing.T) {
	bars := []Bar{{TradeDate: "2026-01-05", Open: "10", Close: "10"}}
	duplicate := []RuleGroupEvaluation{
		{TradeDate: "2026-01-05", EntryStatus: EvaluationMatched, ExitStatus: EvaluationMatched},
		{TradeDate: "2026-01-05", EntryStatus: EvaluationMatched, ExitStatus: EvaluationMatched},
	}
	if _, err := RunWithRuleGroups(bars, duplicate, testConfig()); err == nil {
		t.Fatal("duplicate rule-group evaluations must be rejected")
	}
	unknown := []RuleGroupEvaluation{{
		TradeDate: "2026-01-05", EntryStatus: "unknown", ExitStatus: EvaluationMatched,
	}}
	if _, err := RunWithRuleGroups(bars, unknown, testConfig()); err == nil {
		t.Fatal("unknown rule-group status must be rejected")
	}
}

func TestDecisionFromRuleGroupsUsesOnlyPositionRelevantGroup(t *testing.T) {
	tests := []struct {
		name        string
		holding     bool
		entryStatus EvaluationStatus
		exitStatus  EvaluationStatus
		wantAction  Action
		wantStatus  EvaluationStatus
	}{
		{
			name:        "flat position enters when entry matches",
			entryStatus: EvaluationMatched, exitStatus: EvaluationNotEvaluable,
			wantAction: ActionEntry, wantStatus: EvaluationMatched,
		},
		{
			name:        "flat position does not exit when entry does not match",
			entryStatus: EvaluationNotMatched, exitStatus: EvaluationMatched,
			wantAction: ActionHold, wantStatus: EvaluationNotMatched,
		},
		{
			name:    "holding position exits when exit matches",
			holding: true, entryStatus: EvaluationMatched, exitStatus: EvaluationMatched,
			wantAction: ActionExit, wantStatus: EvaluationMatched,
		},
		{
			name:    "holding position ignores entry match when exit does not match",
			holding: true, entryStatus: EvaluationMatched, exitStatus: EvaluationNotMatched,
			wantAction: ActionHold, wantStatus: EvaluationNotMatched,
		},
		{
			name:    "holding position preserves unavailable exit evidence",
			holding: true, entryStatus: EvaluationMatched, exitStatus: EvaluationNotEvaluable,
			wantAction: ActionHold, wantStatus: EvaluationNotEvaluable,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision, err := DecisionFromRuleGroups(
				"2026-01-05", test.holding, test.entryStatus, test.exitStatus, "entry_missing", "exit_missing",
			)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Action != test.wantAction || decision.Status != test.wantStatus {
				t.Fatalf("DecisionFromRuleGroups() = %+v, want action=%s status=%s", decision, test.wantAction, test.wantStatus)
			}
		})
	}
}

func TestDecisionFromRuleGroupsRejectsUnknownStatus(t *testing.T) {
	if _, err := DecisionFromRuleGroups("2026-01-05", false, "unknown", EvaluationMatched, "", ""); err == nil {
		t.Fatal("unknown entry status must be rejected")
	}
	if _, err := DecisionFromRuleGroups("invalid", false, EvaluationMatched, EvaluationMatched, "", ""); err == nil {
		t.Fatal("invalid trade date must be rejected")
	}
}

func TestRunLedgerBalancesFeesAndNetProfit(t *testing.T) {
	config := testConfig()
	config.InitialCash = "10000"
	config.BuyFeeRate = "0.001"
	config.SellFeeRate = "0.001"
	config.SellTaxRate = "0.001"
	config.SlippageRate = "0"
	config.MinimumFee = "0"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "11", Close: "11"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 2 {
		t.Fatalf("trade count = %d, want 2", len(result.Trades))
	}
	buy, sell := result.Trades[0], result.Trades[1]
	if buy.Quantity != 900 || buy.Notional != "9000.00" || buy.Commission != "9.00" ||
		buy.CashAfter != "991.00" {
		t.Fatalf("unexpected buy ledger: %+v", buy)
	}
	if sell.Notional != "9900.00" || sell.Commission != "9.90" || sell.Tax != "9.90" ||
		sell.CashAfter != "10871.20" || result.FinalCash != "10871.20" ||
		result.RealizedNetPnL != "871.20" || result.FinalPosition != 0 {
		t.Fatalf("unexpected sell ledger or realized PnL: sell=%+v result=%+v", sell, result)
	}
	if result.FinalEquity != result.FinalCash {
		t.Fatalf("flat final equity must equal cash: %+v", result)
	}
}

func TestDecisionFromRuleGroupsRejectsUnknownUnusedGroupStatus(t *testing.T) {
	if _, err := DecisionFromRuleGroups(
		"2026-01-05", false, EvaluationMatched, "unknown", "", "",
	); err == nil {
		t.Fatal("unknown exit status must be rejected even while flat")
	}
	if _, err := DecisionFromRuleGroups(
		"2026-01-05", true, "unknown", EvaluationMatched, "", "",
	); err == nil {
		t.Fatal("unknown entry status must be rejected even while holding")
	}
}

// 卖出费用超过可用现金时不能形成负现金账本；引擎应保留持仓并说明本次退出未执行。
func TestRunSkipsSellWhenCostsWouldMakeCashNegative(t *testing.T) {
	config := testConfig()
	config.SellFeeRate = "2"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trades) != 1 || result.Trades[0].Side != "buy" ||
		result.FinalPosition <= 0 || result.FinalCash == "" {
		t.Fatalf("unaffordable sell costs must not create a negative-cash sale: %+v", result)
	}
	if len(result.DecisionOutcomes) < 2 || result.DecisionOutcomes[1].Status != "skipped" ||
		result.DecisionOutcomes[1].Reason != "insufficient_cash_for_sell_costs" {
		t.Fatalf("skipped sale reason was not retained: %+v", result.DecisionOutcomes)
	}
	for _, point := range result.Daily {
		if cash, ok := new(big.Rat).SetString(point.Cash); !ok || cash.Sign() < 0 {
			t.Fatalf("daily cash must remain non-negative: %+v", point)
		}
	}
}

func TestValidateResultLedgerReconcilesRoundTripAndRejectsUnexplainedDailyCash(t *testing.T) {
	config := testConfig()
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10.2"},
		{TradeDate: "2026-01-06", Open: "10.5", Close: "10.6"},
		{TradeDate: "2026-01-07", Open: "10.8", Close: "10.7"},
	}
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResultLedger(config, result); err != nil {
		t.Fatalf("valid round-trip ledger rejected: %v", err)
	}

	inconsistent := result
	inconsistent.Daily = append([]DailyPoint(nil), result.Daily...)
	inconsistent.Daily[0].Cash = "9999.00"
	inconsistent.Daily[0].Equity = "9999.00"
	if err := ValidateResultLedger(config, inconsistent); err == nil {
		t.Fatal("cash movement without a trade must be rejected")
	}

	inconsistentTrade := result
	inconsistentTrade.Trades = append([]Trade(nil), result.Trades...)
	inconsistentTrade.Trades[0].Commission = "0.01"
	if err := ValidateResultLedger(config, inconsistentTrade); err == nil {
		t.Fatal("commission inconsistent with configured fee rate must be rejected")
	}
}

// 已持久化的决策结果必须与成交记录保持一一对应，不能只校验资金账本。
func TestValidateResultLedgerRejectsInconsistentDecisionOutcomes(t *testing.T) {
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10.5", Close: "10.6"},
		{TradeDate: "2026-01-07", Open: "10.8", Close: "10.7"},
	}
	config := testConfig()
	result, err := Run(bars, []Decision{
		{TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry},
		{TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionExit},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResultLedger(config, result); err != nil {
		t.Fatalf("valid decision outcomes rejected: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*Result)
	}{
		{
			name: "missing executed outcome",
			mutate: func(value *Result) {
				value.DecisionOutcomes = append([]DecisionOutcome(nil), value.DecisionOutcomes[1:]...)
			},
		},
		{
			name: "executed outcome changed to skipped",
			mutate: func(value *Result) {
				value.DecisionOutcomes = append([]DecisionOutcome(nil), value.DecisionOutcomes...)
				value.DecisionOutcomes[0].Status = "skipped"
			},
		},
		{
			name: "wrong execution date",
			mutate: func(value *Result) {
				value.DecisionOutcomes = append([]DecisionOutcome(nil), value.DecisionOutcomes...)
				value.DecisionOutcomes[0].TradeDate = "2026-01-07"
			},
		},
		{
			name: "wrong action",
			mutate: func(value *Result) {
				value.DecisionOutcomes = append([]DecisionOutcome(nil), value.DecisionOutcomes...)
				value.DecisionOutcomes[0].Action = ActionExit
			},
		},
		{
			name: "duplicate decision date",
			mutate: func(value *Result) {
				value.DecisionOutcomes = append([]DecisionOutcome(nil), value.DecisionOutcomes...)
				value.DecisionOutcomes[1].DecisionDate = value.DecisionOutcomes[0].DecisionDate
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inconsistent := result
			inconsistent.DecisionOutcomes = append([]DecisionOutcome(nil), result.DecisionOutcomes...)
			test.mutate(&inconsistent)
			if err := ValidateResultLedger(config, inconsistent); err == nil {
				t.Fatal("inconsistent decision outcomes must be rejected")
			}
		})
	}
}

// 历史规则组与动作方向必须一致，不能把退出组记录伪装成入场成交。
func TestValidateResultLedgerRejectsRuleGroupActionMismatch(t *testing.T) {
	config := testConfig()
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "11", Close: "11"},
	}
	result, err := RunWithRuleGroups(bars, []RuleGroupEvaluation{
		{TradeDate: "2026-01-05", EntryStatus: EvaluationMatched, ExitStatus: EvaluationNotMatched},
		{TradeDate: "2026-01-06", EntryStatus: EvaluationNotMatched, ExitStatus: EvaluationMatched},
	}, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResultLedger(config, result); err != nil {
		t.Fatalf("valid rule-group ledger rejected: %v", err)
	}

	inconsistent := result
	inconsistent.DecisionOutcomes = append([]DecisionOutcome(nil), result.DecisionOutcomes...)
	inconsistent.DecisionOutcomes[0].RuleGroup = "exit"
	if err := ValidateResultLedger(config, inconsistent); err == nil {
		t.Fatal("entry action attributed to exit rule group must be rejected")
	}

	inconsistent = result
	inconsistent.DecisionOutcomes = append([]DecisionOutcome(nil), result.DecisionOutcomes...)
	inconsistent.DecisionOutcomes[1].RuleGroup = "entry"
	if err := ValidateResultLedger(config, inconsistent); err == nil {
		t.Fatal("exit action attributed to entry rule group must be rejected")
	}
}

// skipped 决策同样必须指向实际存在的下一条输入日线，不能留下账本外的执行日期。
func TestValidateResultLedgerRejectsSkippedOutcomeOutsideDailyLedger(t *testing.T) {
	config := testConfig()
	config.InitialCash = "1"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{{
		TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry,
	}}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.DecisionOutcomes) != 1 || result.DecisionOutcomes[0].Status != "skipped" {
		t.Fatalf("expected a skipped decision outcome: %+v", result.DecisionOutcomes)
	}
	if err := ValidateResultLedger(config, result); err != nil {
		t.Fatalf("valid skipped outcome rejected: %v", err)
	}

	result.DecisionOutcomes[0].TradeDate = "2026-01-08"
	if err := ValidateResultLedger(config, result); err == nil {
		t.Fatal("skipped outcome pointing outside the daily ledger must be rejected")
	}
}

// 历史账本不能把成交从下一条可用日线悄悄挪到更晚日期。
func TestValidateResultLedgerRejectsTradeMovedPastNextTradingDay(t *testing.T) {
	config := testConfig()
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{{
		TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry,
	}}, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateResultLedger(config, result); err != nil {
		t.Fatalf("valid next-day trade rejected: %v", err)
	}

	inconsistent := result
	inconsistent.Trades = append([]Trade(nil), result.Trades...)
	inconsistent.DecisionOutcomes = append([]DecisionOutcome(nil), result.DecisionOutcomes...)
	inconsistent.Daily = append([]DailyPoint(nil), result.Daily...)
	inconsistent.Trades[0].TradeDate = "2026-01-07"
	inconsistent.DecisionOutcomes[0].TradeDate = "2026-01-07"
	// 同步移动现金和持仓变化，确保测试只验证执行日期，而不是依赖账本金额不一致触发失败。
	inconsistent.Daily[1].Cash = result.InitialCash
	inconsistent.Daily[1].Position = 0
	inconsistent.Daily[1].MarketValue = "0.00"
	inconsistent.Daily[1].Equity = result.InitialCash
	if err := ValidateResultLedger(config, inconsistent); err == nil {
		t.Fatal("trade moved beyond the next available daily bar must be rejected")
	}
}

// 资金不足等原因导致的 skipped 也只能指向下一条可用日线。
func TestValidateResultLedgerRejectsSkippedOutcomeMovedPastNextTradingDay(t *testing.T) {
	config := testConfig()
	config.InitialCash = "1"
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
		{TradeDate: "2026-01-07", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{{
		TradeDate: "2026-01-05", Status: EvaluationMatched, Action: ActionEntry,
	}}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.DecisionOutcomes) != 1 || result.DecisionOutcomes[0].Status != "skipped" {
		t.Fatalf("expected skipped decision outcome: %+v", result.DecisionOutcomes)
	}
	result.DecisionOutcomes[0].TradeDate = "2026-01-07"
	if err := ValidateResultLedger(config, result); err == nil {
		t.Fatal("skipped outcome moved beyond the next available daily bar must be rejected")
	}
}

// unexecuted 表示最后一个输入交易日没有下一条日线，不能出现在区间中途。
func TestValidateResultLedgerRejectsUnexecutedOutcomeBeforeLastTradingDay(t *testing.T) {
	config := testConfig()
	bars := []Bar{
		{TradeDate: "2026-01-05", Open: "10", Close: "10"},
		{TradeDate: "2026-01-06", Open: "10", Close: "10"},
	}
	result, err := Run(bars, []Decision{{
		TradeDate: "2026-01-06", Status: EvaluationMatched, Action: ActionEntry,
	}}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.DecisionOutcomes) != 1 || result.DecisionOutcomes[0].Status != "unexecuted" {
		t.Fatalf("expected final-day unexecuted outcome: %+v", result.DecisionOutcomes)
	}
	result.DecisionOutcomes[0].DecisionDate = "2026-01-05"
	if err := ValidateResultLedger(config, result); err == nil {
		t.Fatal("unexecuted outcome before the final daily bar must be rejected")
	}
}
