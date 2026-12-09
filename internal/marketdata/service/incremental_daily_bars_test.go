package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

// missingTradingDates 是「先读库、只补缺失」策略的纯计算核心，直接单测其语义：
// 只把「日历标记为交易日、但库内没有对应 bar」的日期列为缺失，非交易日绝不误报。
func TestMissingTradingDates(t *testing.T) {
	calendar := []model.TradingCalendarDay{
		{Date: "2026-11-30", IsTradingDay: true},
		{Date: "2026-12-01", IsTradingDay: true},
		{Date: "2026-12-02", IsTradingDay: false}, // 非交易日
		{Date: "2026-12-03", IsTradingDay: true},
		{Date: "2026-12-04", IsTradingDay: true},
	}
	have := map[string]struct{}{
		"2026-11-30": {},
		"2026-12-03": {},
	}
	missing := missingTradingDates(calendar, have)
	want := []string{"2026-12-01", "2026-12-04"}
	if len(missing) != len(want) {
		t.Fatalf("missing = %v, want %v", missing, want)
	}
	for i := range want {
		if missing[i] != want[i] {
			t.Fatalf("missing[%d] = %q, want %q (full: %v)", i, missing[i], want[i], missing)
		}
	}
}

func TestMissingTradingDatesComplete(t *testing.T) {
	calendar := []model.TradingCalendarDay{
		{Date: "2026-12-01", IsTradingDay: true},
		{Date: "2026-12-02", IsTradingDay: true},
	}
	have := map[string]struct{}{"2026-12-01": {}, "2026-12-02": {}}
	if missing := missingTradingDates(calendar, have); len(missing) != 0 {
		t.Fatalf("expected no missing dates, got %v", missing)
	}
}

func TestMissingTradingDateRangesSplitAroundStoredTradingDays(t *testing.T) {
	calendar := []model.TradingCalendarDay{
		{Date: "2026-11-30", IsTradingDay: true},
		{Date: "2026-12-01", IsTradingDay: true},
		{Date: "2026-12-02", IsTradingDay: false},
		{Date: "2026-12-03", IsTradingDay: true},
		{Date: "2026-12-04", IsTradingDay: true},
		{Date: "2026-12-05", IsTradingDay: false},
		{Date: "2026-12-08", IsTradingDay: true},
	}
	have := map[string]struct{}{
		"2026-12-01": {},
		"2026-12-08": {},
	}
	got := missingTradingDateRanges(calendar, have)
	want := []dailyBarDateRange{
		{start: "2026-11-30", end: "2026-11-30"},
		{start: "2026-12-03", end: "2026-12-04"},
	}
	if len(got) != len(want) {
		t.Fatalf("ranges = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ranges[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestDailyBarsIncrementalStoreFetchesOnlyMissingGap 验证核心目标：
// 库内已有部分日线时，Provider 只收到缺失区间（而非原始全量区间）。
func TestDailyBarsIncrementalStoreFetchesOnlyMissingGap(t *testing.T) {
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

	// 使用历史日期窗口，避免与真实行情冲突；重复运行幂等覆盖同一来源记录。
	fetchedAt := time.Now().UTC()
	volume := int64(1000)
	amount := 10000.0
	mkBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600519.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5,
			Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
			AdjustmentBasis: model.AdjustmentNone, Source: "incremental-test",
			SourceVersion: "incremental-test-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
			QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
		}
	}
	// 库内已有 1990-01-02 与 1990-01-03 两日；缺失 1990-01-04。
	if err := store.UpsertBars(ctx, []model.DailyBar{mkBar("1990-01-02"), mkBar("1990-01-03")}); err != nil {
		t.Fatalf("seed stored bars: %v", err)
	}

	// 记录 Provider 实际收到的查询区间。
	rec := &gapRecorder{bars: []model.DailyBar{mkBar("1990-01-04")}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{rec}, nil, []provider.DailyBarProvider{rec},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)
	calendarProvider := &testTradingCalendarProvider{snapshot: incrementalTestCalendar("1990-01-02", "1990-01-04")}
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	bars, fromCache, _, err := svc.DailyBars(ctx, "600519.SH", "1990-01-02", "1990-01-04", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("incremental daily bars failed: %v", err)
	}
	if fromCache {
		t.Fatal("incremental store serve must not be reported as a cache hit")
	}
	if len(bars) != 3 {
		t.Fatalf("expected 3 merged bars, got %d: %+v", len(bars), bars)
	}
	// Provider 只应收到缺失区间 [1990-01-04, 1990-01-04]，而非全量 [1990-01-02, 1990-01-04]。
	if rec.seenStart != "1990-01-04" || rec.seenEnd != "1990-01-04" {
		t.Fatalf("provider window = [%s, %s], want only missing gap [1990-01-04, 1990-01-04]", rec.seenStart, rec.seenEnd)
	}
}

// TestDailyBarsIncrementalStoreServedEntirelySkipsProvider 验证：
// 库内已完整覆盖请求区间时，完全不调用 Provider。
func TestDailyBarsIncrementalStoreServedEntirelySkipsProvider(t *testing.T) {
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
	mkBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600519.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5,
			Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
			AdjustmentBasis: model.AdjustmentNone, Source: "incremental-complete",
			SourceVersion: "incremental-complete-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
			QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
		}
	}
	if err := store.UpsertBars(ctx, []model.DailyBar{mkBar("1990-02-01"), mkBar("1990-02-02")}); err != nil {
		t.Fatalf("seed stored bars: %v", err)
	}

	// Provider 若被调用即报错，证明「完整覆盖时不查网络」。
	alwaysFail := fakeProvider{name: "should-not-be-called", barsErr: errors.New("provider must not be called")}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{alwaysFail}, nil, []provider.DailyBarProvider{alwaysFail},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)
	calendarProvider := &testTradingCalendarProvider{snapshot: incrementalTestCalendar("1990-02-01", "1990-02-02")}
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	bars, _, warnings, err := svc.DailyBars(ctx, "600519.SH", "1990-02-01", "1990-02-02", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("complete stored serve should not hit provider: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("expected 2 stored bars, got %d", len(bars))
	}
	hasMarker := false
	for _, w := range warnings {
		if w == "daily_bars_served_from_mariadb_incremental" {
			hasMarker = true
		}
	}
	if !hasMarker {
		t.Fatalf("expected incremental-serve warning marker, got %v", warnings)
	}
}

