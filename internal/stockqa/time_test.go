package stockqa

import (
	"context"
	"errors"
	"testing"
	"time"

	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

type fixedTimeSource struct {
	now time.Time
	err error
}

func (f fixedTimeSource) NowUTC(context.Context) (time.Time, error) { return f.now, f.err }

func newFixedTimeService(t *testing.T, now time.Time) *platformtime.Service {
	t.Helper()
	service, err := platformtime.NewService(fixedTimeSource{now: now})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestResolveAnalysisTimeDefaultsToServerClock(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	got, err := ResolveAnalysisTime(context.Background(), newFixedTimeService(t, now), "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.SystemAsOf.Equal(now) || !got.AsOf.Equal(now) || got.Mode != AnalysisTimeCurrent {
		t.Fatalf("default time = %+v, want current server instant", got)
	}
}

func TestResolveAnalysisTimeUsesShanghaiCalendarAndEndOfDay(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC) // 北京时间 10:30
	service := newFixedTimeService(t, now)
	yesterday, err := ResolveAnalysisTime(context.Background(), service, "昨天")
	if err != nil {
		t.Fatal(err)
	}
	wantYesterday := time.Date(2026, 12, 17, 15, 59, 59, 999999999, time.UTC)
	if !yesterday.AsOf.Equal(wantYesterday) {
		t.Fatalf("yesterday AsOf = %s, want %s", yesterday.AsOf, wantYesterday)
	}
	historical, err := ResolveAnalysisTime(context.Background(), service, "2026-12-11")
	if err != nil {
		t.Fatal(err)
	}
	wantHistorical := time.Date(2026, 12, 11, 15, 59, 59, 999999999, time.UTC)
	if !historical.AsOf.Equal(wantHistorical) {
		t.Fatalf("historical AsOf = %s, want %s", historical.AsOf, wantHistorical)
	}
	today, err := ResolveAnalysisTime(context.Background(), service, "今天")
	if err != nil {
		t.Fatal(err)
	}
	if !today.AsOf.Equal(now) {
		t.Fatalf("today AsOf = %s, want current instant %s", today.AsOf, now)
	}
}

func TestResolveAnalysisTimeSupportsExplicitInstantAndLookback(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	service := newFixedTimeService(t, now)
	instant, err := ResolveAnalysisTime(context.Background(), service, "2026-12-17T12:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC); !instant.AsOf.Equal(want) {
		t.Fatalf("explicit instant = %s, want %s", instant.AsOf, want)
	}
	window, err := ResolveAnalysisTime(context.Background(), service, "近3天")
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	if window.WindowFrom == nil || !window.WindowFrom.Equal(wantStart) || !window.AsOf.Equal(now) {
		t.Fatalf("lookback window = %+v, want start %s and end %s", window, wantStart, now)
	}
	// 常见自然语言的一周表达统一为 7 个自然日，避免用户必须改写成数字格式。
	wantWeekStart := time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)
	for _, expression := range []string{"近一周", "最近一周", "过去一周", "近一周内", "最近7天", "最近 7 天"} {
		got, err := ResolveAnalysisTime(context.Background(), service, expression)
		if err != nil {
			t.Fatalf("ResolveAnalysisTime(%q): %v", expression, err)
		}
		if got.WindowFrom == nil || !got.WindowFrom.Equal(wantWeekStart) || !got.AsOf.Equal(now) {
			t.Fatalf("ResolveAnalysisTime(%q) = %+v, want start %s and end %s", expression, got, wantWeekStart, now)
		}
	}
	// 一年以上的自然日范围不应被额外限制；实际返回量仍由日线条数上限控制。
	longWindow, err := ResolveAnalysisTime(context.Background(), service, "近400天")
	if err != nil {
		t.Fatalf("400-day lookback should be accepted: %v", err)
	}
	if longWindow.WindowFrom == nil || longWindow.AsOf != now {
		t.Fatalf("400-day lookback = %+v, want a bounded window ending at %s", longWindow, now)
	}
}

func TestResolveAnalysisTimeRejectsFutureAndUnknownExpressions(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	service := newFixedTimeService(t, now)
	for _, expression := range []string{"2026-12-19", "2026-12-18T12:00:00+08:00", "上周三", "近10000天"} {
		if _, err := ResolveAnalysisTime(context.Background(), service, expression); !errors.Is(err, errInvalidTimeExpression) {
			t.Fatalf("ResolveAnalysisTime(%q) error = %v, want invalid-time classification", expression, err)
		}
	}
	if _, err := ResolveAnalysisTime(context.Background(), newFixedTimeService(t, time.Time{}), ""); err == nil {
		t.Fatal("zero server time unexpectedly accepted")
	}
	if _, err := ResolveAnalysisTime(context.Background(), newFixedTimeService(t, now), ""); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveAnalysisTime(context.Background(), failingTimeSource{}, "")
	if !errors.Is(err, errTimeDependencyFailure) {
		t.Fatalf("time source error = %v, want dependency-failure classification", err)
	}
}

type failingTimeSource struct{}

func (failingTimeSource) NowUTC(context.Context) (time.Time, error) {
	return time.Time{}, errors.New("clock unavailable")
}

