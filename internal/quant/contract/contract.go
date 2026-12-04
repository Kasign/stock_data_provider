// Package contract 定义 Quant 对其他模块公开的 Application Port 聚合：
// Data Snapshot Reader、Facts Snapshot、结果读取与授权策略的公开类型。
// DTO、Port 与错误类型以 alias 指向各自权威包；本包不复制其底层类型定义。
package contract

import (
	"context"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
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

type InputNotApplicableError = quantapplication.InputNotApplicableError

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
	ReasonInputPITUnavailable       = quantapplication.ReasonInputPITUnavailable
	ReasonInputQualityInvalid       = quantapplication.ReasonInputQualityInvalid
	ReasonInputCalendarInvalid      = quantapplication.ReasonInputCalendarInvalid
	ReasonInputCoverageInsufficient = quantapplication.ReasonInputCoverageInsufficient
	ReasonInputBarsBelowMinimum     = quantapplication.ReasonInputBarsBelowMinimum
	ReasonInputCoverageBelowPolicy  = quantapplication.ReasonInputCoverageBelowPolicy
	ReasonInputBarQualityInvalid    = quantapplication.ReasonInputBarQualityInvalid
)

const (
	TradingFactsPayloadKind   = quantapplication.TradingFactsPayloadKind
	OrderBookFactsPayloadKind = quantapplication.OrderBookFactsPayloadKind
	LimitPoolFactsPayloadKind = quantapplication.LimitPoolFactsPayloadKind
)

// ResultEnvelope 是 Quant 向已授权结果读取方公开的稳定结果 DTO。
type ResultEnvelope = quantresult.Envelope

// 结果读取与授权端口。
const RiskDecisionPurpose = "risk_decision"

type ResultRepository = quantresult.Repository

type ResultAccessPolicyManager interface {
	Current(context.Context) (ResultAccessPolicyState, error)
	Publish(context.Context, string, uint64) (ResultAccessPolicyState, error)
	Revoke(context.Context, string, uint64) (ResultAccessPolicyState, error)
}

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
	Principal                    = quantapplication.Principal
	PrincipalResolver            = quantapplication.PrincipalResolver
	ResultAccessPolicyState      = quantapplication.ResultAccessPolicyState
)

// GetResult 是 Quant 授权读取用例的稳定消费者接口；Application 具体实现不跨 Bootstrap 暴露。
type GetResult interface {
	Execute(context.Context, string, string) (ResultEnvelope, error)
}

var _ GetResult = (*quantapplication.GetResult)(nil)

// GetResultsForRun 是从已授权 Run Stage 集合发现 Quant Result 的稳定消费者接口。
type GetResultsForRun interface {
	Execute(context.Context, string, []RunStageSnapshot) ([]ResultEnvelope, error)
}

var _ GetResultsForRun = (*quantapplication.GetResultsForRun)(nil)

var (
	ErrAuthorizationUnavailable  = quantapplication.ErrAuthorizationUnavailable
	ErrUnsupportedPayload        = quantresult.ErrUnsupportedPayload
	ErrInvalidStoredRecord       = quantapplication.ErrInvalidStoredRecord
	ErrResultAssociationNotFound = quantapplication.ErrResultAssociationNotFound
)
