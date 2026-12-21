package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

type runTerminalOutboxPayload struct {
	SourceEventRef    string           `json:"source_event_ref"`
	RunRef            string           `json:"run_ref"`
	Status            domain.RunStatus `json:"status"`
	TerminationReason *string          `json:"termination_reason"`
	SystemAsOf        string           `json:"system_as_of"`
	FinishedAt        string           `json:"finished_at"`
	ResultSummaryRef  *string          `json:"result_summary_ref"`
	TemplateRef       string           `json:"template_ref"`
	TemplateVersion   string           `json:"template_version"`
}

func readRunTerminalOutboxPayload(t *testing.T, db *sql.DB, outboxRef string) runTerminalOutboxPayload {
	t.Helper()
	var eventType, schemaVersion, rawPayload string
	if err := db.QueryRowContext(context.Background(), `SELECT event_type, schema_version, payload
		FROM researchflow_outbox WHERE outbox_ref = ?`, outboxRef).Scan(&eventType, &schemaVersion, &rawPayload); err != nil {
		t.Fatalf("read Researchflow terminal Outbox payload: %v", err)
	}
	if eventType != "researchflow.run.terminal" || schemaVersion != "1.0.0" {
		t.Fatalf("Researchflow terminal event metadata = (%s, %s), want researchflow.run.terminal/1.0.0", eventType, schemaVersion)
	}
	var payload runTerminalOutboxPayload
	if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
		t.Fatalf("decode Researchflow terminal Outbox payload: %v", err)
	}
	if _, err := parseResearchflowTime(payload.SystemAsOf); err != nil {
		t.Fatalf("invalid terminal payload system_as_of %q: %v", payload.SystemAsOf, err)
	}
	if _, err := parseResearchflowTime(payload.FinishedAt); err != nil {
		t.Fatalf("invalid terminal payload finished_at %q: %v", payload.FinishedAt, err)
	}
	return payload
}

