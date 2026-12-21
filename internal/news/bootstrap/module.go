// Package bootstrap exposes News-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"

	"example.com/stock-analysis-flow/internal/news/adapters/storage"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

const MigrationNamespace = storage.MigrationNamespace

// MigrationDefinitions returns the complete News schema changes owned by News.
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}

// ValidateSchema verifies the physical News schema using News-owned rules.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}
