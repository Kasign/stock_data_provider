package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/application"
	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
)

type quantDailyBarsBacktestDataStub struct {
	snapshot    marketdataapp.DailyBarsBacktestSnapshot
	err         error
	calls       int
	snapshotRef string
	purpose     string
}

func (stub *quantDailyBarsBacktestDataStub) CreateDailyBarsBacktestSnapshot(context.Context, marketdatacontract.DailyBarsQuery, string) (marketdatacontract.DailyBarsBacktestSnapshotReferences, error) {
	return application.DailyBarsBacktestSnapshotReferences{}, errors.New("not used")
}

func (stub *quantDailyBarsBacktestDataStub) ReadAuthorizedDailyBarsBacktestSnapshot(context.Context, string, string, string) (marketdataapp.DailyBarsBacktestSnapshot, error) {
	return marketdataapp.DailyBarsBacktestSnapshot{}, errors.New("not used")
}

func (stub *quantDailyBarsBacktestDataStub) ReadDailyBarsBacktestSnapshot(_ context.Context, snapshotRef, purpose string) (marketdataapp.DailyBarsBacktestSnapshot, error) {
	stub.calls++
	stub.snapshotRef, stub.purpose = snapshotRef, purpose
	if stub.err != nil {
		return marketdataapp.DailyBarsBacktestSnapshot{}, stub.err
	}
	return stub.snapshot, nil
}

