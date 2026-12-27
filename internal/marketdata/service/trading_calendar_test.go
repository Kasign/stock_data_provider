package service

import (
	"context"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

type tradingCalendarTestCache struct {
	items map[string][]byte
}

func (c *tradingCalendarTestCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	value, ok := c.items[key]
	return value, ok, nil
}

func (c *tradingCalendarTestCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	if c.items == nil {
		c.items = map[string][]byte{}
	}
	c.items[key] = append([]byte(nil), value...)
	return nil
}

func (*tradingCalendarTestCache) Ping(context.Context) error { return nil }

type testTradingCalendarProvider struct {
	name     string
	snapshot *model.TradingCalendarSnapshot
	err      error
	calls    int
}

func (p *testTradingCalendarProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return "calendar-test"
}

func (p *testTradingCalendarProvider) FetchTradingCalendar(context.Context, string, string) (*model.TradingCalendarSnapshot, error) {
	p.calls++
	return p.snapshot, p.err
}

func validTestTradingCalendar() *model.TradingCalendarSnapshot {
	return &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: "2026-10-22", EndDate: "2026-10-24",
		TotalDays: 3, TradingDays: 2,
		Items: []model.TradingCalendarDay{
			{Date: "2026-10-22", IsTradingDay: true},
			{Date: "2026-10-23", IsTradingDay: true},
			{Date: "2026-10-24", IsTradingDay: false},
		},
		Source: "calendar-test", SourceVersion: "fixture-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityDegraded, QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
	}
}

func TestDailyBarCoverageHistoricalTimestampOnlyCalendarGapIsInformational(t *testing.T) {
	p := &testTradingCalendarProvider{snapshot: validTestTradingCalendar()}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	ok, warnings, evidence := svc.dailyBarCoverageEvidence(context.Background(), "2026-10-22", "2026-10-24", 2, 2)
	if !ok {
		t.Fatalf("complete historical date coverage should pass: warnings=%v", warnings)
	}
	if evidence.CalendarRef != "" || evidence.CoverageBasis != "exchange_calendar_unreferenced" ||
		evidence.CalendarQualityStatus != model.QualityDegraded {
		t.Fatalf("calendar without durable reference must be represented as unreferenced evidence: %+v", evidence)
	}
	for _, warning := range warnings {
		if warning == "daily_bar_coverage_uses_degraded_trading_calendar" {
			t.Fatalf("missing historical publication timestamp alone must not degrade complete calendar dates: %v", warnings)
		}
	}
}

// 历史交易日历日期是稳定事实：当唯一质量缺口是上游未暴露发布时间戳、且快照已有
// 不可变内容引用时，覆盖证据必须把日历质量视为可信，否则 Close Series 准入会因为
// CalendarQualityStatus != valid 而永久拒绝，即使日期覆盖和 bar 质量都合格。
func TestDailyBarCoverageHistoricalTimestampOnlyCalendarWithReferenceIsValid(t *testing.T) {
	calendar := validTestTradingCalendar()
	calendar.CalendarRef = "data_calendar:sha256:0000000000000000000000000000000000000000000000000000000000000000"
	p := &testTradingCalendarProvider{snapshot: calendar}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	ok, warnings, evidence := svc.dailyBarCoverageEvidence(context.Background(), "2026-10-22", "2026-10-24", 2, 2)
	if !ok {
		t.Fatalf("complete historical coverage should pass: warnings=%v", warnings)
	}
	if evidence.CalendarQualityStatus != model.QualityValid {
		t.Fatalf("historical timestamp-only gap with a durable reference must yield valid calendar coverage, got %q: %+v",
			evidence.CalendarQualityStatus, evidence)
	}
	if evidence.CoverageBasis != "exchange_calendar" || evidence.CalendarRef == "" {
		t.Fatalf("durable reference must be preserved as exchange_calendar evidence: %+v", evidence)
	}
	if !containsTestWarning(warnings, "daily_bar_coverage_calendar_snapshot_time_unverified") {
		t.Fatalf("timestamp gap must remain visible as a context warning: %v", warnings)
	}
	if containsTestWarning(warnings, "daily_bar_coverage_uses_degraded_trading_calendar") {
		t.Fatalf("timestamp-only gap must not degrade calendar coverage: %v", warnings)
	}
	bars := []model.DailyBar{{QualityStatus: model.QualityValid}}
	applyDailyBarCoverageWarnings(bars, warnings)
	if bars[0].QualityStatus != model.QualityValid {
		t.Fatalf("timestamp-only historical gap must not degrade bar quality: %+v", bars[0])
	}
}