func TestMariaDBFinalizeRunAtomicallyPersistsSummaryAndOutbox(t *testing.T) {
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
	runRef := "finalize-run-" + suffix
	stageRef := "finalize-stage-" + suffix
	fingerprint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	templateFingerprint := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	record := application.CreateRunRecord{
		Scope: application.IdempotencyScope{
			CallerRef: "researchflow-finalize-test", Operation: "CreateRun", Key: "finalize-" + suffix,
		},
		Fingerprint: fingerprint,
		Run: domain.Run{
			Ref: runRef, SchemaVersion: "run-v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
			TemplateRef: "finalize-template", TemplateVersion: "v1",
			TemplateFingerprint: templateFingerprint, InputSnapshotRefs: []string{},
			CorrelationID: "finalize-correlation-" + suffix,
		},
		Stages: []domain.Stage{{
			Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{},
		}},
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "finalize-template", Version: "v1", Fingerprint: templateFingerprint,
			Stages: []template.ResolvedStage{{Definition: template.StageDefinition{Code: "context"}}},
		},
		Parameters: json.RawMessage(`{}`),
	}
	if _, err := repository.CreateRunAtomic(ctx, record); err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	startedAt := formatResearchflowTimeValue(now)
	finishedAt := formatResearchflowTimeValue(now.Add(time.Second))
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_runs
		SET status = ?, version = version + 1, started_at = ? WHERE run_ref = ?`,
		string(domain.RunRunning), startedAt, runRef); err != nil {
		t.Fatalf("start fixture Run: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_stages
		SET status = ?, version = version + 1, started_at = ?, finished_at = ?
		WHERE stage_ref = ?`,
		string(domain.StageSucceeded), startedAt, finishedAt, stageRef); err != nil {
		t.Fatalf("finish fixture Stage: %v", err)
	}

	input := RunFinalization{
		RunRef: runRef, ExpectedVersion: 2,
		ResultSummaryRef: "summary-" + suffix, SummarySchemaVersion: "summary-v1",
		OutboxRef: "outbox-" + suffix, TerminalStatus: domain.RunSucceeded,
		Summary: domain.ResultSummary{
			StageOutcomes:  map[string]domain.StageStatus{"context": domain.StageSucceeded},
			ExcludedStages: []domain.ExcludedStage{}, MissingStageCodes: []string{},
			DegradedStageCodes: []string{}, BlockedStageCodes: []string{},
			ReasonCodes: []string{}, Coverage: 1, QualityStatus: "valid",
			RiskGateDecisions: map[string]string{}, ActionabilityStatus: "not_evaluated",
		},
	}
	input.ResultRef = "result-" + suffix
	input.ResultSchemaVersion = "2.5.0"
	input.ResultPayload, _ = json.Marshal(map[string]any{
		"schema_version": "2.5.0", "run_ref": runRef, "report_status": "diagnostic",
		"run_status":        "succeeded",
		"report_diagnostic": map[string]string{"reason_code": "test_diagnostic", "message": "测试诊断报告"},
		"result_summary":    input.Summary,
	})
	staleSummary := input
	staleSummary.Summary.StageOutcomes = map[string]domain.StageStatus{"context": domain.StageFailed}
	if updated, err := repository.FinalizeRun(ctx, staleSummary); updated || err == nil {
		t.Fatalf("FinalizeRun accepted stale Stage summary updated=%v err=%v", updated, err)
	}

	updated, err := repository.FinalizeRun(ctx, input)
	if err != nil || !updated {
		t.Fatalf("FinalizeRun updated=%v err=%v", updated, err)
	}

	var runStatus, summaryRef string
	var runVersion uint64
	if err := db.QueryRowContext(ctx, `SELECT status, version, result_summary_ref
		FROM researchflow_runs WHERE run_ref = ?`, runRef).Scan(&runStatus, &runVersion, &summaryRef); err != nil {
		t.Fatalf("read finalized Run: %v", err)
	}
	if domain.RunStatus(runStatus) != domain.RunSucceeded || runVersion != 3 || summaryRef != input.ResultSummaryRef {
		t.Fatalf("finalized Run state=%s version=%d summary=%s", runStatus, runVersion, summaryRef)
	}
	var summaryCount, outboxCount, runResultCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_result_summaries WHERE run_ref = ?`, runRef).Scan(&summaryCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_outbox WHERE run_ref = ? AND event_type = ?`, runRef, runFinalizedEventType).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_run_results WHERE run_ref = ?`, runRef).Scan(&runResultCount); err != nil {
		t.Fatal(err)
	}
	if summaryCount != 1 || outboxCount != 1 || runResultCount != 1 {
		t.Fatalf("summary count=%d outbox count=%d, want one each", summaryCount, outboxCount)
	}
	terminalPayload := readRunTerminalOutboxPayload(t, db, input.OutboxRef)
	if terminalPayload.SourceEventRef != runRef || terminalPayload.RunRef != runRef ||
		terminalPayload.Status != domain.RunSucceeded || terminalPayload.TerminationReason != nil ||
		terminalPayload.ResultSummaryRef == nil || *terminalPayload.ResultSummaryRef != input.ResultSummaryRef ||
		terminalPayload.TemplateRef != record.Run.TemplateRef ||
		terminalPayload.TemplateVersion != record.Run.TemplateVersion {
		t.Fatalf("Researchflow terminal event payload does not match finalized Run: %+v", terminalPayload)
	}
	if _, err := repository.FinalizeRun(ctx, input); !errors.Is(err, ErrRunAlreadyFinalized) {
		t.Fatalf("duplicate FinalizeRun error=%v, want ErrRunAlreadyFinalized", err)
	}

	// Worker A claims the event. Once its lease expires, Worker B reclaims it
	// with a higher generation; A must not acknowledge B's lease.
	claimedA, err := repository.ClaimOutbox(ctx, "worker-a", runRef, 10, 30*time.Second)
	if err != nil || len(claimedA) != 1 {
		t.Fatalf("Worker A ClaimOutbox got %d messages, err=%v", len(claimedA), err)
	}
	if claimedA[0].AttemptCount != 1 || claimedA[0].LeaseGeneration != 1 {
		t.Fatalf("Worker A claim metadata = attempt %d generation %d", claimedA[0].AttemptCount, claimedA[0].LeaseGeneration)
	}
	renewedUntil, renewed, err := repository.RenewOutboxLease(ctx, input.OutboxRef, "worker-a", claimedA[0].LeaseGeneration, 60*time.Second)
	if err != nil || !renewed || !renewedUntil.After(now.Add(30*time.Second)) {
		t.Fatalf("Worker A RenewOutboxLease = (%s, %v), err=%v", renewedUntil, renewed, err)
	}
	var persistedLease string
	if err := db.QueryRowContext(ctx, `SELECT lease_expires_at FROM researchflow_outbox WHERE outbox_ref = ?`, input.OutboxRef).Scan(&persistedLease); err != nil {
		t.Fatalf("read renewed Outbox lease: %v", err)
	}
	persistedExpiry, err := parseResearchflowTime(persistedLease)
	if err != nil || !persistedExpiry.Equal(renewedUntil) {
		t.Fatalf("persisted Outbox lease expiry = %s, want %s (err=%v)", persistedExpiry, renewedUntil, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_outbox SET lease_expires_at = ?
		WHERE outbox_ref = ?`, formatResearchflowTimeValue(now.Add(-time.Second)), input.OutboxRef); err != nil {
		t.Fatalf("expire Worker A lease: %v", err)
	}
	if _, renewed, err := repository.RenewOutboxLease(ctx, input.OutboxRef, "worker-a", claimedA[0].LeaseGeneration, time.Minute); err != nil || renewed {
		t.Fatalf("expired Worker A lease renewal = %v, err=%v; want false", renewed, err)
	}
	claimedB, err := repository.ClaimOutbox(ctx, "worker-b", runRef, 10, 30*time.Second)
	if err != nil || len(claimedB) != 1 {
		t.Fatalf("Worker B ClaimOutbox got %d messages, err=%v", len(claimedB), err)
	}
	if claimedB[0].LeaseGeneration != 2 || claimedB[0].AttemptCount != 2 {
		t.Fatalf("Worker B claim metadata = attempt %d generation %d", claimedB[0].AttemptCount, claimedB[0].LeaseGeneration)
	}
	// Worker A must not mutate Worker B's reclaimed lease, even with its old owner/token pair.
	if acknowledged, err := repository.AcknowledgeOutbox(ctx, input.OutboxRef, "worker-a", claimedA[0].LeaseGeneration); err != nil || acknowledged {
		t.Fatalf("stale Worker A acknowledgement = %v, err=%v; want false", acknowledged, err)
	}
	if retried, err := repository.RetryOutbox(ctx, input.OutboxRef, "worker-a", claimedA[0].LeaseGeneration, time.Now().UTC().Add(time.Minute), "stale_failure"); err != nil || retried {
		t.Fatalf("stale Worker A retry = %v, err=%v; want false", retried, err)
	}
	retryAt := time.Now().UTC().Add(2 * time.Second)
	if retried, err := repository.RetryOutbox(ctx, input.OutboxRef, "worker-b", claimedB[0].LeaseGeneration, retryAt, "temporary_failure"); err != nil || !retried {
		t.Fatalf("Worker B RetryOutbox = %v, err=%v", retried, err)
	}
	if acknowledged, err := repository.AcknowledgeOutbox(ctx, input.OutboxRef, "worker-b", claimedB[0].LeaseGeneration); err != nil || acknowledged {
		t.Fatalf("Worker B acknowledgement after retry release = %v, err=%v; want false", acknowledged, err)
	}
	if renewed, ok, err := repository.RenewOutboxLease(ctx, input.OutboxRef, "worker-b", claimedB[0].LeaseGeneration, time.Minute); err != nil || ok || !renewed.IsZero() {
		t.Fatalf("Worker B renewal after retry release = (%s, %v), err=%v; want zero/false", renewed, ok, err)
	}
	if claimed, err := repository.ClaimOutbox(ctx, "worker-c", runRef, 10, 30*time.Second); err != nil || len(claimed) != 0 {
		t.Fatalf("message claimed before next_attempt_at: count=%d err=%v", len(claimed), err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_outbox SET next_attempt_at = ?
		WHERE outbox_ref = ?`, formatResearchflowTimeValue(now.Add(-time.Second)), input.OutboxRef); err != nil {
		t.Fatalf("make Outbox retry due: %v", err)
	}
	claimedC, err := repository.ClaimOutbox(ctx, "worker-c", runRef, 10, 30*time.Second)
	if err != nil || len(claimedC) != 1 || claimedC[0].LeaseGeneration != 3 || claimedC[0].AttemptCount != 3 {
		t.Fatalf("Worker C retry claim = %+v, err=%v", claimedC, err)
	}
	if acknowledged, err := repository.AcknowledgeOutbox(ctx, input.OutboxRef, "worker-c", claimedC[0].LeaseGeneration); err != nil || !acknowledged {
		t.Fatalf("Worker C acknowledgement = %v, err=%v", acknowledged, err)
	}
}

func TestMariaDBFinalizeRunAtomicallyPersistsRunResultAndReadsItBack(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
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
	repository, err := NewMySQLRunRepository(db, CapacityLimits{MaxQueuedRuns: 1000, MaxWorkers: 64})
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	now := time.Now().UTC()
	runRef := "finalize-result-run-" + suffix
	stageRef := "finalize-result-stage-" + suffix
	fingerprint := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	templateFingerprint := "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	record := application.CreateRunRecord{
		Scope:       application.IdempotencyScope{CallerRef: "researchflow-result-test", Operation: "CreateRun", Key: "result-" + suffix},
		Fingerprint: fingerprint,
		Run: domain.Run{
			Ref: runRef, SchemaVersion: "run-v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
			TemplateRef: "result-template", TemplateVersion: "v1", TemplateFingerprint: templateFingerprint,
			InputSnapshotRefs: []string{}, CorrelationID: "result-correlation-" + suffix,
		},
		Stages: []domain.Stage{{
			Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{},
		}},
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "result-template", Version: "v1", Fingerprint: templateFingerprint,
			Stages: []template.ResolvedStage{{Definition: template.StageDefinition{Code: "context"}}},
		},
		Parameters: json.RawMessage(`{}`),
	}
	if _, err := repository.CreateRunAtomic(ctx, record); err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	stamp := formatResearchflowTimeValue(now)
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_runs SET status = ?, version = version + 1, started_at = ? WHERE run_ref = ?`,
		string(domain.RunRunning), stamp, runRef); err != nil {
		t.Fatalf("start fixture Run: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_stages SET status = ?, version = version + 1, started_at = ?, finished_at = ? WHERE stage_ref = ?`,
		string(domain.StageSucceeded), stamp, stamp, stageRef); err != nil {
		t.Fatalf("finish fixture Stage: %v", err)
	}

	input := completeFinalizationForTest()
	payload, _ := json.Marshal(map[string]any{
		"schema_version": "2.5.0", "run_ref": runRef, "report_status": "diagnostic",
		"run_status":        "succeeded",
		"report_diagnostic": map[string]string{"reason_code": "test_diagnostic", "message": "测试诊断报告"},
		"result_summary":    input.Summary,
	})
	input.RunRef = runRef
	// The fixture above moves the Run from created version 1 to running version 2.
	input.ExpectedVersion = 2
	input.ResultSummaryRef = "result-summary-" + suffix
	input.OutboxRef = "result-outbox-" + suffix
	input.ResultRef = "result-result-" + suffix
	input.ResultSchemaVersion = "2.5.0"
	input.ResultPayload = payload
	input.Summary.StageOutcomes = map[string]domain.StageStatus{"context": domain.StageSucceeded}
	if updated, err := repository.FinalizeRun(ctx, input); err != nil || !updated {
		t.Fatalf("FinalizeRun updated=%v err=%v", updated, err)
	}

	stored, err := repository.GetRunResult(ctx, runRef)
	if err != nil {
		t.Fatalf("GetRunResult: %v", err)
	}
	if stored.ResultRef != input.ResultRef || stored.RunRef != runRef ||
		stored.SchemaVersion != input.ResultSchemaVersion || string(stored.Payload) != string(payload) {
		t.Fatalf("stored RunResult = %+v, want ref=%s run=%s", stored, input.ResultRef, runRef)
	}
	aggregate, err := repository.GetRunDomain(ctx, runRef)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if aggregate.Run.ResultRef == nil || *aggregate.Run.ResultRef != input.ResultRef {
		t.Fatalf("finalized Run result_ref = %v, want %s", aggregate.Run.ResultRef, input.ResultRef)
	}
}

func TestFinalizeRunRejectsIncompleteSummaryBeforeTransaction(t *testing.T) {
	repository := &MySQLRunRepository{db: &sql.DB{}}
	_, err := repository.FinalizeRun(context.Background(), RunFinalization{
		RunRef: "run-1", ExpectedVersion: 1, ResultSummaryRef: "summary-1",
		SummarySchemaVersion: "v1", OutboxRef: "outbox-1",
		TerminalStatus: domain.RunSucceeded,
	})
	if err == nil {
		t.Fatal("expected incomplete summary to be rejected")
	}
	if errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("incomplete summary reached the database: %v", err)
	}
}