func TestQuantDailyBarsBacktestAdapterVerifiesHistoricalLedgerAgainstOriginalSnapshot(t *testing.T) {
	snapshot := validQuantDailyBarsBacktestSnapshot(t)
	stub := &quantDailyBarsBacktestDataStub{snapshot: snapshot}
	adapter, err := newQuantDailyBarsBacktestAdapter(stub)
	if err != nil {
		t.Fatal(err)
	}
	output := map[string]any{
		"schema_version":       "1.1.0",
		"snapshot_ref":         snapshot.Manifest.SnapshotRef,
		"manifest_fingerprint": snapshot.Manifest.ManifestFingerprint,
		"payload_fingerprint":  snapshot.PayloadFingerprint,
		"symbol":               snapshot.Manifest.Symbol,
		"start_date":           snapshot.Manifest.StartDate,
		"end_date":             snapshot.Manifest.EndDate,
		"system_as_of":         snapshot.Manifest.SystemAsOf,
		"adjustment_basis":     string(snapshot.Manifest.AdjustmentBasis),
		"coverage_evidence": map[string]any{
			"calendar_quality_status": string(snapshot.Payload.CoverageEvidence.CalendarQualityStatus),
			"expected_trading_days":   snapshot.Payload.CoverageEvidence.ExpectedTradingDays,
			"requested_limit":         snapshot.Payload.CoverageEvidence.RequestedLimit,
			"minimum_required_bars":   snapshot.Payload.CoverageEvidence.MinimumRequiredBars,
			"coverage_basis":          snapshot.Payload.CoverageEvidence.CoverageBasis,
			"coverage_sufficient":     snapshot.Payload.CoverageEvidence.CoverageSufficient,
			"warnings":                snapshot.Payload.CoverageEvidence.Warnings,
		},
		"excluded_bars": []map[string]string{
			{"trade_date": "2026-10-15", "reason": "missing_trading_day_bar_absent"},
		},
		"warmup": map[string]any{
			"status":                  snapshot.Payload.Warmup.Status,
			"calendar_quality_status": string(snapshot.Payload.Warmup.CalendarQualityStatus),
			"trading_day_count":       len(snapshot.Payload.Warmup.TradingDates),
			"usable_bar_count":        len(snapshot.Payload.Warmup.Bars),
			"excluded_bar_count":      len(snapshot.Payload.Warmup.ExcludedBars),
			"coverage_evidence": map[string]any{
				"calendar_quality_status": string(snapshot.Payload.Warmup.CoverageEvidence.CalendarQualityStatus),
				"expected_trading_days":   snapshot.Payload.Warmup.CoverageEvidence.ExpectedTradingDays,
				"requested_limit":         snapshot.Payload.Warmup.CoverageEvidence.RequestedLimit,
				"minimum_required_bars":   snapshot.Payload.Warmup.CoverageEvidence.MinimumRequiredBars,
				"coverage_basis":          snapshot.Payload.Warmup.CoverageEvidence.CoverageBasis,
				"coverage_sufficient":     snapshot.Payload.Warmup.CoverageEvidence.CoverageSufficient,
				"warnings":                []string{},
			},
			"warnings": snapshot.Payload.Warmup.Warnings,
		},
		"result": map[string]any{
			"daily": []map[string]string{
				{"trade_date": "2026-10-13", "close": "10.50"},
				{"trade_date": "2026-10-14", "close": "10.80"},
			},
			"trades": []map[string]string{{"trade_date": "2026-10-13", "reference_open": "10.00"}},
		},
	}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.VerifyPersistedDailyBacktestOutput(context.Background(), raw); err != nil {
		t.Fatalf("valid historical backtest output rejected: %v", err)
	}
	if stub.calls != 1 || stub.snapshotRef != snapshot.Manifest.SnapshotRef || stub.purpose != "quant_analysis" {
		t.Fatalf("historical snapshot read did not use the expected reference and purpose: %+v", stub)
	}

	for _, testCase := range []struct {
		name     string
		field    string
		value    string
		rowIndex int
	}{
		{name: "daily close tampered", field: "close", value: "10.51"},
		{name: "daily date tampered", field: "trade_date", value: "2026-10-14"},
		{name: "duplicate daily date replaces a snapshot day", field: "trade_date", value: "2026-10-13", rowIndex: 1},
		{name: "trade reference open tampered", field: "reference_open", value: "10.01"},
		{name: "warmup status tampered", field: "warmup_status", value: "available"},
		{name: "formal coverage evidence tampered", field: "coverage_basis", value: "tampered"},
		{name: "excluded trading day tampered", field: "excluded_trade_date", value: "2026-10-16"},
		{name: "excluded trading day reason tampered", field: "excluded_reason", value: "invalid_bar"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			changed, err := json.Marshal(output)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(changed, &decoded); err != nil {
				t.Fatal(err)
			}
			if testCase.field == "warmup_status" {
				decoded["warmup"].(map[string]any)["status"] = testCase.value
			} else if testCase.field == "coverage_basis" {
				decoded["coverage_evidence"].(map[string]any)["coverage_basis"] = testCase.value
			} else if testCase.field == "excluded_trade_date" {
				decoded["excluded_bars"].([]any)[0].(map[string]any)["trade_date"] = testCase.value
			} else if testCase.field == "excluded_reason" {
				decoded["excluded_bars"].([]any)[0].(map[string]any)["reason"] = testCase.value
			} else {
				result := decoded["result"].(map[string]any)
				key := "daily"
				if testCase.field == "reference_open" {
					key = "trades"
				}
				rows := result[key].([]any)
				rows[testCase.rowIndex].(map[string]any)[testCase.field] = testCase.value
			}
			changed, err = json.Marshal(decoded)
			if err != nil {
				t.Fatal(err)
			}
			if err := adapter.VerifyPersistedDailyBacktestOutput(context.Background(), changed); err == nil {
				t.Fatal("tampered historical ledger value was accepted")
			}
		})
	}
}