func TestResolveAnalysisTimePreservesCancellationError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := ResolveAnalysisTime(ctx, cancelingTimeSource{cancel: cancel}, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ResolveAnalysisTime error = %v, want context.Canceled", err)
	}
}

type cancelingTimeSource struct {
	cancel context.CancelFunc
}

func (s cancelingTimeSource) NowUTC(context.Context) (time.Time, error) {
	s.cancel()
	return time.Time{}, context.Canceled
}

func TestResolveAnalysisTimePrioritizesCancellationOverClockError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := ResolveAnalysisTime(ctx, cancelingErrorTimeSource{cancel: cancel}, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ResolveAnalysisTime error = %v, want context.Canceled", err)
	}
}

type cancelingErrorTimeSource struct {
	cancel context.CancelFunc
}

func (s cancelingErrorTimeSource) NowUTC(context.Context) (time.Time, error) {
	s.cancel()
	return time.Time{}, errors.New("clock failed while cancelling")
}

func TestResolveAnalysisTimeRejectsCancellationAfterClockReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := ResolveAnalysisTime(ctx, cancelingSuccessfulTimeSource{cancel: cancel}, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ResolveAnalysisTime error = %v, want context.Canceled", err)
	}
}

type cancelingSuccessfulTimeSource struct {
	cancel context.CancelFunc
}

func (s cancelingSuccessfulTimeSource) NowUTC(context.Context) (time.Time, error) {
	s.cancel()
	return time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC), nil
}

func TestValidateAnalysisTimeRejectsNonUTCAndInvalidMode(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	nonUTC := AnalysisTime{
		SystemAsOf: now.In(time.FixedZone("UTC+8", 8*60*60)),
		AsOf:       now,
		Mode:       AnalysisTimeCurrent,
	}
	if err := ValidateAnalysisTime(nonUTC); err == nil {
		t.Fatal("non-UTC SystemAsOf unexpectedly accepted")
	}
	currentMismatch := AnalysisTime{SystemAsOf: now, AsOf: now.Add(-time.Second), Mode: AnalysisTimeCurrent}
	if err := ValidateAnalysisTime(currentMismatch); err == nil {
		t.Fatal("current mode with a different AsOf unexpectedly accepted")
	}
	invalidMode := AnalysisTime{SystemAsOf: now, AsOf: now, Mode: "client"}
	if err := ValidateAnalysisTime(invalidMode); err == nil {
		t.Fatal("unknown time mode unexpectedly accepted")
	}
	missingWindow := AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeLookback}
	if err := ValidateAnalysisTime(missingWindow); err == nil {
		t.Fatal("lookback mode without WindowFrom unexpectedly accepted")
	}
}

func TestValidateAnalysisTimeEnforcesCalendarDateAndLookbackSemantics(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	invalidDate := AnalysisTime{SystemAsOf: now, AsOf: now.Add(-time.Hour), Mode: AnalysisTimeDate}
	if err := ValidateAnalysisTime(invalidDate); err == nil {
		t.Fatal("date mode with an arbitrary intraday AsOf unexpectedly accepted")
	}

	validHistoricalDate := AnalysisTime{SystemAsOf: now, AsOf: time.Date(2026, 12, 17, 15, 59, 59, 999999999, time.UTC), Mode: AnalysisTimeDate}
	if err := ValidateAnalysisTime(validHistoricalDate); err != nil {
		t.Fatalf("historical date end-of-day rejected: %v", err)
	}

	nonMidnight := now.Add(-24 * time.Hour)
	invalidLookback := AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &nonMidnight, Mode: AnalysisTimeLookback}
	if err := ValidateAnalysisTime(invalidLookback); err == nil {
		t.Fatal("lookback with a non-midnight WindowFrom unexpectedly accepted")
	}

	longStart := time.Date(2025, 11, 13, 16, 0, 0, 0, time.UTC)
	longWindow := AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &longStart, Mode: AnalysisTimeLookback}
	if err := ValidateAnalysisTime(longWindow); err != nil {
		t.Fatalf("400-day lookback should be accepted: %v", err)
	}

	tooWideStart, err := platformtime.StartOfDay(now.AddDate(0, 0, -9999), marketTimezone)
	if err != nil {
		t.Fatal(err)
	}
	tooWide := AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &tooWideStart, Mode: AnalysisTimeLookback}
	if err := ValidateAnalysisTime(tooWide); err == nil {
		t.Fatal("lookback wider than 9999 natural days unexpectedly accepted")
	}
}

func TestValidateAnalysisTimeRejectsFutureAndReversedWindow(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	future := AnalysisTime{SystemAsOf: now, AsOf: now.Add(time.Second), Mode: AnalysisTimeInstant}
	if err := ValidateAnalysisTime(future); err == nil {
		t.Fatal("future AsOf unexpectedly accepted")
	}
	from := now.Add(time.Second)
	reversed := AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &from, Mode: AnalysisTimeLookback}
	if err := ValidateAnalysisTime(reversed); err == nil {
		t.Fatal("reversed time window unexpectedly accepted")
	}
}

func TestValidateAnalysisTimeAcceptsEquivalentZeroOffsetLocation(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.FixedZone("UTC+0", 0))
	value := AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeCurrent}
	if err := ValidateAnalysisTime(value); err != nil {
		t.Fatalf("zero-offset times must not depend on Location identity: %v", err)
	}
}
