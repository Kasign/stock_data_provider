package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/markettime"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
	"example.com/stock-analysis-flow/internal/platform/fault"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

type chipDistributionSource interface {
	provider.NamedProvider
	FetchChipDistribution(context.Context, string) (*model.ChipDistribution, error)
}

type DataService struct {
	providers                      []provider.NamedProvider
	quoteProviders                 []provider.QuoteProvider
	barProviders                   []provider.DailyBarProvider
	stockBasicProviders            []provider.StockBasicProvider
	stockSearchProviders           []provider.StockSearchProvider
	stockUniverseProviders         []provider.StockUniverseProvider
	sectorRankingProviders         []provider.SectorRankingProvider
	indexQuoteProviders            []provider.IndexQuoteProvider
	marketBreadthProviders         []provider.MarketBreadthProvider
	limitPoolProviders             []provider.LimitPoolProvider
	dragonTigerProviders           []provider.DragonTigerProvider
	announcementProviders          []provider.AnnouncementProvider
	stockBoardsProviders           []provider.StockBoardsProvider
	tradingCalendarProviders       []provider.TradingCalendarProvider
	securityTradingStatusProviders []provider.SecurityTradingStatusProvider
	orderBookProviders             []provider.OrderBookProvider
	priceLimitEventProviders       []provider.PriceLimitEventProvider
	fundamentalsProviders          []provider.FundamentalsProvider
	fundamentalStatementProviders  []provider.FundamentalStatementsProvider
	valuationProviders             []provider.ValuationProvider
	indexCatalogProviders          []provider.IndexCatalogProvider
	chipDistributionProviders      []provider.ChipDistributionProvider
	capitalFlowProviders           []provider.CapitalFlowProvider
	marketCapitalFlowProviders     []provider.MarketCapitalFlowProvider
	hotRankingProviders            []provider.HotRankingProvider
	supplementProviders            []provider.SupplementProvider
	maxBars                        int
	retries                        int
	breaker                        *circuitBreaker
	cache                          cache.Cache
	store                          *repository.Store
	quoteTTL                       time.Duration
	barsTTL                        time.Duration
	defaultBars                    int
	logger                         *slog.Logger
	clock                          platformtime.Clock
}

func New(providers []provider.Provider, c cache.Cache, store *repository.Store, quoteTTL, barsTTL time.Duration, defaultBars int, logger *slog.Logger) *DataService {
	return NewConfigured(providers, providers, providers, c, store, quoteTTL, barsTTL, defaultBars, 2000, logger)
}

// NewConfigured retains source compatibility for aggregate Provider adapters.
func NewConfigured(allProviders, quoteProviders, barProviders []provider.Provider, c cache.Cache, store *repository.Store, quoteTTL, barsTTL time.Duration, defaultBars, maxBars int, logger *slog.Logger) *DataService {
	return NewConfiguredWithResilience(allProviders, quoteProviders, barProviders, c, store, quoteTTL, barsTTL, defaultBars, maxBars, ResilienceConfig{Retries: 1, CircuitFailureThreshold: 3, CircuitCooldown: 45 * time.Second}, logger)
}

// NewConfiguredWithResilience is the compatibility constructor. New code should
// use NewWithCapabilities so a provider can implement only the data types it owns.
func NewConfiguredWithResilience(allProviders, quoteProviders, barProviders []provider.Provider, c cache.Cache, store *repository.Store, quoteTTL, barsTTL time.Duration, defaultBars, maxBars int, resilience ResilienceConfig, logger *slog.Logger) *DataService {
	all := make([]provider.NamedProvider, 0, len(allProviders))
	quotes := make([]provider.QuoteProvider, 0, len(quoteProviders))
	bars := make([]provider.DailyBarProvider, 0, len(barProviders))
	for _, p := range allProviders {
		all = append(all, p)
	}
	for _, p := range quoteProviders {
		quotes = append(quotes, p)
	}
	for _, p := range barProviders {
		bars = append(bars, p)
	}
	return NewWithCapabilities(all, quotes, bars, c, store, quoteTTL, barsTTL, defaultBars, maxBars, resilience, logger)
}

// NewWithCapabilities wires independent provider capabilities. This is the
// preferred constructor for future quote-only, historical-only and other
// data-domain adapters.
func NewWithCapabilities(allProviders []provider.NamedProvider, quoteProviders []provider.QuoteProvider, barProviders []provider.DailyBarProvider, c cache.Cache, store *repository.Store, quoteTTL, barsTTL time.Duration, defaultBars, maxBars int, resilience ResilienceConfig, logger *slog.Logger) *DataService {
	return NewWithCapabilitiesAndClock(allProviders, quoteProviders, barProviders, c, store, quoteTTL, barsTTL, defaultBars, maxBars, resilience, logger, platformtime.SystemClock{})
}

// NewWithCapabilitiesAndClock 在保留原构造入口的同时，允许测试注入确定性时钟。
func NewWithCapabilitiesAndClock(allProviders []provider.NamedProvider, quoteProviders []provider.QuoteProvider, barProviders []provider.DailyBarProvider, c cache.Cache, store *repository.Store, quoteTTL, barsTTL time.Duration, defaultBars, maxBars int, resilience ResilienceConfig, logger *slog.Logger, clock platformtime.Clock) *DataService {
	resilience = resilience.normalized()
	if clock == nil {
		clock = platformtime.SystemClock{}
	}
	if c == nil {
		c = cache.NewDisabled()
	}
	if logger == nil {
		logger = slog.Default()
	}
	if defaultBars <= 0 {
		defaultBars = 120
	}
	if maxBars < defaultBars {
		maxBars = defaultBars
	}
	if maxBars > 2000 {
		maxBars = 2000
	}
	return &DataService{
		providers:      append([]provider.NamedProvider(nil), allProviders...),
		quoteProviders: append([]provider.QuoteProvider(nil), quoteProviders...),
		barProviders:   append([]provider.DailyBarProvider(nil), barProviders...),
		maxBars:        maxBars, retries: resilience.Retries,
		breaker: newCircuitBreaker(resilience.CircuitFailureThreshold, resilience.CircuitCooldown),
		cache:   c, store: store, quoteTTL: quoteTTL, barsTTL: barsTTL,
		defaultBars: defaultBars, logger: logger, clock: clock,
	}
}

// nowUTC 返回统一时钟提供的 UTC 当前时刻。
func (s *DataService) nowUTC() time.Time {
	if s == nil || s.clock == nil {
		return platformtime.SystemClock{}.Now()
	}
	return s.clock.Now().UTC()
}

func (s *DataService) Providers() []provider.NamedProvider {
	return append([]provider.NamedProvider(nil), s.providers...)
}

// ProviderDiagnostics 仅汇总当前接入的行情与日 K 能力；状态来自真实请求，不主动探测数据源。
func (s *DataService) ProviderDiagnostics() []map[string]any {
	capabilities := make(map[string]map[string]bool)
	for _, p := range s.quoteProviders {
		if capabilities[p.Name()] == nil {
			capabilities[p.Name()] = make(map[string]bool)
		}
		capabilities[p.Name()]["quote"] = true
	}
	for _, p := range s.barProviders {
		if capabilities[p.Name()] == nil {
			capabilities[p.Name()] = make(map[string]bool)
		}
		capabilities[p.Name()]["daily_bars"] = true
	}
	for _, p := range s.indexQuoteProviders {
		if capabilities[p.Name()] == nil {
			capabilities[p.Name()] = make(map[string]bool)
		}
		capabilities[p.Name()]["index_quotes"] = true
	}
	for _, p := range s.marketBreadthProviders {
		if capabilities[p.Name()] == nil {
			capabilities[p.Name()] = make(map[string]bool)
		}
		capabilities[p.Name()]["market_breadth"] = true
	}
	for _, p := range s.sectorRankingProviders {
		if capabilities[p.Name()] == nil {
			capabilities[p.Name()] = make(map[string]bool)
		}
		capabilities[p.Name()]["sector_rankings"] = true
	}
	result := make([]map[string]any, 0, len(capabilities))
	for name, caps := range capabilities {
		item := map[string]any{"provider": name, "capabilities": make([]CircuitDiagnostic, 0, len(caps))}
		keys := make(map[string]string, len(caps))
		for capability := range caps {
			keys[name+":"+capability] = capability
		}
		item["capabilities"] = s.breaker.Diagnostics(keys)
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i]["provider"].(string) < result[j]["provider"].(string) })
	return result
}

func (s *DataService) SetStockBasicProviders(providers []provider.StockBasicProvider) {
	s.stockBasicProviders = append([]provider.StockBasicProvider(nil), providers...)
}

func (s *DataService) StockBasicProviders() []provider.StockBasicProvider {
	return append([]provider.StockBasicProvider(nil), s.stockBasicProviders...)
}

func (s *DataService) SetStockSearchProviders(providers []provider.StockSearchProvider) {
	s.stockSearchProviders = append([]provider.StockSearchProvider(nil), providers...)
}

func (s *DataService) StockSearchProviders() []provider.StockSearchProvider {
	return append([]provider.StockSearchProvider(nil), s.stockSearchProviders...)
}

// SetStockUniverseProviders 注册独立的证券目录来源。
// 证券目录不属于搜索能力：BaoStock 这类只提供全量目录、不提供关键词检索的 Provider
// 必须通过本方法注册，否则市场列表只会依赖 Eastmoney 的 clist 目录。
func (s *DataService) SetStockUniverseProviders(providers []provider.StockUniverseProvider) {
	s.stockUniverseProviders = append([]provider.StockUniverseProvider(nil), providers...)
}

func (s *DataService) StockUniverseProviders() []provider.StockUniverseProvider {
	return append([]provider.StockUniverseProvider(nil), s.stockUniverseProviders...)
}

func (s *DataService) SetSectorRankingProviders(providers []provider.SectorRankingProvider) {
	s.sectorRankingProviders = append([]provider.SectorRankingProvider(nil), providers...)
}

func (s *DataService) SectorRankingProviders() []provider.SectorRankingProvider {
	return append([]provider.SectorRankingProvider(nil), s.sectorRankingProviders...)
}

func (s *DataService) SetIndexQuoteProviders(providers []provider.IndexQuoteProvider) {
	s.indexQuoteProviders = append([]provider.IndexQuoteProvider(nil), providers...)
}
func (s *DataService) IndexQuoteProviders() []provider.IndexQuoteProvider {
	return append([]provider.IndexQuoteProvider(nil), s.indexQuoteProviders...)
}
func validateIndexQuoteSnapshot(snapshot *model.IndexQuoteSnapshot) error {
	return validateIndexQuoteSnapshotAt(snapshot, platformtime.SystemClock{}.Now())
}

func validateIndexQuoteSnapshotAt(snapshot *model.IndexQuoteSnapshot, now time.Time) error {
	if snapshot == nil || len(snapshot.Items) == 0 {
		return errors.New("index-quote provider returned an empty snapshot")
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("index-quote source, source_version or fetched_at is missing")
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("index-quote snapshot quality %q is unsupported", snapshot.QualityStatus)
	}
	seen := make(map[string]bool, len(snapshot.Items))
	hasDegradedItem := false
	for _, item := range snapshot.Items {
		if strings.TrimSpace(item.Symbol) == "" || strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" {
			return errors.New("index-quote row has missing symbol/code/name")
		}
		canonicalSymbol, symbolErr := canonicalIndexSymbol(item.Symbol)
		if symbolErr != nil || canonicalSymbol != item.Symbol || item.Code != strings.Split(canonicalSymbol, ".")[0] {
			return errors.New("index-quote row has invalid symbol/code")
		}
		if item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion || item.FetchedAt.IsZero() || item.LatestPrice == nil || item.ChangePercent == nil {
			return errors.New("index-quote row failed source/version, fetched_at or required-value validation")
		}
		if item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded {
			return fmt.Errorf("index-quote quality %q is unsupported", item.QualityStatus)
		}
		if *item.LatestPrice <= 0 || math.IsNaN(*item.LatestPrice) || math.IsInf(*item.LatestPrice, 0) {
			return fmt.Errorf("index %s has a non-positive or non-finite latest price", item.Symbol)
		}
		for _, value := range []*float64{item.Change, item.ChangePercent, item.Open, item.High, item.Low, item.PrevClose, item.Amount} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("index %s contains a non-finite numeric value", item.Symbol)
			}
		}
		for _, value := range []*float64{item.Open, item.High, item.Low, item.PrevClose} {
			if value != nil && *value <= 0 {
				return fmt.Errorf("index %s contains a non-positive OHLC/previous-close value", item.Symbol)
			}
		}
		if item.Low != nil && item.High != nil && *item.Low > *item.High {
			return fmt.Errorf("index %s has low greater than high", item.Symbol)
		}
		if item.Amount == nil {
			if item.AmountUnit != "unknown" {
				return fmt.Errorf("index %s has no amount but amount_unit is not unknown", item.Symbol)
			}
		} else if *item.Amount < 0 || item.AmountUnit != "CNY" {
			return fmt.Errorf("index %s has an invalid amount or amount unit", item.Symbol)
		}
		if item.QuoteTime == nil {
			if item.QualityStatus == model.QualityValid {
				return fmt.Errorf("index %s cannot be valid without a provider quote timestamp", item.Symbol)
			}
			hasDegradedItem = true
		} else {
			if item.QuoteTimeSemantics != "provider_snapshot_time" {
				return fmt.Errorf("index %s has unsupported quote-time semantics %q", item.Symbol, item.QuoteTimeSemantics)
			}
			if item.QuoteTime.IsZero() || item.QuoteTime.After(item.FetchedAt.Add(5*time.Minute)) || item.QuoteTime.After(now.Add(5*time.Minute)) {
				return fmt.Errorf("index %s has a zero or future provider quote timestamp", item.Symbol)
			}
		}
		if item.QualityStatus == model.QualityDegraded {
			hasDegradedItem = true
		}
		if seen[item.Symbol] {
			return fmt.Errorf("duplicate index symbol %q", item.Symbol)
		}
		seen[item.Symbol] = true
	}
	if snapshot.QualityStatus == model.QualityValid && hasDegradedItem {
		return errors.New("index-quote snapshot cannot be valid when one or more items are degraded")
	}
	return nil
}

// degradedCacheTTL 返回基础 TTL 的四分之一，适用于具有固定 TTL 的快照能力。
func degradedCacheTTL(ttl time.Duration) time.Duration {
	return ttl / 4
}

// configuredDegradedCacheTTL 在四分之一 TTL 不可用时回退到一分钟。
func configuredDegradedCacheTTL(ttl time.Duration) time.Duration {
	shortTTL := degradedCacheTTL(ttl)
	if shortTTL <= 0 {
		return time.Minute
	}
	return shortTTL
}

// cacheEntryWithinTTL 在读取侧再次执行缓存年龄约束，不完全依赖缓存后端的过期实现。
func cacheEntryWithinTTL(fetchedAt time.Time, ttl time.Duration, now time.Time) bool {
	if ttl <= 0 || fetchedAt.IsZero() || fetchedAt.After(now) {
		return false
	}
	return now.Sub(fetchedAt) < ttl
}

func (s *DataService) IndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = 15 * time.Second
	const key = "md:v1:index-quotes:core"
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.IndexQuoteSnapshot
		if json.Unmarshal(data, &cached) == nil && validateIndexQuoteSnapshotAt(&cached, s.nowUTC()) == nil {
			cacheTTL := ttl
			if cached.QualityStatus == model.QualityDegraded {
				cacheTTL = degradedCacheTTL(ttl)
			}
			if cacheEntryWithinTTL(cached.FetchedAt, cacheTTL, s.nowUTC()) {
				return &cached, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("index quote cache read failed", "error", cacheErr)
	}
	if len(s.indexQuoteProviders) == 0 {
		return nil, false, errors.New("no enabled index-quote provider")
	}
	var failures []string
	var degradedCandidate *model.IndexQuoteSnapshot
	for providerIndex, p := range s.indexQuoteProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		breakerKey := p.Name() + ":index_quotes"
		if !s.breaker.Allow(breakerKey) {
			failures = append(failures, p.Name()+": circuit breaker is open")
			continue
		}
		snapshot, fetchErr := p.FetchIndexQuotes(ctx)
		if fetchErr != nil {
			if ctx.Err() != nil {
				s.breaker.Abandon(breakerKey)
				return nil, false, ctx.Err()
			}
			recordProviderCallFailure(s.breaker, breakerKey, fetchErr)
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": index-quote source does not match Provider.Name()")
			continue
		}
		if err := validateIndexQuoteSnapshotAt(snapshot, s.nowUTC()); err != nil {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if snapshot.QualityStatus == model.QualityDegraded {
			s.breaker.QualityDegraded(breakerKey)
			// 降级快照保留为兜底候选，继续尝试后续 Provider，优先取得完整可信快照。
			if degradedCandidate == nil {
				degradedCandidate = snapshot
				if providerIndex > 0 {
					degradedCandidate.FallbackFrom = s.indexQuoteProviders[0].Name()
					degradedCandidate.FallbackReason = "preferred_provider_unavailable_or_unusable"
				}
			}
			failures = append(failures, p.Name()+": valid contract but degraded quality")
			continue
		}
		s.breaker.Success(breakerKey)
		if providerIndex > 0 {
			snapshot.FallbackFrom = s.indexQuoteProviders[0].Name()
			snapshot.FallbackReason = "preferred_provider_unavailable_or_unusable"
		}
		payload, marshalErr := json.Marshal(snapshot)
		if marshalErr == nil {
			cacheTTL := ttl
			if snapshot.QualityStatus == model.QualityDegraded {
				cacheTTL = degradedCacheTTL(ttl)
			}
			if cacheErr := s.cache.Set(ctx, key, payload, cacheTTL); cacheErr != nil {
				s.logger.Warn("index quote cache write failed", "error", cacheErr)
			}
		} else {
			s.logger.Warn("index quote cache encode failed", "error", marshalErr)
		}
		return snapshot, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if degradedCandidate != nil {
		// 后续来源均未提供 valid 快照时，仍返回优先级最高的合法降级结果。
		if payload, marshalErr := json.Marshal(degradedCandidate); marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, ttl/4); cacheErr != nil {
				s.logger.Warn("index quote degraded cache write failed", "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all index-quote providers failed: %s", strings.Join(failures, "; "))
}

func (s *DataService) SetMarketBreadthProviders(providers []provider.MarketBreadthProvider) {
	s.marketBreadthProviders = append([]provider.MarketBreadthProvider(nil), providers...)
}
func (s *DataService) MarketBreadthProviders() []provider.MarketBreadthProvider {
	return append([]provider.MarketBreadthProvider(nil), s.marketBreadthProviders...)
}
func (s *DataService) SetLimitPoolProviders(providers []provider.LimitPoolProvider) {
	s.limitPoolProviders = append([]provider.LimitPoolProvider(nil), providers...)
}
func (s *DataService) LimitPoolProviders() []provider.LimitPoolProvider {
	return append([]provider.LimitPoolProvider(nil), s.limitPoolProviders...)
}
func (s *DataService) SetDragonTigerProviders(providers []provider.DragonTigerProvider) {
	s.dragonTigerProviders = append([]provider.DragonTigerProvider(nil), providers...)
}
func (s *DataService) DragonTigerProviders() []provider.DragonTigerProvider {
	return append([]provider.DragonTigerProvider(nil), s.dragonTigerProviders...)
}
func (s *DataService) SetStockBoardsProviders(providers []provider.StockBoardsProvider) {
	s.stockBoardsProviders = append([]provider.StockBoardsProvider(nil), providers...)
}
func (s *DataService) StockBoardsProviders() []provider.StockBoardsProvider {
	return append([]provider.StockBoardsProvider(nil), s.stockBoardsProviders...)
}
func (s *DataService) SetTradingCalendarProviders(providers []provider.TradingCalendarProvider) {
	s.tradingCalendarProviders = append([]provider.TradingCalendarProvider(nil), providers...)
}
func (s *DataService) TradingCalendarProviders() []provider.TradingCalendarProvider {
	return append([]provider.TradingCalendarProvider(nil), s.tradingCalendarProviders...)
}

func (s *DataService) SetSecurityTradingStatusProviders(providers []provider.SecurityTradingStatusProvider) {
	s.securityTradingStatusProviders = append([]provider.SecurityTradingStatusProvider(nil), providers...)
}

func (s *DataService) SecurityTradingStatusProviders() []provider.SecurityTradingStatusProvider {
	return append([]provider.SecurityTradingStatusProvider(nil), s.securityTradingStatusProviders...)
}

func (s *DataService) SetOrderBookProviders(providers []provider.OrderBookProvider) {
	s.orderBookProviders = append([]provider.OrderBookProvider(nil), providers...)
}

func (s *DataService) OrderBookProviders() []provider.OrderBookProvider {
	return append([]provider.OrderBookProvider(nil), s.orderBookProviders...)
}

func (s *DataService) SetPriceLimitEventProviders(providers []provider.PriceLimitEventProvider) {
	s.priceLimitEventProviders = append([]provider.PriceLimitEventProvider(nil), providers...)
}

func (s *DataService) PriceLimitEventProviders() []provider.PriceLimitEventProvider {
	return append([]provider.PriceLimitEventProvider(nil), s.priceLimitEventProviders...)
}

func validateMarketBreadth(snapshot *model.MarketBreadthSnapshot) error {
	return validateMarketBreadthSnapshot(snapshot, true)
}

// validateMarketBreadthProbeSnapshot validates evidence structure while allowing incomplete population coverage.
// Business endpoints must continue to use validateMarketBreadth and reject partial population snapshots.
func validateMarketBreadthProbeSnapshot(snapshot *model.MarketBreadthSnapshot) error {
	return validateMarketBreadthSnapshot(snapshot, false)
}

func validateMarketBreadthSnapshot(snapshot *model.MarketBreadthSnapshot, requireFullCoverage bool) error {
	return validateMarketBreadthSnapshotAt(snapshot, requireFullCoverage, platformtime.SystemClock{}.Now())
}

func validateMarketBreadthSnapshotAt(snapshot *model.MarketBreadthSnapshot, requireFullCoverage bool, now time.Time) error {
	if snapshot == nil {
		return errors.New("market-breadth provider returned an empty snapshot")
	}
	if snapshot.Market != "cn_a_share" {
		return fmt.Errorf("unsupported market-breadth market %q", snapshot.Market)
	}
	if snapshot.TotalSecurities <= 0 || snapshot.CoveredSecurities < 0 || snapshot.CoveredSecurities > snapshot.TotalSecurities {
		return fmt.Errorf("market-breadth coverage counts are invalid: covered=%d total=%d", snapshot.CoveredSecurities, snapshot.TotalSecurities)
	}
	if requireFullCoverage && snapshot.CoveredSecurities != snapshot.TotalSecurities {
		return fmt.Errorf("market-breadth coverage mismatch: covered=%d total=%d", snapshot.CoveredSecurities, snapshot.TotalSecurities)
	}
	if snapshot.CoveredSecurities < snapshot.TotalSecurities && snapshot.QualityStatus != model.QualityDegraded {
		return errors.New("partial market-breadth population coverage must have degraded quality")
	}
	if (snapshot.LimitUpCount != nil && (*snapshot.LimitUpCount < 0 || *snapshot.LimitUpCount > snapshot.CoveredSecurities)) ||
		(snapshot.LimitDownCount != nil && (*snapshot.LimitDownCount < 0 || *snapshot.LimitDownCount > snapshot.CoveredSecurities)) {
		return errors.New("market-breadth limit counts are outside covered-securities bounds")
	}
	categoryCounts := []int{snapshot.AdvancingCount, snapshot.DecliningCount, snapshot.UnchangedCount, snapshot.UnclassifiedCount}
	reconciledCount := 0
	for _, count := range categoryCounts {
		// 先与剩余覆盖量比较，再相加，避免异常来源数据通过 int 溢出伪造一致总数。
		remaining := snapshot.CoveredSecurities - reconciledCount
		if count < 0 || count > remaining {
			return errors.New("market-breadth category counts do not reconcile to covered securities")
		}
		reconciledCount += count
	}
	if reconciledCount != snapshot.CoveredSecurities {
		return errors.New("market-breadth category counts do not reconcile to covered securities")
	}
	if snapshot.AmountCoverageCount < 0 || snapshot.AmountCoverageCount > snapshot.CoveredSecurities {
		return errors.New("market-breadth amount coverage is invalid")
	}
	if snapshot.QuoteTimestampCoverageCount < 0 || snapshot.QuoteTimestampCoverageCount > snapshot.CoveredSecurities {
		return errors.New("market-breadth quote timestamp coverage is invalid")
	}
	if snapshot.QuoteTimestampCoverageCount == 0 {
		if snapshot.OldestQuoteTime != nil || snapshot.NewestQuoteTime != nil {
			return errors.New("market-breadth quote timestamp bounds exist without timestamp coverage")
		}
	} else {
		if snapshot.OldestQuoteTime == nil || snapshot.NewestQuoteTime == nil {
			return errors.New("market-breadth quote timestamp bounds are missing despite reported coverage")
		}
		if snapshot.OldestQuoteTime.IsZero() || snapshot.NewestQuoteTime.IsZero() || snapshot.NewestQuoteTime.Before(*snapshot.OldestQuoteTime) {
			return errors.New("market-breadth quote timestamp bounds are invalid")
		}
		if snapshot.OldestQuoteTime.After(now.Add(5*time.Minute)) || snapshot.NewestQuoteTime.After(now.Add(5*time.Minute)) {
			return errors.New("market-breadth quote timestamp is in the future")
		}
		if snapshot.OldestQuoteTime.In(marketLocation()).Format("2006-01-02") != snapshot.ProviderReportDate ||
			snapshot.NewestQuoteTime.In(marketLocation()).Format("2006-01-02") != snapshot.ProviderReportDate {
			return errors.New("market-breadth quote timestamps do not match provider report date")
		}
		if snapshot.QuoteTimestampCoverageCount == snapshot.CoveredSecurities &&
			snapshot.NewestQuoteTime.Sub(*snapshot.OldestQuoteTime) > 10*time.Minute &&
			snapshot.QualityStatus == model.QualityValid {
			return errors.New("market-breadth cannot be valid when quote timestamp spread exceeds 10 minutes")
		}
	}
	if snapshot.AmountCoverageCount == snapshot.CoveredSecurities && snapshot.CoveredSecurities == snapshot.TotalSecurities {
		if snapshot.TotalAmountCNY == nil || math.IsNaN(*snapshot.TotalAmountCNY) || math.IsInf(*snapshot.TotalAmountCNY, 0) || *snapshot.TotalAmountCNY < 0 {
			return errors.New("market-breadth amount invalid despite complete amount coverage")
		}
	} else {
		if snapshot.TotalAmountCNY != nil {
			return errors.New("partial market-breadth amount coverage must not expose a total amount")
		}
		// 金额覆盖不完整时，即使证券涨跌分类完整，也不能把整个市场广度快照声明为 valid。
		if snapshot.QualityStatus == model.QualityValid {
			return errors.New("partial market-breadth amount coverage cannot have valid quality")
		}
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("market-breadth source, source_version or fetched_at is missing")
	}
	reportDate := strings.TrimSpace(snapshot.ProviderReportDate)
	if reportDate == "" {
		if requireFullCoverage || snapshot.CoveredSecurities == snapshot.TotalSecurities {
			return errors.New("market-breadth provider_report_date is missing or invalid")
		}
	} else {
		parsedReportDate, reportDateErr := time.Parse("2006-01-02", reportDate)
		if reportDateErr != nil || parsedReportDate.Format("2006-01-02") != reportDate {
			return errors.New("market-breadth provider_report_date is missing or invalid")
		}
		if reportDate > now.In(marketLocation()).Format("2006-01-02") {
			return fmt.Errorf("market-breadth provider_report_date %s is in the future", reportDate)
		}
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("market-breadth quality status %q is unsupported", snapshot.QualityStatus)
	}
	if snapshot.QualityStatus == model.QualityValid {
		if snapshot.QuoteTimestampCoverageCount != snapshot.CoveredSecurities ||
			snapshot.OldestQuoteTime == nil || snapshot.NewestQuoteTime == nil {
			return errors.New("market-breadth cannot be valid without complete quote timestamp coverage")
		}
		for _, reason := range snapshot.QualityReasons {
			switch reason {
			case "market_amount_quotes_collected_non_atomically", "provider_snapshot_timestamp_not_exposed", "provider_quote_timestamp_missing_or_invalid", "provider_quote_timestamp_coverage_incomplete", "provider_quote_timestamp_spread_exceeds_10_minutes":
				return fmt.Errorf("market-breadth snapshot cannot be valid while quality reason %q is present", reason)
			}
		}
	}
	return nil
}

func (s *DataService) MarketBreadth(ctx context.Context) (*model.MarketBreadthSnapshot, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	// 市场广度包含全市场成交额分页聚合，使用 5 分钟缓存控制上游请求量。
	const ttl = 5 * time.Minute
	const key = "md:v1:market-breadth:cn-a-share"
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.MarketBreadthSnapshot
		if json.Unmarshal(data, &cached) == nil && validateMarketBreadthSnapshotAt(&cached, true, s.nowUTC()) == nil {
			cacheTTL := ttl
			if cached.QualityStatus == model.QualityDegraded {
				cacheTTL = degradedCacheTTL(ttl)
			}
			if cacheEntryWithinTTL(cached.FetchedAt, cacheTTL, s.nowUTC()) {
				return &cached, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("market breadth cache read failed", "error", cacheErr)
	}
	if len(s.marketBreadthProviders) == 0 {
		return nil, false, errors.New("no enabled market-breadth provider")
	}
	var failures []string
	var degradedCandidate *model.MarketBreadthSnapshot
	for providerIndex, p := range s.marketBreadthProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		breakerKey := p.Name() + ":market_breadth"
		if !s.breaker.Allow(breakerKey) {
			failures = append(failures, p.Name()+": circuit breaker is open")
			continue
		}
		snapshot, fetchErr := p.FetchMarketBreadth(ctx)
		if fetchErr != nil {
			if ctx.Err() != nil {
				s.breaker.Abandon(breakerKey)
				return nil, false, ctx.Err()
			}
			recordProviderCallFailure(s.breaker, breakerKey, fetchErr)
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": market-breadth source does not match Provider.Name()")
			continue
		}
		if err := validateMarketBreadthSnapshotAt(snapshot, true, s.nowUTC()); err != nil {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if snapshot.QualityStatus == model.QualityDegraded {
			s.breaker.QualityDegraded(breakerKey)
			// 市场广度的部分金额/时间覆盖必须保留降级，继续尝试后续完整来源。
			if degradedCandidate == nil {
				degradedCandidate = snapshot
				if providerIndex > 0 {
					degradedCandidate.FallbackFrom = s.marketBreadthProviders[0].Name()
					degradedCandidate.FallbackReason = "preferred_provider_unavailable_or_unusable"
				}
			}
			failures = append(failures, p.Name()+": valid contract but degraded quality")
			continue
		}
		s.breaker.Success(breakerKey)
		if providerIndex > 0 {
			snapshot.FallbackFrom = s.marketBreadthProviders[0].Name()
			snapshot.FallbackReason = "preferred_provider_unavailable_or_unusable"
		}
		if data, err := json.Marshal(snapshot); err == nil {
			cacheTTL := ttl
			if snapshot.QualityStatus == model.QualityDegraded {
				cacheTTL = degradedCacheTTL(ttl)
			}
			if cacheErr := s.cache.Set(ctx, key, data, cacheTTL); cacheErr != nil {
				s.logger.Warn("market breadth cache write failed", "error", cacheErr)
			}
		}
		return snapshot, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if degradedCandidate != nil {
		// 只有后续来源均未提供 valid 快照时，才返回优先级最高的合法降级结果。
		if data, err := json.Marshal(degradedCandidate); err == nil {
			if cacheErr := s.cache.Set(ctx, key, data, ttl/4); cacheErr != nil {
				s.logger.Warn("market breadth degraded cache write failed", "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all market-breadth providers failed: %s", strings.Join(failures, "; "))
}

func normalizeLimitPoolDate(rawDate string) (string, error) {
	return normalizeLimitPoolDateAt(rawDate, platformtime.SystemClock{}.Now())
}

func normalizeLimitPoolDateAt(rawDate string, now time.Time) (string, error) {
	rawDate = strings.TrimSpace(rawDate)
	today := now.In(marketLocation()).Format("2006-01-02")
	if rawDate == "" {
		return today, nil
	}
	parsed, err := time.Parse("2006-01-02", rawDate)
	if err != nil || parsed.Format("2006-01-02") != rawDate {
		return "", fmt.Errorf("invalid limit-pool date %q: expected YYYY-MM-DD", rawDate)
	}
	date := parsed.Format("2006-01-02")
	if date > today {
		return "", fmt.Errorf("limit-pool date %s must not be in the future (China market date %s)", date, today)
	}
	return date, nil
}

func validateLimitPoolSnapshot(poolType, tradeDate string, limit int, snapshot *model.LimitPoolSnapshot) error {
	return validateLimitPoolSnapshotAt(poolType, tradeDate, limit, snapshot, platformtime.SystemClock{}.Now())
}

func validateLimitPoolSnapshotAt(poolType, tradeDate string, limit int, snapshot *model.LimitPoolSnapshot, now time.Time) error {
	if snapshot == nil {
		return errors.New("limit-pool provider returned an empty snapshot")
	}
	if snapshot.PoolType != poolType || snapshot.TradeDate != tradeDate {
		return fmt.Errorf("limit-pool identity mismatch: requested %s/%s got %s/%s", poolType, tradeDate, snapshot.PoolType, snapshot.TradeDate)
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("limit-pool source, source_version or fetched_at is missing")
	}
	if snapshot.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("limit-pool fetched_at is in the future")
	}
	if snapshot.ProviderReportDate != "" {
		parsed, dateErr := time.Parse("2006-01-02", snapshot.ProviderReportDate)
		if dateErr != nil || parsed.Format("2006-01-02") != snapshot.ProviderReportDate {
			return errors.New("limit-pool provider report date is invalid")
		}
		if snapshot.ProviderReportDate > now.In(marketLocation()).Format("2006-01-02") {
			return errors.New("limit-pool provider report date is in the future")
		}
		if snapshot.ProviderReportDate != tradeDate {
			return fmt.Errorf("limit-pool provider report date does not match requested trade date: requested=%s returned=%s", tradeDate, snapshot.ProviderReportDate)
		}
	}
	if !snapshot.HasData {
		if snapshot.Total != 0 || len(snapshot.Items) != 0 || snapshot.QualityStatus != model.QualityUnknown {
			return errors.New("empty limit pool must remain unknown, not a confirmed zero-event pool")
		}
		return nil
	}
	if snapshot.Total < len(snapshot.Items) || snapshot.Total < 0 || len(snapshot.Items) > limit {
		return errors.New("limit-pool total is negative/below returned items or item count exceeds requested limit")
	}
	if snapshot.HasData {
		if snapshot.Total <= 0 || len(snapshot.Items) == 0 {
			return errors.New("limit-pool claims data but has no total/items")
		}
		if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded && snapshot.QualityStatus != model.QualityUnknown {
			return fmt.Errorf("limit-pool quality status %q is unsupported", snapshot.QualityStatus)
		}
		if snapshot.QualityStatus == model.QualityValid && strings.TrimSpace(snapshot.ProviderReportDate) == "" {
			return errors.New("limit-pool cannot be valid without a provider report date")
		}
		seen := make(map[string]bool, len(snapshot.Items))
		hasDegradedItem := false
		for _, item := range snapshot.Items {
			if strings.TrimSpace(item.Symbol) == "" || strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" || item.ChangePercent == nil {
				return errors.New("limit-pool item missing required fields")
			}
			canonicalSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
			if symbolErr != nil || canonicalSymbol != item.Symbol || item.Code != strings.Split(canonicalSymbol, ".")[0] {
				return errors.New("limit-pool item symbol/code mismatch")
			}
			if item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion || item.FetchedAt.IsZero() {
				return errors.New("limit-pool item source/version or fetched_at mismatch")
			}
			if item.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
				return fmt.Errorf("limit-pool item %s fetched_at is in the future", item.Symbol)
			}
			if item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded {
				return fmt.Errorf("limit-pool item %s has unsupported quality %q", item.Symbol, item.QualityStatus)
			}
			if item.QualityStatus == model.QualityDegraded {
				hasDegradedItem = true
			}
			for _, value := range []*float64{
				item.LastPrice, item.ChangePercent, item.TurnoverRatioPercent,
				item.Turnover, item.SealMoney, item.MaxSealMoney,
			} {
				if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
					return fmt.Errorf("limit-pool item %s contains a non-finite numeric value", item.Symbol)
				}
			}
			if item.LastPrice != nil && *item.LastPrice <= 0 {
				return fmt.Errorf("limit-pool item %s has a non-positive last price", item.Symbol)
			}
			for _, value := range []*float64{item.TurnoverRatioPercent, item.Turnover, item.SealMoney, item.MaxSealMoney} {
				if value != nil && *value < 0 {
					return fmt.Errorf("limit-pool item %s has a negative turnover or seal metric", item.Symbol)
				}
			}
			for _, value := range []*int{item.ConsecutiveBoards, item.BrokenCount, item.OpenTimes} {
				if value != nil && *value < 0 {
					return fmt.Errorf("limit-pool item %s has a negative count field", item.Symbol)
				}
			}
			if seen[item.Symbol] {
				return fmt.Errorf("limit-pool duplicate symbol %q", item.Symbol)
			}
			seen[item.Symbol] = true
		}
		if snapshot.QualityStatus == model.QualityValid && hasDegradedItem {
			return errors.New("limit-pool snapshot cannot be valid when one or more items are degraded")
		}
		return nil
	}
	return nil
}

func markLimitPoolTruncated(snapshot *model.LimitPoolSnapshot) {
	if snapshot == nil || !snapshot.HasData || snapshot.Total <= len(snapshot.Items) {
		return
	}

	snapshot.QualityStatus = model.QualityDegraded
	const reason = "provider_limit_pool_response_truncated"
	for _, existing := range snapshot.QualityReasons {
		if existing == reason {
			return
		}
	}
	snapshot.QualityReasons = append(snapshot.QualityReasons, reason)
}

// betterUnknownLimitPoolSnapshot 优先保留条目更多、可用封板/换手字段更完整的 unknown 池快照。
func betterUnknownLimitPoolSnapshot(candidate, current *model.LimitPoolSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if len(candidate.Items) != len(current.Items) {
		return len(candidate.Items) > len(current.Items)
	}
	coverage := func(snapshot *model.LimitPoolSnapshot) int {
		count := 0
		for _, item := range snapshot.Items {
			for _, value := range []*float64{item.LastPrice, item.TurnoverRatioPercent, item.Turnover, item.SealMoney, item.MaxSealMoney} {
				if value != nil {
					count++
				}
			}
			for _, value := range []*int{item.ConsecutiveBoards, item.BrokenCount, item.OpenTimes} {
				if value != nil {
					count++
				}
			}
			if item.FirstTouchTime != "" {
				count++
			}
			if item.LastTouchTime != "" {
				count++
			}
		}
		return count
	}
	left, right := coverage(candidate), coverage(current)
	if left != right {
		return left > right
	}
	return candidate.FetchedAt.After(current.FetchedAt)
}

func (s *DataService) LimitPool(ctx context.Context, rawType, rawDate string, limit int) (*model.LimitPoolSnapshot, bool, error) {
	poolType := strings.ToLower(strings.TrimSpace(rawType))
	if poolType == "" {
		poolType = "up"
	}
	if poolType != "up" && poolType != "down" && poolType != "broken" {
		return nil, false, fmt.Errorf("unsupported limit-pool type %q; want up, down or broken", rawType)
	}
	date, err := normalizeLimitPoolDateAt(rawDate, s.nowUTC())
	if err != nil {
		return nil, false, err
	}
	if limit == 0 {
		limit = 100
	}
	if limit < 1 || limit > 100 {
		return nil, false, errors.New("limit-pool limit must be between 1 and 100")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = time.Minute
	key := fmt.Sprintf("md:v1:limit-pool:%s:%s:%d", poolType, date, limit)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.LimitPoolSnapshot
		if json.Unmarshal(data, &cached) == nil && cached.HasData && cached.QualityStatus != model.QualityUnknown && validateLimitPoolSnapshotAt(poolType, date, limit, &cached, s.nowUTC()) == nil && cacheEntryWithinTTL(cached.FetchedAt, ttl, s.nowUTC()) {
			// 兼容升级前缓存：若供应商总数大于实际条数，不能沿用缓存中的 valid。
			markLimitPoolTruncated(&cached)
			return &cached, true, nil
		}
	} else if cacheErr != nil {
		s.logger.Warn("limit pool cache read failed", "type", poolType, "date", date, "error", cacheErr)
	}
	if len(s.limitPoolProviders) == 0 {
		return nil, false, errors.New("no enabled limit-pool provider")
	}
	var failures []string
	var unknownCandidate *model.LimitPoolSnapshot
	var accepted *model.LimitPoolSnapshot
	walkErr := s.walkLimitPoolProviders(ctx,
		func(candidate provider.LimitPoolProvider) (*model.LimitPoolSnapshot, error) {
			return candidate.FetchLimitPool(ctx, poolType, date, limit)
		},
		func(candidate provider.LimitPoolProvider, snapshot *model.LimitPoolSnapshot, fetchErr error) (bool, error) {
			if fetchErr != nil {
				failures = append(failures, formatLimitPoolProviderFailure(candidate.Name(), fetchErr))
				return false, nil
			}
			if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != candidate.Name() {
				failures = append(failures, formatLimitPoolProviderFailure(candidate.Name(),
					errors.New("limit-pool source does not match Provider.Name()")))
				return false, nil
			}
			if err := validateLimitPoolSnapshotAt(poolType, date, limit, snapshot, s.nowUTC()); err != nil {
				failures = append(failures, formatLimitPoolProviderFailure(candidate.Name(), err))
				return false, nil
			}
			if snapshot.HasData && snapshot.Total > len(snapshot.Items) {
				// unknown 质量不能代替具体的覆盖率原因；只附加截断标记，不提升质量状态。
				snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "provider_limit_pool_response_truncated")
			}
			if !snapshot.HasData || snapshot.QualityStatus == model.QualityUnknown {
				// 空池或有条目但父快照质量未知，都不能阻断后续 Provider。
				if betterUnknownLimitPoolSnapshot(snapshot, unknownCandidate) {
					unknownCandidate = snapshot
				}
				if !snapshot.HasData {
					failures = append(failures, candidate.Name()+": empty pool is unknown, not confirmed zero")
				} else {
					failures = append(failures, candidate.Name()+": limit-pool rows are present but snapshot quality is unknown")
				}
				return false, nil
			}
			// total 是供应商报告总量；当前接口没有分页游标，未返回完整条数时显式降级。
			markLimitPoolTruncated(snapshot)
			if data, err := json.Marshal(snapshot); err == nil {
				if cacheErr := s.cache.Set(ctx, key, data, ttl); cacheErr != nil {
					s.logger.Warn("limit pool cache write failed", "type", poolType, "date", date, "error", cacheErr)
				}
			}
			accepted = snapshot
			return true, nil
		},
	)
	if walkErr != nil {
		return nil, false, walkErr
	}
	if accepted != nil {
		return accepted, false, nil
	}
	if unknownCandidate != nil {
		reason := "limit_pool_fallback_exhausted_without_usable_quality"
		if !unknownCandidate.HasData {
			reason = "limit_pool_fallback_exhausted_without_confirmed_data"
		}
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, reason)
		// unknown 候选不缓存，避免下一次请求绕过 Provider 回退链。
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all limit-pool providers failed: %s", strings.Join(failures, "; "))
}

