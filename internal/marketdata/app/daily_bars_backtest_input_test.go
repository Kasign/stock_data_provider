package app

import (
	"encoding/json"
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
	payloadJSON, err := json.Marshal(got.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payloadJSON), "\"warmup\"") {
		t.Fatalf("current payload must always serialize the warmup section: %s", payloadJSON)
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

func TestBuildDailyBarsBacktestInputKeepsUsableDegradedBarsAndPartialCoverage(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	// 覆盖不足和质量降级是结果提示，不应让整段仍有有效 OHLC 的输入失效。
	snapshot.QualityStatus = QualityDegraded
	snapshot.CoverageEvidence.CalendarQualityStatus = QualityDegraded
	snapshot.CoverageEvidence.CoverageSufficient = false
	snapshot.CoverageEvidence.Warnings = []string{"calendar_coverage_degraded"}
	snapshot.Bars[0].QualityStatus = QualityDegraded
	snapshot.Bars[0].QualityReasons = []string{"source_metadata_incomplete"}

	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatalf("usable degraded daily bars should remain available: %v", err)
	}
	if input.Payload.QualityStatus != QualityDegraded ||
		input.Payload.CoverageEvidence.CoverageSufficient ||
		input.Payload.Bars[0].QualityStatus != QualityDegraded ||
		input.Payload.Bars[0].Close != "10.50" {
		t.Fatalf("degraded/partial evidence was not preserved: %+v", input.Payload)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("degraded/partial payload should pass manifest verification: %v", err)
	}
}

func TestBuildDailyBarsBacktestInputExcludesOnlyInvalidOHLCBar(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	bad := snapshot.Bars[0]
	bad.TradeDate = "2026-10-13"
	bad.ExactValues = &DailyBarExactValues{
		Open: "10.00", High: "9.00", Low: "9.50", Close: "10.50",
		OpenEvidence: backtestEvidence("10.00"), HighEvidence: backtestEvidence("9.00"),
		LowEvidence: backtestEvidence("9.50"), CloseEvidence: backtestEvidence("10.50"),
	}
	snapshot.Bars = append(snapshot.Bars, bad)

	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatalf("one invalid bar must not reject the other usable bars: %v", err)
	}
	if len(input.Payload.Bars) != 1 || len(input.Payload.ExcludedBars) != 1 ||
		input.Payload.ExcludedBars[0].TradeDate != "2026-10-13" ||
		input.Payload.ExcludedBars[0].Reason != "ohlc_values_inconsistent" ||
		input.Payload.QualityStatus != QualityDegraded {
		t.Fatalf("invalid bar was not isolated with an explicit reason: %+v", input.Payload)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("snapshot with one excluded bar should verify: %v", err)
	}
}

func TestBuildDailyBarsBacktestInputKeepsExactBarsWithUnknownOrStaleMetadata(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	snapshot.QualityStatus = QualityUnknown
	snapshot.CoverageEvidence.CalendarQualityStatus = QualityStale
	snapshot.Bars[0].QualityStatus = QualityUnknown
	snapshot.Bars[0].QualityReasons = []string{"provider_quality_not_reported"}

	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatalf("exact OHLC with non-invalid metadata quality should remain usable: %v", err)
	}
	if input.Payload.QualityStatus != QualityDegraded ||
		input.Payload.CoverageEvidence.CalendarQualityStatus != QualityStale ||
		input.Payload.Bars[0].QualityStatus != QualityUnknown {
		t.Fatalf("unknown/stale quality must be preserved and summarized as degraded: %+v", input.Payload)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("unknown/stale quality payload should verify: %v", err)
	}
}

func TestBuildDailyBarsBacktestInputDoesNotDiscardValidBarsForInvalidAggregateStatus(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	// 聚合状态可能因其他日期或日历证据异常而变为 invalid；本条价格证据仍需独立判断。
	snapshot.QualityStatus = QualityInvalid
	snapshot.CoverageEvidence.CalendarQualityStatus = QualityInvalid
	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatalf("valid individual OHLC should survive invalid aggregate quality: %v", err)
	}
	if input.Payload.QualityStatus != QualityDegraded || len(input.Payload.Bars) != 1 ||
		input.Payload.Bars[0].QualityStatus != QualityValid {
		t.Fatalf("aggregate invalidity should degrade, not discard, valid individual bars: %+v", input.Payload)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("snapshot with independently valid bars should verify: %v", err)
	}
}

