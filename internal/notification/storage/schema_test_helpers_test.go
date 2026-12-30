package storage

import (
	"context"
	"database/sql"
	"fmt"
)

func initializeNotificationSchema(ctx context.Context, db *sql.DB) error {
	for i, statement := range SchemaStatements() {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("execute Notification schema statement %d: %w", i+1, err)
		}
	}
	return nil
}