// TestDailyBarsIncrementalStoreFetchesDisjointGapsSeparately 验证多个不连续缺口
// 会分别请求，不会把中间已有交易日重新交给 Provider。
func TestDailyBarsIncrementalStoreFetchesDisjointGapsSeparately(t *testing.T) {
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
	mkBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600520.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5,
			Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
			AdjustmentBasis: model.AdjustmentNone, Source: "incremental-test",
			SourceVersion: "incremental-test-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
			QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
		}
	}
	// 1990-01-02、01-04、01-08 已有；01-03 和 01-05 是两个独立缺口。
	if err := store.UpsertBars(ctx, []model.DailyBar{
		mkBar("1990-01-02"), mkBar("1990-01-04"), mkBar("1990-01-08"),
	}); err != nil {
		t.Fatalf("seed stored bars: %v", err)
	}

	rec := &gapRecorder{bars: []model.DailyBar{mkBar("1990-01-03"), mkBar("1990-01-05")}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{rec}, nil, []provider.DailyBarProvider{rec},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)

	calendarProvider := &testTradingCalendarProvider{snapshot: incrementalTestCalendar("1990-01-02", "1990-01-08")}
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	bars, fromCache, _, err := svc.DailyBars(ctx, "600520.SH", "1990-01-02", "1990-01-08", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("incremental daily bars failed: %v", err)
	}
	if fromCache {
		t.Fatal("incremental store serve must not be reported as a cache hit")
	}
	if len(bars) != 5 {
		t.Fatalf("expected 5 merged bars, got %d: %+v", len(bars), bars)
	}
	want := []dailyBarDateRange{
		{start: "1990-01-03", end: "1990-01-03"},
		{start: "1990-01-05", end: "1990-01-05"},
	}
	if len(rec.seenRanges) != len(want) {
		t.Fatalf("provider ranges = %+v, want %+v", rec.seenRanges, want)
	}
	for i := range want {
		if rec.seenRanges[i] != want[i] {
			t.Fatalf("provider range[%d] = %+v, want %+v", i, rec.seenRanges[i], want[i])
		}
	}
}