func completeFinalizationForTest() RunFinalization {
	summary := domain.ResultSummary{
		StageOutcomes:  map[string]domain.StageStatus{"context": domain.StageSucceeded},
		ExcludedStages: []domain.ExcludedStage{}, MissingStageCodes: []string{},
		DegradedStageCodes: []string{}, BlockedStageCodes: []string{}, ReasonCodes: []string{},
		Coverage: 1, QualityStatus: "valid", RiskGateDecisions: map[string]string{},
		ActionabilityStatus: "not_evaluated",
	}
	payload, _ := json.Marshal(map[string]any{
		"schema_version": "2.5.0", "run_ref": "run-1", "report_status": "diagnostic",
		"run_status":        "succeeded",
		"report_diagnostic": map[string]string{"reason_code": "test_diagnostic", "message": "测试诊断报告"},
		"result_summary":    summary,
	})
	return RunFinalization{
		RunRef: "run-1", ExpectedVersion: 1, ResultSummaryRef: "summary-1",
		SummarySchemaVersion: "v1", OutboxRef: "outbox-1", TerminalStatus: domain.RunSucceeded,
		Summary: summary, ResultRef: "result-1", ResultSchemaVersion: "2.5.0", ResultPayload: payload,
	}
}

func withRunResultForFinalizationTest(t *testing.T, input RunFinalization) RunFinalization {
	t.Helper()
	input.ResultRef = "run-result-" + input.RunRef
	input.ResultSchemaVersion = "2.5.0"
	if input.TerminalStatus == domain.RunFailed || input.TerminalStatus == domain.RunCancelled {
		payload := map[string]any{
			"schema_version":     input.ResultSchemaVersion,
			"run_ref":            input.RunRef,
			"report_status":      "diagnostic",
			"run_status":         string(input.TerminalStatus),
			"termination_reason": input.TerminationReason,
			"report_diagnostic": map[string]string{
				"reason_code": "terminal_run_diagnostic",
				"message":     "Run 已终结，保存执行诊断摘要。",
			},
			"result_summary": input.Summary,
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		input.ResultPayload = encoded
		return input
	}
	payload := map[string]string{
		"schema_version": input.ResultSchemaVersion,
		"run_ref":        input.RunRef,
		"report_status":  "complete",
		"system_as_of":   "2026-11-09T10:00:00Z",
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	input.ResultPayload = encoded
	return input
}

func TestFinalizeRunRejectsIncompleteRunResultBeforeTransaction(t *testing.T) {
	repository := &MySQLRunRepository{db: &sql.DB{}}
	input := completeFinalizationForTest()
	input.ResultRef = "result-1"
	input.ResultSchemaVersion = ""
	input.ResultPayload = nil
	_, err := repository.FinalizeRun(context.Background(), input)
	if err == nil || errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("partial RunResult identity reached database or passed: %v", err)
	}
}

func TestFinalizeRunRejectsMismatchedDiagnosticTerminationReasonBeforeTransaction(t *testing.T) {
	repository := &MySQLRunRepository{db: &sql.DB{}}
	input := completeFinalizationForTest()
	input.TerminationReason = "deadline_exceeded"
	_, err := repository.FinalizeRun(context.Background(), input)
	if err == nil || errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("diagnostic RunResult with mismatched termination_reason passed validation: %v", err)
	}
}

