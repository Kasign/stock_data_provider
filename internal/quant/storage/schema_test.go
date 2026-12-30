package storage

import (
	"strings"
	"testing"
)

func TestSchemaStatementsCreateCurrentQuantSchemaWithoutStrategyHistory(t *testing.T) {
	statements := SchemaStatements()
	if len(statements) != 3 {
		t.Fatalf("schema statement count = %d, want three tables", len(statements))
	}
	schema := strings.Join(statements, "\n")
	for _, table := range []string{"quant_results", "quant_access_audit", "quant_strategies"} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table+" (") {
			t.Errorf("schema is missing table %s", table)
		}
	}
	for _, fragment := range []string{"idx_quant_strategies_created_ref", "rules_json", "parameter_schema_json"} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("strategy schema is missing %q", fragment)
		}
	}
	for _, obsolete := range []string{"quant_strategy_versions", "current_version", "version_number", "ALTER TABLE"} {
		if strings.Contains(schema, obsolete) {
			t.Errorf("current schema must not contain %q", obsolete)
		}
	}
}
