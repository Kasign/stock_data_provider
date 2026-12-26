package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"os"
	"sync"
	"testing"
	"time"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestResearchflowTimestampUsesFixedUTCPrecision(t *testing.T) {
	input := time.Date(2026, 11, 9, 1, 2, 3, 123456789, time.FixedZone("offset", 8*60*60))
	encoded, err := formatResearchflowTime(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != 30 || encoded != "2026-11-08T17:02:03.123456789Z" {
		t.Fatalf("formatted timestamp = %q, want fixed-width UTC timestamp", encoded)
	}
	decoded, err := parseResearchflowTime(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.Equal(input) || decoded.Location() != time.UTC {
		t.Fatalf("decoded timestamp = %s (%s), want same instant in UTC", decoded, decoded.Location())
	}
}

func TestCalculateResearchflowLeaseExpiryCapsAtRunDeadline(t *testing.T) {
	now := time.Date(2026, 11, 10, 1, 2, 3, 123456789, time.UTC)
	deadline := now.Add(1500 * time.Millisecond)
	expiresAt, err := calculateResearchflowLeaseExpiry(now, time.Duration(1<<63-1), deadline)
	if err != nil {
		t.Fatal(err)
	}
	if !expiresAt.Equal(deadline) {
		t.Fatalf("lease expiry = %s, want Run deadline %s", expiresAt, deadline)
	}
	if encoded := formatResearchflowTimeValue(expiresAt); len(encoded) != 30 || encoded != "2026-11-10T01:02:04.623456789Z" {
		t.Fatalf("persisted expiry = %q, want fixed-width nanosecond timestamp", encoded)
	}
}

func TestCalculateResearchflowLeaseExpiryRejectsInvalidBoundary(t *testing.T) {
	now := time.Date(2026, 11, 10, 1, 2, 3, 123456789, time.UTC)
	for _, duration := range []time.Duration{0, -time.Nanosecond} {
		if _, err := calculateResearchflowLeaseExpiry(now, duration, now.Add(time.Minute)); err == nil {
			t.Fatalf("duration %s was accepted", duration)
		}
	}
	if _, err := calculateResearchflowLeaseExpiry(now, time.Second, now); err == nil {
		t.Fatal("Run deadline equal to database time was accepted")
	}
}

func TestResearchflowTimestampRejectsZeroValue(t *testing.T) {
	if _, err := formatResearchflowTime(time.Time{}); err == nil {
		t.Fatal("expected zero timestamp to be rejected")
	}
}

func TestSortResearchflowStagesUsesResolvedTemplateOrder(t *testing.T) {
	stages := []domain.Stage{
		{Code: "risk"},
		{Code: "context"},
		{Code: "quant"},
	}
	sortResearchflowStages(stages, map[string]int{"context": 0, "quant": 1, "risk": 2})
	want := []string{"context", "quant", "risk"}
	for index := range want {
		if stages[index].Code != want[index] {
			t.Fatalf("stage order = %#v, want %#v", stages, want)
		}
	}
}

func TestMySQLRunRepositoryValidatesResolvedSnapshotIdentity(t *testing.T) {
	repository := &MySQLRunRepository{db: &sql.DB{}}
	record := application.CreateRunRecord{
		Scope:       application.IdempotencyScope{CallerRef: "caller-1", Operation: "CreateRun", Key: "key-1"},
		Fingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Run: domain.Run{
			Ref: "run-1", SchemaVersion: "v1", Status: domain.RunCreated, Version: 1,
			TemplateRef: "template-1", TemplateVersion: "v1",
			TemplateFingerprint: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			CorrelationID:       "corr-1",
		},
		Parameters: json.RawMessage(`{}`),
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "template-1", Version: "v1",
			Fingerprint: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		},
		Stages: []domain.Stage{{Ref: "stage-1", RunRef: "run-1", Code: "context", Status: domain.StagePending, Version: 1}},
	}
	if err := repository.validateRecord(record); err != nil {
		t.Fatalf("valid create-run record rejected: %v", err)
	}
	forgedRun := record
	forgedStartedAt := time.Now().UTC()
	forgedRun.Run.StartedAt = &forgedStartedAt
	if err := repository.validateRecord(forgedRun); err == nil {
		t.Fatal("CreateRun accepted caller-supplied Run StartedAt")
	}
	forgedStage := record
	forgedStage.Stages = append([]domain.Stage(nil), record.Stages...)
	forgedStage.Stages[0].AttemptNo = 1
	if err := repository.validateRecord(forgedStage); err == nil {
		t.Fatal("CreateRun accepted Stage AttemptNo owned by ClaimAttempt")
	}
	record.ResolvedTemplate.Version = "v2"
	if err := repository.validateRecord(record); err == nil {
		t.Fatal("expected mismatched resolved-template version to be rejected")
	}
}

func TestMariaDBCreateRunAtomicConcurrentIdempotency(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true",
		os.Getenv("PLATFORM_MARIADB_USER"),
		os.Getenv("PLATFORM_MARIADB_PASSWORD"),
		os.Getenv("PLATFORM_MARIADB_ADDR"),
		os.Getenv("PLATFORM_MARIADB_DATABASE"),
	)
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
	now := time.Now().UTC()
	fingerprint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	templateFingerprint := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	makeRecord := func(runRef, stageRef string) application.CreateRunRecord {
		return application.CreateRunRecord{
			Scope: application.IdempotencyScope{
				CallerRef: "researchflow-integration-test", Operation: "CreateRun", Key: "create-" + suffix,
			},
			Fingerprint: fingerprint,
			Run: domain.Run{
				Ref: runRef, SchemaVersion: "v1", Status: domain.RunCreated, Version: 1,
				SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
				TemplateRef: "integration-template", TemplateVersion: "v1",
				TemplateFingerprint: templateFingerprint, InputSnapshotRefs: []string{"snapshot-" + suffix},
				CorrelationID: "correlation-" + suffix,
			},
			Stages: []domain.Stage{{
				Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
				Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
				DiagnosticRefs: []string{}, ReasonCodes: []string{},
			}},
			ResolvedTemplate: template.ResolvedTemplate{
				Ref: "integration-template", Version: "v1", Fingerprint: templateFingerprint,
				Stages: []template.ResolvedStage{{
					Definition: template.StageDefinition{Code: "context"},
				}},
			},
			Parameters: json.RawMessage(`{}`),
		}
	}

	// 排队容量必须在同一事务中原子检查；超限不能留下 Run、Stage 或幂等记录。
	var queuedBaseline int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_runs WHERE status IN (?, ?)
		AND deadline_at > DATE_FORMAT(UTC_TIMESTAMP(6), '%Y-%m-%dT%H:%i:%s.%f000Z')`,
		string(domain.RunCreated), string(domain.RunQueued),
	).Scan(&queuedBaseline); err != nil {
		t.Fatal(err)
	}
	limitedQueueRepository, err := NewMySQLRunRepository(db, CapacityLimits{MaxQueuedRuns: queuedBaseline + 1, MaxWorkers: 1})
	if err != nil {
		t.Fatal(err)
	}
	capacityRecord := makeRecord("capacity-run-"+suffix, "capacity-stage-"+suffix)
	capacityRecord.Scope.Key = "capacity-queue-" + suffix
	if _, err := limitedQueueRepository.CreateRunAtomic(ctx, capacityRecord); err != nil {
		t.Fatalf("create Run within queue capacity: %v", err)
	}
	replayRecord := makeRecord("capacity-replay-run-"+suffix, "capacity-replay-stage-"+suffix)
	replayRecord.Scope = capacityRecord.Scope
	replay, err := limitedQueueRepository.CreateRunAtomic(ctx, replayRecord)
	if err != nil || !replay.Replayed || replay.Run.RunRef != capacityRecord.Run.Ref {
		t.Fatalf("idempotent replay at full queue capacity result=%#v err=%v", replay, err)
	}
	overflowRecord := makeRecord("capacity-overflow-run-"+suffix, "capacity-overflow-stage-"+suffix)
	overflowRecord.Scope.Key = "capacity-overflow-" + suffix
	if _, err := limitedQueueRepository.CreateRunAtomic(ctx, overflowRecord); !errors.Is(err, ErrQueueCapacityExceeded) {
		t.Fatalf("CreateRunAtomic at full queue capacity error=%v, want ErrQueueCapacityExceeded", err)
	}
	var overflowRuns, overflowStages, overflowKeys int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_runs WHERE run_ref = ?", overflowRecord.Run.Ref).Scan(&overflowRuns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_stages WHERE stage_ref = ?", overflowRecord.Stages[0].Ref).Scan(&overflowStages); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_run_idempotency
		WHERE caller_ref = ? AND operation = ? AND idempotency_key = ?`,
		overflowRecord.Scope.CallerRef, overflowRecord.Scope.Operation, overflowRecord.Scope.Key,
	).Scan(&overflowKeys); err != nil {
		t.Fatal(err)
	}
	if overflowRuns != 0 || overflowStages != 0 || overflowKeys != 0 {
		t.Fatalf("capacity rejection left partial records: runs=%d stages=%d idempotency=%d", overflowRuns, overflowStages, overflowKeys)
	}

	records := []application.CreateRunRecord{
		makeRecord("run-"+suffix+"-a", "stage-"+suffix+"-a"),
		makeRecord("run-"+suffix+"-b", "stage-"+suffix+"-b"),
	}
	type outcome struct {
		result application.CreateRunResult
		err    error
	}
	outcomes := make(chan outcome, len(records))
	var wait sync.WaitGroup
	for _, record := range records {
		record := record
		wait.Add(1)
		go func() {
			defer wait.Done()
			result, err := repository.CreateRunAtomic(ctx, record)
			outcomes <- outcome{result: result, err: err}
		}()
	}
	wait.Wait()
	close(outcomes)

	var winningRunRef string
	replayed := 0
	for item := range outcomes {
		if item.err != nil {
			t.Fatalf("concurrent CreateRunAtomic failed: %v", item.err)
		}
		if item.result.Replayed {
			replayed++
		}
		if winningRunRef == "" {
			winningRunRef = item.result.Run.RunRef
		} else if item.result.Run.RunRef != winningRunRef {
			t.Fatalf("concurrent calls returned different runs: %q and %q", winningRunRef, item.result.Run.RunRef)
		}
	}
	if replayed != 1 {
		t.Fatalf("replayed calls = %d, want exactly 1", replayed)
	}

	loadedRun, err := repository.GetRun(ctx, winningRunRef)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if err := repository.AuthorizeRunRead(ctx, "researchflow-integration-test", winningRunRef); err != nil {
		t.Fatalf("creator should be allowed to read Run: %v", err)
	}
	if err := repository.AuthorizeRunCancellation(ctx, "researchflow-integration-test", winningRunRef); err != nil {
		t.Fatalf("creator should be allowed to cancel Run: %v", err)
	}
	if err := repository.AuthorizeRunRead(ctx, "another-caller", winningRunRef); !errors.Is(err, application.ErrRunAccessDenied) {
		t.Fatalf("another caller read authorization error=%v, want ErrRunAccessDenied", err)
	}
	if err := repository.AuthorizeRunCancellation(ctx, "another-caller", winningRunRef); !errors.Is(err, application.ErrRunAccessDenied) {
		t.Fatalf("another caller cancellation authorization error=%v, want ErrRunAccessDenied", err)
	}
	if loadedRun.Run.RunRef != winningRunRef || len(loadedRun.Stages) != 1 {
		t.Fatalf("GetRun returned unexpected run/stages: run=%q stages=%d", loadedRun.Run.RunRef, len(loadedRun.Stages))
	}
	domainRun, err := repository.GetRunDomain(ctx, winningRunRef)
	if err != nil {
		t.Fatalf("GetRunDomain: %v", err)
	}
	nextRun := domainRun.Run
	nextRun.Version++
	nextRun.Status = domain.RunQueued
	updated, err := repository.CompareAndSwapRun(ctx, domainRun.Run.Version, nextRun)
	if err != nil || !updated {
		t.Fatalf("CompareAndSwapRun updated=%v err=%v", updated, err)
	}
	updated, err = repository.CompareAndSwapRun(ctx, domainRun.Run.Version, nextRun)
	if err != nil || updated {
		t.Fatalf("stale CompareAndSwapRun updated=%v err=%v, want false without error", updated, err)
	}
	runningRun := nextRun
	runningRun.Version++
	runningRun.Status = domain.RunRunning
	forgedStartedAt := now.Add(-24 * time.Hour)
	runningRun.StartedAt = &forgedStartedAt
	if updated, err = repository.CompareAndSwapRun(ctx, nextRun.Version, runningRun); err == nil || updated {
		t.Fatalf("Run CAS accepted caller-supplied started_at; want rejection")
	}
	runningRun.StartedAt = nil
	updated, err = repository.CompareAndSwapRun(ctx, nextRun.Version, runningRun)
	if err != nil || !updated {
		t.Fatalf("queued -> running Run CAS updated=%v err=%v", updated, err)
	}
	persistedRunningRun, err := repository.GetRun(ctx, winningRunRef)
	if err != nil || persistedRunningRun.Run.StartedAt == nil {
		t.Fatalf("Run CAS did not assign database started_at: started_at=%v err=%v", persistedRunningRun.Run.StartedAt, err)
	}
	terminalRun := runningRun
	terminalRun.Version++
	terminalRun.Status = domain.RunSucceeded
	finished := now
	terminalRun.FinishedAt = &finished
	if updated, err = repository.CompareAndSwapRun(ctx, runningRun.Version, terminalRun); err == nil || updated {
		t.Fatalf("running -> succeeded Run CAS updated=%v err=%v; want finalizer-only rejection", updated, err)
	}
	terminationMutation := runningRun
	terminationMutation.Version++
	terminationMutation.Status = domain.RunCancelling
	terminationMutation.TerminationReason = "user_cancelled"
	if updated, err = repository.CompareAndSwapRun(ctx, runningRun.Version, terminationMutation); err == nil || updated {
		t.Fatalf("Run CAS termination_reason mutation updated=%v err=%v; want rejection", updated, err)
	}

	stageRef := loadedRun.Stages[0].StageRef
	loadedStage, err := repository.GetStage(ctx, stageRef)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}
	if loadedStage.Ref != stageRef || loadedStage.RunRef != winningRunRef {
		t.Fatalf("GetStage returned unexpected stage: %#v", loadedStage)
	}
	forgedStage := loadedStage
	forgedStage.Version++
	forgedStage.Status = domain.StageReady
	forgedStage.AttemptNo = 7
	retryAt := now.Add(time.Hour)
	forgedStage.RetryAt = &retryAt
	forgedOutput := "forged-output"
	forgedStage.OutputRef = &forgedOutput
	forgedStarted := now
	forgedStage.StartedAt = &forgedStarted
	if updated, err = repository.CompareAndSwapStage(ctx, loadedStage.Version, forgedStage); err == nil || updated {
		t.Fatalf("Stage CAS accepted scheduler transition with forged attempt/result/time fields")
	}
	nextStage := loadedStage
	nextStage.Version++
	nextStage.Status = domain.StageReady
	updated, err = repository.CompareAndSwapStage(ctx, loadedStage.Version, nextStage)
	if err != nil || !updated {
		t.Fatalf("CompareAndSwapStage updated=%v err=%v", updated, err)
	}
	updated, err = repository.CompareAndSwapStage(ctx, loadedStage.Version, nextStage)
	if err != nil || updated {
		t.Fatalf("stale CompareAndSwapStage updated=%v err=%v, want false without error", updated, err)
	}

	attemptRef := "attempt-" + suffix
	startedAt := formatResearchflowTimeValue(now)
	leaseExpiresAt := formatResearchflowTimeValue(now.Add(time.Minute))
	if _, err := db.ExecContext(ctx, `INSERT INTO researchflow_attempts (
		attempt_ref, run_ref, stage_ref, attempt_no, status, lease_owner,
		lease_expires_at, fencing_token, started_at, finished_at, fault_ref, output_ref, reason_codes, diagnostic_refs
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', '[]')`,
		attemptRef, winningRunRef, stageRef, 1, string(domain.AttemptRunning),
		"researchflow-test-worker", leaseExpiresAt, 1, startedAt, nil, nil, nil,
	); err != nil {
		t.Fatalf("insert attempt fixture: %v", err)
	}
	loadedAttempt, err := repository.GetAttempt(ctx, attemptRef)
	if err != nil {
		t.Fatalf("GetAttempt: %v", err)
	}
	if loadedAttempt.Ref != attemptRef || loadedAttempt.StageRef != stageRef ||
		loadedAttempt.FencingToken != 1 || loadedAttempt.LeaseOwner != "researchflow-test-worker" {
		t.Fatalf("GetAttempt returned unexpected attempt: %#v", loadedAttempt)
	}

	conflict := makeRecord("run-"+suffix+"-conflict", "stage-"+suffix+"-conflict")
	conflict.Fingerprint = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if _, err := repository.CreateRunAtomic(ctx, conflict); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Fatalf("different request fingerprint error = %v, want ErrIdempotencyConflict", err)
	}

	// A direct Storage CAS must not bypass the state machine by resurrecting a terminal Stage.
	terminalStage := nextStage
	terminalStage.Version++
	terminalStage.Status = domain.StageSucceeded
	finishedAt := now
	terminalStage.FinishedAt = &finishedAt
	if updated, err = repository.CompareAndSwapStage(ctx, nextStage.Version, terminalStage); err == nil || updated {
		t.Fatalf("Stage CAS accepted ready -> succeeded; Worker result transaction must own completion")
	}
	persistedStage, err := restartedRepository.GetStage(ctx, stageRef)
	if err != nil {
		t.Fatalf("reload Stage after rejected completion CAS: %v", err)
	}
	if persistedStage.Status != domain.StageReady || persistedStage.AttemptNo != 0 ||
		persistedStage.RetryAt != nil || persistedStage.OutputRef != nil ||
		persistedStage.StartedAt != nil || persistedStage.FinishedAt != nil {
		t.Fatalf("scheduler CAS altered fields owned by Claim/Worker: %#v", persistedStage)
	}
}

