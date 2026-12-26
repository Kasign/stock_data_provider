package application

import (
	"fmt"
	"testing"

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
