// Package bootstrap exposes StockQA-owned schema and repository assembly to the Root Server.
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

// MigrationDefinitions returns the complete StockQA schema changes.
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}

// ValidateSchema checks the physical StockQA schema using StockQA-owned rules.
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	return storage.ValidateSchema(ctx, db)
}

// Repositories exposes StockQA persistence through its domain port.
type Repositories struct {
	Conversations stockqa.ConversationRepository
}

// NewRepositories creates StockQA persistence on the Root Server's shared MariaDB.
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
