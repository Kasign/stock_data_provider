package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/result"
)

// TestFactorResearchSeriesPayloadMatchesSchema 验证实际结果与正式 Payload/Envelope Schema 一致。
func TestFactorResearchSeriesPayloadMatchesSchema(t *testing.T) {
	path := filepath.Join("..", "..", "..", "doc", "quant", "golden", "result", "factor-research-series-1.0.0.golden.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := result.DecodeFactorResearchSeriesPayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := compileQuantSchemaFile(t, "QNT-CTR-007-factor-research-series-payload-1.0.0.schema.json")
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateJSONSchemaInstance(schema, encoded); err != nil {
		t.Fatalf("Payload violates Schema: %v", err)
	}

	asOf, err := time.Parse(time.RFC3339Nano, payload.Summary().ResearchSystemAsOf)
	if err != nil {
		t.Fatal(err)
	}
	record, err := result.BuildRecord(manifest.Input{
		ResultType: "factor_research_series", Scope: "market", Period: "5d",
		QualityStatus: "valid", ResultStatus: "completed",
		SchemaVersion: result.EnvelopeSchemaVersion, PayloadSchemaVersion: "1.0.0",
		AlgorithmVersion:     "factor-research-series.v1",
		ParameterFingerprint: "sha256:series-schema-test",
		SystemAsOf:           asOf, InputSnapshotRefs: []string{payload.Summary().BatchSnapshotRef},
	}, payload)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := result.BuildEnvelope(record.Manifest, "authorization-ref:series-schema", payload)
	if err != nil {
		t.Fatal(err)
	}
	envelopeJSON, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	envelopeSchema := compileQuantSchemaFile(t, "QNT-CTR-004-quant-result-envelope-1.0.0.schema.json")
	if err := validateJSONSchemaInstance(envelopeSchema, envelopeJSON); err != nil {
		t.Fatalf("Envelope violates Schema: %v", err)
	}
}
