package registry

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRiskDecisionGoldenMatchesSchema 证明 current Golden 样本与文档 Schema 一致。
func TestRiskDecisionGoldenMatchesSchema(t *testing.T) {
	schema := compileQuantSchemaFile(t, "QNT-CTR-004-risk-decision.schema.json")
	goldenPath := filepath.Join("..", "..", "..", "doc", "quant", "golden", "result", "risk-decision.golden.json")
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read current Golden: %v", err)
	}
	if err := validateJSONSchemaInstance(schema, golden); err != nil {
		t.Fatalf("current Golden violates schema: %v", err)
	}
}

// TestRiskDecisionSchemaAcceptsExplanationFields 证明 current 文档 Schema
// 接纳权威 Decision 的四个解释字段。
func TestRiskDecisionSchemaAcceptsExplanationFields(t *testing.T) {
	schema := compileQuantSchemaFile(t, "QNT-CTR-004-risk-decision.schema.json")
	valid := `{"decision_id":"risk-decision-test","status":"reject","rule_set_version":"risk-rules-2026-11","evaluated_at":"2026-11-09T01:00:00Z","system_as_of":"2026-11-09T00:59:00Z","reasons":[{"code":"HARD_GATE","severity":"block","status":"triggered","safe_message":"blocked","evidence_refs":[],"rule_ref":"rule:hard_gate","observed_value":12.5,"expected_range":"0-10","remediation_code":"REDUCE"}],"input_refs":[]}`
	if err := validateJSONSchemaInstance(schema, []byte(valid)); err != nil {
		t.Fatalf("current schema rejected valid explanation fields: %v", err)
	}
}

// TestRiskDecisionSchemaRejectsNonCanonicalExplanation 证明 current Schema
// 对解释字段执行与 Go 侧一致的 canonical 约束。
func TestRiskDecisionSchemaRejectsNonCanonicalExplanation(t *testing.T) {
	schema := compileQuantSchemaFile(t, "QNT-CTR-004-risk-decision.schema.json")
	invalids := []string{
		`{"decision_id":"d","status":"reject","rule_set_version":"risk-rules-2026-11","evaluated_at":"2026-11-09T01:00:00Z","system_as_of":"2026-11-09T00:59:00Z","reasons":[{"code":"R","severity":"block","status":"triggered","safe_message":"x","evidence_refs":[],"rule_ref":" "}],"input_refs":[]}`,
		`{"decision_id":"d","status":"reject","rule_set_version":"risk-rules-2026-11","evaluated_at":"2026-11-09T01:00:00Z","system_as_of":"2026-11-09T00:59:00Z","reasons":[{"code":"R","severity":"block","status":"triggered","safe_message":"x","evidence_refs":[],"expected_range":" "}],"input_refs":[]}`,
		`{"decision_id":"d","status":"reject","rule_set_version":"risk-rules-2026-11","evaluated_at":"2026-11-09T01:00:00Z","system_as_of":"2026-11-09T00:59:00Z","reasons":[{"code":"R","severity":"block","status":"triggered","safe_message":"x","evidence_refs":[],"observed_value":{"nested":1}}],"input_refs":[]}`,
	}
	for _, instance := range invalids {
		if err := validateJSONSchemaInstance(schema, []byte(instance)); err == nil {
			t.Errorf("current schema must reject non-canonical explanation: %s", instance)
		}
	}
}
