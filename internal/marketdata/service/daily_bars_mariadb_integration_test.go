package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

func TestDailyBarsMariaDBFallbackPreservesNormalizationWarnings(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	// 600519.SH 上市前的日期窗口，避免与真实历史行情冲突；重复运行会幂等覆盖同一来源记录。
	fetchedAt := time.Now().UTC()
	volume := int64(1000)
	amount := 10000.0
	valid := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "1990-01-02", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
		AdjustmentBasis: model.AdjustmentNone, Source: "integration-fallback",
		SourceVersion: "integration-fallback-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
		QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
	}
	invalid := valid
	invalid.TradeDate = "1990-01-03"
	invalid.High = 8
	if err := store.UpsertBars(ctx, []model.DailyBar{valid, invalid}); err != nil {
		t.Fatalf("seed MariaDB fallback rows: %v", err)
	}

	unavailable := fakeProvider{name: "unavailable-provider", barsErr: errors.New("upstream unavailable")}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{unavailable},
		nil,
		[]provider.DailyBarProvider{unavailable},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)

	bars, fromCache, warnings, err := svc.DailyBars(
		ctx, "600519.SH", "1990-01-02", "1990-01-03", 10, model.AdjustmentNone,
	)
	if err != nil {
		t.Fatalf("daily bars should fall back to MariaDB: %v", err)
	}
	if fromCache {
		t.Fatal("MariaDB fallback must not be reported as a cache hit")
	}
	if len(bars) != 1 || bars[0].TradeDate != valid.TradeDate || bars[0].QualityStatus != model.QualityStale {
		t.Fatalf("fallback must return only the valid stored bar as stale: bars=%+v", bars)
	}
	hasWarning := func(expected string) bool {
		for _, warning := range warnings {
			if warning == expected {
				return true
			}
		}
		return false
	}
	for _, expected := range []string{
		"provider_unavailable_served_from_mariadb",
		"mariadb_bars_use_one_coherent_source_and_adjustment_reference",
		"invalid_ohlc_bar_dropped",
	} {
		if !hasWarning(expected) {
			t.Errorf("fallback response is missing warning %q: %v", expected, warnings)
		}
	}
}

func TestDailyBarsMariaDBStaleFallbackDoesNotOverrideDegradedProvider(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	fetchedAt := time.Now().UTC()
	volume := int64(1000)
	amount := 10000.0
	stored := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "1990-01-04", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
		AdjustmentBasis: model.AdjustmentNone, Source: "integration-stale-fallback",
		SourceVersion: "integration-stale-fallback-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
		QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
	}
	if err := store.UpsertBars(ctx, []model.DailyBar{stored}); err != nil {
		t.Fatalf("seed MariaDB fallback row: %v", err)
	}

	degraded := stored
	degraded.Source = "degraded-provider"
	degraded.SourceVersion = "degraded-provider-v1"
	degraded.Close = 10.6
	degraded.QualityStatus = model.QualityDegraded
	degraded.QualityReasons = []string{"provider_field_limited"}
	degradedProvider := fakeProvider{name: "degraded-provider", bars: []model.DailyBar{degraded}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{degradedProvider},
		nil,
		[]provider.DailyBarProvider{degradedProvider},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 1, 10,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)

	bars, fromCache, _, err := svc.DailyBars(
		ctx, "600519.SH", "1990-01-04", "1990-01-04", 1, model.AdjustmentNone,
	)
	if err != nil {
		t.Fatalf("daily bars should retain degraded provider result: %v", err)
	}
	if fromCache {
		t.Fatal("provider result must not be reported as a cache hit")
	}
	if len(bars) != 1 || bars[0].Source != "degraded-provider" || bars[0].QualityStatus != model.QualityDegraded || bars[0].Close != degraded.Close {
		t.Fatalf("stale MariaDB fallback must not override degraded provider data: bars=%+v", bars)
	}
}

// preloadedDailyBarsCache 用于验证 Redis 命中路径，不依赖外部 Redis 服务。
type preloadedDailyBarsCache struct {
	key  string
	data []byte
}

func (c preloadedDailyBarsCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	if key != c.key {
		return nil, false, nil
	}
	return append([]byte(nil), c.data...), true, nil
}

func (preloadedDailyBarsCache) Set(context.Context, string, []byte, time.Duration) error { return nil }
func (preloadedDailyBarsCache) Ping(context.Context) error                               { return nil }