func normalizeDragonTigerDate(rawDate string) (string, error) {
	return normalizeDragonTigerDateAt(rawDate, platformtime.SystemClock{}.Now())
}

func normalizeDragonTigerDateAt(rawDate string, now time.Time) (string, error) {
	rawDate = strings.TrimSpace(rawDate)
	today := now.In(marketLocation()).Format("2006-01-02")
	if rawDate == "" {
		return today, nil
	}
	parsed, err := time.Parse("2006-01-02", rawDate)
	if err != nil || parsed.Format("2006-01-02") != rawDate {
		return "", fmt.Errorf("invalid dragon-tiger date %q: expected YYYY-MM-DD", rawDate)
	}
	date := parsed.Format("2006-01-02")
	if date > today {
		return "", fmt.Errorf("dragon-tiger date %s must not be in the future (China market date %s)", date, today)
	}
	return date, nil
}

func validateDragonTigerSnapshot(tradeDate string, page, pageSize int, snapshot *model.DragonTigerSnapshot) error {
	return validateDragonTigerSnapshotAt(tradeDate, page, pageSize, snapshot, platformtime.SystemClock{}.Now())
}

func validateDragonTigerSnapshotAt(tradeDate string, page, pageSize int, snapshot *model.DragonTigerSnapshot, now time.Time) error {
	if page < 1 || pageSize < 1 {
		return errors.New("dragon-tiger page and page size must be positive")
	}
	if snapshot == nil {
		return errors.New("dragon-tiger provider returned an empty snapshot")
	}
	if snapshot.TradeDate != tradeDate || snapshot.Page != page || snapshot.PageSize != pageSize {
		return fmt.Errorf("dragon-tiger request identity mismatch: wanted %s/%d/%d, got %s/%d/%d", tradeDate, page, pageSize, snapshot.TradeDate, snapshot.Page, snapshot.PageSize)
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("dragon-tiger source, source_version or fetched_at is missing")
	}
	if snapshot.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("dragon-tiger fetched_at is in the future")
	}
	if snapshot.Total < 0 || snapshot.Pages < 0 || snapshot.SourceReturned < 0 ||
		snapshot.ExcludedNonAShareCount < 0 || snapshot.Returned != len(snapshot.Items) ||
		snapshot.Returned > snapshot.SourceReturned ||
		snapshot.SourceReturned != snapshot.Returned+snapshot.ExcludedNonAShareCount {
		return errors.New("dragon-tiger totals or source/accepted/excluded row counts are invalid")
	}
	if snapshot.Total > 0 {
		expectedPages := 1 + (snapshot.Total-1)/pageSize
		expectedSourceReturned := snapshot.Total - (page-1)*pageSize
		if expectedSourceReturned > pageSize {
			expectedSourceReturned = pageSize
		}
		if page > expectedPages || snapshot.Pages != expectedPages ||
			snapshot.SourceReturned != expectedSourceReturned {
			return errors.New("dragon-tiger page counters or source row count are inconsistent with provider total")
		}
	}
	if snapshot.HasData {
		if snapshot.Total <= 0 || snapshot.Pages <= 0 || snapshot.Returned == 0 ||
			snapshot.SourceReturned == 0 || snapshot.Total < snapshot.SourceReturned {
			return errors.New("dragon-tiger totals/items are inconsistent")
		}
		if snapshot.ProviderReportDate != tradeDate {
			return errors.New("dragon-tiger provider report date does not match requested trade date")
		}
		if snapshot.HasMore != (page < snapshot.Pages) {
			return errors.New("dragon-tiger has_more does not match provider page count")
		}
		if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded && snapshot.QualityStatus != model.QualityUnknown {
			return fmt.Errorf("dragon-tiger quality status %q is unsupported", snapshot.QualityStatus)
		}
		seen := make(map[string]struct{}, len(snapshot.Items))
		hasDegradedItem := false
		for _, item := range snapshot.Items {
			if strings.TrimSpace(item.Symbol) == "" || strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" || item.TradeDate != tradeDate {
				return errors.New("dragon-tiger item is missing identity fields or has mismatched trade date")
			}
			canonicalSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
			if symbolErr != nil || canonicalSymbol != item.Symbol || item.Code != strings.Split(canonicalSymbol, ".")[0] {
				return errors.New("dragon-tiger item symbol/code mismatch")
			}
			if item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion || item.FetchedAt.IsZero() || (item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded) {
				return errors.New("dragon-tiger item source/version, fetched_at, or quality is invalid")
			}
			if item.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
				return errors.New("dragon-tiger item fetched_at is in the future")
			}
			if item.QualityStatus == model.QualityDegraded {
				hasDegradedItem = true
			}
			key := item.Symbol + "|" + item.Reason + "|" + item.Explanation
			if _, ok := seen[key]; ok {
				return fmt.Errorf("dragon-tiger contains duplicate row %q", key)
			}
			seen[key] = struct{}{}
			for _, value := range []*float64{item.BuyAmountCNY, item.SellAmountCNY, item.DealAmountCNY, item.NetBuyAmountCNY, item.ClosePrice, item.ChangePercent, item.DealAmountRatio} {
				if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
					return errors.New("dragon-tiger item contains a non-finite numeric value")
				}
			}
			for _, value := range []*float64{item.BuyAmountCNY, item.SellAmountCNY, item.DealAmountCNY} {
				if value != nil && *value < 0 {
					return errors.New("dragon-tiger buy/sell/deal amount cannot be negative")
				}
			}
			if item.ClosePrice != nil && *item.ClosePrice <= 0 {
				return errors.New("dragon-tiger close price must be positive when present")
			}
		}
		if snapshot.QualityStatus == model.QualityValid && hasDegradedItem {
			return errors.New("dragon-tiger snapshot cannot be valid when one or more items are degraded")
		}
		return nil
	}
	if snapshot.Total == 0 {
		if snapshot.Pages != 0 || snapshot.SourceReturned != 0 || snapshot.Returned != 0 ||
			snapshot.ExcludedNonAShareCount != 0 || len(snapshot.Items) != 0 || snapshot.HasMore ||
			snapshot.QualityStatus != model.QualityUnknown {
			return errors.New("empty dragon-tiger report must remain unknown, not a confirmed zero-event report")
		}
		return nil
	}
	// 供应商页可能全部属于可转债等非 A 股品种。允许返回 unknown 空页，但必须明确记录全部被排除且保留分页元数据。
	if snapshot.Pages <= 0 || snapshot.SourceReturned <= 0 || snapshot.Returned != 0 ||
		snapshot.ExcludedNonAShareCount != snapshot.SourceReturned || len(snapshot.Items) != 0 ||
		snapshot.QualityStatus != model.QualityUnknown || snapshot.HasMore != (page < snapshot.Pages) {
		return errors.New("empty supported-A-share page has inconsistent source counts or must remain unknown")
	}
	return nil
}

// DragonTiger 获取指定交易日的龙虎榜分页。盘后报表未发布时，空结果保留为 unknown。
// betterUnknownDragonTigerSnapshot 优先保留 A 股条目更多且金额/行情字段覆盖更完整的 unknown 龙虎榜快照。
func betterUnknownDragonTigerSnapshot(candidate, current *model.DragonTigerSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if len(candidate.Items) != len(current.Items) {
		return len(candidate.Items) > len(current.Items)
	}
	if candidate.SourceReturned != current.SourceReturned {
		return candidate.SourceReturned > current.SourceReturned
	}
	if candidate.ExcludedNonAShareCount != current.ExcludedNonAShareCount {
		return candidate.ExcludedNonAShareCount < current.ExcludedNonAShareCount
	}
	coverage := func(snapshot *model.DragonTigerSnapshot) int {
		count := 0
		for _, item := range snapshot.Items {
			for _, value := range []*float64{item.ChangePercent, item.ClosePrice, item.NetBuyAmountCNY, item.BuyAmountCNY, item.SellAmountCNY, item.DealAmountCNY, item.DealAmountRatio} {
				if value != nil {
					count++
				}
			}
			if item.Reason != "" {
				count++
			}
			if item.Explanation != "" {
				count++
			}
		}
		return count
	}
	left, right := coverage(candidate), coverage(current)
	if left != right {
		return left > right
	}
	return candidate.FetchedAt.After(current.FetchedAt)
}

func (s *DataService) DragonTiger(ctx context.Context, rawDate string, page, pageSize int) (*model.DragonTigerSnapshot, bool, error) {
	date, err := normalizeDragonTigerDateAt(rawDate, s.nowUTC())
	if err != nil {
		return nil, false, err
	}
	if page < 1 || page > 1000 {
		return nil, false, errors.New("dragon-tiger page must be between 1 and 1000")
	}
	if pageSize < 1 || pageSize > 500 {
		return nil, false, errors.New("dragon-tiger page size must be between 1 and 500")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = 5 * time.Minute
	const emptyTTL = 30 * time.Second
	key := fmt.Sprintf("md:v1:dragon-tiger:%s:%d:%d", date, page, pageSize)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.DragonTigerSnapshot
		if json.Unmarshal(data, &cached) == nil && validateDragonTigerSnapshotAt(date, page, pageSize, &cached, s.nowUTC()) == nil && !cached.FetchedAt.After(s.nowUTC()) {
			expiry := ttl
			cacheEligible := cached.HasData && cached.QualityStatus != model.QualityUnknown
			if !cached.HasData || cached.QualityStatus == model.QualityUnknown {
				expiry = emptyTTL
				fallbackExhausted := false
				for _, reason := range cached.QualityReasons {
					if reason == "dragon_tiger_fallback_exhausted_without_confirmed_data" ||
						reason == "dragon_tiger_fallback_exhausted_without_usable_quality" {
						fallbackExhausted = true
						break
					}
				}
				cacheEligible = fallbackExhausted || len(s.dragonTigerProviders) <= 1
			}
			if cacheEligible && cacheEntryWithinTTL(cached.FetchedAt, expiry, s.nowUTC()) {
				return &cached, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("dragon-tiger cache read failed", "date", date, "page", page, "error", cacheErr)
	}
	if len(s.dragonTigerProviders) == 0 {
		return nil, false, errors.New("no enabled dragon-tiger provider")
	}
	var failures []string
	var unknownCandidate *model.DragonTigerSnapshot
	for _, p := range s.dragonTigerProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		snapshot, fetchErr := p.FetchDragonTiger(ctx, date, page, pageSize)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			failures = append(failures, p.Name()+": dragon-tiger source does not match Provider.Name()")
			continue
		}
		if err := validateDragonTigerSnapshotAt(date, page, pageSize, snapshot, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if !snapshot.HasData || snapshot.QualityStatus == model.QualityUnknown {
			// 空报告、非 A 股空页或带有数据但质量未知，都继续尝试后备源。
			if betterUnknownDragonTigerSnapshot(snapshot, unknownCandidate) {
				unknownCandidate = snapshot
			}
			if !snapshot.HasData {
				failures = append(failures, p.Name()+": no confirmed A-share dragon-tiger rows on this page")
			} else {
				failures = append(failures, p.Name()+": dragon-tiger rows are present but snapshot quality is unknown")
			}
			continue
		}
		if data, marshalErr := json.Marshal(snapshot); marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, data, ttl); cacheErr != nil {
				s.logger.Warn("dragon-tiger cache write failed", "date", date, "page", page, "error", cacheErr)
			}
		}
		return snapshot, false, nil
	}
	if unknownCandidate != nil {
		reason := "dragon_tiger_fallback_exhausted_without_usable_quality"
		if !unknownCandidate.HasData {
			reason = "dragon_tiger_fallback_exhausted_without_confirmed_data"
		}
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, reason)
		if data, marshalErr := json.Marshal(unknownCandidate); marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, data, emptyTTL); cacheErr != nil {
				s.logger.Warn("dragon-tiger unknown cache write failed", "date", date, "page", page, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all dragon-tiger providers failed: %s", strings.Join(failures, "; "))
}

func validateSectorRankingSnapshot(category string, limit int, snapshot *model.SectorRankingSnapshot) error {
	return validateSectorRankingSnapshotAt(category, limit, snapshot, platformtime.SystemClock{}.Now())
}

func validateSectorRankingSnapshotAt(category string, limit int, snapshot *model.SectorRankingSnapshot, now time.Time) error {
	if snapshot == nil {
		return errors.New("sector-ranking provider returned an empty response")
	}
	if snapshot.Category != category {
		return fmt.Errorf("sector-ranking category mismatch: requested %s, got %q", category, snapshot.Category)
	}
	if snapshot.Direction != "" && snapshot.Direction != "up" && snapshot.Direction != "down" {
		return fmt.Errorf("sector-ranking direction %q is unsupported", snapshot.Direction)
	}
	sortBy := snapshot.SortBy
	if sortBy == "" {
		sortBy = "change_percent"
	}
	if sortBy != "change_percent" && sortBy != "amount" && sortBy != "change_5d" {
		return fmt.Errorf("sector-ranking sort_by %q is unsupported", sortBy)
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("sector-ranking source, source_version or fetched_at is missing")
	}
	if snapshot.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("sector-ranking fetched_at is in the future")
	}
	if snapshot.QualityStatus == model.QualityValid {
		return errors.New("sector-ranking snapshot cannot be valid without a provider snapshot timestamp")
	}
	if snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("sector-ranking quality status %q is unsupported", snapshot.QualityStatus)
	}
	if len(snapshot.Items) == 0 || len(snapshot.Items) > limit {
		return fmt.Errorf("sector-ranking item count %d is outside 1..%d", len(snapshot.Items), limit)
	}
	if snapshot.Total <= 0 || snapshot.Total < len(snapshot.Items) {
		return errors.New("sector-ranking total is less than returned items or not positive")
	}
	for _, reason := range snapshot.QualityReasons {
		if reason == "provider_rows_dropped_after_validation" {
			return errors.New("sector-ranking candidate dropped source rows during required-field validation")
		}
	}
	expectedItems := limit
	if snapshot.Total < expectedItems {
		expectedItems = snapshot.Total
	}
	if len(snapshot.Items) != expectedItems {
		return errors.New("sector-ranking returned row count does not match source total and requested limit")
	}
	seenCodes := make(map[string]bool, len(snapshot.Items))
	seenRanks := make(map[int]bool, len(snapshot.Items))
	direction := snapshot.Direction
	if direction == "" {
		direction = "up"
	}
	previousRank := 0
	previousMetric := 0.0
	hasDegradedItem := false
	for index, item := range snapshot.Items {
		if strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" || item.Category != category || item.ChangePercent == nil {
			return errors.New("sector-ranking item has missing code/name/change-percent or mismatched category")
		}
		if item.Rank < 1 {
			return errors.New("sector-ranking item rank must be positive")
		}
		if item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion {
			return errors.New("sector-ranking item source/version differs from its snapshot")
		}
		if item.QualityStatus == model.QualityValid {
			return errors.New("sector-ranking item cannot be valid without a provider snapshot timestamp")
		}
		if item.FetchedAt.IsZero() || item.QualityStatus != model.QualityDegraded {
			return errors.New("sector-ranking item has invalid retrieval time or quality status")
		}
		if item.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
			return fmt.Errorf("sector-ranking item %s fetched_at is in the future", item.Code)
		}
		for _, value := range []*float64{item.LatestPrice, item.Change, item.ChangePercent, item.ChangePercent5D, item.Amount, item.LeaderChangePercent} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("sector-ranking item %s contains a non-finite numeric value", item.Code)
			}
		}
		if item.LatestPrice != nil && *item.LatestPrice <= 0 {
			return fmt.Errorf("sector-ranking item %s has a non-positive latest price", item.Code)
		}
		if item.Amount == nil {
			if item.AmountUnit != "unknown" {
				return fmt.Errorf("sector-ranking item %s has no amount but amount_unit is not unknown", item.Code)
			}
		} else if *item.Amount < 0 || item.AmountUnit != "CNY" {
			return fmt.Errorf("sector-ranking item %s has an invalid amount or amount unit", item.Code)
		}
		for _, count := range []*int{item.AdvancingCount, item.DecliningCount} {
			if count != nil && *count < 0 {
				return fmt.Errorf("sector-ranking item %s has a negative advancing/declining count", item.Code)
			}
		}
		if seenCodes[item.Code] {
			return fmt.Errorf("sector-ranking duplicate board code %q", item.Code)
		}
		seenCodes[item.Code] = true
		if seenRanks[item.Rank] {
			return fmt.Errorf("sector-ranking duplicate rank %d", item.Rank)
		}
		seenRanks[item.Rank] = true
		currentMetric := *item.ChangePercent
		if sortBy == "change_5d" {
			if item.ChangePercent5D == nil {
				return fmt.Errorf("sector-ranking item %s has no 5-day change percent", item.Code)
			}
			currentMetric = *item.ChangePercent5D
		}
		if sortBy == "amount" {
			if item.Amount == nil || item.AmountUnit != "CNY" {
				return fmt.Errorf("sector-ranking item %s has no verified CNY amount for amount ranking", item.Code)
			}
			currentMetric = *item.Amount
		}
		if index > 0 {
			if item.Rank <= previousRank {
				return errors.New("sector-ranking items are not ordered by increasing rank")
			}
			if direction == "up" && currentMetric > previousMetric {
				if sortBy == "change_percent" {
					return errors.New("sector-ranking up direction is not sorted by descending change percent")
				}
				return fmt.Errorf("sector-ranking %s up direction is not sorted descending", sortBy)
			}
			if direction == "down" && currentMetric < previousMetric {
				if sortBy == "change_percent" {
					return errors.New("sector-ranking down direction is not sorted by ascending change percent")
				}
				return fmt.Errorf("sector-ranking %s down direction is not sorted ascending", sortBy)
			}
		}
		previousRank = item.Rank
		previousMetric = currentMetric
		if item.QualityStatus == model.QualityDegraded {
			hasDegradedItem = true
		}
	}
	if snapshot.QualityStatus == model.QualityValid && hasDegradedItem {
		return errors.New("sector-ranking snapshot cannot be valid when one or more items are degraded")
	}
	return nil
}

