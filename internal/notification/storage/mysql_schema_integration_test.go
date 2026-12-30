package storage

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestNotificationMariaDBSchemaInitializationIsIdempotentIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for pass := 0; pass < 2; pass++ {
		for i, statement := range SchemaStatements() {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatalf("schema initialization pass %d statement %d failed: %v", pass+1, i+1, err)
			}
		}
	}
	var currentRevision uint64
	if err := db.QueryRowContext(ctx, "SELECT current_revision FROM notification_subscription_revision WHERE singleton_id = 1").Scan(&currentRevision); err != nil {
		t.Fatalf("read Notification revision seed: %v", err)
	}
	if currentRevision != 0 {
		t.Fatalf("initial subscription revision = %d, want 0", currentRevision)
	}
	var boundedIndexCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'notification_deliveries'
		AND index_name = 'idx_notification_deliveries_unknown_scan'`).Scan(&boundedIndexCount); err != nil {
		t.Fatalf("inspect bounded Unknown scan index: %v", err)
	}
	if boundedIndexCount != 1 {
		t.Fatalf("bounded Unknown scan index count = %d, want 1", boundedIndexCount)
	}
	var redundantIndexCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'notification_channel_config_versions'
		AND index_name = 'idx_notification_channel_config_kind'`).Scan(&redundantIndexCount); err != nil {
		t.Fatalf("inspect removed Notification index: %v", err)
	}
	if redundantIndexCount != 0 {
		t.Fatal("redundant Notification channel config index was recreated")
	}
}