func TestDailyBarsRedisCacheHitPersistsPITRevisionToMariaDB(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	fetchedAt := time.Now().UTC().Add(-10 * time.Second)
	volume := int64(1000)
	amount := 10000.0
	bar := model.DailyBar{
		Symbol: "600522.SH", TradeDate: "1990-04-02", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
		AdjustmentBasis: model.AdjustmentNone, Source: "redis-cache-integration",
		SourceVersion: "redis-cache-integration-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
		QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
	}
	payload, err := json.Marshal(struct {
		Bars     []model.DailyBar `json:"bars"`
		Warnings []string         `json:"warnings"`
	}{Bars: []model.DailyBar{bar}, Warnings: []string{}})
	if err != nil {
		t.Fatalf("marshal cached daily bars: %v", err)
	}
	cacheKey := "md:v5:bars:600522.SH:1990-04-02:1990-04-02:none:1"
	preloaded := preloadedDailyBarsCache{key: cacheKey, data: payload}
	providerStub := fakeProvider{name: "must-not-be-called", barsErr: errors.New("unexpected provider call")}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{providerStub}, nil, []provider.DailyBarProvider{providerStub},
		preloaded, store, time.Second, time.Minute, 1, 10,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second}, nil,
	)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{
		&testTradingCalendarProvider{snapshot: incrementalTestCalendar("1990-04-02", "1990-04-02")},
	})

	bars, fromCache, _, err := svc.DailyBars(ctx, "600522.SH", "1990-04-02", "1990-04-02", 1, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("read cached daily bars: %v", err)
	}
	if !fromCache || len(bars) != 1 {
		t.Fatalf("expected one Redis cache hit, fromCache=%v bars=%+v", fromCache, bars)
	}
	asOf := time.Now().UTC().Add(time.Second)
	revisions, err := store.ListBarsAsOf(ctx, "600522.SH", "1990-04-02", "1990-04-02", model.AdjustmentNone, asOf, 1)
	if err != nil {
		t.Fatalf("read PIT revisions after Redis hit: %v", err)
	}
	if len(revisions) != 1 || revisions[0].SystemObservedAt == nil {
		t.Fatalf("Redis cache hit was not persisted as a PIT revision: %+v", revisions)
	}
}

