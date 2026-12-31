package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
)

// loadJSONObject reads a JSON document from disk and decodes it into a generic
// value so the test can compare constraint keyword subtrees structurally.
func loadQuantJSONObject(t *testing.T, schemaRef string) map[string]any {
	t.Helper()
	raw, err := researchflowParameterSchemaFiles.ReadFile("schema/" + filepath.Base(schemaRef))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode %s: %v", schemaRef, err)
	}
	return value
}

func TestQuantResearchParameterSchemaRegistryGoldenAndRejections(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := validator.Validate(context.Background(), quantResearchParameterSchemaRef, golden)
	if err != nil {
		t.Fatalf("quant.research golden must satisfy its Schema: %v", err)
	}
	if snapshot.Ref != quantResearchParameterSchemaRef || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected quant.research schema snapshot: %+v", snapshot)
	}

	// 选择策略后，Server 会在校验前把当前定义注入 Stage 参数并冻结到 Run。
	var prepared struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if err := json.Unmarshal(golden, &prepared); err != nil {
		t.Fatal(err)
	}
	prepared.Stages["quant.strategy.evaluate"] = json.RawMessage(`{"strategy_ref":"strategy_test","strategy_definition":{"name":"test strategy","description":"","rules":{"entry":{"combination":"all","rules":[{"rule_id":"entry","metric_code":"momentum_5d","operator":"gt","threshold":"0"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit","metric_code":"momentum_5d","operator":"lt","threshold":"0"}]}},"parameter_schema":{},"default_parameters":{}}}`)
	preparedJSON, err := json.Marshal(prepared)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), quantResearchParameterSchemaRef, preparedJSON); err != nil {
		t.Fatalf("prepared strategy Run parameters with frozen definition must satisfy the current Schema: %v", err)
	}

	invalid := []struct {
		name string
		body string
	}{
		{"root not object", `[]`},
		{"missing stages", `{}`},
		{"extra root key", `{"stages":{},"symbol":"600036.SH"}`},
		{"missing a stage", `{"stages":{"quant.sma20":{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}}}`},
		{"unknown stage", `{"stages":{"quant.sma20":{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":6},"quant.trend":{"symbol":"600036.SH","start_date":"2026-09-01","end_date":"2026-10-30","limit":61},"quant.risk":{"symbol":"600036.SH","trade_date":"2026-11-25"},"ghost":{}}}`},
		{"sma20 limit below floor", `{"stages":{"quant.sma20":{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":19},"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":6},"quant.trend":{"symbol":"600036.SH","start_date":"2026-09-01","end_date":"2026-10-30","limit":61},"quant.risk":{"symbol":"600036.SH","trade_date":"2026-11-25"}}}`},
		{"risk unknown field", `{"stages":{"quant.sma20":{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":6},"quant.trend":{"symbol":"600036.SH","start_date":"2026-09-01","end_date":"2026-10-30","limit":61},"quant.risk":{"symbol":"600036.SH","trade_date":"2026-11-25","start_date":"2026-11-25"}}}`},
	}
	for _, tc := range invalid {
		if _, err := validator.Validate(context.Background(), quantResearchParameterSchemaRef, json.RawMessage(tc.body)); err == nil {
			t.Errorf("%s: invalid parameters were accepted", tc.name)
		}
	}
}

func TestQuantResearchParameterSchemaDocMatchesRegistry(t *testing.T) {
	assertParameterSchemaDocMatchesEmbedded(t, quantResearchParameterSchemaRef)
}

// TestQuantResearchDefsMatchLeafSchemas enforces B2: the four inlined $defs must
// stay structurally identical to the four frozen leaf parameter schemas. JSON
// Schema forbids external $ref in this validator, so these copies are the only
// link; a one-sided edit to a leaf limit must turn this test red.
func TestQuantResearchDefsMatchLeafSchemas(t *testing.T) {
	composite := loadQuantJSONObject(t, quantResearchParameterSchemaRef)
	defs, ok := composite["$defs"].(map[string]any)
	if !ok {
		t.Fatal("quant.research schema is missing $defs")
	}
	leaves := []struct {
		defName string
		path    string
	}{
		{"quantSMA20", quantSMA20ParameterSchemaRef},
		{"quantFactor", quantFactorParameterSchemaRef},
		{"quantTrend", quantTrendParameterSchemaRef},
		{"quantRisk", quantRiskParameterSchemaRef},
	}
	constraintKeys := []string{"type", "properties", "required", "additionalProperties"}
	for _, leaf := range leaves {
		def, ok := defs[leaf.defName].(map[string]any)
		if !ok {
			t.Fatalf("missing $defs.%s", leaf.defName)
		}
		schema := loadQuantJSONObject(t, leaf.path)
		for _, key := range constraintKeys {
			want, wantOK := schema[key]
			got, gotOK := def[key]
			if !wantOK || !gotOK {
				t.Fatalf("%s: constraint key %q presence drifted (leaf=%v def=%v)", leaf.defName, key, wantOK, gotOK)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: constraint %q drifted from leaf schema\ndef: %v\nleaf: %v", leaf.defName, key, got, want)
			}
		}
	}
	if len(defs) != len(leaves) {
		t.Fatalf("$defs count = %d, want %d", len(defs), len(leaves))
	}
}

func TestQuantResearchSchemaNotFoundIsDistinguishable(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), "unknown/quant-research", json.RawMessage(`{"stages":{}}`)); !errors.Is(err, parameterschema.ErrSchemaNotFound) {
		t.Fatalf("unknown quant.research schema ref must be distinguishable, got %v", err)
	}
}