func TestBuildDailyBarsBacktestInputDegradesInvalidOptionalVolumeAndAmount(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	// OHLC 仍有完整精确证据；可选成交量/成交额证据损坏时不应丢弃整根日线。
	snapshot.Bars[0].ExactValues.RawVolumeEvidence = nil
	snapshot.Bars[0].RawAmountUnit = ""
	snapshot.Bars[0].ExactValues.AmountCNYEvidence = backtestEvidence("120001.00")

	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatalf("invalid optional fields must not block price-only backtest input: %v", err)
	}
	if len(input.Payload.Bars) != 1 {
		t.Fatalf("valid OHLC bar was discarded: %+v", input.Payload)
	}
	bar := input.Payload.Bars[0]
	if bar.Open != "10.00" || bar.Close != "10.50" {
		t.Fatalf("exact OHLC values were changed: %+v", bar)
	}
	if bar.RawVolume != nil || bar.RawAmount != nil || bar.AmountCNY != nil {
		t.Fatalf("invalid optional values must be omitted: %+v", bar)
	}
	if bar.QualityStatus != QualityDegraded || input.Payload.QualityStatus != QualityDegraded {
		t.Fatalf("invalid optional evidence must be disclosed as degraded: %+v", input.Payload)
	}
	requiredReasons := map[string]bool{
		"optional_raw_volume_unusable": false,
		"optional_raw_amount_unusable": false,
		"optional_amount_cny_unusable": false,
	}
	for _, reason := range bar.QualityReasons {
		if _, exists := requiredReasons[reason]; exists {
			requiredReasons[reason] = true
		}
	}
	for reason, found := range requiredReasons {
		if !found {
			t.Fatalf("missing optional evidence reason %q: %+v", reason, bar.QualityReasons)
		}
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("payload with omitted optional fields should pass manifest verification: %v", err)
	}
}

func TestBuildDailyBarsBacktestSnapshotVerifiesIndependentWarmupEvidence(t *testing.T) {
	query, snapshot := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	warmupBar := input.Payload.Bars[0]
	warmupBar.TradeDate = "2026-09-30"
	input.Payload.Warmup = DailyBarsBacktestWarmup{
		Status: "insufficient", StartDate: "2026-09-30", EndDate: "2026-09-30",
		TradingCalendarRef:         "data_calendar:sha256:" + strings.Repeat("b", 64),
		CoverageTradingCalendarRef: "data_calendar:sha256:" + strings.Repeat("c", 64),
		CalendarQualityStatus:      QualityValid, CalendarQualityReasons: []string{},
		TradingDates: []string{"2026-09-30"},
		CoverageEvidence: DailyBarsBacktestCoverage{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, RequestedLimit: 1,
			MinimumRequiredBars: 1, CoverageBasis: "exchange_calendar",
			CoverageSufficient: true, Warnings: []string{},
		},
		Sources: input.Sources, Bars: []DailyBarsBacktestBar{warmupBar},
		ExcludedBars: []DailyBarsBacktestExcludedBar{}, Warnings: []string{"warmup_history_contains_fewer_than_20_trading_days"},
	}
	result, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis")
	if err != nil {
		t.Fatalf("snapshot with independently evidenced warm-up should verify: %v", err)
	}
	if err := result.Verify(); err != nil {
		t.Fatalf("Verify() rejected valid warm-up evidence: %v", err)
	}
	if len(result.Payload.Warmup.Sources) != 1 || result.Payload.Warmup.Sources[0].SourceVersion != nil {
		t.Fatal("unknown provider source version must remain unknown rather than copying the interface version")
	}
	schema := compileDailyBarsCloseSeriesSchema(t, "DATA-CTR-009-daily-bars-backtest-payload-3.0.0.schema.json")
	payloadJSON, err := json.Marshal(result.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDailyBarsCloseSeriesSchemaInstance(schema, payloadJSON); err != nil {
		t.Fatalf("Payload with warm-up evidence violates DATA-CTR-009 3.0.0 Schema: %v; JSON: %s", err, payloadJSON)
	}

	result.Payload.Warmup.Bars[0].Close = "999.00"
	if err := result.Verify(); err == nil {
		t.Fatal("warm-up price differing from its exact source token must be rejected")
	}
}

func TestDailyBarsBacktestSnapshotKeepsLegacyPayloadFingerprintStable(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	input.Payload.SchemaVersion = "2.0.0"
	input.Payload.Warmup = DailyBarsBacktestWarmup{}
	snapshot, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis")
	if err != nil {
		t.Fatalf("legacy 2.0 snapshot should remain verifiable: %v", err)
	}
	if err := snapshot.Verify(); err != nil {
		t.Fatalf("legacy 2.0 snapshot Verify() failed: %v", err)
	}
	raw, err := json.Marshal(snapshot.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\"warmup\"") {
		t.Fatalf("legacy payload fingerprint input must not gain a warm-up field: %s", raw)
	}
}
