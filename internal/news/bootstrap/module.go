// Package bootstrap exposes News-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"

	"example.com/stock-analysis-flow/internal/news/adapters/storage"
)

// ValidateSchema verifies the physical News schema using News-owned rules.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}

// SchemaStatements 返回模块当前完整数据库结构，供 Root Server 启动时初始化。
func SchemaStatements() []string {
	return storage.SchemaStatements()
}
