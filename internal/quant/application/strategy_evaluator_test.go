package application

import (
	"encoding/json"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/registry"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

const (
	testStrategySecurityID = "600000.SH"
	testStrategyTradeDate  = "2026-12-21"
	testStrategySystemAsOf = "2026-12-21T15:00:00Z"
)

func newTestStrategyEvaluator(t *testing.T) *StrategyEvaluator {
	t.Helper()
	metricRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		t.Fatalf("NewProductionRegistry() error = %v", err)
	}
	evaluator, err := NewStrategyEvaluator(metricRegistry)
	if err != nil {
		t.Fatalf("NewStrategyEvaluator() error = %v", err)
	}
	return evaluator
}

func testStrategyVersion(combination strategy.RuleCombination) strategy.Version {
	return strategy.Version{
		StrategyRef: "strategy_0123456789abcdef",
		Number:      3,
		Definition: strategy.Definition{
			Name:              "动量策略",
			RuleSetVersion:    "rules.v2",
			AlgorithmVersion:  StrategyEvaluatorAlgorithmVersion,
			ParameterSchema:   json.RawMessage(`{"type":"object"}`),
			DefaultParameters: json.RawMessage(`{}`),
			Rules:             json.RawMessage(`{"entry":{"combination":"` + string(combination) + `","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]}, "exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`),
		},
	}
}

func testStrategyMetric(value string) StrategyMetricInput {
	sampleCount := 21
	return StrategyMetricInput{
		SecurityID:    testStrategySecurityID,
		TradeDate:     testStrategyTradeDate,
		SchemaVersion: "1.0.0",
		Metric: metric.Metric{
			MetricCode:         "momentum_20d",
			Value:              json.RawMessage(`"` + value + `"`),
			Unit:               "ratio",
			Period:             "20d",
			SystemAsOf:         testStrategySystemAsOf,
			QualityStatus:      metric.QualityValid,
			MetricStatus:       metric.StatusAvailable,
			CalculationVersion: "1.0.0",
			SampleCount:        &sampleCount,
			LowerBound:         json.RawMessage("null"),
			UpperBound:         json.RawMessage("null"),
		},
	}
}

func testStrategyInput(metrics ...StrategyMetricInput) StrategyEvaluationInput {
	return StrategyEvaluationInput{
		SecurityID: testStrategySecurityID,
		TradeDate:  testStrategyTradeDate,
		SystemAsOf: testStrategySystemAsOf,
		Metrics:    metrics,
	}
}

func TestStrategyEvaluatorUsesExactDecimalAndReturnsStrategyVersion(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	result, err := evaluator.Evaluate(
		testStrategyVersion(strategy.CombineAll),
		testStrategyInput(testStrategyMetric("0.050000000001")),
	)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationMatched || result.StrategyVersion != 3 ||
		len(result.RuleResults) != 2 || result.EntryStatus != StrategyEvaluationMatched || result.ExitStatus != StrategyEvaluationMatched || result.RuleResults[0].Group != "entry" || result.RuleResults[1].Group != "exit" || result.RuleResults[0].Status != StrategyRuleMatched {
		t.Fatalf("unexpected strategy evaluation result: %+v", result)
	}
}

func TestStrategyEvaluatorReturnsIndependentEntryAndExitStatuses(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	version := testStrategyVersion(strategy.CombineAll)

	entryMatched, err := evaluator.Evaluate(version, testStrategyInput(testStrategyMetric("0.08")))
	if err != nil {
		t.Fatal(err)
	}
	if entryMatched.EntryStatus != StrategyEvaluationMatched ||
		entryMatched.ExitStatus != StrategyEvaluationMatched ||
		entryMatched.RuleResults[0].Group != "entry" ||
		entryMatched.RuleResults[1].Group != "exit" {
		t.Fatalf("entry and exit group results were not kept separate: %+v", entryMatched)
	}

	entryMissed, err := evaluator.Evaluate(version, testStrategyInput(testStrategyMetric("0.01")))
	if err != nil {
		t.Fatal(err)
	}
	if entryMissed.EntryStatus != StrategyEvaluationNotMatched ||
		entryMissed.ExitStatus != StrategyEvaluationMatched ||
		entryMissed.Status != StrategyEvaluationNotMatched {
		t.Fatalf("entry non-match must not be confused with exit non-match: %+v", entryMissed)
	}
}

func TestStrategyEvaluatorDoesNotTreatMissingMetricAsFalse(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	result, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAny), testStrategyInput())
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotEvaluable ||
		result.RuleResults[0].Reason != "metric_missing" {
		t.Fatalf("missing metric must remain not_evaluable even for any: %+v", result)
	}
}

