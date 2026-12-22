package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

var requiredQuantSchemaColumns = map[string][]string{
	"quant_results": {
		"result_id", "manifest_fingerprint", "result_fingerprint",
		"manifest_json", "payload_json", "created_at",
	},
	"quant_access_audit": {
		"audit_id", "subject_ref", "run_ref", "resource_ref",
		"decision", "reason_code", "authorization_ref", "occurred_at",
	},
	"quant_strategies": {"strategy_ref", "current_version", "created_at", "updated_at"},
	"quant_strategy_versions": {
		"strategy_ref", "version_number", "name", "description", "rule_set_version",
		"algorithm_version", "rules_json", "parameter_schema_json", "default_parameters_json", "created_at",
	},
}

type quantSchemaIndexDefinition struct {
	table   string
	name    string
	unique  bool
	columns []string
}

type quantSchemaIndexState struct {
	unique  bool
	columns []string
}

var requiredQuantSchemaIndexes = []quantSchemaIndexDefinition{
	{table: "quant_results", name: "PRIMARY", unique: true, columns: []string{"result_id"}},
	{table: "quant_access_audit", name: "PRIMARY", unique: true, columns: []string{"audit_id"}},
	{table: "quant_access_audit", name: "idx_quant_access_audit_run_id", columns: []string{"run_ref", "audit_id"}},
	{table: "quant_strategies", name: "PRIMARY", unique: true, columns: []string{"strategy_ref"}},
	{table: "quant_strategies", name: "idx_quant_strategies_created_ref", columns: []string{"created_at", "strategy_ref"}},
	{table: "quant_strategy_versions", name: "PRIMARY", unique: true, columns: []string{"strategy_ref", "version_number"}},
}

// ValidateSchema performs a read-only check of the physical Quant tables,
// required columns and indexes. Migration history alone cannot detect manual
// DDL drift after a migration has been marked applied.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return fmt.Errorf("Quant schema validation requires context and MariaDB")
	}

	const tableNames = "'quant_results', 'quant_access_audit', 'quant_strategies', 'quant_strategy_versions'"
	rows, err := db.QueryContext(ctx, "SELECT table_name, column_name\n"+
		"FROM information_schema.columns\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, ordinal_position")
	if err != nil {
		return fmt.Errorf("inspect Quant schema columns: %w", err)
	}
	columns := make(map[string]map[string]struct{}, len(requiredQuantSchemaColumns))
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read Quant schema columns: %w", err)
		}
		if columns[table] == nil {
			columns[table] = make(map[string]struct{})
		}
		columns[table][column] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read Quant schema columns: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close Quant schema column inspection: %w", err)
	}
	if err := validateQuantSchemaColumns(columns); err != nil {
		return err
	}

	indexRows, err := db.QueryContext(ctx, "SELECT table_name, index_name, non_unique, seq_in_index, column_name\n"+
		"FROM information_schema.statistics\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, index_name, seq_in_index")
	if err != nil {
		return fmt.Errorf("inspect Quant schema indexes: %w", err)
	}
	indexes := make(map[string]map[string]quantSchemaIndexState, len(requiredQuantSchemaColumns))
	for indexRows.Next() {
		var table, name, column string
		var nonUnique, sequence int
		if err := indexRows.Scan(&table, &name, &nonUnique, &sequence, &column); err != nil {
			_ = indexRows.Close()
			return fmt.Errorf("read Quant schema indexes: %w", err)
		}
		if indexes[table] == nil {
			indexes[table] = make(map[string]quantSchemaIndexState)
		}
		state := indexes[table][name]
		state.unique = nonUnique == 0
		state.columns = append(state.columns, column)
		indexes[table][name] = state
	}
	if err := indexRows.Err(); err != nil {
		_ = indexRows.Close()
		return fmt.Errorf("read Quant schema indexes: %w", err)
	}
	if err := indexRows.Close(); err != nil {
		return fmt.Errorf("close Quant schema index inspection: %w", err)
	}
	if err := validateQuantSchemaIndexes(indexes); err != nil {
		return err
	}
	return nil
}

func validateQuantSchemaColumns(actual map[string]map[string]struct{}) error {
	tables := make([]string, 0, len(requiredQuantSchemaColumns))
	for table := range requiredQuantSchemaColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		found, exists := actual[table]
		if !exists {
			return fmt.Errorf("Quant schema is incomplete: required table %s is missing", table)
		}
		missing := make([]string, 0)
		for _, column := range requiredQuantSchemaColumns[table] {
			if _, ok := found[column]; !ok {
				missing = append(missing, column)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return fmt.Errorf("Quant schema is incomplete: table %s is missing required columns: %s", table, strings.Join(missing, ", "))
		}
	}
	return nil
}

func validateQuantSchemaIndexes(actual map[string]map[string]quantSchemaIndexState) error {
	for _, expected := range requiredQuantSchemaIndexes {
		found, exists := actual[expected.table][expected.name]
		if !exists {
			return fmt.Errorf("Quant schema is incomplete: table %s is missing required index %s", expected.table, expected.name)
		}
		if found.unique != expected.unique || !equalQuantSchemaColumns(found.columns, expected.columns) {
			return fmt.Errorf(
				"Quant schema index mismatch: table %s index %s has unique=%t columns=%v; want unique=%t columns=%v",
				expected.table, expected.name, found.unique, found.columns, expected.unique, expected.columns,
			)
		}
	}
	return nil
}

func equalQuantSchemaColumns(left, right []string) bool {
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
