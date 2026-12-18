package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

// TestMariaDBRunEvidenceLedgerIsIdempotent is the real-database proof for the
// Run↔Evidence materialization boundary: migration V3 must exist, the first
// recorded Evidence reference must win, and a retried finalization must not add
// a second row for the same (Run, News identity) pair.
func TestMariaDBRunEvidenceLedgerIsIdempotent(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow Run Evidence ledger integration tests")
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
	if err := platformstorage.ApplyMigrations(ctx, db, MigrationNamespace, Migrations()); err != nil {
		t.Fatalf("apply Researchflow migrations: %v", err)
	}
	if err := ValidateSchema(ctx, db); err != nil {
		t.Fatalf("Run Evidence ledger is missing from the physical schema: %v", err)
	}
	repository, err := NewMySQLRunRepository(db, CapacityLimits{MaxQueuedRuns: 1000, MaxWorkers: 64})
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	runRef := "ledger-run-" + suffix
	now := time.Now().UTC()
	if _, err := db.ExecContext(ctx, `INSERT INTO researchflow_runs (
		run_ref, schema_version, status, version, system_as_of, deadline_at,
		template_ref, template_version, template_fingerprint, input_snapshot_refs,
		resolved_template_snapshot, parameters_snapshot, correlation_id, created_at
	) VALUES (?, '1.0.0', 'running', 1, ?, ?, 'report.research', '1.0.0', ?,
		'[]', '{}', '{}', ?, ?)`,
		runRef, formatResearchflowTimeValue(now.Add(-time.Minute)), formatResearchflowTimeValue(now.Add(time.Hour)),
		"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		"ledger-correlation-"+suffix, formatResearchflowTimeValue(now),
	); err != nil {
		t.Fatalf("seed Run: %v", err)
	}

	newsID := "news:sha256:" + suffix
	first, err := repository.RecordRunEvidenceRef(ctx, runRef, newsID, "res_evidence_first", now)
	if err != nil {
		t.Fatalf("record first Evidence reference: %v", err)
	}
	if first != "res_evidence_first" {
		t.Fatalf("first recorded reference = %q", first)
	}

	// A retried finalization races with itself: the second writer must reuse the
	// first Evidence instead of appending a duplicate row.
	second, err := repository.RecordRunEvidenceRef(ctx, runRef, newsID, "res_evidence_second", now.Add(time.Second))
	if err != nil {
		t.Fatalf("record competing Evidence reference: %v", err)
	}
	if second != first {
		t.Fatalf("competing writer won the ledger: got %q want %q", second, first)
	}
	stored, found, err := repository.GetRunEvidenceRef(ctx, runRef, newsID)
	if err != nil || !found || stored != first {
		t.Fatalf("ledger read after conflict = %q found=%v err=%v", stored, found, err)
	}
	var rows int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM researchflow_run_evidence WHERE run_ref = ?`, runRef,
	).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("ledger rows for the same (Run, News identity) = %d, want 1", rows)
	}

	// A different News identity is a different binding.
	if other, err := repository.RecordRunEvidenceRef(ctx, runRef, newsID+"-other", "res_evidence_other", now); err != nil || other != "res_evidence_other" {
		t.Fatalf("distinct News identity must record independently: %q %v", other, err)
	}
	// A missing Run must fail through the foreign key, never create an orphan.
	if _, err := repository.RecordRunEvidenceRef(ctx, runRef+"-missing", newsID, "res_evidence_orphan", now); err == nil {
		t.Fatal("ledger accepted an Evidence binding for a missing Run")
	}
}
