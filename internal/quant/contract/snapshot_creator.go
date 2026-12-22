package contract

import (
	"context"
	"time"

	"example.com/stock-analysis-flow/internal/quant/researchdata"
)

// Quant Data Snapshot 创建 Port：由 Root Server 的 Data Adapter 实现，
// Quant Stage 只消费由 Data 签发的快照与授权引用。
//
// 这里不声明 Quant 支持的 Provider 清单：可消费来源由 Data 的 DailyBars inventory
// 决定，经 ResourcePolicy 以全部代码下传；Quant 只要求请求携带非空 allowlist，
// 并逐条校验快照来源落在其中。
const (
	QuantPurposeCode = researchdata.ResearchDataPurposeCode
	SMA20PurposeCode = QuantPurposeCode
	RiskPurposeCode  = "risk_review"
)

type SnapshotCreateRequest struct {
	Symbol               string
	StartDate            string
	EndDate              string
	Limit                int
	SystemAsOf           time.Time
	AllowedProviderCodes []string
}

type SnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

type DailyBarsCloseSeriesSnapshotCreator interface {
	CreateDailyBarsCloseSeriesSnapshot(context.Context, SnapshotCreateRequest) (SnapshotReferences, error)
}

type TradingFactsSnapshotCreator interface {
	CreateTradingFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error)
}

// TradingFactsPreparer 在 Run.SystemAsOf 固定前准备交易状态 PIT 事实。
type TradingFactsPreparer interface {
	PrepareTradingFacts(context.Context, string, string) error
}

// OrderBookFactsPreparer 在 Run.SystemAsOf 固定前采集并持久化最新盘口事实。
// 这里只预置事实，不签发授权；Risk Stage 执行时再按 Run 身份签发授权。
type OrderBookFactsPreparer interface {
	PrepareOrderBookFacts(context.Context, string) error
}

// LimitPoolFactsPreparer 在 Run.SystemAsOf 固定前采集并持久化当日全量涨跌停池。
// 这里只预置事实，不签发授权；Risk Stage 执行时再按 Run 身份签发授权。
type LimitPoolFactsPreparer interface {
	PrepareLimitPoolFacts(context.Context, string, string) error
}

type OrderBookSnapshotCreator interface {
	CreateOrderBookFactsSnapshot(context.Context, string, time.Time, string) (string, string, error)
}

type LimitPoolSnapshotCreator interface {
	CreateLimitPoolFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error)
}