func TestMariaDBWorkerStoreSnapshotClaimAndCommit(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true",
		os.Getenv("PLATFORM_MARIADB_USER"),
		os.Getenv("PLATFORM_MARIADB_PASSWORD"),
		os.Getenv("PLATFORM_MARIADB_ADDR"),
		os.Getenv("PLATFORM_MARIADB_DATABASE"),
	)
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
	now := time.Now().UTC()
	templateFingerprint := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	policyRegistry, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	policySnapshot, err := policyRegistry.Resolve(resourcepolicy.NewsSearchConfiguredProvidersRef, []string{"bocha"})
	if err != nil {
		t.Fatal(err)
	}
	runRef, stageRef := "worker-run-"+suffix, "worker-stage-"+suffix
	record := application.CreateRunRecord{
		Scope: application.IdempotencyScope{
			CallerRef: "researchflow-worker-integration-test", Operation: "CreateRun", Key: "worker-create-" + suffix,
		},
		Fingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Run: domain.Run{
			Ref: runRef, SchemaVersion: "v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(10 * time.Minute),
			TemplateRef: "worker-template", TemplateVersion: "v1",
			TemplateFingerprint: templateFingerprint,
			InputSnapshotRefs:   []string{"input-snapshot-" + suffix},
			CorrelationID:       "worker-correlation-" + suffix,
		},
		Stages: []domain.Stage{{
			Ref: stageRef, RunRef: runRef, Code: "quant", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{},
		}},
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "worker-template", Version: "v1", TemplateFingerprint: templateFingerprint, Fingerprint: templateFingerprint,
			ResourcePolicyRef: resourcepolicy.NewsSearchConfiguredProvidersRef, ResourcePolicy: policySnapshot,
			OutputRegistryVersion: "1.0.0",
			Stages: []template.ResolvedStage{{
				Definition: template.StageDefinition{
					Code: "quant",
					Retry: template.RetryPolicy{
						Ref: "retry-v1", MaxAttempts: 3,
						RetryableReasonCodes: []string{"provider_unavailable"},
						Backoff: template.BackoffPolicy{
							Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000,
						},
					},
				},
			}},
		},
		Parameters: json.RawMessage(`{"symbol":"AAA"}`),
	}
	_, err = repository.CreateRunAtomic(ctx, record)
	if err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	createdDomain, err := repository.GetRunDomain(ctx, runRef)
	if err != nil {
		t.Fatalf("GetRunDomain: %v", err)
	}
	queued := createdDomain.Run
	queued.Version++
	queued.Status = domain.RunQueued
	if updated, err := repository.CompareAndSwapRun(ctx, createdDomain.Run.Version, queued); err != nil || !updated {
		t.Fatalf("queue Run updated=%v err=%v", updated, err)
	}
	running := queued
	running.Version++
	running.Status = domain.RunRunning
	if updated, err := repository.CompareAndSwapRun(ctx, queued.Version, running); err != nil || !updated {
		t.Fatalf("start Run updated=%v err=%v", updated, err)
	}
	stage, err := repository.GetStage(ctx, stageRef)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}
	expectedStageVersion := stage.Version
	stage.Version++
	stage.Status = domain.StageReady
	if updated, err := repository.CompareAndSwapStage(ctx, expectedStageVersion, stage); err != nil || !updated {
		t.Fatalf("ready Stage updated=%v err=%v", updated, err)
	}

	attemptRef := "worker-attempt-" + suffix
	attempt, replayed, err := repository.ClaimAttempt(
		ctx, runRef, stageRef, attemptRef, "worker-integration",
		time.Minute, 3, 2,
	)
	if err != nil || replayed {
		t.Fatalf("ClaimAttempt replayed=%v err=%v", replayed, err)
	}
	history, err := repository.ListAttemptsForRun(ctx, runRef)
	if err != nil || len(history) != 1 || history[0].Ref != attempt.Ref || history[0].StageRef != stageRef ||
		history[0].Status != domain.AttemptRunning || history[0].LeaseOwner != "" || history[0].FencingToken != 0 {
		t.Fatalf("ListAttemptsForRun returned unexpected public history: attempts=%+v err=%v", history, err)
	}
	snapshot, err := repository.LoadStageExecutionSnapshot(ctx, runRef, stageRef)
	if err != nil {
		t.Fatalf("LoadStageExecutionSnapshot: %v", err)
	}
	if snapshot.AuthenticatedCallerRef != "researchflow-worker-integration-test" ||
		snapshot.Run.Ref != runRef || snapshot.Run.Status != domain.RunRunning ||
		snapshot.Stage.Ref != stageRef || snapshot.Stage.Status != domain.StageRunning ||
		snapshot.Stage.AttemptNo != attempt.Number ||
		string(snapshot.Parameters) != `{"symbol":"AAA"}` ||
		len(snapshot.InputSnapshotRefs) != 1 || snapshot.InputSnapshotRefs[0] != "input-snapshot-"+suffix ||
		snapshot.RetryPolicy.Ref != "retry-v1" || snapshot.RetryPolicy.MaxAttempts != 3 ||
		snapshot.OutputRegistryVersion != "1.0.0" {
		t.Fatalf("unexpected Worker execution snapshot: %+v", snapshot)
	}

	resultStage := snapshot.Stage
	resultStage.Version++
	resultStage.Status = domain.StageDegraded
	resultStage.QualityStatus = "degraded"
	resultStage.ReasonCodes = []string{"test_quality_degraded"}
	resultStage.DiagnosticRefs = []string{`{"source":"test","detail":"fallback used"}`}
	resultStage.FinishedAt = nil // Storage assigns the authoritative database timestamp.
	envelope := stageoutput.Envelope{
		RunRef: runRef, StageRef: stageRef, AttemptRef: attempt.Ref, StageCode: "quant",
		TemplateVersion: "v1", OutputType: "trend", SchemaVersion: "1.0.0",
		Payload: json.RawMessage(`{"trend":"up"}`), QualitySummary: json.RawMessage(`{"quality":"degraded"}`),
		DiagnosticRefs: []string{`{"source":"test","detail":"fallback used"}`}, CompletedAt: attempt.StartedAt.UTC(),
	}
	commitInput := application.WorkerResultCommit{
		RunRef: runRef, StageRef: stageRef, AttemptRef: attempt.Ref,
		WorkerID: "worker-integration", FencingToken: attempt.FencingToken,
		AttemptStatus: domain.AttemptDegraded, Stage: resultStage,
		StageOutput: &application.StageOutputCommit{
			Envelope: envelope, RegistryVersion: "1.0.0",
			RegistryFingerprint:     "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			PayloadSchemaRef:        "schema://quant/trend/1.0.0",
			QualitySummarySchemaRef: "schema://quality/trend/1.0.0",
		},
	}

	// Inject a failure after both Stage Output resources and the Attempt update
	// have been issued. The transaction must roll all of them back together.
	triggerName := "trg_fail_researchflow_stage_update_" + suffix
	if _, err := db.ExecContext(ctx, "CREATE TRIGGER "+triggerName+
		" BEFORE UPDATE ON researchflow_stages FOR EACH ROW "+
		" SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected stage update failure'"); err != nil {
		t.Fatalf("create Stage update failure trigger: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DROP TRIGGER IF EXISTS "+triggerName)
	}()
	if err := repository.CommitWorkerResult(ctx, commitInput); err == nil {
		t.Fatal("CommitWorkerResult succeeded despite injected Stage update failure")
	}
	rolledBackAttempt, err := repository.GetAttempt(ctx, attempt.Ref)
	if err != nil || rolledBackAttempt.Status != domain.AttemptRunning ||
		rolledBackAttempt.LeaseOwner != "worker-integration" || rolledBackAttempt.LeaseExpiresAt == nil {
		t.Fatalf("failed result transaction did not roll back Attempt/lease: attempt=%+v err=%v", rolledBackAttempt, err)
	}
	rolledBackStage, err := repository.GetStage(ctx, stageRef)
	if err != nil || rolledBackStage.Status != domain.StageRunning ||
		rolledBackStage.OutputRef != nil || rolledBackStage.QualitySummaryRef != nil {
		t.Fatalf("failed result transaction did not preserve running Stage: stage=%+v err=%v", rolledBackStage, err)
	}
	var resourceCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_stage_output_resources
		WHERE run_ref = ? AND stage_ref = ?`, runRef, stageRef).Scan(&resourceCount); err != nil {
		t.Fatalf("count rolled-back Stage Output resources: %v", err)
	}
	if resourceCount != 0 {
		t.Fatalf("failed result transaction left %d Stage Output resources; want 0", resourceCount)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER "+triggerName); err != nil {
		t.Fatalf("drop Stage update failure trigger: %v", err)
	}

	if err := repository.CommitWorkerResult(ctx, commitInput); err != nil {
		t.Fatalf("CommitWorkerResult after removing failure injection: %v", err)
	}
	// 模拟 Worker/进程重启：创建新的 SQL 连接池和 Repository，再从 MariaDB 恢复 Run、Attempt、Stage 和 Output。
	recoveryConnector, err := mysql.NewConnector(config)
	if err != nil {
		t.Fatalf("create recovery MariaDB connector: %v", err)
	}
	recoveryDB, err := platformstorage.OpenSQL(ctx, recoveryConnector, platformstorage.DefaultSQLConfig())
	if err != nil {
		t.Fatalf("open recovery MariaDB connection: %v", err)
	}
	defer recoveryDB.Close()
	restartedRepository, err := NewMySQLRunRepository(recoveryDB, CapacityLimits{MaxQueuedRuns: 1000, MaxWorkers: 64})
	if err != nil {
		t.Fatalf("recreate Researchflow repository after Worker restart: %v", err)
	}
	recoveredRun, err := restartedRepository.GetRunDomain(ctx, runRef)
	if err != nil || recoveredRun.Run.Ref != runRef || recoveredRun.Run.Status != domain.RunRunning {
		t.Fatalf("Run was not recoverable after Worker restart: run=%+v err=%v", recoveredRun.Run, err)
	}
	persistedAttempt, err := restartedRepository.GetAttempt(ctx, attempt.Ref)
	if err != nil || persistedAttempt.Status != domain.AttemptDegraded ||
		persistedAttempt.LeaseOwner != "" || persistedAttempt.LeaseExpiresAt != nil ||
		len(persistedAttempt.ReasonCodes) != 1 || persistedAttempt.ReasonCodes[0] != "test_quality_degraded" ||
		len(persistedAttempt.DiagnosticRefs) != 1 || persistedAttempt.DiagnosticRefs[0] != `{"source":"test","detail":"fallback used"}` {
		t.Fatalf("persisted Attempt = %+v err=%v", persistedAttempt, err)
	}
	attemptHistory, err := restartedRepository.ListAttemptsForRun(ctx, runRef)
	if err != nil || len(attemptHistory) != 1 || len(attemptHistory[0].ReasonCodes) != 1 || attemptHistory[0].ReasonCodes[0] != "test_quality_degraded" ||
		len(attemptHistory[0].DiagnosticRefs) != 1 || attemptHistory[0].DiagnosticRefs[0] != `{"source":"test","detail":"fallback used"}` {
		t.Fatalf("persisted Attempt history = %+v err=%v", attemptHistory, err)
	}
	persistedStage, err := repository.GetStage(ctx, stageRef)
	if err != nil || persistedStage.Status != domain.StageDegraded ||
		persistedStage.OutputRef == nil || persistedStage.QualitySummaryRef == nil ||
		*persistedStage.OutputRef == *persistedStage.QualitySummaryRef {
		t.Fatalf("persisted Stage = %+v err=%v", persistedStage, err)
	}
	payload, err := restartedRepository.GetStageOutputResource(ctx, *persistedStage.OutputRef)
	if err != nil || payload.Kind != "payload" || string(payload.Content) != `{"trend":"up"}` ||
		payload.RegistryVersion != "1.0.0" || payload.SchemaRef != "schema://quant/trend/1.0.0" {
		t.Fatalf("persisted Payload resource = %+v err=%v", payload, err)
	}
	quality, err := restartedRepository.GetStageOutputResource(ctx, *persistedStage.QualitySummaryRef)
	if err != nil || quality.Kind != "quality_summary" || string(quality.Content) != `{"quality":"degraded"}` ||
		quality.SchemaRef != "schema://quality/trend/1.0.0" {
		t.Fatalf("persisted QualitySummary resource = %+v err=%v", quality, err)
	}
}
