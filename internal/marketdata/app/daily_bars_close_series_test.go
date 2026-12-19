package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBuildDailyBarsCloseSeriesInputPreservesExactCloseAndPITEvidence(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(5 * time.Minute)
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-18",
		Limit: 2, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 2, MinimumRequiredBars: 2,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{
			closeSeriesTestBar("2026-11-17", "43.49", "43.4900", 4, cutoff, observed),
			closeSeriesTestBar("2026-11-18", "43.12", "43.120", 3, cutoff, observed),
		},
	}

	got, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err != nil {
		t.Fatalf("BuildDailyBarsCloseSeriesInput() error = %v", err)
	}
	if got.Payload.SchemaVersion != "1.5.0" || got.Payload.PayloadKind != "daily_bars_close_series" {
		t.Fatalf("unexpected payload identity: %+v", got.Payload)
	}
	if got.Payload.Bars[0].Close != "43.49" || got.Payload.Bars[0].CloseEvidence.SourceToken != "43.4900" {
		t.Fatalf("exact Close evidence was not preserved: %+v", got.Payload.Bars[0])
	}
	if got.Payload.Bars[0].CloseEvidence.SourceFractionDigits == nil || *got.Payload.Bars[0].CloseEvidence.SourceFractionDigits != 4 {
		t.Fatalf("source fraction digits were not preserved: %+v", got.Payload.Bars[0].CloseEvidence)
	}
	if got.Payload.Bars[0].FetchedAt == nil || !strings.HasSuffix(*got.Payload.Bars[0].FetchedAt, "Z") {
		t.Fatalf("fetched_at is not preserved as canonical UTC: %v", got.Payload.Bars[0].FetchedAt)
	}
	snapshot.Bars[0].RecordedAt = &observed
	gotWithRecordedAt, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err != nil {
		t.Fatalf("BuildDailyBarsCloseSeriesInput() with recorded_at error = %v", err)
	}
	if gotWithRecordedAt.Payload.Bars[0].RecordedAt == nil || !strings.HasSuffix(*gotWithRecordedAt.Payload.Bars[0].RecordedAt, "Z") {
		t.Fatalf("recorded_at is not preserved as canonical UTC: %v", gotWithRecordedAt.Payload.Bars[0].RecordedAt)
	}
	encoded, err := json.Marshal(got.Payload)
	if err != nil {
		t.Fatalf("json.Marshal(payload) error = %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("json.Unmarshal(payload) error = %v", err)
	}
	coverage, ok := document["coverage_evidence"].(map[string]any)
	if !ok || coverage["calendar_quality_status"] != "valid" || coverage["requested_limit"] != float64(2) {
		t.Fatalf("coverage evidence JSON keys do not match the contract: %s", encoded)
	}
	bars, ok := document["bars"].([]any)
	if !ok || len(bars) == 0 {
		t.Fatalf("bars JSON array missing: %s", encoded)
	}
	firstBar, ok := bars[0].(map[string]any)
	if !ok {
		t.Fatalf("first bar JSON object missing: %s", encoded)
	}
	closeEvidence, ok := firstBar["close_evidence"].(map[string]any)
	if !ok || closeEvidence["source_fraction_digits"] != float64(4) {
		t.Fatalf("Close evidence JSON keys do not match the contract: %s", encoded)
	}
	if len(got.Sources) != 1 || got.Sources[0].SourceVersion != nil ||
		got.Sources[0].ProviderInterfaceVersion != "eastmoney-stock-api-v1" {
		t.Fatalf("provider data version was fabricated or interface version was lost: %+v", got.Sources)
	}
	if !got.SystemAsOf.Equal(cutoff) {
		t.Fatalf("SystemAsOf = %s, want %s", got.SystemAsOf, cutoff)
	}
}


