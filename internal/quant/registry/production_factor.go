package registry

import "encoding/json"

// 首批 Close-only 比率因子的生产 Registry Entry。
// 精度策略由 Precision 明确声明：固定 scale=12、half-even 舍入及对应容差。
const (
	ProductionFactorUnit = "ratio"

	ProductionMADistanceCode         = "ma20_distance"
	ProductionMADistanceCountingRule = "Count 20 consecutive valid close bars in the window; result is one ratio."

	ProductionMomentum5Code         = "momentum_5d"
	ProductionMomentum5CountingRule = "Count 6 consecutive valid close bars (base plus latest); result is one ratio."

	ProductionMomentum20Code         = "momentum_20d"
	ProductionMomentum20CountingRule = "Count 21 consecutive valid close bars (base plus latest); result is one ratio."

	// momentum_60d 暂不进入 Factor Facade 的公开结果契约，仅供 Trend Facade 使用。
	ProductionMomentum60Code         = "momentum_60d"
	ProductionMomentum60CountingRule = "Count 61 consecutive valid close bars (base plus latest); result is one ratio."

	productionFactorTolerance = "\"0.000000000001\""
)

const productionFactorParametersSchema = "{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"$id\":\"urn:kasign:quant:factor\",\"type\":\"object\",\"additionalProperties\":false,\"maxProperties\":0}"

// productionFactorEntries 返回当前比率因子的定义；各项共享精度规则但保留独立 Code 和样本口径。
func productionFactorEntries() []Entry {
	definitions := []struct {
		code         string
		countingRule string
	}{
		{ProductionMADistanceCode, ProductionMADistanceCountingRule},
		{ProductionMomentum5Code, ProductionMomentum5CountingRule},
		{ProductionMomentum20Code, ProductionMomentum20CountingRule},
		{ProductionMomentum60Code, ProductionMomentum60CountingRule},
	}
	entries := make([]Entry, 0, len(definitions))
	for _, definition := range definitions {
		entries = append(entries, Entry{
			Code:      definition.code,
			ValueType: ValueTypeDecimalString,
			Unit:      ProductionFactorUnit,
			Precision: Precision{
				MaxIntegerDigits: 128, MaxFractionDigits: 12,
				RoundingMode: "half_even", Tolerance: json.RawMessage(productionFactorTolerance),
			},
			Range: NumericRange{Unbounded: true},
			InputRequirements: []InputRequirement{{
				Fields: []string{"close"}, Interval: "1d", Adjustment: "none",
				PIT: true, Quality: []string{"valid"}, RequiresSnapshot: true,
			}},
			ParametersSchema: json.RawMessage(productionFactorParametersSchema),
			QualityPolicy: QualityPolicy{
				MinimumCoverage: 1, MissingHandling: "reject",
				QualityStates:         []string{"valid", "degraded"},
				UnavailableConditions: []string{"insufficient_data"},
			},
			SampleCount: SampleCountPolicy{
				RequiredInMetric: true, Unit: "bar", CountingRule: definition.countingRule,
			},
			SupportsInterval: false,
		})
	}
	return entries
}

// registerProductionDecimalFactors 注册全部当前 Decimal Factor 定义。
func registerProductionDecimalFactors(registry *Registry) error {
	for _, entry := range productionFactorEntries() {
		if err := registry.Register(entry); err != nil {
			return err
		}
	}
	return nil
}