func (s *DataService) SectorRankings(ctx context.Context, rawCategory string, limit int) (*model.SectorRankingSnapshot, bool, error) {
	return s.SectorRankingsByDirection(ctx, rawCategory, "up", limit)
}

func (s *DataService) SectorRankingsByDirection(ctx context.Context, rawCategory, rawDirection string, limit int) (*model.SectorRankingSnapshot, bool, error) {
	return s.SectorRankingsByMetric(ctx, rawCategory, "change_percent", rawDirection, limit)
}

func (s *DataService) SectorRankingsByMetric(ctx context.Context, rawCategory, rawSortBy, rawDirection string, limit int) (*model.SectorRankingSnapshot, bool, error) {
	category := strings.ToLower(strings.TrimSpace(rawCategory))
	if category != "industry" && category != "concept" {
		return nil, false, fmt.Errorf("unsupported sector category %q; want industry or concept", rawCategory)
	}
	sortBy := strings.ToLower(strings.TrimSpace(rawSortBy))
	if sortBy == "" {
		sortBy = "change_percent"
	}
	if sortBy != "change_percent" && sortBy != "amount" && sortBy != "change_5d" {
		return nil, false, fmt.Errorf("unsupported sector ranking sort_by %q; want change_percent or amount", rawSortBy)
	}
	direction := strings.ToLower(strings.TrimSpace(rawDirection))
	if direction == "" {
		direction = "up"
	}
	if direction != "up" && direction != "down" {
		return nil, false, fmt.Errorf("unsupported sector ranking direction %q; want up or down", rawDirection)
	}
	if limit == 0 {
		limit = 10
	}
	if limit < 1 || limit > 100 {
		return nil, false, errors.New("sector ranking limit must be between 1 and 100")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = time.Minute
	key := fmt.Sprintf("md:v3:sector-ranking:%s:%s:%s:%d", category, sortBy, direction, limit)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.SectorRankingSnapshot
		if json.Unmarshal(data, &cached) == nil && cached.SortBy == sortBy && validateSectorRankingSnapshotAt(category, limit, &cached, s.nowUTC()) == nil &&
			cacheEntryWithinTTL(cached.FetchedAt, ttl, s.nowUTC()) {
			return &cached, true, nil
		}
	} else if cacheErr != nil {
		s.logger.Warn("sector-ranking cache read failed", "category", category, "error", cacheErr)
	}
	if len(s.sectorRankingProviders) == 0 {
		return nil, false, errors.New("no enabled sector-ranking provider")
	}
	var failures []string
	for _, p := range s.sectorRankingProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		// 先判断 Provider 是否具备目标指标/方向能力，避免不支持的请求占用半开探测名额。
		_, metricCapable := p.(provider.MetricSectorRankingProvider)
		_, directionalCapable := p.(provider.DirectionalSectorRankingProvider)
		if !metricCapable && ((sortBy != "change_percent") || (direction == "down" && !directionalCapable)) {
			if sortBy == "change_percent" && direction == "down" {
				failures = append(failures, p.Name()+": provider does not support down sector ranking")
			} else {
				failures = append(failures, p.Name()+": provider does not support requested sector ranking metric/direction")
			}
			continue
		}
		breakerKey := p.Name() + ":sector_rankings"
		if !s.breaker.Allow(breakerKey) {
			failures = append(failures, p.Name()+": circuit breaker is open")
			continue
		}
		var snapshot *model.SectorRankingSnapshot
		var fetchErr error
		calledProvider := true
		if metricProvider, ok := p.(provider.MetricSectorRankingProvider); ok {
			snapshot, fetchErr = metricProvider.FetchSectorRankingsByMetric(ctx, category, sortBy, direction, limit)
		} else if directional, ok := p.(provider.DirectionalSectorRankingProvider); ok && sortBy == "change_percent" {
			snapshot, fetchErr = directional.FetchSectorRankingsDirection(ctx, category, direction, limit)
		} else if direction == "up" && sortBy == "change_percent" {
			snapshot, fetchErr = p.FetchSectorRankings(ctx, category, limit)
		} else {
			calledProvider = false
			fetchErr = fmt.Errorf("provider does not support %s sector ranking sorted by %s", direction, sortBy)
		}
		if fetchErr != nil {
			if ctx.Err() != nil {
				s.breaker.Abandon(breakerKey)
				return nil, false, ctx.Err()
			}
			if calledProvider {
				recordProviderCallFailure(s.breaker, breakerKey, fetchErr)
			} else {
				s.breaker.Abandon(breakerKey)
			}
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil {
			if snapshot.Direction != "" && snapshot.Direction != direction {
				s.breaker.ContractFailure(breakerKey)
				failures = append(failures, p.Name()+": provider returned a different sector ranking direction")
				continue
			}
			if snapshot.SortBy != "" && snapshot.SortBy != sortBy {
				s.breaker.ContractFailure(breakerKey)
				failures = append(failures, p.Name()+": provider returned a different sector ranking sort_by")
				continue
			}
			snapshot.Direction = direction
			snapshot.SortBy = sortBy
		}
		if snapshot != nil && snapshot.QualityStatus == model.QualityValid {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "provider_snapshot_timestamp_not_exposed")
		}
		if snapshot != nil {
			for index := range snapshot.Items {
				if snapshot.Items[index].QualityStatus == model.QualityValid {
					snapshot.Items[index].QualityStatus = model.QualityDegraded
					snapshot.Items[index].QualityReasons = appendReason(snapshot.Items[index].QualityReasons, "provider_snapshot_timestamp_not_exposed")
				}
			}
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": sector-ranking source does not match Provider.Name()")
			continue
		}
		if err := validateSectorRankingSnapshotAt(category, limit, snapshot, s.nowUTC()); err != nil {
			s.breaker.ContractFailure(breakerKey)
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		s.breaker.Success(breakerKey)
		payload, marshalErr := json.Marshal(snapshot)
		if marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, ttl); cacheErr != nil {
				s.logger.Warn("sector-ranking cache write failed", "category", category, "error", cacheErr)
			}
		} else {
			s.logger.Warn("sector-ranking cache encode failed", "category", category, "error", marshalErr)
		}
		return snapshot, false, nil
	}
	return nil, false, fmt.Errorf("all sector-ranking providers failed: %s", strings.Join(failures, "; "))
}
func validateStockBasic(symbol string, item *model.StockBasic) error {
	if item == nil {
		return errors.New("stock-basic provider returned an empty response")
	}
	canonical, err := normalize.NormalizeSymbol(item.Symbol)
	if err != nil || canonical != symbol {
		return fmt.Errorf("stock-basic symbol mismatch: requested %s, got %q", symbol, item.Symbol)
	}
	if strings.TrimSpace(item.Name) == "" {
		return errors.New("stock-basic name is empty")
	}
	if item.SecurityType < 1 || item.SecurityType > 4 {
		return fmt.Errorf("stock-basic security type %d is unsupported", item.SecurityType)
	}
	if item.ListingStatus != 0 && item.ListingStatus != 1 {
		return fmt.Errorf("stock-basic listing status %d is unsupported", item.ListingStatus)
	}
	var ipoDate, outDate time.Time
	if value := strings.TrimSpace(item.IPODate); value != "" {
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil || parsed.Format("2006-01-02") != value {
			return fmt.Errorf("stock-basic ipo_date %q is invalid", value)
		}
		ipoDate = parsed
	}
	if value := strings.TrimSpace(item.OutDate); value != "" {
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil || parsed.Format("2006-01-02") != value {
			return fmt.Errorf("stock-basic out_date %q is invalid", value)
		}
		outDate = parsed
	}
	if !ipoDate.IsZero() && !outDate.IsZero() && outDate.Before(ipoDate) {
		return errors.New("stock-basic out_date must not precede ipo_date")
	}
	for field, value := range map[string]*float64{
		"pe_dynamic": item.DynamicPE, "pb": item.PB,
		"market_cap_cny": item.MarketCapCNY, "float_market_cap_cny": item.FloatMarketCapCNY,
		"total_shares": item.TotalShares, "float_shares": item.FloatShares,
		"roe_percent": item.ROEPercent, "net_profit_margin_percent": item.NetProfitMarginPercent,
		"net_profit_cny": item.NetProfitCNY, "gross_margin_percent": item.GrossMarginPercent,
	} {
		if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
			return fmt.Errorf("stock-basic %s is non-finite", field)
		}
	}
	if item.MarketCapCNY != nil && *item.MarketCapCNY < 0 {
		return errors.New("stock-basic market_cap_cny must not be negative")
	}
	if item.FloatMarketCapCNY != nil && *item.FloatMarketCapCNY < 0 {
		return errors.New("stock-basic float_market_cap_cny must not be negative")
	}
	if item.MarketCapCNY != nil && item.FloatMarketCapCNY != nil && *item.FloatMarketCapCNY > *item.MarketCapCNY {
		return errors.New("stock-basic float_market_cap_cny must not exceed market_cap_cny")
	}
	if item.TotalShares != nil && *item.TotalShares <= 0 {
		return errors.New("stock-basic total_shares must be positive")
	}
	if item.FloatShares != nil && *item.FloatShares < 0 {
		return errors.New("stock-basic float_shares must not be negative")
	}
	if item.TotalShares != nil && item.FloatShares != nil && *item.FloatShares > *item.TotalShares {
		return errors.New("stock-basic float_shares must not exceed total_shares")
	}
	if item.QualityStatus == model.QualityValid {
		return errors.New("stock-basic cannot be valid without a provider snapshot timestamp")
	}
	if item.QualityStatus != model.QualityDegraded && item.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("stock-basic quality status %q is unsupported", item.QualityStatus)
	}
	if strings.TrimSpace(item.Source) == "" {
		return errors.New("stock-basic source is missing")
	}
	if !hasIdentifiableSourceVersion(item.SourceVersion) {
		return errors.New("stock-basic source_version is missing")
	}
	if item.NormalizationVer != normalize.Version {
		return fmt.Errorf("stock-basic normalization_version %q is unsupported; want %q", item.NormalizationVer, normalize.Version)
	}
	if item.FetchedAt.IsZero() {
		return errors.New("stock-basic fetched_at is missing")
	}
	return nil
}

// StockBasic loads security identity and listing data from independent stock-basic providers.
// betterUnknownStockBasic 优先保留可选基础资料字段覆盖更多的 unknown 记录。
func betterUnknownStockBasic(candidate, current *model.StockBasic) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	coverage := func(item *model.StockBasic) int {
		count := 0
		for _, value := range []*float64{
			item.DynamicPE, item.PB, item.MarketCapCNY, item.FloatMarketCapCNY,
			item.ROEPercent, item.NetProfitMarginPercent, item.NetProfitCNY, item.GrossMarginPercent,
		} {
			if value != nil {
				count++
			}
		}
		for _, value := range []string{item.IPODate, item.OutDate, item.Industry, item.BoardCode, item.SourceVersion} {
			if strings.TrimSpace(value) != "" {
				count++
			}
		}
		return count
	}
	left, right := coverage(candidate), coverage(current)
	if left != right {
		return left > right
	}
	return candidate.FetchedAt.After(current.FetchedAt)
}

func (s *DataService) StockBasic(ctx context.Context, rawSymbol string) (*model.StockBasic, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = 24 * time.Hour
	const degradedTTL = 5 * time.Minute
	key := "md:v1:stock-basic:" + symbol
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var item model.StockBasic
		if json.Unmarshal(data, &item) == nil && validateStockBasic(symbol, &item) == nil && !item.FetchedAt.After(s.nowUTC()) {
			item.Symbol = symbol
			maxAge := ttl
			if item.QualityStatus == model.QualityDegraded {
				maxAge = degradedTTL
			} else if item.QualityStatus == model.QualityUnknown {
				maxAge = 10 * time.Second
			}
			cacheEligible := item.QualityStatus != model.QualityUnknown
			if item.QualityStatus == model.QualityUnknown {
				fallbackExhausted := false
				for _, reason := range item.QualityReasons {
					if reason == "stock_basic_fallback_exhausted_without_usable_quality" {
						fallbackExhausted = true
						break
					}
				}
				cacheEligible = fallbackExhausted || len(s.stockBasicProviders) <= 1
			}
			if cacheEligible && cacheEntryWithinTTL(item.FetchedAt, maxAge, s.nowUTC()) {
				return &item, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("stock-basic cache read failed", "symbol", symbol, "error", cacheErr)
	}
	if len(s.stockBasicProviders) == 0 {
		return nil, false, errors.New("no enabled stock-basic provider")
	}
	var failures []string
	var unknownCandidate *model.StockBasic
	for _, p := range s.stockBasicProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		item, fetchErr := p.FetchStockBasic(ctx, symbol)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if item == nil {
			failures = append(failures, p.Name()+": empty stock-basic response")
			continue
		}
		returnedSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
		if symbolErr != nil || returnedSymbol != symbol {
			failures = append(failures, p.Name()+": stock-basic symbol mismatch")
			continue
		}
		item.Symbol = symbol
		providerSource := strings.TrimSpace(item.Source)
		if providerSource != "" && providerSource != p.Name() {
			failures = append(failures, p.Name()+": stock-basic source does not match Provider.Name()")
			continue
		}
		if providerSource == "" {
			item.Source = p.Name()
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}
		if item.FetchedAt.IsZero() {
			item.FetchedAt = s.nowUTC()
		}
		if item.SecurityTypeLabel == "" {
			item.SecurityTypeLabel = map[int]string{1: "stock", 2: "index", 3: "other", 4: "convertible_bond"}[item.SecurityType]
		}
		if item.ListingStatusLabel == "" {
			item.ListingStatusLabel = map[int]string{0: "delisted", 1: "listed"}[item.ListingStatus]
		}
		if item.QualityStatus == "" {
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_quality_status_missing")
		} else if item.QualityStatus == model.QualityUnknown {
			// 结构完整不等于质量可用；先尝试后备 Provider，不能把 unknown 直接改为 degraded 返回。
			item.QualityReasons = appendReason(item.QualityReasons, "provider_quality_status_unknown")
		}
		if item.QualityStatus == model.QualityValid {
			// 基础资料合并当前估值/财务扩展字段，但 Provider 未暴露可核验快照时间。
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_snapshot_timestamp_not_exposed")
		}
		if item.NormalizationVer == "" {
			item.NormalizationVer = normalize.Version
		}
		if err := validateStockBasic(symbol, item); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if item.QualityStatus == model.QualityUnknown {
			if betterUnknownStockBasic(item, unknownCandidate) {
				copy := *item
				copy.QualityReasons = append([]string(nil), item.QualityReasons...)
				unknownCandidate = &copy
			}
			failures = append(failures, p.Name()+": stock-basic quality is unknown")
			continue
		}
		cacheTTL := ttl
		if item.QualityStatus == model.QualityDegraded {
			cacheTTL = degradedTTL
		}
		payload, marshalErr := json.Marshal(item)
		if marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, cacheTTL); cacheErr != nil {
				s.logger.Warn("stock-basic cache write failed", "symbol", symbol, "error", cacheErr)
			}
		} else {
			s.logger.Warn("stock-basic cache encode failed", "symbol", symbol, "error", marshalErr)
		}
		return item, false, nil
	}
	if unknownCandidate != nil {
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, "stock_basic_fallback_exhausted_without_usable_quality")
		payload, marshalErr := json.Marshal(unknownCandidate)
		if marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, 10*time.Second); cacheErr != nil {
				s.logger.Warn("stock-basic unknown cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all stock-basic providers failed: %s", strings.Join(failures, "; "))
}

func (s *DataService) SearchStocks(ctx context.Context, rawQuery string, limit int) (*model.StockSearchSnapshot, error) {
	query := strings.TrimSpace(rawQuery)
	if query == "" {
		return nil, errors.New("stock-search query is required")
	}
	if len([]rune(query)) > 64 {
		return nil, errors.New("stock-search query must not exceed 64 characters")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		return nil, errors.New("stock-search limit must not exceed 50")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(s.stockSearchProviders) == 0 {
		return nil, errors.New("no enabled stock-search provider")
	}
	failures := make([]string, 0, len(s.stockSearchProviders))
	var unknownEmpty *model.StockSearchSnapshot
	var unknownMatches *model.StockSearchSnapshot
	var staleMatches *model.StockSearchSnapshot
	for _, p := range s.stockSearchProviders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		snapshot, fetchErr := p.SearchStocks(ctx, query, limit)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot == nil {
			failures = append(failures, p.Name()+": empty stock-search response")
			continue
		}
		providerSource := strings.TrimSpace(snapshot.Source)
		if providerSource != "" && providerSource != p.Name() {
			failures = append(failures, p.Name()+": stock-search source does not match Provider.Name()")
			continue
		}
		if providerSource == "" {
			snapshot.Source = p.Name()
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}
		if snapshot.Query == "" {
			snapshot.Query = query
		}
		if snapshot.FetchedAt.IsZero() {
			snapshot.FetchedAt = s.nowUTC()
		}
		if snapshot.QualityStatus == "" {
			snapshot.QualityStatus = model.QualityUnknown
		}
		if err := validateStockSearchSnapshot(query, limit, snapshot); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if snapshot.QualityStatus == model.QualityUnknown {
			if len(snapshot.Items) == 0 {
				// 未知目录中的空匹配不能证明证券不存在，继续尝试其他搜索源。
				unknownEmpty = snapshot
				failures = append(failures, p.Name()+": empty match from unconfirmed stock directory")
			} else {
				// 有匹配条目但目录质量未知时，保留覆盖较完整的候选并继续尝试后备源。
				if unknownMatches == nil || len(snapshot.Items) > len(unknownMatches.Items) {
					unknownMatches = snapshot
				}
				failures = append(failures, p.Name()+": matches retained as unconfirmed directory fallback")
			}
			continue
		}
		if len(snapshot.Items) == 0 && snapshot.QualityStatus == model.QualityStale {
			// 过期目录中的空匹配不能证明证券不存在，继续尝试其他搜索源。
			failures = append(failures, p.Name()+": empty match from stale stock directory")
			continue
		}
		if snapshot.QualityStatus == model.QualityStale {
			// 旧目录有匹配项时保留为最终后备，但先尝试后续来源获取更新结果。
			// 所有来源均失败时优先保留匹配覆盖更完整的候选；条数相同时选较新抓取的快照。
			if staleMatches == nil || len(snapshot.Items) > len(staleMatches.Items) ||
				(len(snapshot.Items) == len(staleMatches.Items) && snapshot.FetchedAt.After(staleMatches.FetchedAt)) {
				staleMatches = snapshot
			}
			failures = append(failures, p.Name()+": stale stock-search matches retained as fallback")
			continue
		}
		// 完整且非空的查询结果，或质量状态有效/降级的确定空结果，均可直接返回。
		return snapshot, nil
	}
	if staleMatches != nil {
		staleMatches.QualityReasons = appendReason(staleMatches.QualityReasons, "stock_search_fallback_exhausted_using_stale_directory")
		return staleMatches, nil
	}
	if unknownMatches != nil {
		unknownMatches.QualityStatus = model.QualityUnknown
		unknownMatches.QualityReasons = appendReason(unknownMatches.QualityReasons, "stock_search_fallback_exhausted_with_unconfirmed_quality")
		return unknownMatches, nil
	}
	if unknownEmpty != nil {
		unknownEmpty.QualityStatus = model.QualityUnknown
		unknownEmpty.QualityReasons = appendReason(unknownEmpty.QualityReasons, "stock_search_fallback_exhausted_without_confirmed_match")
		return unknownEmpty, nil
	}
	return nil, fmt.Errorf("all stock-search providers failed: %s", strings.Join(failures, "; "))
}

func validateStockSearchSnapshot(query string, limit int, snapshot *model.StockSearchSnapshot) error {
	if snapshot == nil {
		return errors.New("stock-search provider returned an empty snapshot")
	}
	if strings.TrimSpace(snapshot.Query) != query {
		return errors.New("stock-search query mismatch")
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("stock-search source, source_version or fetched_at is missing")
	}
	if snapshot.Total < 0 || snapshot.Total < len(snapshot.Items) || len(snapshot.Items) > limit {
		return errors.New("stock-search total or item count is invalid")
	}
	switch snapshot.QualityStatus {
	case model.QualityValid, model.QualityDegraded, model.QualityStale, model.QualityUnknown:
	default:
		return fmt.Errorf("stock-search quality status %q is unsupported", snapshot.QualityStatus)
	}
	seen := make(map[string]struct{}, len(snapshot.Items))
	for _, item := range snapshot.Items {
		if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Exchange) == "" {
			return errors.New("stock-search item has missing code, name or exchange")
		}
		symbol, err := normalize.NormalizeSymbol(item.Symbol)
		if err != nil || symbol != item.Symbol {
			return errors.New("stock-search item has an invalid normalized symbol")
		}
		parts := strings.Split(symbol, ".")
		if len(parts) != 2 || item.Code != parts[0] || item.Exchange != parts[1] {
			return errors.New("stock-search item symbol, code and exchange disagree")
		}
		if _, ok := seen[symbol]; ok {
			return fmt.Errorf("stock-search provider returned duplicate symbol %q", symbol)
		}
		seen[symbol] = struct{}{}
	}
	return nil
}

func validateStockBoardsSnapshot(symbol string, snapshot *model.StockBoardSnapshot) error {
	if snapshot == nil {
		return errors.New("stock-boards provider returned an empty snapshot")
	}
	returnedSymbol, err := normalize.NormalizeSymbol(snapshot.Symbol)
	if err != nil || returnedSymbol != symbol {
		return fmt.Errorf("stock-boards symbol mismatch: requested %s, returned %q", symbol, snapshot.Symbol)
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("stock-boards source, source_version or fetched_at is missing")
	}
	if snapshot.Total < 0 || snapshot.Total > 1000 || len(snapshot.Items) > snapshot.Total {
		return errors.New("stock-boards total/items count is invalid")
	}
	if snapshot.ProviderReturned < 0 || snapshot.ExcludedRows < 0 ||
		(snapshot.ProviderReturned > 0 && (snapshot.ExcludedRows > snapshot.ProviderReturned ||
			snapshot.ProviderReturned != snapshot.Total+snapshot.ExcludedRows)) {
		return errors.New("stock-boards source coverage counters do not reconcile")
	}
	if snapshot.TotalIsLowerBound && snapshot.QualityStatus == model.QualityValid {
		return errors.New("lower-bound stock boards cannot be marked valid")
	}
	if !snapshot.HasData {
		if snapshot.Total != 0 || len(snapshot.Items) != 0 || snapshot.QualityStatus != model.QualityUnknown {
			return errors.New("empty stock-board response must remain unknown, not a verified zero-membership result")
		}
		return nil
	}
	if snapshot.Total == 0 || len(snapshot.Items) == 0 || snapshot.Total != len(snapshot.Items) {
		return errors.New("stock-boards coverage is incomplete")
	}
	if snapshot.QualityStatus == model.QualityValid {
		return errors.New("stock-boards cannot be valid without a provider snapshot timestamp")
	}
	if snapshot.QualityStatus != model.QualityDegraded && snapshot.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("stock-boards quality status %q is unsupported", snapshot.QualityStatus)
	}
	seen := make(map[string]struct{}, len(snapshot.Items))
	hasDegradedItem := false
	for _, item := range snapshot.Items {
		if strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" {
			return errors.New("stock-board item is missing code or name")
		}
		if item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion || item.FetchedAt.IsZero() {
			return errors.New("stock-board item source/version or fetched_at mismatch")
		}
		if item.QualityStatus == model.QualityValid {
			return errors.New("stock-board item cannot be valid without a provider snapshot timestamp")
		}
		if item.QualityStatus != model.QualityDegraded {
			return fmt.Errorf("stock-board quality status %q is unsupported", item.QualityStatus)
		}
		if item.QualityStatus == model.QualityDegraded {
			hasDegradedItem = true
		}
		if _, exists := seen[item.Code]; exists {
			return fmt.Errorf("duplicate stock-board code %q", item.Code)
		}
		seen[item.Code] = struct{}{}
		if item.ChangePercent != nil && (math.IsNaN(*item.ChangePercent) || math.IsInf(*item.ChangePercent, 0)) {
			return fmt.Errorf("stock-board %s has invalid change percent", item.Code)
		}
	}
	if snapshot.QualityStatus == model.QualityValid && hasDegradedItem {
		return errors.New("stock-boards snapshot cannot be valid when one or more items are degraded")
	}
	return nil
}

// StockBoards obtains board membership without mixing it into quote or daily-bar fallback.
// betterUnknownStockBoardsSnapshot 优先保留板块条目更多、涨跌幅字段覆盖更完整的 unknown 候选。
func betterUnknownStockBoardsSnapshot(candidate, current *model.StockBoardSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if len(candidate.Items) != len(current.Items) {
		return len(candidate.Items) > len(current.Items)
	}
	coverage := func(snapshot *model.StockBoardSnapshot) int {
		count := 0
		for _, item := range snapshot.Items {
			if item.ChangePercent != nil {
				count++
			}
			if strings.TrimSpace(item.Name) != "" {
				count++
			}
			if strings.TrimSpace(item.Code) != "" {
				count++
			}
		}
		return count
	}
	left, right := coverage(candidate), coverage(current)
	if left != right {
		return left > right
	}
	return candidate.FetchedAt.After(current.FetchedAt)
}

