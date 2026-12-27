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

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/application"
	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/config"
	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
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
	// RequireEgressDependencies requires generic Root-owned binders for active provider destinations.
	RequireEgressDependencies bool
	// Generic Root-owned egress binders; Provider endpoint selection remains inside Data.
	BindHTTPDestination           func(rawURL, dependency string) (marketdatacontract.HTTPDoer, error)
	BindTCPDestinations           func(endpoints []string) (marketdatacontract.DialContextFunc, error)
	store                         *repository.Store
	cache                         cache.Cache
	Logger                        *slog.Logger
	tushareHTTPDoer               provider.HTTPDoer
	hithinkHTTPDoer               provider.HTTPDoer
	tickFlowAuthenticatedHTTPDoer provider.HTTPDoer
	tickFlowPublicHTTPDoer        provider.HTTPDoer
	xueqiuHTTPDoer                provider.HTTPDoer
	yahooHTTPDoer                 provider.HTTPDoer
	neteaseQuoteHTTPDoer          provider.HTTPDoer
	neteaseHistoryHTTPDoer        provider.HTTPDoer
	tencentQuoteHTTPDoer          provider.HTTPDoer
	tencentKlineHTTPDoer          provider.HTTPDoer
	tencentNoneKlineHTTPDoer      provider.HTTPDoer
	tencentSearchHTTPDoer         provider.HTTPDoer
	sinaQuoteHTTPDoer             provider.HTTPDoer
	sinaKlineHTTPDoer             provider.HTTPDoer
	eastmoneyHTTPDoers            map[string]provider.HTTPDoer
	miaoXiangHTTPDoer             provider.HTTPDoer
	pytdxDialContext              transport.DialContextFunc
	baoStockDialContext           transport.DialContextFunc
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
func NewWithResources(cfg marketdatacontract.Config, db *sql.DB, redisClient redis.UniversalClient, deps Dependencies) (*Module, error) {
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
	deps.store = store
	deps.cache = cacheAdapter
	return new(cfg, deps)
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
	application      marketdataapp.MarketDataReader
	dailyBarsV2      marketdataapp.DailyBarsV2Reader
	securitySearch   marketdataapp.SecuritySearchReader
	diagnostics      Diagnostics
	summary          ProviderSummary
	store            *repository.Store
	// securityTradingStatus 是快照 Creator 的 PIT 交易状态来源。
	// 它必须来自 Data 自己的 Service（只读本地 append-only 版本表），不得由调用方注入。
	securityTradingStatus        application.SecurityTradingStatusPITReader
	prepareSecurityTradingStatus func(context.Context, string, string) error
	orderBook                    application.OrderBookReader
	limitPool                    application.LimitPoolReader
	cache                        cache.Cache
	logger                       *slog.Logger
	baostockClient               *baostock.Client
	retentionStore               quoteRetentionStore
	retention                    time.Duration
	lifecycleMu                  sync.Mutex
	closeMu                      sync.Mutex
	started                      bool
	closing                      bool
	closed                       bool
	workerCancel                 context.CancelFunc
	workerDone                   chan struct{}
	closeErr                     error
}

