package bootstrap

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"example.com/stock-analysis-flow/internal/marketdata/config"
	"example.com/stock-analysis-flow/internal/marketdata/provider"

	"github.com/injoyai/tdx"
)

func configureEgressDependencies(cfg config.Config, deps *Dependencies) error {
	if deps == nil { return errors.New("Market Data dependencies are required") }
	if deps.BindHTTPDestination == nil { return missingEgress("HTTP destination binder") }
	if deps.BindTCPDestinations == nil { return missingEgress("TCP destination binder") }
	deps.EastmoneyHTTPDoers = make(map[string]provider.HTTPDoer)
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
			deps.EastmoneyHTTPDoers[origin] = doer
		}
	}

	var err error
	settings := cfg.ProviderSettings
	if marketDataProviderActive(cfg, "hithink") {
		if deps.HithinkHTTPDoer, err = bind(cfg.HithinkBaseURL, "market_data_hithink"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "tencent") {
		if settings["tencent"].Quote {
			if deps.TencentQuoteHTTPDoer, err = bind(cfg.TencentQuoteURL, "market_data_tencent"); err != nil {
				return err
			}
		}
		if settings["tencent"].DailyBars {
			if deps.TencentKlineHTTPDoer, err = bind(cfg.TencentKlineURL, "market_data_tencent"); err != nil {
				return err
			}
			if deps.TencentNoneKlineHTTPDoer, err = bind(cfg.TencentNoneKlineURL, "market_data_tencent"); err != nil {
				return err
			}
		}
		if settings["tencent"].StockSearch {
			if deps.TencentSearchHTTPDoer, err = bind(cfg.TencentStockSearchURL, "market_data_tencent"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "sina") {
		if settings["sina"].Quote {
			if deps.SinaQuoteHTTPDoer, err = bind(cfg.SinaQuoteURL, "market_data_sina"); err != nil {
				return err
			}
		}
		if settings["sina"].DailyBars {
			if deps.SinaKlineHTTPDoer, err = bind(cfg.SinaKlineURL, "market_data_sina"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "yahoo") {
		if deps.YahooHTTPDoer, err = bind(cfg.YahooChartURL, "market_data_yahoo"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "netease") {
		if settings["netease"].Quote {
			if deps.NeteaseQuoteHTTPDoer, err = bind(cfg.NeteaseQuoteURL, "market_data_netease"); err != nil {
				return err
			}
		}
		if settings["netease"].DailyBars {
			if deps.NeteaseHistoryHTTPDoer, err = bind(cfg.NeteaseHistoryURL, "market_data_netease"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "tushare") {
		if deps.TushareHTTPDoer, err = bind(cfg.TushareAPIURL, "market_data_tushare"); err != nil {
			return err
		}
	}
	if marketDataProviderActive(cfg, "tickflow") {
		tickflowSettings := settings["tickflow"]
		if tickflowSettings.Quote || tickflowSettings.IndexQuotes || tickflowSettings.MarketBreadth ||
			tickflowSettings.SectorRankings || (tickflowSettings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) != "") {
			if deps.TickFlowAuthenticatedHTTPDoer, err = bind(cfg.TickFlowAPIURL, "market_data_tickflow"); err != nil {
				return err
			}
		}
		if tickflowSettings.DailyBars && strings.TrimSpace(cfg.TickFlowAPIKey) == "" {
			if deps.TickFlowPublicHTTPDoer, err = bind(cfg.TickFlowFreeAPIURL, "market_data_tickflow_public"); err != nil {
				return err
			}
		}
	}
	if marketDataProviderActive(cfg, "pytdx") {
		pytdxHosts := append([]string(nil), cfg.PytdxHosts...)
		if len(pytdxHosts) == 0 {
			pytdxHosts = append(pytdxHosts, tdx.Hosts...)
		}
		deps.PytdxDialContext, err = deps.BindTCPDestinations(pytdxHosts)
		if err != nil {
			return fmt.Errorf("configure Pytdx controlled TCP egress: %w", err)
		}
	}
	if marketDataProviderActive(cfg, "baostock") {
		baostockAddress := net.JoinHostPort(strings.Trim(cfg.BaostockHost, "[]"), strconv.Itoa(cfg.BaostockPort))
		deps.BaoStockDialContext, err = deps.BindTCPDestinations([]string{baostockAddress})
		if err != nil {
			return fmt.Errorf("configure BaoStock controlled TCP egress: %w", err)
		}
	}
	if marketDataProviderActive(cfg, "xueqiu") {
		if deps.XueqiuHTTPDoer, err = bind(cfg.XueqiuBaseURL, "market_data_xueqiu"); err != nil {
			return err
		}
	}
	if cfg.MXEnabled {
		if deps.MiaoXiangHTTPDoer, err = bind(cfg.MXAPIURL, "market_data_miaoxiang"); err != nil {
			return err
		}
	}

	return nil
}


func endpointOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Host == "" { return "", fmt.Errorf("invalid Market Data endpoint origin") }
	return strings.ToLower(u.Scheme + "://" + u.Host), nil
}

func marketDataProviderActive(cfg config.Config, name string) bool {
	inPriority := false
	for _, configured := range cfg.ProviderPriority { if configured == name { inPriority = true; break } }
	if !inPriority { return false }
	settings, ok := cfg.ProviderSettings[name]
	return ok && settings.Enabled && hasConfiguredProviderCapability(settings)
}
