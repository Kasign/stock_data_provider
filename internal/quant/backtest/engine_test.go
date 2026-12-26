package backtest

import "testing"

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
