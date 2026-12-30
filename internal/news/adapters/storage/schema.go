package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// requiredNewsSchemaColumns 是从 News 当前 Migration V1 提取的物理列契约。
// Migration 仍是唯一 DDL 来源；这里仅声明启动校验需要的列名。
var requiredNewsSchemaColumns = map[string][]string{
	"news_items": {
		"news_id", "canonical_url", "canonical_url_hash", "title", "publisher_name", "publisher_domain", "author", "published_date", "published_at", "content_json", "content_fingerprint", "created_at", "updated_at",
	},
	"news_identifiers": {
		"source_id", "identifier_hash", "identifier_value", "news_id", "created_at",
	},
	"news_observations": {
		"observation_id", "idempotency_key", "source_id", "provider_code", "query_dimension", "endpoint_id", "source_policy_version_id", "endpoint_policy_version_id", "provider_output_policy_ref", "provider_output_policy_version_id", "policy_evaluated_at", "candidate_json", "observed_at", "retention_until", "payload_purged_at", "identity_status", "news_id", "reason_code",
	},
	"news_item_versions": {
		"version_id", "news_id", "version_no", "fingerprint", "title", "publisher_name", "publisher_domain", "author", "published_date", "published_at", "content_json", "observed_at", "observation_id",
	},
	"news_evidence_snapshots": {
		"snapshot_ref", "caller_ref", "filters_fingerprint", "page_size", "system_as_of", "sort_version", "created_at", "expires_at", "item_count", "payload_json", "payload_hash",
	},
	"news_policy_versions": {
		"policy_type", "policy_ref", "policy_version", "payload_json", "payload_hash", "created_at",
	},
	"news_current_policy_versions": {
		"policy_type", "policy_ref", "policy_version", "updated_at",
	},
}

type newsSchemaIndexDefinition struct {
	table   string
	name    string
	unique  bool
	columns []string
}

type newsSchemaIndexState struct {
	unique  bool
	columns []string
}

// requiredNewsSchemaIndexes 覆盖 Migration V1 声明的全部主键、唯一键和普通索引。
var requiredNewsSchemaIndexes = []newsSchemaIndexDefinition{
	{table: "news_items", name: "PRIMARY", unique: true, columns: []string{"news_id"}},
	{table: "news_items", name: "uk_news_items_canonical_url_hash", unique: true, columns: []string{"canonical_url_hash"}},
	{table: "news_identifiers", name: "PRIMARY", unique: true, columns: []string{"source_id", "identifier_hash"}},
	{table: "news_identifiers", name: "idx_news_identifiers_news", unique: false, columns: []string{"news_id"}},
	{table: "news_observations", name: "PRIMARY", unique: true, columns: []string{"observation_id"}},
	{table: "news_observations", name: "uk_news_observations_idempotency", unique: true, columns: []string{"idempotency_key"}},
	{table: "news_observations", name: "uk_news_observations_id_news", unique: true, columns: []string{"observation_id", "news_id"}},
	{table: "news_observations", name: "idx_news_observations_source_time", unique: false, columns: []string{"source_id", "observed_at"}},
	{table: "news_observations", name: "idx_news_observations_news_time", unique: false, columns: []string{"news_id", "observed_at"}},
	{table: "news_observations", name: "idx_news_observations_retention", unique: false, columns: []string{"retention_until", "observation_id"}},
	{table: "news_item_versions", name: "PRIMARY", unique: true, columns: []string{"version_id"}},
	{table: "news_item_versions", name: "uk_news_versions_number", unique: true, columns: []string{"news_id", "version_no"}},
	{table: "news_item_versions", name: "uk_news_versions_id_news", unique: true, columns: []string{"version_id", "news_id"}},
	{table: "news_item_versions", name: "idx_news_versions_fingerprint", unique: false, columns: []string{"news_id", "fingerprint"}},
	{table: "news_item_versions", name: "idx_news_versions_observed", unique: false, columns: []string{"news_id", "observed_at", "version_no"}},
	{table: "news_evidence_snapshots", name: "PRIMARY", unique: true, columns: []string{"snapshot_ref"}},
	{table: "news_evidence_snapshots", name: "idx_news_snapshot_caller_expiry", unique: false, columns: []string{"caller_ref", "expires_at"}},
	{table: "news_evidence_snapshots", name: "idx_news_snapshot_expiry", unique: false, columns: []string{"expires_at"}},
	{table: "news_policy_versions", name: "PRIMARY", unique: true, columns: []string{"policy_type", "policy_ref", "policy_version"}},
	{table: "news_policy_versions", name: "idx_news_policy_versions_created", unique: false, columns: []string{"policy_type", "policy_ref", "created_at"}},
	{table: "news_current_policy_versions", name: "PRIMARY", unique: true, columns: []string{"policy_type", "policy_ref"}},
	{table: "news_current_policy_versions", name: "idx_news_current_policy_version", unique: false, columns: []string{"policy_type", "policy_ref", "policy_version"}},
}