func TestDailyBarsAsOfAcceptsLateCollectedHistoricalTradeDateAndExcludesFutureTradeDate(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	cutoff := time.Date(2026, 12, 11, 23, 59, 59, 0, marketLocation()).UTC()
	lateCollectedAt := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	volume := int64(1000)
	amount := 10000.0
	makeBar := func(tradeDate string, close float64) model.DailyBar {
		return model.DailyBar{
			Symbol: "600519.SH", TradeDate: tradeDate, Period: "1d",
			Open: close - 0.5, High: close + 0.5, Low: close - 1, Close: close,
			Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
			AdjustmentBasis: model.AdjustmentNone, Source: "historical-pit-integration",
			SourceVersion:    "historical-pit-adapter-v1",
			FetchedAt:        lateCollectedAt,
			NormalizedAt:     lateCollectedAt,
			SystemObservedAt: &lateCollectedAt,
			QualityStatus:    model.QualityValid,
			NormalizationVer: normalize.Version,
		}
	}
	// 12 月 16 日才采集的 12 月 11 日日线，按 trade_date 仍可用于 12 月 11 日收盘后的研究。
	historical := makeBar("2026-12-11", 1500)
	// 即使版本表里存在其他周期，也不能让它参与日线 PIT 的来源选择。
	intraday := makeBar("2026-12-11", 1501)
	intraday.Period = "5m"
	partial := makeBar("2026-12-11", 1499)
	partial.IsPartial = true
	partial.FetchedAt = lateCollectedAt.Add(-time.Minute)
	partial.NormalizedAt = partial.FetchedAt
	partial.SystemObservedAt = &partial.FetchedAt
	future := makeBar("2026-12-12", 1510)
	if err := store.UpsertBars(ctx, []model.DailyBar{historical, intraday, partial, future}); err != nil {
		t.Fatalf("seed late-collected historical, other-period and future trade-date bars: %v", err)
	}
	storedDaily, err := store.ListBarsAsOf(ctx, "600519.SH", "", "2026-12-11", model.AdjustmentNone, cutoff, 10)
	if err != nil {
		t.Fatalf("read daily-only PIT revisions: %v", err)
	}
	for _, bar := range storedDaily {
		if bar.Period != "1d" {
			t.Fatalf("daily-only PIT repository returned period %q", bar.Period)
		}
	}
	currentDaily, err := store.ListBars(ctx, "600519.SH", "", "2026-12-11", model.AdjustmentNone, 10)
	if err != nil {
		t.Fatalf("read daily-only current revisions: %v", err)
	}
	for _, bar := range currentDaily {
		if bar.Period != "1d" {
			t.Fatalf("daily-only current repository returned period %q", bar.Period)
		}
	}

	providerStub := fakeProvider{name: "must-not-be-called", barsErr: errors.New("PIT read must not call a live Provider")}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{providerStub}, nil, []provider.DailyBarProvider{providerStub},
		cache.NewDisabled(), store, time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second}, nil,
	)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{
		&testTradingCalendarProvider{snapshot: incrementalTestCalendar("2026-12-11", "2026-12-11")},
	})

	bars, warnings, err := svc.DailyBarsAsOf(ctx, "600519.SH", "", "", 1, model.AdjustmentNone, cutoff)
	if err != nil {
		t.Fatalf("DailyBarsAsOf rejected a real historical trade date collected later: %v", err)
	}
	partialExcluded := false
	for _, warning := range warnings {
		if warning == "daily_bar_partial_revisions_excluded" {
			partialExcluded = true
			break
		}
	}
	if !partialExcluded {
		t.Fatalf("partial daily-bar revision was not explicitly excluded: warnings=%v", warnings)
	}
	if len(bars) != 1 || bars[0].TradeDate != "2026-12-11" || bars[0].Close != historical.Close {
		t.Fatalf("PIT bars=%+v, want only the 2026-12-11 historical bar", bars)
	}
	if !bars[0].FetchedAt.Equal(lateCollectedAt) || !bars[0].NormalizedAt.Equal(lateCollectedAt) ||
		bars[0].SystemObservedAt == nil || !bars[0].SystemObservedAt.Equal(lateCollectedAt) {
		t.Fatalf("late collection audit timestamps were not preserved: %+v", bars[0])
	}
	if bars[0].FetchedAt.Before(cutoff) {
		t.Fatalf("fixture must prove collection happened after cutoff: fetched_at=%s cutoff=%s", bars[0].FetchedAt, cutoff)
	}

	// 同一来源、同一交易日出现不同业务内容时，不能用后采集时间推断哪一版在研究时点有效。
	conflictingRevision := makeBar("2026-12-11", 1490)
	conflictingRevision.SourceVersion = "historical-pit-adapter-v2"
	conflictingRevision.FetchedAt = lateCollectedAt.Add(time.Minute)
	conflictingRevision.NormalizedAt = conflictingRevision.FetchedAt
	conflictingRevision.SystemObservedAt = &conflictingRevision.FetchedAt
	if err := store.UpsertBars(ctx, []model.DailyBar{conflictingRevision}); err != nil {
		t.Fatalf("seed conflicting historical revision: %v", err)
	}
	if _, _, err := svc.DailyBarsAsOf(ctx, "600519.SH", "", "", 1, model.AdjustmentNone, cutoff); err == nil ||
		!strings.Contains(err.Error(), "revision") {
		t.Fatalf("conflicting historical business revisions must fail as ambiguous, got %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM market_data_daily_bar_versions
WHERE symbol=? AND trade_date=? AND source=? AND close_price=?`,
		"600519.SH", "2026-12-11", historical.Source, conflictingRevision.Close); err != nil {
		t.Fatalf("remove conflicting revision fixture: %v", err)
	}

	// 本地采集、归一化和观察时间缺失也不能改变历史日 K 的业务准入。
	if _, err := db.ExecContext(ctx, `UPDATE market_data_daily_bar_versions
SET metadata=JSON_REMOVE(metadata, '$.fetched_at', '$.normalized_at', '$.system_observed_at')
WHERE symbol=? AND trade_date=? AND source=? AND close_price=?`,
		"600519.SH", "2026-12-11", historical.Source, historical.Close); err != nil {
		t.Fatalf("remove optional audit timestamps from historical revision fixture: %v", err)
	}
	bars, _, err = svc.DailyBarsAsOf(ctx, "600519.SH", "", "", 1, model.AdjustmentNone, cutoff)
	if err != nil {
		t.Fatalf("PIT rejected historical business data because local audit timestamps are absent: %v", err)
	}
	if len(bars) != 1 || bars[0].TradeDate != "2026-12-11" || bars[0].Close != historical.Close {
		t.Fatalf("PIT result after removing local audit timestamps=%+v, want the historical business revision", bars)
	}
	if !bars[0].FetchedAt.IsZero() || !bars[0].NormalizedAt.IsZero() || bars[0].SystemObservedAt != nil {
		t.Fatalf("fixture unexpectedly retained removed audit timestamps: %+v", bars[0])
	}
	if bars[0].RecordedAt == nil {
		t.Fatalf("PIT must retain database audit timestamp: %+v", bars[0])
	}
}