// 除时间戳之外还有别的降级原因时，历史日历不能被豁免。
func TestDailyBarCoverageHistoricalCalendarWithOtherReasonStaysDegraded(t *testing.T) {
	calendar := validTestTradingCalendar()
	calendar.CalendarRef = "data_calendar:sha256:0000000000000000000000000000000000000000000000000000000000000000"
	calendar.QualityReasons = []string{"provider_trading_calendar_sources_disagree"}
	p := &testTradingCalendarProvider{snapshot: calendar}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	_, warnings, evidence := svc.dailyBarCoverageEvidence(context.Background(), "2026-10-22", "2026-10-24", 2, 2)
	if evidence.CalendarQualityStatus != model.QualityDegraded {
		t.Fatalf("non-timestamp degradation must stay degraded, got %q: %+v", evidence.CalendarQualityStatus, evidence)
	}
	if !containsTestWarning(warnings, "daily_bar_coverage_uses_degraded_trading_calendar") {
		t.Fatalf("non-timestamp degradation must keep the degraded warning: %v", warnings)
	}
}

func TestDailyBarCoverageAsOfDoesNotConsultLiveCalendarProvider(t *testing.T) {
	p := &testTradingCalendarProvider{snapshot: validTestTradingCalendar()}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	asOf := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	ok, warnings := svc.dailyBarCoverageSufficientAsOf(context.Background(), "2026-10-22", "2026-10-24", 2, 2, asOf)
	if !ok {
		t.Fatalf("weekday estimate should preserve the existing coverage calculation: warnings=%v", warnings)
	}
	if p.calls != 0 {
		t.Fatalf("PIT coverage must not call current calendar Providers, calls=%d", p.calls)
	}
	found := false
	for _, warning := range warnings {
		if warning == "daily_bar_coverage_historical_calendar_snapshot_unavailable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing explicit as-of calendar gap warning: %v", warnings)
	}
	bars := []model.DailyBar{{QualityStatus: model.QualityValid}}
	applyDailyBarCoverageWarnings(bars, warnings)
	if bars[0].QualityStatus != model.QualityDegraded ||
		!dailyBarsPITContainsQualityReason(bars[0].QualityReasons, "daily_bar_coverage_historical_calendar_snapshot_unavailable") {
		t.Fatalf("missing as-of calendar must degrade the PIT bar series: %+v", bars[0])
	}
}

func TestTradingCalendarRejectsMissingSourceVersion(t *testing.T) {
	snapshot := validTestTradingCalendar()
	snapshot.SourceVersion = ""
	if err := validateTradingCalendarSnapshot(snapshot, snapshot.StartDate, snapshot.EndDate); err == nil {
		t.Fatal("trading-calendar snapshot without source version must be rejected")
	}
}

func TestTradingCalendarRequiresCompleteExplicitDateCoverage(t *testing.T) {
	p := &testTradingCalendarProvider{snapshot: validTestTradingCalendar()}
	testCache := &tradingCalendarTestCache{items: map[string][]byte{}}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, testCache, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})
	got, hit, err := svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24")
	if err != nil || hit {
		t.Fatalf("calendar failed on first fetch: hit=%v err=%v", hit, err)
	}
	if got.TotalDays != 3 || got.TradingDays != 2 || len(got.Items) != 3 {
		t.Fatalf("unexpected calendar: %+v", got)
	}
	_, hit, err = svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24")
	if err != nil || !hit || p.calls != 1 {
		t.Fatalf("expected cache hit, hit=%v calls=%d err=%v", hit, p.calls, err)
	}
}

func TestTradingCalendarRejectsMissingCalendarDate(t *testing.T) {
	snapshot := validTestTradingCalendar()
	snapshot.Items = []model.TradingCalendarDay{snapshot.Items[0], snapshot.Items[2]}
	p := &testTradingCalendarProvider{snapshot: snapshot}
	svc := NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})
	if _, _, err := svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24"); err == nil {
		t.Fatal("missing date must not be interpreted as a non-trading day")
	}
}