type newsSchemaForeignKeyDefinition struct {
	table             string
	name              string
	columns           []string
	referencedTable   string
	referencedColumns []string
}

type newsSchemaForeignKeyState struct {
	table             string
	columns           []string
	referencedTable   string
	referencedColumns []string
}

// requiredNewsSchemaForeignKeys 覆盖 Migration V1 的全部外键及列顺序。
var requiredNewsSchemaForeignKeys = []newsSchemaForeignKeyDefinition{
	{table: "news_identifiers", name: "fk_news_identifiers_item", columns: []string{"news_id"}, referencedTable: "news_items", referencedColumns: []string{"news_id"}},
	{table: "news_observations", name: "fk_news_observations_item", columns: []string{"news_id"}, referencedTable: "news_items", referencedColumns: []string{"news_id"}},
	{table: "news_item_versions", name: "fk_news_versions_item", columns: []string{"news_id"}, referencedTable: "news_items", referencedColumns: []string{"news_id"}},
	{table: "news_item_versions", name: "fk_news_versions_observation", columns: []string{"observation_id"}, referencedTable: "news_observations", referencedColumns: []string{"observation_id"}},
	{table: "news_current_policy_versions", name: "fk_news_current_policy_version", columns: []string{"policy_type", "policy_ref", "policy_version"}, referencedTable: "news_policy_versions", referencedColumns: []string{"policy_type", "policy_ref", "policy_version"}},
}

