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
	if len(snapshot.Manifest.Sources) != 1 || snapshot.Manifest.Sources[0].SourceVersion == nil ||
		*snapshot.Manifest.Sources[0].SourceVersion != "eastmoney-stock-api-v1" {
		t.Fatalf("provider data version was not preserved as source version: %+v", snapshot.Manifest.Sources)
	}
	if snapshot.Manifest.Sources[0].ProviderInterfaceVersion != "" {
		t.Fatalf("unknown provider interface version must not be fabricated: %+v", snapshot.Manifest.Sources[0])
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
