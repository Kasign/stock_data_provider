package bootstrap

import (
	"encoding/json"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const (
	SMA20StageOutputRegistryVersion = "1.1.0"
	SMA20PayloadSchemaRef = "doc/quant/schema/QNT-CTR-005-sma20-stage-output-1.0.0.schema.json"
	SMA20QualitySchemaRef = "doc/quant/schema/QNT-CTR-005-sma20-quality-summary-1.0.0.schema.json"
	SMA20OutputType = quantstage.SMA20OutputType
	SMA20SchemaVersion = quantstage.SMA20SchemaVersion
	SMA20ProviderCode = quantstage.SMA20ProviderCode
	QuantProviderCode = quantstage.QuantProviderCode

	FactorStageOutputRegistryVersion = "1.3.0"
	FactorPayloadSchemaRef = "doc/quant/schema/QNT-CTR-003-factor-stage-output-1.0.0.schema.json"
	FactorQualitySchemaRef = "doc/quant/schema/QNT-CTR-003-factor-quality-summary-1.0.0.schema.json"
	FactorOutputType = quantstage.FactorOutputType
	FactorSchemaVersion = quantstage.FactorSchemaVersion

	TrendStageOutputRegistryVersion = "1.4.0"
	TrendPayloadSchemaRef = "doc/quant/schema/QNT-CTR-003-trend-stage-output-1.0.0.schema.json"
	TrendQualitySchemaRef = "doc/quant/schema/QNT-CTR-003-trend-quality-summary-1.0.0.schema.json"
	TrendOutputType = quantstage.TrendOutputType
	TrendSchemaVersion = quantstage.TrendSchemaVersion

	RiskStageOutputRegistryVersion = "1.9.0"
	RiskPayloadSchemaRef = "doc/quant/schema/QNT-CTR-003-risk-stage-output-3.0.0.schema.json"
	RiskQualitySchemaRef = "doc/quant/schema/QNT-CTR-003-risk-quality-summary-1.0.1.schema.json"
	RiskOutputType = quantstage.RiskOutputType
	RiskSchemaVersion = quantstage.RiskSchemaVersion
)

func NewSMA20StageOutputRegistry() (*stageoutput.Registry, error) {
	return stageoutput.NewRegistry(SMA20StageOutputRegistryVersion, []stageoutput.Entry{{
		StageCode: quantstage.SMA20StageCode,
		OutputType: quantstage.SMA20OutputType,
		SchemaVersion: quantstage.SMA20SchemaVersion,
		PayloadSchemaRef: SMA20PayloadSchemaRef,
		QualitySummarySchemaRef: SMA20QualitySchemaRef,
		PayloadValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateSMA20OutputJSON(value) }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateSMA20QualitySummaryJSON(value) }),
	}})
}

func NewFactorStageOutputRegistry() (*stageoutput.Registry, error) {
	return stageoutput.NewRegistry(FactorStageOutputRegistryVersion, []stageoutput.Entry{{
		StageCode: quantstage.FactorStageCode,
		OutputType: quantstage.FactorOutputType,
		SchemaVersion: quantstage.FactorSchemaVersion,
		PayloadSchemaRef: FactorPayloadSchemaRef,
		QualitySummarySchemaRef: FactorQualitySchemaRef,
		PayloadValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateFactorStageOutputJSON(value) }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateFactorQualitySummaryJSON(value) }),
	}})
}

func NewTrendStageOutputRegistry() (*stageoutput.Registry, error) {
	return stageoutput.NewRegistry(TrendStageOutputRegistryVersion, []stageoutput.Entry{{
		StageCode: quantstage.TrendStageCode,
		OutputType: quantstage.TrendOutputType,
		SchemaVersion: quantstage.TrendSchemaVersion,
		PayloadSchemaRef: TrendPayloadSchemaRef,
		QualitySummarySchemaRef: TrendQualitySchemaRef,
		PayloadValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateTrendStageOutputJSON(value) }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateTrendQualitySummaryJSON(value) }),
	}})
}

func NewRiskStageOutputRegistry() (*stageoutput.Registry, error) {
	return stageoutput.NewRegistry(RiskStageOutputRegistryVersion, []stageoutput.Entry{{
		StageCode: quantstage.RiskStageCode,
		OutputType: quantstage.RiskOutputType,
		SchemaVersion: quantstage.RiskSchemaVersion,
		PayloadSchemaRef: RiskPayloadSchemaRef,
		QualitySummarySchemaRef: RiskQualitySchemaRef,
		PayloadValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateRiskStageOutputJSON(value) }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateRiskQualitySummaryJSON(value) }),
	}})
}
