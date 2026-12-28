// Package contract 定义 MarketData 对其他模块公开的契约聚合：
// 配置入口、授权策略 DTO、快照引用 DTO 与错误分类。
// 所有类型/常量以 alias 转发到权威定义包，本包不复制定义。
package contract

import (
	"context"
	"errors"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	marketdataauthorization "example.com/stock-analysis-flow/internal/marketdata/authorization"
	marketdataconfig "example.com/stock-analysis-flow/internal/marketdata/config"
	marketdataprovider "example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatransport "example.com/stock-analysis-flow/internal/marketdata/transport"
)

// 配置入口别名。
var LoadForRoot = marketdataconfig.LoadForRoot

type Config = marketdataconfig.Config

// 授权策略常量与 DTO 别名。
const (
	DailyBarsV2PolicyRef            = marketdataauthorization.DailyBarsV2PolicyRef
	CrossSectionalResearchPolicyRef = marketdataauthorization.CrossSectionalResearchPolicyRef
	SecurityStatusFactsPolicyRef    = marketdataauthorization.SecurityStatusFactsPolicyRef
	OrderBookFactsPolicyRef         = marketdataauthorization.OrderBookFactsPolicyRef
)

type (
	DataAccessPolicy = marketdataauthorization.DataAccessPolicy
	CurrentPolicy    = marketdataauthorization.CurrentPolicy
)

// DataAuthorizationPolicyManager 是 Root 管理 Data 授权策略所需的最小公开能力。
// 具体 Application Service 与持久化实现均留在 Data Bootstrap 内部。
type DataAuthorizationPolicyManager interface {
	CurrentFor(context.Context, string) (CurrentPolicy, error)
	PublishFor(context.Context, string, string, string, DataAccessPolicy) (CurrentPolicy, error)
}

// Snapshot 请求、响应 DTO 与质量枚举。消费者通过 Contract 使用稳定名称，
// 不直接依赖 Data Application 包。
type (
	DailyBarsQuery                        = marketdataapp.DailyBarsQuery
	AdjustmentBasis                       = marketdataapp.AdjustmentBasis
	DailyBarsCloseSeriesSnapshot          = marketdataapp.DailyBarsCloseSeriesSnapshot
	DailyBarsBacktestSnapshot             = marketdataapp.DailyBarsBacktestSnapshot
	SecurityTradingStatusFactsSnapshot    = marketdataapp.SecurityTradingStatusFactsSnapshot
	OrderBookFactsSnapshot                = marketdataapp.OrderBookFactsSnapshot
	CrossSectionalResearchSnapshot        = marketdataapp.CrossSectionalResearchSnapshot
	CrossSectionalResearchBatchSnapshot   = marketdataapp.CrossSectionalResearchBatchSnapshot
	CrossSectionalResearchBar             = marketdataapp.CrossSectionalResearchBar
	CrossSectionalResearchDecimalEvidence = marketdataapp.CrossSectionalResearchDecimalEvidence
	LimitPoolFactsSnapshot                = marketdataapp.LimitPoolFactsSnapshot
)

// 快照引用 DTO 别名。
type (
	DailyBarsCloseSeriesSnapshotReferences        = marketdataapplication.DailyBarsCloseSeriesSnapshotReferences
	DailyBarsBacktestSnapshotReferences           = marketdataapplication.DailyBarsBacktestSnapshotReferences
	OrderBookFactsSnapshotReferences              = marketdataapplication.OrderBookFactsSnapshotReferences
	LimitPoolFactsSnapshotReferences              = marketdataapplication.LimitPoolFactsSnapshotReferences
	SecurityTradingStatusFactsSnapshotReferences  = marketdataapplication.SecurityTradingStatusFactsSnapshotReferences
	CrossSectionalResearchCreateRequest           = marketdataapplication.CrossSectionalResearchCreateRequest
	CrossSectionalResearchSnapshotReferences      = marketdataapplication.CrossSectionalResearchSnapshotReferences
	CrossSectionalResearchBatchDecision           = marketdataapplication.CrossSectionalResearchBatchDecision
	CrossSectionalResearchBatchCreateRequest      = marketdataapplication.CrossSectionalResearchBatchCreateRequest
	CrossSectionalResearchBatchSnapshotReferences = marketdataapplication.CrossSectionalResearchBatchSnapshotReferences
)

