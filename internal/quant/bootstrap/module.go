// Package bootstrap exposes Quant-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"
	"time"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/storage"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

const MigrationNamespace = storage.MigrationNamespace

// MigrationDefinitions returns the complete Quant schema changes owned by Quant.
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}

// ValidateSchema verifies the physical Quant schema using Quant-owned rules.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}


// NewStrategyDefinitions 组装策略定义应用服务。Server 通过该入口使用策略配置，
// 不直接依赖 Quant Storage 的 SQL Repository。
func NewStrategyDefinitions(db *sql.DB, now func() time.Time) (quantcontract.StrategyDefinitions, error) {
	repository, err := storage.NewMySQLStrategyRepository(db)
	if err != nil {
		return nil, err
	}
	return application.NewStrategyDefinitionsService(repository, now)
}
