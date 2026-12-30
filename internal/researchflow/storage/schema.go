package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

var requiredResearchflowSchemaColumns = map[string][]string{
	"researchflow_runs": {
		"run_ref", "status", "version", "system_as_of", "deadline_at",
		"template_ref", "template_fingerprint", "input_snapshot_refs",
		"resolved_template_snapshot", "parameters_snapshot", "originating_request_id",
		"correlation_id", "result_summary_ref", "result_ref", "termination_reason", "created_at",
		"started_at", "finished_at",
	},
	"researchflow_stages": {
		"stage_ref", "run_ref", "stage_code", "status", "version", "required",
		"dependency_stage_refs", "retry_policy_ref", "attempt_no", "retry_at", "output_ref",
		"quality_summary_ref", "diagnostic_refs", "quality_status", "reason_codes",
		"risk_decision", "created_at", "started_at", "finished_at",
	},
	"researchflow_attempts": {
		"attempt_ref", "run_ref", "stage_ref", "attempt_no", "status", "lease_owner",
		"lease_expires_at", "fencing_token", "started_at", "finished_at", "fault_ref", "output_ref",
		"reason_codes", "diagnostic_refs",
	},
	"researchflow_run_idempotency": {
		"caller_ref", "operation", "idempotency_key", "request_fingerprint", "run_ref", "created_at",
	},
	"researchflow_result_summaries": {
		"result_summary_ref", "run_ref", "payload", "created_at",
	},
	"researchflow_run_results": {
		"result_ref", "run_ref", "payload", "created_at",
	},
	"researchflow_outbox": {
		"outbox_ref", "run_ref", "event_type", "idempotency_key",
		"correlation_id", "payload_fingerprint", "payload", "created_at", "published_at",
		"lease_owner", "lease_expires_at", "lease_generation", "next_attempt_at",
		"attempt_count", "last_error_code",
	},
	"researchflow_workflow_templates": {
		"template_ref", "fingerprint", "definition", "updated_at",
	},
	"researchflow_capacity_guard": {
		"guard_id",
	},
	"researchflow_stage_output_resources": {
		"resource_ref", "run_ref", "stage_ref", "attempt_ref", "resource_kind",
		"stage_code", "registry_fingerprint",
		"output_type", "schema_ref", "content", "created_at",
	},
	"researchflow_run_evidence": {
		"run_ref", "news_id", "evidence_ref", "created_at",
	},
}

type researchflowSchemaIndexDefinition struct {
	table   string
	name    string
	unique  bool
	columns []string
}

type researchflowSchemaIndexState struct {
	unique  bool
	columns []string
}

