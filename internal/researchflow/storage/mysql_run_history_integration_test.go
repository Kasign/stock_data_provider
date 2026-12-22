package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// 该集成测试验证历史查询只返回当前 Caller 的 Run，并且游标在相同时间戳下仍然稳定。
func TestMariaDBListRunsForCallerUsesStableCursor(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	repository, err := NewMySQLRunRepository(db, CapacityLimits{MaxQueuedRuns: 1000, MaxWorkers: 64})
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	created := time.Now().UTC().Truncate(time.Second)
	systemAsOf := formatResearchflowTimeValue(created.Add(-time.Hour))
	createdText := formatResearchflowTimeValue(created)
	owner := "history-owner-" + suffix
	other := "history-other-" + suffix
	runRefs := []string{"history-a-" + suffix, "history-b-" + suffix, "history-c-" + suffix}
	// 即使断言失败，也清理本测试创建的 Run，避免污染个人研究数据库。
	defer func() {
		for _, runRef := range runRefs {
			_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_run_idempotency WHERE run_ref = ?", runRef)
			_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_runs WHERE run_ref = ?", runRef)
		}
	}()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for index, runRef := range runRefs {
		status := []string{"running", "failed", "cancelled"}[index]
		var resultRef, summaryRef any
		if index == 1 {
			summaryRef = "summary-" + suffix
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO researchflow_runs (
			run_ref, schema_version, status, version, system_as_of, deadline_at,
			template_ref, template_version, template_fingerprint, input_snapshot_refs,
			resolved_template_snapshot, parameters_snapshot, correlation_id,
			result_summary_ref, result_ref, created_at
		) VALUES (?, '1.0.0', ?, 1, ?, ?, 'quant.research', '1.0.0', ?, '[]', '{}', '{}', ?, ?, ?, ?)`,
			runRef, status, systemAsOf, formatResearchflowTimeValue(created.Add(time.Hour)),
			"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			"history-correlation-"+suffix, summaryRef, resultRef, createdText)
		if err != nil {
			t.Fatalf("insert test Run: %v", err)
		}
		caller := owner
		if index == 2 {
			caller = other
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO researchflow_run_idempotency (
			caller_ref, operation, idempotency_key, request_fingerprint, run_ref, created_at
		) VALUES (?, 'CreateRun', ?, ?, ?, ?)`,
			caller, "history-key-"+fmt.Sprint(index)+"-"+suffix,
			"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			runRef, createdText)
		if err != nil {
			t.Fatalf("insert test Run owner: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	first, err := repository.ListRuns(ctx, owner, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].RunRef != runRefs[1] || first[0].Status != "failed" || !first[0].ResultAvailable {
		t.Fatalf("first page = %#v; want newest owner Run with result", first)
	}
	second, err := repository.ListRuns(ctx, owner, &application.RunHistoryCursor{CreatedAt: created, RunRef: runRefs[1]}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].RunRef != runRefs[0] || second[0].Status != "running" {
		t.Fatalf("second page = %#v; want remaining owner Run only", second)
	}
}
