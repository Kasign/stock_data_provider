package storage

import (
	"strings"
	"testing"
)

func TestSchemaStatementsDefineCompleteResearchflowSchema(t *testing.T) {
	statements := SchemaStatements()
	if len(statements) != 12 {
		t.Fatalf("schema statement count = %d, want eleven tables and capacity seed", len(statements))
	}
	schema := strings.Join(statements, "\n")
	for _, table := range []string{
		"researchflow_runs", "researchflow_stages", "researchflow_attempts",
		"researchflow_run_idempotency", "researchflow_result_summaries", "researchflow_outbox",
		"researchflow_workflow_templates", "researchflow_capacity_guard",
		"researchflow_stage_output_resources", "researchflow_run_results", "researchflow_run_evidence",
	} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table+" (") {
			t.Errorf("schema is missing table %s", table)
		}
	}
	for _, fragment := range []string{"result_ref VARCHAR(255) NULL", "INSERT IGNORE INTO researchflow_capacity_guard (guard_id) VALUES (1)", "idx_researchflow_outbox_claim"} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("schema is missing final fragment %q", fragment)
		}
	}
	if strings.Contains(strings.ToUpper(schema), "ALTER TABLE") || strings.Contains(schema, "idx_researchflow_idempotency_run") {
		t.Fatal("current schema contains incremental DDL or an obsolete index")
	}
}
