package storage

import (
	"strings"
	"testing"
)

func TestSchemaStatementsCreateOnlyCurrentResearchSchema(t *testing.T) {
	statements := SchemaStatements()
	if len(statements) != 6 {
		t.Fatalf("schema statement count = %d, want six tables", len(statements))
	}
	schema := strings.Join(statements, "\n")
	for _, table := range []string{"research_aggregate_heads", "research_context_versions", "research_evidence_records", "research_event_versions", "research_claim_versions", "research_notification_outbox"} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table) {
			t.Errorf("current schema does not create %s", table)
		}
	}
	for _, fragment := range []string{"system_as_of CHAR(30)", "system_observed_at CHAR(30)", "available_at CHAR(30)", "event_version BIGINT UNSIGNED NOT NULL", "claim_version BIGINT UNSIGNED NOT NULL", "uq_research_outbox_idempotency"} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("current schema missing %q", fragment)
		}
	}
	if strings.Contains(strings.ToUpper(schema), "ALTER TABLE") {
		t.Fatal("current schema must not contain incremental DDL")
	}
}