func TestBuildDailyBarsCloseSeriesInputCarriesCalendarFailureDiagnostics(t *testing.T) {
	cutoff := time.Date(2026, 12, 16, 15, 59, 59, 0, time.UTC)
	query := DailyBarsQuery{
		Symbol: "600396.SH", StartDate: "2026-10-18", EndDate: "2026-12-16",
		Limit: 6, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600396.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityDegraded, SystemObservedAtCutoff: &cutoff,
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityDegraded, ExpectedTradingDays: 20,
			MinimumRequiredBars: 5, CoverageBasis: "weekday_estimate", CoverageSufficient: true,
			Warnings: []string{"daily_bar_coverage_historical_calendar_snapshot_unavailable"},
		},
		Bars: []DailyBar{
			{QualityStatus: QualityDegraded},
			{QualityStatus: QualityValid},
		},
	}
	_, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	var inputErr *CloseSeriesInputError
	if !errors.As(err, &inputErr) || inputErr.Diagnostics == nil {
		t.Fatalf("calendar input error must include structured diagnostics: %v", err)
	}
	got := inputErr.Diagnostics
	if got.Symbol != query.Symbol || got.StartDate != query.StartDate || got.EndDate != query.EndDate ||
		got.SystemAsOf != cutoff.Format(time.RFC3339Nano) || !got.PITEvidenceAvailable ||
		got.CalendarQuality != "degraded" || got.CoverageBasis != "weekday_estimate" ||
		got.ObservedBars != 2 || got.ExpectedTradingDays != 20 || got.RequestedLimit != 6 ||
		len(got.CoverageWarnings) != 1 || len(got.BarQualities) != 2 {
		t.Fatalf("input diagnostics do not match the rejected snapshot: %+v", got)
	}
}

func TestBuildDailyBarsCloseSeriesInputAllowsMissingLocalAuditTimestamps(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-18",
		Limit: 2, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 2, MinimumRequiredBars: 2,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{
			closeSeriesTestBar("2026-11-17", "43.49", "43.4900", 4, cutoff, cutoff),
			closeSeriesTestBar("2026-11-18", "43.12", "43.120", 3, cutoff, cutoff),
		},
	}
	for index := range snapshot.Bars {
		snapshot.Bars[index].FetchedAt = time.Time{}
		snapshot.Bars[index].NormalizedAt = time.Time{}
		snapshot.Bars[index].SystemObservedAt = nil
	}

	input, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err != nil {
		t.Fatalf("historical daily bars must not require local audit timestamps: %v", err)
	}
	for index, bar := range input.Payload.Bars {
		if bar.FetchedAt != nil || bar.NormalizedAt != nil || bar.RecordedAt != nil || bar.SystemObservedAt != nil {
			t.Fatalf("bar %d unexpectedly synthesized missing audit timestamps: %+v", index, bar)
		}
	}
	if _, err := BuildDailyBarsCloseSeriesSnapshot(input, "principal:test-user", "quant_analysis"); err != nil {
		t.Fatalf("PIT snapshot builder must accept missing local audit timestamps: %v", err)
	}
}

