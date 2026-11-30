// Package bootstrap exposes Quant-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"

	"example.com/stock-analysis-flow/internal/quant/storage"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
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