func (s *DataService) StockBoards(ctx context.Context, rawSymbol string) (*model.StockBoardSnapshot, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const positiveTTL = 12 * time.Hour
	const emptyTTL = 5 * time.Minute
	key := "md:v1:stock-boards:" + symbol
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.StockBoardSnapshot
		if json.Unmarshal(data, &cached) == nil && validateStockBoardsSnapshot(symbol, &cached) == nil && !cached.FetchedAt.After(s.nowUTC()) {
			cached.Symbol = symbol
			ttl := positiveTTL
			cacheEligible := cached.HasData && cached.QualityStatus != model.QualityUnknown
			if !cached.HasData || cached.QualityStatus == model.QualityUnknown {
				ttl = emptyTTL
				fallbackExhausted := false
				for _, reason := range cached.QualityReasons {
					if reason == "stock_boards_fallback_exhausted_without_confirmed_membership" ||
						reason == "stock_boards_fallback_exhausted_with_unconfirmed_quality" {
						fallbackExhausted = true
						break
					}
				}
				cacheEligible = fallbackExhausted || len(s.stockBoardsProviders) <= 1
			}
			if cacheEligible && cacheEntryWithinTTL(cached.FetchedAt, ttl, s.nowUTC()) {
				return &cached, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("stock-boards cache read failed", "symbol", symbol, "error", cacheErr)
	}
	if len(s.stockBoardsProviders) == 0 {
		return nil, false, errors.New("no enabled stock-boards provider")
	}
	var failures []string
	var unknownCandidate *model.StockBoardSnapshot
	for _, p := range s.stockBoardsProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		item, fetchErr := p.FetchStockBoards(ctx, symbol)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if item == nil {
			failures = append(failures, p.Name()+": empty stock-boards response")
			continue
		}
		returnedSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
		if symbolErr != nil || returnedSymbol != symbol {
			failures = append(failures, p.Name()+": stock-boards symbol mismatch")
			continue
		}
		item.Symbol = symbol
		providerSource := strings.TrimSpace(item.Source)
		if providerSource != "" && providerSource != p.Name() {
			failures = append(failures, p.Name()+": stock-boards source does not match Provider.Name()")
			continue
		}
		missingSource := providerSource == ""
		if missingSource {
			item.Source = p.Name()
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}
		if item.FetchedAt.IsZero() {
			item.FetchedAt = s.nowUTC()
		}
		for index := range item.Items {
			boardSource := strings.TrimSpace(item.Items[index].Source)
			if boardSource != "" && boardSource != p.Name() {
				missingSource = false
				providerSource = "mismatch"
				break
			}
			if boardSource == "" {
				missingSource = true
				item.Items[index].Source = p.Name()
				item.Items[index].QualityStatus = model.QualityDegraded
				item.Items[index].QualityReasons = appendReason(item.Items[index].QualityReasons, "provider_source_missing_assumed_from_provider_name")
			}
		}
		if providerSource == "mismatch" {
			failures = append(failures, p.Name()+": stock-board item source does not match Provider.Name()")
			continue
		}
		if missingSource {
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}
		for index := range item.Items {
			if item.Items[index].FetchedAt.IsZero() {
				item.Items[index].FetchedAt = item.FetchedAt
			}
			if item.Items[index].SourceVersion == "" {
				item.Items[index].SourceVersion = item.SourceVersion
			}
			if item.Items[index].QualityStatus == "" || item.Items[index].QualityStatus == model.QualityUnknown {
				item.Items[index].QualityStatus = model.QualityDegraded
				item.Items[index].QualityReasons = appendReason(item.Items[index].QualityReasons, "provider_quality_not_reported")
			}
			if item.Items[index].QualityStatus == model.QualityValid {
				item.Items[index].QualityStatus = model.QualityDegraded
				item.Items[index].QualityReasons = appendReason(item.Items[index].QualityReasons, "provider_snapshot_timestamp_not_exposed")
			}
		}
		if item.QualityStatus == "" {
			if item.HasData {
				item.QualityStatus = model.QualityDegraded
				item.QualityReasons = appendReason(item.QualityReasons, "provider_quality_not_reported")
			} else {
				item.QualityStatus = model.QualityUnknown
			}
		}
		if item.QualityStatus == model.QualityValid {
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_snapshot_timestamp_not_exposed")
		}
		if err := validateStockBoardsSnapshot(symbol, item); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if !item.HasData || item.QualityStatus == model.QualityUnknown {
			// 空成员列表或有条目但质量未知，都不能跳过后备来源。
			if betterUnknownStockBoardsSnapshot(item, unknownCandidate) {
				unknownCandidate = item
			}
			if !item.HasData {
				failures = append(failures, p.Name()+": empty board membership is unknown, not confirmed zero")
			} else {
				failures = append(failures, p.Name()+": board membership rows are present but snapshot quality is unknown")
			}
			continue
		}
		// 已确认有返回条目的快照可以缓存较长时间。
		payload, marshalErr := json.Marshal(item)
		if marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, positiveTTL); cacheErr != nil {
				s.logger.Warn("stock-boards cache write failed", "symbol", symbol, "error", cacheErr)
			}
		} else {
			s.logger.Warn("stock-boards cache encode failed", "symbol", symbol, "error", marshalErr)
		}
		return item, false, nil
	}
	if unknownCandidate != nil {
		reason := "stock_boards_fallback_exhausted_with_unconfirmed_quality"
		if !unknownCandidate.HasData {
			reason = "stock_boards_fallback_exhausted_without_confirmed_membership"
		}
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, reason)
		payload, marshalErr := json.Marshal(unknownCandidate)
		if marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, emptyTTL); cacheErr != nil {
				s.logger.Warn("stock-boards unknown cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all stock-boards providers failed: %s", strings.Join(failures, "; "))
}

// SetChipDistributionProviders 注册独立的原生筹码分布 Provider。
func (s *DataService) SetChipDistributionProviders(providers []provider.ChipDistributionProvider) {
	s.chipDistributionProviders = append([]provider.ChipDistributionProvider(nil), providers...)
}

func (s *DataService) ChipDistributionProviders() []provider.ChipDistributionProvider {
	return append([]provider.ChipDistributionProvider(nil), s.chipDistributionProviders...)
}

// SetSupplementProviders 注册显式启用的非价格类补充数据源。
// 此类 Provider 不会被加入实时行情或日 K 的兜底链。
func (s *DataService) SetSupplementProviders(providers []provider.SupplementProvider) {
	s.supplementProviders = append([]provider.SupplementProvider(nil), providers...)
}

func (s *DataService) SupplementProviders() []provider.SupplementProvider {
	return append([]provider.SupplementProvider(nil), s.supplementProviders...)
}

// SetCapitalFlowProviders 注册独立的资金流数据源，避免资金流能力依赖筹码分布接口。
func (s *DataService) SetCapitalFlowProviders(providers []provider.CapitalFlowProvider) {
	s.capitalFlowProviders = append([]provider.CapitalFlowProvider(nil), providers...)
}

// hasIdentifiableSourceVersion 保持 Service 校验入口兼容，规则统一委托给 Validation。
func hasIdentifiableSourceVersion(value string) bool {
	return validation.IsIdentifiableSourceVersion(value)
}

// CapitalFlowProviders 合并独立资金流 Provider 与旧版 SupplementProvider，按名称去重。
func (s *DataService) CapitalFlowProviders() []provider.CapitalFlowProvider {
	out := make([]provider.CapitalFlowProvider, 0, len(s.capitalFlowProviders)+len(s.supplementProviders))
	seen := make(map[string]struct{}, len(s.capitalFlowProviders)+len(s.supplementProviders))
	appendUnique := func(p provider.CapitalFlowProvider) {
		if p == nil {
			return
		}
		name := strings.ToLower(strings.TrimSpace(p.Name()))
		if _, exists := seen[name]; exists {
			return
		}
		seen[name] = struct{}{}
		out = append(out, p)
	}
	for _, p := range s.capitalFlowProviders {
		appendUnique(p)
	}
	for _, p := range s.supplementProviders {
		appendUnique(p)
	}
	return out
}
func validateChipDistributionSnapshot(symbol string, item *model.ChipDistribution) error {
	return validateChipDistributionSnapshotAt(symbol, item, platformtime.SystemClock{}.Now())
}

func validateChipDistributionSnapshotAt(symbol string, item *model.ChipDistribution, now time.Time) error {
	if item == nil {
		return errors.New("chip-distribution response is empty")
	}
	canonical, err := normalize.NormalizeSymbol(item.Symbol)
	if err != nil || canonical != symbol || item.Symbol != symbol {
		return errors.New("chip-distribution symbol mismatch")
	}
	if item.AverageCost <= 0 || !isFiniteSupplement(item.AverageCost) {
		return errors.New("chip-distribution average cost is invalid")
	}
	for _, value := range []*float64{item.Cost90Low, item.Cost90High, item.Cost70Low, item.Cost70High} {
		if value != nil && (*value <= 0 || !isFiniteSupplement(*value)) {
			return errors.New("chip-distribution cost range contains an invalid value")
		}
	}
	if item.Cost90Low != nil && item.Cost90High != nil && *item.Cost90Low > *item.Cost90High {
		return errors.New("chip-distribution 90% cost range is reversed")
	}
	if item.Cost70Low != nil && item.Cost70High != nil && *item.Cost70Low > *item.Cost70High {
		return errors.New("chip-distribution 70% cost range is reversed")
	}
	for _, ratio := range []*float64{item.ProfitRatio, item.Concentration90, item.Concentration70} {
		if ratio != nil && (!isFiniteSupplement(*ratio) || *ratio < 0 || *ratio > 1) {
			return errors.New("chip-distribution ratio is outside [0,1]")
		}
	}
	today := now.In(marketLocation()).Format("2006-01-02")
	for _, date := range []string{item.Date, item.ProviderDate} {
		if strings.TrimSpace(date) == "" {
			continue
		}
		parsed, dateErr := time.Parse("2006-01-02", date)
		if dateErr != nil || parsed.Format("2006-01-02") != date {
			return errors.New("chip-distribution provider date is invalid")
		}
		if date > today {
			return errors.New("chip-distribution provider date is in the future")
		}
	}
	if strings.TrimSpace(item.Source) == "" || !hasIdentifiableSourceVersion(item.SourceVersion) || item.FetchedAt.IsZero() {
		return errors.New("chip-distribution source/source_version is missing or unidentifiable, or fetched_at is missing")
	}
	if item.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("chip-distribution fetched_at is in the future")
	}
	if item.MedianCost != nil && (*item.MedianCost <= 0 || !isFiniteSupplement(*item.MedianCost)) {
		return errors.New("chip-distribution median cost is invalid")
	}
	if len(item.Distribution) > 0 {
		totalShare := 0.0
		previousPrice := 0.0
		for _, bucket := range item.Distribution {
			if bucket.Price <= 0 || !isFiniteSupplement(bucket.Price) ||
				bucket.Share < 0 || bucket.Share > 1 || !isFiniteSupplement(bucket.Share) ||
				(previousPrice > 0 && bucket.Price <= previousPrice) {
				return errors.New("chip-distribution histogram contains an invalid or unordered bucket")
			}
			totalShare += bucket.Share
			previousPrice = bucket.Price
		}
		if math.Abs(totalShare-1) > 1e-4 {
			return errors.New("chip-distribution histogram shares do not sum to one")
		}
	}
	if item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded && item.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("chip-distribution quality %q is unsupported", item.QualityStatus)
	}
	return nil
}

func validateCapitalFlowSnapshot(symbol string, item *model.CapitalFlow) error {
	return validateCapitalFlowSnapshotAt(symbol, item, platformtime.SystemClock{}.Now())
}

func validateCapitalFlowSnapshotAt(symbol string, item *model.CapitalFlow, now time.Time) error {
	if item == nil {
		return errors.New("capital-flow response is empty")
	}
	canonical, err := normalize.NormalizeSymbol(item.Symbol)
	if err != nil || canonical != symbol || item.Symbol != symbol {
		return errors.New("capital-flow symbol mismatch")
	}
	providerDate := strings.TrimSpace(item.ProviderDate)
	if providerDate == "" {
		return errors.New("capital-flow provider date is missing")
	}
	parsedDate, dateErr := time.Parse("2006-01-02", providerDate)
	today := now.In(marketLocation()).Format("2006-01-02")
	if dateErr != nil || parsedDate.Format("2006-01-02") != providerDate || providerDate > today {
		return errors.New("capital-flow provider date is invalid or in the future")
	}
	if strings.TrimSpace(item.Source) == "" || !hasIdentifiableSourceVersion(item.SourceVersion) || item.FetchedAt.IsZero() {
		return errors.New("capital-flow source/source_version is missing or unidentifiable, or fetched_at is missing")
	}
	if item.FetchedAt.After(now.Add(5 * time.Minute)) {
		return errors.New("capital-flow fetched_at is in the future")
	}
	if item.Observations < 0 {
		return errors.New("capital-flow observation count cannot be negative")
	}
	if item.MainNetInflow != nil && item.Observations < 1 {
		return errors.New("capital-flow main net inflow requires at least one observation")
	}
	if item.Inflow5D != nil && item.Observations < 5 {
		return errors.New("capital-flow five-day sum requires at least five observations")
	}
	if item.Inflow10D != nil && item.Observations < 10 {
		return errors.New("capital-flow ten-day sum requires at least ten observations")
	}
	hasUsableMetric := false
	for _, value := range []*float64{item.MainNetInflow, item.Inflow5D, item.Inflow10D} {
		if value != nil {
			if !isFiniteSupplement(*value) {
				return errors.New("capital-flow amount is non-finite")
			}
			hasUsableMetric = true
		}
	}
	// 最新汇总值可能缺失，但历史窗口仍可能包含可用观测；不能因此丢弃整条历史曲线。
	for _, observation := range item.History {
		if observation.MainNetInflow != nil {
			hasUsableMetric = true
			break
		}
	}
	if !hasUsableMetric {
		for _, observation := range item.History {
			if observation.MainNetInflow != nil {
				hasUsableMetric = true
				break
			}
		}
	}
	if !hasUsableMetric {
		return errors.New("capital-flow snapshot contains no usable amount metrics or history")
	}
	if len(item.History) > item.Observations {
		return errors.New("capital-flow history exceeds observation count")
	}
	previousDate := ""
	for index, observation := range item.History {
		parsed, parseErr := time.Parse("2006-01-02", observation.TradeDate)
		if parseErr != nil || parsed.Format("2006-01-02") != observation.TradeDate ||
			observation.TradeDate > today || (previousDate != "" && observation.TradeDate >= previousDate) {
			return fmt.Errorf("capital-flow history observation %d has an invalid or unordered trade date", index)
		}
		if observation.MainNetInflow != nil && !isFiniteSupplement(*observation.MainNetInflow) {
			return fmt.Errorf("capital-flow history observation %d has a non-finite amount", index)
		}
		previousDate = observation.TradeDate
	}
	if len(item.History) > 0 && item.History[0].TradeDate != providerDate {
		return errors.New("capital-flow provider date does not match latest history observation")
	}
	if item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded && item.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("capital-flow quality %q is unsupported", item.QualityStatus)
	}
	return nil
}

func (s *DataService) ChipDistribution(ctx context.Context, rawSymbol string) (*model.ChipDistribution, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	chipProviders := make([]chipDistributionSource, 0, len(s.chipDistributionProviders)+len(s.supplementProviders))
	seenChipProviders := make(map[string]struct{}, len(s.chipDistributionProviders)+len(s.supplementProviders))
	for _, p := range s.chipDistributionProviders {
		if p == nil {
			continue
		}
		providerKey := strings.ToLower(strings.TrimSpace(p.Name()))
		if _, exists := seenChipProviders[providerKey]; exists {
			continue
		}
		seenChipProviders[providerKey] = struct{}{}
		chipProviders = append(chipProviders, p)
	}
	for _, p := range s.supplementProviders {
		if p == nil {
			continue
		}
		providerKey := strings.ToLower(strings.TrimSpace(p.Name()))
		if _, exists := seenChipProviders[providerKey]; exists {
			continue
		}
		seenChipProviders[providerKey] = struct{}{}
		chipProviders = append(chipProviders, p)
	}
	if len(chipProviders) == 0 {
		return nil, false, errors.New("no enabled chip-distribution provider")
	}
	providerNames := make([]string, 0, len(chipProviders))
	for _, p := range chipProviders {
		providerNames = append(providerNames, strings.TrimSpace(p.Name()))
	}
	// 缓存键包含完整 Provider 顺序，配置变化后不会复用旧来源链的选择结果。
	key := "md:v4:chip:" + strings.Join(providerNames, ",") + ":" + symbol
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var item model.ChipDistribution
		if json.Unmarshal(data, &item) == nil && validateChipDistributionSnapshotAt(symbol, &item, s.nowUTC()) == nil && cacheEntryWithinTTL(item.FetchedAt, 5*time.Minute, s.nowUTC()) {
			cacheEligible := item.QualityStatus != model.QualityUnknown
			if item.QualityStatus == model.QualityUnknown {
				fallbackExhausted := false
				for _, reason := range item.QualityReasons {
					if reason == "chip_distribution_fallback_exhausted_without_usable_quality" {
						fallbackExhausted = true
						break
					}
				}
				cacheEligible = fallbackExhausted || len(chipProviders) <= 1
			}
			if cacheEligible {
				return &item, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("chip cache read failed", "error", cacheErr)
	}
	var failures []string
	var degradedCandidate, unknownCandidate *model.ChipDistribution
	for _, p := range chipProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		providerStarted := time.Now()
		s.logger.Debug("chip-distribution provider request started", "provider", p.Name(), "symbol", symbol)
		item, fetchErr := p.FetchChipDistribution(ctx, symbol)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			s.logger.Warn("chip-distribution provider request failed", "provider", p.Name(), "symbol", symbol, "duration_ms", time.Since(providerStarted).Milliseconds(), "stage", "fetch", "error", fetchErr)
			continue
		}
		if item == nil {
			failure := errors.New("empty chip-distribution response")
			failures = append(failures, p.Name()+": "+failure.Error())
			s.logger.Warn("chip-distribution provider response rejected", "provider", p.Name(), "symbol", symbol, "duration_ms", time.Since(providerStarted).Milliseconds(), "stage", "empty_response", "error", failure)
			continue
		}
		itemSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
		if symbolErr != nil || itemSymbol != symbol {
			failure := errors.New("chip response symbol mismatch")
			failures = append(failures, p.Name()+": "+failure.Error())
			s.logger.Warn("chip-distribution provider response rejected", "provider", p.Name(), "symbol", symbol, "duration_ms", time.Since(providerStarted).Milliseconds(), "stage", "symbol_validation", "error", failure)
			continue
		}
		item.Symbol = symbol
		providerSource := strings.TrimSpace(item.Source)
		if providerSource != "" && providerSource != p.Name() {
			failure := errors.New("chip-distribution source does not match Provider.Name()")
			failures = append(failures, p.Name()+": "+failure.Error())
			s.logger.Warn("chip-distribution provider response rejected", "provider", p.Name(), "symbol", symbol, "duration_ms", time.Since(providerStarted).Milliseconds(), "stage", "source_validation", "error", failure)
			continue
		}
		if providerSource == "" {
			item.Source = p.Name()
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}

		// fetched_at 表示服务收到回包的时刻，不信任上游同名字段。
		item.FetchedAt = s.nowUTC()
		if item.QualityStatus == "" {
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_quality_status_missing")
		}
		if err := validateChipDistributionSnapshotAt(symbol, item, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			s.logger.Warn("chip-distribution provider response rejected", "provider", p.Name(), "symbol", symbol, "duration_ms", time.Since(providerStarted).Milliseconds(), "stage", "snapshot_validation", "error", err)
			continue
		}
		switch item.QualityStatus {
		case model.QualityValid:
			// valid 已通过完整质量门禁，优先返回，不再增加后续 Provider 请求。
			if encoded, encodeErr := json.Marshal(item); encodeErr == nil {
				if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
					s.logger.Warn("chip cache write failed", "error", cacheErr)
				}
			}
			s.logger.Info("chip-distribution provider response accepted", "provider", p.Name(), "symbol", symbol, "quality", item.QualityStatus, "duration_ms", time.Since(providerStarted).Milliseconds())
			return item, false, nil
		case model.QualityDegraded:
			// degraded 仍可使用，但先保留候选并继续寻找 valid 或指标更完整的来源。
			if betterChipDistributionSnapshot(item, degradedCandidate) {
				degradedCandidate = item
			}
			s.logger.Info("chip-distribution provider returned degraded candidate", "provider", p.Name(), "symbol", symbol, "estimated", chipDistributionIsEstimated(item), "duration_ms", time.Since(providerStarted).Milliseconds())
		case model.QualityUnknown:
			// unknown 即使带有指标也不能抢先返回，留到所有可用来源都尝试后再决定。
			if betterChipDistributionSnapshot(item, unknownCandidate) {
				unknownCandidate = item
			}
			failures = append(failures, p.Name()+": chip-distribution quality is unknown")
			s.logger.Warn("chip-distribution provider returned unknown-quality candidate", "provider", p.Name(), "symbol", symbol, "estimated", chipDistributionIsEstimated(item), "duration_ms", time.Since(providerStarted).Milliseconds())
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if degradedCandidate != nil {
		if encoded, encodeErr := json.Marshal(degradedCandidate); encodeErr == nil {
			if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
				s.logger.Warn("chip degraded cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	if unknownCandidate != nil {
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, "chip_distribution_fallback_exhausted_without_usable_quality")
		if encoded, encodeErr := json.Marshal(unknownCandidate); encodeErr == nil {
			if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
				s.logger.Warn("chip unknown cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all chip-distribution providers failed: %s", strings.Join(failures, " | "))
}

// betterCapitalFlowSnapshot 在同一质量等级内优先保留金额指标和有效历史观测更多的候选；同指标数时优先较新的源端日期。
func betterCapitalFlowSnapshot(candidate, current *model.CapitalFlow) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	metricCount := func(item *model.CapitalFlow) int {
		count := 0
		for _, value := range []*float64{item.MainNetInflow, item.Inflow5D, item.Inflow10D} {
			if value != nil {
				count++
			}
		}
		for _, observation := range item.History {
			if observation.MainNetInflow != nil {
				count++
			}
		}
		return count
	}
	left, right := metricCount(candidate), metricCount(current)
	if left != right {
		return left > right
	}
	if candidate.ProviderDate != current.ProviderDate {
		return candidate.ProviderDate > current.ProviderDate
	}
	return candidate.Observations > current.Observations
}

// betterChipDistributionSnapshot 在同一质量等级内优先保留成本区间、获利比例、集中度和分布字段更多的候选。
func betterChipDistributionSnapshot(candidate, current *model.ChipDistribution) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	// 东财结果由日 K 和换手率估算；妙想返回的是上游指标。
	// 比较候选时先保护数据来源真实性，再比较指标数量和源端日期。
	candidateEstimated := chipDistributionIsEstimated(candidate)
	currentEstimated := chipDistributionIsEstimated(current)
	if candidateEstimated != currentEstimated {
		return !candidateEstimated
	}
	metricCount := func(item *model.ChipDistribution) int {
		count := 0
		for _, value := range []*float64{
			item.Cost90Low, item.Cost90High, item.Cost70Low, item.Cost70High,
			item.MedianCost, item.ProfitRatio, item.Concentration90, item.Concentration70,
		} {
			if value != nil {
				count++
			}
		}
		if len(item.Distribution) > 0 {
			count++
		}
		return count
	}
	left, right := metricCount(candidate), metricCount(current)
	if left != right {
		return left > right
	}
	candidateDate := candidate.ProviderDate
	if candidateDate == "" {
		candidateDate = candidate.Date
	}
	currentDate := current.ProviderDate
	if currentDate == "" {
		currentDate = current.Date
	}
	return candidateDate > currentDate
}

// chipDistributionIsEstimated 识别项目自行估算的筹码结果，避免字段多就覆盖上游真实指标。
func chipDistributionIsEstimated(item *model.ChipDistribution) bool {
	if item == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(item.Source), "eastmoney") {
		return true
	}
	for _, reason := range item.QualityReasons {
		if reason == "chip_metrics_computed_from_latest_120_daily_bars" ||
			reason == "daily_ohlc_based_turnover_estimation" {
			return true
		}
	}
	return false
}