var requiredResearchflowSchemaIndexes = []researchflowSchemaIndexDefinition{
	{table: "researchflow_runs", name: "PRIMARY", unique: true, columns: []string{"run_ref"}},
	{table: "researchflow_runs", name: "idx_researchflow_runs_status_deadline", columns: []string{"status", "deadline_at"}},
	{table: "researchflow_runs", name: "idx_researchflow_runs_correlation", columns: []string{"correlation_id"}},
	{table: "researchflow_stages", name: "PRIMARY", unique: true, columns: []string{"stage_ref"}},
	{table: "researchflow_stages", name: "uq_researchflow_stage_run_code", unique: true, columns: []string{"run_ref", "stage_code"}},
	{table: "researchflow_stages", name: "uq_researchflow_stage_ref_run", unique: true, columns: []string{"stage_ref", "run_ref"}},
	{table: "researchflow_stages", name: "idx_researchflow_stages_run_status", columns: []string{"run_ref", "status"}},
	{table: "researchflow_attempts", name: "PRIMARY", unique: true, columns: []string{"attempt_ref"}},
	{table: "researchflow_attempts", name: "uq_researchflow_attempt_stage_no", unique: true, columns: []string{"stage_ref", "attempt_no"}},
	{table: "researchflow_attempts", name: "uq_researchflow_attempt_stage_fencing", unique: true, columns: []string{"stage_ref", "fencing_token"}},
	{table: "researchflow_attempts", name: "idx_researchflow_attempts_run_status", columns: []string{"run_ref", "status"}},
	{table: "researchflow_attempts", name: "idx_researchflow_attempts_lease", columns: []string{"status", "lease_expires_at"}},
	{table: "researchflow_run_idempotency", name: "PRIMARY", unique: true, columns: []string{"caller_ref", "operation", "idempotency_key"}},
	{table: "researchflow_run_idempotency", name: "uq_researchflow_idempotency_run", unique: true, columns: []string{"run_ref"}},
	{table: "researchflow_result_summaries", name: "PRIMARY", unique: true, columns: []string{"result_summary_ref"}},
	{table: "researchflow_result_summaries", name: "uq_researchflow_result_summary_run", unique: true, columns: []string{"run_ref"}},
	{table: "researchflow_run_results", name: "PRIMARY", unique: true, columns: []string{"result_ref"}},
	{table: "researchflow_run_results", name: "uq_researchflow_run_result_run", unique: true, columns: []string{"run_ref"}},
	{table: "researchflow_outbox", name: "PRIMARY", unique: true, columns: []string{"outbox_ref"}},
	{table: "researchflow_outbox", name: "uq_researchflow_outbox_run_event", unique: true, columns: []string{"run_ref", "event_type"}},
	{table: "researchflow_outbox", name: "uq_researchflow_outbox_idempotency", unique: true, columns: []string{"idempotency_key"}},
	{table: "researchflow_outbox", name: "idx_researchflow_outbox_pending", columns: []string{"published_at", "created_at"}},
	{table: "researchflow_outbox", name: "idx_researchflow_outbox_claim", columns: []string{"published_at", "next_attempt_at", "lease_expires_at", "created_at"}},
	{table: "researchflow_workflow_templates", name: "PRIMARY", unique: true, columns: []string{"template_ref"}},
	{table: "researchflow_workflow_templates", name: "idx_researchflow_templates_fingerprint", columns: []string{"fingerprint"}},
	{table: "researchflow_capacity_guard", name: "PRIMARY", unique: true, columns: []string{"guard_id"}},
	{table: "researchflow_stage_output_resources", name: "PRIMARY", unique: true, columns: []string{"resource_ref"}},
	{table: "researchflow_stage_output_resources", name: "uq_researchflow_stage_output_attempt_kind", unique: true, columns: []string{"attempt_ref", "resource_kind"}},
	{table: "researchflow_stage_output_resources", name: "idx_researchflow_stage_output_run_stage", columns: []string{"run_ref", "stage_ref"}},
	{table: "researchflow_run_evidence", name: "PRIMARY", unique: true, columns: []string{"run_ref", "news_id"}},
	{table: "researchflow_run_evidence", name: "idx_researchflow_run_evidence_run", columns: []string{"run_ref"}},
}

