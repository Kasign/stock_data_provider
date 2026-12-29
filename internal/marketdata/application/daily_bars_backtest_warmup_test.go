package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

type backtestWarmupReaderFake struct {
	calendarCalls  int
	calendarErr    error
	tradingDates   []string
	maxTradingDays int
	barQuery       app.DailyBarsQuery
	cutoff         time.Time
}

func (f *backtestWarmupReaderFake) GetTradingCalendarAsOf(_ context.Context, startDate, endDate string, _ time.Time) (app.TradingCalendarSnapshot, error) {
	f.calendarCalls++
	if f.calendarErr != nil {
		return app.TradingCalendarSnapshot{}, f.calendarErr
	}
	start, _ := time.Parse("2006-01-02", startDate)
	end, _ := time.Parse("2006-01-02", endDate)
	span := int(end.Sub(start).Hours()/24) + 1
	count := 10
	if span > 45 {
		count = 20
	}
	if f.maxTradingDays > 0 && count > f.maxTradingDays {
		count = f.maxTradingDays
	}
	dates := make([]string, 0, count)
	for day := end; !day.Before(start) && len(dates) < count; day = day.AddDate(0, 0, -1) {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			dates = append(dates, day.Format("2006-01-02"))
		}
	}
	for left, right := 0, len(dates)-1; left < right; left, right = left+1, right-1 {
		dates[left], dates[right] = dates[right], dates[left]
	}
	f.tradingDates = dates
	return app.TradingCalendarSnapshot{
		CalendarRef: "calendar-selection-ref", StartDate: startDate, EndDate: endDate,
		QualityStatus: app.QualityValid, QualityReasons: []string{},
		TradingDates: dates,
	}, nil
}

func (f *backtestWarmupReaderFake) GetDailyBarsV2(_ context.Context, query app.DailyBarsQuery) (app.DailyBarsV2Snapshot, error) {
	f.barQuery = query
	bars := make([]app.DailyBar, 0, len(f.tradingDates))
	for index, date := range f.tradingDates {
		open := fmt.Sprintf("%d.00", index+10)
		high := fmt.Sprintf("%d.00", index+11)
		low := fmt.Sprintf("%d.00", index+9)
		closeValue := fmt.Sprintf("%d.00", index+10)
		bars = append(bars, app.DailyBar{
			Symbol: query.Symbol, TradeDate: date, Period: "1d",
			AdjustmentBasis: app.AdjustmentNone, Source: "eastmoney",
			SourceVersion: "eastmoney-stock-api-v1", NormalizationVersion: "4",
			FetchedAt: f.cutoff.Add(-time.Hour), NormalizedAt: f.cutoff.Add(-time.Minute),
			QualityStatus: app.QualityValid,
			ExactValues: &app.DailyBarExactValues{
				Open: open, High: high, Low: low, Close: closeValue,
				OpenEvidence: warmupEvidence(open), HighEvidence: warmupEvidence(high),
				LowEvidence: warmupEvidence(low), CloseEvidence: warmupEvidence(closeValue),
			},
		})
	}
	calendarRef := "calendar-coverage-ref"
	minimumRequired := (len(f.tradingDates)*65 + 99) / 100
	return app.DailyBarsV2Snapshot{
		Symbol: query.Symbol, Interval: "1d", AdjustmentBasis: app.AdjustmentNone,
		QualityStatus: app.QualityValid, SystemObservedAtCutoff: &f.cutoff,
		TradingCalendarRef: &calendarRef,
		CoverageEvidence: app.DailyBarCoverageEvidence{
			CalendarQualityStatus: app.QualityValid, ExpectedTradingDays: len(f.tradingDates),
			MinimumRequiredBars: minimumRequired, CoverageBasis: "exchange_calendar",
			CoverageSufficient: len(bars) >= minimumRequired, Warnings: []string{},
		},
		Bars: bars,
	}, nil
}

func warmupEvidence(value string) *app.DailyBarDecimalEvidence {
	digits := 0
	for index := range value {
		if value[index] == '.' {
			digits = len(value) - index - 1
			break
		}
	}
	return &app.DailyBarDecimalEvidence{
		EvidenceKind: "observed_token", SourceToken: value, SourceFractionDigits: &digits,
	}
}

