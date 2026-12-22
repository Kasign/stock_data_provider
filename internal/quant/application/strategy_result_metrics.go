package application

import (
	"fmt"

	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/result"
)

// NewStrategyMetricInputsFromResult 将已读取的 Quant Result Envelope 转成策略求值输入。
//
// 这个函数只做 DTO 转换，不负责授权，也不能单凭 Envelope 中的 AuthorizationRef
// 证明调用方有权读取结果。生产调用方必须先通过 Researchflow 的 Run/Stage 关联读取流程
// 取得 Result，再把该 Result 交给这里转换；不能把浏览器提交的 JSON 直接传进来。
//
// 当前只接受单证券 Indicator 和 Factor 结果。横截面研究、Trend、Risk 等结果不属于
// 单证券策略规则的指标来源，明确拒绝，避免从摘要或解释字段中猜测一个可比较数值。
func NewStrategyMetricInputsFromResult(envelope result.Envelope) ([]StrategyMetricInput, error) {
	if err := envelope.Validate(); err != nil {
		return nil, fmt.Errorf("%w: invalid Quant Result Envelope: %v", ErrStrategyEvaluationInput, err)
	}
	if envelope.Scope != "stock" || envelope.SecurityID == "" || envelope.TradeDate == "" {
		return nil, fmt.Errorf("%w: strategy evaluation requires a stock result with trade date", ErrStrategyEvaluationInput)
	}

	// Indicator Payload 已经携带统一 Metric DTO。逐项复制后附加 Envelope 的证券和交易日身份，
	// 不重新计算、不更改数值类型，也不把缺失值 null 转成零。
	switch payload := envelope.Payload.(type) {
	case result.IndicatorPayload:
		sourceMetrics := payload.Metrics()
		inputs := make([]StrategyMetricInput, 0, len(sourceMetrics))
		for _, source := range sourceMetrics {
			if err := source.Validate(); err != nil {
				return nil, fmt.Errorf("%w: invalid Indicator metric %q: %v", ErrStrategyEvaluationInput, source.MetricCode, err)
			}
			if source.SystemAsOf != envelope.SystemAsOf {
				return nil, fmt.Errorf("%w: Indicator metric %q PIT time differs from Envelope", ErrStrategyEvaluationInput, source.MetricCode)
			}
			inputs = append(inputs, StrategyMetricInput{
				ResultID:      envelope.ResultID,
				ResultType:    envelope.ResultType,
				SecurityID:    envelope.SecurityID,
				TradeDate:     envelope.TradeDate,
				SchemaVersion: envelope.PayloadSchemaVersion,
				Metric:        cloneStrategyMetric(source),
			})
		}
		return inputs, nil

	case result.FactorPayload:
		// Factor 使用 DecimalQuantMetric，沿用既有转换器保留十进制字符串精度。
		// CalculationVersion 来自指标自身；Payload Schema 则来自 Envelope，不从 Registry 猜测。
		input, err := NewStrategyMetricInputFromFactor(
			envelope.SecurityID,
			envelope.TradeDate,
			envelope.PayloadSchemaVersion,
			payload.Metric(),
		)
		if err != nil {
			return nil, err
		}
		input.ResultID = envelope.ResultID
		input.ResultType = envelope.ResultType
		input.ResultID = envelope.ResultID
		input.ResultType = envelope.ResultType
		if input.Metric.SystemAsOf != envelope.SystemAsOf {
			return nil, fmt.Errorf("%w: Factor metric PIT time differs from Envelope", ErrStrategyEvaluationInput)
		}
		return []StrategyMetricInput{input}, nil

	default:
		return nil, fmt.Errorf("%w: unsupported Quant Result payload %T", ErrStrategyEvaluationInput, envelope.Payload)
	}
}

// cloneStrategyMetric 复制 RawMessage 和 SampleCount 指针，避免策略输入与 Result Payload
// 共享可变内存；调用方修改输入对象时，不会反向改变已经读取的结果。
func cloneStrategyMetric(source metric.Metric) metric.Metric {
	cloned := source
	cloned.Value = append([]byte(nil), source.Value...)
	cloned.LowerBound = append([]byte(nil), source.LowerBound...)
	cloned.UpperBound = append([]byte(nil), source.UpperBound...)
	if source.SampleCount != nil {
		count := *source.SampleCount
		cloned.SampleCount = &count
	}
	return cloned
}
