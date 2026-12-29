// Package stagecontract 只定义 Quant 对 Researchflow 等消费者公开的 Stage 身份契约。
// Adapter、Output DTO、Validator 和 Data Snapshot 创建 Port 均由 Quant 模块内部或 Quant Contract 管理。
package stagecontract

import quantstage "example.com/stock-analysis-flow/internal/quant/stage"

const (
	SMA20StageCode                               = quantstage.SMA20StageCode
	SMA20OutputType                              = quantstage.SMA20OutputType
	FactorStageCode                              = quantstage.FactorStageCode
	FactorOutputType                             = quantstage.FactorOutputType
	TrendStageCode                               = quantstage.TrendStageCode
	TrendOutputType                              = quantstage.TrendOutputType
	RiskStageCode                                = quantstage.RiskStageCode
	RiskOutputType                               = quantstage.RiskOutputType
	DailyBacktestStageCode                       = quantstage.DailyBacktestStageCode
	DailyBacktestOutputType                      = quantstage.DailyBacktestOutputType
	StrategyEvaluationStageCode                  = quantstage.StrategyEvaluationStageCode
	StrategyEvaluationOutputType                 = quantstage.StrategyEvaluationOutputType
	FactorResearchStageCode                      = quantstage.FactorResearchStageCode
	FactorResearchOutputType                     = quantstage.FactorResearchOutputType
	FactorResearchSeriesStageCode                = quantstage.FactorResearchSeriesStageCode
	FactorResearchSeriesOutputType               = quantstage.FactorResearchSeriesOutputType
)
