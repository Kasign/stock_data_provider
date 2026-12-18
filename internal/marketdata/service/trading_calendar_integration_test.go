package service

import (
	"context"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

func TestTradingCalendarPersistsImmutableSnapshotAcrossCacheHits(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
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
	if err := store.ValidateSchema(ctx); err != nil {
		t.Fatalf("validate Data schema: %v", err)
	}

	calendarProvider := &testTradingCalendarProvider{snapshot: validTestTradingCalendar()}
	calendarCache := &tradingCalendarTestCache{items: map[string][]byte{}}
	svc := NewWithCapabilities([]provider.NamedProvider{calendarProvider}, nil, nil,
		calendarCache, store, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	first, cacheHit, err := svc.TradingCalendar(ctx, "2026-10-22", "2026-10-24")
	if err != nil || cacheHit {
		t.Fatalf("first calendar fetch failed: cache_hit=%v err=%v", cacheHit, err)
	}
	if first.CalendarRef == "" || first.SystemObservedAt == nil {
		t.Fatalf("first calendar fetch must return internal immutable reference: %+v", first)
	}
	loaded, err := store.GetTradingCalendarSnapshot(ctx, first.CalendarRef)
	if err != nil || loaded == nil || loaded.CalendarRef != first.CalendarRef {
		t.Fatalf("persisted calendar cannot be resolved by exact reference: loaded=%+v err=%v", loaded, err)
	}

	second, cacheHit, err := svc.TradingCalendar(ctx, "2026-10-22", "2026-10-24")
	if err != nil || !cacheHit {
		t.Fatalf("second calendar read should use cache: cache_hit=%v err=%v", cacheHit, err)
	}
	if second.CalendarRef != first.CalendarRef || second.SystemObservedAt == nil ||
		!second.SystemObservedAt.Equal(*first.SystemObservedAt) || calendarProvider.calls != 1 {
		t.Fatalf("cache hit must resolve the same immutable calendar without refetching: first=%+v second=%+v calls=%d", first, second, calendarProvider.calls)
	}
	coverageOK, coverageWarnings, coverageEvidence := svc.dailyBarCoverageEvidence(ctx, "2026-10-22", "2026-10-24", 2, 2)
	if !coverageOK || coverageEvidence.CalendarRef != first.CalendarRef ||
		coverageEvidence.CoverageBasis != "exchange_calendar" || coverageEvidence.ExpectedTradingDays != first.TradingDays ||
		coverageEvidence.MinimumRequiredBars != 2 || len(coverageWarnings) != len(coverageEvidence.Warnings) {
		t.Fatalf("coverage evidence must expose the exact calendar used for the denominator: ok=%v warnings=%v evidence=%+v calendar=%+v", coverageOK, coverageWarnings, coverageEvidence, first)
	}
}

func TestTradingCalendarAsOfBackfillsMissingHistoricalSnapshotFromProvider(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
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

	// 使用远早于当前时间的唯一日期区间，确保本测试走到历史快照缺失分支。
	startDate, endDate := "1989-12-28", "1989-12-30"
	asOf := time.Date(1990, 1, 5, 0, 0, 0, 0, time.UTC)
	calendar := validTestTradingCalendar()
	calendar.StartDate, calendar.EndDate = startDate, endDate
	calendar.Items = []model.TradingCalendarDay{
		{Date: startDate, IsTradingDay: true},
		{Date: "1989-12-29", IsTradingDay: true},
		{Date: endDate, IsTradingDay: false},
	}
	calendar.TotalDays, calendar.TradingDays = 3, 2
	calendarProvider := &testTradingCalendarProvider{snapshot: calendar}
	svc := NewWithCapabilities([]provider.NamedProvider{calendarProvider}, nil, nil,
		&tradingCalendarTestCache{items: map[string][]byte{}}, store, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	got, err := svc.TradingCalendarAsOf(ctx, startDate, endDate, asOf)
	if err != nil {
		t.Fatalf("backfill historical trading calendar: %v", err)
	}
	if got.CalendarRef == "" || got.SystemObservedAt == nil ||
		!got.SystemObservedAt.After(asOf) || !got.FetchedAt.After(asOf) || calendarProvider.calls != 1 {
		t.Fatalf("historical calendar must be persisted with later audit timestamps: snapshot=%+v provider_calls=%d", got, calendarProvider.calls)
	}
	if _, err := store.GetTradingCalendarSnapshotAsOf(ctx, "cn_a_share", startDate, endDate, asOf); err != nil {
		t.Fatalf("backfilled historical calendar is not readable from repository: %v", err)
	}
	// 模拟清库后 Redis 仍保留旧缓存：历史读取必须把缓存快照重新写入当前数据库。
	if _, err := db.ExecContext(ctx, "DELETE FROM market_data_trading_calendar_snapshots WHERE calendar_ref=?", got.CalendarRef); err != nil {
		t.Fatalf("delete persisted snapshot to simulate database rebuild: %v", err)
	}
	reloaded, err := svc.TradingCalendarAsOf(ctx, startDate, endDate, asOf)
	if err != nil {
		t.Fatalf("cached historical snapshot should be materialized again: %v", err)
	}
	if reloaded.CalendarRef == "" {
		t.Fatalf("reloaded historical snapshot has no durable reference: %+v", reloaded)
	}
	if _, err := store.GetTradingCalendarSnapshot(ctx, reloaded.CalendarRef); err != nil {
		t.Fatalf("cached historical snapshot was not re-persisted: %v", err)
	}
	if calendarProvider.calls != 1 {
		t.Fatalf("persisted or cached historical calendar should avoid another Provider request, calls=%d", calendarProvider.calls)
	}
}

func TestTradingCalendarAsOfUsesLatestHistoricalRepositoryVersionWithoutLiveProvider(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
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

	asOf := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	first := validTestTradingCalendar()
	first.StartDate, first.EndDate = "1990-01-02", "1990-01-04"
	first.Items = []model.TradingCalendarDay{
		{Date: "1990-01-02", IsTradingDay: true},
		{Date: "1990-01-03", IsTradingDay: true},
		{Date: "1990-01-04", IsTradingDay: false},
	}
	first.TotalDays, first.TradingDays = 3, 2
	first.FetchedAt = asOf.Add(-2 * time.Minute)
	firstObserved := asOf.Add(-time.Minute)
	_, _, err = store.SaveTradingCalendarSnapshot(ctx, first, firstObserved)
	if err != nil {
		t.Fatalf("save calendar visible at as_of: %v", err)
	}
	second := validTestTradingCalendar()
	second.StartDate, second.EndDate = first.StartDate, first.EndDate
	second.Items = append([]model.TradingCalendarDay(nil), first.Items...)
	second.Items[1].IsTradingDay = false
	second.TradingDays = 1
	second.QualityReasons = append(second.QualityReasons, "retrospective_calendar_revision")
	second.FetchedAt = asOf.Add(time.Second)
	secondObserved := asOf.Add(2 * time.Second)
	secondRef, _, err := store.SaveTradingCalendarSnapshot(ctx, second, secondObserved)
	if err != nil {
		t.Fatalf("save calendar newer than as_of: %v", err)
	}

	liveProvider := &testTradingCalendarProvider{snapshot: second}
	svc := NewWithCapabilities([]provider.NamedProvider{liveProvider}, nil, nil,
		&tradingCalendarTestCache{items: map[string][]byte{}}, store, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{liveProvider})

	got, err := svc.TradingCalendarAsOf(ctx, first.StartDate, first.EndDate, asOf)
	if err != nil {
		t.Fatalf("read calendar as of historical cutoff: %v", err)
	}
	if got.CalendarRef != secondRef || got.TradingDays != 1 ||
		got.SystemObservedAt == nil || !got.SystemObservedAt.After(asOf) || !got.FetchedAt.After(asOf) {
		t.Fatalf("service must use the latest historical calendar even when collected after as_of: got=%+v want_ref=%s", got, secondRef)
	}
	if liveProvider.calls != 0 {
		t.Fatalf("TradingCalendarAsOf must not consult live Providers, calls=%d", liveProvider.calls)
	}
	coverageOK, coverageWarnings, coverageEvidence := svc.dailyBarCoverageEvidenceAsOf(ctx, first.StartDate, first.EndDate, 1, 1, asOf)
	if !coverageOK || coverageEvidence.CalendarRef != secondRef ||
		coverageEvidence.ExpectedTradingDays != second.TradingDays ||
		coverageEvidence.CoverageBasis != "exchange_calendar" ||
		len(coverageWarnings) != len(coverageEvidence.Warnings) {
		t.Fatalf("PIT coverage evidence must preserve the exact historical calendar facts: ok=%v warnings=%v evidence=%+v expected_ref=%s", coverageOK, coverageWarnings, coverageEvidence, secondRef)
	}
	if liveProvider.calls != 0 {
		t.Fatalf("PIT coverage evaluation must not consult live Providers, calls=%d", liveProvider.calls)
	}
}
