package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	quantbacktest "example.com/stock-analysis-flow/internal/quant/backtest"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

func TestEvaluateDailyBarsUsesOnlyBarsThroughEvaluationDate(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	bars := make([]StrategyDailyBar, 0, 21)
	for day := 1; day <= 21; day++ {
		date := fmt.Sprintf("2026-01-%02d", day)
		price := fmt.Sprintf("%d", day)
		bars = append(bars, StrategyDailyBar{
			TradeDate: date, Close: price, QualityStatus: "valid",
		})
	}
	result, err := evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-21", testStrategySystemAsOf, bars,
	)
	if err != nil {
		t.Fatalf("EvaluateDailyBars() error = %v", err)
	}
	if result.TradeDate != "2026-01-21" || result.SystemAsOf != testStrategySystemAsOf ||
		result.EntryStatus != StrategyEvaluationMatched || result.ExitStatus != StrategyEvaluationNotMatched {
		t.Fatalf("unexpected daily strategy evaluation: %+v", result)
	}
	if len(result.RuleResults) != 2 || result.RuleResults[0].ResultID != "" {
		t.Fatalf("snapshot-derived metrics must not invent persisted Result identities: %+v", result.RuleResults)
	}
}

func TestEvaluateDailyBarsRejectsFutureOrMismatchedBars(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	bars := []StrategyDailyBar{
		{TradeDate: "2026-01-20", Close: "10", QualityStatus: "valid"},
		{TradeDate: "2026-01-21", Close: "11", QualityStatus: "valid"},
		{TradeDate: "2026-01-22", Close: "12", QualityStatus: "valid"},
	}
	if _, err := evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-21", testStrategySystemAsOf, bars,
	); err == nil {
		t.Fatal("future bars must not enter a historical evaluation")
	}
	if _, err := evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-19", testStrategySystemAsOf, bars[:1],
	); err == nil {
		t.Fatal("evaluation must end on its own trade date")
	}
}

func TestEvaluateDailyBarsKeepsWarmupAsNotEvaluable(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	bars := []StrategyDailyBar{
		{TradeDate: "2026-01-20", Close: "10", QualityStatus: "valid"},
		{TradeDate: "2026-01-21", Close: "11", QualityStatus: "valid"},
	}
	result, err := evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-21", testStrategySystemAsOf, bars,
	)
	if err != nil {
		t.Fatalf("warm-up should not fail the whole evaluation: %v", err)
	}
	if result.EntryStatus != StrategyEvaluationNotEvaluable ||
		result.ExitStatus != StrategyEvaluationNotEvaluable {
		t.Fatalf("insufficient history must remain not_evaluable: %+v", result)
	}
}

func TestEvaluateDailyBarsPropagatesQualityFromMetricSampleWindow(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	bars := make([]StrategyDailyBar, 0, 22)
	for day := 1; day <= 22; day++ {
		quality := "valid"
		// 第一天已落在 20 日动量窗口之外，不应影响当前指标质量。
		if day == 1 {
			quality = "degraded"
		}
		bars = append(bars, StrategyDailyBar{
			TradeDate: fmt.Sprintf("2026-01-%02d", day),
			Close:     fmt.Sprintf("%d", day), QualityStatus: quality,
		})
	}
	result, err := evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-22", testStrategySystemAsOf, bars,
	)
	if err != nil {
		t.Fatalf("EvaluateDailyBars() error = %v", err)
	}
	if len(result.RuleResults) == 0 || result.RuleResults[0].Reason == "metric_quality_degraded" {
		t.Fatalf("a degraded bar outside the metric sample window must not degrade the current rule: %+v", result.RuleResults)
	}

	bars[len(bars)-1].QualityStatus = "degraded"
	result, err = evaluator.EvaluateDailyBars(
		testStrategyVersion(strategy.CombineAll), testStrategySecurityID,
		"2026-01-22", testStrategySystemAsOf, bars,
	)
	if err != nil {
		t.Fatalf("EvaluateDailyBars() with degraded sample error = %v", err)
	}
	if len(result.RuleResults) == 0 || result.RuleResults[0].Reason != "metric_quality_degraded" {
		t.Fatalf("a degraded bar inside the metric sample window must be disclosed: %+v", result.RuleResults)
	}
}

func newTestStrategyBacktester(t *testing.T) *StrategyBacktester {
	t.Helper()
	evaluator := newTestStrategyEvaluator(t)
	backtester, err := NewStrategyBacktester(evaluator)
	if err != nil {
		t.Fatalf("NewStrategyBacktester() error = %v", err)
	}
	return backtester
}