func (s *DataService) CapitalFlow(ctx context.Context, rawSymbol string) (*model.CapitalFlow, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	providers := s.CapitalFlowProviders()
	providerNames := make([]string, 0, len(providers))
	for _, p := range providers {
		providerNames = append(providerNames, strings.TrimSpace(p.Name()))
	}
	// 缓存键包含完整 Provider 顺序，配置变化后不会复用旧来源链的选择结果。
	key := "md:v3:capital-flow:" + strings.Join(providerNames, ",") + ":" + symbol
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var item model.CapitalFlow
		if json.Unmarshal(data, &item) == nil && validateCapitalFlowSnapshotAt(symbol, &item, s.nowUTC()) == nil && cacheEntryWithinTTL(item.FetchedAt, 5*time.Minute, s.nowUTC()) {
			cacheEligible := item.QualityStatus != model.QualityUnknown
			if item.QualityStatus == model.QualityUnknown {
				fallbackExhausted := false
				for _, reason := range item.QualityReasons {
					if reason == "capital_flow_fallback_exhausted_without_usable_quality" {
						fallbackExhausted = true
						break
					}
				}
				// 多 Provider 场景不让旧 unknown 缓存挡住后备源；只有明确记录回退耗尽才允许命中。
				cacheEligible = fallbackExhausted || len(providers) <= 1
			}
			if cacheEligible {
				return &item, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("capital-flow cache read failed", "error", cacheErr)
	}
	if len(providers) == 0 {
		return nil, false, errors.New("no enabled capital-flow provider")
	}
	var failures []string
	var degradedCandidate, unknownCandidate *model.CapitalFlow
	for _, p := range providers {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		item, fetchErr := p.FetchCapitalFlow(ctx, symbol)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if item == nil {
			failures = append(failures, p.Name()+": empty capital-flow response")
			continue
		}
		itemSymbol, symbolErr := normalize.NormalizeSymbol(item.Symbol)
		if symbolErr != nil || itemSymbol != symbol {
			failures = append(failures, p.Name()+": capital-flow response symbol mismatch")
			continue
		}
		item.Symbol = symbol
		providerSource := strings.TrimSpace(item.Source)
		if providerSource != "" && providerSource != p.Name() {
			failures = append(failures, p.Name()+": capital-flow source does not match Provider.Name()")
			continue
		}
		if providerSource == "" {
			item.Source = p.Name()
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}

		// fetched_at 表示服务收到回包的时刻，不信任上游同名字段。
		item.FetchedAt = s.nowUTC()
		if item.QualityStatus == "" {
			item.QualityStatus = model.QualityDegraded
			item.QualityReasons = appendReason(item.QualityReasons, "provider_quality_status_missing")
		}
		if err := validateCapitalFlowSnapshotAt(symbol, item, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		switch item.QualityStatus {
		case model.QualityValid:
			// valid 已通过完整质量门禁，优先返回，不再增加后续 Provider 请求。
			if encoded, encodeErr := json.Marshal(item); encodeErr == nil {
				if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
					s.logger.Warn("capital-flow cache write failed", "error", cacheErr)
				}
			}
			return item, false, nil
		case model.QualityDegraded:
			// degraded 仍可使用，但先保留候选并继续寻找 valid 或指标更完整的来源。
			if betterCapitalFlowSnapshot(item, degradedCandidate) {
				degradedCandidate = item
			}
		case model.QualityUnknown:
			// unknown 即使包含数值也不能抢先返回；优先给后续来源机会。
			if betterCapitalFlowSnapshot(item, unknownCandidate) {
				unknownCandidate = item
			}
			failures = append(failures, p.Name()+": capital-flow quality is unknown")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if degradedCandidate != nil {
		if encoded, encodeErr := json.Marshal(degradedCandidate); encodeErr == nil {
			if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
				s.logger.Warn("capital-flow degraded cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	if unknownCandidate != nil {
		unknownCandidate.QualityStatus = model.QualityUnknown
		unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, "capital_flow_fallback_exhausted_without_usable_quality")
		if encoded, encodeErr := json.Marshal(unknownCandidate); encodeErr == nil {
			if cacheErr := s.cache.Set(ctx, key, encoded, 5*time.Minute); cacheErr != nil {
				s.logger.Warn("capital-flow unknown cache write failed", "symbol", symbol, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all capital-flow providers failed: %s", strings.Join(failures, " | "))
}
func degradeQualityStatus(status *model.QualityStatus) {
	if status == nil {
		return
	}
	if *status == "" || *status == model.QualityValid {
		*status = model.QualityDegraded
	}
}

func appendReason(reasons []string, value string) []string {
	for _, reason := range reasons {
		if reason == value {
			return reasons
		}
	}
	return append(reasons, value)
}

func isFiniteSupplement(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (s *DataService) QuoteProviders() []provider.QuoteProvider {
	return append([]provider.QuoteProvider(nil), s.quoteProviders...)
}
func (s *DataService) BarProviders() []provider.DailyBarProvider {
	return append([]provider.DailyBarProvider(nil), s.barProviders...)
}
func (s *DataService) Ready(ctx context.Context) error {
	if s == nil {
		return fault.New(fault.ClassValidation, "market_data.readiness_service_missing", "Market Data service is not configured", nil)
	}
	if ctx == nil {
		return fault.New(fault.ClassValidation, "market_data.readiness_context_missing", "readiness context is required", nil)
	}
	cacheEnabled := true
	if availability, ok := s.cache.(cache.Availability); ok {
		cacheEnabled = availability.Enabled()
	}
	storeEnabled := s.store != nil && s.store.Configured()
	checks := []platformdiagnostics.Check{
		{
			ID: "market-data.redis", Name: "Redis", Required: cacheEnabled, Timeout: 3 * time.Second,
			Run: func(checkCtx context.Context) (platformdiagnostics.Observation, error) {
				if !cacheEnabled {
					return platformdiagnostics.Observation{Status: platformdiagnostics.StatusSkipped, ReasonCode: "market_data.redis_disabled", SafeMessage: "Redis cache is intentionally disabled"}, nil
				}
				if s.cache == nil {
					return platformdiagnostics.Observation{}, fault.New(fault.ClassInternal, "market_data.redis_dependency_missing", "Redis dependency is not configured", nil)
				}
				if err := s.cache.Ping(checkCtx); err != nil {
					return platformdiagnostics.Observation{}, readinessDependencyFault("redis", "market_data.redis_unavailable", "Redis is unavailable", err)
				}
				return platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy, SafeMessage: "Redis is ready"}, nil
			},
		},
		{
			ID: "market-data.mariadb", Name: "MariaDB", Required: storeEnabled, Timeout: 3 * time.Second,
			Run: func(checkCtx context.Context) (platformdiagnostics.Observation, error) {
				if !storeEnabled {
					return platformdiagnostics.Observation{Status: platformdiagnostics.StatusSkipped, ReasonCode: "market_data.storage_not_configured", SafeMessage: "MariaDB storage is not configured"}, nil
				}
				if err := s.store.Ping(checkCtx); err != nil {
					return platformdiagnostics.Observation{}, readinessDependencyFault("sql", "market_data.mariadb_unavailable", "MariaDB is unavailable", err)
				}
				if err := s.store.ValidateSchema(checkCtx); err != nil {
					return platformdiagnostics.Observation{}, fault.New(fault.ClassUnavailable, "market_data.schema_drift", "Market Data schema is not ready", err)
				}
				return platformdiagnostics.Observation{Status: platformdiagnostics.StatusHealthy, SafeMessage: "MariaDB and final schema is ready"}, nil
			},
		},
	}
	report, err := (platformdiagnostics.Runner{MaxConcurrent: 2, TotalTimeout: 5 * time.Second}).Run(ctx, checks)
	if err != nil {
		return err
	}
	for _, result := range report.Results {
		switch result.Observation.Status {
		case platformdiagnostics.StatusHealthy, platformdiagnostics.StatusSkipped:
			continue
		default:
			if result.Fault != nil {
				return result.Fault
			}
			return fault.New(fault.ClassUnavailable, "market_data.readiness_not_healthy", "Market Data dependencies are not ready", nil)
		}
	}
	return nil
}

func readinessDependencyFault(dependency, code, message string, cause error) *fault.Fault {
	class := fault.ClassUnavailable
	retryable := false
	if errors.Is(cause, context.DeadlineExceeded) {
		class = fault.ClassTimeout
		retryable = true
	}
	result := fault.New(class, code, message, cause)
	result.Dependency = dependency
	result.Retryable = retryable
	return result
}

func (s *DataService) Quote(ctx context.Context, rawSymbol string) (*model.Quote, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	key := "md:v4:quote:" + symbol
	if data, ok, e := s.cache.Get(ctx, key); e == nil && ok {
		var q model.Quote
		if json.Unmarshal(data, &q) == nil {
			cachedSymbol, symbolErr := normalize.NormalizeSymbol(q.Symbol)
			if symbolErr == nil && cachedSymbol == symbol {
				q.Symbol = cachedSymbol
			}
			cacheNow := s.nowUTC()
			if symbolErr == nil && cachedSymbol == symbol && hasIdentifiableSourceVersion(q.SourceVersion) && q.NormalizationVer == normalize.Version &&
				serviceTimestampIsSane(q.FetchedAt, cacheNow) && serviceTimestampIsSane(q.NormalizedAt, cacheNow) &&
				normalize.ValidateQuote(&q) == nil {
				applyQuoteFreshness(&q, cacheNow)
				cacheTTL := s.quoteTTL
				if q.QualityStatus == model.QualityDegraded {
					cacheTTL = configuredDegradedCacheTTL(cacheTTL)
				}
				if quoteCacheEligible(&q) && cacheEntryWithinTTL(q.FetchedAt, cacheTTL, cacheNow) {
					return &q, true, nil
				}
				s.logger.Warn("stale or untrustworthy quote cache payload ignored; refreshing provider", "symbol", symbol, "quality_status", q.QualityStatus, "quality_reasons", q.QualityReasons)
			} else {
				s.logger.Warn("invalid quote cache payload ignored", "symbol", symbol)
			}
		} else {
			s.logger.Warn("unparseable quote cache payload ignored", "symbol", symbol)
		}
	} else if e != nil {
		s.logger.Warn("quote cache read failed", "error", e)
	}
	var errs []string
	timeoutFailures := 0
	var degradedFallback *model.Quote
	var qualityFallback *model.Quote
	fetchID := newFetchIDAt(s.nowUTC())
	if len(s.quoteProviders) == 0 {
		return nil, false, errors.New("no enabled quote provider")
	}
	for i, p := range s.quoteProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		breakerKey := p.Name() + ":quote"
		if !s.breaker.Allow(breakerKey) {
			errs = append(errs, p.Name()+": quote circuit breaker open")
			continue
		}
		q, e := retryQuote(ctx, s.retries, func(callCtx context.Context) (*model.Quote, error) { return p.FetchQuote(callCtx, symbol) })
		if ctx.Err() != nil {
			s.breaker.Abandon(breakerKey)
			return nil, false, ctx.Err()
		}
		if e != nil {
			recordProviderCallFailure(s.breaker, breakerKey, e)
			if errors.Is(e, context.DeadlineExceeded) {
				timeoutFailures++
			}
			safeError := s.logProviderFailure(fetchID, "quote", symbol, p.Name(), e)
			errs = append(errs, p.Name()+": "+safeError)
			continue
		}
		if q == nil {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": empty quote without error")
			continue
		}
		if !hasIdentifiableSourceVersion(q.SourceVersion) {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": quote source_version is missing")
			continue
		}
		q.SourceVersion = strings.TrimSpace(q.SourceVersion)
		providerSource := strings.TrimSpace(q.Source)
		if providerSource != "" && providerSource != p.Name() {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": provider returned a source identity different from Provider.Name()")
			continue
		}
		if providerSource == "" {
			degradeQualityStatus(&q.QualityStatus)
			appendReasonOnce(&q.QualityReasons, "provider_source_missing_assumed_from_provider_name")
		}
		// fetched_at 是服务接收到 Provider 回包的时间，不能信任上游同名字段。
		receivedAt := s.nowUTC()
		if strings.TrimSpace(q.Symbol) != "" {
			providerSymbol, symbolErr := normalize.NormalizeSymbol(q.Symbol)
			if symbolErr != nil || providerSymbol != symbol {
				s.breaker.ContractFailure(breakerKey)
				errs = append(errs, p.Name()+": provider returned a different or invalid symbol")
				continue
			}
		} else {
			degradeQualityStatus(&q.QualityStatus)
			appendReasonOnce(&q.QualityReasons, "provider_symbol_missing_assumed_from_request")
		}
		q.Symbol = symbol
		q.Source = p.Name()
		q.RequestID = fetchID
		q.FetchedAt = receivedAt
		if q.NormalizationVer == "" {
			q.NormalizationVer = normalize.Version
		}
		if q.NormalizationVer != normalize.Version {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": quote normalization_version is unsupported")
			continue
		}
		if i > 0 {
			q.FallbackFrom = s.quoteProviders[0].Name()
			q.FallbackReason = strings.Join(errs, "; ")
		}
		if q.Amount == nil {
			degradeQualityStatus(&q.QualityStatus)
			appendReasonOnce(&q.QualityReasons, "amount_missing_from_provider")
		}
		if e = normalize.ValidateQuote(q); e != nil {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+" failed contract validation: "+e.Error())
			continue
		}
		applyQuoteFreshness(q, s.nowUTC())
		q.NormalizedAt = s.nowUTC()
		if !quoteCacheEligible(q) {
			s.breaker.QualityDegraded(breakerKey)
			errs = append(errs, p.Name()+": quote not suitable as a fresh live snapshot: "+strings.Join(q.QualityReasons, ","))
			copy := *q
			copy.QualityReasons = append([]string(nil), q.QualityReasons...)
			if qualityFallback == nil {
				qualityFallback = &copy
			}
			continue
		}
		if q.QualityStatus == model.QualityDegraded {
			s.breaker.Success(breakerKey)
			copy := *q
			copy.QualityReasons = append([]string(nil), q.QualityReasons...)
			if degradedFallback == nil {
				degradedFallback = &copy
			}
			continue
		}
		s.breaker.Success(breakerKey)
		if s.store != nil {
			if e := s.store.SaveQuote(ctx, q); e != nil {
				s.logger.Error("persist quote failed", "symbol", symbol, "source", q.Source, "error", e)
				appendReasonOnce(&q.QualityReasons, "persistence_write_failed")
				if q.QualityStatus == model.QualityValid {
					degradeQualityStatus(&q.QualityStatus)
				}
			}
		}
		if encoded, e := json.Marshal(q); e == nil {
			cacheTTL := s.quoteTTL
			if q.QualityStatus == model.QualityDegraded {
				cacheTTL = configuredDegradedCacheTTL(s.quoteTTL)
			}
			if e = s.cache.Set(ctx, key, encoded, cacheTTL); e != nil {
				s.logger.Warn("quote cache write failed", "error", e)
			}
		}
		return q, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if degradedFallback != nil {
		appendReasonOnce(&degradedFallback.QualityReasons, "quote_fallback_exhausted_without_valid_provider")
		if encoded, encodeErr := json.Marshal(degradedFallback); encodeErr == nil {
			ttl := configuredDegradedCacheTTL(s.quoteTTL)
			if cacheErr := s.cache.Set(ctx, key, encoded, ttl); cacheErr != nil {
				s.logger.Warn("degraded quote cache write failed", "error", cacheErr)
			}
		}
		return degradedFallback, false, nil
	}
	if qualityFallback != nil {
		appendReasonOnce(&qualityFallback.QualityReasons, "no_provider_returned_a_fresh_timestamped_quote")
		return qualityFallback, false, nil
	}
	if timeoutFailures == len(s.quoteProviders) && timeoutFailures > 0 {
		return nil, false, fmt.Errorf("all quote providers timed out: %w; details: %s", context.DeadlineExceeded, strings.Join(errs, " | "))
	}
	return nil, false, fmt.Errorf("all quote providers failed: %s", strings.Join(errs, " | "))
}

func (s *DataService) DailyBars(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis) ([]model.DailyBar, bool, []string, error) {
	bars, cacheHit, warnings, _, err := s.dailyBarsWithCoverageEvidence(ctx, rawSymbol, start, end, limit, basis)
	return bars, cacheHit, warnings, err
}

// DailyBarsWithCoverageEvidence 返回日线和同一次覆盖率评估使用的日历证据。
// v1 调用方继续使用 DailyBars，不改变既有返回契约。
func (s *DataService) DailyBarsWithCoverageEvidence(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis) ([]model.DailyBar, bool, []string, DailyBarCoverageEvidence, error) {
	return s.dailyBarsWithCoverageEvidence(ctx, rawSymbol, start, end, limit, basis)
}

func (s *DataService) dailyBarsWithCoverageEvidence(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis) ([]model.DailyBar, bool, []string, DailyBarCoverageEvidence, error) {
	coverageEvidence := DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, nil, coverageEvidence, err
	}
	if limit <= 0 {
		limit = s.defaultBars
	}
	if limit > s.maxBars {
		limit = s.maxBars
	}
	if start != "" {
		parsed, err := time.Parse("2006-01-02", start)
		if err != nil || parsed.Format("2006-01-02") != start {
			return nil, false, nil, coverageEvidence, fmt.Errorf("invalid start date %q", start)
		}
	}
	if end != "" {
		parsed, err := time.Parse("2006-01-02", end)
		if err != nil || parsed.Format("2006-01-02") != end {
			return nil, false, nil, coverageEvidence, fmt.Errorf("invalid end date %q", end)
		}
	} else {
		// Never ask a Provider for an unbounded future window and then trust its
		// response blindly. Some quote endpoints use a distant sentinel end date.
		// Canonicalizing the implicit end date also prevents cache entries from
		// silently crossing the exchange-local date boundary.
		end = s.nowUTC().In(marketLocation()).Format("2006-01-02")
	}
	today := s.nowUTC().In(marketLocation()).Format("2006-01-02")
	if end > today {
		return nil, false, nil, coverageEvidence, errors.New("end date must not be after today in Asia/Shanghai")
	}
	if start != "" && start > end {
		return nil, false, nil, coverageEvidence, errors.New("start date must not be after end date")
	}
	if basis != model.AdjustmentNone && basis != model.AdjustmentForward && basis != model.AdjustmentBackward {
		return nil, false, nil, coverageEvidence, fmt.Errorf("unsupported adjustment basis %q", basis)
	}
	key := fmt.Sprintf("md:v5:bars:%s:%s:%s:%s:%d", symbol, start, end, basis, limit)
	if data, ok, e := s.cache.Get(ctx, key); e == nil && ok {
		var v struct {
			Bars     []model.DailyBar `json:"bars"`
			Warnings []string         `json:"warnings"`
		}
		if json.Unmarshal(data, &v) == nil {
			candidates := make([]model.DailyBar, 0, len(v.Bars))
			contractMismatch := false
			cacheNow := s.nowUTC()
			cachedSource, cachedSourceVersion := "", ""
			for _, bar := range v.Bars {
				cachedSymbol, symbolErr := normalize.NormalizeSymbol(bar.Symbol)
				source := strings.TrimSpace(bar.Source)
				sourceVersion := strings.TrimSpace(bar.SourceVersion)
				if symbolErr != nil || cachedSymbol != symbol || source == "" || !hasIdentifiableSourceVersion(sourceVersion) ||
					bar.AdjustmentBasis != basis || bar.NormalizationVer != normalize.Version ||
					(bar.QualityStatus != model.QualityValid && bar.QualityStatus != model.QualityDegraded) ||
					!serviceTimestampIsSane(bar.FetchedAt, cacheNow) || !serviceTimestampIsSane(bar.NormalizedAt, cacheNow) {
					contractMismatch = true
					break
				}
				if cachedSource == "" {
					cachedSource, cachedSourceVersion = source, sourceVersion
				} else if source != cachedSource || sourceVersion != cachedSourceVersion {
					contractMismatch = true
					break
				}
				bar.Source, bar.SourceVersion = source, sourceVersion
				candidates = append(candidates, bar)
			}
			if !contractMismatch {
				validated, warnings := normalize.ValidateAndSortBars(symbol, candidates, start, end, limit)
				if len(validated) > 0 {
					cacheTTL := s.barsTTL
					if dailyBarsContainDegradedQuality(validated) {
						cacheTTL = configuredDegradedCacheTTL(cacheTTL)
					}
					cacheAgeOK := cacheTTL > 0
					for _, bar := range validated {
						if !cacheEntryWithinTTL(bar.FetchedAt, cacheTTL, cacheNow) {
							cacheAgeOK = false
							break
						}
					}
					adjustmentWarnings, adjustmentErr := applyDailyBarAdjustmentMetadataQualityAt(validated, basis, s.nowUTC())
					if !cacheAgeOK {
						contractMismatch = true
					} else if adjustmentErr != nil {
						contractMismatch = true
					} else if dailyBarsCacheNeedsPostCloseRefresh(validated, s.nowUTC()) {
						s.logger.Info("daily-bar cache has today's partial candle after close; refreshing provider", "symbol", symbol, "trade_date", validated[len(validated)-1].TradeDate)
					} else if coverageOK, coverageWarnings, cacheCoverageEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(validated)); coverageOK {
						applyDailyBarCoverageWarnings(validated, coverageWarnings)
						mergedWarnings := append(append([]string(nil), v.Warnings...), warnings...)
						mergedWarnings = append(mergedWarnings, coverageWarnings...)
						mergedWarnings = append(mergedWarnings, adjustmentWarnings...)
						// Redis 可能保留旧版本中已缓存、但尚未写入 MariaDB 的日线。
						// Quant 后续只读 PIT 历史版本，因此缓存命中也必须确保历史版本落库。
						if s.store != nil {
							if persistErr := s.store.UpsertBars(ctx, validated); persistErr != nil {
								return nil, false, nil, cacheCoverageEvidence, fmt.Errorf("persist cached daily bars: %w", persistErr)
							}
						}
						if basis != model.AdjustmentNone {
							s.persistUnadjustedCompanionForSeries(ctx, symbol, start, end, validated)
						}
						return validated, true, dedupeStrings(mergedWarnings), cacheCoverageEvidence, nil
					} else {
						s.logger.Warn("daily-bar cache coverage is insufficient; refreshing providers", "symbol", symbol, "requested", limit, "returned", len(validated))
					}
				}
			}
			s.logger.Warn("invalid daily-bar cache payload ignored", "symbol", symbol, "adjustment", basis, "contract_mismatch", contractMismatch)
		} else {
			s.logger.Warn("unparseable daily-bar cache payload ignored", "symbol", symbol)
		}
	} else if e != nil {
		s.logger.Warn("daily bars cache read failed", "error", e)
	}
	var errs []string
	timeoutFailures := 0
	var bestPartial []model.DailyBar
	var bestPartialWarnings []string
	var bestPartialCoverageEvidence DailyBarCoverageEvidence
	var bestDegraded []model.DailyBar
	var bestDegradedWarnings []string
	var bestDegradedCoverageEvidence DailyBarCoverageEvidence
	fetchID := newFetchIDAt(s.nowUTC())
	if len(s.barProviders) == 0 {
		return nil, false, nil, coverageEvidence, errors.New("no enabled daily-bar provider")
	}
	// 「先读库、只补缺失」：库内已有 coherent 序列时，只对缺失交易日区间走网络，
	// 库已完整覆盖时直接返回库数据，完全不查网络。增量路径失败时自动回退到全量路径。
	bars, hit, warnings, evidence, served, incrementalErr := s.tryIncrementalDailyBarsFromStore(ctx, symbol, start, end, limit, basis, coverageEvidence)
	if incrementalErr != nil {
		return nil, false, nil, coverageEvidence, incrementalErr
	}
	if served {
		if basis != model.AdjustmentNone {
			s.persistUnadjustedCompanionForSeries(ctx, symbol, start, end, bars)
		}
		return bars, hit, warnings, evidence, nil
	}
	// Provider 的日线接口要求显式起点（hithink/tickflow/pytdx 都会直接拒绝空值）。
	// 派生值只用于 Provider 调用：缓存 key、缓存过滤与覆盖率评估仍按调用方原始
	// 请求身份计算，避免同一请求因实现细节而改变缓存语义。
	providerStart := start
	if providerStart == "" {
		derived, deriveErr := dailyBarsWindowStart(end, limit)
		if deriveErr != nil {
			return nil, false, nil, coverageEvidence, deriveErr
		}
		providerStart = derived
	}
	for i, p := range s.barProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, nil, coverageEvidence, err
		}
		breakerKey := p.Name() + ":daily_bars"
		if !s.breaker.Allow(breakerKey) {
			errs = append(errs, p.Name()+": daily-bars circuit breaker open")
			continue
		}
		bars, e := retryBars(ctx, s.retries, func(callCtx context.Context) ([]model.DailyBar, error) {
			return p.FetchDailyBars(callCtx, symbol, providerStart, end, limit, basis)
		})
		if ctx.Err() != nil {
			s.breaker.Abandon(breakerKey)
			return nil, false, nil, coverageEvidence, ctx.Err()
		}
		if e != nil {
			if isUnsupportedDailyBarAdjustmentError(e) {
				// 能力/复权口径不支持不是 Provider 可用性故障；不增加熔断失败计数。
				// Abandon 同时释放半开探测，避免静态不支持结果卡住熔断器。
				s.breaker.Abandon(breakerKey)
				_, safeError := providerFailureSummary(e)
				s.logger.Debug("daily-bar provider does not support requested adjustment",
					"fetch_id", fetchID,
					"symbol", symbol,
					"provider", p.Name(),
					"adjustment", basis,
					"error", safeError,
				)
				errs = append(errs, p.Name()+": "+safeError)
				continue
			}
			recordProviderCallFailure(s.breaker, breakerKey, e)
			if errors.Is(e, context.DeadlineExceeded) {
				timeoutFailures++
			}
			safeError := s.logProviderFailure(fetchID, "daily_bars", symbol, p.Name(), e)
			errs = append(errs, p.Name()+": "+safeError)
			continue
		}
		receivedAt := s.nowUTC()
		if len(bars) == 0 {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": empty daily-bar response without error")
			continue
		}
		contractError := ""
		providerSourceVersion := ""
		for _, bar := range bars {
			providerSource := strings.TrimSpace(bar.Source)
			if providerSource != "" && providerSource != p.Name() {
				contractError = "provider returned a source identity different from Provider.Name() in daily bars"
				break
			}
			if strings.TrimSpace(bar.Symbol) != "" {
				providerSymbol, symbolErr := normalize.NormalizeSymbol(bar.Symbol)
				if symbolErr != nil || providerSymbol != symbol {
					contractError = "provider returned a different or invalid symbol in daily bars"
					break
				}
			}
			if bar.AdjustmentBasis != basis {
				contractError = "provider returned K-lines with an adjustment basis different from the requested basis"
				break
			}
			sourceVersion := strings.TrimSpace(bar.SourceVersion)
			if bar.NormalizationVer != "" && bar.NormalizationVer != normalize.Version {
				contractError = "provider returned daily bars with unsupported normalization_version"
				break
			}
			if !hasIdentifiableSourceVersion(sourceVersion) {
				contractError = "provider returned daily bars without source_version"
				break
			}
			if providerSourceVersion == "" {
				providerSourceVersion = sourceVersion
			} else if sourceVersion != providerSourceVersion {
				contractError = "provider returned daily bars with mixed source_version values"
				break
			}
		}
		if contractError != "" {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": "+contractError)
			continue // Never salvage only part of a provider response with a mixed contract.
		}
		accepted := make([]model.DailyBar, 0, len(bars))
		missingProviderSymbol := false
		for j := range bars {
			if strings.TrimSpace(bars[j].Symbol) == "" {
				missingProviderSymbol = true
				degradeQualityStatus(&bars[j].QualityStatus)
				appendReasonOnce(&bars[j].QualityReasons, "provider_symbol_missing_assumed_from_request")
			}
			bars[j].Symbol = symbol
			if strings.TrimSpace(bars[j].Source) == "" {
				degradeQualityStatus(&bars[j].QualityStatus)
				appendReasonOnce(&bars[j].QualityReasons, "provider_source_missing_assumed_from_provider_name")
			}
			bars[j].Source = p.Name()
			bars[j].SourceVersion = strings.TrimSpace(bars[j].SourceVersion)
			bars[j].RequestID = fetchID
			isPartial, partialReason := s.currentDailyBarPartialState(ctx, bars[j].TradeDate, s.nowUTC())
			if isPartial {
				bars[j].IsPartial = true
				degradeQualityStatus(&bars[j].QualityStatus)
				appendReasonOnce(&bars[j].QualityReasons, "current_daily_bar_may_be_incomplete")
				if partialReason != "" {
					appendReasonOnce(&bars[j].QualityReasons, partialReason)
				}
			}
			bars[j].FetchedAt = receivedAt
			if bars[j].NormalizationVer == "" {
				bars[j].NormalizationVer = normalize.Version
			}
			if bars[j].Amount == nil {
				degradeQualityStatus(&bars[j].QualityStatus)
				appendReasonOnce(&bars[j].QualityReasons, "amount_missing_from_provider")
			}
			if i > 0 {
				bars[j].FallbackFrom = s.barProviders[0].Name()
				bars[j].FallbackReason = strings.Join(errs, "; ")
			}
			accepted = append(accepted, bars[j])
		}
		bars = accepted
		if len(bars) == 0 {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": no bars matched the requested symbol and adjustment basis")
			continue
		}
		bars, warnings := normalize.ValidateAndSortBars(symbol, bars, start, end, limit)
		if len(bars) == 0 {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+" response failed bar validation")
			continue
		}
		adjustmentWarnings, adjustmentErr := applyDailyBarAdjustmentMetadataQualityAt(bars, basis, s.nowUTC())
		if adjustmentErr != nil {
			s.breaker.ContractFailure(breakerKey)
			errs = append(errs, p.Name()+": "+adjustmentErr.Error())
			continue
		}
		warnings = append(warnings, adjustmentWarnings...)
		normalizedAt := s.nowUTC()
		for index := range bars {
			bars[index].NormalizedAt = normalizedAt
		}
		// Surface material source/field limitations at the response level too;
		// callers should not need to inspect every candle to discover fallback.
		if i > 0 {
			warnings = append(warnings, "daily_bar_provider_fallback_used")
		}
		if missingProviderSymbol {
			warnings = append(warnings, "daily_bar_provider_symbol_missing_assumed_from_request")
		}
		for _, bar := range bars {
			if bar.Amount == nil {
				warnings = append(warnings, "daily_bar_amount_missing_from_selected_provider")
				break
			}
		}
		coverageOK, coverageWarnings, candidateCoverageEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(bars))
		warnings = append(warnings, coverageWarnings...)
		applyDailyBarCoverageWarnings(bars, coverageWarnings)
		warnings = dedupeStrings(warnings)
		if !coverageOK {
			s.breaker.QualityDegraded(breakerKey)
			warning := fmt.Sprintf("%s returned partial daily-bar coverage: requested %d bars, validated %d; tried fallback providers before using this degraded series", p.Name(), limit, len(bars))
			warnings = append(warnings, warning)
			for j := range bars {
				if bars[j].QualityStatus == model.QualityValid {
					degradeQualityStatus(&bars[j].QualityStatus)
				}
				appendReasonOnce(&bars[j].QualityReasons, "daily_bar_coverage_below_threshold")
			}
			if preferPartialBars(bars, bestPartial) {
				bestPartial = append([]model.DailyBar(nil), bars...)
				bestPartialWarnings = append([]string(nil), warnings...)
				bestPartialCoverageEvidence = candidateCoverageEvidence
			}
			errs = append(errs, warning)
			continue
		}
		// Data 的 65% 是最低可用门槛，不代表已满足调用方请求的完整窗口。
		// 对覆盖达标但仍缺少交易日样本的来源继续尝试后续 Provider，避免
		// 首个来源的短序列提前返回，导致 Quant 的完整窗口策略无法通过。
		requiredBars := candidateCoverageEvidence.ExpectedTradingDays
		if requiredBars <= 0 && start != "" {
			startDate, startErr := time.Parse("2006-01-02", start)
			endDate, endErr := time.Parse("2006-01-02", end)
			if startErr == nil && endErr == nil && !startDate.After(endDate) {
				requiredBars = estimatedWeekdays(startDate, endDate)
			}
		}
		if requiredBars <= 0 {
			requiredBars = limit
		}
		if limit > 0 && requiredBars > limit {
			requiredBars = limit
		}
		if len(bars) < requiredBars {
			s.breaker.QualityDegraded(breakerKey)
			warning := fmt.Sprintf("%s returned incomplete daily-bar window: requested %d bars, expected %d, validated %d; trying fallback providers", p.Name(), limit, requiredBars, len(bars))
			warnings = append(warnings, "daily_bar_provider_incomplete_window_retained_while_searching_for_complete_provider", warning)
			if preferPartialBars(bars, bestDegraded) {
				bestDegraded = append([]model.DailyBar(nil), bars...)
				bestDegradedWarnings = append([]string(nil), warnings...)
				bestDegradedCoverageEvidence = candidateCoverageEvidence
			}
			errs = append(errs, warning)
			continue
		}
		if dailyBarsContainDegradedQuality(bars) {
			s.breaker.QualityDegraded(breakerKey)
			warnings = append(warnings, "daily_bar_degraded_candidate_retained_while_searching_for_valid_provider")
			if preferPartialBars(bars, bestDegraded) {
				bestDegraded = append([]model.DailyBar(nil), bars...)
				bestDegradedWarnings = append([]string(nil), warnings...)
				bestDegradedCoverageEvidence = candidateCoverageEvidence
			}
			continue
		}
		s.breaker.Success(breakerKey)
		if s.store != nil {
			if e := s.store.UpsertBars(ctx, bars); e != nil {
				s.logger.Error("persist daily bars failed", "symbol", symbol, "source", p.Name(), "error", e)
				return nil, false, nil, candidateCoverageEvidence, fmt.Errorf("persist daily bars: %w", e)
			}
		}
		// 展示侧默认 forward，Quant 的 Close Series 契约冻结在 none 且只读 PIT。
		// 两个口径都必须落库，否则量化阶段永远读不到可用 revision。
		s.persistUnadjustedCompanion(ctx, p, symbol, providerStart, end, len(bars), bars[len(bars)-1].TradeDate)
		if encoded, e := json.Marshal(struct {
			Bars     []model.DailyBar `json:"bars"`
			Warnings []string         `json:"warnings"`
		}{bars, warnings}); e == nil {
			cacheTTL := s.barsTTL
			if dailyBarsContainDegradedQuality(bars) {
				cacheTTL = configuredDegradedCacheTTL(s.barsTTL)
			}
			if e = s.cache.Set(ctx, key, encoded, cacheTTL); e != nil {
				s.logger.Warn("daily bars cache write failed", "error", e)
			}
		}
		return bars, false, warnings, candidateCoverageEvidence, nil
	}
	if s.store != nil {
		cached, e := s.store.ListBars(ctx, symbol, start, end, basis, limit)
		if e == nil && len(cached) > 0 {
			coherent, coherentReason := coherentStoredSeries(cached, basis)
			if len(coherent) == 0 {
				errs = append(errs, "MariaDB fallback rejected: "+coherentReason)
				s.logger.Warn("MariaDB fallback rejected because stored bars are not a coherent series", "symbol", symbol, "adjustment", basis, "reason", coherentReason)
			} else {
				cached, storedWarnings, storedErr, contractMismatch := normalizeStoredDailyBarSeries(symbol, coherent, start, end, limit, basis)
				if storedErr != "" {
					if contractMismatch {
						s.logger.Error("MariaDB fallback rejected due to stored symbol/adjustment/normalization contract mismatch", "symbol", symbol, "adjustment", basis, "normalization_version", normalize.Version)
					} else {
						s.logger.Warn("MariaDB fallback rejected after stored-bar validation", "symbol", symbol, "adjustment", basis, "reason", storedErr)
					}
					errs = append(errs, "MariaDB fallback rejected: "+storedErr)
				} else if len(cached) > 0 {
					for i := range cached {
						cached[i].QualityStatus = model.QualityStale
						appendReasonOnce(&cached[i].QualityReasons, "provider_unavailable_served_from_mariadb")
					}
					// Use the database snapshot only when its coherent series covers
					// at least as recent a trade date and at least as much history as
					// the best provider partial. Never merge their price series.
					// MariaDB 数据始终作为 stale 历史兜底；已有覆盖达标的 degraded Provider 序列时，不允许 stale 结果越级。
					if len(bestDegraded) == 0 && (len(bestPartial) == 0 || preferStoredSeries(cached, bestPartial)) {
						fallbackWarnings := []string{"provider_unavailable_served_from_mariadb", "mariadb_bars_use_one_coherent_source_and_adjustment_reference"}
						fallbackWarnings = append(fallbackWarnings, storedWarnings...)
						_, _, fallbackCoverageEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(cached))
						if basis != model.AdjustmentNone {
							s.persistUnadjustedCompanionForSeries(ctx, symbol, start, end, cached)
						}
						return cached, false, dedupeStrings(fallbackWarnings), fallbackCoverageEvidence, nil
					}
				}
			}
		} else if e != nil && s.logger != nil {
			s.logger.Warn("MariaDB daily-bar fallback read failed", "symbol", symbol, "adjustment", basis, "error", e)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, nil, coverageEvidence, err
	}
	// 展示侧请求的复权 Provider 全部不可用时，仍独立尝试准备 Quant 所需的不复权 PIT 序列。
	// 不复用复权请求的成功结果或来源；候选集合包含只支持 none 的 Provider。
	if basis != model.AdjustmentNone && s.store != nil {
		latestTradeDate, calendarErr := s.latestTradingDayOnOrBefore(ctx, end)
		if calendarErr != nil {
			if s.logger != nil {
				s.logger.Warn("resolve latest trading day for unadjusted companion failed",
					"symbol", symbol, "end_date", end, "error", calendarErr)
			}
		} else {
			if s.logger != nil {
				s.logger.Info("preparing unadjusted daily-bar companion after adjusted series was unavailable",
					"symbol", symbol, "required_last_trade_date", latestTradeDate)
			}
			s.persistUnadjustedCompanion(ctx, nil, symbol, providerStart, end, limit, latestTradeDate)
		}
	}
	if len(bestDegraded) > 0 {
		return bestDegraded, false, dedupeStrings(bestDegradedWarnings), bestDegradedCoverageEvidence, nil
	}
	if len(bestPartial) > 0 {
		return bestPartial, false, dedupeStrings(bestPartialWarnings), bestPartialCoverageEvidence, nil
	}
	if timeoutFailures == len(s.barProviders) && timeoutFailures > 0 {
		return nil, false, nil, coverageEvidence, fmt.Errorf("all daily-bar providers timed out: %w; details: %s", context.DeadlineExceeded, strings.Join(errs, " | "))
	}
	if len(errs) == 0 {
		errs = append(errs, "no enabled provider")
	}
	return nil, false, nil, coverageEvidence, errors.New("all daily-bar providers failed: " + strings.Join(errs, " | "))
}

