// Package stagecontract 只定义 Quant 对 Researchflow 等消费者公开的 Stage 身份契约。
// Adapter、Output DTO、Validator 和 Data Snapshot 创建 Port 均由 Quant 模块内部或 Quant Contract 管理。
package stagecontract

import quantstage "example.com/stock-analysis-flow/internal/quant/stage"

const (
	SMA20StageCode                               = quantstage.SMA20StageCode
	SMA20OutputType                              = quantstage.SMA20OutputType
	SMA20SchemaVersion                           = quantstage.SMA20SchemaVersion
	FactorStageCode                              = quantstage.FactorStageCode
	FactorOutputType                             = quantstage.FactorOutputType
	FactorSchemaVersion                          = quantstage.FactorSchemaVersion
	TrendStageCode                               = quantstage.TrendStageCode
	TrendOutputType                              = quantstage.TrendOutputType
	TrendSchemaVersion                           = quantstage.TrendSchemaVersion
	RiskStageCode                                = quantstage.RiskStageCode
	RiskOutputType                               = quantstage.RiskOutputType
	RiskSchemaVersion                            = quantstage.RiskSchemaVersion
	DailyBacktestStageCode                       = quantstage.DailyBacktestStageCode
	DailyBacktestOutputType                      = quantstage.DailyBacktestOutputType
	DailyBacktestSchemaVersion                   = quantstage.DailyBacktestSchemaVersion
	StrategyEvaluationStageCode                  = quantstage.StrategyEvaluationStageCode
	StrategyEvaluationOutputType                 = quantstage.StrategyEvaluationOutputType
	StrategyEvaluationSchemaVersion              = quantstage.StrategyEvaluationSchemaVersion
	FactorResearchStageCode                      = quantstage.FactorResearchStageCode
	FactorResearchOutputType                     = quantstage.FactorResearchOutputType
	FactorResearchSchemaVersion                  = quantstage.FactorResearchSchemaVersion
	FactorResearchStageOutputSchemaVersion       = quantstage.FactorResearchStageOutputSchemaVersion
	FactorResearchSeriesStageCode                = quantstage.FactorResearchSeriesStageCode
	FactorResearchSeriesOutputType               = quantstage.FactorResearchSeriesOutputType
	FactorResearchSeriesSchemaVersion            = quantstage.FactorResearchSeriesSchemaVersion
	FactorResearchSeriesStageOutputSchemaVersion = quantstage.FactorResearchSeriesStageOutputSchemaVersion
)
