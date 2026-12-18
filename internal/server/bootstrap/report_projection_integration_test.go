package bootstrap

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/storage"
)

// TestMariaDBRunEvidenceMaterializerReusesPersistedLedger proves the composition
// object itself, not just the repository: the second materialization (even from a
// freshly constructed Persistence, as after a process restart) must reuse the
// Evidence already recorded for the Run instead of importing it again.
func TestMariaDBRunEvidenceMaterializerReusesPersistedLedger(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run the report Evidence materializer integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true",
		os.Getenv("PLATFORM_MARIADB_USER"), os.Getenv("PLATFORM_MARIADB_PASSWORD"),
		os.Getenv("PLATFORM_MARIADB_ADDR"), os.Getenv("PLATFORM_MARIADB_DATABASE"))
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	connector, err := mysql.NewConnector(config)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformstorage.OpenSQL(ctx, connector, platformstorage.DefaultSQLConfig())
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer db.Close()
	if err := platformstorage.ApplyMigrations(ctx, db, storage.MigrationNamespace, storage.Migrations()); err != nil {
		t.Fatalf("apply Researchflow migrations: %v", err)
	}
	persistence, err := researchflowbootstrap.NewPersistence(db, researchflowbootstrap.PersistenceConfig{
		MaxQueuedRuns: 1000, MaxWorkers: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	ledger := persistence.RunEvidenceLedger()
	if ledger == nil {
		t.Fatal("Persistence did not expose the Run Evidence ledger")
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	runRef := "materialize-run-" + suffix
	now := time.Now().UTC()
	if _, err := db.ExecContext(ctx, `INSERT INTO researchflow_runs (
		run_ref, schema_version, status, version, system_as_of, deadline_at,
		template_ref, template_version, template_fingerprint, input_snapshot_refs,
		resolved_template_snapshot, parameters_snapshot, correlation_id, created_at
	) VALUES (?, '1.0.0', 'running', 1, ?, ?, 'report.research', '1.0.0', ?,
		'[]', '{}', '{}', ?, ?)`,
		runRef, now.Add(-time.Minute).Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano),
		"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
		"materialize-correlation-"+suffix, now.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("seed Run: %v", err)
	}

	research := &reportServiceStub{}
	materializer, _ := testMaterializer([]string{"news:1"}, research, nil)
	materializer.ledger = ledger
	result, err := materializer.ReadEvidence(ctx, runRef)
	if err != nil {
		t.Fatalf("first materialization: %v", err)
	}
	if len(result.Records) != 1 || research.imported != 1 {
		t.Fatalf("first materialization must import once: records=%d imported=%d", len(result.Records), research.imported)
	}
	records := result.Records

	// A restarted process builds a new Persistence over the same database.
	restarted, err := researchflowbootstrap.NewPersistence(db, researchflowbootstrap.PersistenceConfig{
		MaxQueuedRuns: 1000, MaxWorkers: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondResearch := &reportServiceStub{}
	// The restarted process reads the already imported Evidence from Research.
	secondResearch.evidence = map[string]researchapp.EvidenceRecord{records[0].EvidenceID: records[0]}
	second, _ := testMaterializer([]string{"news:1"}, secondResearch, nil)
	second.ledger = restarted.RunEvidenceLedger()
	reused, err := second.ReadEvidence(ctx, runRef)
	if err != nil {
		t.Fatalf("second materialization: %v", err)
	}
	if secondResearch.imported != 0 {
		t.Fatalf("restart re-imported Evidence: imported=%d", secondResearch.imported)
	}
	if len(reused.Records) != 1 || reused.Records[0].EvidenceID != records[0].EvidenceID {
		t.Fatalf("restart must reuse the persisted Evidence reference: %v vs %v", evidenceIDs(reused.Records), evidenceIDs(records))
	}
}
