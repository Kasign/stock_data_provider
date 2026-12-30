package repository

import "context"

func applyMigrationsForTest(ctx context.Context, store *Store) error {
	if store == nil || store.db == nil {
		return nil
	}
	for _, statement := range SchemaStatements() {
		if _, err := store.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
