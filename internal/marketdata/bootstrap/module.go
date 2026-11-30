// Package bootstrap 负责组装 Market Data 模块的 Provider、Service、Application Port 与 HTTP Handler。
package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/application"
	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/config"
	"example.com/stock-analysis-flow/internal/marketdata/httpapi"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
	"example.com/stock-analysis-flow/internal/marketdata/service"
	"example.com/stock-analysis-flow/internal/marketdata/transport"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"

	"github.com/redis/go-redis/v9"
)

// Dependencies 是由调用方创建并拥有的基础设施依赖；Module 不负责关闭 Store/Cache。
type Dependencies struct {
	// RequireEgressDependencies 要求所有已启用 Provider 的出站执行器均由 Root 注入。
	// 该开关只校验依赖完整性，不判断注入实现是否真正执行目的地址/DNS/IP 安全策略。
	RequireEgressDependencies     bool
	// Generic Root-owned egress binders; Provider endpoint selection remains inside Data.
	BindHTTPDestination func(rawURL, dependency string) (provider.HTTPDoer, error)
	BindTCPDestinations func(endpoints []string) (transport.DialContextFunc, error)
	Store                         *repository.Store            // 调用方创建并持有；Module 不负责关闭。
	Cache                         cache.Cache                  // 调用方创建并持有；Module 不负责关闭。
	Logger                        *slog.Logger                 // 模块日志依赖；nil 时使用 slog.Default。
	TushareHTTPDoer               provider.HTTPDoer            // Root 注入的受控 Tushare HTTP 执行器；Module 不拥有、不关闭。
	HithinkHTTPDoer               provider.HTTPDoer            // Root 注入的受控同花顺 HTTP 执行器；Module 不拥有、不关闭。
	TickFlowAuthenticatedHTTPDoer provider.HTTPDoer            // Root 注入的 TickFlow 认证 API 出口；Module 不拥有、不关闭。
	TickFlowPublicHTTPDoer        provider.HTTPDoer            // Root 注入的 TickFlow 免费 API 出口；Module 不拥有、不关闭。
	XueqiuHTTPDoer                provider.HTTPDoer            // Root 注入的雪球受控 HTTP 执行器；Module 不拥有、不关闭。
	YahooHTTPDoer                 provider.HTTPDoer            // Root 注入的 Yahoo Finance 受控 HTTP 执行器；Module 不拥有、不关闭。
	NeteaseQuoteHTTPDoer          provider.HTTPDoer            // Root 注入的 NetEase 行情出口；Module 不拥有、不关闭。
	NeteaseHistoryHTTPDoer        provider.HTTPDoer            // Root 注入的 NetEase 历史 CSV 出口；Module 不拥有、不关闭。
	TencentQuoteHTTPDoer          provider.HTTPDoer            // Root 注入的腾讯报价出口；Module 不拥有、不关闭。
	TencentKlineHTTPDoer          provider.HTTPDoer            // Root 注入的腾讯复权 K 线出口；Module 不拥有、不关闭。
	TencentNoneKlineHTTPDoer      provider.HTTPDoer            // Root 注入的腾讯未复权 K 线出口；Module 不拥有、不关闭。
	TencentSearchHTTPDoer         provider.HTTPDoer            // Root 注入的腾讯 Smartbox 搜索出口；Module 不拥有、不关闭。
	SinaQuoteHTTPDoer             provider.HTTPDoer            // Root 注入的新浪实时报价出口；Module 不拥有、不关闭。
	SinaKlineHTTPDoer             provider.HTTPDoer            // Root 注入的新浪历史 K 线出口；Module 不拥有、不关闭。
	EastmoneyHTTPDoers            map[string]provider.HTTPDoer // Root 按 scheme://host 注入东方财富受控出口；Module 不拥有、不关闭。
	MiaoXiangHTTPDoer             provider.HTTPDoer            // Root 注入 MiaoXiang 补充数据 API 受控出口；Module 不拥有、不关闭。
	PytdxDialContext              transport.DialContextFunc    // Root 注入通达信 TCP 受控连接函数；Module 不拥有、不关闭。
	BaoStockDialContext           transport.DialContextFunc    // Root 注入 BaoStock TCP 受控连接函数；Module 不拥有、不关闭。
}

const MigrationNamespace = repository.MigrationNamespace