const (
	AdjustmentNone                                   = marketdataapp.AdjustmentNone
	CrossSectionalResearchBatchManifestSchemaVersion = marketdataapp.CrossSectionalResearchBatchManifestSchemaVersion
	CrossSectionalResearchBatchPayloadSchemaVersion  = marketdataapp.CrossSectionalResearchBatchSchemaVersion
)

// Close Series 输入适用性错误分类：消费者据此把"输入不可用"与基础设施故障区分开。
type CloseSeriesInputError = marketdataapp.CloseSeriesInputError

// CloseSeriesInputDetails 暴露 Data 已计算的日线质量与覆盖证据，供 Quant Stage 记录诊断。
type CloseSeriesInputDetails = marketdataapp.CloseSeriesInputDetails

type CloseSeriesInputReason = marketdataapp.CloseSeriesInputReason

const (
	CloseSeriesInputPITUnavailable       = marketdataapp.CloseSeriesInputPITUnavailable
	CloseSeriesInputQualityInvalid       = marketdataapp.CloseSeriesInputQualityInvalid
	CloseSeriesInputCalendarInvalid      = marketdataapp.CloseSeriesInputCalendarInvalid
	CloseSeriesInputCoverageInsufficient = marketdataapp.CloseSeriesInputCoverageInsufficient
	CloseSeriesInputBarsBelowMinimum     = marketdataapp.CloseSeriesInputBarsBelowMinimum
)

// 交易事实输入适用性错误分类：Risk 门禁据此区分"缺 PIT 交易状态"与存储故障。
type TradingFactsInputError = marketdataapp.TradingFactsInputError

type TradingFactsInputReason = marketdataapp.TradingFactsInputReason

const TradingFactsInputPITUnavailable = marketdataapp.TradingFactsInputPITUnavailable

type (
	OrderBookFactsInputError  = marketdataapp.OrderBookFactsInputError
	OrderBookFactsInputReason = marketdataapp.OrderBookFactsInputReason
	LimitPoolFactsInputError  = marketdataapp.LimitPoolFactsInputError
	LimitPoolFactsInputReason = marketdataapp.LimitPoolFactsInputReason
)

const (
	OrderBookFactsInputSourceUnavailable = marketdataapp.OrderBookFactsInputSourceUnavailable
	OrderBookFactsInputSourceIncomplete  = marketdataapp.OrderBookFactsInputSourceIncomplete
	LimitPoolFactsInputSourceUnavailable = marketdataapp.LimitPoolFactsInputSourceUnavailable
	LimitPoolFactsInputSourceIncomplete  = marketdataapp.LimitPoolFactsInputSourceIncomplete
)

// 网络层端口别名。
type (
	HTTPDoer        = marketdataprovider.HTTPDoer
	DialContextFunc = marketdatatransport.DialContextFunc
)

// DataPolicyErrorKind 是数据授权策略错误的公开分类。
type DataPolicyErrorKind string

const (
	DataPolicyErrorNone         DataPolicyErrorKind = ""
	DataPolicyErrorInvalid      DataPolicyErrorKind = "invalid_change"
	DataPolicyErrorNotPublished DataPolicyErrorKind = "not_published"
	DataPolicyErrorOwnerDenied  DataPolicyErrorKind = "owner_denied"
	DataPolicyErrorUnavailable  DataPolicyErrorKind = "owner_unavailable"
	DataPolicyErrorConflict     DataPolicyErrorKind = "version_conflict"
)

// ClassifyDataPolicyError 把策略错误投影为公开分类（哨兵仍由 application 维护）。
// 判断顺序必须与 Server 原 writePolicyError 的 switch 顺序完全一致，
// 否则当错误同时匹配多个哨兵（如 errors.Join）时，分类结果会漂移。
func ClassifyDataPolicyError(err error) DataPolicyErrorKind {
	switch {
	case errors.Is(err, marketdataapplication.ErrDataPolicyNotPublished):
		return DataPolicyErrorNotPublished
	case errors.Is(err, marketdataapplication.ErrDataPolicyVersionConflict):
		return DataPolicyErrorConflict
	case errors.Is(err, marketdataapplication.ErrDataPolicyInvalidChange),
		errors.Is(err, marketdataauthorization.ErrPolicyInvalid):
		return DataPolicyErrorInvalid
	case errors.Is(err, marketdataapplication.ErrDataPolicyOwnerDenied):
		return DataPolicyErrorOwnerDenied
	case errors.Is(err, marketdataapplication.ErrDataPolicyOwnerUnavailable):
		return DataPolicyErrorUnavailable
	default:
		return DataPolicyErrorNone
	}
}
