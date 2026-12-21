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

// DailyBarProvider 获取指定证券和日期范围内的日 K 线。adjustment 明确指定复权口径。
type DailyBarProvider interface {
	NamedProvider
	FetchDailyBars(ctx context.Context, symbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error)
}

// Provider 是同时提供实时报价和日 K 线的聚合接口。只具备单项能力的来源应实现更窄的接口。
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

// MetricSectorRankingProvider 是可选扩展能力，支持按不同指标排序；基础 SectorRankingProvider 只需提供默认排名即可。
type MetricSectorRankingProvider interface {
	NamedProvider
	FetchSectorRankingsByMetric(ctx context.Context, category, sortBy, direction string, limit int) (*model.SectorRankingSnapshot, error)
}

// DirectionalSectorRankingProvider 是可选扩展能力，支持分别获取领涨榜和领跌榜；基础实现只需提供默认排名。
type DirectionalSectorRankingProvider interface {
	NamedProvider
	FetchSectorRankingsDirection(ctx context.Context, category, direction string, limit int) (*model.SectorRankingSnapshot, error)
}

// IndexQuoteProvider 获取单独配置白名单中的核心指数行情，不与个股行情能力混用。
type IndexQuoteProvider interface {
	NamedProvider
	FetchIndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, error)
}

// MarketBreadthProvider 获取市场整体涨跌家数等宽度指标快照。
type MarketBreadthProvider interface {
	NamedProvider
	FetchMarketBreadth(ctx context.Context) (*model.MarketBreadthSnapshot, error)
}

// StockBoardsProvider 获取单只 A 股所属的行业、概念等板块信息。
type StockBoardsProvider interface {
	NamedProvider
	FetchStockBoards(ctx context.Context, symbol string) (*model.StockBoardSnapshot, error)
}

// LimitPoolProvider 按涨停/跌停类型和交易日获取有数量上限的涨跌停池。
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

// TradingCalendarProvider 获取包含起止日期的交易日历，返回每个日期是否开市的明确标记。
// DragonTigerProvider 分页获取指定交易日的龙虎榜记录。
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

// HistoricalRiskWarningProvider 获取指定 A 股在指定交易日的 ST 风险警示状态。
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

// SecurityTradingStatusProvider 获取指定证券、指定交易日的交易状态事实，包括交易日、当日有效名称和停复牌信息。
// 如果来源没有记录，或无法判断哪条记录在当日生效，必须返回未知状态或错误，不能默认当作正常交易。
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

// PriceLimitEventProvider 获取指定证券在指定交易日是否存在特殊不设涨跌幅限制事件的来源证据。
// 只有来源明确保证覆盖完整时，才能根据“没有记录”判断事件不存在；否则必须保留未知。
type PriceLimitEventProvider interface {
	NamedProvider
	FetchPriceLimitEventEvidence(ctx context.Context, symbol, tradeDate string) (*model.PriceLimitEventEvidence, error)
}

// FundamentalsProvider 获取指定报告年度和季度的财务指标快照。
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

// ValuationProvider 批量获取指定 A 股集合的最新 PE、PB、PS、PCF 等估值指标快照。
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

// SupplementProvider 聚合提供筹码分布和个股资金流两项补充能力，不参与实时行情或日 K 的 Provider 回退链。
type SupplementProvider interface {
	NamedProvider
	FetchChipDistribution(ctx context.Context, symbol string) (*model.ChipDistribution, error)
	FetchCapitalFlow(ctx context.Context, symbol string) (*model.CapitalFlow, error)
}

// MarketCapitalFlowProvider 获取指定日期范围内的全市场资金流序列。
type MarketCapitalFlowProvider interface {
	NamedProvider
	FetchMarketCapitalFlow(ctx context.Context, startDate, endDate string) (*model.MarketCapitalFlowSnapshot, error)
}

// AdjustmentFactorProvider 提供来源原始累计复权因子。因子必须保留原始数值和来源版本，不能在 Provider 层提前折算成复权价格。
type AdjustmentFactorProvider interface {
	NamedProvider
	FetchAdjustmentFactors(ctx context.Context, symbol, startDate, endDate string) ([]model.AdjustmentFactor, error)
}

// CorporateActionProvider 获取公司分红、送转、配股等事件；公告日期与除权除息生效日期必须分别保留。
type CorporateActionProvider interface {
	NamedProvider
	FetchCorporateActions(ctx context.Context, symbol, startDate, endDate string) ([]model.CorporateAction, error)
}