func validQuantDailyBarsBacktestSnapshot(t *testing.T) marketdataapp.DailyBarsBacktestSnapshot {
	t.Helper()
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	digits := 2
	evidence := func(value string) *marketdataapp.DailyBarDecimalEvidence {
		return &marketdataapp.DailyBarDecimalEvidence{
			EvidenceKind: "observed_token", SourceToken: value, SourceFractionDigits: &digits,
		}
	}
	bar := marketdataapp.DailyBar{
		Symbol: "600036.SH", TradeDate: "2026-10-13", Period: "1d",
		AdjustmentBasis: marketdataapp.AdjustmentNone,
		Source:          "eastmoney", SourceVersion: "eastmoney-stock-api-v1",
		FetchedAt: cutoff.Add(-time.Hour), NormalizedAt: observed,
		SystemObservedAt: &observed, NormalizationVersion: "4",
		QualityStatus: marketdataapp.QualityValid,
		ExactValues: &marketdataapp.DailyBarExactValues{
			Open: "10.00", High: "11.00", Low: "9.50", Close: "10.50",
			OpenEvidence: evidence("10.00"), HighEvidence: evidence("11.00"),
			LowEvidence: evidence("9.50"), CloseEvidence: evidence("10.50"),
		},
	}
	secondBar := bar
	secondBar.TradeDate = "2026-10-14"
	secondBar.ExactValues = &marketdataapp.DailyBarExactValues{
		Open: "10.60", High: "11.00", Low: "10.40", Close: "10.80",
		OpenEvidence: evidence("10.60"), HighEvidence: evidence("11.00"),
		LowEvidence: evidence("10.40"), CloseEvidence: evidence("10.80"),
	}
	calendarRef := "data_calendar:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	query := marketdataapp.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-10-01", EndDate: "2026-10-30",
		Limit: 20, AdjustmentBasis: marketdataapp.AdjustmentNone,
		SystemObservedAtCutoff: &cutoff, AllowedProviderCodes: []string{"eastmoney"},
	}
	read := marketdataapp.DailyBarsV2Snapshot{
		Symbol: query.Symbol, Interval: "1d", AdjustmentBasis: marketdataapp.AdjustmentNone,
		QualityStatus: marketdataapp.QualityValid, SystemObservedAtCutoff: &cutoff,
		TradingCalendarRef: &calendarRef,
		CoverageEvidence: marketdataapp.DailyBarCoverageEvidence{
			CalendarQualityStatus: marketdataapp.QualityValid, ExpectedTradingDays: 20,
			MinimumRequiredBars: 1, CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []marketdataapp.DailyBar{bar, secondBar},
	}
	input, err := marketdataapp.BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatalf("BuildDailyBarsBacktestInput: %v", err)
	}
	input.Payload.QualityStatus = marketdataapp.QualityDegraded
	input.Payload.ExcludedBars = append(input.Payload.ExcludedBars, marketdataapp.DailyBarsBacktestExcludedBar{
		TradeDate: "2026-10-15", Reason: "missing_trading_day_bar_absent",
	})
	snapshot, err := marketdataapp.BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis")
	if err != nil {
		t.Fatalf("BuildDailyBarsBacktestSnapshot: %v", err)
	}
	return snapshot
}

func TestQuantDailyBarsBacktestAdapterRejectsLegacyOutput(t *testing.T) {
	snapshot := validQuantDailyBarsBacktestSnapshot(t)
	stub := &quantDailyBarsBacktestDataStub{snapshot: snapshot}
	adapter, err := newQuantDailyBarsBacktestAdapter(stub)
	if err != nil {
		t.Fatal(err)
	}
	legacy := map[string]any{
		"schema_version":       "1.0.0",
		"snapshot_ref":         snapshot.Manifest.SnapshotRef,
		"manifest_fingerprint": snapshot.Manifest.ManifestFingerprint,
		"payload_fingerprint":  snapshot.PayloadFingerprint,
		"symbol":               snapshot.Manifest.Symbol,
		"start_date":           snapshot.Manifest.StartDate,
		"end_date":             snapshot.Manifest.EndDate,
		"system_as_of":         snapshot.Manifest.SystemAsOf,
		"adjustment_basis":     string(snapshot.Manifest.AdjustmentBasis),
		"result": map[string]any{
			"daily":  []map[string]string{{"trade_date": "2026-10-13", "close": "10.50"}},
			"trades": []map[string]string{},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.VerifyPersistedDailyBacktestOutput(context.Background(), raw); err == nil {
		t.Fatal("legacy 1.0 output must be rejected")
	}
}