// ValidateSchema performs a read-only check of the physical Researchflow
// tables, columns and indexes. Applied migration checksums do not detect
// manual DDL drift after a migration has been recorded as applied.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return fmt.Errorf("Researchflow schema validation requires context and MariaDB")
	}

	const tableNames = "'researchflow_runs', 'researchflow_stages', 'researchflow_attempts', " +
		"'researchflow_run_idempotency', 'researchflow_result_summaries', 'researchflow_run_results', 'researchflow_outbox', " +
		"'researchflow_workflow_templates', 'researchflow_capacity_guard', 'researchflow_stage_output_resources', " +
		"'researchflow_run_evidence'"
	rows, err := db.QueryContext(ctx, "SELECT table_name, column_name\n"+
		"FROM information_schema.columns\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, ordinal_position")
	if err != nil {
		return fmt.Errorf("inspect Researchflow schema columns: %w", err)
	}
	columns := make(map[string]map[string]struct{}, len(requiredResearchflowSchemaColumns))
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read Researchflow schema columns: %w", err)
		}
		if columns[table] == nil {
			columns[table] = make(map[string]struct{})
		}
		columns[table][column] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read Researchflow schema columns: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close Researchflow schema column inspection: %w", err)
	}
	if err := validateResearchflowSchemaColumns(columns); err != nil {
		return err
	}

	indexRows, err := db.QueryContext(ctx, "SELECT table_name, index_name, non_unique, seq_in_index, column_name\n"+
		"FROM information_schema.statistics\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, index_name, seq_in_index")
	if err != nil {
		return fmt.Errorf("inspect Researchflow schema indexes: %w", err)
	}
	indexes := make(map[string]map[string]researchflowSchemaIndexState, len(requiredResearchflowSchemaColumns))
	for indexRows.Next() {
		var table, name, column string
		var nonUnique, sequence int
		if err := indexRows.Scan(&table, &name, &nonUnique, &sequence, &column); err != nil {
			_ = indexRows.Close()
			return fmt.Errorf("read Researchflow schema indexes: %w", err)
		}
		if indexes[table] == nil {
			indexes[table] = make(map[string]researchflowSchemaIndexState)
		}
		state := indexes[table][name]
		state.unique = nonUnique == 0
		state.columns = append(state.columns, column)
		indexes[table][name] = state
	}
	if err := indexRows.Err(); err != nil {
		_ = indexRows.Close()
		return fmt.Errorf("read Researchflow schema indexes: %w", err)
	}
	if err := indexRows.Close(); err != nil {
		return fmt.Errorf("close Researchflow schema index inspection: %w", err)
	}
	if err := validateResearchflowSchemaIndexes(indexes); err != nil {
		return err
	}
	return nil
}

func validateResearchflowSchemaColumns(actual map[string]map[string]struct{}) error {
	tables := make([]string, 0, len(requiredResearchflowSchemaColumns))
	for table := range requiredResearchflowSchemaColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		found, exists := actual[table]
		if !exists {
			return fmt.Errorf("Researchflow schema is incomplete: required table %s is missing", table)
		}
		missing := make([]string, 0)
		for _, column := range requiredResearchflowSchemaColumns[table] {
			if _, ok := found[column]; !ok {
				missing = append(missing, column)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return fmt.Errorf("Researchflow schema is incomplete: table %s is missing required columns: %s", table, strings.Join(missing, ", "))
		}
	}
	return nil
}

func validateResearchflowSchemaIndexes(actual map[string]map[string]researchflowSchemaIndexState) error {
	for _, expected := range requiredResearchflowSchemaIndexes {
		found, exists := actual[expected.table][expected.name]
		if !exists {
			return fmt.Errorf("Researchflow schema is incomplete: table %s is missing required index %s", expected.table, expected.name)
		}
		if found.unique != expected.unique || !equalResearchflowSchemaColumns(found.columns, expected.columns) {
			return fmt.Errorf(
				"Researchflow schema index mismatch: table %s index %s has unique=%t columns=%v; want unique=%t columns=%v",
				expected.table, expected.name, found.unique, found.columns, expected.unique, expected.columns,
			)
		}
	}
	return nil
}