func TestDailyBarsBacktestSnapshotCreatorFindsRecent20PITTradingDays(t *testing.T) {
	cutoff := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	reader := &backtestWarmupReaderFake{cutoff: cutoff}
	creator := &DailyBarsBacktestSnapshotCreator{reader: reader, calendarReader: reader}
	query := app.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-01", EndDate: "2026-12-29",
		Limit: 100, AdjustmentBasis: app.AdjustmentNone,
		SystemObservedAtCutoff: &cutoff, AllowedProviderCodes: []string{"eastmoney"},
	}

	warmup := creator.buildWarmup(context.Background(), query, "2026-12-29")
	if warmup.Status != "available" || len(warmup.TradingDates) != 20 ||
		len(warmup.Bars) != 20 || warmup.TradingCalendarRef != "calendar-selection-ref" ||
		warmup.CoverageTradingCalendarRef != "calendar-coverage-ref" {
		t.Fatalf("expected complete PIT warm-up with separate calendar evidence: %+v", warmup)
	}
	if reader.calendarCalls != 2 {
		t.Fatalf("calendar search calls = %d, want progressive expansion to 90 days", reader.calendarCalls)
	}
	if warmup.StartDate <= query.StartDate || warmup.EndDate >= "2026-12-29" {
		t.Fatalf("warm-up must precede the first actual backtest bar, not the request start: %+v", warmup)
	}
	if reader.barQuery.Limit != 20 || reader.barQuery.StartDate != warmup.StartDate ||
		reader.barQuery.EndDate != warmup.EndDate ||
		!reader.barQuery.SystemObservedAtCutoff.Equal(cutoff) ||
		len(reader.barQuery.AllowedProviderCodes) != 1 {
		t.Fatalf("warm-up bars query did not preserve the exact selected PIT range and policy: %+v", reader.barQuery)
	}
}

func TestDailyBarsBacktestSnapshotCreatorKeepsPartialWarmupBelowCoverageThreshold(t *testing.T) {
	cutoff := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	reader := &backtestWarmupReaderFake{cutoff: cutoff, maxTradingDays: 10}
	creator := &DailyBarsBacktestSnapshotCreator{reader: reader, calendarReader: reader}
	query := app.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-12-29", EndDate: "2026-12-29",
		Limit: 100, AdjustmentBasis: app.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	warmup := creator.buildWarmup(context.Background(), query, "2026-12-29")
	if warmup.Status != "insufficient" || len(warmup.TradingDates) != 10 || len(warmup.Bars) != 10 {
		t.Fatalf("partial warm-up should retain usable bars while reporting insufficient history: %+v", warmup)
	}
	if reader.barQuery.Limit != 10 {
		t.Fatalf("partial warm-up read must keep its actual selected-day limit, got %d", reader.barQuery.Limit)
	}
}

func TestDailyBarsBacktestSnapshotCreatorRecordsMissingFormalTradingDays(t *testing.T) {
	cutoff := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	reader := &backtestWarmupReaderFake{cutoff: cutoff}
	creator := &DailyBarsBacktestSnapshotCreator{reader: reader, calendarReader: reader}
	payload := &app.DailyBarsBacktestPayload{
		TradingCalendarRef: "calendar-selection-ref",
		QualityStatus:      app.QualityValid,
		Warnings:           []string{},
		Bars: []app.DailyBarsBacktestBar{
			{TradeDate: "2026-01-01"},
			{TradeDate: "2026-01-05"},
		},
		ExcludedBars: []app.DailyBarsBacktestExcludedBar{},
	}
	query := app.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-01-01", EndDate: "2026-01-05",
		Limit: 100, AdjustmentBasis: app.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	creator.recordMissingFormalTradingDays(context.Background(), query, payload)
	if payload.QualityStatus != app.QualityDegraded || len(payload.ExcludedBars) != 1 ||
		payload.ExcludedBars[0].TradeDate != "2026-01-02" ||
		payload.ExcludedBars[0].Reason != "missing_trading_day_bar_absent" {
		t.Fatalf("missing formal trading day must be recorded and degrade the snapshot: %+v", payload)
	}
}

func TestDailyBarsBacktestSnapshotCreatorDegradesWhenCalendarUnavailable(t *testing.T) {
	cutoff := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	reader := &backtestWarmupReaderFake{cutoff: cutoff, calendarErr: errors.New("calendar unavailable")}
	creator := &DailyBarsBacktestSnapshotCreator{reader: reader, calendarReader: reader}
	query := app.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-12-29", EndDate: "2026-12-29",
		Limit: 100, AdjustmentBasis: app.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	warmup := creator.buildWarmup(context.Background(), query, "2026-12-29")
	if warmup.Status != "unavailable" || len(warmup.Bars) != 0 || len(warmup.TradingDates) != 0 ||
		len(warmup.Warnings) == 0 {
		t.Fatalf("missing calendar must leave warm-up unavailable without blocking formal bars: %+v", warmup)
	}
}
