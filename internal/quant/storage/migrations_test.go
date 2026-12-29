package storage

import (
	"strings"
	"testing"
)

func TestMigrationsCreateCurrentQuantSchemaWithoutStrategyHistory(t *testing.T) {
	if MigrationNamespace != "quant" {
		t.Fatalf("MigrationNamespace = %q", MigrationNamespace)
	}
	migrations := Migrations()
	if len(migrations) != 2 || migrations[0].Version != 1 || len(migrations[0].Statements) != 2 ||
		migrations[1].Version != 2 || len(migrations[1].Statements) != 1 {
		t.Fatalf("migration sequence = %#v", migrations)
	}
	baseline := strings.Join(migrations[0].Statements, "\n")
	for _, table := range []string{"quant_results", "quant_access_audit"} {
		if !strings.Contains(baseline, "CREATE TABLE "+table+" (") {
			t.Errorf("V1 baseline is missing table %s", table)
		}
	}
	strategies := strings.Join(migrations[1].Statements, "\n")
	if !strings.Contains(strategies, "CREATE TABLE quant_strategies (") {
		t.Fatal("strategy table missing")
	}
	for _, fragment := range []string{"idx_quant_strategies_created_ref", "rules_json", "parameter_schema_json"} {
		if !strings.Contains(strategies, fragment) {
			t.Errorf("strategy schema is missing %q", fragment)
		}
	}
	if strings.Contains(strategies, "quant_strategy_versions") || strings.Contains(strategies, "current_version") ||
		strings.Contains(strategies, "version_number") {
		t.Fatal("strategy storage must not persist version history or version counters")
	}
}
