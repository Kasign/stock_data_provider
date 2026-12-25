package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

func TestDailyBarsBacktestSnapshotStorageDisabledFailsClosed(t *testing.T) {
	snapshot := validRepositoryDailyBarsBacktestSnapshot(t)
	if err := (*Store)(nil).SaveDailyBarsBacktestSnapshot(context.Background(), snapshot); err == nil {
		t.Fatal("SaveDailyBarsBacktestSnapshot succeeded without storage")
	}
	if _, err := (*Store)(nil).GetDailyBarsBacktestSnapshot(context.Background(), snapshot.Manifest.SnapshotRef); err == nil {
		t.Fatal("GetDailyBarsBacktestSnapshot succeeded without storage")
	}
}

func TestDailyBarsBacktestSnapshotRefRejectsMalformedValues(t *testing.T) {
	for _, value := range []string{"", "data_snapshot:sha256:xyz", "data_snapshot:sha256:" + strings.Repeat("A", 64)} {
		if _, err := parseDataSnapshotRef(value); err == nil {
			t.Fatalf("malformed SnapshotRef was accepted: %q", value)
		}
	}
}

func TestMariaDBDailyBarsBacktestSnapshotIsImmutableAndVerifiable(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer store.Close()
	if err := applyMigrationsForTest(ctx, store); err != nil {
		t.Fatalf("migrate Data schema: %v", err)
	}
	if err := store.ValidateSchema(ctx); err != nil {
		t.Fatalf("validate physical Data schema: %v", err)
	}

	snapshot := validRepositoryDailyBarsBacktestSnapshot(t)
	if err := store.SaveDailyBarsBacktestSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("save immutable backtest snapshot: %v", err)
	}
	if err := store.SaveDailyBarsBacktestSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("idempotent duplicate save failed: %v", err)
	}
	loaded, err := store.GetDailyBarsBacktestSnapshot(ctx, snapshot.Manifest.SnapshotRef)
	if err != nil {
		t.Fatalf("read immutable backtest snapshot: %v", err)
	}
	if err := loaded.Verify(); err != nil {
		t.Fatalf("loaded snapshot failed Verify: %v", err)
	}
	if loaded.Manifest.SnapshotRef != snapshot.Manifest.SnapshotRef ||
		loaded.Manifest.ManifestFingerprint != snapshot.Manifest.ManifestFingerprint ||
		loaded.PayloadFingerprint != snapshot.PayloadFingerprint ||
		loaded.Payload.Bars[0].Open != snapshot.Payload.Bars[0].Open ||
		loaded.Payload.Bars[0].Close != snapshot.Payload.Bars[0].Close {
		t.Fatalf("loaded Snapshot differs from saved content: %+v", loaded)
	}
	if _, err := store.GetDailyBarsBacktestSnapshot(ctx, "data_snapshot:sha256:"+strings.Repeat("0", 64)); !errors.Is(err, ErrDailyBarsBacktestSnapshotNotFound) {
		t.Fatalf("unknown SnapshotRef must return not-found, got %v", err)
	}

	manifestJSON, payloadJSON, err := canonicalDailyBarsBacktestJSON(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE market_data_daily_bars_close_series_snapshots SET payload_json='{}' WHERE snapshot_ref=? AND payload_kind=?", snapshot.Manifest.SnapshotRef, app.DailyBarsBacktestPayloadKind); err != nil {
		t.Fatalf("tamper with stored Payload: %v", err)
	}
	defer func() {
		if _, restoreErr := store.db.ExecContext(ctx, "UPDATE market_data_daily_bars_close_series_snapshots SET manifest_json=?, payload_json=? WHERE snapshot_ref=? AND payload_kind=?", string(manifestJSON), string(payloadJSON), snapshot.Manifest.SnapshotRef, app.DailyBarsBacktestPayloadKind); restoreErr != nil {
			t.Errorf("restore stored Snapshot after integrity test: %v", restoreErr)
		}
	}()
	if _, err := store.GetDailyBarsBacktestSnapshot(ctx, snapshot.Manifest.SnapshotRef); err == nil {
		t.Fatal("tampered Payload must fail content verification")
	}
	if err := store.SaveDailyBarsBacktestSnapshot(ctx, snapshot); err == nil {
		t.Fatal("Save must not overwrite a conflicting immutable record")
	}
}

func validRepositoryDailyBarsBacktestSnapshot(t *testing.T) app.DailyBarsBacktestSnapshot {
	t.Helper()
	cutoff := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	calendarRef := "data_calendar:sha256:" + strings.Repeat("a", 64)
	decimalEvidence := func(value string) *app.DailyBarDecimalEvidence {
		digits := 0
		if dot := strings.IndexByte(value, '.'); dot >= 0 {
			digits = len(value) - dot - 1
		}
		return &app.DailyBarDecimalEvidence{EvidenceKind: "observed_token", SourceToken: value, SourceFractionDigits: &digits}
	}
	volume, amount, amountCNY := "1000.00", "120000.00", "120000.00"
	bar := app.DailyBar{
		Symbol: "600036.SH", TradeDate: "2026-10-12", Period: "1d", AdjustmentBasis: app.AdjustmentNone,
		Source: "eastmoney", SourceVersion: "eastmoney-stock-api-v1", NormalizationVersion: "4",
		FetchedAt: cutoff.Add(-time.Hour), NormalizedAt: cutoff.Add(-time.Minute), SystemObservedAt: &observed,
		QualityStatus: app.QualityValid, RawVolumeUnit: "share", RawAmountUnit: "CNY",
		VolumeUnit: "share", AmountUnit: "CNY",
		ExactValues: &app.DailyBarExactValues{
			Open: "10.00", High: "11.00", Low: "9.50", Close: "10.50",
			RawVolume: volume, RawAmount: &amount, AmountCNY: &amountCNY,
			OpenEvidence: decimalEvidence("10.00"), HighEvidence: decimalEvidence("11.00"),
			LowEvidence: decimalEvidence("9.50"), CloseEvidence: decimalEvidence("10.50"),
			RawVolumeEvidence: decimalEvidence(volume), RawAmountEvidence: decimalEvidence(amount),
			AmountCNYEvidence: decimalEvidence(amountCNY),
		},
	}
	query := app.DailyBarsQuery{
		Symbol: "600036.SH", StartDate: "2026-10-01", EndDate: "2026-10-30", Limit: 20,
		AdjustmentBasis: app.AdjustmentNone, SystemObservedAtCutoff: &cutoff, AllowedProviderCodes: []string{"eastmoney"},
	}
	inputSnapshot := app.DailyBarsV2Snapshot{
		Symbol: query.Symbol, Interval: "1d", AdjustmentBasis: app.AdjustmentNone,
		QualityStatus: app.QualityValid, SystemObservedAtCutoff: &cutoff, TradingCalendarRef: &calendarRef,
		CoverageEvidence: app.DailyBarCoverageEvidence{
			CalendarQualityStatus: app.QualityValid, ExpectedTradingDays: 20, MinimumRequiredBars: 1,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
		Bars: []app.DailyBar{bar},
	}
	input, err := app.BuildDailyBarsBacktestInput(query, inputSnapshot)
	if err != nil {
		t.Fatalf("BuildDailyBarsBacktestInput: %v", err)
	}
	snapshot, err := app.BuildDailyBarsBacktestSnapshot(input, "principal:repository-test", "quant_analysis")
	if err != nil {
		t.Fatalf("BuildDailyBarsBacktestSnapshot: %v", err)
	}
	return snapshot
}