func TestFinalizeRunRejectsUnboundRunResultPayloadBeforeTransaction(t *testing.T) {
	repository := &MySQLRunRepository{db: &sql.DB{}}
	for name, payload := range map[string]json.RawMessage{
		"wrong_run":     json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-2","system_as_of":"2026-12-20T00:00:00Z"}`),
		"wrong_schema":  json.RawMessage(`{"schema_version":"9.9.9","report_status":"complete","run_ref":"run-1","system_as_of":"2026-12-20T00:00:00Z"}`),
		"not_an_object": json.RawMessage(`[]`),
		"invalid_json":  json.RawMessage(`{"schema_version":`),
	} {
		t.Run(name, func(t *testing.T) {
			input := completeFinalizationForTest()
			input.ResultRef = "result-1"
			input.ResultSchemaVersion = "2.5.0"
			input.ResultPayload = payload
			_, err := repository.FinalizeRun(context.Background(), input)
			if err == nil || errors.Is(err, sql.ErrConnDone) {
				t.Fatalf("unbound RunResult payload reached database or passed: %v", err)
			}
		})
	}
}

func TestMariaDBFinalizeCancellationRunAtomicallyPersistsSummaryAndOutbox(t *testing.T) {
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
	runRef := "finalize-cancel-run-" + suffix
	stageRef := "finalize-cancel-stage-" + suffix
	fingerprint := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	templateFingerprint := "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	record := application.CreateRunRecord{
		Scope: application.IdempotencyScope{
			CallerRef: "researchflow-finalize-cancel-test", Operation: "CreateRun", Key: "finalize-cancel-" + suffix,
		},
		Fingerprint: fingerprint,
		Run: domain.Run{
			Ref: runRef, SchemaVersion: "run-v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
			TemplateRef: "finalize-cancel-template", TemplateVersion: "v1",
			TemplateFingerprint: templateFingerprint, InputSnapshotRefs: []string{},
			CorrelationID: "finalize-cancel-correlation-" + suffix,
		},
		Stages: []domain.Stage{{
			Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{},
		}},
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "finalize-cancel-template", Version: "v1", Fingerprint: templateFingerprint,
			Stages: []template.ResolvedStage{{Definition: template.StageDefinition{Code: "context"}}},
		},
		Parameters: json.RawMessage(`{}`),
	}
	if _, err := repository.CreateRunAtomic(ctx, record); err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	finishedAt := formatResearchflowTimeValue(now.Add(time.Second))
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_runs
		SET status = ?, version = version + 1, termination_reason = ?
		WHERE run_ref = ?`, string(domain.RunCancelling), "user_cancelled", runRef); err != nil {
		t.Fatalf("mark fixture Run cancelling: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_stages
		SET status = ?, version = version + 1, reason_codes = ?, finished_at = ?
		WHERE stage_ref = ?`, string(domain.StageCancelled), `["user_cancelled"]`, finishedAt, stageRef); err != nil {
		t.Fatalf("cancel fixture Stage: %v", err)
	}

	input := application.CancellationFinalizationRecord{
		RunRef: runRef, ExpectedVersion: 2,
		ResultSummaryRef: "summary-cancel-" + suffix, SummarySchemaVersion: "summary-v1",
		OutboxRef: "outbox-cancel-" + suffix, TerminalStatus: domain.RunCancelled,
		TerminationReason: "user_cancelled",
		Summary: domain.ResultSummary{
			StageOutcomes:     map[string]domain.StageStatus{"context": domain.StageCancelled},
			RiskGateDecisions: map[string]string{}, ExcludedStages: []domain.ExcludedStage{},
			MissingStageCodes: []string{"context"}, DegradedStageCodes: []string{},
			BlockedStageCodes: []string{}, ReasonCodes: []string{"user_cancelled"},
		},
	}
	input.ResultRef = "result-cancel-" + suffix
	input.ResultSchemaVersion = "2.5.0"
	input.ResultPayload, _ = json.Marshal(map[string]any{
		"schema_version": "2.5.0", "run_ref": runRef, "report_status": "diagnostic",
		"run_status":         "cancelled",
		"termination_reason": "user_cancelled",
		"report_diagnostic":  map[string]string{"reason_code": "run_cancelled", "message": "Run 已由用户取消"},
		"result_summary":     input.Summary,
	})
	updated, err := repository.FinalizeCancellationRun(ctx, input)
	if err != nil || !updated {
		t.Fatalf("FinalizeCancellationRun updated=%v err=%v", updated, err)
	}

	var runStatus, terminationReason, summaryRef string
	var runVersion uint64
	if err := db.QueryRowContext(ctx, `SELECT status, version, termination_reason, result_summary_ref
		FROM researchflow_runs WHERE run_ref = ?`, runRef).Scan(&runStatus, &runVersion, &terminationReason, &summaryRef); err != nil {
		t.Fatalf("read cancelled Run: %v", err)
	}
	if domain.RunStatus(runStatus) != domain.RunCancelled || runVersion != 3 ||
		terminationReason != "user_cancelled" || summaryRef != input.ResultSummaryRef {
		t.Fatalf("cancelled Run state=%s version=%d reason=%s summary=%s", runStatus, runVersion, terminationReason, summaryRef)
	}
	var summaryCount, outboxCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_result_summaries WHERE run_ref = ?`, runRef).Scan(&summaryCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_outbox WHERE run_ref = ? AND event_type = ?`, runRef, runFinalizedEventType).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if summaryCount != 1 || outboxCount != 1 {
		t.Fatalf("summary count=%d outbox count=%d, want one each", summaryCount, outboxCount)
	}
	terminalPayload := readRunTerminalOutboxPayload(t, db, input.OutboxRef)
	if terminalPayload.SourceEventRef != runRef || terminalPayload.RunRef != runRef ||
		terminalPayload.Status != domain.RunCancelled || terminalPayload.TerminationReason == nil ||
		*terminalPayload.TerminationReason != "user_cancelled" || terminalPayload.ResultSummaryRef != nil {
		t.Fatalf("Researchflow cancelled event payload does not match frozen Golden: %+v", terminalPayload)
	}
}

