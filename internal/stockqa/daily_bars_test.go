package stockqa

import (
	"context"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

func dailyBarsPlan(asOf, systemAsOf time.Time, windowFrom *time.Time, mode AnalysisTimeMode) QuestionPlan {
	return QuestionPlan{
		Domains:        []DataDomain{DomainDailyBars},
		Security:       &SecurityRef{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH", Source: "eastmoney"},
		DailyBarsLimit: 120,
		AnalysisTime:   AnalysisTime{
			SystemAsOf: systemAsOf.UTC(),
			AsOf:       asOf.UTC(),
			WindowFrom: windowFrom,
			Mode:       mode,
		},
	}
}

func TestBuildDailyBarsQueryUsesAnalysisTimeAndConfiguredAdjustment(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	windowFrom := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC) // 北京时间 12 月 16 日 00:00
	plan := dailyBarsPlan(systemAsOf, systemAsOf, &windowFrom, AnalysisTimeLookback)

	query, err := BuildDailyBarsQuery(plan, marketdataapp.AdjustmentForward)
	if err != nil {
		t.Fatalf("BuildDailyBarsQuery() error = %v", err)
	}
	if query.Symbol != "600519.SH" || query.StartDate != "2026-12-16" || query.EndDate != "2026-12-18" {
		t.Fatalf("query identity/range = %+v", query)
	}
	if query.Limit != 120 || query.AdjustmentBasis != marketdataapp.AdjustmentForward {
		t.Fatalf("query limit/adjustment = %+v", query)
	}
	if query.SystemObservedAtCutoff == nil || !query.SystemObservedAtCutoff.Equal(systemAsOf) {
		t.Fatalf("query cutoff = %v, want %v", query.SystemObservedAtCutoff, systemAsOf)
	}
}

func TestBuildDailyBarsQueryKeepsUnspecifiedStartDateEmpty(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	asOf := time.Date(2026, 12, 11, 15, 59, 59, 999999999, time.UTC)
	plan := dailyBarsPlan(asOf, systemAsOf, nil, AnalysisTimeDate)

	query, err := BuildDailyBarsQuery(plan, marketdataapp.AdjustmentForward)
	if err != nil {
		t.Fatalf("BuildDailyBarsQuery() error = %v", err)
	}
	if query.StartDate != "" || query.EndDate != "2026-12-11" {
		t.Fatalf("query date range = %q..%q, want empty..2026-12-11", query.StartDate, query.EndDate)
	}
	if query.SystemObservedAtCutoff == nil || !query.SystemObservedAtCutoff.Equal(asOf) {
		t.Fatalf("query cutoff = %v, want historical AsOf %v", query.SystemObservedAtCutoff, asOf)
	}
}

func TestBuildDailyBarsQueryRejectsUnknownAdjustmentAndWrongDomain(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	plan := dailyBarsPlan(now, now, nil, AnalysisTimeCurrent)
	if _, err := BuildDailyBarsQuery(plan, marketdataapp.AdjustmentUnknown); err == nil {
		t.Fatal("unknown adjustment basis unexpectedly accepted")
	}
	plan.Domains = []DataDomain{DomainQuote}
	if _, err := BuildDailyBarsQuery(plan, marketdataapp.AdjustmentForward); err == nil {
		t.Fatal("non-daily-bars plan unexpectedly accepted")
	}
}

type stubDailyBarsReader struct {
	snapshot marketdataapp.DailyBarsSnapshot
	err      error
	query    marketdataapp.DailyBarsQuery
}

func (r *stubDailyBarsReader) GetDailyBars(_ context.Context, query marketdataapp.DailyBarsQuery) (marketdataapp.DailyBarsSnapshot, error) {
	r.query = query
	return r.snapshot, r.err
}

func TestReadDailyBarsPreservesDataSnapshotAndValidatesCutoff(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	plan := dailyBarsPlan(now, now, nil, AnalysisTimeCurrent)
	cutoff := now
	reader := &stubDailyBarsReader{
		snapshot: marketdataapp.DailyBarsSnapshot{
			Symbol:        "600519.SH", Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentForward, SystemObservedAtCutoff: &cutoff,
			QualityStatus: marketdataapp.QualityDegraded,
			Warnings:      []string{"daily_bar_coverage_explicit_range_required_for_calendar_ref"},
			Bars:          []marketdataapp.DailyBar{{
				Symbol:          "600519.SH", TradeDate: "2026-12-18", Source: "tushare", SourceVersion: "api-v1",
				AdjustmentBasis: marketdataapp.AdjustmentForward, QualityStatus: marketdataapp.QualityValid,
			}},
		},
	}

	result, err := ReadDailyBars(context.Background(), reader, plan, marketdataapp.AdjustmentForward)
	if err != nil {
		t.Fatalf("ReadDailyBars() error = %v", err)
	}
	if result.Snapshot.QualityStatus != marketdataapp.QualityDegraded || len(result.Snapshot.Warnings) != 1 {
		t.Fatalf("Data quality diagnostics were not preserved: %+v", result.Snapshot)
	}
	if reader.query.SystemObservedAtCutoff == nil || !reader.query.SystemObservedAtCutoff.Equal(now) {
		t.Fatalf("reader query cutoff = %v, want %v", reader.query.SystemObservedAtCutoff, now)
	}

	reader.snapshot.SystemObservedAtCutoff = nil
	if _, err := ReadDailyBars(context.Background(), reader, plan, marketdataapp.AdjustmentForward); err == nil {
		t.Fatal("snapshot without PIT cutoff unexpectedly accepted")
	}
}

func TestReadDailyBarsRejectsMismatchedAdjustmentBasis(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	plan := dailyBarsPlan(now, now, nil, AnalysisTimeCurrent)
	cutoff := now

	t.Run("snapshot", func(t *testing.T) {
		reader := &stubDailyBarsReader{snapshot: marketdataapp.DailyBarsSnapshot{
			Symbol:                 "600519.SH", Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentBackward,
			SystemObservedAtCutoff: &cutoff,
		}}
		if _, err := ReadDailyBars(context.Background(), reader, plan, marketdataapp.AdjustmentForward); err == nil {
			t.Fatal("snapshot with mismatched adjustment basis unexpectedly accepted")
		}
	})

	t.Run("bar", func(t *testing.T) {
		reader := &stubDailyBarsReader{snapshot: marketdataapp.DailyBarsSnapshot{
			Symbol:                 "600519.SH", Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentForward,
			SystemObservedAtCutoff: &cutoff,
			Bars:                   []marketdataapp.DailyBar{{
				Symbol:          "600519.SH", TradeDate: "2026-12-18",
				AdjustmentBasis: marketdataapp.AdjustmentBackward,
			}},
		}}
		if _, err := ReadDailyBars(context.Background(), reader, plan, marketdataapp.AdjustmentForward); err == nil {
			t.Fatal("bar with mismatched adjustment basis unexpectedly accepted")
		}
	})
}

func TestReadDailyBarsRejectsOutOfRangeBar(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	plan := dailyBarsPlan(now, now, nil, AnalysisTimeCurrent)
	cutoff := now
	reader := &stubDailyBarsReader{
		snapshot: marketdataapp.DailyBarsSnapshot{
			Symbol: "600519.SH", Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentForward, SystemObservedAtCutoff: &cutoff,
			Bars:   []marketdataapp.DailyBar{{
				Symbol:          "600519.SH", TradeDate: "2026-12-19", Source: "tushare", SourceVersion: "api-v1",
				AdjustmentBasis: marketdataapp.AdjustmentForward,
			}},
		},
	}
	if _, err := ReadDailyBars(context.Background(), reader, plan, marketdataapp.AdjustmentForward); err == nil {
		t.Fatal("bar after the requested business date unexpectedly accepted")
	}
}