// ValidateSchema 只读检查 News 物理表、必需列、Migration V1 索引及外键。
// Migration History/Checksum 无法发现迁移完成后的人工 DDL 漂移；
// 因此 Root Server 必须在创建业务 Repository 前执行本检查。
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return fmt.Errorf("News schema validation requires context and MariaDB")
	}

	const tableNames = "'news_items', 'news_identifiers', 'news_observations', 'news_item_versions', 'news_evidence_snapshots', 'news_policy_versions', 'news_current_policy_versions'"
	tableRows, err := db.QueryContext(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND LEFT(table_name, 5) = 'news_' ORDER BY table_name")
	if err != nil {
		return fmt.Errorf("inspect News schema tables: %w", err)
	}
	actualTables := make([]string, 0, len(requiredNewsSchemaColumns))
	for tableRows.Next() {
		var table string
		if err := tableRows.Scan(&table); err != nil {
			_ = tableRows.Close()
			return fmt.Errorf("read News schema tables: %w", err)
		}
		actualTables = append(actualTables, table)
	}
	if err := tableRows.Err(); err != nil {
		_ = tableRows.Close()
		return fmt.Errorf("read News schema tables: %w", err)
	}
	if err := tableRows.Close(); err != nil {
		return fmt.Errorf("close News schema table inspection: %w", err)
	}
	if err := validateNewsSchemaTableSet(actualTables); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT table_name, column_name\n"+
		"FROM information_schema.columns\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, ordinal_position")
	if err != nil {
		return fmt.Errorf("inspect News schema columns: %w", err)
	}
	columns := make(map[string]map[string]struct{}, len(requiredNewsSchemaColumns))
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read News schema columns: %w", err)
		}
		if columns[table] == nil {
			columns[table] = make(map[string]struct{})
		}
		columns[table][column] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read News schema columns: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close News schema column inspection: %w", err)
	}
	if err := validateNewsSchemaColumns(columns); err != nil {
		return err
	}

	indexRows, err := db.QueryContext(ctx, "SELECT table_name, index_name, non_unique, seq_in_index, column_name\n"+
		"FROM information_schema.statistics\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+")\n"+
		"ORDER BY table_name, index_name, seq_in_index")
	if err != nil {
		return fmt.Errorf("inspect News schema indexes: %w", err)
	}
	indexes := make(map[string]map[string]newsSchemaIndexState, len(requiredNewsSchemaColumns))
	for indexRows.Next() {
		var table, name, column string
		var nonUnique, sequence int
		if err := indexRows.Scan(&table, &name, &nonUnique, &sequence, &column); err != nil {
			_ = indexRows.Close()
			return fmt.Errorf("read News schema indexes: %w", err)
		}
		if indexes[table] == nil {
			indexes[table] = make(map[string]newsSchemaIndexState)
		}
		state := indexes[table][name]
		state.unique = nonUnique == 0
		state.columns = append(state.columns, column)
		indexes[table][name] = state
	}
	if err := indexRows.Err(); err != nil {
		_ = indexRows.Close()
		return fmt.Errorf("read News schema indexes: %w", err)
	}
	if err := indexRows.Close(); err != nil {
		return fmt.Errorf("close News schema index inspection: %w", err)
	}
	if err := validateNewsSchemaIndexes(indexes); err != nil {
		return err
	}

	foreignKeyRows, err := db.QueryContext(ctx, "SELECT constraint_name, table_name, column_name, referenced_table_name, referenced_column_name, ordinal_position\n"+
		"FROM information_schema.key_column_usage\n"+
		"WHERE table_schema = DATABASE() AND table_name IN ("+tableNames+") AND referenced_table_name IS NOT NULL\n"+
		"ORDER BY constraint_name, ordinal_position")
	if err != nil {
		return fmt.Errorf("inspect News schema foreign keys: %w", err)
	}
	foreignKeys := make(map[string]newsSchemaForeignKeyState, len(requiredNewsSchemaForeignKeys))
	for foreignKeyRows.Next() {
		var name, table, column, referencedTable, referencedColumn string
		var sequence int
		if err := foreignKeyRows.Scan(&name, &table, &column, &referencedTable, &referencedColumn, &sequence); err != nil {
			_ = foreignKeyRows.Close()
			return fmt.Errorf("read News schema foreign keys: %w", err)
		}
		state := foreignKeys[name]
		if state.table != "" && (state.table != table || state.referencedTable != referencedTable) {
			_ = foreignKeyRows.Close()
			return fmt.Errorf("News schema foreign key %s spans inconsistent tables", name)
		}
		state.table = table
		state.referencedTable = referencedTable
		state.columns = append(state.columns, column)
		state.referencedColumns = append(state.referencedColumns, referencedColumn)
		foreignKeys[name] = state
	}
	if err := foreignKeyRows.Err(); err != nil {
		_ = foreignKeyRows.Close()
		return fmt.Errorf("read News schema foreign keys: %w", err)
	}
	if err := foreignKeyRows.Close(); err != nil {
		return fmt.Errorf("close News schema foreign key inspection: %w", err)
	}
	return validateNewsSchemaForeignKeys(foreignKeys)
}

func validateNewsSchemaTableSet(actual []string) error {
	expected := make([]string, 0, len(requiredNewsSchemaColumns))
	for table := range requiredNewsSchemaColumns {
		expected = append(expected, table)
	}
	sort.Strings(expected)
	actual = append([]string(nil), actual...)
	sort.Strings(actual)
	if len(actual) != len(expected) {
		return fmt.Errorf("News schema table set mismatch: found %v; want %v", actual, expected)
	}
	for i := range expected {
		if actual[i] != expected[i] {
			return fmt.Errorf("News schema table set mismatch: found %v; want %v", actual, expected)
		}
	}
	return nil
}

func validateNewsSchemaColumns(actual map[string]map[string]struct{}) error {
	tables := make([]string, 0, len(requiredNewsSchemaColumns))
	for table := range requiredNewsSchemaColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		found, exists := actual[table]
		if !exists {
			return fmt.Errorf("News schema is incomplete: required table %s is missing", table)
		}
		missing := make([]string, 0)
		for _, column := range requiredNewsSchemaColumns[table] {
			if _, ok := found[column]; !ok {
				missing = append(missing, column)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return fmt.Errorf("News schema is incomplete: table %s is missing required columns: %s", table, strings.Join(missing, ", "))
		}
	}
	return nil
}