// TestMariaDBFinalizeRunRollsBackWhenOutboxInsertFails verifies that a
// failure after the ResultSummary insert cannot leave a partial terminal Run.
func TestMariaDBFinalizeRunRollsBackWhenOutboxInsertFails(t *testing.T) {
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
	runRef := "rollback-finalize-run-" + suffix
	stageRef := "rollback-finalize-stage-" + suffix
	now := time.Now().UTC()
	fingerprint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	templateFingerprint := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	record := application.CreateRunRecord{
		Scope: application.IdempotencyScope{
			CallerRef: "researchflow-finalize-rollback-test", Operation: "CreateRun", Key: "rollback-" + suffix,
		},
		Fingerprint: fingerprint,
		Run: domain.Run{
			Ref: runRef, SchemaVersion: "run-v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
			TemplateRef: "rollback-template", TemplateVersion: "v1",
			TemplateFingerprint: templateFingerprint, InputSnapshotRefs: []string{},
			CorrelationID: "rollback-correlation-" + suffix,
		},
		Stages: []domain.Stage{{
			Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{},
		}},
		ResolvedTemplate: template.ResolvedTemplate{
			Ref: "rollback-template", Version: "v1", Fingerprint: templateFingerprint,
			Stages: []template.ResolvedStage{{Definition: template.StageDefinition{Code: "context"}}},
		},
		Parameters: json.RawMessage(`{}`),
	}
	if _, err := repository.CreateRunAtomic(ctx, record); err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	startedAt := formatResearchflowTimeValue(now)
	finishedAt := formatResearchflowTimeValue(now.Add(time.Second))
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_runs
		SET status = ?, version = version + 1, started_at = ? WHERE run_ref = ?`,
		string(domain.RunRunning), startedAt, runRef); err != nil {
		t.Fatalf("start fixture Run: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_stages
		SET status = ?, version = version + 1, started_at = ?, finished_at = ?
		WHERE stage_ref = ?`,
		string(domain.StageSucceeded), startedAt, finishedAt, stageRef); err != nil {
		t.Fatalf("finish fixture Stage: %v", err)
	}

	triggerName := "researchflow_fail_outbox_" + suffix
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER `+triggerName+` BEFORE INSERT ON researchflow_outbox
		FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'forced Researchflow Outbox insert failure'`); err != nil {
		t.Fatalf("create Outbox failure trigger: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DROP TRIGGER IF EXISTS "+triggerName)
	}()

	input := RunFinalization{
		RunRef: runRef, ExpectedVersion: 2,
		ResultSummaryRef: "rollback-summary-" + suffix, SummarySchemaVersion: "summary-v1",
		OutboxRef: "rollback-outbox-" + suffix, TerminalStatus: domain.RunSucceeded,
		Summary: domain.ResultSummary{
			StageOutcomes:  map[string]domain.StageStatus{"context": domain.StageSucceeded},
			ExcludedStages: []domain.ExcludedStage{}, MissingStageCodes: []string{},
			DegradedStageCodes: []string{}, BlockedStageCodes: []string{},
			ReasonCodes: []string{}, Coverage: 1, QualityStatus: "valid",
			RiskGateDecisions: map[string]string{}, ActionabilityStatus: "not_evaluated",
		},
	}
	input.ResultRef = "rollback-result-" + suffix
	input.ResultSchemaVersion = "2.5.0"
	input.ResultPayload, _ = json.Marshal(map[string]any{
		"schema_version": "2.5.0", "run_ref": runRef, "report_status": "diagnostic",
		"run_status":        "succeeded",
		"report_diagnostic": map[string]string{"reason_code": "test_diagnostic", "message": "测试诊断报告"},
		"result_summary":    input.Summary,
	})
	if updated, err := repository.FinalizeRun(ctx, input); err == nil || updated {
		t.Fatalf("FinalizeRun updated=%v err=%v, want failed transaction", updated, err)
	}

	var status string
	var version uint64
	var summaryRef, resultRef sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT status, version, result_summary_ref, result_ref
		FROM researchflow_runs WHERE run_ref = ?`, runRef).Scan(&status, &version, &summaryRef, &resultRef); err != nil {
		t.Fatalf("read Run after rollback: %v", err)
	}
	if domain.RunStatus(status) != domain.RunRunning || version != 2 || summaryRef.Valid || resultRef.Valid {
		t.Fatalf("Run changed despite Outbox failure: status=%s version=%d summary_ref=%v result_ref=%v", status, version, summaryRef, resultRef)
	}
	var summaryCount, outboxCount, runResultCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_result_summaries WHERE run_ref = ?", runRef).Scan(&summaryCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_outbox WHERE run_ref = ?", runRef).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_run_results WHERE run_ref = ?", runRef).Scan(&runResultCount); err != nil {
		t.Fatal(err)
	}
	if summaryCount != 0 || outboxCount != 0 || runResultCount != 0 {
		t.Fatalf("partial finalization persisted: summaries=%d run_results=%d outbox=%d, want 0/0/0", summaryCount, runResultCount, outboxCount)
	}
}

