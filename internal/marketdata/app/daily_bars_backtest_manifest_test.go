package app

import (
	"strings"
	"testing"
)

func TestBuildDailyBarsBacktestSnapshotVerifiesManifestAndPayload(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis")
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Verify(); err != nil {
		t.Fatal(err)
	}
	if snapshot.Manifest.SnapshotRef == "" || snapshot.PayloadFingerprint == "" || snapshot.Manifest.ManifestFingerprint == "" {
		t.Fatal("snapshot must contain all content-addressed identities")
	}
	if len(snapshot.Manifest.Sources) != 1 || snapshot.Manifest.Sources[0].SourceVersion != nil ||
		snapshot.Manifest.Sources[0].ProviderInterfaceVersion != "eastmoney-stock-api-v1" {
		t.Fatalf("DailyBar.SourceVersion must be preserved as provider interface version, not source data version: %+v", snapshot.Manifest.Sources)
	}
}

func TestBuildDailyBarsBacktestSnapshotKeepsMissingTradingDatesOutsideBarLimit(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	query.Limit = 1
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	input.Payload.QualityStatus = QualityDegraded
	input.Payload.ExcludedBars = append(input.Payload.ExcludedBars, DailyBarsBacktestExcludedBar{
		TradeDate: "2026-10-13", Reason: "missing_trading_day_bar_absent",
	})
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("missing calendar dates must not consume the requested bar limit: %v", err)
	}
}

func TestDailyBarsBacktestSnapshotVerifyRejectsContentMutation(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Payload.Bars[0].Open = "10.01"
	if err := snapshot.Verify(); err == nil {
		t.Fatal("mutated payload must fail fingerprint or evidence verification")
	}
}

func TestBuildDailyBarsBacktestSnapshotRejectsInvalidCallerAndPurpose(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, " ", "quant_analysis"); err == nil {
		t.Fatal("blank caller must be rejected")
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "arbitrary"); err == nil {
		t.Fatal("unsupported purpose must be rejected")
	}
	if !strings.HasPrefix(DailyBarsBacktestPayloadKind, "daily_bars_") {
		t.Fatal("unexpected payload kind")
	}
}

func TestBuildDailyBarsBacktestSnapshotAllowsMissingOptionalAmount(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	read.Bars[0].ExactValues.RawAmount = nil
	read.Bars[0].ExactValues.RawAmountEvidence = nil
	read.Bars[0].ExactValues.AmountCNY = nil
	read.Bars[0].ExactValues.AmountCNYEvidence = nil
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	bar := input.Payload.Bars[0]
	if bar.RawAmount != nil || bar.AmountCNY != nil || bar.RawAmountUnit != "" || bar.RawAmountField != "" {
		t.Fatalf("missing optional amount must remain absent without orphan metadata: %+v", bar)
	}
	if _, err := BuildDailyBarsBacktestSnapshot(input, "principal:owner", "quant_analysis"); err != nil {
		t.Fatalf("missing optional amount must not invalidate otherwise usable daily bars: %v", err)
	}
}