func validateNewsSchemaIndexes(actual map[string]map[string]newsSchemaIndexState) error {
	for _, expected := range requiredNewsSchemaIndexes {
		found, exists := actual[expected.table][expected.name]
		if !exists {
			return fmt.Errorf("News schema is incomplete: table %s is missing required index %s", expected.table, expected.name)
		}
		if found.unique != expected.unique || !equalNewsSchemaColumns(found.columns, expected.columns) {
			return fmt.Errorf(
				"News schema index mismatch: table %s index %s has unique=%t columns=%v; want unique=%t columns=%v",
				expected.table, expected.name, found.unique, found.columns, expected.unique, expected.columns,
			)
		}
	}
	return nil
}

func equalNewsSchemaColumns(left, right []string) bool {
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

func validateNewsSchemaForeignKeys(actual map[string]newsSchemaForeignKeyState) error {
	for _, expected := range requiredNewsSchemaForeignKeys {
		found, exists := actual[expected.name]
		if !exists {
			return fmt.Errorf("News schema is incomplete: table %s is missing foreign key %s", expected.table, expected.name)
		}
		if found.table != expected.table ||
			found.referencedTable != expected.referencedTable ||
			!equalNewsSchemaColumns(found.columns, expected.columns) ||
			!equalNewsSchemaColumns(found.referencedColumns, expected.referencedColumns) {
			return fmt.Errorf(
				"News schema foreign key mismatch: %s has table=%s columns=%v references=%s%v; want table=%s columns=%v references=%s%v",
				expected.name, found.table, found.columns, found.referencedTable, found.referencedColumns,
				expected.table, expected.columns, expected.referencedTable, expected.referencedColumns,
			)
		}
	}
	if len(actual) != len(requiredNewsSchemaForeignKeys) {
		return fmt.Errorf("News schema foreign key set mismatch: found %d constraints; want %d", len(actual), len(requiredNewsSchemaForeignKeys))
	}
	return nil
}

// SchemaStatements 返回当前模块的完整数据库结构。
// 建表语句允许重复执行，服务重启时不会因表已存在而失败。
func SchemaStatements() []string {
	return []string{
		"CREATE TABLE IF NOT EXISTS news_items (\n  news_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n  canonical_url MEDIUMTEXT NULL,\n  canonical_url_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL,\n  title TEXT NOT NULL,\n  publisher_name VARCHAR(512) NOT NULL DEFAULT '',\n  publisher_domain VARCHAR(253) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n  author VARCHAR(512) NOT NULL DEFAULT '',\n  published_date DATE NULL,\n  published_at DATETIME(6) NULL,\n  content_json JSON NOT NULL,\n  content_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),\n  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),\n  PRIMARY KEY (news_id),\n  UNIQUE KEY uk_news_items_canonical_url_hash (canonical_url_hash)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_identifiers (\n  source_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n  identifier_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n  identifier_value MEDIUMTEXT NOT NULL,\n  news_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),\n  PRIMARY KEY (source_id, identifier_hash),\n  KEY idx_news_identifiers_news (news_id),\n  CONSTRAINT fk_news_identifiers_item FOREIGN KEY (news_id) REFERENCES news_items (news_id)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_observations (\n\t\t\t\t\tobservation_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tidempotency_key VARCHAR(191) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tsource_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tprovider_code VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tquery_dimension VARCHAR(128) NOT NULL DEFAULT '',\n\tendpoint_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\t\t\t\t\tsource_policy_version_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\t\t\t\t\tendpoint_policy_version_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\tprovider_output_policy_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\tprovider_output_policy_version_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\t\t\t\t\tpolicy_evaluated_at DATETIME(6) NULL,\n\t\t\t\t\tcandidate_json JSON NOT NULL,\n\t\t\t\t\tobserved_at DATETIME(6) NOT NULL,\n\tretention_until DATETIME(6) NULL,\n\tpayload_purged_at DATETIME(6) NULL,\n\t\t\t\t\tidentity_status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tnews_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NULL,\n\t\t\t\t\treason_code VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\t\t\t\t\tPRIMARY KEY (observation_id),\n\t\t\t\t\tUNIQUE KEY uk_news_observations_idempotency (idempotency_key),\n\tUNIQUE KEY uk_news_observations_id_news (observation_id, news_id),\n\t\t\t\t\tKEY idx_news_observations_source_time (source_id, observed_at),\n\t\t\t\t\tKEY idx_news_observations_news_time (news_id, observed_at),\n\tKEY idx_news_observations_retention (retention_until, observation_id),\n\t\t\t\t\tCONSTRAINT fk_news_observations_item FOREIGN KEY (news_id) REFERENCES news_items (news_id)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_item_versions (\n\t\t\t\t\tversion_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tnews_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tversion_no BIGINT UNSIGNED NOT NULL,\n\t\t\t\t\tfingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\ttitle TEXT NOT NULL,\n\t\t\t\t\tpublisher_name VARCHAR(512) NOT NULL DEFAULT '',\n\t\t\t\t\tpublisher_domain VARCHAR(253) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',\n\t\t\t\t\tauthor VARCHAR(512) NOT NULL DEFAULT '',\n\t\t\t\t\tpublished_date DATE NULL,\n\t\t\t\t\tpublished_at DATETIME(6) NULL,\n\t\t\t\t\tcontent_json JSON NOT NULL,\n\t\t\t\t\tobserved_at DATETIME(6) NOT NULL,\n\t\t\t\t\tobservation_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (version_id),\n\t\t\t\t\tUNIQUE KEY uk_news_versions_number (news_id, version_no),\n\tUNIQUE KEY uk_news_versions_id_news (version_id, news_id),\n\t\t\t\t\tKEY idx_news_versions_fingerprint (news_id, fingerprint),\n\t\t\t\t\tKEY idx_news_versions_observed (news_id, observed_at, version_no),\n\t\t\t\t\tCONSTRAINT fk_news_versions_item FOREIGN KEY (news_id) REFERENCES news_items (news_id),\n\t\t\t\t\tCONSTRAINT fk_news_versions_observation FOREIGN KEY (observation_id) REFERENCES news_observations (observation_id)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_evidence_snapshots (\n\t\t\t\t\tsnapshot_ref VARCHAR(256) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tcaller_ref VARCHAR(256) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tfilters_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tpage_size SMALLINT UNSIGNED NOT NULL,\n\t\t\t\t\tsystem_as_of DATETIME(6) NOT NULL,\n\t\t\t\t\tsort_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tcreated_at DATETIME(6) NOT NULL,\n\t\t\t\t\texpires_at DATETIME(6) NOT NULL,\n\t\t\t\t\titem_count INT UNSIGNED NOT NULL,\n\t\t\t\t\tpayload_json JSON NOT NULL,\n\t\t\t\t\tpayload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tPRIMARY KEY (snapshot_ref),\n\t\t\t\t\tKEY idx_news_snapshot_caller_expiry (caller_ref, expires_at),\n\t\t\t\t\tKEY idx_news_snapshot_expiry (expires_at)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_policy_versions (\n\t\t\t\t\tpolicy_type VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tpolicy_ref VARCHAR(256) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tpolicy_version VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tpayload_json JSON NOT NULL,\n\t\t\t\t\tpayload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tcreated_at DATETIME(6) NOT NULL,\n\t\t\t\t\tPRIMARY KEY (policy_type, policy_ref, policy_version),\n\t\t\t\t\tKEY idx_news_policy_versions_created (policy_type, policy_ref, created_at)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"CREATE TABLE IF NOT EXISTS news_current_policy_versions (\n\t\t\t\t\tpolicy_type VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\t\tpolicy_ref VARCHAR(256) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tpolicy_version VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\t\tupdated_at DATETIME(6) NOT NULL,\n\t\t\t\t\tPRIMARY KEY (policy_type, policy_ref),\n\t\t\t\t\tKEY idx_news_current_policy_version (policy_type, policy_ref, policy_version),\n\t\t\t\t\tCONSTRAINT fk_news_current_policy_version\n\t\t\t\t\t\tFOREIGN KEY (policy_type, policy_ref, policy_version)\n\t\t\t\t\t\tREFERENCES news_policy_versions (policy_type, policy_ref, policy_version)\n\t\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
	}
}