func TestRunDailyBacktestResetsMetricWarmupAfterExcludedDate(t *testing.T) {
	backtester := newTestStrategyBacktester(t)
	bars := make([]StrategyDailyBar, 0, 12)
	for day := 1; day <= 13; day++ {
		if day == 7 {
			continue
		}
		price := fmt.Sprintf("%d", 10+day)
		date := fmt.Sprintf("2026-01-%02d", day)
		bars = append(bars, StrategyDailyBar{
			TradeDate: date, Open: price, Close: price, QualityStatus: "valid",
		})
	}
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"999"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"999"}]}}`)
	input := StrategyDailyBacktestInput{
		Version: version, SecurityID: testStrategySecurityID,
		StartDate: "2026-01-01", EndDate: "2026-01-13", SystemAsOf: testStrategySystemAsOf,
		Bars: bars, ExcludedDates: []string{"2026-01-07"},
		Config: quantbacktest.Config{
			InitialCash: "100000", TradeUnit: 100, BuyFeeRate: "0.0003",
			SellFeeRate: "0.0003", SellTaxRate: "0.001", SlippageRate: "0.001", MinimumFee: "5",
		},
	}
	result, err := backtester.RunDailyBacktest(context.Background(), input)
	if err != nil {
		t.Fatalf("RunDailyBacktest() error = %v", err)
	}
	if len(result.DecisionOutcomes) != len(bars) {
		t.Fatalf("decision outcomes = %d, want %d", len(result.DecisionOutcomes), len(bars))
	}
	firstAfterGap := result.DecisionOutcomes[6]
	if firstAfterGap.DecisionDate != "2026-01-08" ||
		firstAfterGap.Status != string(StrategyEvaluationNotEvaluable) ||
		firstAfterGap.Action != quantbacktest.ActionHold {
		t.Fatalf("excluded date must reset metric warmup without blocking the backtest: %+v", firstAfterGap)
	}

	input.ExcludedDates = nil
	withoutGap, err := backtester.RunDailyBacktest(context.Background(), input)
	if err != nil {
		t.Fatalf("RunDailyBacktest() without excluded date error = %v", err)
	}
	if withoutGap.DecisionOutcomes[6].Status != string(StrategyEvaluationNotMatched) ||
		withoutGap.DecisionOutcomes[6].RuleGroup != "entry" {
		t.Fatalf("ordinary available history should remain evaluable without opening a position: %+v", withoutGap.DecisionOutcomes[6])
	}
}

func TestRunDailyBacktestHonorsCancellation(t *testing.T) {
	backtester := newTestStrategyBacktester(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := backtester.RunDailyBacktest(ctx, StrategyDailyBacktestInput{
		Version: testStrategyVersion(strategy.CombineAll), SecurityID: testStrategySecurityID,
		StartDate: "2026-01-01", EndDate: "2026-01-01", SystemAsOf: testStrategySystemAsOf,
		Bars: []StrategyDailyBar{{TradeDate: "2026-01-01", Open: "10", Close: "10", QualityStatus: "valid"}},
		Config: quantbacktest.Config{
			InitialCash: "100000", TradeUnit: 100, BuyFeeRate: "0.0003",
			SellFeeRate: "0.0003", SellTaxRate: "0.001", SlippageRate: "0.001", MinimumFee: "5",
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled backtest should return context.Canceled, got %v", err)
	}
}

func TestRunDailyBacktestUsesWarmupForMetricsWithoutAddingLedgerRows(t *testing.T) {
	backtester := newTestStrategyBacktester(t)
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"-100"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-100"}]}}`)
	warmup := make([]StrategyDailyBar, 0, 5)
	for day := 1; day <= 5; day++ {
		price := fmt.Sprintf("%d", 10+day)
		warmup = append(warmup, StrategyDailyBar{
			TradeDate: fmt.Sprintf("2026-01-%02d", day), Open: price, Close: price, QualityStatus: "valid",
		})
	}
	formal := []StrategyDailyBar{{
		TradeDate: "2026-01-06", Open: "16", Close: "16", QualityStatus: "valid",
	}}
	input := StrategyDailyBacktestInput{
		Version: version, SecurityID: testStrategySecurityID,
		StartDate: "2026-01-01", EndDate: "2026-01-06", SystemAsOf: testStrategySystemAsOf,
		WarmupBars: warmup, Bars: formal,
		Config: quantbacktest.Config{
			InitialCash: "100000", TradeUnit: 100, BuyFeeRate: "0.0003",
			SellFeeRate: "0.0003", SellTaxRate: "0.001", SlippageRate: "0.001", MinimumFee: "5",
		},
	}
	withWarmup, err := backtester.RunDailyBacktest(context.Background(), input)
	if err != nil {
		t.Fatalf("RunDailyBacktest() with warm-up error = %v", err)
	}
	if len(withWarmup.Daily) != 1 || len(withWarmup.DecisionOutcomes) != 1 ||
		withWarmup.Daily[0].TradeDate != "2026-01-06" ||
		withWarmup.DecisionOutcomes[0].DecisionDate != "2026-01-06" ||
		withWarmup.DecisionOutcomes[0].Status == string(StrategyEvaluationNotEvaluable) {
		t.Fatalf("warm-up must inform metrics but never enter the simulated ledger: %+v", withWarmup)
	}

	input.WarmupBars = nil
	withoutWarmup, err := backtester.RunDailyBacktest(context.Background(), input)
	if err != nil {
		t.Fatalf("RunDailyBacktest() without warm-up error = %v", err)
	}
	if len(withoutWarmup.Daily) != 1 ||
		withoutWarmup.DecisionOutcomes[0].Status != string(StrategyEvaluationNotEvaluable) {
		t.Fatalf("missing warm-up should affect metric evaluability only: %+v", withoutWarmup)
	}
}

func TestRunDailyBacktestRejectsWarmupInsideFormalRange(t *testing.T) {
	backtester := newTestStrategyBacktester(t)
	_, err := backtester.RunDailyBacktest(context.Background(), StrategyDailyBacktestInput{
		Version: testStrategyVersion(strategy.CombineAll), SecurityID: testStrategySecurityID,
		StartDate: "2026-01-06", EndDate: "2026-01-06", SystemAsOf: testStrategySystemAsOf,
		WarmupBars: []StrategyDailyBar{{TradeDate: "2026-01-06", Close: "10", QualityStatus: "valid"}},
		Bars:       []StrategyDailyBar{{TradeDate: "2026-01-06", Open: "10", Close: "10", QualityStatus: "valid"}},
		Config: quantbacktest.Config{
			InitialCash: "100000", TradeUnit: 100, BuyFeeRate: "0.0003",
			SellFeeRate: "0.0003", SellTaxRate: "0.001", SlippageRate: "0.001", MinimumFee: "5",
		},
	})
	if !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("warm-up overlapping the formal range should be rejected, got %v", err)
	}
}
