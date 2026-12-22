// Package storage owns Quant's MariaDB schema definitions.
package storage

import platformstorage "example.com/stock-analysis-flow/internal/platform/storage"

const MigrationNamespace = "quant"

// Migrations 返回 Quant 当前完整 Schema。V1 保持原样，策略定义通过 V2 新增，
// 避免已部署数据库因修改历史 Migration 校验和而无法启动。
func Migrations() []platformstorage.Migration {
	return []platformstorage.Migration{
		{
			Version:     1,
			Description: "create complete Quant schema baseline",
			Statements: []string{
				"CREATE TABLE quant_results (\n\t\t\t\tresult_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tmanifest_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tresult_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tmanifest_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\tpayload_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\tcreated_at DATETIME(6) NOT NULL,\n\t\t\t\tPRIMARY KEY (result_id)\n\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
				"CREATE TABLE quant_access_audit (\n\t\t\t\taudit_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,\n\t\t\t\tsubject_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\trun_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tresource_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tdecision VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\treason_code VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tauthorization_ref VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL,\n\t\t\t\toccurred_at VARCHAR(35) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tPRIMARY KEY (audit_id),\n\t\t\t\tKEY idx_quant_access_audit_run_id (run_ref, audit_id)\n\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			},
		},
		{
			Version:     2,
			Description: "add append-only Quant strategy definitions and versions",
			Statements: []string{
				"CREATE TABLE quant_strategies (\n\tstrategy_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\tcurrent_version BIGINT UNSIGNED NOT NULL,\n\tcreated_at DATETIME(6) NOT NULL,\n\tupdated_at DATETIME(6) NOT NULL,\n\tPRIMARY KEY (strategy_ref),\n\tKEY idx_quant_strategies_created_ref (created_at, strategy_ref)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
				"CREATE TABLE quant_strategy_versions (\n\tstrategy_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\tversion_number BIGINT UNSIGNED NOT NULL,\n\tname VARCHAR(120) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\tdescription VARCHAR(2000) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\trule_set_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\talgorithm_version VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\trules_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\tparameter_schema_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\tdefault_parameters_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\tcreated_at DATETIME(6) NOT NULL,\n\tPRIMARY KEY (strategy_ref, version_number),\n\tCONSTRAINT fk_quant_strategy_versions_strategy FOREIGN KEY (strategy_ref) REFERENCES quant_strategies (strategy_ref)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			},
		},
	}
}