func TestStrategyEvaluatorAllowsDegradedMetricAndPropagatesQuality(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	input := testStrategyMetric("0.08")
	input.Metric.QualityStatus = metric.QualityDegraded
	result, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationMatched ||
		result.RuleResults[0].Status != StrategyRuleMatched ||
		result.RuleResults[0].Actual != "0.08" ||
		result.RuleResults[0].Reason != "metric_quality_degraded" {
		t.Fatalf("degraded metric with a valid value must be evaluated and its quality disclosed: %+v", result)
	}
}

func TestStrategyEvaluatorRejectsVersionMismatchAsNotEvaluable(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	input := testStrategyMetric("0.08")
	input.Metric.CalculationVersion = "2.0.0"
	result, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotEvaluable ||
		result.RuleResults[0].Reason != "metric_version_mismatch" {
		t.Fatalf("version mismatch must not use the metric: %+v", result)
	}
}

func TestStrategyEvaluatorRejectsMixedPITIdentity(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	input := testStrategyMetric("0.08")
	input.TradeDate = "2026-12-20"
	if _, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input)); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("Evaluate() error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestStrategyEvaluatorRejectsDuplicateMetricInput(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	input := testStrategyMetric("0.08")
	if _, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input, input)); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("Evaluate() error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestStrategyEvaluatorRejectsThresholdBeyondRegistryPrecision(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.0500000000001"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`)
	result, err := evaluator.Evaluate(version, testStrategyInput(testStrategyMetric("0.08")))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotEvaluable ||
		result.RuleResults[0].Reason != "threshold_precision_exceeded" {
		t.Fatalf("threshold beyond Registry precision must not be rounded: %+v", result)
	}
}

func TestStrategyEvaluatorDoesNotExposeTrendInternalMomentum60Metric(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_60d_up","metric_code":"momentum_60d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`)
	input := testStrategyMetric("0.08")
	input.Metric.MetricCode = "momentum_60d"
	input.Metric.SampleCount = intPointer(61)
	result, err := evaluator.Evaluate(version, testStrategyInput(input))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotEvaluable ||
		result.RuleResults[0].Reason != "metric_not_strategy_supported" {
		t.Fatalf("Trend internal metric must not be exposed as a strategy input: %+v", result)
	}
}

func intPointer(value int) *int {
	return &value
}

