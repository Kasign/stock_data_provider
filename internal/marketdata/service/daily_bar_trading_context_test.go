package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func dailyBarContextStatus(date, listingDate string, listingKnown bool, suspension model.SuspensionStatus) *model.SecurityTradingStatusSnapshot {
	return &model.SecurityTradingStatusSnapshot{
		TradeDate: date, ListingDate: listingDate, ListingStatusKnown: listingKnown,
		TradingDayKnown: true, IsTradingDay: true, SuspensionStatus: suspension,
	}
}

func hasDailyBarContextReason(reasons []string, expected string) bool {
	for _, reason := range reasons {
		if reason == expected {
			return true
		}
	}
	return false
}

func TestAssessDailyBarTradingContextDistinguishesMissingSuspendedAndPreListing(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{QualityStatus: model.QualityValid, Items: []model.TradingCalendarDay{
		{Date: "2026-10-20", IsTradingDay: true},
		{Date: "2026-10-21", IsTradingDay: true},
		{Date: "2026-10-22", IsTradingDay: false},
		{Date: "2026-10-23", IsTradingDay: true},
	}}
	statuses := map[string]*model.SecurityTradingStatusSnapshot{
		"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-21", true, model.SuspensionStatusNoEvent),
		"2026-10-21": dailyBarContextStatus("2026-10-21", "2026-10-21", true, model.SuspensionStatusSuspended),
		"2026-10-23": dailyBarContextStatus("2026-10-23", "2026-10-21", true, model.SuspensionStatusNoEvent),
	}
	result := assessDailyBarTradingContext(calendar, nil, statuses, nil)
	if result.QualityStatus != model.QualityDegraded {
		t.Fatalf("confirmed missing bar should degrade quality, got %s", result.QualityStatus)
	}
	if !hasDailyBarContextReason(result.Reasons, "daily_bar_excluded_before_listing:2026-10-20") ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_excluded_suspended:2026-10-21") ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_missing_on_confirmed_trading_day:2026-10-23") {
		t.Fatalf("expected distinct pre-listing, suspension and missing-bar reasons, got %v", result.Reasons)
	}
}

func TestAssessDailyBarTradingContextDoesNotTrustListingDateWhenStatusUnknown(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		QualityStatus: model.QualityValid,
		Items:         []model.TradingCalendarDay{{Date: "2026-10-20", IsTradingDay: true}},
	}
	status := dailyBarContextStatus("2026-10-20", "2026-10-21", false, model.SuspensionStatusSuspended)
	result := assessDailyBarTradingContext(calendar, nil,
		map[string]*model.SecurityTradingStatusSnapshot{"2026-10-20": status}, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_listing_status_unknown:2026-10-20") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_excluded_before_listing:2026-10-20") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_excluded_suspended:2026-10-20") {
		t.Fatalf("unverified listing date must not support exclusion or suspension classification: %+v", result)
	}
}

func TestAssessDailyBarTradingContextKeepsUnknownStateNotComparable(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{Items: []model.TradingCalendarDay{
		{Date: "2026-10-20", IsTradingDay: true},
		{Date: "2026-10-21", IsTradingDay: true},
	}}
	result := assessDailyBarTradingContext(calendar, nil,
		map[string]*model.SecurityTradingStatusSnapshot{
			"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusUnknown),
		},
		map[string]error{"2026-10-21": errors.New("provider timeout")})
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_suspension_status_unknown:2026-10-20") ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_unavailable:2026-10-21") {
		t.Fatalf("unknown states must remain not-comparable, got %+v", result)
	}
}

func TestAssessDailyBarTradingContextAcceptsNonTradingDayAndReturnedBar(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{QualityStatus: model.QualityValid, Items: []model.TradingCalendarDay{
		{Date: "2026-10-20", IsTradingDay: true},
		{Date: "2026-10-21", IsTradingDay: false},
	}}
	result := assessDailyBarTradingContext(calendar, []model.DailyBar{{TradeDate: "2026-10-20"}}, nil, nil)
	if result.QualityStatus != model.QualityValid || len(result.Reasons) != 0 {
		t.Fatalf("present bar and explicit non-trading day should pass context check, got %+v", result)
	}
}

func TestAssessDailyBarTradingContextFlagsBarOnNonTradingDate(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{QualityStatus: model.QualityValid, Items: []model.TradingCalendarDay{
		{Date: "2026-10-20", IsTradingDay: false},
	}}
	result := assessDailyBarTradingContext(calendar, []model.DailyBar{{TradeDate: "2026-10-20"}}, nil, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_returned_on_non_trading_date:2026-10-20") {
		t.Fatalf("bar on non-trading date must be reported, got %+v", result)
	}
}

func TestAssessDailyBarTradingContextDoesNotExcludeMissingBarDuringIntradaySuspension(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{QualityStatus: model.QualityValid, Items: []model.TradingCalendarDay{
		{Date: "2026-10-20", IsTradingDay: true},
	}}
	statuses := map[string]*model.SecurityTradingStatusSnapshot{
		"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusIntraday),
	}
	result := assessDailyBarTradingContext(calendar, nil, statuses, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_missing_during_intraday_suspension:2026-10-20") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_excluded_suspended:2026-10-20") {
		t.Fatalf("intraday suspension must not mask a missing full-day bar: %+v", result)
	}
}

