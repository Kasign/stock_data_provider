package bootstrap

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	_ "github.com/go-sql-driver/mysql"
)

type workerRuntimeIntegrationClock struct{}

func (workerRuntimeIntegrationClock) Now() time.Time { return time.Now().UTC() }

func TestNotificationMariaDBWorkerRuntimeCompositionIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification Worker composition integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open Notification MariaDB: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping Notification MariaDB: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, storage.MigrationNamespace, storage.Migrations()); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}

	payloadSchemas := []eventcontract.PayloadSchema{
		{EventType: "researchflow.run.terminal", Version: "1.0.0", SourceModule: "researchflow", Schema: []byte("{}")},
		{EventType: "research.event.lifecycle_changed", Version: "1.0.0", SourceModule: "research", Schema: []byte("{}")},
		{EventType: "quant.risk_decision.changed", Version: "1.0.0", SourceModule: "quant", Schema: []byte("{}")},
	}
	runtime, err := NewWorkerRuntime(ctx, WorkerRuntimeDependencies{
		DB: db, PayloadSchemas: payloadSchemas, Clock: workerRuntimeIntegrationClock{},
	}, validWorkerRuntimeConfig())
	if err != nil {
		t.Fatalf("construct Notification production Worker runtime: %v", err)
	}
	if runtime == nil || runtime.Name() != "notification-workers" {
		t.Fatalf("unexpected Notification Worker lifecycle: %#v", runtime)
	}

	var templates int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM notification_template_versions").Scan(&templates); err != nil {
		t.Fatalf("count seeded Notification templates: %v", err)
	}
	if templates != len(defaultTemplateDefinitions()) {
		t.Fatalf("initial template count = %d, want %d", templates, len(defaultTemplateDefinitions()))
	}
}