func TestTradingCalendarRejectsExcessiveOrReversedRange(t *testing.T) {
	svc := NewWithCapabilities(nil, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	for _, tc := range []struct{ start, end string }{
		{"2026-10-25", "2026-10-22"},
		{"2000-01-01", "2026-10-23"},
		{"not-a-date", "2026-10-23"},
	} {
		if _, _, err := svc.TradingCalendar(context.Background(), tc.start, tc.end); err == nil {
			t.Fatalf("expected range %q..%q to fail", tc.start, tc.end)
		}
	}
}

func TestTradingCalendarPrefersExplicitFullDateSource(t *testing.T) {
	inferred := validTestTradingCalendar()
	inferred.Source = "inferred-calendar"
	inferred.QualityReasons = []string{"provider_returns_trading_days_only_non_trading_dates_inferred"}
	complete := validTestTradingCalendar()
	complete.Source = "complete-calendar"
	complete.QualityReasons = []string{"provider_snapshot_timestamp_not_exposed"}
	first := &testTradingCalendarProvider{name: "inferred-calendar", snapshot: inferred}
	second := &testTradingCalendarProvider{name: "complete-calendar", snapshot: complete}
	svc := NewWithCapabilities([]provider.NamedProvider{first, second}, nil, nil,
		cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{first, second})

	got, hit, err := svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24")
	if err != nil || hit {
		t.Fatalf("calendar selection failed: hit=%v err=%v", hit, err)
	}
	if got.Source != "complete-calendar" {
		t.Fatalf("expected explicit full-date source, got %q", got.Source)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("expected to compare configured sources, calls=%d/%d", first.calls, second.calls)
	}
}

func TestTradingCalendarMarksConflictingSourcesDegraded(t *testing.T) {
	firstSnapshot := validTestTradingCalendar()
	firstSnapshot.Source = "calendar-a"
	secondSnapshot := validTestTradingCalendar()
	secondSnapshot.Source = "calendar-b"
	secondSnapshot.Items[1].IsTradingDay = false
	secondSnapshot.TradingDays = 1
	first := &testTradingCalendarProvider{name: "calendar-a", snapshot: firstSnapshot}
	second := &testTradingCalendarProvider{name: "calendar-b", snapshot: secondSnapshot}
	svc := NewWithCapabilities([]provider.NamedProvider{first, second}, nil, nil,
		cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{first, second})

	got, hit, err := svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24")
	if err != nil || hit {
		t.Fatalf("calendar conflict flow failed: hit=%v err=%v", hit, err)
	}
	if got.QualityStatus != model.QualityDegraded {
		t.Fatalf("conflicting sources must be degraded, got %s", got.QualityStatus)
	}
	for _, reason := range got.QualityReasons {
		if reason == "provider_trading_calendar_sources_disagree" {
			return
		}
	}
	t.Fatalf("conflict reason is missing: %v", got.QualityReasons)
}

// rangeTradingCalendarProvider 按请求的日期范围动态生成覆盖每一自然日的日历，
// 周末标记为非交易日。用于 LatestTradingDay 的确定性测试。
type rangeTradingCalendarProvider struct {
	name          string
	now           time.Time
	lastStartDate string
	lastEndDate   string
}

func (p *rangeTradingCalendarProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return "range-calendar"
}

func (p *rangeTradingCalendarProvider) FetchTradingCalendar(_ context.Context, startDate, endDate string) (*model.TradingCalendarSnapshot, error) {
	p.lastStartDate, p.lastEndDate = startDate, endDate
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return nil, err
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return nil, err
	}
	items := make([]model.TradingCalendarDay, 0)
	tradingDays := 0
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		isTrading := day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
		if isTrading {
			tradingDays++
		}
		items = append(items, model.TradingCalendarDay{Date: day.Format("2006-01-02"), IsTradingDay: isTrading})
	}
	return &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: startDate, EndDate: endDate,
		TotalDays: len(items), TradingDays: tradingDays, Items: items,
		Source: "range-calendar", SourceVersion: "fixture-v1", FetchedAt: p.now.UTC(),
		QualityStatus: model.QualityValid,
	}, nil
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }

func TestLatestTradingDayRollsBackToMostRecentTradingDay(t *testing.T) {
	// 注入的"今天"是周日 2026-12-06，最近交易日应为周五 2026-12-04。
	clock := fixedClock{at: time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)}
	p := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	got, err := svc.LatestTradingDay(context.Background())
	if err != nil {
		t.Fatalf("LatestTradingDay() error = %v", err)
	}
	if got != "2026-12-04" {
		t.Fatalf("LatestTradingDay() = %q, want 2026-12-04 (Friday before Sunday)", got)
	}
}

