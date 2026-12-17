package provider

import (
	"context"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// NamedProvider 是数据源发现与诊断所需的最小接口。新增 Provider 不需要实现与自身无关的数据能力。
type NamedProvider interface {
	Name() string
}

// QuoteProvider 与 DailyBarProvider 是独立的能力接口。聚合 Provider 为原有实现保留兼容性；服务也可以分别注册仅支持行情或仅支持日 K 的适配器。
type QuoteProvider interface {
	NamedProvider
	FetchQuote(ctx context.Context, symbol string) (*model.Quote, error)
}

type DailyBarProvider interface {
	NamedProvider
	FetchDailyBars(ctx context.Context, symbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error)
}

type Provider interface {
	QuoteProvider
	DailyBarProvider
}

// StockBasicProvider 获取证券身份、上市日期等低频基础资料，不参与实时行情和日 K 兜底链。
type StockBasicProvider interface {
	NamedProvider
	FetchStockBasic(ctx context.Context, symbol string) (*model.StockBasic, error)
}

// StockUniverseProvider 返回完整且分页已核验的 A 股证券目录。
type StockUniverseProvider interface {
	NamedProvider
	ListStockUniverse(ctx context.Context) (*model.StockUniverseSnapshot, error)
}

// StockSearchProvider 从真实证券目录按名称或代码搜索股票，不承担实时行情查询。
type StockSearchProvider interface {
	NamedProvider
	SearchStocks(ctx context.Context, query string, limit int) (*model.StockSearchSnapshot, error)
}

// SectorRankingProvider 提供行业/概念板块的实时排名快照，不参与个股行情回退链。
type SectorRankingProvider interface {
	NamedProvider
	FetchSectorRankings(ctx context.Context, category string, limit int) (*model.SectorRankingSnapshot, error)
}

// MetricSectorRankingProvider 可选地支持按不同指标排序；旧 Provider 仍可只提供涨跌幅排名。
type MetricSectorRankingProvider interface {
	NamedProvider
	FetchSectorRankingsByMetric(ctx context.Context, category, sortBy, direction string, limit int) (*model.SectorRankingSnapshot, error)
}

// DirectionalSectorRankingProvider 可选地支持领涨/领跌两种排名；旧 Provider 仍可只提供默认领涨榜。
type DirectionalSectorRankingProvider interface {
	NamedProvider
	FetchSectorRankingsDirection(ctx context.Context, category, direction string, limit int) (*model.SectorRankingSnapshot, error)
}

// IndexQuoteProvider provides quotes for a separately allow-listed core index set.
type IndexQuoteProvider interface {
	NamedProvider
	FetchIndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, error)
}

type MarketBreadthProvider interface {
	NamedProvider
	FetchMarketBreadth(ctx context.Context) (*model.MarketBreadthSnapshot, error)
}

// StockBoardsProvider returns board membership associated with one A-share.
type StockBoardsProvider interface {
	NamedProvider
	FetchStockBoards(ctx context.Context, symbol string) (*model.StockBoardSnapshot, error)
}

type LimitPoolProvider interface {
	NamedProvider
	FetchLimitPool(ctx context.Context, poolType, tradeDate string, limit int) (*model.LimitPoolSnapshot, error)
}

// FullLimitPoolProvider 可选地按交易日取回涨跌停池的全部条目。
//
// 必须与 LimitPoolProvider 分开：后者的 limit 上限为 100，且取满即停，强市日涨停数量
// 超过 100 时无法表达"全量"。需要"该证券不在池内"这类完整性结论的消费者（例如可交易性
// 事实）只能走本接口，并在返回后断言 Total == len(Items)；否则未返回的证券会被误判为
// 未涨跌停，把不可买说成可买。
type FullLimitPoolProvider interface {
	NamedProvider
	FetchFullLimitPool(ctx context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error)
}

// TradingCalendarProvider returns explicit trading-day flags for an inclusive range.
type DragonTigerProvider interface {
	NamedProvider
	FetchDragonTiger(ctx context.Context, tradeDate string, page, pageSize int) (*model.DragonTigerSnapshot, error)
}

// AnnouncementProvider 获取单只 A 股在明确公告日期区间内的公告列表。
type AnnouncementProvider interface {
	NamedProvider
	FetchStockAnnouncements(ctx context.Context, symbol, startDate, endDate string, page, pageSize int) (*model.StockAnnouncementSnapshot, error)
}

type TradingCalendarProvider interface {
	NamedProvider
	FetchTradingCalendar(ctx context.Context, startDate, endDate string) (*model.TradingCalendarSnapshot, error)
}

// HistoricalRiskWarningProvider returns the exact-date ST indicator for one A-share.
// HistoricalSecurityNameProvider 返回指定交易日的证券名称快照；不声明跨日期有效区间。
type HistoricalSecurityNameProvider interface {
	NamedProvider
	FetchHistoricalSecurityName(ctx context.Context, symbol, tradeDate string) (string, error)
	HistoricalSecurityNameSourceVersion() string
}

type HistoricalRiskWarningProvider interface {
	NamedProvider
	FetchHistoricalRiskWarningStatus(ctx context.Context, symbol, tradeDate string) (model.RiskWarningStatus, error)
	HistoricalRiskWarningSourceVersion() string
}