func equalResearchflowSchemaColumns(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// SchemaStatements 返回当前模块的完整数据库结构。
// 建表语句允许重复执行，服务重启时不会因表已存在而失败。
func SchemaStatements() []string {
	return []string{
		"CREATE TABLE IF NOT EXISTS researchflow_runs (\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tstatus VARCHAR(16) NOT NULL,\n\t\t\t\t\tversion BIGINT UNSIGNED NOT NULL,\n\t\t\t\t\tsystem_as_of CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tdeadline_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\ttemplate_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\t\n\t\t\t\t\ttemplate_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tinput_snapshot_refs LONGTEXT NOT NULL,\n\t\t\t\t\tresolved_template_snapshot LONGTEXT NOT NULL,\n\t\t\t\t\tparameters_snapshot LONGTEXT NOT NULL,\n\t\t\t\t\toriginating_request_id VARCHAR(128) NULL,\n\t\t\t\t\tcorrelation_id VARCHAR(128) NOT NULL,\n\t\t\t\t\tresult_summary_ref VARCHAR(255) NULL,\n\t\t\t\t\tresult_ref VARCHAR(255) NULL,\n\t\t\t\t\ttermination_reason VARCHAR(64) NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tstarted_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tfinished_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tPRIMARY KEY (run_ref),\n\t\t\t\t\tKEY idx_researchflow_runs_status_deadline (status, deadline_at),\n\t\t\t\t\tKEY idx_researchflow_runs_correlation (correlation_id)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_stages (\n\t\t\t\t\tstage_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tstage_code VARCHAR(128) NOT NULL,\n\t\t\t\t\tstatus VARCHAR(16) NOT NULL,\n\t\t\t\t\tversion BIGINT UNSIGNED NOT NULL,\n\t\t\t\t\trequired TINYINT(1) NOT NULL,\n\t\t\t\t\tdependency_stage_refs LONGTEXT NOT NULL,\n\t\t\t\t\tretry_policy_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tattempt_no INT UNSIGNED NOT NULL DEFAULT 0,\n\t\t\t\t\tretry_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\toutput_ref VARCHAR(255) NULL,\n\t\t\t\t\tquality_summary_ref VARCHAR(255) NULL,\n\t\t\t\t\tdiagnostic_refs LONGTEXT NOT NULL,\n\t\t\t\t\tquality_status VARCHAR(16) NULL,\n\t\t\t\t\treason_codes LONGTEXT NOT NULL,\n\t\t\t\t\trisk_decision VARCHAR(16) NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tstarted_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tfinished_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tPRIMARY KEY (stage_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_stage_run_code (run_ref, stage_code),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_stage_ref_run (stage_ref, run_ref),\n\t\t\t\t\tKEY idx_researchflow_stages_run_status (run_ref, status),\n\t\t\t\t\tCONSTRAINT fk_researchflow_stages_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_attempts (\n\t\t\t\t\tattempt_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tstage_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tattempt_no INT UNSIGNED NOT NULL,\n\t\t\t\t\tstatus VARCHAR(16) NOT NULL,\n\t\t\t\t\tlease_owner VARCHAR(128) NULL,\n\t\t\t\t\tlease_expires_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tfencing_token BIGINT UNSIGNED NOT NULL,\n\t\t\t\t\tstarted_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tfinished_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tfault_ref VARCHAR(255) NULL,\n\t\t\t\t\toutput_ref VARCHAR(255) NULL,\n\t\t\t\t\treason_codes LONGTEXT NOT NULL,\n\t\t\t\t\tdiagnostic_refs LONGTEXT NOT NULL,\n\t\t\t\t\tPRIMARY KEY (attempt_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_attempt_stage_no (stage_ref, attempt_no),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_attempt_stage_fencing (stage_ref, fencing_token),\n\t\t\t\t\tKEY idx_researchflow_attempts_run_status (run_ref, status),\n\t\t\t\t\tKEY idx_researchflow_attempts_lease (status, lease_expires_at),\n\t\t\t\t\tCONSTRAINT fk_researchflow_attempts_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref),\n\t\t\t\t\tCONSTRAINT fk_researchflow_attempts_stage FOREIGN KEY (stage_ref, run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_stages (stage_ref, run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_run_idempotency (\n\t\t\t\t\tcaller_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\toperation VARCHAR(64) NOT NULL,\n\t\t\t\t\tidempotency_key VARCHAR(128) NOT NULL,\n\t\t\t\t\trequest_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (caller_ref, operation, idempotency_key),\n\tUNIQUE KEY uq_researchflow_idempotency_run (run_ref),\n\t\t\t\t\tCONSTRAINT fk_researchflow_idempotency_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_result_summaries (\n\t\t\t\t\tresult_summary_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tpayload LONGTEXT NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (result_summary_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_result_summary_run (run_ref),\n\t\t\t\t\tCONSTRAINT fk_researchflow_result_summaries_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_outbox (\n\t\t\t\t\toutbox_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tevent_type VARCHAR(128) NOT NULL,\n\t\t\t\t\tidempotency_key VARCHAR(255) NOT NULL,\n\t\t\t\t\tcorrelation_id VARCHAR(128) NOT NULL,\n\t\t\t\t\tpayload_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tpayload LONGTEXT NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tpublished_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\tlease_owner VARCHAR(128) NULL,\n\tlease_expires_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\tlease_generation BIGINT UNSIGNED NOT NULL DEFAULT 0,\n\tnext_attempt_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\tattempt_count INT UNSIGNED NOT NULL DEFAULT 0,\n\t\t\t\t\tlast_error_code VARCHAR(128) NULL,\n\t\t\t\t\tPRIMARY KEY (outbox_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_outbox_run_event (run_ref, event_type),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_outbox_idempotency (idempotency_key),\n\t\t\t\t\tKEY idx_researchflow_outbox_pending (published_at, created_at),\n\tKEY idx_researchflow_outbox_claim (published_at, next_attempt_at, lease_expires_at, created_at),\n\t\t\t\t\tCONSTRAINT fk_researchflow_outbox_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_workflow_templates (\n\t\t\t\t\ttemplate_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tfingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tdefinition LONGTEXT NOT NULL,\n\t\t\t\t\tupdated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (template_ref),\n\t\t\t\t\tKEY idx_researchflow_templates_fingerprint (fingerprint)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_capacity_guard (\n\t\t\t\t\tguard_id TINYINT UNSIGNED NOT NULL,\n\t\t\t\t\tPRIMARY KEY (guard_id)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_stage_output_resources (\n\t\t\t\t\tresource_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tstage_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tattempt_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tresource_kind VARCHAR(24) NOT NULL,\n\t\t\t\t\tstage_code VARCHAR(128) NOT NULL,\n\t\t\t\t\t\n\t\t\t\t\t\n\t\t\t\t\tregistry_fingerprint VARCHAR(80) NOT NULL,\n\t\t\t\t\toutput_type VARCHAR(128) NOT NULL,\n\t\t\t\t\tschema_ref VARCHAR(512) NOT NULL,\n\t\t\t\t\tcontent LONGTEXT NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (resource_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_stage_output_attempt_kind (attempt_ref, resource_kind),\n\t\t\t\t\tKEY idx_researchflow_stage_output_run_stage (run_ref, stage_ref),\n\t\t\t\tCONSTRAINT chk_researchflow_stage_output_kind CHECK (resource_kind IN ('payload', 'quality_summary')),\n\t\t\t\tCONSTRAINT fk_researchflow_stage_output_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref),\n\t\t\t\tCONSTRAINT fk_researchflow_stage_output_stage FOREIGN KEY (stage_ref, run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_stages (stage_ref, run_ref),\n\t\t\t\tCONSTRAINT fk_researchflow_stage_output_attempt FOREIGN KEY (attempt_ref)\n\t\t\t\t\t\tREFERENCES researchflow_attempts (attempt_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"INSERT IGNORE INTO researchflow_capacity_guard (guard_id) VALUES (1)",
		"CREATE TABLE IF NOT EXISTS researchflow_run_results (\n\t\t\t\t\tresult_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tpayload LONGTEXT NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (result_ref),\n\t\t\t\t\tUNIQUE KEY uq_researchflow_run_result_run (run_ref),\n\t\t\t\t\tCONSTRAINT fk_researchflow_run_results_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS researchflow_run_evidence (\n\t\t\t\t\trun_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tnews_id VARCHAR(255) NOT NULL,\n\t\t\t\t\tevidence_ref VARCHAR(255) NOT NULL,\n\t\t\t\t\tcreated_at CHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (run_ref, news_id),\n\t\t\t\t\tKEY idx_researchflow_run_evidence_run (run_ref),\n\t\t\t\t\tCONSTRAINT fk_researchflow_run_evidence_run FOREIGN KEY (run_ref)\n\t\t\t\t\t\tREFERENCES researchflow_runs (run_ref)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
	}
}
