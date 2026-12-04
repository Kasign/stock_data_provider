package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

type providerProbeRequest struct {
	options              ProviderProbeOptions
	selectedChecks       map[string]bool
	requestedChecks      []string
	selectedCapabilities map[string]bool
	probeSymbol          string
	selectedMarket       string
	run                  *model.ProviderProbeRun
}

// normalizeProviderProbeRequest 负责验证并冻结一次 Provider Probe 的请求范围。
// 这里只做参数归一化，不触发任何 Provider 网络请求或持久化操作。
func (s *DataService) normalizeProviderProbeRequest(
	ctx context.Context,
	options ProviderProbeOptions,
) (context.Context, providerProbeRequest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Scope == "" {
		options.Scope = "all"
	}
	if options.Scope != "all" && options.Scope != "core" {
		return ctx, providerProbeRequest{}, errors.New("provider-probe scope must be all or core")
	}
	if options.TimeoutSeconds == 0 {
		options.TimeoutSeconds = 12
	}
	if options.TimeoutSeconds < 1 || options.TimeoutSeconds > 30 {
		return ctx, providerProbeRequest{}, errors.New("provider-probe timeout_seconds must be between 1 and 30")
	}
	allowedChecks := map[string]bool{
		"connectivity": true, "contract": true, "quality": true,
		"freshness": true, "cross_provider": true, "storage": true,
	}
	selectedChecks := make(map[string]bool, len(options.Checks))
	if len(options.Checks) == 0 {
		for check := range allowedChecks {
			selectedChecks[check] = true
		}
	} else {
		for _, check := range options.Checks {
			if !allowedChecks[check] {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe check %q is not supported", check)
			}
			if selectedChecks[check] {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe check %q is duplicated", check)
			}
			selectedChecks[check] = true
		}
	}
	requestedChecks := make([]string, 0, len(selectedChecks))
	for check := range selectedChecks {
		requestedChecks = append(requestedChecks, check)
	}
	sort.Strings(requestedChecks)

	allowed := make(map[string]bool, len(model.ProviderProbeCapabilities()))
	for _, capability := range model.ProviderProbeCapabilities() {
		allowed[capability] = true
	}
	selected := make(map[string]bool)
	if len(options.Capabilities) > 0 {
		for _, capability := range options.Capabilities {
			if !allowed[capability] {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe capability %q is not supported", capability)
			}
			if selected[capability] {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe capability %q is duplicated", capability)
			}
			if options.Scope == "core" && !isCoreProbeCapability(capability) {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe capability %q is outside core scope", capability)
			}
			selected[capability] = true
		}
	} else if options.Scope == "core" {
		for _, capability := range model.ProviderProbeCoreCapabilities() {
			selected[capability] = true
		}
	} else {
		for capability := range allowed {
			selected[capability] = true
		}
	}
	if len(selected) == 0 {
		return ctx, providerProbeRequest{}, errors.New("provider-probe capabilities must not be empty")
	}
	// 同一轮 Probe 的不同 Provider/复权任务共享证券状态证据，并限制唯一状态查询预算。
	if selected["daily_bars"] {
		ctx = withDailyBarContextCache(ctx, maxDailyBarSecurityStatusLookupsPerProbe)
	}
	if selected["daily_bars"] {
		if len(options.DailyBarAdjustments) == 0 {
			options.DailyBarAdjustments = []model.AdjustmentBasis{model.AdjustmentNone}
		}
		seenAdjustments := make(map[model.AdjustmentBasis]bool, len(options.DailyBarAdjustments))
		for _, adjustment := range options.DailyBarAdjustments {
			switch adjustment {
			case model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward:
			default:
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe daily_bar_adjustments value %q is not supported", adjustment)
			}
			if seenAdjustments[adjustment] {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe daily_bar_adjustments value %q is duplicated", adjustment)
			}
			seenAdjustments[adjustment] = true
		}
	} else if len(options.DailyBarAdjustments) > 0 {
		return ctx, providerProbeRequest{}, errors.New("provider-probe daily_bar_adjustments requires daily_bars capability")
	}
	if options.DailyBarStartDate != "" || options.DailyBarEndDate != "" {
		if !selected["daily_bars"] {
			return ctx, providerProbeRequest{}, errors.New("provider-probe daily_bar_start_date and daily_bar_end_date require daily_bars capability")
		}
		startDate, endDate, rangeErr := normalizeDailyBarProbeRangeAt(options.DailyBarStartDate, options.DailyBarEndDate, s.nowUTC())
		if rangeErr != nil {
			return ctx, providerProbeRequest{}, rangeErr
		}
		options.DailyBarStartDate, options.DailyBarEndDate = startDate, endDate
	}
	if len(options.Markets) > 1 || len(options.Symbols) > 1 {
		return ctx, providerProbeRequest{}, errors.New("provider-probe currently accepts at most one market and one symbol per request")
	}
	marketSamples := map[string]string{
		"SH_MAIN": "600519.SH",
		"SZ_MAIN": "000001.SZ",
		"CHINEXT": "300750.SZ",
		"STAR":    "688981.SH",
		"BSE":     "920001.BJ",
	}
	selectedMarket := ""
	if len(options.Markets) == 1 {
		selectedMarket = strings.ToUpper(strings.TrimSpace(options.Markets[0]))
		if _, ok := marketSamples[selectedMarket]; !ok {
			return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe market %q is not supported", options.Markets[0])
		}
	}
	probeSymbol := "600036.SH"
	if selectedMarket != "" {
		probeSymbol = marketSamples[selectedMarket]
	}
	if len(options.Symbols) == 1 {
		probeSymbol = strings.ToUpper(strings.TrimSpace(options.Symbols[0]))
		if !regexp.MustCompile("^\\d{6}\\.(SH|SZ|BJ)$").MatchString(probeSymbol) {
			return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe symbol %q must use six digits and SH/SZ/BJ suffix", options.Symbols[0])
		}
	}
	if selectedMarket != "" && !probeSymbolMatchesBoard(probeSymbol, selectedMarket) {
		return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe symbol %q does not belong to market %q", probeSymbol, selectedMarket)
	}
	if selectedMarket != "" {
		options.Markets = []string{selectedMarket}
	}
	if len(options.Symbols) == 1 {
		options.Symbols = []string{probeSymbol}
	}
	if len(options.Markets) > 0 || len(options.Symbols) > 0 {
		if len(options.Capabilities) == 0 {
			return ctx, providerProbeRequest{}, errors.New("provider-probe markets or symbols require an explicit stock-scoped capabilities list")
		}
		for capability := range selected {
			if !isStockScopedProbeCapability(capability) {
				return ctx, providerProbeRequest{}, fmt.Errorf("provider-probe capability %q cannot be filtered by market or symbol", capability)
			}
		}
	}
	startedAt := s.nowUTC()
	requested := make([]string, 0, len(selected))
	for capability := range selected {
		requested = append(requested, capability)
	}
	sort.Strings(requested)
	run := &model.ProviderProbeRun{RunID: newFetchIDAt(startedAt), Scope: options.Scope, RequestedCapabilities: requested, RequestedChecks: requestedChecks, RequestedMarkets: append([]string(nil), options.Markets...), RequestedSymbols: append([]string(nil), options.Symbols...), RequestedDailyBarAdjustments: append([]model.AdjustmentBasis(nil), options.DailyBarAdjustments...), RequestedDailyBarStartDate: options.DailyBarStartDate, RequestedDailyBarEndDate: options.DailyBarEndDate, TimeoutSeconds: options.TimeoutSeconds, StartedAt: startedAt, Items: make([]model.ProviderProbeItem, 0)}
	return ctx, providerProbeRequest{
		options: options, selectedChecks: selectedChecks, requestedChecks: requestedChecks,
		selectedCapabilities: selected, probeSymbol: probeSymbol, selectedMarket: selectedMarket, run: run,
	}, nil
}
