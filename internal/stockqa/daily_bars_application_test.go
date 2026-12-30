package stockqa

import (
	"context"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

func TestDailyBarsApplicationUsesConfiguredAdjustmentAndPreservesSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	cutoff := now
	reader := &stubDailyBarsReader{snapshot: marketdataapp.DailyBarsSnapshot{
		Symbol:        "600519.SH", Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentBackward, SystemObservedAtCutoff: &cutoff,
		QualityStatus: marketdataapp.QualityDegraded,
		Warnings:      []string{"daily_bar_coverage_explicit_range_required_for_calendar_ref"},
	}}
	application, err := NewDailyBarsApplication(reader, marketdataapp.AdjustmentBackward)
	if err != nil {
		t.Fatalf("NewDailyBarsApplication() error = %v", err)
	}
	result, err := application.ReadDailyBars(context.Background(), dailyBarsPlan(now, now, nil, AnalysisTimeCurrent))
	if err != nil {
		t.Fatalf("ReadDailyBars() error = %v", err)
	}
	if reader.query.AdjustmentBasis != marketdataapp.AdjustmentBackward {
		t.Fatalf("adjustment basis = %q, want backward_adjusted", reader.query.AdjustmentBasis)
	}
	if result.Snapshot.QualityStatus != marketdataapp.QualityDegraded || len(result.Snapshot.Warnings) != 1 {
		t.Fatalf("Data quality evidence was not preserved: %+v", result.Snapshot)
	}
}

func TestNewDailyBarsApplicationRejectsMissingReaderOrUnknownAdjustment(t *testing.T) {
	if _, err := NewDailyBarsApplication(nil, marketdataapp.AdjustmentForward); err == nil {
		t.Fatal("nil reader unexpectedly accepted")
	}
	if _, err := NewDailyBarsApplication(&stubDailyBarsReader{}, marketdataapp.AdjustmentUnknown); err == nil {
		t.Fatal("unknown adjustment unexpectedly accepted")
	}
}
