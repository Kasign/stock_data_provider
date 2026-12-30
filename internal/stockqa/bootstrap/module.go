// Package bootstrap 负责向 Root Server 暴露 StockQA 自有 Migration 和 Repository 装配入口。
package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/stockqa"
	"example.com/stock-analysis-flow/internal/stockqa/storage"
)

const MigrationNamespace = storage.MigrationNamespace

// MigrationDefinitions 返回 StockQA 的完整表结构变更。
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}

// ValidateSchema 使用 StockQA 自己的规则检查实际表结构。
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}

// Repositories 通过 StockQA 领域 Port 暴露持久化能力。
type Repositories struct {
	Conversations stockqa.ConversationRepository
}

// NewRepositories 使用 Root Server 共享的 MariaDB 创建 StockQA Repository。
func NewRepositories(db *sql.DB) (*Repositories, error) {
	if db == nil {
		return nil, errors.New("StockQA repositories require the shared SQL database")
	}
	repository, err := storage.NewRepository(db, nil)
	if err != nil {
		return nil, err
	}
	return &Repositories{Conversations: repository}, nil
}

// SchemaStatements 返回模块当前完整数据库结构，供 Root Server 启动时初始化。
func SchemaStatements() []string {
	return storage.SchemaStatements()
}
