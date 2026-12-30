package storage

import (
	"context"
	"database/sql"
	"fmt"
)

func applyNewsSchemaForTest(ctx context.Context, db *sql.DB) error {
	for i, statement := range SchemaStatements() {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("execute News schema statement %d: %w", i+1, err)
		}
	}
	return ValidateSchema(ctx, db)
}