// mergeBundleQualityStatus 保留 Bundle 子数据中更严重、信息量更明确的质量状态。
// invalid > stale > unknown > degraded > valid；空状态按 unknown 处理。
func mergeBundleQualityStatus(current, next model.QualityStatus) model.QualityStatus {
	rank := func(status model.QualityStatus) int {
		switch status {
		case model.QualityInvalid:
			return 4
		case model.QualityStale:
			return 3
		case model.QualityUnknown, "":
			return 2
		case model.QualityDegraded:
			return 1
		case model.QualityValid:
			return 0
		default:
			return 2
		}
	}
	if rank(next) > rank(current) {
		if next == "" {
			return model.QualityUnknown
		}
		return next
	}
	if current == "" {
		return model.QualityUnknown
	}
	return current
}

// mergeBundleChildQuality 将子数据状态映射到聚合状态，并保留可检索的子数据状态提示。
func mergeBundleChildQuality(bundle *model.Bundle, component string, status model.QualityStatus) {
	if bundle == nil || status == model.QualityValid {
		return
	}
	if status == "" {
		status = model.QualityUnknown
	}
	bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, status)
	appendReasonOnce(&bundle.Warnings, component+"_quality_"+string(status))
}

func (s *DataService) Bundle(ctx context.Context, rawSymbol string, lookback int, asOf time.Time, asOfProvided bool, basis model.AdjustmentBasis) (*model.Bundle, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if asOfProvided && asOf.After(s.nowUTC()) {
		return nil, errors.New("as_of must not be in the future")
	}
	if lookback <= 0 {
		lookback = s.defaultBars
	}
	if lookback > s.maxBars {
		lookback = s.maxBars
	}
	end := ""
	excludeAsOfDate := false
	quoteAllowed := !asOfProvided
	if asOfProvided {
		localAsOf := asOf.In(marketLocation())
		end = localAsOf.Format("2006-01-02")
		// Do not subtract a calendar day here: the preceding date may be a
		// weekend or holiday. Fetch through the requested date, then remove that
		// date's full-session candle when the cutoff is before market close.
		excludeAsOfDate = localAsOf.Hour() < 15 || (localAsOf.Hour() == 15 && localAsOf.Minute() < 5)
		age := s.nowUTC().Sub(asOf)
		quoteAllowed = age >= 0 && age <= 2*time.Minute
	}
	outputLookback := lookback
	// 为计算 MA250，额外读取前置交易日作为预热窗口；最终响应仍遵守 lookback。
	requestLookback := lookback + 249
	if excludeAsOfDate && requestLookback < s.maxBars {
		requestLookback++ // keep the requested count after dropping the cutoff date
	}
	if requestLookback > s.maxBars {
		requestLookback = s.maxBars
	}
	bars, _, warnings, err := s.DailyBars(ctx, symbol, "", end, requestLookback, basis)
	if err != nil {
		return nil, err
	}
	if excludeAsOfDate {
		cutoffDate := asOf.In(marketLocation()).Format("2006-01-02")
		filtered := make([]model.DailyBar, 0, len(bars))
		for _, bar := range bars {
			if bar.TradeDate == cutoffDate {
				continue
			}
			filtered = append(filtered, bar)
		}
		bars = filtered
		warnings = append(warnings, "as_of_date_daily_bar_excluded_before_market_close")
	}
	bars = CalculateMovingAverages(bars)
	if len(bars) > outputLookback {
		bars = bars[len(bars)-outputLookback:]
	}
	bundle := &model.Bundle{Symbol: symbol, DailyBars: bars, Sources: map[string]string{}, Warnings: append([]string{}, warnings...), QualityStatus: model.QualityValid}
	if asOfProvided && basis != model.AdjustmentNone && s.nowUTC().Sub(asOf) > 5*time.Minute {
		bundle.Warnings = append(bundle.Warnings, "historical_adjusted_bars_may_use_current_corporate_action_factors; point_in_time_adjustment_not_verified")
		bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
	}
	if normalize.HasQualityDegradingBarWarnings(warnings) {
		bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
	}
	if len(bars) > 0 {
		sourceSet := map[string]struct{}{}
		for _, b := range bars {
			if b.Source != "" {
				sourceSet[b.Source] = struct{}{}
			}
			if b.QualityStatus != model.QualityValid {
				mergeBundleChildQuality(bundle, "daily_bars", b.QualityStatus)
			}
		}
		sources := make([]string, 0, len(sourceSet))
		for source := range sourceSet {
			sources = append(sources, source)
		}
		sort.Strings(sources)
		bundle.Sources["daily_bars"] = strings.Join(sources, ",")
		if len(sources) > 1 {
			bundle.Warnings = append(bundle.Warnings, "daily_bars_mixed_sources; inspect per-bar source metadata before source-sensitive analysis")
			bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
		}
	}
	if quoteAllowed {
		q, _, e := s.Quote(ctx, symbol)
		if e != nil {
			bundle.Warnings = append(bundle.Warnings, "realtime_quote_unavailable")
			bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
		} else if asOfProvided && (q.QuoteTime == nil || q.QuoteTime.After(asOf)) {
			// A near-live as_of request may fetch a quote newer than the exact
			// cutoff. Missing timestamps cannot prove point-in-time availability.
			bundle.Warnings = append(bundle.Warnings, "realtime_quote_excluded_after_or_unknown_as_of_timestamp")
			bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
		} else {
			bundle.Quote = q
			bundle.Name = q.Name
			bundle.Sources["realtime_quote"] = q.Source
			if len(bars) > 0 && bars[len(bars)-1].AdjustmentBasis != q.AdjustmentBasis {
				bundle.Warnings = append(bundle.Warnings, "quote_and_daily_bars_adjustment_basis_mismatch")
				bundle.Warnings = append(bundle.Warnings, "do_not_compare_realtime_unadjusted_price_directly_with_adjusted_history")
				bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
			}
			if q.QualityStatus != model.QualityValid {
				mergeBundleChildQuality(bundle, "realtime_quote", q.QualityStatus)
			}
		}
	} else {
		bundle.Warnings = append(bundle.Warnings, "realtime_quote_skipped_as_of_not_live; latest quote must not leak into historical analysis")
		bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
	}
	if len(bars) == 0 {
		bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
		bundle.Warnings = append(bundle.Warnings, "daily_bars_missing")
	} else {
		latest := bars[len(bars)-1]
		if latest.MA5 == nil || latest.MA20 == nil || latest.MA120 == nil || latest.MA250 == nil {
			bundle.QualityStatus = mergeBundleQualityStatus(bundle.QualityStatus, model.QualityDegraded)
			bundle.Warnings = append(bundle.Warnings, "moving_average_history_insufficient")
		}
	}
	bundle.SnapshotID = newFetchIDAt(s.nowUTC())
	bundle.FetchedAt = s.nowUTC()
	if asOfProvided {
		bundle.AnalysisReferenceTime = asOf.UTC()
	} else {
		bundle.AnalysisReferenceTime = bundle.FetchedAt
	}
	bundle.Warnings = dedupeStrings(bundle.Warnings)
	return bundle, nil
}

// dailyBarsContainDegradedQuality reports whether any row prevents the series from
// using the valid-quality fast path.
func dailyBarsContainDegradedQuality(bars []model.DailyBar) bool {
	for _, bar := range bars {
		if bar.QualityStatus != model.QualityValid {
			return true
		}
	}
	return false
}

// coverageSufficient keeps obviously truncated responses as fallback candidates.
// Explicit date ranges use weekdays as a conservative estimate because this
// service does not yet own an authoritative exchange calendar; the threshold is
// deliberately accounts for exchange holidays while treating visibly truncated
// ranges as fallback candidates. Exhausted fallback candidates are returned only
// as degraded data, never silently treated as complete.
// preferPartialBars keeps the largest validated partial series and, on ties,
// chooses the series with the newest trade date. Equal coverage and recency
// preserve provider priority by retaining the existing candidate.
func preferPartialBars(candidate, current []model.DailyBar) bool {
	if len(candidate) == 0 {
		return false
	}
	if len(current) == 0 || len(candidate) > len(current) {
		return true
	}
	if len(candidate) < len(current) {
		return false
	}
	return candidate[len(candidate)-1].TradeDate > current[len(current)-1].TradeDate
}

// DailyBarCoverageEvidence 记录 DailyBars 覆盖率评估实际使用的分母与日历版本。
type DailyBarCoverageEvidence struct {
	CalendarRef           string
	CalendarQualityStatus model.QualityStatus
	ExpectedTradingDays   int
	MinimumRequiredBars   int
	CoverageBasis         string
	CoverageSufficient    bool
	Warnings              []string
}

// dailyBarCoverageEvidenceAsOf 是 PIT 日线的正式覆盖率门禁，同时记录门禁使用的证据。
//
// 有明确起始日期时优先用 asOf 时点的交易所日历；没有起始日期或日历不可用时，
// 使用估算规则并明确写入 warning，避免把估算结果伪装成真实交易日历证据。
func (s *DataService) dailyBarCoverageEvidenceAsOf(ctx context.Context, start, end string, requested, returned int, asOf time.Time) (bool, []string, DailyBarCoverageEvidence) {
	evidence := DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown}
	if strings.TrimSpace(start) == "" {
		// 回看模式没有明确日历区间，coverageSufficient 使用请求根数的 80% 门槛（请求不足 20 根时另有处理）。
		evidence.CoverageBasis = "lookback_estimate"
		evidence.CoverageSufficient = coverageSufficient(start, end, requested, returned)
		evidence.Warnings = []string{"daily_bar_coverage_historical_calendar_snapshot_unavailable"}
		return evidence.CoverageSufficient, append([]string(nil), evidence.Warnings...), evidence
	}
	calendar, err := s.TradingCalendarAsOf(ctx, start, end, asOf)
	if err != nil || calendar == nil {
		// 历史日历查不到时不能假装有真实交易日数量，退回工作日估算并降级日历证据。
		evidence.CoverageBasis = "weekday_estimate"
		evidence.CalendarQualityStatus = model.QualityDegraded
		evidence.CoverageSufficient = coverageSufficient(start, end, requested, returned)
		// 历史日历缺失时只能使用估算覆盖率；必须明确标记缺少真实交易所日历证据。
		evidence.Warnings = []string{"daily_bar_coverage_historical_calendar_snapshot_unavailable"}
		return evidence.CoverageSufficient, append([]string(nil), evidence.Warnings...), evidence
	}
	evidence.CalendarRef = calendar.CalendarRef
	evidence.CalendarQualityStatus = calendar.QualityStatus
	evidence.CoverageBasis = "exchange_calendar"
	evidence.ExpectedTradingDays = calendar.TradingDays
	if calendar.TradingDays <= 0 {
		evidence.Warnings = []string{"daily_bar_coverage_calendar_has_no_trading_days"}
		return false, append([]string(nil), evidence.Warnings...), evidence
	}
	// 有真实交易日历时，按交易日数量计算最低根数；这是本次请求正式使用的门槛。
	evidence.MinimumRequiredBars = minimumDailyBarCoverage(calendar.TradingDays, requested)
	evidence.CoverageSufficient = returned >= evidence.MinimumRequiredBars
	if calendar.QualityStatus != model.QualityValid && !historicalCalendarTimestampOnlyDegradationIncludingToday(calendar) {
		evidence.Warnings = append(evidence.Warnings, "daily_bar_coverage_uses_degraded_trading_calendar")
	}
	if strings.TrimSpace(calendar.CalendarRef) == "" {
		evidence.CoverageBasis = "exchange_calendar_unreferenced"
		evidence.CalendarQualityStatus = model.QualityDegraded
	}
	exemptHistoricalCalendarTimestampOnlyGap(&evidence, calendar)
	evidence.Warnings = dedupeStrings(evidence.Warnings)
	return evidence.CoverageSufficient, append([]string(nil), evidence.Warnings...), evidence
}

// exemptHistoricalCalendarTimestampOnlyGap 在日历仅缺上游发布时间戳、且快照已有不可变内容引用时，
// 把覆盖证据里的日历质量视为可信：交易日日期是稳定事实（含今天——今天是否交易日早已排定，
// 不是当天临时决定），发布时间缺口不应阻塞同一评估日历引用的 Close Series 准入。
// 该缺口仍作为上下文 warning 显式保留，不伪造 Provider 时间戳，也不放宽日期覆盖校验；
// 无引用或存在其他降级原因时维持 degraded。未来日历（end_date 严格大于今天）仍不豁免。
func exemptHistoricalCalendarTimestampOnlyGap(evidence *DailyBarCoverageEvidence, calendar *model.TradingCalendarSnapshot) {
	if evidence == nil || calendar == nil {
		return
	}
	if evidence.CalendarQualityStatus == model.QualityValid {
		return
	}
	if strings.TrimSpace(calendar.CalendarRef) == "" {
		return
	}
	if !historicalCalendarTimestampOnlyDegradationIncludingToday(calendar) {
		return
	}
	evidence.CalendarQualityStatus = model.QualityValid
	evidence.Warnings = append(evidence.Warnings, "daily_bar_coverage_calendar_snapshot_time_unverified")
}

func (s *DataService) dailyBarCoverageEvidence(ctx context.Context, start, end string, requested, returned int) (bool, []string, DailyBarCoverageEvidence) {
	evidence := DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown}
	if strings.TrimSpace(start) == "" {
		evidence.CoverageBasis = "lookback_estimate"
		evidence.CoverageSufficient = coverageSufficient(start, end, requested, returned)
		return evidence.CoverageSufficient, nil, evidence
	}
	calendar, _, err := s.TradingCalendar(ctx, start, end)
	if err != nil || calendar == nil {
		evidence.CoverageBasis = "weekday_estimate"
		evidence.CalendarQualityStatus = model.QualityDegraded
		evidence.CoverageSufficient = coverageSufficient(start, end, requested, returned)
		evidence.Warnings = []string{"daily_bar_coverage_uses_weekday_estimate_calendar_unavailable"}
		return evidence.CoverageSufficient, append([]string(nil), evidence.Warnings...), evidence
	}
	evidence.CalendarRef = calendar.CalendarRef
	evidence.CalendarQualityStatus = calendar.QualityStatus
	evidence.CoverageBasis = "exchange_calendar"
	evidence.ExpectedTradingDays = calendar.TradingDays
	if calendar.TradingDays <= 0 {
		evidence.Warnings = []string{"daily_bar_coverage_calendar_has_no_trading_days"}
		return false, append([]string(nil), evidence.Warnings...), evidence
	}
	evidence.MinimumRequiredBars = minimumDailyBarCoverage(calendar.TradingDays, requested)
	evidence.CoverageSufficient = returned >= evidence.MinimumRequiredBars
	if calendar.QualityStatus != model.QualityValid && !historicalCalendarTimestampOnlyDegradationIncludingToday(calendar) {
		evidence.Warnings = append(evidence.Warnings, "daily_bar_coverage_uses_degraded_trading_calendar")
	}
	if strings.TrimSpace(calendar.CalendarRef) == "" {
		evidence.CoverageBasis = "exchange_calendar_unreferenced"
		evidence.CalendarQualityStatus = model.QualityDegraded
		evidence.Warnings = append(evidence.Warnings, "daily_bar_coverage_calendar_reference_unavailable")
	}
	exemptHistoricalCalendarTimestampOnlyGap(&evidence, calendar)
	evidence.Warnings = dedupeStrings(evidence.Warnings)
	return evidence.CoverageSufficient, append([]string(nil), evidence.Warnings...), evidence
}

// dailyBarCoverageSufficient 保留 v1 内部调用语义；v2 额外读取完整证据对象。
func (s *DataService) dailyBarCoverageSufficient(ctx context.Context, start, end string, requested, returned int) (bool, []string) {
	ok, warnings, _ := s.dailyBarCoverageEvidence(ctx, start, end, requested, returned)
	return ok, warnings
}

// dailyBarCoverageSufficientAsOf 保留既有 PIT 测试与内部调用入口。
func (s *DataService) dailyBarCoverageSufficientAsOf(ctx context.Context, start, end string, requested, returned int, asOf time.Time) (bool, []string) {
	ok, warnings, _ := s.dailyBarCoverageEvidenceAsOf(ctx, start, end, requested, returned, asOf)
	return ok, warnings
}

func applyDailyBarCoverageWarnings(bars []model.DailyBar, warnings []string) {
	for _, warning := range warnings {
		switch warning {
		case "daily_bar_coverage_uses_weekday_estimate_calendar_unavailable",
			"daily_bar_coverage_historical_calendar_snapshot_unavailable",
			"daily_bar_coverage_uses_degraded_trading_calendar":
			for index := range bars {
				degradeQualityStatus(&bars[index].QualityStatus)
				appendReasonOnce(&bars[index].QualityReasons, warning)
			}
		}
	}
}

func minimumDailyBarCoverage(expected, requested int) int {
	if requested > 0 && expected > requested {
		expected = requested
	}
	minimum := (expected*65 + 99) / 100
	if minimum < 1 && expected > 0 {
		minimum = 1
	}
	return minimum
}

func coverageSufficientForTradingDays(expected, requested, returned int) bool {
	if returned <= 0 || expected <= 0 {
		return false
	}
	return returned >= minimumDailyBarCoverage(expected, requested)
}

// coverageSufficient 是缺少可用交易所日历时的正式覆盖率估算规则。
//
// 回看请求（start 为空）要求至少 80% 的请求根数，且请求规模达到 20 根时最低不少于 20 根；
// 有明确日期区间时，用工作日估算预期交易日，并按 65% 计算底线，以容纳交易所节假日。
func coverageSufficient(start, end string, requested, returned int) bool {
	if returned <= 0 {
		return false
	}
	if strings.TrimSpace(start) == "" {
		if requested < 20 {
			return true
		}
		minimum := (requested*4 + 4) / 5 // require at least 80% for lookback requests
		if minimum < 20 {
			minimum = 20
		}
		return returned >= minimum
	}
	startDate, startErr := time.Parse("2006-01-02", start)
	endDate, endErr := time.Parse("2006-01-02", end)
	if startErr != nil || endErr != nil || startDate.After(endDate) {
		return false
	}
	expected := estimatedWeekdays(startDate, endDate)
	if requested > 0 && expected > requested {
		expected = requested
	}
	if expected == 0 {
		return returned > 0
	}
	// Weekdays overstate actual sessions because exchange holidays are not
	// represented here. Requiring 65% of weekdays is a pragmatic conservative
	// floor; a full exchange calendar should replace this estimate later.
	minimum := (expected*65 + 99) / 100
	if minimum < 1 {
		minimum = 1
	}
	return returned >= minimum
}

func estimatedWeekdays(start, end time.Time) int {
	// Requests are capped at 2,000 bars. Clip older ranges to 30 years because
	// dates farther in the past cannot reasonably increase the required coverage
	// threshold beyond that cap. This also avoids work proportional to an
	// attacker-controlled year-0001 start date.
	if start.Before(end.AddDate(-30, 0, 0)) {
		start = end.AddDate(-30, 0, 0)
	}
	count := 0
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			count++
		}
	}
	return count
}

func dailyBarsCacheNeedsPostCloseRefresh(bars []model.DailyBar, now time.Time) bool {
	if len(bars) == 0 {
		return false
	}
	loc := marketLocation()
	local := now.In(loc)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday || local.Hour()*60+local.Minute() < 15*60+5 {
		return false
	}
	today := local.Format("2006-01-02")
	for _, bar := range bars {
		if bar.TradeDate == today && bar.IsPartial {
			return true
		}
	}
	return false
}

// coherentStoredSeries refuses to splice providers together. Adjusted series
// additionally require a known common reference date; current Providers do not
// expose that value, so adjusted MariaDB fallbacks are deliberately unavailable
// until a source can verify the adjustment reference.
func preferStoredSeries(stored, providerPartial []model.DailyBar) bool {
	if len(stored) == 0 {
		return false
	}
	if len(providerPartial) == 0 {
		return true
	}
	storedNewest := stored[len(stored)-1].TradeDate
	partialNewest := providerPartial[len(providerPartial)-1].TradeDate
	if storedNewest != partialNewest {
		return storedNewest > partialNewest
	}
	return len(stored) >= len(providerPartial)
}

func normalizeStoredDailyBarSeries(symbol string, bars []model.DailyBar, start, end string, limit int, basis model.AdjustmentBasis) ([]model.DailyBar, []string, string, bool) {
	filtered := make([]model.DailyBar, 0, len(bars))
	for _, bar := range bars {
		cachedSymbol, symbolErr := normalize.NormalizeSymbol(bar.Symbol)
		if symbolErr != nil || cachedSymbol != symbol || bar.AdjustmentBasis != basis || bar.NormalizationVer != normalize.Version {
			return nil, nil, "symbol/adjustment/normalization contract mismatch", true
		}
		filtered = append(filtered, bar)
	}
	validated, warnings := normalize.ValidateAndSortBars(symbol, filtered, start, end, limit)
	if len(validated) == 0 {
		return nil, warnings, "stored daily bars contain no valid rows after normalization", false
	}
	return validated, dedupeStrings(warnings), "", false
}

// collapseDailyBarRevisions 按“证券 + 交易日 + 周期 + 复权口径 + 来源”处理同日重复版本。
//
// 内容完全相同的重复采集可以合并；业务字段冲突、又没有独立修订顺序证据时，
// 整个来源该交易日都标记为歧义并排除。本地采集、入库和观察时间只作审计，
// 不能用来猜测哪个价格版本在业务上更新。
func collapseDailyBarRevisions(bars []model.DailyBar) ([]model.DailyBar, map[string]int) {
	type revisionGroup struct {
		fingerprint string
		bar         model.DailyBar
		ambiguous   bool
	}
	groups := make(map[string]*revisionGroup, len(bars))
	order := make([]string, 0, len(bars))
	for _, candidate := range bars {
		key := strings.Join([]string{
			candidate.Symbol, candidate.TradeDate, candidate.Period,
			string(candidate.AdjustmentBasis), candidate.Source,
		}, "\x00")
		fingerprint := dailyBarBusinessFingerprint(candidate)
		group := groups[key]
		if group == nil {
			groups[key] = &revisionGroup{fingerprint: fingerprint, bar: candidate}
			order = append(order, key)
			continue
		}
		if group.fingerprint != fingerprint {
			// 不用抓取或入库先后推断业务修订先后；冲突版本没有独立版本证据时必须标记歧义。
			group.ambiguous = true
			continue
		}
		for _, reason := range candidate.QualityReasons {
			appendReasonOnce(&group.bar.QualityReasons, reason)
		}
		if candidate.QualityStatus == model.QualityInvalid || group.bar.QualityStatus == model.QualityInvalid {
			group.bar.QualityStatus = model.QualityInvalid
		} else if candidate.QualityStatus != model.QualityValid || group.bar.QualityStatus != model.QualityValid {
			group.bar.QualityStatus = model.QualityDegraded
		}
		// 相同业务内容的重复采集只合并质量与审计信息；最新 fetched_at 仅用于选择审计记录。
		if candidate.FetchedAt.After(group.bar.FetchedAt) {
			qualityStatus, qualityReasons := group.bar.QualityStatus, append([]string(nil), group.bar.QualityReasons...)
			group.bar = candidate
			group.bar.QualityStatus = qualityStatus
			group.bar.QualityReasons = qualityReasons
		}
	}
	out := make([]model.DailyBar, 0, len(groups))
	ambiguousBySource := make(map[string]int)
	for _, key := range order {
		group := groups[key]
		if group.ambiguous {
			ambiguousBySource[group.bar.Source]++
			continue
		}
		out = append(out, group.bar)
	}
	return out, ambiguousBySource
}

// dailyBarBusinessFingerprint 只对比会影响行情业务含义的字段。
//
// 抓取、标准化、入库时间以及请求/回退标识属于采集或审计信息，不代表业务修订先后；
// 质量状态和质量原因也不属于价格内容本身，因此从指纹中排除。ExactValues 单独序列化，
// 是为了避免精确数值信息被普通展示字段覆盖或遗漏。
func dailyBarBusinessFingerprint(bar model.DailyBar) string {
	exactValues := bar.ExactValues
	bar.ExactValues = nil
	bar.FetchedAt = time.Time{}
	bar.NormalizedAt = time.Time{}
	bar.SystemObservedAt = nil
	bar.RecordedAt = nil
	bar.AdjustmentFactorSystemObservedAt = nil
	bar.SourceVersion = ""
	bar.RequestID = ""
	bar.FallbackFrom = ""
	bar.FallbackReason = ""
	bar.QualityStatus = ""
	bar.QualityReasons = nil
	payload, err := json.Marshal(bar)
	if err != nil {
		return "invalid-business-payload:" + bar.Symbol + ":" + bar.TradeDate + ":" + bar.Source
	}
	exactPayload, err := json.Marshal(exactValues)
	if err != nil {
		return "invalid-exact-payload:" + bar.Symbol + ":" + bar.TradeDate + ":" + bar.Source
	}
	return string(payload) + "\x00" + string(exactPayload)
}

// dailyBarQualityRank 把质量状态转换成可比较的等级，供来源组质量排序使用。
//
// 等级只用于来源选择时的平局比较，不会把 degraded/unknown 数据提升为 valid，
// 也不会替代后续的质量校验和覆盖率判断。
func dailyBarQualityRank(status model.QualityStatus) int {
	switch status {
	case model.QualityValid:
		return 3
	case model.QualityDegraded:
		return 2
	case model.QualityUnknown:
		return 1
	default:
		return 0
	}
}

// minimumRequiredPITDailyBars 计算本次 PIT 日线请求在来源选择阶段使用的最低历史根数。
//
// 有明确 start 日期时，优先使用 asOf 时点可见的交易所日历；日历不可用时退回工作日估算。
// 没有 start 的回看请求，来源选择阶段暂按请求根数的 65% 判断。
// 注意：没有 start 时，后面的正式覆盖率门槛是 80%（requested >= 20 时），
// 所以这里的 65% 只是初步挑选来源组的门槛，不能当作最终覆盖率结论。
// 有 start 且日历不可用时，来源选择与正式覆盖率都使用工作日估算的 65% 门槛。
//
// 这个值只用于在多个来源组之间选择更合适的一组，不会放宽后续正式覆盖率检查。
func (s *DataService) minimumRequiredPITDailyBars(
	ctx context.Context, start, end string, requested int, asOf time.Time,
) int {
	if requested <= 0 {
		return 1
	}
	if strings.TrimSpace(start) == "" {
		return minimumDailyBarCoverage(requested, requested)
	}

	// 有历史交易日历时，使用同一 asOf 时点的真实交易日数量。
	calendar, err := s.TradingCalendarAsOf(ctx, start, end, asOf)
	if err == nil && calendar != nil && calendar.TradingDays > 0 {
		return minimumDailyBarCoverage(calendar.TradingDays, requested)
	}

	// 日历缺失时沿用覆盖率评估的工作日估算，避免来源选择和最终质量判断采用两套门槛。
	startDate, startErr := time.Parse("2006-01-02", start)
	endDate, endErr := time.Parse("2006-01-02", end)
	if startErr != nil || endErr != nil || startDate.After(endDate) {
		return 1
	}
	expected := estimatedWeekdays(startDate, endDate)
	if expected > requested {
		expected = requested
	}
	if expected <= 0 {
		return 1
	}
	return (expected*65 + 99) / 100
}

// storedDailyBarSeriesGroup 表示一组来源和行情口径完全一致的历史日线。
type storedDailyBarSeriesGroup struct {
	key          string           // 来源、版本、周期、复权口径和标准化版本拼成的稳定分组键。
	bars         []model.DailyBar // 这个来源组内的日线；不同组的数据绝不拼接。
	newest       string           // 组内最新交易日，用于比较来源的新旧程度。
	qualityScore int              // 组内质量等级之和；比较时会除以根数，得到平均质量。
}

// coherentStoredSeries 保留普通行情缓存/增量读取的既有排序规则：最新交易日优先，
// 最新日期相同时再比较历史根数、质量和稳定分组键。普通行情没有 PIT 请求的最低覆盖证据，
// 因此不能把 PIT 专属的“是否达到请求窗口”规则套用到普通行情。
func coherentStoredSeries(bars []model.DailyBar, basis model.AdjustmentBasis) ([]model.DailyBar, string) {
	return coherentStoredSeriesWithPriority(bars, basis, 1, false)
}