// TestDailyBarsIncrementalStoreRejectsPartialGapWithoutFullFallback 验证 Provider
// 只返回缺口中的部分日期时，增量读取失败且不会重新请求整个区间。
func TestDailyBarsIncrementalStoreRejectsPartialGapWithoutFullFallback(t *testing.T) {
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
	mkBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600521.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5,
			Volume: &volume, Amount: &amount, VolumeUnit: "shares", AmountUnit: "CNY",
			AdjustmentBasis: model.AdjustmentNone, Source: "incremental-partial",
			SourceVersion: "incremental-partial-v1", FetchedAt: fetchedAt, NormalizedAt: fetchedAt,
			QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
		}
	}
	if err := store.UpsertBars(ctx, []model.DailyBar{mkBar("1990-03-01")}); err != nil {
		t.Fatalf("seed stored bar: %v", err)
	}

	// 缺少 03-02、03-05 两个连续交易日；Provider 只返回 03-02。
	rec := &gapRecorder{bars: []model.DailyBar{mkBar("1990-03-02")}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{rec}, nil, []provider.DailyBarProvider{rec},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)
	calendarProvider := &testTradingCalendarProvider{snapshot: incrementalTestCalendar("1990-03-01", "1990-03-05")}
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	_, _, _, err = svc.DailyBars(ctx, "600521.SH", "1990-03-01", "1990-03-05", 10, model.AdjustmentNone)
	if err == nil {
		t.Fatal("expected incomplete incremental gap to fail")
	}
	want := []dailyBarDateRange{{start: "1990-03-02", end: "1990-03-05"}}
	if len(rec.seenRanges) != len(want) {
		t.Fatalf("provider ranges = %+v, want only missing gap %+v", rec.seenRanges, want)
	}
	if rec.seenRanges[0] != want[0] {
		t.Fatalf("provider range = %+v, want %+v", rec.seenRanges[0], want[0])
	}
}

func incrementalTestCalendar(start, end string) *model.TradingCalendarSnapshot {
	startDate, err := time.Parse("2006-01-02", start)
	if err != nil {
		panic(err)
	}
	endDate, err := time.Parse("2006-01-02", end)
	if err != nil {
		panic(err)
	}
	snapshot := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: start, EndDate: end,
		Source: "calendar-test", SourceVersion: "calendar-test-v1",
		FetchedAt: time.Now().UTC(), QualityStatus: model.QualityValid,
	}
	for date := startDate; !date.After(endDate); date = date.AddDate(0, 0, 1) {
		weekday := date.Weekday()
		isTradingDay := weekday != time.Saturday && weekday != time.Sunday
		snapshot.Items = append(snapshot.Items, model.TradingCalendarDay{
			Date: date.Format("2006-01-02"), IsTradingDay: isTradingDay,
		})
		if isTradingDay {
			snapshot.TradingDays++
		}
	}
	snapshot.TotalDays = len(snapshot.Items)
	return snapshot
}

// gapRecorder 记录 Provider 收到的日线查询区间，用于断言增量补齐只查缺口。
type gapRecorder struct {
	bars               []model.DailyBar
	seenStart, seenEnd string
	seenRanges         []dailyBarDateRange
}

func (g *gapRecorder) Name() string { return "incremental-test" }
func (g *gapRecorder) FetchQuote(context.Context, string) (*model.Quote, error) {
	return nil, errors.New("quote not used")
}
func (g *gapRecorder) FetchDailyBars(_ context.Context, _ string, start, end string, _ int, _ model.AdjustmentBasis) ([]model.DailyBar, error) {
	g.seenStart, g.seenEnd = start, end
	g.seenRanges = append(g.seenRanges, dailyBarDateRange{start: start, end: end})
	var result []model.DailyBar
	for _, bar := range g.bars {
		if bar.TradeDate >= start && bar.TradeDate <= end {
			result = append(result, bar)
		}
	}
	return result, nil
}
