package bootstrap

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"example.com/stock-analysis-flow/internal/marketdata/config"
	"example.com/stock-analysis-flow/internal/marketdata/provider"

	"github.com/injoyai/tdx"
)

func configureEgressDependencies(cfg config.Config, deps *Dependencies) error {
	if deps == nil {
		return errors.New("Market Data dependencies are required")
	}
	if deps.BindHTTPDestination == nil {
		return missingEgress("HTTP destination binder")
	}
	if deps.BindTCPDestinations == nil {
		return missingEgress("TCP destination binder")
	}
	deps.eastmoneyHTTPDoers = make(map[string]provider.HTTPDoer)
	bind := func(raw, dependency string) (provider.HTTPDoer, error) {
		return deps.BindHTTPDestination(raw, dependency)
	}

	eastmoneyEndpoints := []string{
		cfg.EastmoneyQuoteURL, cfg.EastmoneyKlineURL, cfg.EastmoneyStockBasicURL,
		cfg.EastmoneySectorRankingURL, cfg.EastmoneyIndexURL, cfg.EastmoneyMarketStocksURL,
		cfg.EastmoneyLimitPoolBaseURL, cfg.EastmoneyStockBoardsURL, cfg.EastmoneyDragonTigerURL,
		cfg.EastmoneyAnnouncementsURL, cfg.EastmoneyHotRankingsURL, cfg.EastmoneyHotSurgeURL,
		cfg.EastmoneyCapitalFlowURL,
	}
	if marketDataProviderActive(cfg, "eastmoney") {
		for _, endpoint := range eastmoneyEndpoints {
			if strings.TrimSpace(endpoint) == "" {
				continue
			}
			doer, err := bind(endpoint, "market_data_eastmoney")
			if err != nil {
				return err
			}
			origin, err := endpointOrigin(endpoint)
			if err != nil {
				return err
			}
			deps.eastmoneyHTTPDoers[origin] = doer
		}
	}

	var err error
	settings := cfg.ProviderSettings
	if marketDataProviderActive(cfg, "hithink") {
		if deps.hithinkHTTPDoer, err = bind(cfg.HithinkBaseURL, "market_data_hithink"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "tencent") {
		if settings["tencent"].Quote {
			if deps.tencentQuoteHTTPDoer, err = bind(cfg.TencentQuoteURL, "market_data_tencent"); err != nil {
				return err
			}
		}
		if settings["tencent"].DailyBars {
			if deps.tencentKlineHTTPDoer, err = bind(cfg.TencentKlineURL, "market_data_tencent"); err != nil {
				return err
			}
			if deps.tencentNoneKlineHTTPDoer, err = bind(cfg.TencentNoneKlineURL, "market_data_tencent"); err != nil {
				return err
			}
		}
		if settings["tencent"].StockSearch {
			if deps.tencentSearchHTTPDoer, err = bind(cfg.TencentStockSearchURL, "market_data_tencent"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "sina") {
		if settings["sina"].Quote {
			if deps.sinaQuoteHTTPDoer, err = bind(cfg.SinaQuoteURL, "market_data_sina"); err != nil {
				return err
			}
		}
		if settings["sina"].DailyBars {
			if deps.sinaKlineHTTPDoer, err = bind(cfg.SinaKlineURL, "market_data_sina"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "yahoo") {
		if deps.yahooHTTPDoer, err = bind(cfg.YahooChartURL, "market_data_yahoo"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "netease") {
		if settings["netease"].Quote {
			if deps.neteaseQuoteHTTPDoer, err = bind(cfg.NeteaseQuoteURL, "market_data_netease"); err != nil {
				return err
			}
		}
		if settings["netease"].DailyBars {
			if deps.neteaseHistoryHTTPDoer, err = bind(cfg.NeteaseHistoryURL, "market_data_netease"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "tushare") {
		if deps.tushareHTTPDoer, err = bind(cfg.TushareAPIURL, "market_data_tushare"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "tickflow") {
		tickflowSettings := settings["tickflow"]
		if tickflowSettings.Quote || tickflowSettings.IndexQuotes || tickflowSettings.MarketBreadth ||
			tickflowSettings.SectorRankings || (tickflowSettings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) != "") {
			if deps.tickFlowAuthenticatedHTTPDoer, err = bind(cfg.TickFlowAPIURL, "market_data_tickflow"); err != nil {
				return err
			}
		}
		if tickflowSettings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) == "" {
			if deps.tickFlowPublicHTTPDoer, err = bind(cfg.TickFlowFreeAPIURL, "market_data_tickflow_public"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "pytdx") {
		pytdxHosts := append([]string(nil), cfg.PytdxHosts...)
		if len(pytdxHosts) == 0 {
			pytdxHosts = append(pytdxHosts, tdx.Hosts...)
		}
		for i, host := range pytdxHosts {
			pytdxHosts[i], err = normalizeMarketDataTCPAddress(host)
			if err != nil {
				return fmt.Errorf("invalid Pytdx endpoint: %w", err)
			}
		}
		deps.pytdxDialContext, err = deps.BindTCPDestinations(pytdxHosts)
		if err != nil {
			return fmt.Errorf("configure Pytdx controlled TCP egress: %w", err)
		}
	}
	if marketDataProviderActive(cfg, "baostock") {
		baostockAddress := net.JoinHostPort(strings.Trim(cfg.BaostockHost, "[]"), strconv.Itoa(cfg.BaostockPort))
		baostockAddress, err = normalizeMarketDataTCPAddress(baostockAddress)
		if err != nil {
			return fmt.Errorf("invalid BaoStock endpoint: %w", err)
		}
		deps.baoStockDialContext, err = deps.BindTCPDestinations([]string{baostockAddress})
		if err != nil {
			return fmt.Errorf("configure BaoStock controlled TCP egress: %w", err)
		}
	}
	if marketDataProviderActive(cfg, "xueqiu") {
		if deps.xueqiuHTTPDoer, err = bind(cfg.XueqiuBaseURL, "market_data_xueqiu"); err != nil {
			return err
		}
	}
	if cfg.MXEnabled {
		if deps.miaoXiangHTTPDoer, err = bind(cfg.MXAPIURL, "market_data_miaoxiang"); err != nil {
			return err
		}
	}

	return nil
}


func endpointOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Host == "" {
		return "", fmt.Errorf("invalid Market Data endpoint origin")
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), nil
}

func marketDataProviderActive(cfg config.Config, name string) bool {
	inPriority := false
	for _, configured := range cfg.ProviderPriority {
		if configured == name {
			inPriority = true
			break
		}
	}
	if !inPriority {
		return false
	}
	settings, ok := cfg.ProviderSettings[name]
	return ok && settings.Enabled && hasConfiguredProviderCapability(settings)
}

func newEastmoneyProvider(cfg config.Config) *provider.Eastmoney {
	return provider.NewEastmoneyConfiguredWithAnnouncements(
		cfg.ProviderTimeout, cfg.EastmoneyQuoteURL, cfg.EastmoneyKlineURL,
		cfg.EastmoneyStockBasicURL, cfg.EastmoneySectorRankingURL, cfg.EastmoneyIndexURL,
		cfg.EastmoneyMarketStocksURL, cfg.EastmoneyLimitPoolBaseURL, cfg.EastmoneyStockBoardsURL,
		cfg.EastmoneyDragonTigerURL, cfg.EastmoneyAnnouncementsURL, cfg.EastmoneyUT,
	).WithHotRankingURLs(cfg.EastmoneyHotRankingsURL, cfg.EastmoneyHotSurgeURL).WithCapitalFlowURL(cfg.EastmoneyCapitalFlowURL)
}

// validateEgressDependencies 仅校验实际启用 Provider 的出站注入是否完整。
// 具体 BoundDoer/BoundDialer 的目标地址、DNS/IP 和重定向策略由 Root 负责。
func validateEgressDependencies(cfg config.Config, deps Dependencies) error {
	for _, name := range cfg.ProviderPriority {
		settings := cfg.ProviderSettings[name]
		if !settings.Enabled || !hasConfiguredProviderCapability(settings) {
			continue
		}
		if name == "eastmoney" {
			origins, err := newEastmoneyProvider(cfg).HTTPOriginsForCapabilities(provider.EastmoneyCapabilities{
				Quote: settings.Quote, DailyBars: settings.DailyBars, StockBasic: settings.StockBasic,
				StockSearch: settings.StockSearch, SectorRankings: settings.SectorRankings, IndexQuotes: settings.IndexQuotes,
				MarketBreadth: settings.MarketBreadth, LimitPools: settings.LimitPools, StockBoards: settings.StockBoards,
				Announcements: settings.Announcements, DragonTiger: settings.DragonTiger, ChipDistribution: settings.ChipDistribution,
				CapitalFlow: settings.CapitalFlow, HotRankings: settings.HotRankings,
				OrderBook: settings.OrderBook, Valuations: settings.Valuations,
			})
			if err != nil {
				return fmt.Errorf("controlled egress for eastmoney: %w", err)
			}
			for _, origin := range origins {
				if isNilEgressDependency(deps.eastmoneyHTTPDoers[origin]) {
					return fmt.Errorf("controlled egress dependency missing: eastmoney origin %q", origin)
				}
			}
			continue
		}
		switch name {
		case "hithink":
			if isNilEgressDependency(deps.hithinkHTTPDoer) {
				return missingEgress("hithink HTTP")
			}
		case "baostock":
			if isNilEgressDependency(deps.baoStockDialContext) {
				return missingEgress("baostock TCP")
			}
		case "tencent":
			if settings.Quote && isNilEgressDependency(deps.tencentQuoteHTTPDoer) {
				return missingEgress("tencent quote HTTP")
			}
			if settings.DailyBars && (isNilEgressDependency(deps.tencentKlineHTTPDoer) || isNilEgressDependency(deps.tencentNoneKlineHTTPDoer)) {
				return missingEgress("tencent daily-bars HTTP endpoints")
			}
			if settings.StockSearch && isNilEgressDependency(deps.tencentSearchHTTPDoer) {
				return missingEgress("tencent stock-search HTTP")
			}
		case "sina":
			if settings.Quote && isNilEgressDependency(deps.sinaQuoteHTTPDoer) {
				return missingEgress("sina quote HTTP")
			}
			if settings.DailyBars && isNilEgressDependency(deps.sinaKlineHTTPDoer) {
				return missingEgress("sina daily-bars HTTP")
			}
		case "yahoo":
			if isNilEgressDependency(deps.yahooHTTPDoer) {
				return missingEgress("yahoo HTTP")
			}
		case "netease":
			if settings.Quote && isNilEgressDependency(deps.neteaseQuoteHTTPDoer) {
				return missingEgress("netease quote HTTP")
			}
			if settings.DailyBars && isNilEgressDependency(deps.neteaseHistoryHTTPDoer) {
				return missingEgress("netease history HTTP")
			}
		case "tushare":
			if isNilEgressDependency(deps.tushareHTTPDoer) {
				return missingEgress("tushare HTTP")
			}
		case "tickflow":
			// Quote、指数、广度和行业排名走授权 API；日 K 在配置 API Key 时也走授权 API，
			// 未配置 Key 时才走 free API。只校验本次配置可能实际使用的出口。
			tickflowAuthenticated := settings.Quote || settings.IndexQuotes ||
				settings.MarketBreadth || settings.SectorRankings ||
				(settings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) != "")
			tickflowPublic := settings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) == ""
			if tickflowAuthenticated && isNilEgressDependency(deps.tickFlowAuthenticatedHTTPDoer) {
				return missingEgress("tickflow authenticated HTTP")
			}
			if tickflowPublic && isNilEgressDependency(deps.tickFlowPublicHTTPDoer) {
				return missingEgress("tickflow public HTTP")
			}
		case "pytdx":
			if isNilEgressDependency(deps.pytdxDialContext) {
				return missingEgress("pytdx TCP")
			}
		case "xueqiu":
			if isNilEgressDependency(deps.xueqiuHTTPDoer) {
				return missingEgress("xueqiu HTTP")
			}
		default:
			return fmt.Errorf("controlled egress validation does not recognize provider %q", name)
		}
	}
	if cfg.MXEnabled && isNilEgressDependency(deps.miaoXiangHTTPDoer) {
		return missingEgress("miao-xiang HTTP")
	}
	return nil
}

// hasConfiguredProviderCapability 避免仅启用 Provider 开关、但未启用任何业务能力时，
// 对不会被调用的网络出口提出装配要求。
func hasConfiguredProviderCapability(settings config.ProviderSettings) bool {
	return settings.Quote || settings.DailyBars || settings.StockBasic || settings.StockSearch ||
		settings.SectorRankings || settings.IndexQuotes || settings.MarketBreadth ||
		settings.LimitPools || settings.StockBoards || settings.TradingCalendar ||
		settings.SecurityTradingStatus || settings.Fundamentals || settings.Valuations ||
		settings.IndexCatalog || settings.ChipDistribution || settings.CapitalFlow ||
		settings.MarketCapitalFlow || settings.HotRankings || settings.DragonTiger ||
		settings.Announcements || settings.OrderBook
}

func missingEgress(name string) error {
	return fmt.Errorf("controlled egress dependency missing: %s", name)
}

// isNilEgressDependency 同时识别 nil interface 与承载 nil 指针/函数的 typed nil interface。
func isNilEgressDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}

func normalizeMarketDataTCPAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("Market Data TCP destination is empty")
	}
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		host = strings.Trim(strings.TrimSpace(raw), "[]")
		port = "7709"
		if host == "" {
			return "", errors.New("Market Data TCP destination host is empty")
		}
	}
	parsed, err := strconv.ParseUint(port, 10, 16)
	if err != nil || parsed == 0 {
		return "", errors.New("Market Data TCP destination port is invalid")
	}
	return net.JoinHostPort(strings.ToLower(host), strconv.FormatUint(parsed, 10)), nil
}
