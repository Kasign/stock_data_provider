package storage

import (
	"strings"
	"testing"
)

func TestSchemaStatementsDefineFinalNewsBaseline(t *testing.T) {
	statements := SchemaStatements()
	if len(statements) != 6 {
		t.Fatalf("schema statement count = %d, want six tables", len(statements))
	}
	schema := strings.Join(statements, "\n")
	for _, table := range []string{
		"news_items", "news_identifiers", "news_observations", "news_item_versions",
		"news_evidence_snapshots", "news_policies",
	} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table+" (") {
			t.Errorf("baseline is missing table %s", table)
		}
	}
	for _, fragment := range []string{"canonical_url_hash CHAR(64)", "content_fingerprint CHAR(64)", "uk_news_observations_idempotency"} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("baseline is missing schema fragment %q", fragment)
		}
	}
	if strings.Contains(strings.ToUpper(schema), "ALTER TABLE") {
		t.Fatal("current schema must not contain incremental DDL")
	}
}