func TestLatestTradingDayAfterCloseStillReturnsPreviousTradingDay(t *testing.T) {
	// 上海时间 18:00 已过收盘，但日常分析仍默认取前一个交易日。
	clock := fixedClock{at: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	p := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})
	got, err := svc.LatestTradingDay(context.Background())
	if err != nil {
		t.Fatalf("LatestTradingDay() error = %v", err)
	}
	if got != "2026-12-07" {
		t.Fatalf("LatestTradingDay() = %q, want previous trading day 2026-12-07", got)
	}
}

func TestLatestTradingDayPrewarmsQuantResearchCalendarWindow(t *testing.T) {
	// Run 在创建时固定 SystemAsOf；因此创建前的最近交易日查询必须把
	// quant.research Trend 的 120 自然日窗口一并写入 PIT 日历快照。
	clock := fixedClock{at: time.Date(2026, 12, 7, 1, 48, 0, 0, time.UTC)}
	p := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	latest, err := svc.LatestTradingDay(context.Background())
	if err != nil {
		t.Fatalf("LatestTradingDay() error = %v", err)
	}
	latestDate, err := time.Parse("2006-01-02", latest)
	if err != nil {
		t.Fatalf("parse latest trading day %q: %v", latest, err)
	}
	calendarStart, err := time.Parse("2006-01-02", p.lastStartDate)
	if err != nil {
		t.Fatalf("parse calendar start %q: %v", p.lastStartDate, err)
	}
	calendarEnd, err := time.Parse("2006-01-02", p.lastEndDate)
	if err != nil {
		t.Fatalf("parse calendar end %q: %v", p.lastEndDate, err)
	}
	trendStart := latestDate.AddDate(0, 0, -119)
	if calendarStart.After(trendStart) || calendarEnd.Before(latestDate) {
		t.Fatalf("prewarmed calendar %s..%s does not cover Trend window %s..%s",
			p.lastStartDate, p.lastEndDate, trendStart.Format("2006-01-02"), latest)
	}
}

func TestLatestTradingDayUsesPreviousTradingDayWhenTodayIsTradingDay(t *testing.T) {
	// 注入的"今天"是周五 2026-12-04 18:00 北京时间（已收盘）；日常分析仍默认使用上一个交易日。
	clock := fixedClock{at: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	p := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	got, err := svc.LatestTradingDay(context.Background())
	if err != nil {
		t.Fatalf("LatestTradingDay() error = %v", err)
	}
	if got != "2026-12-03" {
		t.Fatalf("LatestTradingDay() = %q, want 2026-12-03 (previous trading day)", got)
	}
}

func TestLatestTradingDayRollsBackWhenTodayHasNotClosed(t *testing.T) {
	// 周五 2026-12-04 10:00 上海时间（盘中，未到 15:00 收盘），
	// 最近已收盘交易日应为周四 2026-12-03。
	clock := fixedClock{at: time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)} // 10:00 北京时间
	p := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})

	got, err := svc.LatestTradingDay(context.Background())
	if err != nil {
		t.Fatalf("LatestTradingDay() error = %v", err)
	}
	if got != "2026-12-03" {
		t.Fatalf("LatestTradingDay() = %q, want 2026-12-03 (Thursday before intraday Friday)", got)
	}
}

func TestTradingCalendarRejectsMismatchedProviderSourceAndContinues(t *testing.T) {
	mismatchedSnapshot := validTestTradingCalendar()
	mismatchedSnapshot.Source = "spoofed-source"
	fallbackSnapshot := validTestTradingCalendar()
	fallbackSnapshot.Source = "calendar-fallback"
	preferred := &testTradingCalendarProvider{name: "calendar-preferred", snapshot: mismatchedSnapshot}
	fallback := &testTradingCalendarProvider{name: "calendar-fallback", snapshot: fallbackSnapshot}
	svc := NewWithCapabilities([]provider.NamedProvider{preferred, fallback}, nil, nil,
		cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{preferred, fallback})

	got, hit, err := svc.TradingCalendar(context.Background(), "2026-10-22", "2026-10-24")
	if err != nil || hit || got == nil || got.Source != "calendar-fallback" {
		t.Fatalf("mismatched trading-calendar source must be rejected: hit=%v got=%+v err=%v", hit, got, err)
	}
	if preferred.calls != 1 || fallback.calls != 1 {
		t.Fatalf("expected both configured providers to be queried, calls=%d/%d", preferred.calls, fallback.calls)
	}
}

