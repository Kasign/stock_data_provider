package storage

import (
	"strings"
	"testing"
)

func TestMigrationsDefineCompleteQuantBaseline(t *testing.T) {
	if MigrationNamespace != "quant" {
		t.Fatalf("MigrationNamespace = %q", MigrationNamespace)
	}
	migrations := Migrations()
	if len(migrations) != 1 || migrations[0].Version != 1 || len(migrations[0].Statements) != 2 {
		t.Fatalf("migration baseline = %#v, want one V1 with two tables", migrations)
	}
	schema := strings.Join(migrations[0].Statements, "\n")
	for _, table := range []string{"quant_results", "quant_access_audit"} {
		if !strings.Contains(schema, "CREATE TABLE "+table+" (") {
			t.Errorf("baseline is missing table %s", table)
		}
	}
	for _, fragment := range []string{
		"run_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL",
		"idx_quant_access_audit_run_id",
		"decision VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL",
		"reason_code VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL",
		"authorization_ref VARCHAR(255)",
	} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("baseline is missing final schema fragment %q", fragment)
		}
	}
	if strings.Contains(strings.ToUpper(schema), "ALTER TABLE") {
		t.Fatal("fresh baseline must not contain incremental ALTER statements")
	}
}
