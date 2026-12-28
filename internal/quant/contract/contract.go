// Package contract 定义 Quant 对其他模块公开的 Application Port 聚合。
// DTO、Port 与错误类型以 alias 指向各自权威包；本包不复制其底层类型定义。
package contract

import (
	"context"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
	quantresearchdata "example.com/stock-analysis-flow/internal/quant/researchdata"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
)

// Research Data Snapshot 是 Data-owned PIT 面板的 Quant 公开契约。
type (
	ResearchDataSnapshotRequest          = quantresearchdata.ResearchDataSnapshotRequest
	ResearchDataSnapshotReferences       = quantresearchdata.ResearchDataSnapshotReferences
	ResearchDataSnapshotReadRequest      = quantresearchdata.ResearchDataSnapshotReadRequest
	ResearchDataSnapshot                 = quantresearchdata.ResearchDataSnapshot
	ResearchDataSnapshotCreator          = quantresearchdata.ResearchDataSnapshotCreator
	ResearchDataSnapshotReader           = quantresearchdata.ResearchDataSnapshotReader
	ResearchDataSnapshotBatchRequest     = quantresearchdata.ResearchDataSnapshotBatchRequest
	ResearchDataSnapshotBatchReferences  = quantresearchdata.ResearchDataSnapshotBatchReferences
	ResearchDataSnapshotBatchReadRequest = quantresearchdata.ResearchDataSnapshotBatchReadRequest
	ResearchDataSnapshotBatch            = quantresearchdata.ResearchDataSnapshotBatch
	ResearchDataSnapshotBatchCreator     = quantresearchdata.ResearchDataSnapshotBatchCreator
	ResearchDataSnapshotBatchReader      = quantresearchdata.ResearchDataSnapshotBatchReader
	ResearchUniverseKind                 = quantresearchdata.ResearchUniverseKind
	ResearchUniverseSpec                 = quantresearchdata.ResearchUniverseSpec
	ResearchUniverseMembership           = quantresearchdata.ResearchUniverseMembership
	ResearchSecurityPanel                = quantresearchdata.ResearchSecurityPanel
	ResearchDailyBar                     = quantresearchdata.ResearchDailyBar
	ResearchDecimalEvidence              = quantresearchdata.ResearchDecimalEvidence
)

const (
	ResearchDataPurposeCode                        = quantresearchdata.ResearchDataPurposeCode
	ResearchDataSnapshotPayloadKind                = quantresearchdata.ResearchDataSnapshotPayloadKind
	ResearchDataSnapshotBatchPayloadKind           = quantresearchdata.ResearchDataSnapshotBatchPayloadKind
	ResearchDataSnapshotBatchManifestSchemaVersion = quantresearchdata.ResearchDataSnapshotBatchManifestSchemaVersion
	ResearchDataSnapshotBatchPayloadSchemaVersion  = quantresearchdata.ResearchDataSnapshotBatchPayloadSchemaVersion
	ResearchUniverseExplicitSymbols                = quantresearchdata.ResearchUniverseExplicitSymbols
)

// Data Snapshot 端口与 DTO。
type (
	CloseSeriesSnapshotReader   = quantapplication.CloseSeriesSnapshotReader
	CloseSeriesBar              = quantapplication.CloseSeriesBar
	CloseSeriesSource           = quantapplication.CloseSeriesSource
	CloseSeriesCoverageEvidence = quantapplication.CloseSeriesCoverageEvidence
	CloseSeriesSnapshot         = quantapplication.CloseSeriesSnapshot
)

type RiskDecisionIDGenerator = quantapplication.RiskDecisionIDGenerator

type (
	TradingFactsReader     = quantapplication.TradingFactsReader
	TradingFact            = quantapplication.TradingFact
	TradingFactsSnapshot   = quantapplication.TradingFactsSnapshot
	OrderBookFactsReader   = quantapplication.OrderBookFactsReader
	OrderBookFactsSnapshot = quantapplication.OrderBookFactsSnapshot
	LimitPoolFactsReader   = quantapplication.LimitPoolFactsReader
	LimitPoolFactsSnapshot = quantapplication.LimitPoolFactsSnapshot
)

const (
	TradingFactsPayloadKind   = quantapplication.TradingFactsPayloadKind
	OrderBookFactsPayloadKind = quantapplication.OrderBookFactsPayloadKind
	LimitPoolFactsPayloadKind = quantapplication.LimitPoolFactsPayloadKind
	RiskDecisionPurpose       = "risk_decision"
)

// StrategyDefinition 与策略 Repository 是策略配置的稳定跨模块契约。
type (
	StrategyDefinition = quantstrategy.Definition
	StrategySummary    = quantstrategy.Strategy
	StrategyVersion    = quantstrategy.Version
	StrategyCursor     = quantstrategy.Cursor
)

// StrategyDefinitions 是 Quant 对 Server 暴露的策略定义应用入口。
type StrategyDefinitions interface {
	Create(context.Context, StrategyDefinition) (StrategyVersion, error)
	AppendVersion(context.Context, string, uint64, StrategyDefinition) (StrategyVersion, error)
	Get(context.Context, string) (StrategySummary, error)
	GetVersion(context.Context, string, uint64) (StrategyVersion, error)
	List(context.Context, *StrategyCursor, int) ([]StrategySummary, error)
}

var _ StrategyDefinitions = (*quantapplication.StrategyDefinitionsService)(nil)

// 策略定义错误由 Quant 领域定义；Server 只通过稳定契约识别并映射 HTTP 状态。
var (
	ErrStrategyInvalidDefinition       = quantstrategy.ErrInvalidDefinition
	ErrStrategyStoredDefinitionCorrupt = quantstrategy.ErrCorruptStoredDefinition
	ErrStrategyInvalidReference        = quantstrategy.ErrInvalidReference
	ErrStrategyNotFound                = quantstrategy.ErrNotFound
	ErrStrategyVersionConflict         = quantstrategy.ErrVersionConflict
)

// ResultEnvelope 是 Quant 结果的稳定 DTO。
type ResultEnvelope = quantresult.Envelope

type (
	ResultAssociationVerifier    = quantapplication.ResultAssociationVerifier
	RunStageSnapshot             = quantapplication.RunStageSnapshot
	RunStageSet                  = quantapplication.RunStageSet
	RunStageReader               = quantapplication.RunStageReader
	StageOutputAssociationReader = quantapplication.StageOutputAssociationReader
	StageOutputExpectation       = quantapplication.StageOutputExpectation
	StageOutputResource          = quantapplication.StageOutputResource
	ResultReader                 = quantapplication.ResultReader
	Principal                    = quantapplication.Principal
	PrincipalResolver            = quantapplication.PrincipalResolver
)

type GetResult interface {
	Execute(context.Context, string, string) (ResultEnvelope, error)
}

var _ GetResult = (*quantapplication.GetResult)(nil)

type GetResultsForRun interface {
	Execute(context.Context, string) ([]ResultEnvelope, error)
}

var _ GetResultsForRun = (*quantapplication.GetResultsForRun)(nil)

var (
	ErrAuthorizationUnavailable  = quantapplication.ErrAuthorizationUnavailable
	ErrUnsupportedPayload        = quantresult.ErrUnsupportedPayload
	ErrInvalidStoredRecord       = quantapplication.ErrInvalidStoredRecord
	ErrResultAssociationNotFound = quantapplication.ErrResultAssociationNotFound
)