// MigrationDefinitions 返回由 Root Server 统一执行的 Data Schema 迁移定义。
func MigrationDefinitions() []platformstorage.Migration {
	return repository.MigrationDefinitions()
}

// ValidateSchema checks the final physical MarketData schema before the Root
// Server creates Redis and application repositories.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	store, err := repository.NewWithBorrowedDB(db)
	if err != nil {
		return fmt.Errorf("create borrowed MarketData schema validator: %w", err)
	}
	return store.ValidateSchema(ctx)
}

// NewWithResources creates Data-owned adapters over Root-owned shared resources.
// The DB and Redis client remain borrowed: closing the Module never closes them.
func NewWithResources(cfg config.Config, db *sql.DB, redisClient redis.UniversalClient, deps Dependencies) (*Module, error) {
	if db == nil {
		return nil, errors.New("shared MariaDB connection is required")
	}
	if redisClient == nil {
		return nil, errors.New("shared Redis client is required")
	}
	store, err := repository.NewWithBorrowedDB(db)
	if err != nil {
		return nil, fmt.Errorf("create Data borrowed Store: %w", err)
	}
	cacheAdapter, err := cache.NewGoRedis(redisClient)
	if err != nil {
		return nil, fmt.Errorf("create Data Redis Cache adapter: %w", err)
	}
	deps.Store = store
	deps.Cache = cacheAdapter
	return New(cfg, deps)
}

type Diagnostics interface {
	Ready(ctx context.Context) error
	ProviderDiagnostics() []map[string]any
}

// ProviderSummary 用于启动日志，记录实际启用的 Provider 与能力集合。
type ProviderSummary struct {
	All       []string // 实际装配的全部 Provider 名称，顺序遵循配置优先级。
	Quotes    []string // 实际具备 Quote 能力的 Provider 名称。
	DailyBars []string // 实际具备 DailyBars 能力的 Provider 名称。
}

// Module 封装 Data Application、Root 内部 HTTP Adapter、诊断能力及模块自有资源。
type Module struct {
	inProcessHandler http.Handler
	application      app.MarketDataReader
	diagnostics      Diagnostics
	summary          ProviderSummary
	store            *repository.Store
	// securityTradingStatus 是快照 Creator 的 PIT 交易状态来源。
	// 它必须来自 Data 自己的 Service（只读本地 append-only 版本表），不得由调用方注入。
	securityTradingStatus application.SecurityTradingStatusPITReader
	orderBook             application.OrderBookReader
	limitPool             application.LimitPoolReader
	cache                 cache.Cache
	logger                *slog.Logger
	baostockClient        *baostock.Client
	retentionStore        quoteRetentionStore
	retention             time.Duration
	lifecycleMu           sync.Mutex
	closeMu               sync.Mutex
	started               bool
	closing               bool
	closed                bool
	workerCancel          context.CancelFunc
	workerDone            chan struct{}
	closeErr              error
}

