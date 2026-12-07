package contract

import (
	"context"
	"time"
)

// Quant Data Snapshot 创建 Port：由 Root Server 的 Data Adapter 实现，
// Quant Stage 只消费由 Data 签发的快照与授权引用。
//
// 这里不声明 Quant 支持的 Provider 清单：可消费来源由 Data 的 DailyBars inventory
// 决定，经 ResourcePolicy 以全部代码下传；Quant 只要求请求携带非空 allowlist，
// 并逐条校验快照来源落在其中。
const (
	QuantPurposeCode = "quant_analysis"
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

// TradingFactsPreparer 在 Run.SystemAsOf 固定前准备 Risk 所需的 Data PIT 事实。
type TradingFactsPreparer interface {
	PrepareTradingFacts(context.Context, string, string) error
}

type OrderBookSnapshotCreator interface {
	CreateOrderBookFactsSnapshot(context.Context, string, time.Time, string) (string, string, error)
}

type LimitPoolSnapshotCreator interface {
	CreateLimitPoolFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error)
}
