package app

import (
	"strings"
	"testing"
	"time"
)

func backtestEvidence(value string) *DailyBarDecimalEvidence {
	digits := 0
	if dot := strings.IndexByte(value, '.'); dot >= 0 {
		digits = len(value) - dot - 1
	}
	return &DailyBarDecimalEvidence{EvidenceKind: "observed_token", SourceToken: value, SourceFractionDigits: &digits}
}

func validDailyBarsBacktestFixture() (DailyBarsQuery, DailyBarsV2Snapshot) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	calendarRef := "data_calendar:sha256:" + strings.Repeat("a", 64)
	volume, rawAmount, amountCNY := "1000.00", "120000.00", "120000.00"
	bar := DailyBar{
		Symbol: "600036.SH", TradeDate: "2026-10-12", Period: "1d",
		AdjustmentBasis: AdjustmentNone, Source: "eastmoney", SourceVersion: "eastmoney-stock-api-v1",
		NormalizationVersion: "4", FetchedAt: cutoff.Add(-time.Hour), NormalizedAt: cutoff.Add(-time.Minute),
		QualityStatus: QualityValid, RawVolumeUnit: "share", RawAmountUnit: "CNY",
		VolumeUnit: "share", AmountUnit: "CNY",
		ExactValues: &DailyBarExactValues{
			Open: "10.00", High: "11.00", Low: "9.50", Close: "10.50",
			RawVolume: volume, RawAmount: &rawAmount, AmountCNY: &amountCNY,
			OpenEvidence: backtestEvidence("10.00"), HighEvidence: backtestEvidence("11.00"),
			LowEvidence: backtestEvidence("9.50"), CloseEvidence: backtestEvidence("10.50"),
			RawVolumeEvidence: backtestEvidence(volume), RawAmountEvidence: backtestEvidence(rawAmount),
			AmountCNYEvidence: backtestEvidence(amountCNY),
		},
	}
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-10-01", EndDate: "2026-10-30",
		Limit: 20, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes: []string{"eastmoney"},
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: query.Symbol, Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff, TradingCalendarRef: &calendarRef,
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 20, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{bar},
	}
	return query, snapshot
}

func TestBuildDailyBarsBacktestInputPreservesExactOHLCVAndAmount(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	got, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	bar := got.Payload.Bars[0]
	if bar.Open != "10.00" || bar.High != "11.00" || bar.Low != "9.50" || bar.Close != "10.50" {
		t.Fatalf("exact OHLC values were not preserved: %+v", bar)
	}
	if bar.RawVolume == nil || *bar.RawVolume != "1000.00" || bar.RawVolumeUnit != "share" {
		t.Fatalf("exact raw volume or unit was not preserved: %+v", bar)
	}
	if bar.RawAmount == nil || *bar.RawAmount != "120000.00" || bar.AmountCNY == nil || *bar.AmountCNY != "120000.00" {
		t.Fatalf("exact amount values were not preserved: %+v", bar)
	}
	if got.Payload.PayloadKind != DailyBarsBacktestPayloadKind || got.Payload.AdjustmentBasis != AdjustmentNone {
		t.Fatalf("unexpected backtest payload identity: %+v", got.Payload)
	}
}

func TestBuildDailyBarsBacktestInputRejectsMissingExactEvidence(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	snapshot.Bars[0].ExactValues.CloseEvidence = nil
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("missing exact Close evidence must be rejected")
	}
}

func TestBuildDailyBarsBacktestInputRejectsInconsistentOHLC(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	snapshot.Bars[0].ExactValues.High = "9.00"
	snapshot.Bars[0].ExactValues.HighEvidence = backtestEvidence("9.00")
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("High below Open/Close must be rejected")
	}
}

func TestBuildDailyBarsBacktestInputRejectsAdjustedBarsAndPITMismatch(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	snapshot.Bars[0].AdjustmentBasis = AdjustmentForward
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("adjusted bars must not enter the first unadjusted backtest payload")
	}
	query, snapshot = validDailyBarsBacktestFixture()
	wrongCutoff := query.SystemObservedAtCutoff.Add(time.Second)
	snapshot.SystemObservedAtCutoff = &wrongCutoff
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("snapshot PIT cutoff mismatch must be rejected")
	}
}

func TestBuildDailyBarsBacktestInputRejectsProviderOutsideAllowlist(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	query.AllowedProviderCodes = []string{"baostock"}
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("provider outside the PIT allowlist must be rejected")
	}
}


func TestBuildDailyBarsBacktestInputRejectsLimitAboveSchemaMaximum(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	query.Limit = 1001
	if _, err := BuildDailyBarsBacktestInput(query, snapshot); err == nil {
		t.Fatal("limit above the DATA-CTR-009 maximum must be rejected")
	}
}