func TestStrategyEvaluatorAppliesAllAndAnyOnlyToEvaluableRules(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	secondMetric := testStrategyMetric("0.01")
	secondMetric.Metric.MetricCode = "momentum_5d"
	secondMetric.Metric.Period = "5d"
	sampleCount := 6
	secondMetric.Metric.SampleCount = &sampleCount

	makeVersion := func(combination strategy.RuleCombination) strategy.Version {
		version := testStrategyVersion(combination)
		version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"` + string(combination) + `","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"},{"rule_id":"momentum_5d_up","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]}, "exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`)
		return version
	}
	input := testStrategyInput(testStrategyMetric("0.08"), secondMetric)

	allResult, err := evaluator.Evaluate(makeVersion(strategy.CombineAll), input)
	if err != nil {
		t.Fatalf("Evaluate(all) error = %v", err)
	}
	if allResult.Status != StrategyEvaluationNotMatched {
		t.Fatalf("all combination status = %s, want not_matched", allResult.Status)
	}

	anyResult, err := evaluator.Evaluate(makeVersion(strategy.CombineAny), input)
	if err != nil {
		t.Fatalf("Evaluate(any) error = %v", err)
	}
	if anyResult.Status != StrategyEvaluationMatched {
		t.Fatalf("any combination status = %s, want matched", anyResult.Status)
	}

	// any 已有一条规则命中时，其他规则缺失不应推翻已确定的匹配结果。
	// 缺失仍保留在单条规则结果中，方便用户知道哪些条件没有证据。
	anyWithMissing, err := evaluator.Evaluate(makeVersion(strategy.CombineAny), testStrategyInput(testStrategyMetric("0.08")))
	if err != nil {
		t.Fatalf("Evaluate(any with missing input) error = %v", err)
	}
	if anyWithMissing.Status != StrategyEvaluationMatched ||
		anyWithMissing.RuleResults[0].Status != StrategyRuleMatched ||
		anyWithMissing.RuleResults[1].Status != StrategyRuleNotEvaluable {
		t.Fatalf("any with one matched and one missing rule = %+v, want matched with per-rule missing status", anyWithMissing)
	}

	// any 没有命中且另有规则缺失时，不能把未知条件当成不匹配。
	anyUnknown, err := evaluator.Evaluate(
		makeVersion(strategy.CombineAny),
		testStrategyInput(testStrategyMetric("0.01")),
	)
	if err != nil {
		t.Fatalf("Evaluate(any with non-match and missing input) error = %v", err)
	}
	if anyUnknown.Status != StrategyEvaluationNotEvaluable ||
		anyUnknown.RuleResults[0].Status != StrategyRuleNotMatched ||
		anyUnknown.RuleResults[1].Status != StrategyRuleNotEvaluable {
		t.Fatalf("any with non-match and missing rule = %+v, want not_evaluable", anyUnknown)
	}

	// all 必须每条规则都满足；有一条缺失时，即使另一条命中也不能判定整体匹配。
	allWithMissing, err := evaluator.Evaluate(
		makeVersion(strategy.CombineAll),
		testStrategyInput(testStrategyMetric("0.08")),
	)
	if err != nil {
		t.Fatalf("Evaluate(all with missing input) error = %v", err)
	}
	if allWithMissing.Status != StrategyEvaluationNotEvaluable {
		t.Fatalf("all with missing input status = %s, want not_evaluable", allWithMissing.Status)
	}
}

func TestStrategyEvaluatorAcceptsPublishedFactorDecimalPayloadWithoutFloatConversion(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	value := "0.050000000001"
	source := factor.DecimalQuantMetric{
		MetricCode:         "momentum_20d",
		Value:              &value,
		Unit:               "ratio",
		Period:             "20d",
		SystemAsOf:         testStrategySystemAsOf,
		QualityStatus:      factor.QualityValid,
		MetricStatus:       factor.StatusAvailable,
		CalculationVersion: "1.0.0",
		SampleCount:        21,
	}
	input, err := newStrategyMetricInputFromFactor(testStrategySecurityID, testStrategyTradeDate, "1.0.0", source)
	if err != nil {
		t.Fatalf("newStrategyMetricInputFromFactor() error = %v", err)
	}
	if string(input.Metric.Value) != `"0.050000000001"` {
		t.Fatalf("factor decimal value changed during conversion: %s", input.Metric.Value)
	}
	result, err := evaluator.Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationMatched {
		t.Fatalf("factor metric evaluation status = %s, want matched", result.Status)
	}
}

func TestStrategyMetricFactorConversionPreservesUnavailableNull(t *testing.T) {
	source := factor.DecimalQuantMetric{
		MetricCode:         "momentum_20d",
		Unit:               "ratio",
		Period:             "20d",
		SystemAsOf:         testStrategySystemAsOf,
		QualityStatus:      factor.QualityValid,
		MetricStatus:       factor.StatusInsufficientData,
		CalculationVersion: "1.0.0",
		SampleCount:        20,
	}
	input, err := newStrategyMetricInputFromFactor(testStrategySecurityID, testStrategyTradeDate, "1.0.0", source)
	if err != nil {
		t.Fatalf("newStrategyMetricInputFromFactor() error = %v", err)
	}
	if string(input.Metric.Value) != "null" {
		t.Fatalf("unavailable Factor value = %s, want null", input.Metric.Value)
	}
	result, err := newTestStrategyEvaluator(t).Evaluate(testStrategyVersion(strategy.CombineAll), testStrategyInput(input))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotEvaluable ||
		result.RuleResults[0].Reason != "metric_not_available" {
		t.Fatalf("insufficient Factor data must remain not_evaluable: %+v", result)
	}
}

func TestStrategyEvaluatorAllReturnsNotMatchedWhenKnownFalseAndOtherRuleMissing(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"},{"rule_id":"momentum_5d_up","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`)
	result, err := evaluator.Evaluate(version, testStrategyInput(testStrategyMetric("0.01")))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != StrategyEvaluationNotMatched ||
		result.EntryStatus != StrategyEvaluationNotMatched ||
		result.ExitStatus != StrategyEvaluationMatched ||
		result.RuleResults[0].Status != StrategyRuleNotMatched ||
		result.RuleResults[1].Status != StrategyRuleNotEvaluable {
		t.Fatalf("a known false rule determines an all group despite another missing metric: %+v", result)
	}
}

func TestStrategyEvaluatorOverallStatusDoesNotHideUnknownRuleGroup(t *testing.T) {
	evaluator := newTestStrategyEvaluator(t)
	version := testStrategyVersion(strategy.CombineAll)
	version.Definition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry_known_false","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_missing","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0.1"}]}}`)

	// 入场组已确定不匹配，但退出组缺少指标；总体质量不能把未知信息压成普通未命中。
	result, err := evaluator.Evaluate(version, testStrategyInput(testStrategyMetric("0.01")))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.EntryStatus != StrategyEvaluationNotMatched ||
		result.ExitStatus != StrategyEvaluationNotEvaluable ||
		result.Status != StrategyEvaluationNotEvaluable ||
		len(result.RuleResults) != 2 ||
		result.RuleResults[1].Reason != "metric_missing" {
		t.Fatalf("overall status hid an unevaluable rule group: %+v", result)
	}
}