// HistoricalSuspensionProvider 只返回有明确证据支持的指定日期停牌状态。
// 不支持证明“无盘中临停”的来源必须返回错误，不能返回 no_suspension_event。
type HistoricalSuspensionProvider interface {
	NamedProvider
	FetchHistoricalSuspension(ctx context.Context, symbol, tradeDate string) (model.SuspensionStatus, error)
	HistoricalSuspensionSourceVersion() string
}

// SecurityTradingStatusProvider returns dated trading-day, effective-name and suspension evidence
// for one A-share. A missing/ambiguous effective record must be represented as unknown or an error,
// never silently treated as normal status.
type SecurityTradingStatusProvider interface {
	NamedProvider
	FetchSecurityTradingStatus(ctx context.Context, symbol, tradeDate string) (*model.SecurityTradingStatusSnapshot, error)
}

// OrderBookProvider 返回带来源时间与系统观察时间的真实五档盘口。
// 它是 tradable_volume 的事实入口；不得用成交量或参与率推导盘口。
type OrderBookProvider interface {
	NamedProvider
	FetchOrderBook(ctx context.Context, symbol string) (*model.OrderBook, error)
}

// PriceLimitEventProvider returns source-backed special no-limit event evidence for an exact A-share date.
// Implementations must not infer a confirmed absence unless the source guarantees complete coverage.
type PriceLimitEventProvider interface {
	NamedProvider
	FetchPriceLimitEventEvidence(ctx context.Context, symbol, tradeDate string) (*model.PriceLimitEventEvidence, error)
}

// FundamentalsProvider returns financial indicators for an explicit report period.
type FundamentalsProvider interface {
	NamedProvider
	FetchFundamentals(ctx context.Context, symbol string, year, quarter int) (*model.FundamentalsSnapshot, error)
}

// FundamentalStatementsProvider 提供独立的三大报表版本采集能力；不要求与六类指标快照的 Provider 选择绑定。
type FundamentalStatementsProvider interface {
	NamedProvider
	FetchFundamentalStatements(ctx context.Context, symbol string, year, quarter int) ([]model.FundamentalSection, error)
}

// IndexCatalogProvider 提供同花顺指数/板块目录、当前成分股和指数历史日线。
// 该接口使用独立的指数代码空间（.TI/.SH/.SZ），不进入个股 K 线回退链。
type IndexCatalogProvider interface {
	NamedProvider
	FetchIndexCatalog(ctx context.Context, tag string) (*model.IndexCatalogSnapshot, error)
	FetchIndexConstituents(ctx context.Context, indexSymbol string) (*model.IndexConstituentSnapshot, error)
	FetchIndexDailyBars(ctx context.Context, indexSymbol, startDate, endDate string) (*model.IndexDailyBarsSnapshot, error)
}

// HistoricalIndexConstituentProvider 提供不晚于指定日期的指数成分权重快照。
// 该接口与当前成分能力分离，避免把当前成分错误当作历史成分。
type HistoricalIndexConstituentProvider interface {
	NamedProvider
	FetchIndexConstituentsAsOf(ctx context.Context, indexSymbol, asOfDate string) (*model.IndexConstituentSnapshot, error)
}

// ValuationProvider returns the latest PE/PB/PS/PCF snapshot for a bounded list of A-share symbols.
type ValuationProvider interface {
	NamedProvider
	FetchValuations(ctx context.Context, symbols []string) (*model.ValuationSnapshot, error)
}

// HotRankingProvider 提供当前人气榜和飙升榜，不参与报价或个股历史 K 线回退。
type HotRankingProvider interface {
	NamedProvider
	FetchHotStocks(ctx context.Context, rankingType string, limit int) (*model.HotRankingSnapshot, error)
}

// ChipDistributionProvider 提供独立筹码分布能力，不要求同时实现资金流。
type ChipDistributionProvider interface {
	NamedProvider
	FetchChipDistribution(ctx context.Context, symbol string) (*model.ChipDistribution, error)
}

// CapitalFlowProvider 提供独立个股主力资金流能力，不要求 Provider 同时实现筹码分布。
type CapitalFlowProvider interface {
	NamedProvider
	FetchCapitalFlow(ctx context.Context, symbol string) (*model.CapitalFlow, error)
}

// SupplementProvider 用于承载兼容既有补充源的多能力接口，这类能力不会进入实时行情或日 K 的兜底链。
type SupplementProvider interface {
	NamedProvider
	FetchChipDistribution(ctx context.Context, symbol string) (*model.ChipDistribution, error)
	FetchCapitalFlow(ctx context.Context, symbol string) (*model.CapitalFlow, error)
}

// MarketCapitalFlowProvider provides a date-scoped market-wide capital-flow series.
type MarketCapitalFlowProvider interface {
	NamedProvider
	FetchMarketCapitalFlow(ctx context.Context, startDate, endDate string) (*model.MarketCapitalFlowSnapshot, error)
}

// AdjustmentFactorProvider 提供原始累计复权因子，不得提前折算为调整后价格。
type AdjustmentFactorProvider interface {
	NamedProvider
	FetchAdjustmentFactors(ctx context.Context, symbol, startDate, endDate string) ([]model.AdjustmentFactor, error)
}

// CorporateActionProvider 提供公告日期和除权除息日期明确区分的公司行动事件。
type CorporateActionProvider interface {
	NamedProvider
	FetchCorporateActions(ctx context.Context, symbol, startDate, endDate string) ([]model.CorporateAction, error)
}
