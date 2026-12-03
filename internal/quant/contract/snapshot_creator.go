package contract

import (
	"context"
	"time"
)

// Quant Data Snapshot 创建 Port：由 Root Server 的 Data Adapter 实现，
// Quant Stage 只消费由 Data 签发的快照与授权引用。
const (
	QuantPurposeCode  = "quant_analysis"
	QuantProviderCode = "eastmoney"
	SMA20PurposeCode  = QuantPurposeCode
	SMA20ProviderCode = QuantProviderCode
	RiskPurposeCode   = "risk_review"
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

type OrderBookSnapshotCreator interface {
	CreateOrderBookFactsSnapshot(context.Context, string, time.Time, string) (string, string, error)
}

type LimitPoolSnapshotCreator interface {
	CreateLimitPoolFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error)
}
