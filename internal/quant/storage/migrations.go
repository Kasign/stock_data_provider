package storage

import platformstorage "example.com/stock-analysis-flow/internal/platform/storage"

const MigrationNamespace = "quant"

// Migrations 返回 Quant 当前完整 Schema；只保留结果记录和必要的读取诊断。
func Migrations() []platformstorage.Migration {
	return []platformstorage.Migration{{
		Version:     1,
		Description: "create complete Quant schema baseline",
		Statements: []string{
			"CREATE TABLE quant_results (\n\t\t\t\tresult_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tmanifest_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tresult_fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tmanifest_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\tpayload_json LONGTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,\n\t\t\t\tcreated_at DATETIME(6) NOT NULL,\n\t\t\t\tPRIMARY KEY (result_id)\n\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE quant_access_audit (\n\t\t\t\taudit_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,\n\t\t\t\tsubject_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\trun_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tresource_ref VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tdecision VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\treason_code VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tauthorization_ref VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL,\n\t\t\t\toccurred_at VARCHAR(35) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,\n\t\t\t\tPRIMARY KEY (audit_id),\n\t\t\t\tKEY idx_quant_access_audit_run_id (run_ref, audit_id)\n\t\t\t) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		},
	}}
}
