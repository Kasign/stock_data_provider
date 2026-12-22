package storage

import (
	"strings"
	"testing"
)

func TestMigrationsKeepV1AndAddStrategyStorageInV2(t *testing.T) {
	if MigrationNamespace != "quant" {
		t.Fatalf("MigrationNamespace = %q", MigrationNamespace)
	}
	migrations := Migrations()
	if len(migrations) != 2 || migrations[0].Version != 1 || migrations[0].Description != "create complete Quant schema baseline" || len(migrations[0].Statements) != 2 ||
		migrations[1].Version != 2 || len(migrations[1].Statements) != 2 {
		t.Fatalf("migration sequence = %#v, want V1 with two statements and V2 with two statements", migrations)
	}
	baseline := strings.Join(migrations[0].Statements, "\n")
	for _, table := range []string{"quant_results", "quant_access_audit"} {
		if !strings.Contains(baseline, "CREATE TABLE "+table+" (") {
			t.Errorf("V1 baseline is missing table %s", table)
		}
	}
	strategies := strings.Join(migrations[1].Statements, "\n")
	for _, table := range []string{"quant_strategies", "quant_strategy_versions"} {
		if !strings.Contains(strategies, "CREATE TABLE "+table+" (") {
			t.Errorf("V2 is missing table %s", table)
		}
	}
	for _, fragment := range []string{
		"idx_quant_strategies_created_ref",
		"PRIMARY KEY (strategy_ref, version_number)",
		"fk_quant_strategy_versions_strategy",
	} {
		if !strings.Contains(strategies, fragment) {
			t.Errorf("V2 is missing schema fragment %q", fragment)
		}
	}
	if strings.Contains(strings.ToUpper(strategies), "ALTER TABLE") {
		t.Fatal("strategy storage must be created as a new table, not by altering result storage")
	}
}
