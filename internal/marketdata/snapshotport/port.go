package snapshotport

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

// ErrOrderBookFactsSnapshotNotFound 表示没有可精确复用的盘口事实快照；
// 调用方可以继续走真实 Provider，但不能把其他时点的事实当成当前事实。
var ErrOrderBookFactsSnapshotNotFound = errors.New("order-book facts snapshot not found for exact binding")

// ErrLimitPoolFactsSnapshotNotFound 表示没有可精确复用的涨跌停事实快照。
var ErrLimitPoolFactsSnapshotNotFound = errors.New("limit-pool facts snapshot not found for exact binding")

// ErrSecurityTradingStatusFactsSnapshotNotFound 表示没有来源 available_at 不晚于截止点的交易状态事实快照。
var ErrSecurityTradingStatusFactsSnapshotNotFound = errors.New("trading-status facts snapshot not found at source availability cutoff")

// DailyBarsCloseSeriesSnapshotRepository 是 Data 模块内部的持久化 Port。
// 它不属于跨模块公开 Application API。
type DailyBarsCloseSeriesSnapshotRepository interface {
	SaveDailyBarsCloseSeriesSnapshot(ctx context.Context, snapshot app.DailyBarsCloseSeriesSnapshot) error
	GetDailyBarsCloseSeriesSnapshot(ctx context.Context, snapshotRef string) (app.DailyBarsCloseSeriesSnapshot, error)
}

// CrossSectionalResearchSnapshotRepository 保存 Data-owned 横截面研究快照。
type CrossSectionalResearchSnapshotRepository interface {
	SaveCrossSectionalResearchSnapshot(context.Context, app.CrossSectionalResearchSnapshot) error
	GetCrossSectionalResearchSnapshot(context.Context, string) (app.CrossSectionalResearchSnapshot, error)
}


// CrossSectionalResearchBatchSnapshotRepository 保存一个完整的 Data-owned 批次父级快照。
type CrossSectionalResearchBatchSnapshotRepository interface {
	SaveCrossSectionalResearchBatchSnapshot(context.Context, app.CrossSectionalResearchBatchSnapshot) error
	GetCrossSectionalResearchBatchSnapshot(context.Context, string) (app.CrossSectionalResearchBatchSnapshot, error)
}

// DailyBarsBacktestSnapshotRepository 保存完整 OHLC 日线回测输入，与 SMA Close Series 使用不同 payload_kind。
type DailyBarsBacktestSnapshotRepository interface {
	SaveDailyBarsBacktestSnapshot(ctx context.Context, snapshot app.DailyBarsBacktestSnapshot) error
	GetDailyBarsBacktestSnapshot(ctx context.Context, snapshotRef string) (app.DailyBarsBacktestSnapshot, error)
}

// SecurityTradingStatusFactsSnapshotRepository 是交易状态事实快照的持久化 Port。
// 它与 close-series 共用同一张不可变快照存储，由 payload_kind 分流；
// 两个 Port 分开定义，使任一种 Payload 的存储实现都不会被迫依赖另一种。
type SecurityTradingStatusFactsSnapshotRepository interface {
	SaveSecurityTradingStatusFactsSnapshot(ctx context.Context, snapshot app.SecurityTradingStatusFactsSnapshot) error
	GetSecurityTradingStatusFactsSnapshot(ctx context.Context, snapshotRef string) (app.SecurityTradingStatusFactsSnapshot, error)
	// GetLatestSecurityTradingStatusFactsSnapshotAtOrBefore 取同一证券、交易日、用途下，
	// 来源 available_at 不晚于给定研究截止点的最新交易状态事实快照（业务时间语义）。
	// 交易状态按 trade_date 身份精确约束，复用更早发布的快照不会取到别日事实。
	GetLatestSecurityTradingStatusFactsSnapshotAtOrBefore(
		ctx context.Context, symbol, tradeDate, purpose string, asOf time.Time,
	) (app.SecurityTradingStatusFactsSnapshot, error)
}

// OrderBookFactsSnapshotRepository 是日内盘口授权快照的持久化 Port。
// 它与前两类共用同一张不可变快照表，由 payload_kind 分流。
type OrderBookFactsSnapshotRepository interface {
	SaveOrderBookFactsSnapshot(ctx context.Context, snapshot app.OrderBookFactsSnapshot) error
	GetOrderBookFactsSnapshot(ctx context.Context, snapshotRef string) (app.OrderBookFactsSnapshot, error)
	// GetOrderBookFactsSnapshotForSystemAsOf 精确复用同一证券、用途与评估截止时刻的
	// 已授权盘口事实；不按时间范围近似匹配，避免把旧盘口伪装成当前事实。
	GetOrderBookFactsSnapshotForSystemAsOf(
		ctx context.Context, symbol, purpose string, systemAsOf time.Time,
	) (app.OrderBookFactsSnapshot, error)
	// GetLatestOrderBookFactsSnapshotAtOrBefore 取同一证券、用途下，
	// 来源 observed_at 不晚于给定研究截止点的最新盘口事实快照；不以快照生成/采集时间过滤历史事实。
	GetLatestOrderBookFactsSnapshotAtOrBefore(
		ctx context.Context, symbol, purpose string, asOf time.Time,
	) (app.OrderBookFactsSnapshot, error)
}

// LimitPoolFactsSnapshotRepository 是涨跌停事实授权快照的持久化 Port。
// 它与前几类共用同一张不可变快照表，由 payload_kind 分流。
type LimitPoolFactsSnapshotRepository interface {
	SaveLimitPoolFactsSnapshot(ctx context.Context, snapshot app.LimitPoolFactsSnapshot) error
	GetLimitPoolFactsSnapshot(ctx context.Context, snapshotRef string) (app.LimitPoolFactsSnapshot, error)
	// GetReusableLimitPoolFactsSnapshotAtOrBefore 按证券、交易日、用途复用历史事实。
	// asOf 非零时，只考虑 Payload.ObservedAt（来源数据就绪时间）不晚于研究截止点的版本，并选择其中时间最新者；
	// 同一来源时刻内容冲突时返回歧义，不使用 created_at、FetchedAt、SystemObservedAt 或 Manifest.SystemAsOf 排序。
	// asOf 为零仅用于预采集，表示选择当前已存储的最新来源数据就绪版本。
	GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx context.Context, symbol, tradeDate, purpose string, asOf time.Time,
	) (app.LimitPoolFactsSnapshot, error)
}
