// Package stagecontract 定义 Quant 对其他模块公开的 Stage 身份契约。
// 所有常量与校验器以 alias 方式转发到 quant/stage 的冻结定义，保证单一权威：
// 值仍由 quant/stage 维护，公开消费者不复制定义。
package stagecontract

import (
	"encoding/json"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
)

const (
	SMA20StageCode     = quantstage.SMA20StageCode
	SMA20OutputType    = quantstage.SMA20OutputType
	SMA20SchemaVersion = quantstage.SMA20SchemaVersion

	FactorStageCode     = quantstage.FactorStageCode
	FactorOutputType    = quantstage.FactorOutputType
	FactorSchemaVersion = quantstage.FactorSchemaVersion

	TrendStageCode     = quantstage.TrendStageCode
	TrendOutputType    = quantstage.TrendOutputType
	TrendSchemaVersion = quantstage.TrendSchemaVersion

	RiskStageCode     = quantstage.RiskStageCode
	RiskOutputType    = quantstage.RiskOutputType
	RiskSchemaVersion = quantstage.RiskSchemaVersion

	QuantPurposeCode  = quantstage.QuantPurposeCode
	QuantProviderCode = quantstage.QuantProviderCode

	SMA20PurposeCode  = quantstage.SMA20PurposeCode
	SMA20ProviderCode = quantstage.SMA20ProviderCode
)

// Stage 输出 DTO 与适配器的公开别名（定义仍由 quant/stage 维护）。
type (
	SMA20Output  = quantstage.SMA20Output
	FactorOutput = quantstage.FactorOutput
	TrendOutput  = quantstage.TrendOutput
	RiskOutput   = quantstage.RiskOutput

	SMA20Adapter  = quantstage.SMA20Adapter
	FactorAdapter = quantstage.FactorAdapter
	TrendAdapter  = quantstage.TrendAdapter
	RiskAdapter   = quantstage.RiskAdapter

	SnapshotCreateRequest               = quantstage.SnapshotCreateRequest
	SnapshotReferences                  = quantstage.SnapshotReferences
	DailyBarsCloseSeriesSnapshotCreator = quantstage.DailyBarsCloseSeriesSnapshotCreator
	TradingFactsSnapshotCreator         = quantstage.TradingFactsSnapshotCreator
	OrderBookSnapshotCreator            = quantstage.OrderBookSnapshotCreator
	LimitPoolSnapshotCreator            = quantstage.LimitPoolSnapshotCreator
)

// PayloadValidator 是 Stage 输出 Payload/QualitySummary 的公开校验函数类型。
type PayloadValidator func(json.RawMessage) error

// 校验器转发到 quant/stage 的权威实现。
var (
	ValidateSMA20OutputJSON          = quantstage.ValidateSMA20OutputJSON
	ValidateSMA20QualitySummaryJSON  = quantstage.ValidateSMA20QualitySummaryJSON
	ValidateFactorStageOutputJSON    = quantstage.ValidateFactorStageOutputJSON
	ValidateFactorQualitySummaryJSON = quantstage.ValidateFactorQualitySummaryJSON
	ValidateTrendStageOutputJSON     = quantstage.ValidateTrendStageOutputJSON
	ValidateTrendQualitySummaryJSON  = quantstage.ValidateTrendQualitySummaryJSON
	ValidateRiskStageOutputJSON      = quantstage.ValidateRiskStageOutputJSON
	ValidateRiskQualitySummaryJSON   = quantstage.ValidateRiskQualitySummaryJSON
)
