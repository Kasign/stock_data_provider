// Package contract 定义 Quant 对其他模块公开的 Application Port 聚合：
// Data Snapshot Reader、Facts Snapshot、结果读取与授权策略的公开类型/入口。
// 所有定义以 alias 转发到权威包，本包不复制定义。
package contract

import (
	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantstorage "example.com/stock-analysis-flow/internal/quant/storage"
)

// Data Snapshot 端口与 DTO。
type (
	CloseSeriesSnapshotReader   = quantapplication.CloseSeriesSnapshotReader
	CloseSeriesBar              = quantapplication.CloseSeriesBar
	CloseSeriesSource           = quantapplication.CloseSeriesSource
	CloseSeriesCoverageEvidence = quantapplication.CloseSeriesCoverageEvidence
	CloseSeriesSnapshot         = quantapplication.CloseSeriesSnapshot
)

// Risk Decision 身份端口。
type RiskDecisionIDGenerator = quantapplication.RiskDecisionIDGenerator

// Facts 端口与 DTO。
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
)

// 结果读取与授权端口。
type (
	ResultAssociationVerifier    = quantapplication.ResultAssociationVerifier
	ResultOutputContract         = quantapplication.ResultOutputContract
	RunStageSnapshot             = quantapplication.RunStageSnapshot
	RunStageSet                  = quantapplication.RunStageSet
	RunStageReader               = quantapplication.RunStageReader
	StageOutputAssociationReader = quantapplication.StageOutputAssociationReader
	StageOutputExpectation       = quantapplication.StageOutputExpectation
	StageOutputResource          = quantapplication.StageOutputResource
	ResultReader                 = quantapplication.ResultReader
	GetResultsForRun             = quantapplication.GetResultsForRun
	Principal                    = quantapplication.Principal
	PrincipalResolver            = quantapplication.PrincipalResolver
	GetResult                    = quantapplication.GetResult
	ResultAccessPolicyState      = quantapplication.ResultAccessPolicyState
)

var (
	ErrAuthorizationUnavailable  = quantapplication.ErrAuthorizationUnavailable
	ErrInvalidStoredRecord       = quantapplication.ErrInvalidStoredRecord
	ErrResultAssociationNotFound = quantapplication.ErrResultAssociationNotFound

	NewResultAccessPolicyManager    = quantapplication.NewResultAccessPolicyManager
	NewMySQLResultAccessPolicyStore = quantstorage.NewMySQLResultAccessPolicyStore
	NewGetResult                    = quantapplication.NewGetResult
	NewResultAssociationVerifier    = quantapplication.NewResultAssociationVerifier
	NewGetResultsForRun             = quantapplication.NewGetResultsForRun
)
