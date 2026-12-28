package bootstrap

import (
	"encoding/json"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	SMA20StageOutputRegistryVersion = "1.1.0"
	SMA20PayloadSchemaRef           = "doc/quant/schema/QNT-CTR-005-sma20-stage-output-1.0.0.schema.json"
	SMA20QualitySchemaRef           = "doc/quant/schema/QNT-CTR-005-sma20-quality-summary-1.0.0.schema.json"
	SMA20OutputType                 = quantstage.SMA20OutputType
	SMA20SchemaVersion              = quantstage.SMA20SchemaVersion

	FactorStageOutputRegistryVersion = "2.0.0"
	FactorPayloadSchemaRef           = "doc/quant/schema/QNT-CTR-003-factor-stage-output-2.0.0.schema.json"
	FactorQualitySchemaRef           = "doc/quant/schema/QNT-CTR-003-factor-quality-summary-2.0.0.schema.json"
	FactorOutputType                 = quantstage.FactorOutputType
	FactorSchemaVersion              = quantstage.FactorSchemaVersion

	TrendStageOutputRegistryVersion = "1.4.0"
	TrendPayloadSchemaRef           = "doc/quant/schema/QNT-CTR-003-trend-stage-output-1.0.0.schema.json"
	TrendQualitySchemaRef           = "doc/quant/schema/QNT-CTR-003-trend-quality-summary-1.0.0.schema.json"
	TrendOutputType                 = quantstage.TrendOutputType
	TrendSchemaVersion              = quantstage.TrendSchemaVersion

	RiskStageOutputRegistryVersion = "2.0.1"
	RiskPayloadSchemaRef           = "doc/quant/schema/quant-risk-stage-output-4.0.0.schema.json"
	RiskQualitySchemaRef           = "doc/quant/schema/quant-risk-quality-summary-1.0.2.schema.json"
	RiskOutputType                 = quantstage.RiskOutputType
	RiskSchemaVersion              = quantstage.RiskSchemaVersion

	FactorResearchOutputRegistryVersion       = "1.0.1"
	FactorResearchPayloadSchemaRef            = "doc/quant/schema/quant-factor-research-stage-output-1.0.0.schema.json"
	FactorResearchQualitySchemaRef            = "doc/quant/schema/quant-factor-research-quality-summary-1.0.0.schema.json"
	FactorResearchSeriesOutputRegistryVersion = "1.0.2"
	FactorResearchSeriesPayloadSchemaRef      = "doc/quant/schema/quant-factor-research-series-stage-output-1.0.0.schema.json"
	FactorResearchSeriesQualitySchemaRef      = "doc/quant/schema/quant-factor-research-series-quality-summary-1.0.0.schema.json"
)

// 这些内部函数构造 Quant Stage 输出契约；统一由 NewResearchflowCapabilities 发布。

func sma20StageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: SMA20StageOutputRegistryVersion,
		Entries: []stageport.OutputEntry{{
			StageCode: quantstage.SMA20StageCode, OutputType: quantstage.SMA20OutputType,
			SchemaVersion:    quantstage.SMA20SchemaVersion,
			PayloadSchemaRef: SMA20PayloadSchemaRef, QualitySummarySchemaRef: SMA20QualitySchemaRef,
			PayloadValidator:        stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateSMA20OutputJSON(value) }),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateSMA20QualitySummaryJSON(value) }),
		}},
	}
}

func factorStageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: FactorStageOutputRegistryVersion,
		Entries: []stageport.OutputEntry{{
			StageCode: quantstage.FactorStageCode, OutputType: quantstage.FactorOutputType,
			SchemaVersion:    quantstage.FactorBatchSchemaVersion,
			PayloadSchemaRef: FactorPayloadSchemaRef, QualitySummarySchemaRef: FactorQualitySchemaRef,
			PayloadValidator:        stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateFactorBatchOutputJSON(value) }),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateFactorBatchQualitySummaryJSON(value) }),
		}},
	}
}

func trendStageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: TrendStageOutputRegistryVersion,
		Entries: []stageport.OutputEntry{{
			StageCode: quantstage.TrendStageCode, OutputType: quantstage.TrendOutputType,
			SchemaVersion:    quantstage.TrendSchemaVersion,
			PayloadSchemaRef: TrendPayloadSchemaRef, QualitySummarySchemaRef: TrendQualitySchemaRef,
			PayloadValidator:        stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateTrendStageOutputJSON(value) }),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateTrendQualitySummaryJSON(value) }),
		}},
	}
}

func riskStageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: RiskStageOutputRegistryVersion,
		Entries: []stageport.OutputEntry{{
			StageCode: quantstage.RiskStageCode, OutputType: quantstage.RiskOutputType,
			SchemaVersion:    quantstage.RiskSchemaVersion,
			PayloadSchemaRef: RiskPayloadSchemaRef, QualitySummarySchemaRef: RiskQualitySchemaRef,
			PayloadValidator:        stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateRiskStageOutputJSON(value) }),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error { return quantstage.ValidateRiskQualitySummaryJSON(value) }),
		}},
	}
}

func factorResearchStageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{Version: FactorResearchOutputRegistryVersion, Entries: []stageport.OutputEntry{{
		StageCode: quantstage.FactorResearchStageCode, OutputType: quantstage.FactorResearchOutputType,
		SchemaVersion:    quantstage.FactorResearchStageOutputSchemaVersion,
		PayloadSchemaRef: FactorResearchPayloadSchemaRef, QualitySummarySchemaRef: FactorResearchQualitySchemaRef,
		PayloadValidator:        quantstage.ValidateFactorResearchStageOutputJSON,
		QualitySummaryValidator: quantstage.ValidateFactorResearchQualitySummaryJSON,
	}}}
}

func factorResearchSeriesStageOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{Version: FactorResearchSeriesOutputRegistryVersion, Entries: []stageport.OutputEntry{{
		StageCode: quantstage.FactorResearchSeriesStageCode, OutputType: quantstage.FactorResearchSeriesOutputType,
		SchemaVersion:    quantstage.FactorResearchSeriesStageOutputSchemaVersion,
		PayloadSchemaRef: FactorResearchSeriesPayloadSchemaRef, QualitySummarySchemaRef: FactorResearchSeriesQualitySchemaRef,
		PayloadValidator:        quantstage.ValidateFactorResearchSeriesStageOutputJSON,
		QualitySummaryValidator: quantstage.ValidateFactorResearchSeriesQualitySummaryJSON,
	}}}
}