// coherentStoredSeriesWithMinimum 使用 PIT 请求的最低历史根数选择一组来源一致的日线。
func coherentStoredSeriesWithMinimum(bars []model.DailyBar, basis model.AdjustmentBasis, minimumRequiredBars int) ([]model.DailyBar, string) {
	return coherentStoredSeriesWithPriority(bars, basis, minimumRequiredBars, true)
}

// coherentStoredSeriesWithPriority 负责分组和选择；coverageAware 决定使用哪套排序规则。
// PIT 按请求覆盖门槛选择来源；普通行情继续使用最新交易日优先的既有规则。
func coherentStoredSeriesWithPriority(
	bars []model.DailyBar, basis model.AdjustmentBasis, minimumRequiredBars int, coverageAware bool,
) ([]model.DailyBar, string) {
	groups := map[string]*storedDailyBarSeriesGroup{}
	for _, bar := range bars {
		// 来源或来源版本不明确，就无法证明这些记录属于同一条历史序列，因此不参与分组。
		source := strings.TrimSpace(bar.Source)
		sourceVersion := strings.TrimSpace(bar.SourceVersion)
		if source == "" || !hasIdentifiableSourceVersion(sourceVersion) {
			continue
		}
		method := strings.TrimSpace(bar.AdjustmentMethod)
		refDate := strings.TrimSpace(bar.AdjustmentRefDate)
		if basis != model.AdjustmentNone {
			if method == "" {
				continue
			}
			// 前复权必须有明确的基准日；累计因子后复权没有单一参考日，允许为空。
			if refDate == "" {
				if basis == model.AdjustmentForward {
					continue
				}
			} else {
				parsedReference, parseErr := time.Parse("2006-01-02", refDate)
				if parseErr != nil || parsedReference.Format("2006-01-02") != refDate {
					continue
				}
				if (basis == model.AdjustmentForward && refDate < bar.TradeDate) ||
					(basis == model.AdjustmentBackward && refDate > bar.TradeDate) {
					continue
				}
			}
		}
		// 来源、来源版本、周期、复权方法/基准日和标准化版本全部一致，才属于同一条历史序列。
		// 不同 Provider 的日线不能拼在一起补数量，否则可能形成不存在的连续价格历史。
		key := source + "|" + sourceVersion + "|" + bar.Period + "|" + method + "|" + refDate + "|" + bar.NormalizationVer
		group := groups[key]
		if group == nil {
			group = &storedDailyBarSeriesGroup{key: key}
			groups[key] = group
		}
		group.bars = append(group.bars, bar)
		group.qualityScore += dailyBarQualityRank(bar.QualityStatus)
		if bar.TradeDate > group.newest {
			group.newest = bar.TradeDate
		}
	}

	// 最低根数至少为 1，避免零值让空历史组也被视为达标。
	if minimumRequiredBars < 1 {
		minimumRequiredBars = 1
	}
	var best *storedDailyBarSeriesGroup
	// map 遍历顺序不固定；每个候选组都通过明确规则比较，确保相同输入稳定选出同一组。
	for _, candidate := range groups {
		if best == nil {
			best = candidate
			continue
		}
		preferred := storedSeriesGroupPreferredByRecency(candidate, best)
		if coverageAware {
			preferred = storedSeriesGroupPreferred(candidate, best, minimumRequiredBars)
		}
		if preferred {
			best = candidate
		}
	}
	if best == nil {
		if basis != model.AdjustmentNone {
			return nil, "adjusted bars have no verified adjustment method/reference date; refusing to mix unknown historical adjustment snapshots"
		}
		return nil, "stored bars do not contain a source-coherent normalized series"
	}
	return best.bars, ""
}

// storedSeriesGroupPreferredByRecency 保留普通行情原有的来源选择顺序：最新交易日优先，
// 其次比较历史根数、质量总分和稳定分组键。这里只用于非 PIT 的缓存/增量读取。
func storedSeriesGroupPreferredByRecency(candidate, current *storedDailyBarSeriesGroup) bool {
	if candidate.newest != current.newest {
		return candidate.newest > current.newest
	}
	if len(candidate.bars) != len(current.bars) {
		return len(candidate.bars) > len(current.bars)
	}
	if candidate.qualityScore != current.qualityScore {
		return candidate.qualityScore > current.qualityScore
	}
	return candidate.key < current.key
}

// storedSeriesGroupPreferred 比较两个 PIT 来源组，决定哪个更适合作为本次请求的历史输入。
//
// 达到最低根数的来源组优先于未达标组；两个组都达标时，最新交易日优先；
// 两个组都未达标时，历史根数优先。质量比较使用平均等级，避免因为组内根数不同
// 而让“质量总分”天然偏向数据更多的来源。最后用稳定分组键打破完全相同的平局。
func storedSeriesGroupPreferred(candidate, current *storedDailyBarSeriesGroup, minimumRequiredBars int) bool {
	// 先比较是否达到本次请求的最低根数，避免“日期更新但历史太短”的来源胜出。
	candidateMeets := len(candidate.bars) >= minimumRequiredBars
	currentMeets := len(current.bars) >= minimumRequiredBars
	if candidateMeets != currentMeets {
		return candidateMeets
	}
	// 两组都未达标时，先选历史根数更多的一组，让正式覆盖率检查有更好的输入。
	if !candidateMeets && len(candidate.bars) != len(current.bars) {
		return len(candidate.bars) > len(current.bars)
	}
	// 两组都达标时，优先最新交易日，避免为了多几根陈旧数据牺牲时效性。
	if candidate.newest != current.newest {
		return candidate.newest > current.newest
	}

	// 比较平均质量等级：candidate.score / candidate.count 与 current.score / current.count。
	// 交叉相乘避免浮点数误差；两组都非空，因为它们只在加入至少一根日线后创建。
	candidateQuality := candidate.qualityScore * len(current.bars)
	currentQuality := current.qualityScore * len(candidate.bars)
	if candidateQuality != currentQuality {
		return candidateQuality > currentQuality
	}
	return candidate.key < current.key
}

// pitDailyBarsAbsenceDetail 只在失败路径使用：把"查不到可用日线"拆成可执行的三类，
// 避免所有情况都退化成同一句 stored bars do not contain a source-coherent series。
func (s *DataService) pitDailyBarsAbsenceDetail(
	ctx context.Context, symbol, start, end string, asOf time.Time,
	basis model.AdjustmentBasis, revisions, candidates int, coherenceErr string,
) string {
	var otherBases []string
	if revisions == 0 {
		otherBases = s.detectStoredDailyBarsBases(ctx, symbol, start, end, asOf, basis)
	}
	return pitDailyBarsAbsenceMessage(start, end, basis, revisions, candidates, coherenceErr, otherBases)
}

// pitDailyBarsAbsenceMessage 是纯拼接，便于单测固定三类措辞。
func pitDailyBarsAbsenceMessage(
	start, end string, basis model.AdjustmentBasis, revisions, candidates int,
	coherenceErr string, otherBases []string,
) string {
	switch {
	case revisions == 0:
		message := fmt.Sprintf("no daily-bar revision was stored for adjustment_basis=%s within %s .. %s at the requested as_of", basis, startOrOpen(start), end)
		if len(otherBases) > 0 {
			message += fmt.Sprintf("; stored revisions exist only for adjustment_basis=%s, which this request does not read",
				strings.Join(otherBases, ","))
		}
		return message
	case candidates == 0 && coherenceErr != "":
		return fmt.Sprintf("%d daily-bar revision(s) stored for adjustment_basis=%s but no eligible source business revision is available: %s",
			revisions, basis, coherenceErr)
	case candidates == 0:
		return fmt.Sprintf("%d daily-bar revision(s) stored for adjustment_basis=%s but none passed PIT business checks (symbol/source/source_version/normalization/revision ambiguity)",
			revisions, basis)
	default:
		if coherenceErr != "" {
			return fmt.Sprintf("%d revision(s), %d candidate(s): %s", revisions, candidates, coherenceErr)
		}
		return fmt.Sprintf("%d revision(s), %d candidate(s): no source-coherent series", revisions, candidates)
	}
}

func startOrOpen(start string) string {
	if strings.TrimSpace(start) == "" {
		return "unbounded start"
	}
	return start
}

// detectStoredDailyBarsBases 只做诊断：确认"该区间其实有数据，但复权口径不匹配"。
// 查询失败时静默返回空，绝不把诊断查询的错误混进主错误链。
func (s *DataService) detectStoredDailyBarsBases(
	ctx context.Context, symbol, start, end string, asOf time.Time, basis model.AdjustmentBasis,
) []string {
	candidates := []model.AdjustmentBasis{
		model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward,
	}
	var found []string
	for _, other := range candidates {
		if other == basis {
			continue
		}
		bars, err := s.store.ListBarsAsOf(ctx, symbol, start, end, other, asOf, 1)
		if err == nil && len(bars) > 0 {
			found = append(found, string(other))
		}
	}
	return found
}

// persistUnadjustedCompanionForSeries 在展示侧成功返回一组复权行情后，确保同一窗口的不复权 PIT 序列也已准备。
//
// 缓存命中和 MariaDB 增量命中同样属于成功的行情读取，不能因为跳过 Provider 主采集
// 就跳过 Quant 所需的不复权 revision 补采。
func (s *DataService) persistUnadjustedCompanionForSeries(
	ctx context.Context, symbol, start, end string, adjusted []model.DailyBar,
) {
	if len(adjusted) == 0 || adjusted[0].AdjustmentBasis == model.AdjustmentNone {
		return
	}
	providerStart := start
	if providerStart == "" {
		var err error
		providerStart, err = dailyBarsWindowStart(end, len(adjusted))
		if err != nil {
			s.logger.Warn("derive unadjusted companion window failed", "symbol", symbol, "error", err)
			return
		}
	}
	var primary provider.DailyBarProvider
	for _, candidate := range s.barProviders {
		if candidate != nil && candidate.Name() == adjusted[0].Source {
			primary = candidate
			break
		}
	}
	s.persistUnadjustedCompanion(ctx, primary, symbol, providerStart, end, len(adjusted), adjusted[len(adjusted)-1].TradeDate)
}

func dailyBarsHaveExactCloseEvidence(bars []model.DailyBar) bool {
	if len(bars) == 0 {
		return false
	}
	for _, bar := range bars {
		if bar.ExactValues == nil || strings.TrimSpace(bar.ExactValues.Close) == "" ||
			bar.ExactValues.CloseEvidence == nil {
			return false
		}
	}
	return true
}

// persistUnadjustedCompanion 独立补落不复权 revision；主复权 Provider 可为空，
// 以支持展示侧复权采集失败后仍从只支持 none 的 Provider 准备 Quant PIT 输入。
//
// 展示侧默认 forward，而 Quant 的 Close Series 契约冻结在 adjustment=none，
// 并且只读 PIT、从不触发抓取。若版本表里只有 forward，量化阶段会 fail-closed。
// 版本表主键含 adjustment_basis，两个口径并存不冲突，也不会互相覆盖。
//
// 只在不复权序列未覆盖本次复权序列的日期数量或最新交易日时补采。
// 候选必须覆盖相同数量且到达最新交易日，并提供精确 Close 证据；
// 不完整或无法验证的序列不落库。伴随采集失败只记日志，不改变主行情请求结果。
func (s *DataService) persistUnadjustedCompanion(
	ctx context.Context,
	p provider.DailyBarProvider,
	symbol, start, end string,
	limit int,
	latestAdjustedTradeDate string,
) {
	if s.store == nil || limit <= 0 || latestAdjustedTradeDate == "" {
		return
	}
	observedAt := s.nowUTC()
	stored, err := s.store.ListBarsAsOf(ctx, symbol, start, end, model.AdjustmentNone, observedAt, limit)
	if err != nil {
		s.logger.Warn("read stored unadjusted daily bars failed", "symbol", symbol, "error", err)
		return
	}
	storedComplete := len(stored) >= limit && len(stored) > 0 && stored[0].TradeDate >= latestAdjustedTradeDate
	if storedComplete {
		for _, bar := range stored {
			if bar.QualityStatus != model.QualityValid {
				storedComplete = false
				break
			}
		}
		if !dailyBarsHaveExactCloseEvidence(stored) {
			storedComplete = false
		}
	}
	if storedComplete {
		return
	}
	candidates := s.unadjustedCompanionCandidates(p)
	accepted, source, detail := s.selectUnadjustedCompanionSeries(
		ctx, candidates, symbol, start, end, limit, latestAdjustedTradeDate, observedAt)
	if accepted == nil {
		// 没有任何候选给出覆盖到最新交易日的不复权序列：不落库，并把缺口说清楚，
		// 否则运维只能看到"采集成功"和"Quant 缺数据"两段互相矛盾的日志。
		s.logger.Warn("unadjusted daily-bar companion series unavailable",
			"symbol", symbol, "required_last_trade_date", latestAdjustedTradeDate, "attempts", detail)
		return
	}
	if err := s.store.UpsertBars(ctx, accepted); err != nil {
		s.logger.Warn("persist unadjusted daily-bar companion failed",
			"symbol", symbol, "provider", source, "error", err)
		return
	}
	s.logger.Info("persisted unadjusted daily-bar companion series",
		"symbol", symbol, "provider", source, "bars", len(accepted),
		"first_trade_date", accepted[0].TradeDate, "last_trade_date", accepted[len(accepted)-1].TradeDate)
}

// selectUnadjustedCompanionSeries 按候选顺序抓取不复权序列，返回第一个真正覆盖到
// latestAdjustedTradeDate 的可用序列。
//
// 覆盖校验是硬要求：陈旧序列一旦落库，Quant 的 PIT 读依旧落在缺口里，下一轮
// 还会重复补采且永远补不上 —— 日志却显示"persisted successfully"，比直接失败
// 更难排查。全部候选都不合格时返回 nil 和第二参数的空值，由调用方决定不落库。
func (s *DataService) selectUnadjustedCompanionSeries(
	ctx context.Context,
	candidates []provider.DailyBarProvider,
	symbol, start, end string,
	limit int,
	latestAdjustedTradeDate string,
	observedAt time.Time,
) ([]model.DailyBar, string, string) {
	if latestAdjustedTradeDate == "" || len(candidates) == 0 {
		return nil, "", "no unadjusted daily-bar provider candidate"
	}
	failures := make([]string, 0, len(candidates))
	stale := make(map[string]string, len(candidates))
	for _, candidate := range candidates {
		if candidate == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, "", "unadjusted companion capture cancelled"
		}
		raw, fetchErr := retryBars(ctx, s.retries, func(callCtx context.Context) ([]model.DailyBar, error) {
			return candidate.FetchDailyBars(callCtx, symbol, start, end, limit, model.AdjustmentNone)
		})
		if fetchErr != nil {
			if isUnsupportedDailyBarAdjustmentError(fetchErr) {
				// 不支持不复权口径是 Provider 静态能力限制，不是故障，不值得每轮告警。
				s.logger.Debug("daily-bar provider cannot serve unadjusted companion series",
					"symbol", symbol, "provider", candidate.Name(), "error", fetchErr)
			}
			failures = append(failures, candidate.Name()+": "+fetchErr.Error())
			continue
		}
		accepted, normalizeErr := normalizeUnadjustedDailyBars(candidate.Name(), symbol, raw, start, end, limit, observedAt)
		if normalizeErr != nil {
			failures = append(failures, candidate.Name()+": "+normalizeErr.Error())
			continue
		}
		if coverage := accepted[len(accepted)-1].TradeDate; coverage < latestAdjustedTradeDate {
			stale[candidate.Name()] = coverage
			continue
		}
		if len(accepted) < limit {
			failures = append(failures, fmt.Sprintf("%s: returned %d unadjusted bars, need at least %d", candidate.Name(), len(accepted), limit))
			continue
		}
		if !dailyBarsHaveExactCloseEvidence(accepted) {
			failures = append(failures, candidate.Name()+": unadjusted series is missing exact Close value evidence")
			continue
		}
		return accepted, candidate.Name(), ""
	}
	details := append([]string(nil), failures...)
	for _, candidate := range candidates {
		if candidate == nil {
			continue
		}
		if coverage, ok := stale[candidate.Name()]; ok {
			details = append(details, fmt.Sprintf(
				"%s: last unadjusted trade date %s lags required %s", candidate.Name(), coverage, latestAdjustedTradeDate))
		}
	}
	return nil, "", strings.Join(details, "; ")
}

// unadjustedCompanionCandidates 返回补采不复权序列的 Provider 顺序。
//
// 主采集命中的 Provider 只证明"forward 可用"，不代表它也能给出够新的不复权
// 序列（例如分页式历史源的数据可能滞后），而只支持 none 的来源在 forward 采集
// 里根本不会被选中。补采是独立语义，不该被主采集的口径选择绑死：主 Provider
// 优先，其余依次兜底，第一个覆盖到最新交易日的即采用。
func (s *DataService) unadjustedCompanionCandidates(primary provider.DailyBarProvider) []provider.DailyBarProvider {
	out := make([]provider.DailyBarProvider, 0, len(s.barProviders)+1)
	if primary != nil {
		out = append(out, primary)
	}
	for _, candidate := range s.barProviders {
		if candidate == nil {
			continue
		}
		duplicated := false
		for _, existing := range out {
			if existing == candidate || existing.Name() == candidate.Name() {
				duplicated = true
				break
			}
		}
		if !duplicated {
			out = append(out, candidate)
		}
	}
	return out
}

// normalizeUnadjustedDailyBars 只接受「整批自洽且全部 valid」的不复权序列。
// 部分 valid 或混合来源版本一律整批丢弃：宁可让 Quant 明确报 PIT 不足，
// 也不要把降级序列写进 PIT，避免量化门禁误判为可用输入。
func normalizeUnadjustedDailyBars(
	providerName, symbol string,
	raw []model.DailyBar,
	start, end string,
	limit int,
	observedAt time.Time,
) ([]model.DailyBar, error) {
	if len(raw) == 0 {
		return nil, errors.New("provider returned no unadjusted daily bars")
	}
	sourceVersion := ""
	accepted := make([]model.DailyBar, 0, len(raw))
	for index := range raw {
		bar := raw[index]
		if source := strings.TrimSpace(bar.Source); source != "" && source != providerName {
			return nil, fmt.Errorf("bar %d reports source %q, want %q", index, source, providerName)
		}
		if bar.Symbol != "" {
			normalized, err := normalize.NormalizeSymbol(bar.Symbol)
			if err != nil || normalized != symbol {
				return nil, fmt.Errorf("bar %d reports symbol %q", index, bar.Symbol)
			}
		}
		if bar.AdjustmentBasis != model.AdjustmentNone {
			return nil, fmt.Errorf("bar %d reports adjustment_basis %q", index, bar.AdjustmentBasis)
		}
		version := strings.TrimSpace(bar.SourceVersion)
		if !hasIdentifiableSourceVersion(version) {
			return nil, fmt.Errorf("bar %d has no source_version", index)
		}
		if sourceVersion == "" {
			sourceVersion = version
		} else if version != sourceVersion {
			return nil, errors.New("bars mix source_version values")
		}
		if bar.NormalizationVer != "" && bar.NormalizationVer != normalize.Version {
			return nil, fmt.Errorf("bar %d has unsupported normalization_version %q", index, bar.NormalizationVer)
		}
		bar.Symbol = symbol
		bar.Source = providerName
		bar.SourceVersion = version
		bar.NormalizationVer = normalize.Version
		bar.FetchedAt = observedAt
		bar.NormalizedAt = observedAt
		bar.RequestID = newFetchID()
		accepted = append(accepted, bar)
	}
	validated, _ := normalize.ValidateAndSortBars(symbol, accepted, start, end, limit)
	if len(validated) == 0 {
		return nil, errors.New("unadjusted daily bars failed validation")
	}
	for _, bar := range validated {
		if bar.QualityStatus != model.QualityValid {
			return nil, fmt.Errorf("unadjusted bar %s quality %q is not valid", bar.TradeDate, bar.QualityStatus)
		}
	}
	return validated, nil
}

// incrementalDailyBarGap 计算「库内已有日线相对请求区间仍缺失的交易日」，
// 并返回可复用的库内 coherent 序列。这是「先读库、只补缺失」读取策略的核心：
// 库内已有的交易日不再打网络，只有缺失的交易日（以及今天尚未形成的新 K 线）
// 才需要向 Provider 增量补齐。
//
// 返回：
//   - stored：库内已校验通过的 coherent 序列（升序）。
//   - gapStart/gapEnd：缺失交易日的最小连续区间；无缺失时两者均为空。
//   - complete：true 表示库内已完整覆盖请求区间（无需任何网络查询）。
//   - ok：false 表示库内没有可复用的 coherent 序列，应回退到全量网络路径。
type dailyBarDateRange struct {
	start string
	end   string
}

func (s *DataService) incrementalDailyBarGap(ctx context.Context, symbol, start, end string, limit int, basis model.AdjustmentBasis) (stored []model.DailyBar, gaps []dailyBarDateRange, complete, ok bool) {
	if s == nil || s.store == nil || !s.store.Configured() {
		return nil, nil, false, false
	}
	raw, err := s.store.ListBars(ctx, symbol, start, end, basis, limit)
	if err != nil || len(raw) == 0 {
		return nil, nil, false, false
	}
	coherent, coherentReason := coherentStoredSeries(raw, basis)
	if len(coherent) == 0 {
		if s.logger != nil {
			s.logger.Warn("incremental daily-bar read rejected stored series", "symbol", symbol, "adjustment", basis, "reason", coherentReason)
		}
		return nil, nil, false, false
	}
	validated, _, storedErr, contractMismatch := normalizeStoredDailyBarSeries(symbol, coherent, start, end, limit, basis)
	if storedErr != "" || len(validated) == 0 {
		if s.logger != nil && contractMismatch {
			s.logger.Warn("incremental daily-bar read rejected stored contract mismatch", "symbol", symbol, "adjustment", basis, "normalization_version", normalize.Version)
		}
		return nil, nil, false, false
	}

	// 已有交易日集合（升序 validated 已是升序）。
	have := make(map[string]struct{}, len(validated))
	for _, bar := range validated {
		if bar.TradeDate != "" {
			have[bar.TradeDate] = struct{}{}
		}
	}

	// 用交易日历精确判定「应为交易日但库内缺失」的日期；日历不可用时退化为全量网络，
	// 避免把「日历缺失」误判成「库已完整」从而漏拉数据。
	if strings.TrimSpace(start) == "" {
		return nil, nil, false, false
	}
	calendar, _, calErr := s.TradingCalendar(ctx, start, end)
	if calErr != nil || calendar == nil {
		return nil, nil, false, false
	}
	// 将缺失交易日按已有交易日分段，避免把中间已有数据也包含在 Provider 请求中。
	gaps = missingTradingDateRanges(calendar.Items, have)
	if len(gaps) == 0 {
		return validated, nil, true, true
	}
	return validated, gaps, false, true
}

// missingTradingDates 从交易日历与「库内已有交易日」集合中，算出「应为交易日但缺失」的日期。
// calendar 按日期升序；have 是库内已有 trade_date 集合。返回的缺失日期保持日历升序。
func missingTradingDates(calendar []model.TradingCalendarDay, have map[string]struct{}) []string {
	missing := make([]string, 0)
	for _, item := range calendar {
		if !item.IsTradingDay {
			continue
		}
		if _, exists := have[item.Date]; !exists {
			missing = append(missing, item.Date)
		}
	}
	return missing
}

// missingTradingDateRanges 将连续缺失的交易日合并为最小请求窗口。
// 已有交易日会切断区间，非交易日不切断区间。
func missingTradingDateRanges(calendar []model.TradingCalendarDay, have map[string]struct{}) []dailyBarDateRange {
	var ranges []dailyBarDateRange
	var current *dailyBarDateRange
	for _, item := range calendar {
		if !item.IsTradingDay {
			continue
		}
		if _, exists := have[item.Date]; exists {
			if current != nil {
				ranges = append(ranges, *current)
				current = nil
			}
			continue
		}
		if current == nil {
			current = &dailyBarDateRange{start: item.Date, end: item.Date}
		} else {
			current.end = item.Date
		}
	}
	if current != nil {
		ranges = append(ranges, *current)
	}
	return ranges
}

// tryIncrementalDailyBarsFromStore 是「先读库、只补缺失」读取策略的入口。
// 返回 served=true 表示已完整处理本次读取（直接返回结果）；served=false 表示
// 库内没有可复用的 coherent 序列、增量补齐失败或校验不过，调用方应回退到全量 Provider 路径。
//
// 注意：该路径只在库内有 coherent 序列时启用；库为空、日历不可用、Provider 补齐失败
// 时都返回 served=false，让原有全量路径接管，保证行为向后兼容、不引入新的失败模式。
func (s *DataService) tryIncrementalDailyBarsFromStore(
	ctx context.Context, symbol, start, end string, limit int, basis model.AdjustmentBasis,
	coverageEvidence DailyBarCoverageEvidence,
) (bars []model.DailyBar, hit bool, warnings []string, evidence DailyBarCoverageEvidence, served bool, err error) {
	stored, gaps, complete, ok := s.incrementalDailyBarGap(ctx, symbol, start, end, limit, basis)
	if !ok {
		return nil, false, nil, coverageEvidence, false, nil
	}
	if complete {
		// 库已完整覆盖请求区间，完全不查网络。
		if s.logger != nil {
			s.logger.Info("daily-bar request served entirely from MariaDB incremental store", "symbol", symbol, "adjustment", basis, "bars", len(stored))
		}
		coverageOK, coverageWarnings, storeEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(stored))
		applyDailyBarCoverageWarnings(stored, coverageWarnings)
		if !coverageOK {
			// 库内日期已完整、但覆盖率仍不足（例如库内数据本身是 partial 落库），
			// 此时缺口区间为空，无法增量补齐；回退到全量路径重新拉取。
			if s.logger != nil {
				s.logger.Warn("daily-bar incremental store has complete dates but insufficient coverage; falling back to full provider fetch", "symbol", symbol, "adjustment", basis, "stored", len(stored))
			}
			return nil, false, nil, coverageEvidence, false, nil
		}
		warnings := dedupeStrings(append([]string{"daily_bars_served_from_mariadb_incremental"}, coverageWarnings...))
		return stored, false, warnings, storeEvidence, true, nil
	}
	if len(gaps) == 0 {
		return nil, false, nil, coverageEvidence, false, nil
	}
	return s.incrementalFetchAndMerge(ctx, symbol, start, end, gaps, limit, basis, stored, coverageEvidence)
}

// incrementalFetchAndMerge 逐个缺失区间调用 Provider，并合并已补齐的数据。
// 将补齐的缺口数据与库内已有数据合并后落库返回。任何一步失败都返回 served=false，
// 由调用方回退到原有全量 Provider 路径，不引入新的失败模式。
func (s *DataService) incrementalFetchAndMerge(
	ctx context.Context, symbol, start, end string, gaps []dailyBarDateRange, limit int,
	basis model.AdjustmentBasis, stored []model.DailyBar, coverageEvidence DailyBarCoverageEvidence,
) ([]model.DailyBar, bool, []string, DailyBarCoverageEvidence, bool, error) {
	merged := append([]model.DailyBar(nil), stored...)
	var allWarnings []string
	var finalEvidence = coverageEvidence
	for _, gap := range gaps {
		bars, _, warnings, evidence, served, err := s.incrementalFetchAndMergeGap(
			ctx, symbol, start, end, gap.start, gap.end, limit, basis, merged, finalEvidence,
		)
		if err != nil {
			return nil, false, nil, coverageEvidence, false, err
		}
		if !served {
			return nil, false, nil, coverageEvidence, false, fmt.Errorf(
				"incremental daily bars: failed to fill missing range [%s, %s]", gap.start, gap.end,
			)
		}
		merged, allWarnings, finalEvidence = bars, append(allWarnings, warnings...), evidence
	}

	// Provider 可能只返回缺口中的部分日期；重新读库确认所有交易日都已补齐，
	// 避免把部分结果误报为成功，也避免失败后重新请求整个区间。
	_, remainingGaps, complete, ok := s.incrementalDailyBarGap(ctx, symbol, start, end, limit, basis)
	if !ok {
		return nil, false, nil, coverageEvidence, false, errors.New("incremental daily bars: unable to verify persisted coverage")
	}
	if !complete {
		return nil, false, nil, coverageEvidence, false, fmt.Errorf(
			"incremental daily bars: missing trading dates remain after fetch: %+v", remainingGaps,
		)
	}
	coverageOK, coverageWarnings, verifiedEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(merged))
	if !coverageOK {
		return nil, false, nil, coverageEvidence, false, errors.New("incremental daily bars: persisted coverage is insufficient")
	}
	applyDailyBarCoverageWarnings(merged, coverageWarnings)
	allWarnings = append(allWarnings, coverageWarnings...)
	finalEvidence = verifiedEvidence
	return merged, false, dedupeStrings(allWarnings), finalEvidence, true, nil
}