func TestAssessDailyBarTradingContextDoesNotPromoteNonValidSecurityStatusQuality(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		QualityStatus: model.QualityValid,
		Items:         []model.TradingCalendarDay{{Date: "2026-10-20", IsTradingDay: true}},
	}
	for _, quality := range []model.QualityStatus{model.QualityDegraded, model.QualityUnknown} {
		t.Run(string(quality), func(t *testing.T) {
			status := dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent)
			status.QualityStatus = quality
			result := assessDailyBarTradingContext(calendar, nil,
				map[string]*model.SecurityTradingStatusSnapshot{"2026-10-20": status}, nil)
			if result.QualityStatus != model.QualityDegraded ||
				!hasDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_quality_not_valid:2026-10-20") {
				t.Fatalf("non-valid security-status evidence must not produce valid context: %+v", result)
			}
			if !hasDailyBarContextReason(result.Reasons, "daily_bar_missing_on_confirmed_trading_day:2026-10-20") {
				t.Fatalf("field-level evidence should remain visible without promoting overall quality: %+v", result)
			}
		})
	}
}

func TestAssessDailyBarTradingContextMissingCalendarIsUnknown(t *testing.T) {
	result := assessDailyBarTradingContext(nil, nil, nil, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_unavailable") {
		t.Fatalf("missing calendar must not be interpreted as a clean result, got %+v", result)
	}
}

func TestAssessDailyBarTradingContextDoesNotUseConflictingCalendarToConfirmMissingBars(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		QualityReasons: []string{"provider_trading_calendar_sources_disagree"},
		Items:          []model.TradingCalendarDay{{Date: "2026-10-20", IsTradingDay: true}},
	}
	statuses := map[string]*model.SecurityTradingStatusSnapshot{
		"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent),
	}
	result := assessDailyBarTradingContext(calendar, nil, statuses, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_sources_disagree") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_missing_on_confirmed_trading_day:2026-10-20") {
		t.Fatalf("conflicting calendar must not confirm provider missing data: %+v", result)
	}
}

func TestAssessDailyBarTradingContextDegradedCalendarDoesNotConfirmMissingBars(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_returns_trading_days_only_non_trading_dates_inferred"},
		Items:          []model.TradingCalendarDay{{Date: "2026-10-20", IsTradingDay: true}},
	}
	statuses := map[string]*model.SecurityTradingStatusSnapshot{
		"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent),
	}
	result := assessDailyBarTradingContext(calendar, nil, statuses, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_degraded") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_missing_on_confirmed_trading_day:2026-10-20") {
		t.Fatalf("degraded calendar must not confirm a missing bar: %+v", result)
	}
}

func TestAssessDailyBarTradingContextHistoricalCalendarTimestampGapIsWarningOnly(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		StartDate: "2025-07-07", EndDate: "2025-07-07",
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		Items:          []model.TradingCalendarDay{{Date: "2025-07-07", IsTradingDay: true}},
	}
	result := assessDailyBarTradingContext(calendar, []model.DailyBar{{TradeDate: "2025-07-07"}}, nil, nil)
	if result.QualityStatus != model.QualityValid ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_snapshot_time_unverified") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_degraded") {
		t.Fatalf("historical date coverage must remain usable while exposing missing source timestamp: %+v", result)
	}
}

func TestAssessDailyBarTradingContextCurrentCalendarTimestampGapDegrades(t *testing.T) {
	today := time.Now().In(marketLocation()).Format("2006-01-02")
	calendar := &model.TradingCalendarSnapshot{
		StartDate: today, EndDate: today,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		Items:          []model.TradingCalendarDay{{Date: today, IsTradingDay: true}},
	}
	result := assessDailyBarTradingContext(calendar, []model.DailyBar{{TradeDate: today}}, nil, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_degraded") {
		t.Fatalf("current calendar without source timestamp must remain degraded: %+v", result)
	}
}

func TestAssessDailyBarTradingContextHistoricalCalendarInferenceStillDegrades(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		StartDate: "2025-07-07", EndDate: "2025-07-07",
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_returns_trading_days_only_non_trading_dates_inferred"},
		Items:          []model.TradingCalendarDay{{Date: "2025-07-07", IsTradingDay: true}},
	}
	result := assessDailyBarTradingContext(calendar, []model.DailyBar{{TradeDate: "2025-07-07"}}, nil, nil)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_degraded") {
		t.Fatalf("inferred historical calendar dates must remain degraded: %+v", result)
	}
}