// New 根据已加载配置和调用方提供的基础设施依赖创建 Market Data Module。
// Store/Cache 由调用方持有；Module 只拥有并关闭自身创建的 BaoStock 客户端。
func New(cfg config.Config, deps Dependencies) (*Module, error) {
	if deps.RequireEgressDependencies {
		if err := configureEgressDependencies(cfg, &deps); err != nil { return nil, err }
		if err := validateEgressDependencies(cfg, deps); err != nil { return nil, err }
	}
	if strings.TrimSpace(cfg.MySQLDSN) != "" && deps.Store == nil {
		return nil, errors.New("MariaDB is configured but Store was not injected")
	}
	if strings.TrimSpace(cfg.RedisAddr) != "" && isNilEgressDependency(deps.Cache) {
		return nil, errors.New("Redis is configured but Cache was not injected")
	}
	if isNilEgressDependency(deps.Cache) {
		deps.Cache = cache.NewDisabled()
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	module := &Module{
		store:          deps.Store,
		cache:          deps.Cache,
		logger:         deps.Logger,
		retentionStore: deps.Store,
		retention:      cfg.QuoteRetention,
	}
	if err := module.build(cfg, deps); err != nil {
		_ = module.Close(context.Background())
		return nil, err
	}
	return module, nil
}

// Application 返回供模块内消费者调用的窄化 Application Port。
// InProcessHandler 返回由 Root Server 负责外层认证和传输策略的业务路由。
func (m *Module) InProcessHandler() http.Handler {
	if m == nil {
		return nil
	}
	return m.inProcessHandler
}

func (m *Module) Application() app.MarketDataReader {
	if m == nil {
		return nil
	}
	return m.application
}

// Diagnostics 返回模块就绪与 Provider 诊断能力。
func (m *Module) Diagnostics() Diagnostics {
	if m == nil {
		return nil
	}
	return m.diagnostics
}

// ProviderSummary 返回启动日志使用的 Provider 名称快照。
func (m *Module) ProviderSummary() ProviderSummary {
	if m == nil {
		return ProviderSummary{}
	}
	return ProviderSummary{
		All:       append([]string(nil), m.summary.All...),
		Quotes:    append([]string(nil), m.summary.Quotes...),
		DailyBars: append([]string(nil), m.summary.DailyBars...),
	}
}

func (m *Module) build(cfg config.Config, deps Dependencies) error {

	store := m.store
	c := m.cache
	logger := m.logger
	baostockClient := baostock.NewClient(baostock.Config{
		Host:           cfg.BaostockHost,
		Port:           cfg.BaostockPort,
		UserID:         cfg.BaostockUserID,
		Password:       cfg.BaostockPassword,
		ConnectTimeout: cfg.BaostockConnectTimeout,
		RequestTimeout: cfg.BaostockRequestTimeout,
		DialContext:    deps.BaoStockDialContext,
	})
	m.baostockClient = baostockClient
	available := map[string]provider.NamedProvider{
		"eastmoney": newEastmoneyProvider(cfg).WithHTTPDoers(deps.EastmoneyHTTPDoers),
		"hithink":   provider.NewHithinkConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.HithinkBaseURL, cfg.HithinkAPIKey, deps.HithinkHTTPDoer),
		"baostock":  provider.NewBaostock(baostockClient),
		"tencent":   provider.NewTencentConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.TencentQuoteURL, cfg.TencentKlineURL, cfg.TencentNoneKlineURL, cfg.TencentStockSearchURL, deps.TencentQuoteHTTPDoer, deps.TencentKlineHTTPDoer, deps.TencentNoneKlineHTTPDoer, deps.TencentSearchHTTPDoer),
		"sina":      provider.NewSinaConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.SinaQuoteURL, cfg.SinaKlineURL, deps.SinaQuoteHTTPDoer, deps.SinaKlineHTTPDoer),
		"yahoo":     provider.NewYahooFinanceWithHTTPDoer(cfg.ProviderTimeout, cfg.YahooChartURL, deps.YahooHTTPDoer),
		"netease":   provider.NewNeteaseConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.NeteaseQuoteURL, cfg.NeteaseHistoryURL, deps.NeteaseQuoteHTTPDoer, deps.NeteaseHistoryHTTPDoer),
		"tushare":   provider.NewTushareConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.TushareAPIURL, cfg.TushareToken, deps.TushareHTTPDoer),
		"tickflow":  provider.NewTickFlowConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.TickFlowAPIURL, cfg.TickFlowFreeAPIURL, cfg.TickFlowAPIKey, deps.TickFlowAuthenticatedHTTPDoer, deps.TickFlowPublicHTTPDoer),
		"pytdx":     provider.NewPytdxWithDialContext(cfg.ProviderTimeout, deps.PytdxDialContext, cfg.PytdxHosts...),
		"xueqiu":    provider.NewXueqiuConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.XueqiuBaseURL, cfg.XueqiuCookie, deps.XueqiuHTTPDoer),
	}
	allProviders := make([]provider.NamedProvider, 0, len(available))
	quoteProviders := make([]provider.QuoteProvider, 0, len(available))
	barProviders := make([]provider.DailyBarProvider, 0, len(available))
	stockBasicProviders := make([]provider.StockBasicProvider, 0, len(available))
	stockSearchProviders := make([]provider.StockSearchProvider, 0, len(available))
	activeProviders := make(map[string]provider.NamedProvider, len(available))
	sectorRankingProviders := make([]provider.SectorRankingProvider, 0, len(available))
	indexQuoteProviders := make([]provider.IndexQuoteProvider, 0, len(available))
	marketBreadthProviders := make([]provider.MarketBreadthProvider, 0, len(available))
	limitPoolProviders := make([]provider.LimitPoolProvider, 0, len(available))
	dragonTigerProviders := make([]provider.DragonTigerProvider, 0, len(available))
	announcementProviders := make([]provider.AnnouncementProvider, 0, len(available))
	stockBoardsProviders := make([]provider.StockBoardsProvider, 0, len(available))
	tradingCalendarProviders := make([]provider.TradingCalendarProvider, 0, len(available))
	securityTradingStatusProviders := make([]provider.SecurityTradingStatusProvider, 0, len(available))
	orderBookProviders := make([]provider.OrderBookProvider, 0, len(available))
	fundamentalsProviders := make([]provider.FundamentalsProvider, 0, len(available))
	valuationProviders := make([]provider.ValuationProvider, 0, len(available))
	indexCatalogProviders := make([]provider.IndexCatalogProvider, 0, len(available))
	chipDistributionProviders := make([]provider.ChipDistributionProvider, 0, len(available))
	capitalFlowProviders := make([]provider.CapitalFlowProvider, 0, len(available))
	marketCapitalFlowProviders := make([]provider.MarketCapitalFlowProvider, 0, len(available))
	hotRankingProviders := make([]provider.HotRankingProvider, 0, len(available))
	for _, name := range cfg.ProviderPriority {
		p, ok := available[name]
		if !ok {
			return fmt.Errorf("unknown provider %q in MARKET_DATA_PROVIDER_PRIORITY", name)
		}
		settings := cfg.ProviderSettings[name]
		if !settings.Enabled {
			continue
		}
		allProviders = append(allProviders, p)
		activeProviders[name] = p
		if settings.Quote {
			quoteProvider, ok := p.(provider.QuoteProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for quotes but does not implement QuoteProvider", name)
			}
			quoteProviders = append(quoteProviders, quoteProvider)
		}
		if settings.DailyBars {
			barProvider, ok := p.(provider.DailyBarProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for daily bars but does not implement DailyBarProvider", name)
			}
			barProviders = append(barProviders, barProvider)
		}
		if settings.StockBasic {
			stockBasicProvider, ok := p.(provider.StockBasicProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for stock basics but does not implement StockBasicProvider", name)
			}
			stockBasicProviders = append(stockBasicProviders, stockBasicProvider)
		}
		if settings.SectorRankings {
			sectorRankingProvider, ok := p.(provider.SectorRankingProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for sector rankings but does not implement SectorRankingProvider", name)
			}
			sectorRankingProviders = append(sectorRankingProviders, sectorRankingProvider)
		}
		if settings.IndexQuotes {
			indexQuoteProvider, ok := p.(provider.IndexQuoteProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for index quotes but does not implement IndexQuoteProvider", name)
			}
			indexQuoteProviders = append(indexQuoteProviders, indexQuoteProvider)
		}
		if settings.MarketBreadth {
			capability, ok := p.(provider.MarketBreadthProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for market breadth but does not implement MarketBreadthProvider", name)
			}
			marketBreadthProviders = append(marketBreadthProviders, capability)
		}
		if settings.LimitPools {
			capability, ok := p.(provider.LimitPoolProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for limit pools but does not implement LimitPoolProvider", name)
			}
			limitPoolProviders = append(limitPoolProviders, capability)
		}
		if settings.Announcements {
			capability, ok := p.(provider.AnnouncementProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for announcements but does not implement AnnouncementProvider", name)
			}
			announcementProviders = append(announcementProviders, capability)
		}
		if settings.DragonTiger {
			capability, ok := p.(provider.DragonTigerProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for dragon-tiger but does not implement DragonTigerProvider", name)
			}
			dragonTigerProviders = append(dragonTigerProviders, capability)
		}
		if settings.StockBoards {
			capability, ok := p.(provider.StockBoardsProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for stock boards but does not implement StockBoardsProvider", name)
			}
			stockBoardsProviders = append(stockBoardsProviders, capability)
		}
		if settings.TradingCalendar {
			capability, ok := p.(provider.TradingCalendarProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for trading calendar but does not implement TradingCalendarProvider", name)
			}
			tradingCalendarProviders = append(tradingCalendarProviders, capability)
		}
		if settings.SecurityTradingStatus {
			// 交易状态需要上市日期与交易日判定，把依赖和环境变量名一起报出来，
			// 避免运维只看到 "requires stock_basic" 却不知道该改哪一项。
			envPrefix := "MARKET_DATA_" + strings.ToUpper(name) + "_"
			if !settings.StockBasic {
				return fmt.Errorf("provider %q security_trading_status requires stock_basic for listing-date verification; set %sSTOCK_BASIC_ENABLED=true", name, envPrefix)
			}
			if !settings.TradingCalendar {
				return fmt.Errorf("provider %q security_trading_status requires trading_calendar for trading-day checks; set %sTRADING_CALENDAR_ENABLED=true", name, envPrefix)
			}
			capability, ok := p.(provider.SecurityTradingStatusProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for security trading status but does not implement SecurityTradingStatusProvider", name)
			}
			securityTradingStatusProviders = append(securityTradingStatusProviders, capability)
		}
		if settings.OrderBook {
			capability, ok := p.(provider.OrderBookProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for order book but does not implement OrderBookProvider", name)
			}
			orderBookProviders = append(orderBookProviders, capability)
		}
		if settings.Fundamentals {
			capability, ok := p.(provider.FundamentalsProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for fundamentals but does not implement FundamentalsProvider", name)
			}
			fundamentalsProviders = append(fundamentalsProviders, capability)
		}
		if settings.Valuations {
			capability, ok := p.(provider.ValuationProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for valuations but does not implement ValuationProvider", name)
			}
			valuationProviders = append(valuationProviders, capability)
		}
		if settings.IndexCatalog {
			capability, ok := p.(provider.IndexCatalogProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for index catalog but does not implement IndexCatalogProvider", name)
			}
			indexCatalogProviders = append(indexCatalogProviders, capability)
		}
		if settings.ChipDistribution {
			capability, ok := p.(provider.ChipDistributionProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for chip distribution but does not implement ChipDistributionProvider", name)
			}
			chipDistributionProviders = append(chipDistributionProviders, capability)
		}
		if settings.CapitalFlow {
			capability, ok := p.(provider.CapitalFlowProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for capital flow but does not implement CapitalFlowProvider", name)
			}
			capitalFlowProviders = append(capitalFlowProviders, capability)
		}
		if settings.MarketCapitalFlow {
			capability, ok := p.(provider.MarketCapitalFlowProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for market capital flow but does not implement MarketCapitalFlowProvider", name)
			}
			marketCapitalFlowProviders = append(marketCapitalFlowProviders, capability)
		}
		if settings.HotRankings {
			capability, ok := p.(provider.HotRankingProvider)
			if !ok {
				return fmt.Errorf("provider %q is configured for hot rankings but does not implement HotRankingProvider", name)
			}
			hotRankingProviders = append(hotRankingProviders, capability)
		}
	}
	// 股票搜索使用独立的源优先级：腾讯 Smartbox 按关键词检索，避免冷启动时扫描全市场目录；东方财富保留为后备。
	searchPriority := []string{"tencent", "eastmoney"}
	searchPriority = append(searchPriority, cfg.ProviderPriority...)
	seenSearchProviders := make(map[string]struct{}, len(searchPriority))
	for _, name := range searchPriority {
		if _, seen := seenSearchProviders[name]; seen {
			continue
		}
		seenSearchProviders[name] = struct{}{}
		p, enabled := activeProviders[name]
		if !enabled {
			continue
		}
		if !cfg.ProviderSettings[name].StockSearch {
			continue
		}
		searchProvider, ok := p.(provider.StockSearchProvider)
		if !ok {
			return fmt.Errorf("provider %q is configured for stock search but does not implement StockSearchProvider", name)
		}
		stockSearchProviders = append(stockSearchProviders, searchProvider)
	}
	if len(allProviders) == 0 {
		return errors.New("provider priority has no enabled providers")
	}
	// 证券目录使用独立的注册通道：它不属于搜索能力，也不受 stock_search 开关约束。
	// 顺序遵循 provider_priority —— Eastmoney 的 clist 目录优先，BaoStock 的 query_all_stock 目录作第二来源。
	stockUniverseProviders := make([]provider.StockUniverseProvider, 0, len(allProviders))
	for _, p := range allProviders {
		if universeProvider, ok := p.(provider.StockUniverseProvider); ok {
			stockUniverseProviders = append(stockUniverseProviders, universeProvider)
		}
	}
	ds := service.NewWithCapabilities(allProviders, quoteProviders, barProviders, c, store, cfg.QuoteCacheTTL, cfg.BarsCacheTTL, cfg.DefaultDailyBars, cfg.MaxDailyBars, service.ResilienceConfig{Retries: cfg.ProviderRetries, CircuitFailureThreshold: cfg.CircuitFailureThreshold, CircuitCooldown: cfg.CircuitCooldown}, logger)
	supplementProviders := make([]provider.SupplementProvider, 0, 1)
	if cfg.MXEnabled {
		mx, mxErr := provider.NewMiaoXiangWithHTTPDoer(cfg.MXAPIKey, cfg.MXAPIURL, cfg.MXAPITimeout, deps.MiaoXiangHTTPDoer)
		if mxErr != nil {
			return fmt.Errorf("configure MiaoXiang supplemental provider: %w", mxErr)
		}
		supplementProviders = append(supplementProviders, mx)
	}
	ds.SetSupplementProviders(supplementProviders)
	ds.SetStockBasicProviders(stockBasicProviders)
	ds.SetStockSearchProviders(stockSearchProviders)
	ds.SetStockUniverseProviders(stockUniverseProviders)
	ds.SetSectorRankingProviders(sectorRankingProviders)
	ds.SetIndexQuoteProviders(indexQuoteProviders)
	ds.SetMarketBreadthProviders(marketBreadthProviders)
	ds.SetLimitPoolProviders(limitPoolProviders)
	ds.SetDragonTigerProviders(dragonTigerProviders)
	ds.SetAnnouncementProviders(announcementProviders)
	ds.SetStockBoardsProviders(stockBoardsProviders)
	ds.SetTradingCalendarProviders(tradingCalendarProviders)
	ds.SetSecurityTradingStatusProviders(securityTradingStatusProviders)
	ds.SetOrderBookProviders(orderBookProviders)
	ds.SetFundamentalsProviders(fundamentalsProviders)
	ds.SetValuationProviders(valuationProviders)
	ds.SetIndexCatalogProviders(indexCatalogProviders)
	ds.SetChipDistributionProviders(chipDistributionProviders)
	ds.SetCapitalFlowProviders(capitalFlowProviders)
	ds.SetMarketCapitalFlowProviders(marketCapitalFlowProviders)
	ds.SetHotRankingProviders(hotRankingProviders)
	var priceLimitEventProviders []provider.PriceLimitEventProvider
	for _, p := range allProviders {
		if eventProvider, ok := p.(provider.PriceLimitEventProvider); ok {
			priceLimitEventProviders = append(priceLimitEventProviders, eventProvider)
		}
	}
	if len(priceLimitEventProviders) > 0 {
		ds.SetPriceLimitEventProviders(priceLimitEventProviders)
	}

	sourceStatuses := httpapi.BuildSourceStatuses(httpapi.SourceCapabilities{
		All: allProviders, Quotes: quoteProviders, DailyBars: barProviders,
		StockBasic: stockBasicProviders, StockSearch: stockSearchProviders,
		SectorRankings: sectorRankingProviders, IndexQuotes: indexQuoteProviders,
		MarketBreadth: marketBreadthProviders, LimitPools: limitPoolProviders,
		DragonTiger: dragonTigerProviders, Announcements: announcementProviders,
		StockBoards: stockBoardsProviders, TradingCalendar: tradingCalendarProviders,
		SecurityTradingStatus: securityTradingStatusProviders, Fundamentals: fundamentalsProviders,
		Valuations: valuationProviders, IndexCatalog: indexCatalogProviders,
		ChipDistribution: chipDistributionProviders, CapitalFlow: capitalFlowProviders,
		MarketCapitalFlow: marketCapitalFlowProviders, HotRankings: hotRankingProviders,
		Supplements: supplementProviders,
	})
	handler := httpapi.NewWithApplication(cfg.Adjustment, httpapi.ApplicationDependencies{
		Quotes: ds, MarketOverview: ds, Securities: ds, Fundamentals: ds,
		Index: ds, Trading: ds, Diagnostics: ds,
	}, sourceStatuses, cfg.MaxDailyBars, cfg.RequestTimeout, logger)
	m.diagnostics = ds
	m.securityTradingStatus = ds
	m.orderBook = ds
	m.limitPool = ds
	reader, err := application.NewReader(ds)
	if err != nil {
		return err
	}
	m.application = reader
	m.inProcessHandler = handler.InProcessHandler()
	m.summary = ProviderSummary{
		All:       providerNames(allProviders),
		Quotes:    providerNames(quoteProviders),
		DailyBars: providerNames(barProviders),
	}
	return nil

}

func providerNames[T provider.NamedProvider](providers []T) []string {
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		names = append(names, p.Name())
	}
	return names
}