// TestMariaDBFinalizeRunConcurrentCAS ensures competing finalizers cannot
// persist duplicate summaries or finalized events for one Run version.
func TestMariaDBFinalizeRunConcurrentCAS(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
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
	repository, err := NewMySQLRunRepository(db, CapacityLimits{MaxQueuedRuns: 1000, MaxWorkers: 64})
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	now := time.Now().UTC()
	runRef, stageRef := "concurrent-finalize-run-"+suffix, "concurrent-finalize-stage-"+suffix
	templateFingerprint := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	record := application.CreateRunRecord{
		Scope:       application.IdempotencyScope{CallerRef: "researchflow-finalize-race", Operation: "CreateRun", Key: "race-" + suffix},
		Fingerprint: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		Run: domain.Run{Ref: runRef, SchemaVersion: "run-v1", Status: domain.RunCreated, Version: 1,
			SystemAsOf: now.Add(-time.Minute), DeadlineAt: now.Add(5 * time.Minute),
			TemplateRef: "concurrent-template", TemplateVersion: "v1", TemplateFingerprint: templateFingerprint,
			InputSnapshotRefs: []string{}, CorrelationID: "concurrent-finalize-" + suffix},
		Stages: []domain.Stage{{Ref: stageRef, RunRef: runRef, Code: "context", Status: domain.StagePending,
			Version: 1, Required: true, Dependencies: []string{}, RetryPolicyRef: "retry-v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{}}},
		ResolvedTemplate: template.ResolvedTemplate{Ref: "concurrent-template", Version: "v1",
			Fingerprint: templateFingerprint, Stages: []template.ResolvedStage{{Definition: template.StageDefinition{Code: "context"}}}},
		Parameters: json.RawMessage(`{}`),
	}
	if _, err := repository.CreateRunAtomic(ctx, record); err != nil {
		t.Fatalf("CreateRunAtomic: %v", err)
	}
	started, finished := formatResearchflowTimeValue(now), formatResearchflowTimeValue(now.Add(time.Second))
	if _, err := db.ExecContext(ctx, "UPDATE researchflow_runs SET status=?, version=version+1, started_at=? WHERE run_ref=?",
		string(domain.RunRunning), started, runRef); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE researchflow_stages SET status=?, version=version+1, started_at=?, finished_at=? WHERE stage_ref=?",
		string(domain.StageSucceeded), started, finished, stageRef); err != nil {
		t.Fatal(err)
	}

	makeRaceInput := func(label string) RunFinalization {
		input := completeFinalizationForTest()
		input.RunRef = runRef
		input.ExpectedVersion = 2
		input.ResultSummaryRef = "race-summary-" + label + "-" + suffix
		input.OutboxRef = "race-outbox-" + label + "-" + suffix
		input.ResultRef = "race-result-" + label + "-" + suffix
		input.ResultPayload, _ = json.Marshal(map[string]any{
			"schema_version": "2.5.0", "run_ref": runRef, "report_status": "diagnostic",
			"run_status":        "succeeded",
			"report_diagnostic": map[string]string{"reason_code": "test_diagnostic", "message": "测试诊断报告"},
			"result_summary":    input.Summary,
		})
		return input
	}
	inputs := []RunFinalization{makeRaceInput("a"), makeRaceInput("b")}

	start := make(chan struct{})
	type outcome struct {
		updated bool
		err     error
	}
	results := make(chan outcome, 2)
	var wait sync.WaitGroup
	for _, input := range inputs {
		input := input
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			updated, err := repository.FinalizeRun(ctx, input)
			results <- outcome{updated: updated, err: err}
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	successes, finalizedLosers := 0, 0
	for result := range results {
		switch {
		case result.err == nil && result.updated:
			successes++
		case errors.Is(result.err, ErrRunAlreadyFinalized):
			finalizedLosers++
		default:
			t.Fatalf("unexpected competing finalizer result updated=%v err=%v", result.updated, result.err)
		}
	}
	if successes != 1 || finalizedLosers != 1 {
		t.Fatalf("competing finalizers: success=%d already_finalized=%d, want 1/1", successes, finalizedLosers)
	}
	var runStatus, summaryRef string
	var version uint64
	if err := db.QueryRowContext(ctx, "SELECT status, version, result_summary_ref FROM researchflow_runs WHERE run_ref=?", runRef).
		Scan(&runStatus, &version, &summaryRef); err != nil {
		t.Fatal(err)
	}
	if domain.RunStatus(runStatus) != domain.RunSucceeded || version != 3 {
		t.Fatalf("final Run status=%s version=%d, want succeeded/3", runStatus, version)
	}
	var summaries, events int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_result_summaries WHERE run_ref=?", runRef).Scan(&summaries); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM researchflow_outbox WHERE run_ref=? AND event_type=?", runRef, runFinalizedEventType).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if summaries != 1 || events != 1 {
		t.Fatalf("persisted summaries=%d events=%d, want 1/1 (summary_ref=%s)", summaries, events, summaryRef)
	}
}