func (s *DataService) incrementalFetchAndMergeGap(
	ctx context.Context, symbol, start, end, gapStart, gapEnd string, limit int,
	basis model.AdjustmentBasis, stored []model.DailyBar, coverageEvidence DailyBarCoverageEvidence,
) ([]model.DailyBar, bool, []string, DailyBarCoverageEvidence, bool, error) {
	var fetchErrors []string
	fetchID := newFetchIDAt(s.nowUTC())
	for i, p := range s.barProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, nil, coverageEvidence, false, err
		}
		breakerKey := p.Name() + ":daily_bars"
		if !s.breaker.Allow(breakerKey) {
			fetchErrors = append(fetchErrors, p.Name()+": daily-bars circuit breaker open")
			continue
		}
		fetched, e := retryBars(ctx, s.retries, func(callCtx context.Context) ([]model.DailyBar, error) {
			return p.FetchDailyBars(callCtx, symbol, gapStart, gapEnd, limit, basis)
		})
		if ctx.Err() != nil {
			s.breaker.Abandon(breakerKey)
			return nil, false, nil, coverageEvidence, false, ctx.Err()
		}
		if e != nil {
			if isUnsupportedDailyBarAdjustmentError(e) {
				s.breaker.Abandon(breakerKey)
				_, safeError := providerFailureSummary(e)
				fetchErrors = append(fetchErrors, p.Name()+": "+safeError)
				continue
			}
			recordProviderCallFailure(s.breaker, breakerKey, e)
			safeError := s.logProviderFailure(fetchID, "daily_bars", symbol, p.Name(), e)
			fetchErrors = append(fetchErrors, p.Name()+": "+safeError)
			continue
		}
		receivedAt := s.nowUTC()
		if len(fetched) == 0 {
			s.breaker.ContractFailure(breakerKey)
			fetchErrors = append(fetchErrors, p.Name()+": empty daily-bar response without error")
			continue
		}
		// 最小契约校验：来源、symbol、复权口径必须一致，否则不能与库内数据合并。
		contractOK := true
		for _, bar := range fetched {
			source := strings.TrimSpace(bar.Source)
			if source != "" && source != p.Name() {
				contractOK = false
				break
			}
			if strings.TrimSpace(bar.Symbol) != "" {
				ps, serr := normalize.NormalizeSymbol(bar.Symbol)
				if serr != nil || ps != symbol {
					contractOK = false
					break
				}
			}
			if bar.AdjustmentBasis != basis {
				contractOK = false
				break
			}
			if bar.NormalizationVer != "" && bar.NormalizationVer != normalize.Version {
				contractOK = false
				break
			}
			if !hasIdentifiableSourceVersion(strings.TrimSpace(bar.SourceVersion)) {
				contractOK = false
				break
			}
		}
		if !contractOK {
			s.breaker.ContractFailure(breakerKey)
			fetchErrors = append(fetchErrors, p.Name()+": incremental gap response failed contract validation")
			continue
		}
		for j := range fetched {
			if strings.TrimSpace(fetched[j].Symbol) == "" {
				degradeQualityStatus(&fetched[j].QualityStatus)
				appendReasonOnce(&fetched[j].QualityReasons, "provider_symbol_missing_assumed_from_request")
			}
			fetched[j].Symbol = symbol
			if strings.TrimSpace(fetched[j].Source) == "" {
				degradeQualityStatus(&fetched[j].QualityStatus)
				appendReasonOnce(&fetched[j].QualityReasons, "provider_source_missing_assumed_from_provider_name")
			}
			fetched[j].Source = p.Name()
			fetched[j].SourceVersion = strings.TrimSpace(fetched[j].SourceVersion)
			fetched[j].RequestID = fetchID
			fetched[j].FetchedAt = receivedAt
			if fetched[j].NormalizationVer == "" {
				fetched[j].NormalizationVer = normalize.Version
			}
			if fetched[j].Amount == nil {
				degradeQualityStatus(&fetched[j].QualityStatus)
				appendReasonOnce(&fetched[j].QualityReasons, "amount_missing_from_provider")
			}
			if i > 0 {
				fetched[j].FallbackFrom = s.barProviders[0].Name()
				fetched[j].FallbackReason = strings.Join(fetchErrors, "; ")
			}
		}
		// 合并库内已有 + 本次补齐，再整体校验排序去重。
		merged := append(append([]model.DailyBar(nil), stored...), fetched...)
		merged, mergedWarnings := normalize.ValidateAndSortBars(symbol, merged, start, end, limit)
		if len(merged) == 0 {
			s.breaker.ContractFailure(breakerKey)
			fetchErrors = append(fetchErrors, p.Name()+": merged incremental series failed validation")
			continue
		}
		adjustmentWarnings, adjustmentErr := applyDailyBarAdjustmentMetadataQualityAt(merged, basis, s.nowUTC())
		if adjustmentErr != nil {
			s.breaker.ContractFailure(breakerKey)
			fetchErrors = append(fetchErrors, p.Name()+": "+adjustmentErr.Error())
			continue
		}
		mergedWarnings = append(mergedWarnings, adjustmentWarnings...)
		// 落库补齐的缺口数据（stored 已在库中，只需写 fetched）。
		if s.store == nil {
			return nil, false, nil, coverageEvidence, false, errors.New("persist incremental daily bars: store is unavailable")
		}
		if werr := s.store.UpsertBars(ctx, fetched); werr != nil {
			if s.logger != nil {
				s.logger.Error("persist incremental daily bars failed", "symbol", symbol, "source", p.Name(), "error", werr)
			}
			return nil, false, nil, coverageEvidence, false, fmt.Errorf("persist incremental daily bars: %w", werr)
		}
		_, coverageWarnings, mergedEvidence := s.dailyBarCoverageEvidence(ctx, start, end, limit, len(merged))
		mergedWarnings = append(mergedWarnings, coverageWarnings...)
		applyDailyBarCoverageWarnings(merged, coverageWarnings)
		mergedWarnings = dedupeStrings(append(mergedWarnings, "daily_bars_served_from_mariadb_incremental"))
		s.breaker.Success(breakerKey)
		return merged, false, dedupeStrings(mergedWarnings), mergedEvidence, true, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, nil, coverageEvidence, false, err
	}
	// 增量补齐未成功（无 Provider 返回可用缺口数据），回退到全量路径，
	// 由原有逻辑决定最终结果，不引入新的失败模式。
	return nil, false, nil, coverageEvidence, false, nil
}

// dailyBarsWindowStart 把"只给了 limit 没给起点"的请求归一化为显式起点。
//
// 窗口取 3 倍自然日再加 10 天缓冲：一年约 250 个交易日，自然日与交易日之比
// 约 1.45，3 倍足以覆盖周末、长假与个别停牌，保证 provider 返回后再按 limit
// 截断时不会少于请求根数。
func dailyBarsWindowStart(end string, limit int) (string, error) {
	parsedEnd, err := time.Parse("2006-01-02", end)
	if err != nil || parsedEnd.Format("2006-01-02") != end {
		return "", fmt.Errorf("invalid end date %q", end)
	}
	windowDays := limit*3 + 10
	if windowDays < 30 {
		windowDays = 30
	}
	if windowDays > 365*50 {
		windowDays = 365 * 50
	}
	return parsedEnd.AddDate(0, 0, -windowDays).Format("2006-01-02"), nil
}

func newFetchID() string {
	return platformtime.SystemClock{}.Now().Format("20060102T150405.000000000Z")
}

func newFetchIDAt(now time.Time) string { return now.UTC().Format("20060102T150405.000000000Z") }

// serviceTimestampIsSane rejects missing/future service timestamps in persisted payloads.
func serviceTimestampIsSane(value, now time.Time) bool {
	return !value.IsZero() && !value.After(now.Add(5*time.Minute))
}

func quoteCacheEligible(q *model.Quote) bool {
	if q == nil || q.QualityStatus == model.QualityStale || q.QualityStatus == model.QualityInvalid || q.QualityStatus == model.QualityUnknown {
		return false
	}
	if q.QuoteTime == nil {
		return false
	}
	for _, reason := range q.QualityReasons {
		switch reason {
		case "provider_timestamp_missing", "quote_older_than_180_seconds_during_trading_clock", "quote_older_than_24_hours_outside_trading_clock", "provider_timestamp_more_than_60_seconds_in_future", "volume_unit_assumed_without_turnover_crosscheck", "volume_unit_unverified":
			return false
		}
	}
	return true
}

func applyQuoteFreshness(q *model.Quote, now time.Time) {
	if q == nil {
		return
	}
	if q.QuoteTime == nil {
		if q.QualityStatus == model.QualityValid || q.QualityStatus == "" {
			degradeQualityStatus(&q.QualityStatus)
		}
		appendReasonOnce(&q.QualityReasons, "provider_timestamp_missing")
		return
	}
	age := now.Sub(*q.QuoteTime)
	// Clock skew is suspicious regardless of whether the market is open.
	if age < -60*time.Second {
		if q.QualityStatus != model.QualityStale {
			degradeQualityStatus(&q.QualityStatus)
		}
		appendReasonOnce(&q.QualityReasons, "provider_timestamp_more_than_60_seconds_in_future")
		return
	}
	if isTradingClock(now) {
		if age > 180*time.Second {
			q.QualityStatus = model.QualityStale
			appendReasonOnce(&q.QualityReasons, "quote_older_than_180_seconds_during_trading_clock")
		}
		return
	}
	// Off-session quotes may legitimately stop updating. A full-day-old quote is
	// nevertheless not a current snapshot and must not retain a valid status.
	if age > 24*time.Hour {
		q.QualityStatus = model.QualityStale
		appendReasonOnce(&q.QualityReasons, "quote_older_than_24_hours_outside_trading_clock")
	}
}

// providerFailureURLQuery redacts query parameters from URLs embedded in HTTP client errors.
// Provider URLs often include public tokens or request-specific fields; logs only need the endpoint and failure type.
var providerFailureURLQuery = regexp.MustCompile(`(?i)(https?://[^\s"?]+)\?[^\s"']*`)

// recordProviderCallFailure keeps known data/client errors out of the availability circuit.
func recordProviderCallFailure(b *circuitBreaker, key string, err error) {
	kind, _ := providerFailureSummary(err)
	switch kind {
	case "data_contract", "empty_or_unparseable_response":
		b.ContractFailure(key)
	case "http_status":
		status := providerHTTPStatusCode(err)
		if status >= 400 && status < 500 {
			b.RequestFailure(key)
		} else {
			b.Failure(key)
		}
	case "canceled":
		b.Abandon(key)
	default:
		b.Failure(key)
	}
}

func providerHTTPStatusCode(err error) int {
	if err == nil {
		return 0
	}
	lower := strings.ToLower(err.Error())
	marker := "http status"
	index := strings.Index(lower, marker)
	if index < 0 {
		return 0
	}
	rest := strings.TrimSpace(strings.TrimLeft(lower[index+len(marker):], " :=#"))
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0
	}
	status, _ := strconv.Atoi(strings.Trim(fields[0], ":,;"))
	return status
}

func providerFailureSummary(err error) (kind, message string) {
	if err == nil {
		return "unknown", "provider returned an unspecified error"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.Is(err, context.Canceled):
		kind = "canceled"
	default:
		lower := strings.ToLower(err.Error())
		switch {
		case strings.Contains(lower, "network is unreachable"),
			strings.Contains(lower, "no route to host"),
			strings.Contains(lower, "connection refused"),
			strings.Contains(lower, "dial tcp"):
			kind = "network_connect"
		case strings.Contains(lower, "eof"):
			kind = "connection_closed"
		case strings.Contains(lower, "http status"):
			kind = "http_status"
		case strings.Contains(lower, "empty"),
			strings.Contains(lower, "no parsable"),
			strings.Contains(lower, "empty daily-bar response"):
			kind = "empty_or_unparseable_response"
		case strings.Contains(lower, "validation"),
			strings.Contains(lower, "source_version"),
			strings.Contains(lower, "symbol mismatch"),
			strings.Contains(lower, "contract"),
			strings.Contains(lower, "inconsistent"),
			strings.Contains(lower, "ohlc invariant"),
			strings.Contains(lower, "volume unit cannot be confirmed"):
			kind = "data_contract"
		default:
			kind = "provider_error"
		}
	}
	message = providerFailureURLQuery.ReplaceAllString(err.Error(), `$1?[query redacted]`)
	const maxMessageLength = 500
	if len(message) > maxMessageLength {
		message = message[:maxMessageLength] + "…"
	}
	return kind, message
}

func (s *DataService) logProviderFailure(fetchID, capability, symbol, providerName string, err error) string {
	kind, message := providerFailureSummary(err)
	s.logger.Warn("market data provider failed",
		"fetch_id", fetchID,
		"capability", capability,
		"symbol", symbol,
		"provider", providerName,
		"error_kind", kind,
		"error", message,
	)
	return message
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func appendReasonOnce(reasons *[]string, reason string) {
	for _, existing := range *reasons {
		if existing == reason {
			return
		}
	}
	*reasons = append(*reasons, reason)
}

func isTradingClock(t time.Time) bool {
	t = t.In(marketLocation())
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	return (m >= 9*60+30 && m <= 11*60+30) || (m >= 13*60 && m <= 15*60)
}

func (s *DataService) currentDailyBarPartialState(ctx context.Context, tradeDate string, now time.Time) (bool, string) {
	if !isDailyBarIncompleteAt(tradeDate, now) {
		return false, ""
	}
	date := now.In(marketLocation()).Format("2006-01-02")
	calendar, _, err := s.TradingCalendar(ctx, date, date)
	if err != nil || calendar == nil || calendar.QualityStatus != model.QualityValid || len(calendar.Items) != 1 {
		return true, "partial_bar_detection_uses_weekday_fallback_calendar_unavailable"
	}
	return isDailyBarIncompleteAtOnTradingDay(tradeDate, now, calendar.Items[0].IsTradingDay), ""
}

func isDailyBarIncompleteAtOnTradingDay(tradeDate string, now time.Time, isTradingDay bool) bool {
	return isTradingDay && isDailyBarIncompleteAt(tradeDate, now)
}

func isDailyBarIncompleteAt(tradeDate string, cutoff time.Time) bool {
	loc := marketLocation()
	local := cutoff.In(loc)
	if tradeDate != local.Format("2006-01-02") || local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return false
	}
	// A daily candle remains incomplete throughout the lunch break and the
	// post-close publication window. Testing only active trading hours would
	// incorrectly mark the morning-only candle as complete at 11:45.
	minutes := local.Hour()*60 + local.Minute()
	return minutes < 15*60+5
}

// marketLocation 返回 MarketData 统一缓存的 A 股业务时区。
func marketLocation() *time.Location {
	return markettime.Location()
}
func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

var (
	ErrDailyBarsAsOfUnavailable = errors.New("daily-bar point-in-time storage is not enabled")
	// ErrDailyBarsAsOfNotFound 是输入缺口哨兵，权威定义在 app 包：
	// Application 层要用同一个哨兵把"缺 PIT 日线"分类成输入不可用，
	// 又不能反向依赖 Service 实现包。此处保留别名以兼容既有 errors.Is 调用方。
	ErrDailyBarsAsOfNotFound = app.ErrDailyBarsPITNotFound
	ErrPITStorageFailure     = errors.New("point-in-time revision storage query failed")
)

func wrapPITStorageFailure(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return errors.Join(ErrPITStorageFailure, err)
}

// DailyBarsAsOf reconstructs a single source-coherent bar series from locally recorded revisions.
// It never calls a live Provider and never substitutes the current-value table.
func (s *DataService) DailyBarsAsOf(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis, asOf time.Time) ([]model.DailyBar, []string, error) {
	bars, warnings, _, err := s.dailyBarsAsOfWithCoverageEvidence(ctx, rawSymbol, start, end, limit, basis, asOf, nil)
	return bars, warnings, err
}

// DailyBarsAsOfWithCoverageEvidence 返回 PIT 日线及同一历史日历版本的覆盖率证据。
func (s *DataService) DailyBarsAsOfWithCoverageEvidence(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis, asOf time.Time) ([]model.DailyBar, []string, DailyBarCoverageEvidence, error) {
	return s.dailyBarsAsOfWithCoverageEvidence(ctx, rawSymbol, start, end, limit, basis, asOf, nil)
}

// DailyBarsAsOfWithCoverageEvidenceFromSources reconstructs PIT bars only from the
// explicit, canonical provider allowlist captured by the calling ResourcePolicy.
func (s *DataService) DailyBarsAsOfWithCoverageEvidenceFromSources(
	ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis,
	asOf time.Time, allowedSources []string,
) ([]model.DailyBar, []string, DailyBarCoverageEvidence, error) {
	if !validDailyBarSourceAllowlist(allowedSources) {
		return nil, nil, DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown},
			errors.New("provider-constrained PIT daily bars require a canonical source allowlist")
	}
	if s == nil {
		return nil, nil, DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown},
			ErrDailyBarsAsOfUnavailable
	}
	available := make(map[string]struct{}, len(s.barProviders))
	for _, provider := range s.barProviders {
		if provider != nil {
			available[provider.Name()] = struct{}{}
		}
	}
	for _, source := range allowedSources {
		if _, exists := available[source]; !exists {
			return nil, nil, DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown},
				fmt.Errorf("requested daily-bar source %q is not an active Data Provider", source)
		}
	}
	return s.dailyBarsAsOfWithCoverageEvidence(ctx, rawSymbol, start, end, limit, basis, asOf, append([]string(nil), allowedSources...))
}

func validDailyBarSourceAllowlist(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for index, value := range values {
		if value == "" || strings.TrimSpace(value) != value {
			return false
		}
		for _, char := range value {
			if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '-' && char != '_' {
				return false
			}
		}
		if index > 0 && values[index-1] >= value {
			return false
		}
	}
	return true
}

func (s *DataService) dailyBarsAsOfWithCoverageEvidence(ctx context.Context, rawSymbol, start, end string, limit int, basis model.AdjustmentBasis, asOf time.Time, allowedSources []string) ([]model.DailyBar, []string, DailyBarCoverageEvidence, error) {
	coverageEvidence := DailyBarCoverageEvidence{CoverageBasis: "not_evaluated", CalendarQualityStatus: model.QualityUnknown}
	if s == nil {
		return nil, nil, coverageEvidence, ErrDailyBarsAsOfUnavailable
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, nil, coverageEvidence, err
	}
	if asOf.IsZero() {
		return nil, nil, coverageEvidence, errors.New("daily-bar as_of timestamp is required")
	}
	if limit <= 0 {
		limit = s.defaultBars
	}
	if limit > s.maxBars {
		limit = s.maxBars
	}
	// 先校验请求边界，确保后续 Repository 查询、交易日历和覆盖率计算使用同一日期范围。
	if start != "" {
		parsed, parseErr := time.Parse("2006-01-02", start)
		if parseErr != nil || parsed.Format("2006-01-02") != start {
			return nil, nil, coverageEvidence, fmt.Errorf("invalid start date %q", start)
		}
	}
	asOfDate := asOf.In(marketLocation()).Format("2006-01-02")
	if end == "" {
		end = asOfDate
	}
	parsedEnd, err := time.Parse("2006-01-02", end)
	if err != nil || parsedEnd.Format("2006-01-02") != end {
		return nil, nil, coverageEvidence, fmt.Errorf("invalid end date %q", end)
	}
	// 用户请求的日期窗口可以宽于历史研究截止日期；真正读取时将窗口末端截到截止日。
	// 这样既不会读入未来交易日，也不会因为请求窗口写得较宽而拒绝整次研究。
	if end > asOfDate {
		end = asOfDate
	}
	if start != "" && start > end {
		return nil, nil, coverageEvidence, errors.New("start date must not be after end date")
	}
	if basis != model.AdjustmentNone && basis != model.AdjustmentForward && basis != model.AdjustmentBackward {
		return nil, nil, coverageEvidence, fmt.Errorf("unsupported adjustment basis %q", basis)
	}
	if s == nil || s.store == nil {
		return nil, nil, coverageEvidence, ErrDailyBarsAsOfUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, coverageEvidence, err
	}
	// 复权历史由不复权原始日线和 PIT 复权因子重建，因此 Repository 先读取不复权记录。
	// 请求的复权口径仍保留在后续重建步骤中，不能把不同复权结果混成一条序列。
	storageBasis := basis
	if basis != model.AdjustmentNone {
		storageBasis = model.AdjustmentNone
	}
	var revisions []model.DailyBar
	// 如果调用方限定了 Provider，只读取白名单来源；否则读取当前可用的全部来源。
	// asOf 交给 Repository 做 PIT 版本查询，start/end/basis/limit 则限定业务数据范围。
	if len(allowedSources) > 0 {
		revisions, err = s.store.ListBarsAsOfFromSources(ctx, symbol, start, end, storageBasis, asOf, limit, allowedSources)
	} else {
		revisions, err = s.store.ListBarsAsOf(ctx, symbol, start, end, storageBasis, asOf, limit)
	}
	if err != nil {
		return nil, nil, coverageEvidence, wrapPITStorageFailure(err)
	}
	storedRevisionCount := len(revisions)
	var warnings []string
	var ambiguityDetail string
	eligibleRevisions := make([]model.DailyBar, 0, len(revisions))
	partialRevisionCount := 0
	for _, bar := range revisions {
		// 先剔除不属于本次证券、日线周期、复权口径或当前标准化版本的记录。
		// SourceVersion 不可识别时也不能证明来源序列身份，不能拿来参与来源比较。
		candidateSymbol, symbolErr := normalize.NormalizeSymbol(bar.Symbol)
		// 这里只重建日线；其他周期不能参与来源覆盖度比较，否则会干扰最终的 Provider 选择。
		if symbolErr != nil || candidateSymbol != symbol || bar.Period != "1d" || bar.AdjustmentBasis != storageBasis ||
			bar.NormalizationVer != normalize.Version || !hasIdentifiableSourceVersion(strings.TrimSpace(bar.SourceVersion)) {
			continue
		}
		if bar.IsPartial || isDailyBarIncompleteAt(bar.TradeDate, asOf) {
			// 即使完整 K 线是在研究截止时间之后才采集到，也不能倒灌到 15:05 前的盘中研究。
			partialRevisionCount++
			continue
		}
		// 完整日线历史准入按交易日期和收盘完成边界判断；本地采集、入库时间只保留为审计信息。
		eligibleRevisions = append(eligibleRevisions, bar)
	}
	if partialRevisionCount > 0 {
		warnings = append(warnings, "daily_bar_partial_revisions_excluded")
	}
	// 先处理同来源同交易日的重复记录，避免重复采集被当成多根历史日线。
	revisions, ambiguousRevisionCounts := collapseDailyBarRevisions(eligibleRevisions)
	// 先按本次请求计算最低历史覆盖根数，再选择来源组。
	// 否则一个只有两根、但交易日期最新的来源，可能抢在完整历史来源前面。
	minimumRequiredBars := s.minimumRequiredPITDailyBars(ctx, start, end, limit, asOf)
	coherent, coherenceErr := coherentStoredSeriesWithMinimum(revisions, storageBasis, minimumRequiredBars)
	if partialRevisionCount > 0 {
		detail := fmt.Sprintf("partial daily-bar revisions excluded=%d", partialRevisionCount)
		if coherenceErr == "" {
			coherenceErr = detail
		} else {
			coherenceErr = detail + "; " + coherenceErr
		}
	}

	ambiguousRevisionCount := ambiguousRevisionCounts[func() string {
		if len(coherent) > 0 {
			return coherent[0].Source
		}
		return ""
	}()]
	if len(coherent) == 0 {
		for _, count := range ambiguousRevisionCounts {
			ambiguousRevisionCount += count
		}
	}
	if ambiguousRevisionCount > 0 {
		warnings = append(warnings, "daily_bar_source_revision_ambiguous")
		ambiguityDetail = fmt.Sprintf("%d selected-source/trade-date revision group(s) have conflicting business values and no independent revision-order evidence", ambiguousRevisionCount)
		if coherenceErr != "" {
			coherenceErr = ambiguityDetail + "; " + coherenceErr
		} else {
			coherenceErr = ambiguityDetail
		}
	}
	if len(coherent) == 0 {
		return nil, warnings, coverageEvidence, fmt.Errorf("%w: %s", ErrDailyBarsAsOfNotFound,
			s.pitDailyBarsAbsenceDetail(ctx, symbol, start, end, asOf, storageBasis, storedRevisionCount, len(eligibleRevisions), coherenceErr))
	}
	// 来源选择后再执行统一标准化：检查并排序交易日期，同时应用请求区间和数量限制。
	// 注意：当前来源比较使用去重后的原始组内根数；如果这里丢弃了无效记录，
	// 最终根数可能低于选源时的计数，这是当前实现需要后续单独验证的边界。
	bars, normalizationWarnings := normalize.ValidateAndSortBars(symbol, coherent, start, end, limit)
	warnings = append(warnings, normalizationWarnings...)
	if basis != model.AdjustmentNone {
		// 因子是稀疏的公司行动事件记录；重建区间首根 K 线时也需要读取 start 之前最近一次已知因子。
		// 空 start 只扩大事件历史读取范围，as_of 可见性仍由 Repository 与 Service 双重限制。
		factors, factorErr := s.AdjustmentFactorsAsOf(ctx, symbol, "", end, asOf)
		if factorErr != nil {
			if errors.Is(factorErr, ErrPITStorageFailure) {
				return nil, nil, coverageEvidence, factorErr
			}
			return nil, nil, coverageEvidence, fmt.Errorf("%w: cannot rebuild adjusted daily bars without point-in-time adjustment factors: %v", ErrDailyBarsAsOfNotFound, factorErr)
		}
		bars, factorErr = rebuildAdjustedDailyBarsWithModeAt(bars, factors, basis, end, adjustmentFactorRebuildPIT, s.nowUTC())
		if factorErr != nil {
			return nil, nil, coverageEvidence, fmt.Errorf("%w: %v", ErrDailyBarsAsOfNotFound, factorErr)
		}
	}
	if len(bars) == 0 {
		return nil, nil, coverageEvidence, ErrDailyBarsAsOfNotFound
	}
	warnings = append(warnings, "daily_bars_reconstructed_from_recorded_revisions")
	if basis != model.AdjustmentNone {
		warnings = append(warnings, "daily_bars_adjustment_rebuilt_from_point_in_time_factors")
	}
	calendarStart := start
	if calendarStart == "" {
		calendarStart = bars[0].TradeDate
	}
	// 最后才做正式覆盖率评估。来源选择阶段只是挑选较合适的候选，不代表覆盖率已经达标。
	// 这里使用标准化/复权重建后的实际根数，并把日历依据和最低根数写入 evidence。
	coverageOK, coverageWarnings, coverageEvidence := s.dailyBarCoverageEvidenceAsOf(ctx, calendarStart, end, limit, len(bars), asOf)
	warnings = append(warnings, coverageWarnings...)
	applyDailyBarCoverageWarnings(bars, coverageWarnings)
	if !coverageOK {
		warnings = append(warnings, "point_in_time_daily_bar_coverage_below_requested_threshold")
		for i := range bars {
			if bars[i].QualityStatus == model.QualityValid {
				bars[i].QualityStatus = model.QualityDegraded
			}
			appendReasonOnce(&bars[i].QualityReasons, "point_in_time_daily_bar_coverage_below_requested_threshold")
		}
	}
	return bars, dedupeStrings(warnings), coverageEvidence, nil
}

func applyDailyBarAdjustmentMetadataQuality(bars []model.DailyBar, basis model.AdjustmentBasis) ([]string, error) {
	return applyDailyBarAdjustmentMetadataQualityAt(bars, basis, platformtime.SystemClock{}.Now())
}

func applyDailyBarAdjustmentMetadataQualityAt(bars []model.DailyBar, basis model.AdjustmentBasis, now time.Time) ([]string, error) {
	if basis == model.AdjustmentNone || len(bars) == 0 {
		return nil, nil
	}
	method := strings.TrimSpace(bars[0].AdjustmentMethod)
	referenceDate := strings.TrimSpace(bars[0].AdjustmentRefDate)
	for _, bar := range bars {
		if strings.TrimSpace(bar.AdjustmentMethod) != method || strings.TrimSpace(bar.AdjustmentRefDate) != referenceDate {
			return nil, errors.New("provider returned daily bars with mixed adjustment method/reference date")
		}
		if referenceDate == "" {
			continue
		}
		parsed, err := time.Parse("2006-01-02", referenceDate)
		if err != nil || parsed.Format("2006-01-02") != referenceDate {
			return nil, fmt.Errorf("provider returned invalid adjustment reference date %q", referenceDate)
		}
		if referenceDate > now.In(marketLocation()).Format("2006-01-02") {
			return nil, fmt.Errorf("adjustment reference date %s is in the future", referenceDate)
		}
		if basis == model.AdjustmentForward {
			// 前复权基准可以晚于请求区间结束日：Provider 可能使用其最新已加载交易日作为统一基准。
			if referenceDate < bar.TradeDate {
				return nil, fmt.Errorf("forward-adjustment reference date %s precedes bar date %s", referenceDate, bar.TradeDate)
			}
		} else if basis == model.AdjustmentBackward && referenceDate > bar.TradeDate {
			return nil, fmt.Errorf("backward-adjustment reference date %s follows bar date %s", referenceDate, bar.TradeDate)
		}
	}
	var warnings []string
	for index := range bars {
		if method == "" {
			degradeQualityStatus(&bars[index].QualityStatus)
			appendReasonOnce(&bars[index].QualityReasons, "daily_bar_adjustment_method_unreported")
			warnings = append(warnings, "daily_bar_adjustment_method_unreported")
		}
		if basis == model.AdjustmentForward && referenceDate == "" {
			degradeQualityStatus(&bars[index].QualityStatus)
			appendReasonOnce(&bars[index].QualityReasons, "daily_bar_adjustment_reference_date_unverified")
			warnings = append(warnings, "daily_bar_adjustment_reference_date_unverified")
		}
		if basis == model.AdjustmentBackward && referenceDate == "" && !hasVerifiedProviderBackwardAnchor(method) {
			degradeQualityStatus(&bars[index].QualityStatus)
			appendReasonOnce(&bars[index].QualityReasons, "daily_bar_adjustment_reference_anchor_unverified")
			warnings = append(warnings, "daily_bar_adjustment_reference_anchor_unverified")
		}
	}
	return dedupeStrings(warnings), nil
}

// hasVerifiedProviderBackwardAnchor 只允许已由 Provider 官方复权公式确认的固定后复权锚点。
// 未列入的 method 必须提供明确 reference date；不能把未知锚点当作通用 HFQ 累积因子。
func hasVerifiedProviderBackwardAnchor(method string) bool {
	switch strings.TrimSpace(method) {
	case "tushare_adj_factor_hfq_v1", "baostock_pct_change":
		return true
	default:
		return false
	}
}