func TestBuildDailyBarsCloseSeriesInputRejectsUntrustedInputs(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	baseQuery := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-17",
		Limit: 1, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	baseSnapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{closeSeriesTestBar("2026-11-17", "43.49", "43.49", 2, cutoff, observed)},
	}
	tests := []struct {
		name   string
		mutate func(*DailyBarsV2Snapshot, *DailyBarsQuery)
	}{
		{name: "missing calendar ref", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.TradingCalendarRef = nil }},
		{name: "degraded calendar", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) {
			s.CoverageEvidence.CalendarQualityStatus = QualityDegraded
		}},
		{name: "degraded aggregate quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.QualityStatus = QualityDegraded }},
		{name: "stale aggregate quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.QualityStatus = QualityStale }},
		{name: "invalid aggregate quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.QualityStatus = QualityInvalid }},
		{name: "unknown aggregate quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.QualityStatus = QualityUnknown }},
		{name: "degraded bar quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].QualityStatus = QualityDegraded }},
		{name: "stale bar quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].QualityStatus = QualityStale }},
		{name: "invalid bar quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].QualityStatus = QualityInvalid }},
		{name: "unknown bar quality", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].QualityStatus = QualityUnknown }},
		{name: "insufficient coverage", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.CoverageEvidence.CoverageSufficient = false }},
		{name: "float-only close", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].ExactValues = nil }},
		{name: "source interface version is missing", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].SourceVersion = "" }},
		{name: "source interface version is not canonical", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].SourceVersion = " eastmoney-stock-api-v1" }},
		{name: "source name is missing", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].Source = "" }},
		{name: "source is not canonical", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars[0].Source = "eastmoney " }},
		{name: "source token differs from exact close", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) {
			s.Bars[0].ExactValues.CloseEvidence.SourceToken = "43.50"
		}},
		{name: "query is not PIT", mutate: func(_ *DailyBarsV2Snapshot, q *DailyBarsQuery) { q.SystemObservedAtCutoff = nil }},
		{name: "duplicate trade date", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Bars = append(s.Bars, s.Bars[0]) }},
		{name: "empty warning is rejected", mutate: func(s *DailyBarsV2Snapshot, _ *DailyBarsQuery) { s.Warnings = []string{"valid", " "} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query := baseQuery
			snapshot := baseSnapshot
			snapshot.Bars = append([]DailyBar(nil), baseSnapshot.Bars...)
			if snapshot.Bars[0].ExactValues != nil {
				exact := *snapshot.Bars[0].ExactValues
				if exact.CloseEvidence != nil {
					evidence := *exact.CloseEvidence
					exact.CloseEvidence = &evidence
				}
				snapshot.Bars[0].ExactValues = &exact
			}
			test.mutate(&snapshot, &query)
			if _, err := BuildDailyBarsCloseSeriesInput(query, snapshot); err == nil {
				t.Fatal("BuildDailyBarsCloseSeriesInput() error = nil, want rejection")
			}
		})
	}
}

func closeSeriesTestBar(tradeDate, closeValue, sourceToken string, fractionDigits int, cutoff, observed time.Time) DailyBar {
	fraction := fractionDigits
	return DailyBar{
		Symbol: "600036.SH", TradeDate: tradeDate, Period: "1d",
		AdjustmentBasis: AdjustmentNone,
		Source:          "eastmoney", SourceVersion: "eastmoney-stock-api-v1",
		FetchedAt: cutoff.Add(2 * time.Minute), NormalizedAt: cutoff.Add(3 * time.Minute),
		SystemObservedAt: &observed, NormalizationVersion: "4",
		QualityStatus: QualityValid,
		ExactValues: &DailyBarExactValues{
			Close: closeValue,
			CloseEvidence: &DailyBarDecimalEvidence{
				EvidenceKind: "observed_token", SourceToken: sourceToken, SourceFractionDigits: &fraction,
			},
		},
	}
}

func closeSeriesStringPointer(value string) *string { return &value }

func TestBuildDailyBarsCloseSeriesInputRejectsMalformedDecimalEvidence(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-17",
		Limit: 1, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("calendar-ref"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{closeSeriesTestBar("2026-11-17", "43.49", "43.490", 4, cutoff, observed)},
	}
	_, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err == nil || !strings.Contains(err.Error(), "source fraction digits") {
		t.Fatalf("error = %v, want malformed source decimal rejection", err)
	}
}

// closeSeriesProviderBar 构造指定来源的日线，用于验证快照不再把来源固定成单一 Provider。
func closeSeriesProviderBar(
	tradeDate, closeValue, source, sourceVersion string,
	evidence *DailyBarDecimalEvidence,
	cutoff, observed time.Time,
) DailyBar {
	return DailyBar{
		Symbol: "600036.SH", TradeDate: tradeDate, Period: "1d",
		AdjustmentBasis: AdjustmentNone,
		Source:          source, SourceVersion: sourceVersion,
		FetchedAt: cutoff.Add(2 * time.Minute), NormalizedAt: cutoff.Add(3 * time.Minute),
		SystemObservedAt: &observed, NormalizationVersion: "4",
		QualityStatus: QualityValid,
		ExactValues:   &DailyBarExactValues{Close: closeValue, CloseEvidence: evidence},
	}
}

