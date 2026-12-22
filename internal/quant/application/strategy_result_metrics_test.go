package application

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
	"example.com/stock-analysis-flow/internal/quant/trend"
)

func TestStrategyMetricInputsFromIndicatorResultPreservesMetricValuesAndIdentity(t *testing.T) {
	sampleCount := 20
	sourceMetric := metric.Metric{
		MetricCode: "sma", Value: json.RawMessage(`"12.345678901234"`),
		Unit: "CNY/share", Period: "20d", SystemAsOf: testStrategySystemAsOf,
		QualityStatus: metric.QualityValid, MetricStatus: metric.StatusAvailable,
		CalculationVersion: "sma20-decimal-exact-v1", SampleCount: &sampleCount,
		LowerBound: json.RawMessage("null"), UpperBound: json.RawMessage("null"),
	}
	payload, err := result.NewIndicatorPayload("sma", []metric.Metric{sourceMetric})
	if err != nil {
		t.Fatal(err)
	}
	envelope := buildStrategyTestEnvelope(t, "indicator", "1.0.0", "sma20-decimal-exact-v1", "20d", "completed", payload)
	inputs, err := NewStrategyMetricInputsFromResult(envelope)
	if err != nil {
		t.Fatalf("NewStrategyMetricInputsFromResult() error = %v", err)
	}
	if len(inputs) != 1 || inputs[0].SecurityID != testStrategySecurityID ||
		inputs[0].TradeDate != testStrategyTradeDate || inputs[0].SchemaVersion != "1.0.0" ||
		inputs[0].Metric.MetricCode != "sma" || inputs[0].ResultID != envelope.ResultID ||
		inputs[0].ResultType != "indicator" || string(inputs[0].Metric.Value) != "12.345678901234" {
		t.Fatalf("converted Indicator input lost source identity or exact value: %+v", inputs)
	}

	// 转换结果与 Envelope Payload 必须隔离，避免后续修改污染已读取的证据。
	inputs[0].Metric.Value[0] = '9'
	if got := payload.Metrics()[0].Value; string(got) != "12.345678901234" {
		t.Fatalf("converted input shares mutable Payload memory: %s", got)
	}
}

func TestStrategyMetricInputsFromFactorResultPreservesDecimalAndNull(t *testing.T) {
	value := "0.050000000001"
	source := factor.DecimalQuantMetric{
		MetricCode: "momentum_20d", Value: &value, Unit: "ratio", Period: "20d",
		SystemAsOf: testStrategySystemAsOf, QualityStatus: factor.QualityValid,
		MetricStatus: factor.StatusAvailable, CalculationVersion: "1.0.0", SampleCount: 21,
	}
	payload, err := result.NewFactorPayload(source)
	if err != nil {
		t.Fatal(err)
	}
	envelope := buildStrategyTestEnvelope(t, "factor", "1.0.0", "1.0.0", "20d", "completed", payload)
	inputs, err := NewStrategyMetricInputsFromResult(envelope)
	if err != nil {
		t.Fatalf("NewStrategyMetricInputsFromResult() error = %v", err)
	}
	if len(inputs) != 1 || inputs[0].ResultID != envelope.ResultID ||
		inputs[0].ResultType != "factor" || string(inputs[0].Metric.Value) != `"0.050000000001"` {
		t.Fatalf("Factor decimal value changed: %+v", inputs)
	}
	// 求值结果也要保留原始 Result ID，便于按规则回查实际使用的证据。
	evaluator := newTestStrategyEvaluator(t)
	evaluation, err := evaluator.Evaluate(
		testStrategyVersion(strategy.CombineAll),
		testStrategyInput(inputs...),
	)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if len(evaluation.RuleResults) != 1 || evaluation.RuleResults[0].ResultID != envelope.ResultID ||
		evaluation.RuleResults[0].ResultType != "factor" {
		t.Fatalf("rule result lost source Result ID: %+v", evaluation.RuleResults)
	}

	// 样本不足时必须保留 null；不能把无值指标伪装成 0。
	source.Value = nil
	source.MetricStatus = factor.StatusInsufficientData
	source.SampleCount = 20
	unavailable, err := result.NewFactorPayload(source)
	if err != nil {
		t.Fatal(err)
	}
	unavailableEnvelope := buildStrategyTestEnvelope(t, "factor", "1.0.0", "1.0.0", "20d", "insufficient_data", unavailable)
	unavailableInputs, err := NewStrategyMetricInputsFromResult(unavailableEnvelope)
	if err != nil {
		t.Fatalf("convert unavailable Factor result: %v", err)
	}
	if len(unavailableInputs) != 1 || string(unavailableInputs[0].Metric.Value) != "null" ||
		unavailableInputs[0].Metric.MetricStatus != metric.StatusInsufficientData {
		t.Fatalf("unavailable Factor evidence was changed: %+v", unavailableInputs)
	}
}

func TestStrategyMetricInputsFromResultRejectsNonStockAndUnsupportedPayload(t *testing.T) {
	payload, err := result.NewTrendPayload(trend.Result{
		TrendCode: "price_trend", Direction: trend.DirectionUnknown, Phase: trend.PhaseEmerging,
		Period: "20d", EvidenceMetrics: []metric.Metric{}, ConflictRefs: []string{},
		QualityStatus: trend.QualityValid, SystemAsOf: testStrategySystemAsOf,
		AlgorithmVersion: "trend-algorithm.v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope := buildStrategyTestEnvelope(t, "trend", "1.0.0", "trend-algorithm.v1", "20d", "completed", payload)
	if _, err := NewStrategyMetricInputsFromResult(envelope); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("unsupported Trend payload error = %v, want ErrStrategyEvaluationInput", err)
	}

	factorValue := "0.1"
	factorMetric := factor.DecimalQuantMetric{
		MetricCode: "momentum_20d", Value: &factorValue, Unit: "ratio", Period: "20d",
		SystemAsOf: testStrategySystemAsOf, QualityStatus: factor.QualityValid,
		MetricStatus: factor.StatusAvailable, CalculationVersion: "1.0.0", SampleCount: 21,
	}
	factorPayload, err := result.NewFactorPayload(factorMetric)
	if err != nil {
		t.Fatal(err)
	}
	stockEnvelope := buildStrategyTestEnvelope(t, "factor", "1.0.0", "1.0.0", "20d", "completed", factorPayload)
	stockEnvelope.Scope = "market"
	if _, err := NewStrategyMetricInputsFromResult(stockEnvelope); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("non-stock result error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func buildStrategyTestEnvelope(
	t *testing.T, resultType, payloadSchema, algorithmVersion, period, resultStatus string, payload result.Payload,
) result.Envelope {
	t.Helper()
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	asOf, err := time.Parse(time.RFC3339Nano, testStrategySystemAsOf)
	if err != nil {
		t.Fatal(err)
	}
	source, err := manifest.BuildWithPayload(manifest.Input{
		ResultType: resultType, Scope: "stock", SecurityID: testStrategySecurityID,
		TradeDate: testStrategyTradeDate, Period: period, QualityStatus: "valid",
		ResultStatus: resultStatus, SchemaVersion: result.EnvelopeSchemaVersion,
		PayloadSchemaVersion: payloadSchema, AlgorithmVersion: algorithmVersion,
		ParameterFingerprint: "sha256:strategy-result-fixture",
		SystemAsOf:           asOf, InputSnapshotRefs: []string{"snapshot:strategy-fixture"},
	}, payloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := result.BuildEnvelope(source, "authorization-ref:trusted-reader", payload)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}
