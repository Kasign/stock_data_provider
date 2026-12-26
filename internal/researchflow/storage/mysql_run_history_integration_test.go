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
		_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_result_summaries WHERE run_ref = ?", runRefs[1])
		_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_stage_output_resources WHERE run_ref = ?", runRefs[0])
		_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_attempts WHERE run_ref = ?", runRefs[0])
		_, _ = db.ExecContext(context.Background(), "DELETE FROM researchflow_stages WHERE run_ref = ?", runRefs[0])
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
		status := []string{"partial", "failed", "cancelled"}[index]
		var resultRef, summaryRef any
		if index == 1 {
			summaryRef = "summary-" + suffix
		}
		if index == 2 {
			// 非当前 Owner 的 Run 故意保留一个不存在的结果引用，不能据此标记结果可用。
			resultRef = "missing-result-" + suffix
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
	// Run 级结果引用必须能解析到真实持久化记录，不能只凭非空引用报为可用。
	if _, err := tx.ExecContext(ctx, `INSERT INTO researchflow_result_summaries (
		result_summary_ref, run_ref, schema_version, payload, created_at
	) VALUES (?, ?, '1.0.0', '{}', ?)`, "summary-"+suffix, runRefs[1], createdText); err != nil {
		t.Fatalf("insert test Run result summary: %v", err)
	}
	// Run 只有 Stage Output（没有 RunResult/ResultSummary）时，历史列表也必须标记结果可用。
	stageRef := "history-stage-" + suffix
	attemptRef := "history-attempt-" + suffix
	outputRef := "history-output-" + suffix
	qualityRef := "history-quality-" + suffix
	if _, err := tx.ExecContext(ctx, `INSERT INTO researchflow_stages (
		stage_ref, run_ref, stage_code, status, version, required, dependency_stage_refs,
		retry_policy_ref, attempt_no, output_ref, quality_summary_ref, diagnostic_refs,
		quality_status, reason_codes, created_at, started_at, finished_at
	) VALUES (?, ?, 'quant.backtest', 'degraded', 1, 1, '[]', 'retry-v1', 1, ?, ?, '[]',
		'degraded', '[]', ?, ?, ?)`,
		stageRef, runRefs[0], outputRef, qualityRef, createdText, createdText, createdText); err != nil {
		t.Fatalf("insert test Stage: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO researchflow_attempts (
		attempt_ref, run_ref, stage_ref, attempt_no, status, fencing_token,
		started_at, finished_at, output_ref, reason_codes, diagnostic_refs
	) VALUES (?, ?, ?, 1, 'degraded', 1, ?, ?, ?, '[]', '[]')`,
		attemptRef, runRefs[0], stageRef, createdText, createdText, outputRef); err != nil {
		t.Fatalf("insert test Attempt: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO researchflow_stage_output_resources (
		resource_ref, run_ref, stage_ref, attempt_ref, resource_kind, stage_code,
		template_version, registry_version, registry_fingerprint, output_type,
		schema_version, schema_ref, content, created_at
	) VALUES (?, ?, ?, ?, 'payload', 'quant.backtest', '1.0.0', '1.0.0', ?, 'quant.daily_backtest',
		'1.0.0', 'daily-backtest.schema.json', '{}', ?)`,
		outputRef, runRefs[0], stageRef, attemptRef,
		"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", createdText); err != nil {
		t.Fatalf("insert test Stage Output: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO researchflow_stage_output_resources (
		resource_ref, run_ref, stage_ref, attempt_ref, resource_kind, stage_code,
		template_version, registry_version, registry_fingerprint, output_type,
		schema_version, schema_ref, content, created_at
	) VALUES (?, ?, ?, ?, 'quality_summary', 'quant.backtest', '1.0.0', '1.0.0', ?, 'quant.daily_backtest',
		'1.0.0', 'daily-backtest-quality.schema.json', '{}', ?)`,
		qualityRef, runRefs[0], stageRef, attemptRef,
		"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", createdText); err != nil {
		t.Fatalf("insert test Stage Output quality summary: %v", err)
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
	if len(second) != 1 || second[0].RunRef != runRefs[0] || second[0].Status != "partial" || !second[0].ResultAvailable {
		t.Fatalf("second page = %#v; want remaining owner Run only", second)
	}

	otherRuns, err := repository.ListRuns(ctx, other, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(otherRuns) != 1 || otherRuns[0].RunRef != runRefs[2] || otherRuns[0].ResultAvailable {
		t.Fatalf("Run with an unresolved result reference = %#v; want result_available=false", otherRuns)
	}

	// Stage 与 Attempt 状态不一致时，资源即使都存在也不能显示为可恢复结果。
	if _, err := db.ExecContext(ctx, "UPDATE researchflow_attempts SET status = 'succeeded' WHERE attempt_ref = ?", attemptRef); err != nil {
		t.Fatalf("mutate Stage Attempt status: %v", err)
	}
	mismatched, err := repository.ListRuns(ctx, owner, &application.RunHistoryCursor{CreatedAt: created, RunRef: runRefs[1]}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(mismatched) != 1 || mismatched[0].RunRef != runRefs[0] || mismatched[0].ResultAvailable {
		t.Fatalf("Stage/Attempt status mismatch = %#v; want result_available=false", mismatched)
	}
}