func closeSeriesProtocolFixedScaleEvidence(rawToken int64, scale int) *DailyBarDecimalEvidence {
	return &DailyBarDecimalEvidence{
		EvidenceKind:  "protocol_fixed_scale",
		SourceToken:   strconv.FormatInt(rawToken, 10),
		ProtocolScale: &scale,
	}
}

func TestBuildDailyBarsCloseSeriesInputAcceptsEveryAnnouncedProvider(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	fraction := 4
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-18",
		Limit: 2, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes: []string{"eastmoney", "pytdx"},
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 2, MinimumRequiredBars: 2,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{
			closeSeriesProviderBar("2026-11-17", "43.49", "eastmoney", "eastmoney-stock-api-v1",
				&DailyBarDecimalEvidence{EvidenceKind: "observed_token", SourceToken: "43.4900", SourceFractionDigits: &fraction},
				cutoff, observed),
			closeSeriesProviderBar("2026-11-18", "43.12", "pytdx", "pytdx-injoyai-v0.0.86",
				closeSeriesProtocolFixedScaleEvidence(43120, 3), cutoff, observed),
		},
	}

	got, err := BuildDailyBarsCloseSeriesInput(query, snapshot)
	if err != nil {
		t.Fatalf("BuildDailyBarsCloseSeriesInput() error = %v, want both announced providers accepted", err)
	}
	if len(got.Sources) != 2 ||
		got.Sources[0].SourceRef != "eastmoney" || got.Sources[1].SourceRef != "pytdx" {
		t.Fatalf("Sources = %+v, want one entry per used provider", got.Sources)
	}
	if got.Sources[0].ProviderInterfaceVersion != "eastmoney-stock-api-v1" ||
		got.Sources[1].ProviderInterfaceVersion != "pytdx-injoyai-v0.0.86" {
		t.Fatalf("provider interface versions were lost: %+v", got.Sources)
	}
	if got.Payload.Bars[1].SourceRef != "pytdx" || got.Payload.Bars[1].Close != "43.12" {
		t.Fatalf("second bar did not keep its own source and exact Close: %+v", got.Payload.Bars[1])
	}
	if got.Payload.Bars[1].CloseEvidence.ProtocolScale == nil || *got.Payload.Bars[1].CloseEvidence.ProtocolScale != 3 {
		t.Fatalf("protocol fixed scale evidence was not preserved: %+v", got.Payload.Bars[1].CloseEvidence)
	}
}

func TestBuildDailyBarsCloseSeriesInputRejectsProviderOutsideAllowlist(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-17",
		Limit: 1, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes: []string{"eastmoney"},
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("calendar-ref"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{
			closeSeriesProviderBar("2026-11-17", "43.12", "pytdx", "pytdx-injoyai-v0.0.86",
				closeSeriesProtocolFixedScaleEvidence(43120, 3), cutoff, observed),
		},
	}

	if _, err := BuildDailyBarsCloseSeriesInput(query, snapshot); err == nil {
		t.Fatal("BuildDailyBarsCloseSeriesInput() error = nil, want rejection for a provider outside the allowlist")
	}
}

func TestBuildDailyBarsCloseSeriesInputRejectsProviderWithoutInterfaceVersion(t *testing.T) {
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	query := DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-11-17", EndDate: "2026-11-17",
		Limit: 1, AdjustmentBasis: AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	}
	snapshot := DailyBarsV2Snapshot{
		Symbol: "600036.SH", Interval: "1d", AdjustmentBasis: AdjustmentNone,
		QualityStatus: QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: closeSeriesStringPointer("calendar-ref"),
		CoverageEvidence: DailyBarCoverageEvidence{
			CalendarQualityStatus: QualityValid, ExpectedTradingDays: 1, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []DailyBar{
			closeSeriesProviderBar("2026-11-17", "43.12", "pytdx", "",
				closeSeriesProtocolFixedScaleEvidence(43120, 3), cutoff, observed),
		},
	}

	if _, err := BuildDailyBarsCloseSeriesInput(query, snapshot); err == nil {
		t.Fatal("BuildDailyBarsCloseSeriesInput() error = nil, want rejection for a source without an interface version")
	}
}

func closeSeriesTimePointer(value time.Time) *time.Time { return &value }
