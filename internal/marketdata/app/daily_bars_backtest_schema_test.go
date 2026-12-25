package app

import (
	"encoding/json"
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
	payloadSchema := compileDailyBarsCloseSeriesSchema(t, "DATA-CTR-009-daily-bars-backtest-payload-1.0.0.schema.json")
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
