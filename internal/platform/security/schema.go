package security

import "fmt"

// OwnerCredentialSchemaStatements 返回单用户凭据表的当前完整结构。
func OwnerCredentialSchemaStatements() []string {
	return ownerCredentialSchemaStatements(ownerCredentialTable)
}

func ownerCredentialSchemaStatements(tableName string) []string {
	if !validCredentialTableName(tableName) {
		return nil
	}
	return []string{fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		owner_id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
		password_hash VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
		credential_version BIGINT UNSIGNED NOT NULL,
		password_login_enabled TINYINT(1) NOT NULL DEFAULT 1,
		created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
		updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
		CHECK (owner_id = 1)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`, tableName)}
}
