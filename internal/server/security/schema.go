package security

// SecurityAuditSchemaStatements 返回 Server 安全审计表的当前完整结构。
func SecurityAuditSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS server_security_audit_events (
			audit_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
			event_type VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			subject VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			result VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			occurred_at DATETIME(6) NOT NULL,
			request_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			source VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			reason_code VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
			PRIMARY KEY (audit_id),
			KEY idx_server_security_audit_occurred (occurred_at, audit_id),
			KEY idx_server_security_audit_subject_occurred (subject, occurred_at, audit_id),
			KEY idx_server_security_audit_request_id (request_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	}
}