func TestDailyBarContextCacheDeduplicatesConcurrentSecurityStatusReads(t *testing.T) {
	ctx := withDailyBarContextCache(context.Background(), 2)
	var calls atomic.Int32
	loader := func(context.Context) (*model.SecurityTradingStatusSnapshot, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent), nil
	}
	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			status, err := loadDailyBarContextSecurityStatus(ctx, "600519.SH", "2026-10-20", loader)
			if err == nil && (status == nil || status.TradeDate != "2026-10-20") {
				err = errors.New("cached security status is invalid")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("same symbol/date should be loaded once across concurrent jobs, got %d calls", got)
	}
}

func TestDailyBarContextCacheStopsAtRunBudget(t *testing.T) {
	ctx := withDailyBarContextCache(context.Background(), 1)
	loader := func(_ context.Context) (*model.SecurityTradingStatusSnapshot, error) {
		return dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent), nil
	}
	if _, err := loadDailyBarContextSecurityStatus(ctx, "600519.SH", "2026-10-20", loader); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDailyBarContextSecurityStatus(ctx, "600519.SH", "2026-10-21", loader); !errors.Is(err, errDailyBarContextStatusBudgetExceeded) {
		t.Fatalf("lookup beyond the per-run budget must be explicit, got %v", err)
	}
}

func TestAssessDailyBarTradingContextMarksBudgetExhaustionNotComparable(t *testing.T) {
	calendar := &model.TradingCalendarSnapshot{
		QualityStatus: model.QualityValid,
		Items: []model.TradingCalendarDay{
			{Date: "2026-10-20", IsTradingDay: true},
			{Date: "2026-10-21", IsTradingDay: true},
		},
	}
	statuses := map[string]*model.SecurityTradingStatusSnapshot{
		"2026-10-20": dailyBarContextStatus("2026-10-20", "2026-10-01", true, model.SuspensionStatusNoEvent),
	}
	statusErrors := map[string]error{"2026-10-21": errDailyBarContextStatusBudgetExceeded}
	result := assessDailyBarTradingContext(calendar, nil, statuses, statusErrors)
	if result.QualityStatus != model.QualityDegraded ||
		!hasDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_budget_exceeded:2026-10-21") ||
		hasDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_unavailable:2026-10-21") {
		t.Fatalf("budget exhaustion must remain explicit and not-comparable: %+v", result)
	}
}

func TestExemptHistoricalCalendarTimestampOnlyGapAllowsToday(t *testing.T) {
	today := time.Now().In(marketLocation()).Format("2006-01-02")
	calendar := &model.TradingCalendarSnapshot{
		StartDate: today, EndDate: today,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		CalendarRef:    "tc_ref",
	}
	evidence := &DailyBarCoverageEvidence{CalendarQualityStatus: model.QualityDegraded}
	exemptHistoricalCalendarTimestampOnlyGap(evidence, calendar)
	if evidence.CalendarQualityStatus != model.QualityValid {
		t.Fatalf("today's timestamp-only calendar gap must be exempted in Close Series gating, got %q", evidence.CalendarQualityStatus)
	}
	if !hasDailyBarContextReason(evidence.Warnings, "daily_bar_coverage_calendar_snapshot_time_unverified") {
		t.Fatalf("exemption must retain the unverified-time warning, got %v", evidence.Warnings)
	}
}

func TestExemptHistoricalCalendarTimestampOnlyGapRejectsFuture(t *testing.T) {
	tomorrow := time.Now().In(marketLocation()).AddDate(0, 0, 1).Format("2006-01-02")
	calendar := &model.TradingCalendarSnapshot{
		StartDate: tomorrow, EndDate: tomorrow,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		CalendarRef:    "tc_ref",
	}
	evidence := &DailyBarCoverageEvidence{CalendarQualityStatus: model.QualityDegraded}
	exemptHistoricalCalendarTimestampOnlyGap(evidence, calendar)
	if evidence.CalendarQualityStatus != model.QualityDegraded {
		t.Fatalf("future calendar must not be exempted, got %q", evidence.CalendarQualityStatus)
	}
}

// 修复回归：coverage 证据里的"降级 warning"判断，必须与 exemptHistoricalCalendarTimestampOnlyGap
// 的豁免判断使用同一个边界语义（都允许今天）。若这里误用严格版，今天的"仅缺发布时间戳"日历会被
// 加上 daily_bar_coverage_uses_degraded_trading_calendar，导致 reader 层看到该 warning 后再次把
// 日历降级回 degraded，豁免彻底失效（这正是 calendar_quality_invalid 复发的原因）。
func TestHistoricalCalendarTimestampOnlyDegradationIncludingTodayAllowsToday(t *testing.T) {
	today := time.Now().In(marketLocation()).Format("2006-01-02")
	calendar := &model.TradingCalendarSnapshot{
		StartDate: today, EndDate: today,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
	}
	if !historicalCalendarTimestampOnlyDegradationIncludingToday(calendar) {
		t.Fatalf("today's timestamp-only calendar must satisfy the IncludingToday boundary used by both warning and exemption")
	}
	if historicalCalendarTimestampOnlyDegradation(calendar) {
		t.Fatalf("strict boundary must still reject today, so the two boundaries stay distinct")
	}
}
