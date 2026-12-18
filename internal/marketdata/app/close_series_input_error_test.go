package app

import (
	"errors"
	"testing"
	"time"
)

func closeSeriesInputTestQuery(cutoff time.Time) DailyBarsQuery {
	return DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-17",
		Limit: 1, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
}

func closeSeriesInputTestSnapshot(cutoff, observed time.Time) DailyBarsV2Snapshot {
	return DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{closeSeriesTestBar("2026-11-17", "43.49", "43.49", 2, cutoff, observed)},
	}
}

// TestBuildDailyBarsCloseSeriesInputClassifiesNotApplicableInputs 固定住"输入不可用"
// 的公开分类：每个缺口必须带唯一原因，供 Quant Stage 投影为精确 reason code，
// 而不是统一落进 execution_failed。
func TestBuildDailyBarsCloseSeriesInputClassifiesNotApplicableInputs(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	tests := []struct {
		name   string
		mutate func(*DailyBarsV2Snapshot)
		want   CloseSeriesInputReason
	}{
		{name: "missing calendar reference", mutate: func(s *DailyBarsV2Snapshot) {
			s.TradingCalendarRef = nil
		}, want: CloseSeriesInputCalendarInvalid},
		{name: "degraded calendar quality", mutate: func(s *DailyBarsV2Snapshot) {
			s.CoverageEvidence.CalendarQualityStatus = QualityDegraded
		}, want: CloseSeriesInputCalendarInvalid},
		{name: "weekday estimate coverage basis", mutate: func(s *DailyBarsV2Snapshot) {
			s.CoverageEvidence.CoverageBasis = "weekday_estimate"
		}, want: CloseSeriesInputCalendarInvalid},
		{name: "calendar without trading days", mutate: func(s *DailyBarsV2Snapshot) {
			s.CoverageEvidence.ExpectedTradingDays = 0
		}, want: CloseSeriesInputCalendarInvalid},
		{name: "insufficient coverage", mutate: func(s *DailyBarsV2Snapshot) {
			s.CoverageEvidence.CoverageSufficient = false
		}, want: CloseSeriesInputCoverageInsufficient},
		{name: "bars below minimum", mutate: func(s *DailyBarsV2Snapshot) {
			s.CoverageEvidence.MinimumRequiredBars = 5
		}, want: CloseSeriesInputBarsBelowMinimum},
		{name: "degraded aggregate quality", mutate: func(s *DailyBarsV2Snapshot) {
			s.QualityStatus = QualityDegraded
		}, want: CloseSeriesInputQualityInvalid},
		{name: "missing source business available time", mutate: func(s *DailyBarsV2Snapshot) {
			s.Bars[0].ProviderTime = nil
		}, want: CloseSeriesInputPITUnavailable},
		{name: "float-only close", mutate: func(s *DailyBarsV2Snapshot) {
			s.Bars[0].ExactValues = nil
		}, want: CloseSeriesInputPITUnavailable},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			snapshot := closeSeriesInputTestSnapshot(cutoff, observed)
			testCase.mutate(&snapshot)
			_, err := BuildDailyBarsCloseSeriesInput(closeSeriesInputTestQuery(cutoff), snapshot)
			if err == nil {
				t.Fatal("BuildDailyBarsCloseSeriesInput() error = nil, want a classified rejection")
			}
			var inputErr *CloseSeriesInputError
			if !errors.As(err, &inputErr) {
				t.Fatalf("error %v is not a *CloseSeriesInputError", err)
			}
			if inputErr.Reason != testCase.want {
				t.Fatalf("reason = %q, want %q (error: %v)", inputErr.Reason, testCase.want, err)
			}
		})
	}
}

func TestBuildDailyBarsCloseSeriesInputAllowsMissingLocalAuditTimes(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	snapshot := closeSeriesInputTestSnapshot(cutoff, cutoff.Add(-time.Minute))
	snapshot.Bars[0].FetchedAt = time.Time{}
	snapshot.Bars[0].NormalizedAt = time.Time{}
	snapshot.Bars[0].RecordedAt = nil
	snapshot.Bars[0].SystemObservedAt = nil
	if _, err := BuildDailyBarsCloseSeriesInput(closeSeriesInputTestQuery(cutoff), snapshot); err != nil {
		t.Fatalf("missing local audit timestamps must not reject source-proven historical data: %v", err)
	}
}

func TestBuildDailyBarsCloseSeriesInputAllowsLaterHistoricalCollection(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(24 * time.Hour)
	snapshot := closeSeriesInputTestSnapshot(cutoff, cutoff.Add(-time.Minute))
	snapshot.Bars[0].SystemObservedAt = &observed
	if _, err := BuildDailyBarsCloseSeriesInput(closeSeriesInputTestQuery(cutoff), snapshot); err != nil {
		t.Fatalf("later collection of a bar in the historical business window must be accepted: %v", err)
	}
}

// TestBuildDailyBarsCloseSeriesInputKeepsContractErrorsUnclassified 保证契约/调用方
// 错误不被误当成"输入不可用"：它们必须保持普通错误，避免 Quant 给出误导性原因码。
func TestBuildDailyBarsCloseSeriesInputKeepsContractErrorsUnclassified(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	snapshot := closeSeriesInputTestSnapshot(cutoff, observed)
	query := closeSeriesInputTestQuery(cutoff)
	query.StartDate = ""
	_, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err == nil {
		t.Fatal("BuildDailyBarsCloseSeriesInput() error = nil, want a contract rejection")
	}
	var inputErr *CloseSeriesInputError
	if errors.As(err, &inputErr) {
		t.Fatalf("contract error was misclassified as input not applicable: %v", err)
	}
}
