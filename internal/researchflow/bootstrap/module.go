// Package bootstrap exposes Researchflow-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/storage"
)

const MigrationNamespace = storage.MigrationNamespace

// MigrationDefinitions returns the complete Researchflow schema changes owned by Researchflow.
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}

// ValidateSchema verifies the physical Researchflow schema using Researchflow-owned rules.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}

// SchemaStatements 返回模块当前完整数据库结构，供 Root Server 启动时初始化。
func SchemaStatements() []string {
	return storage.SchemaStatements()
}
