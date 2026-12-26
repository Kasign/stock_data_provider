package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDailyBarsBacktestPayloadAndManifestMatchSchemas(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := BuildDailyBarsBacktestSnapshot(input, "principal:test-user", "quant_analysis")
	if err != nil {
		t.Fatal(err)
	}
	payloadSchema := compileDailyBarsCloseSeriesSchema(t, "DATA-CTR-009-daily-bars-backtest-payload-2.0.0.schema.json")
	payloadJSON, err := json.Marshal(snapshot.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDailyBarsCloseSeriesSchemaInstance(payloadSchema, payloadJSON); err != nil {
		t.Fatalf("Backtest Payload violates DATA-CTR-009 Schema: %v; JSON: %s", err, payloadJSON)
	}
	manifestSchema := compileDailyBarsCloseSeriesSchema(t, "DATA-CTR-008-snapshot-manifest-2.0.0.schema.json")
	manifestJSON, err := json.Marshal(snapshot.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDailyBarsCloseSeriesSchemaInstance(manifestSchema, manifestJSON); err != nil {
		t.Fatalf("Backtest Manifest violates DATA-CTR-008 2.0.0 Schema: %v; JSON: %s", err, manifestJSON)
	}
}

func TestDailyBarsBacktestPayloadMatchesGolden(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := json.Marshal(input.Payload)
	if err != nil {
		t.Fatal(err)
	}
	goldenPath := filepath.Join("..", "..", "..", "doc", "整体任务规划", "golden", "DATA-CTR-009-daily-bars-backtest-payload-2.0.0.golden.json")
	expected, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read DATA-CTR-009 golden: %v", err)
	}
	var actualCompact, expectedCompact bytes.Buffer
	if err := json.Compact(&actualCompact, actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Compact(&expectedCompact, expected); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actualCompact.Bytes(), expectedCompact.Bytes()) {
		t.Fatalf("Backtest Payload differs from DATA-CTR-009 golden. actual=%s expected=%s", actualCompact.Bytes(), expectedCompact.Bytes())
	}
}

func TestDailyBarsBacktestPayloadWithExcludedBarsMatchesSchema(t *testing.T) {
	query, read := validDailyBarsBacktestFixture()
	bad := read.Bars[0]
	bad.TradeDate = "2026-10-13"
	bad.ExactValues = &DailyBarExactValues{
		Open: "10.00", High: "9.00", Low: "9.50", Close: "10.50",
		OpenEvidence: backtestEvidence("10.00"), HighEvidence: backtestEvidence("9.00"),
		LowEvidence: backtestEvidence("9.50"), CloseEvidence: backtestEvidence("10.50"),
	}
	read.Bars = append(read.Bars, bad)
	input, err := BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := BuildDailyBarsBacktestSnapshot(input, "principal:test-user", "quant_analysis")
	if err != nil {
		t.Fatal(err)
	}
	payloadSchema := compileDailyBarsCloseSeriesSchema(t, "DATA-CTR-009-daily-bars-backtest-payload-2.0.0.schema.json")
	payloadJSON, err := json.Marshal(snapshot.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDailyBarsCloseSeriesSchemaInstance(payloadSchema, payloadJSON); err != nil {
		t.Fatalf("Payload with excluded bar violates DATA-CTR-009 2.0.0 Schema: %v; JSON: %s", err, payloadJSON)
	}
}