// New 根据已加载配置和调用方提供的基础设施依赖创建 Market Data Module。
// Store/Cache 由调用方持有；Module 只拥有并关闭自身创建的 BaoStock 客户端。
func new(cfg config.Config, deps Dependencies) (*Module, error) {
	if deps.RequireEgressDependencies {
		if err := configureEgressDependencies(cfg, &deps); err != nil {
			return nil, err
		}
		if err := validateEgressDependencies(cfg, deps); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(cfg.MySQLDSN) != "" && deps.store == nil {
		return nil, errors.New("MariaDB is configured but Store was not injected")
	}
	if strings.TrimSpace(cfg.RedisAddr) != "" && isNilEgressDependency(deps.cache) {
		return nil, errors.New("Redis is configured but Cache was not injected")
	}
	if isNilEgressDependency(deps.cache) {
		deps.cache = cache.NewDisabled()
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	module := &Module{
		store:          deps.store,
		cache:          deps.cache,
		logger:         deps.Logger,
		retentionStore: deps.store,
		retention:      cfg.QuoteRetention,
	}
	if err := module.build(cfg, deps); err != nil {
		_ = module.Close(context.Background())
		return nil, err
	}
	return module, nil
}

// InProcessHandler 返回由 Root Server 负责外层认证和传输策略的业务路由。
func (m *Module) InProcessHandler() http.Handler {
	if m == nil {
		return nil
	}
	return m.inProcessHandler
}

// Application 返回 Data 对外公开的只读 Application Port。
//
// Server 通过这个窄接口装配问股等消费者，不需要访问 Data 的私有字段，
// 也不会因此暴露 Provider、Repository 或缓存实现。
func (m *Module) Application() marketdataapp.MarketDataReader {
	if m == nil {
		return nil
	}
	return m.application
}

// GetDailyBarsV2 通过 Data 自有 Application Port 读取当前视图或 PIT 日线。
// SystemObservedAtCutoff=nil 时复用 Data 的缓存、数据库和 Provider 缺口补齐流程。
func (m *Module) GetDailyBarsV2(ctx context.Context, query marketdataapp.DailyBarsQuery) (marketdataapp.DailyBarsV2Snapshot, error) {
	if m == nil || m.dailyBarsV2 == nil {
		return marketdataapp.DailyBarsV2Snapshot{}, errors.New("Market Data DailyBarsV2 Application Port is unavailable")
	}
	return m.dailyBarsV2.GetDailyBarsV2(ctx, query)
}

// GetTradingCalendarAsOf 通过现有 Reader 读取不可变历史交易日历。
func (m *Module) GetTradingCalendarAsOf(ctx context.Context, startDate, endDate string, asOf time.Time) (marketdataapp.TradingCalendarSnapshot, error) {
	if m == nil || m.application == nil {
		return marketdataapp.TradingCalendarSnapshot{}, errors.New("Market Data Application is unavailable")
	}
	reader, ok := m.application.(marketdataapp.TradingCalendarReader)
	if !ok {
		return marketdataapp.TradingCalendarSnapshot{}, errors.New("Market Data historical trading-calendar reader is unavailable")
	}
	return reader.GetTradingCalendarAsOf(ctx, startDate, endDate, asOf)
}

// GetHistoricalSecurityIdentityAsOf 通过 Data 本地 PIT 版本表读取指定日期的历史证券身份。
func (m *Module) GetHistoricalSecurityIdentityAsOf(ctx context.Context, symbol, tradeDate string, asOf time.Time) (marketdataapp.HistoricalSecurityIdentitySnapshot, error) {
	if m == nil || m.securityTradingStatus == nil {
		return marketdataapp.HistoricalSecurityIdentitySnapshot{}, errors.New("Market Data historical security-identity reader is unavailable")
	}
	record, err := m.securityTradingStatus.SecurityTradingStatusAsOf(ctx, symbol, tradeDate, asOf)
	if err != nil {
		return marketdataapp.HistoricalSecurityIdentitySnapshot{}, err
	}
	if record == nil {
		return marketdataapp.HistoricalSecurityIdentitySnapshot{}, errors.New("Market Data returned an empty historical security identity")
	}
	reader, err := application.NewHistoricalSecurityIdentityReader(m.securityTradingStatus)
	if err != nil { return marketdataapp.HistoricalSecurityIdentitySnapshot{}, err }
	return reader.GetHistoricalSecurityIdentityAsOf(ctx, symbol, tradeDate, asOf)
}

// SearchStocks 通过 Data 自有证券搜索 Application Port 检索名称或代码，不暴露 Provider 实现。
func (m *Module) SearchStocks(ctx context.Context, query marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error) {
	if m == nil || m.securitySearch == nil {
		return marketdataapp.SecuritySearchSnapshot{}, errors.New("Market Data security-search Application Port is unavailable")
	}
	return m.securitySearch.SearchStocks(ctx, query)
}

// ResolveSecurityName 通过 Data 的 Quote Application Port 读取证券名称；失败时由调用方降级。
func (m *Module) ResolveSecurityName(ctx context.Context, symbol string) (string, error) {
	if m == nil || m.application == nil || ctx == nil || strings.TrimSpace(symbol) == "" {
		return "", errors.New("Market Data security-name reader is unavailable")
	}
	quote, err := m.application.GetQuote(ctx, strings.TrimSpace(symbol))
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(quote.Name)
	if name == "" {
		return "", errors.New("Market Data Quote returned no security name")
	}
	return name, nil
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
		DialContext:    deps.baoStockDialContext,
	})
	m.baostockClient = baostockClient
	available := map[string]provider.NamedProvider{
		"eastmoney": newEastmoneyProvider(cfg).WithHTTPDoers(deps.eastmoneyHTTPDoers),
		"hithink":   provider.NewHithinkConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.HithinkBaseURL, cfg.HithinkAPIKey, deps.hithinkHTTPDoer),
		"baostock":  provider.NewBaostock(baostockClient),
		"tencent":   provider.NewTencentConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.TencentQuoteURL, cfg.TencentKlineURL, cfg.TencentNoneKlineURL, cfg.TencentStockSearchURL, deps.tencentQuoteHTTPDoer, deps.tencentKlineHTTPDoer, deps.tencentNoneKlineHTTPDoer, deps.tencentSearchHTTPDoer),
		"sina":      provider.NewSinaConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.SinaQuoteURL, cfg.SinaKlineURL, deps.sinaQuoteHTTPDoer, deps.sinaKlineHTTPDoer),
		"yahoo":     provider.NewYahooFinanceWithHTTPDoer(cfg.ProviderTimeout, cfg.YahooChartURL, deps.yahooHTTPDoer),
		"netease":   provider.NewNeteaseConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.NeteaseQuoteURL, cfg.NeteaseHistoryURL, deps.neteaseQuoteHTTPDoer, deps.neteaseHistoryHTTPDoer),
		"tushare":   provider.NewTushareConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.TushareAPIURL, cfg.TushareToken, deps.tushareHTTPDoer),
		"tickflow":  provider.NewTickFlowConfiguredWithHTTPDoers(cfg.ProviderTimeout, cfg.TickFlowAPIURL, cfg.TickFlowFreeAPIURL, cfg.TickFlowAPIKey, deps.tickFlowAuthenticatedHTTPDoer, deps.tickFlowPublicHTTPDoer),
		"pytdx":     provider.NewPytdxWithDialContext(cfg.ProviderTimeout, deps.pytdxDialContext, cfg.PytdxHosts...),
		"xueqiu":    provider.NewXueqiuConfiguredWithHTTPDoer(cfg.ProviderTimeout, cfg.XueqiuBaseURL, cfg.XueqiuCookie, deps.xueqiuHTTPDoer),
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
	historicalRiskWarningProviders := make([]provider.HistoricalRiskWarningProvider, 0, len(available))
	historicalSecurityNameProviders := make([]provider.HistoricalSecurityNameProvider, 0, len(available))
	securityTradingStatusProviders := make([]provider.SecurityTradingStatusProvider, 0, len(available))
	historicalSuspensionProviders := make([]provider.HistoricalSuspensionProvider, 0, len(available))
	orderBookProviders := make([]provider.OrderBookProvider, 0, len(available))
	fundamentalsProviders := make([]provider.FundamentalsProvider, 0, len(available))
	fundamentalStatementProviders := make([]provider.FundamentalStatementsProvider, 0, len(available))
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
		if capability, ok := p.(provider.HistoricalRiskWarningProvider); ok {
			historicalRiskWarningProviders = append(historicalRiskWarningProviders, capability)
		}
		if capability, ok := p.(provider.HistoricalSecurityNameProvider); ok {
			historicalSecurityNameProviders = append(historicalSecurityNameProviders, capability)
		}
		if settings.DailyBars {
			if capability, ok := p.(provider.HistoricalSuspensionProvider); ok {
				historicalSuspensionProviders = append(historicalSuspensionProviders, capability)
			}
		}
		if settings.Quote {
			quoteProvider, ok := p.(provider.QuoteProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "quotes")
			} else {
				quoteProviders = append(quoteProviders, quoteProvider)
			}
		}
		if settings.DailyBars {
			barProvider, ok := p.(provider.DailyBarProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "daily bars")
			} else {
				barProviders = append(barProviders, barProvider)
			}
		}
		if settings.StockBasic {
			stockBasicProvider, ok := p.(provider.StockBasicProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "stock basics")
			} else {
				stockBasicProviders = append(stockBasicProviders, stockBasicProvider)
			}
		}
		if settings.SectorRankings {
			sectorRankingProvider, ok := p.(provider.SectorRankingProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "sector rankings")
			} else {
				sectorRankingProviders = append(sectorRankingProviders, sectorRankingProvider)
			}
		}
		if settings.IndexQuotes {
			indexQuoteProvider, ok := p.(provider.IndexQuoteProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "index quotes")
			} else {
				indexQuoteProviders = append(indexQuoteProviders, indexQuoteProvider)
			}
		}
		if settings.MarketBreadth {
			capability, ok := p.(provider.MarketBreadthProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "market breadth")
			} else {
				marketBreadthProviders = append(marketBreadthProviders, capability)
			}
		}
		if settings.LimitPools {
			capability, ok := p.(provider.LimitPoolProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "limit pools")
			} else {
				limitPoolProviders = append(limitPoolProviders, capability)
			}
		}
		if settings.Announcements {
			capability, ok := p.(provider.AnnouncementProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "announcements")
			} else {
				announcementProviders = append(announcementProviders, capability)
			}
		}
		if settings.DragonTiger {
			capability, ok := p.(provider.DragonTigerProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "dragon-tiger")
			} else {
				dragonTigerProviders = append(dragonTigerProviders, capability)
			}
		}
		if settings.StockBoards {
			capability, ok := p.(provider.StockBoardsProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "stock boards")
			} else {
				stockBoardsProviders = append(stockBoardsProviders, capability)
			}
		}
		if settings.TradingCalendar {
			capability, ok := p.(provider.TradingCalendarProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "trading calendar")
			} else {
				tradingCalendarProviders = append(tradingCalendarProviders, capability)
			}
		}
		if settings.SecurityTradingStatus {
			// 上市日期可从独立 StockBasicProvider 回退获取；Tushare 当前实现的
			// 交易日判定仍直接使用 trade_cal，因此暂时保留 TradingCalendar 能力开关要求。
			if !settings.TradingCalendar {
				envPrefix := "MARKET_DATA_" + strings.ToUpper(name) + "_"
				return fmt.Errorf("provider %q security_trading_status requires trading_calendar for trading-day checks; set %sTRADING_CALENDAR_ENABLED=true", name, envPrefix)
			}
			capability, ok := p.(provider.SecurityTradingStatusProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "security trading status")
			} else {
				securityTradingStatusProviders = append(securityTradingStatusProviders, capability)
			}
		}
		if settings.OrderBook {
			capability, ok := p.(provider.OrderBookProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "order book")
			} else {
				orderBookProviders = append(orderBookProviders, capability)
			}
		}
		if settings.Fundamentals {
			capability, ok := p.(provider.FundamentalsProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "fundamentals")
			} else {
				fundamentalsProviders = append(fundamentalsProviders, capability)
			}
			if statementCapability, ok := p.(provider.FundamentalStatementsProvider); ok {
				fundamentalStatementProviders = append(fundamentalStatementProviders, statementCapability)
			}
		}
		if settings.Valuations {
			capability, ok := p.(provider.ValuationProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "valuations")
			} else {
				valuationProviders = append(valuationProviders, capability)
			}
		}
		if settings.IndexCatalog {
			capability, ok := p.(provider.IndexCatalogProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "index catalog")
			} else {
				indexCatalogProviders = append(indexCatalogProviders, capability)
			}
		}
		if settings.ChipDistribution {
			capability, ok := p.(provider.ChipDistributionProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "chip distribution")
			} else {
				chipDistributionProviders = append(chipDistributionProviders, capability)
			}
		}
		if settings.CapitalFlow {
			capability, ok := p.(provider.CapitalFlowProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "capital flow")
			} else {
				capitalFlowProviders = append(capitalFlowProviders, capability)
			}
		}
		if settings.MarketCapitalFlow {
			capability, ok := p.(provider.MarketCapitalFlowProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "market capital flow")
			} else {
				marketCapitalFlowProviders = append(marketCapitalFlowProviders, capability)
			}
		}
		if settings.HotRankings {
			capability, ok := p.(provider.HotRankingProvider)
			if !ok {
				logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "hot rankings")
			} else {
				hotRankingProviders = append(hotRankingProviders, capability)
			}
		}
	}
	// Tushare 的上市日期是交易状态复合事实中的一个子能力；
	// 使用已按全局 Provider 优先级装配的 StockBasicProvider 作为后备来源。
	if tushare, ok := available["tushare"].(*provider.Tushare); ok {
		tushare.SetStockBasicFallbackProviders(stockBasicProviders)
		calendarFallbacks := make([]provider.TradingCalendarProvider, 0, len(tradingCalendarProviders))
		for _, calendarProvider := range tradingCalendarProviders {
			if calendarProvider.Name() != tushare.Name() {
				calendarFallbacks = append(calendarFallbacks, calendarProvider)
			}
		}
		tushare.SetTradingCalendarFallbackProviders(calendarFallbacks)
		riskWarningFallbacks := make([]provider.HistoricalRiskWarningProvider, 0, len(historicalRiskWarningProviders))
		for _, riskWarningProvider := range historicalRiskWarningProviders {
			if riskWarningProvider.Name() != tushare.Name() {
				riskWarningFallbacks = append(riskWarningFallbacks, riskWarningProvider)
			}
		}
		tushare.SetHistoricalRiskWarningFallbackProviders(riskWarningFallbacks)
		securityNameFallbacks := make([]provider.HistoricalSecurityNameProvider, 0, len(historicalSecurityNameProviders))
		for _, nameProvider := range historicalSecurityNameProviders {
			if nameProvider.Name() != tushare.Name() {
				securityNameFallbacks = append(securityNameFallbacks, nameProvider)
			}
		}
		tushare.SetHistoricalSecurityNameFallbackProviders(securityNameFallbacks)
		suspensionFallbacks := make([]provider.HistoricalSuspensionProvider, 0, len(historicalSuspensionProviders))
		for _, suspensionProvider := range historicalSuspensionProviders {
			if suspensionProvider.Name() != tushare.Name() {
				suspensionFallbacks = append(suspensionFallbacks, suspensionProvider)
			}
		}
		tushare.SetHistoricalSuspensionFallbackProviders(suspensionFallbacks)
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
			logger.Warn("Provider 已启用但当前实现未提供该能力", "provider", name, "capability", "stock search")
		} else {
			stockSearchProviders = append(stockSearchProviders, searchProvider)
		}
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
		mx, mxErr := provider.NewMiaoXiangWithHTTPDoer(cfg.MXAPIKey, cfg.MXAPIURL, cfg.MXAPITimeout, deps.miaoXiangHTTPDoer)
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
	ds.SetFundamentalStatementProviders(fundamentalStatementProviders)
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
	m.prepareSecurityTradingStatus = func(ctx context.Context, symbol, tradeDate string) error {
		_, err := ds.SecurityTradingStatus(ctx, symbol, tradeDate)
		return err
	}
	m.orderBook = ds
	m.limitPool = ds
	reader, err := application.NewReader(ds)
	if err != nil {
		return err
	}
	m.application = reader
	m.dailyBarsV2 = reader
	m.securitySearch = reader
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