func TestTrimTradingCalendarSnapshotToRange(t *testing.T) {
	wide := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: "2026-11-07", EndDate: "2026-12-06",
		TotalDays: 30, TradingDays: 21,
		Source: "baostock", SourceVersion: "baostock-query-trade-dates-v1",
		FetchedAt:      time.Date(2026, 12, 6, 3, 51, 41, 0, time.UTC),
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		CalendarRef:    "tc_ref",
		Items: []model.TradingCalendarDay{
			{Date: "2026-11-07", IsTradingDay: false},
			{Date: "2026-11-08", IsTradingDay: false},
			{Date: "2026-11-09", IsTradingDay: true},
			{Date: "2026-11-10", IsTradingDay: true},
			{Date: "2026-11-11", IsTradingDay: true},
		},
	}
	got := trimTradingCalendarSnapshotToRange(wide, "2026-11-09", "2026-11-10")
	if got == nil {
		t.Fatal("trimTradingCalendarSnapshotToRange returned nil")
	}
	if got.StartDate != "2026-11-09" || got.EndDate != "2026-11-10" {
		t.Fatalf("trimmed range = %s..%s, want 2026-11-09..2026-11-10", got.StartDate, got.EndDate)
	}
	if got.TotalDays != 2 || got.TradingDays != 2 || len(got.Items) != 2 {
		t.Fatalf("trimmed counts = total %d / trading %d / items %d, want 2/2/2", got.TotalDays, got.TradingDays, len(got.Items))
	}
	if got.Items[0].Date != "2026-11-09" || got.Items[1].Date != "2026-11-10" {
		t.Fatalf("trimmed items dates = %v", got.Items)
	}
	if got.Market != "cn_a_share" || got.Source != "baostock" || got.CalendarRef != "tc_ref" ||
		got.QualityStatus != model.QualityDegraded || len(got.QualityReasons) != 1 {
		t.Fatalf("trimming must preserve metadata: %+v", got)
	}
}

// latestTradingDayOnOrBefore 必须把周末/节假日上界收敛到最近交易日，
// 不得要求不复权 Provider 返回非交易日 K 线。
func TestLatestTradingDayOnOrBeforeSkipsNonTradingEndDate(t *testing.T) {
	clock := fixedClock{at: time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)}
	calendarProvider := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	got, err := svc.latestTradingDayOnOrBefore(context.Background(), "2026-12-06")
	if err != nil {
		t.Fatalf("latestTradingDayOnOrBefore() error = %v", err)
	}
	if got != "2026-12-04" {
		t.Fatalf("latestTradingDayOnOrBefore() = %q, want 2026-12-04", got)
	}
}

func TestBuildAppTradingCalendarSnapshotPreservesImmutableReferenceAndTradingDates(t *testing.T) {
	observedAt := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	snapshot := &model.TradingCalendarSnapshot{
		StartDate:        "2026-12-24", EndDate: "2026-12-26",
		TotalDays:        3, TradingDays: 2,
		Items:            []model.TradingCalendarDay{
			{Date: "2026-12-24", IsTradingDay: true},
			{Date: "2026-12-25", IsTradingDay: false},
			{Date: "2026-12-26", IsTradingDay: true},
		},
		CalendarRef:      "data_calendar:sha256:test",
		QualityStatus:    model.QualityValid,
		QualityReasons:   []string{"provider_timestamp_missing"},
		SystemObservedAt: &observedAt,
	}
	got, err := buildAppTradingCalendarSnapshot(snapshot)
	if err != nil {
		t.Fatalf("build app trading calendar: %v", err)
	}
	if got.CalendarRef != snapshot.CalendarRef || got.StartDate != snapshot.StartDate || got.EndDate != snapshot.EndDate {
		t.Fatalf("calendar identity/reference was not preserved: %+v", got)
	}
	if len(got.TradingDates) != 2 || got.TradingDates[0] != "2026-12-24" || got.TradingDates[1] != "2026-12-26" {
		t.Fatalf("only explicit trading dates should be returned in source order: %+v", got.TradingDates)
	}
	if got.QualityStatus != app.QualityValid || len(got.QualityReasons) != 1 ||
		got.SystemObservedAt == nil || !got.SystemObservedAt.Equal(observedAt) {
		t.Fatalf("calendar quality/audit metadata was not preserved: %+v", got)
	}
}

func TestBuildAppTradingCalendarSnapshotRejectsMissingImmutableReference(t *testing.T) {
	if _, err := buildAppTradingCalendarSnapshot(&model.TradingCalendarSnapshot{}); err == nil {
		t.Fatal("PIT research calendar must carry an immutable reference")
	}
}
