package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

type workerStoreFake struct {
	attempt     domain.Attempt
	snapshot    StageExecutionSnapshot
	snapshots   []StageExecutionSnapshot
	loads       int
	claims      int
	claimReplay bool
	renewErr    error
	commit      WorkerResultCommit
	commits     int
	cancelled   int
	cancelErr   error
	cancelOK    bool
}

func (f *workerStoreFake) ClaimAttempt(context.Context, string, string, string, string, time.Duration, int, int) (domain.Attempt, bool, error) {
	f.claims++
	return f.attempt, f.claimReplay, nil
}
func (f *workerStoreFake) LoadStageExecutionSnapshot(context.Context, string, string) (StageExecutionSnapshot, error) {
	f.loads++
	if len(f.snapshots) > 0 {
		index := f.loads - 1
		if index >= len(f.snapshots) {
			index = len(f.snapshots) - 1
		}
		return f.snapshots[index], nil
	}
	return f.snapshot, nil
}
func (f *workerStoreFake) RenewAttemptLease(context.Context, string, string, string, string, uint64, time.Duration) (time.Time, error) {
	return time.Now().Add(time.Minute), f.renewErr
}
func (f *workerStoreFake) ConfirmAttemptCancellation(context.Context, string, string, string, string, uint64, uint64) (bool, error) {
	f.cancelled++
	return f.cancelOK, f.cancelErr
}
func (f *workerStoreFake) CommitWorkerResult(_ context.Context, c WorkerResultCommit) error {
	f.commit = c
	f.commits++
	return nil
}

type workerFaultNormalizerFake struct {
	fault ExecutionFault
	err   error
}

func (f workerFaultNormalizerFake) NormalizeExecutionError(context.Context, error) (ExecutionFault, error) {
	return f.fault, f.err
}

type workerExecutorFake struct {
	result   StageExecutionResult
	err      error
	captured *StageExecutionRequest
}

type delayedWorkerExecutor struct {
	delay    time.Duration
	result   StageExecutionResult
	captured *StageExecutionRequest
}

func (e delayedWorkerExecutor) ExecuteStage(_ context.Context, request StageExecutionRequest) (StageExecutionResult, error) {
	if e.captured != nil {
		*e.captured = request
	}
	time.Sleep(e.delay)
	return e.result, nil
}

type blockingWorkerExecutor struct {
	started chan struct{}
	once    sync.Once
}

func (e *blockingWorkerExecutor) ExecuteStage(ctx context.Context, _ StageExecutionRequest) (StageExecutionResult, error) {
	e.once.Do(func() { close(e.started) })
	<-ctx.Done()
	return StageExecutionResult{}, ctx.Err()
}

type timeoutWorkerExecutor struct{}

func (timeoutWorkerExecutor) ExecuteStage(ctx context.Context, _ StageExecutionRequest) (StageExecutionResult, error) {
	<-ctx.Done()
	return StageExecutionResult{}, ctx.Err()
}

func (f workerExecutorFake) ExecuteStage(_ context.Context, request StageExecutionRequest) (StageExecutionResult, error) {
	if f.captured != nil {
		*f.captured = request
	}
	return f.result, f.err
}

func newWorkerFixture() (*workerStoreFake, StageExecutionResult) {
	deadline := time.Now().Add(time.Hour)
	run := domain.Run{Ref: "run-1", Status: domain.RunRunning, TemplateVersion: "v1", DeadlineAt: deadline, SystemAsOf: time.Now().UTC(), CorrelationID: "corr-1"}
	stage := domain.Stage{Ref: "stage-1", RunRef: "run-1", Code: "quant", Status: domain.StageRunning, Version: 3, AttemptNo: 1}
	attempt := domain.Attempt{Ref: "attempt-1", StageRef: stage.Ref, Number: 1, Status: domain.AttemptRunning, LeaseOwner: "worker-1", FencingToken: 7, StartedAt: time.Now().UTC()}
	providerResult := &stageoutput.ProviderResult{OutputType: "trend", SchemaVersion: "1.0.0", Payload: []byte(`{"trend":"up"}`), QualitySummary: []byte(`{"quality":"valid"}`), DiagnosticRefs: []string{}}
	policyRegistry, err := resourcepolicy.NewRegistry()
	if err != nil {
		panic(err)
	}
	policySnapshot, err := policyRegistry.Resolve(resourcepolicy.NewsSearchConfiguredProvidersRef, []string{"bocha", "tavily"})
	if err != nil {
		panic(err)
	}
	store := &workerStoreFake{
		attempt: attempt,
		snapshot: StageExecutionSnapshot{
			Run: run, Stage: stage, AuthenticatedCallerRef: "caller-1", Parameters: []byte(`{"symbol":"AAA"}`),
			OutputRegistryVersion: "1.0.0", ResourcePolicy: policySnapshot,
			RetryPolicy: template.RetryPolicy{
				Ref: "retry-v1", MaxAttempts: 3,
				RetryableReasonCodes: []string{"provider_unavailable"},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1000, MaxDelayMS: 5000},
			},
		},
	}
	return store, StageExecutionResult{AttemptStatus: domain.AttemptSucceeded, StageStatus: domain.StageSucceeded, ProviderResult: providerResult}
}

type workerClockFake struct {
	now time.Time
	err error
}

func (f workerClockFake) NowUTC(context.Context) (time.Time, error) {
	if f.err != nil {
		return time.Time{}, f.err
	}
	if !f.now.IsZero() {
		return f.now.UTC(), nil
	}
	return time.Now().UTC(), nil
}

func newWorker(t *testing.T, store *workerStoreFake, result StageExecutionResult) *Worker {
	return newWorkerWithExecutor(t, store, workerExecutorFake{result: result})
}

func newWorkerWithExecutor(t *testing.T, store *workerStoreFake, executor StageExecutor) *Worker {
	t.Helper()
	registry, err := stageoutput.NewRegistry("1.0.0", []stageoutput.Entry{{
		StageCode: "quant", OutputType: "trend", SchemaVersion: "1.0.0",
		PayloadSchemaRef: "schema://quant/trend/1.0.0", QualitySummarySchemaRef: "schema://quality/trend/1.0.0",
		PayloadValidator:        stageoutput.ValidatorFunc(func(json.RawMessage) error { return nil }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(json.RawMessage) error { return nil }),
	}})
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorkerWithStageOutputRegistry(store, executor, workerClockFake{}, WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2}, registry)
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func TestWorkerUsesDatabaseClockForRunDeadline(t *testing.T) {
	store, _ := newWorkerFixture()
	// 本机时间不参与判断；数据库时间已越过 Run Deadline 时必须拒绝执行。
	store.snapshot.Run.DeadlineAt = time.Now().UTC().Add(time.Minute)
	clock := workerClockFake{now: store.snapshot.Run.DeadlineAt.Add(time.Second)}
	worker, err := NewWorker(store, workerExecutorFake{result: StageExecutionResult{
		AttemptStatus: domain.AttemptSucceeded, StageStatus: domain.StageSucceeded,
	}}, clock, WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); !errors.Is(err, ErrWorkerDeadline) {
		t.Fatalf("expected database-clock deadline rejection, got %v", err)
	}
	if store.commits != 0 {
		t.Fatal("expired Run must not commit a Stage result")
	}
}

func TestWorkerFailsClosedWhenDatabaseClockUnavailable(t *testing.T) {
	store, _ := newWorkerFixture()
	clockErr := errors.New("database clock unavailable")
	worker, err := NewWorker(store, workerExecutorFake{}, workerClockFake{err: clockErr}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); !errors.Is(err, clockErr) {
		t.Fatalf("expected database clock error, got %v", err)
	}
	if store.commits != 0 {
		t.Fatal("must not execute or commit without authoritative database time")
	}
}

func TestWorkerRejectsResourcePolicySnapshotChangedAfterClaim(t *testing.T) {
	store, result := newWorkerFixture()
	changed := store.snapshot
	changed.ResourcePolicy.AllowedProviderCodes = []string{"brave", "tavily"}
	store.snapshots = []StageExecutionSnapshot{store.snapshot, changed}
	worker := newWorker(t, store, result)
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err == nil {
		t.Fatal("Worker must reject ResourcePolicy allowlist changes between pre-claim and execution snapshots")
	}
	if store.commits != 0 {
		t.Fatal("changed ResourcePolicy snapshot must not execute or commit")
	}
}

func TestWorkerPersistsProviderDiagnosticOutputForRetryWaitStage(t *testing.T) {
	store, _ := newWorkerFixture()
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptFailed, StageStatus: domain.StageRetryWait,
		ReasonCodes: []string{"provider_unavailable"},
		ProviderResult: &stageoutput.ProviderResult{
			OutputType: "trend", SchemaVersion: "1.0.0",
			Payload:        []byte(`{"trend":"partial_unavailable"}`),
			QualitySummary: []byte(`{"quality":"partial_unavailable"}`),
			DiagnosticRefs: []string{},
		},
	}
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.Stage.Status != domain.StageRetryWait ||
		store.commit.StageOutput == nil || store.commit.Stage.RetryAt == nil {
		t.Fatalf("retry_wait Stage must retain validated Provider diagnostic output: %+v", store.commit)
	}
}

// TestWorkerPersistsProviderOutputForDegradedStage 确保 not_evaluable 等降级结果也会连同完整 Output 一起持久化。
func TestWorkerPersistsProviderOutputForDegradedStage(t *testing.T) {
	store, _ := newWorkerFixture()
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptDegraded,
		StageStatus:   domain.StageDegraded,
		QualityStatus: "degraded",
		ReasonCodes:   []string{"quant_strategy_not_evaluable"},
		ProviderResult: &stageoutput.ProviderResult{
			OutputType:     "trend",
			SchemaVersion:  "1.0.0",
			Payload:        []byte(`{"trend":"not_evaluable"}`),
			QualitySummary: []byte(`{"quality":"degraded"}`),
			DiagnosticRefs: []string{},
		},
	}
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatalf("Execute() should persist a valid Degraded Stage Output: %v", err)
	}
	if !got.Committed || store.commit.AttemptStatus != domain.AttemptDegraded ||
		store.commit.Stage.Status != domain.StageDegraded || store.commit.StageOutput == nil {
		t.Fatalf("Degraded Attempt, Stage and Output must be committed together: %+v", store.commit)
	}
	if string(store.commit.StageOutput.Envelope.Payload) != string(result.ProviderResult.Payload) {
		t.Fatalf("persisted Degraded payload = %s, want %s",
			store.commit.StageOutput.Envelope.Payload, result.ProviderResult.Payload)
	}
}

func TestWorkerPersistsProviderDiagnosticOutputForFailedStage(t *testing.T) {
	store, _ := newWorkerFixture()
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptFailed, StageStatus: domain.StageFailed,
		ReasonCodes: []string{"news_all_providers_skipped"},
		ProviderResult: &stageoutput.ProviderResult{
			OutputType: "trend", SchemaVersion: "1.0.0",
			Payload:        []byte(`{"trend":"unavailable"}`),
			QualitySummary: []byte(`{"quality":"unavailable"}`),
			DiagnosticRefs: []string{},
		},
	}
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.Stage.Status != domain.StageFailed || store.commit.StageOutput == nil {
		t.Fatalf("failed Stage must retain validated Provider diagnostic output: %+v", store.commit)
	}
}

func TestWorkerPassesOwnedResourcePolicySnapshotToExecutor(t *testing.T) {
	store, result := newWorkerFixture()
	captured := &StageExecutionRequest{}
	worker := newWorker(t, store, result)
	worker.executor = workerExecutorFake{result: result, captured: captured}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(captured.ResourcePolicy, store.snapshot.ResourcePolicy) {
		t.Fatalf("executor ResourcePolicy snapshot = %+v, want %+v", captured.ResourcePolicy, store.snapshot.ResourcePolicy)
	}
	captured.ResourcePolicy.AllowedProviderCodes[0] = "mutated"
	if store.snapshot.ResourcePolicy.AllowedProviderCodes[0] == "mutated" {
		t.Fatal("StageExecutor must not share mutable Provider allowlist with WorkerStore snapshot")
	}
}

func TestWorkerPassesPerStageSubtreeVerbatimToExecutor(t *testing.T) {
	store, result := newWorkerFixture()
	store.snapshot.ParameterScope = template.ParameterScopePerStage
	store.snapshot.Stage.Code = "quant"
	store.snapshot.Parameters = []byte(`{"stages":{"quant":{"symbol":"AAA","limit":20},"other":{"z":1}}}`)
	captured := &StageExecutionRequest{}
	worker := newWorker(t, store, result)
	worker.executor = workerExecutorFake{result: result, captured: captured}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(captured.Parameters), `{"symbol":"AAA","limit":20}`; got != want {
		t.Fatalf("executor parameters = %s, want addressed subtree %s", got, want)
	}
}

func TestWorkerPassesTemplateScopeParametersVerbatim(t *testing.T) {
	store, result := newWorkerFixture()
	// Empty scope is the historical template scope: the whole document is delivered.
	store.snapshot.ParameterScope = ""
	store.snapshot.Parameters = []byte(`{"stages":{"quant":{"symbol":"AAA"}},"symbol":"BBB"}`)
	captured := &StageExecutionRequest{}
	worker := newWorker(t, store, result)
	worker.executor = workerExecutorFake{result: result, captured: captured}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(captured.Parameters), string(store.snapshot.Parameters); got != want {
		t.Fatalf("template scope parameters changed: got %s want %s", got, want)
	}
}

func TestWorkerFailsClosedWhenPerStageSubtreeMissing(t *testing.T) {
	store, result := newWorkerFixture()
	store.snapshot.ParameterScope = template.ParameterScopePerStage
	store.snapshot.Stage.Code = "quant"
	store.snapshot.Parameters = []byte(`{"stages":{"other":{"z":1}}}`)
	captured := &StageExecutionRequest{}
	worker := newWorker(t, store, result)
	worker.executor = workerExecutorFake{result: result, captured: captured}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err != nil {
		t.Fatalf("a missing subtree must be committed as a failed Stage, not a Worker error: %v", err)
	}
	if captured.Run.Ref != "" {
		t.Fatal("executor must not run when the per-Stage subtree is missing")
	}
	if store.commits != 1 || store.commit.AttemptStatus != domain.AttemptFailed {
		t.Fatalf("missing subtree must commit a failed Attempt: commits=%d status=%s", store.commits, store.commit.AttemptStatus)
	}
	codeFound := false
	for _, code := range store.commit.Stage.ReasonCodes {
		if code == ReasonCodeStageParametersMissing {
			codeFound = true
		}
	}
	if !codeFound {
		t.Fatalf("missing subtree reason code not committed: %v", store.commit.Stage.ReasonCodes)
	}
}

func TestWorkerExecuteClaimsExecutesAndCommits(t *testing.T) {
	store, result := newWorkerFixture()
	captured := &StageExecutionRequest{}
	executor := workerExecutorFake{result: result, captured: captured}
	registry, err := stageoutput.NewRegistry("1.0.0", []stageoutput.Entry{{
		StageCode: "quant", OutputType: "trend", SchemaVersion: "1.0.0",
		PayloadSchemaRef: "schema://quant/trend/1.0.0", QualitySummarySchemaRef: "schema://quality/trend/1.0.0",
		PayloadValidator:        stageoutput.ValidatorFunc(func(json.RawMessage) error { return nil }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(json.RawMessage) error { return nil }),
	}})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := NewWorkerWithStageOutputRegistry(store, executor, workerClockFake{}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2,
	}, registry)
	if err != nil {
		t.Fatal(err)
	}
	got, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commits != 1 {
		t.Fatalf("expected committed result: %+v commits=%d", got, store.commits)
	}
	if store.commit.Stage.Version != 4 || store.commit.Stage.Status != domain.StageSucceeded || store.commit.FencingToken != 7 {
		t.Fatalf("unexpected commit: %+v", store.commit)
	}
	if captured.AuthenticatedCallerRef != "caller-1" {
		t.Fatalf("StageExecutor caller_ref = %q, want trusted persisted caller_ref", captured.AuthenticatedCallerRef)
	}
}

func TestWorkerRejectsProviderOwnedOutputReferences(t *testing.T) {
	store, _ := newWorkerFixture()
	ref := "provider://forged"
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptSucceeded, StageStatus: domain.StageSucceeded,
		OutputRef: &ref, ProviderResult: &stageoutput.ProviderResult{
			OutputType: "trend", SchemaVersion: "1.0.0",
			Payload: []byte(`{"trend":"up"}`), QualitySummary: []byte(`{"quality":"valid"}`),
		},
	}
	if _, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err == nil {
		t.Fatal("Worker must reject Provider-owned result references")
	}
	if store.commits != 0 {
		t.Fatal("invalid Provider result must not commit")
	}
}

func TestWorkerFailsClosedWithoutOutputRegistry(t *testing.T) {
	store, result := newWorkerFixture()
	worker, err := NewWorker(store, workerExecutorFake{result: result}, workerClockFake{}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err == nil {
		t.Fatal("successful Provider output must not pass without an Output Registry")
	}
	if store.commits != 0 {
		t.Fatal("missing Registry must not commit a successful result")
	}
}

func TestWorkerRejectsMissingAuthenticatedCallerBeforeClaim(t *testing.T) {
	store, result := newWorkerFixture()
	store.snapshot.AuthenticatedCallerRef = ""
	worker := newWorker(t, store, result)
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err == nil {
		t.Fatal("Worker must reject a Run without authenticated caller identity")
	}
	if store.claims != 0 || store.commits != 0 {
		t.Fatalf("missing caller identity must fail before claim: claims=%d commits=%d", store.claims, store.commits)
	}
}
func TestWorkerDoesNotExecuteReplayedClaim(t *testing.T) {
	store, result := newWorkerFixture()
	store.claimReplay = true
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Replayed || store.commits != 0 {
		t.Fatalf("replay must not execute or commit: %+v", got)
	}
}
func TestWorkerRejectsInvalidSnapshot(t *testing.T) {
	store, result := newWorkerFixture()
	store.snapshot.Stage.AttemptNo = 9
	_, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err == nil {
		t.Fatal("expected inconsistent snapshot to fail")
	}
}
func TestWorkerDoesNotCommitExecutorError(t *testing.T) {
	store, _ := newWorkerFixture()
	w, err := NewWorker(store, workerExecutorFake{err: errors.New("provider unavailable")}, workerClockFake{}, WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err == nil || store.commits != 0 {
		t.Fatal("executor error must not be committed as success")
	}
}

func TestWorkerAppliesRetryPolicyInsteadOfProviderRetryAt(t *testing.T) {
	store, _ := newWorkerFixture()
	store.snapshot.RetryPolicy = template.RetryPolicy{
		Ref: "retry-v1", MaxAttempts: 3,
		RetryableReasonCodes: []string{"provider_unavailable"},
		Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1000, MaxDelayMS: 5000},
	}
	store.snapshot.Stage.AttemptNo = 1
	store.attempt.Number = 1
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageRetryWait,
		ReasonCodes:   []string{"provider_unavailable"},
	}
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.Stage.Status != domain.StageRetryWait || store.commit.Stage.RetryAt == nil {
		t.Fatalf("expected policy-controlled retry_wait commit: %+v", store.commit)
	}
}

func TestWorkerDisablesRetryForNonAllowlistedReason(t *testing.T) {
	store, _ := newWorkerFixture()
	store.snapshot.RetryPolicy = template.RetryPolicy{
		Ref: "retry-v1", MaxAttempts: 3,
		RetryableReasonCodes: []string{"provider_unavailable"},
		Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1000, MaxDelayMS: 5000},
	}
	result := StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageRetryWait,
		ReasonCodes:   []string{"schema_invalid"},
	}
	got, err := newWorker(t, store, result).Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.Stage.Status != domain.StageFailed || store.commit.Stage.RetryAt != nil {
		t.Fatalf("non-allowlisted result must become failed: %+v", store.commit)
	}
}

func TestWorkerExecutionUsesOnlyRunDeadline(t *testing.T) {
	store, result := newWorkerFixture()
	var captured StageExecutionRequest
	worker := newWorkerWithExecutor(t, store, delayedWorkerExecutor{delay: 20 * time.Millisecond, result: result, captured: &captured})
	got, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.AttemptStatus != domain.AttemptSucceeded {
		t.Fatalf("legacy Attempt timeout must not interrupt execution: %+v", store.commit)
	}
	if !captured.DeadlineAt.Equal(store.snapshot.Run.DeadlineAt) {
		t.Fatalf("DeadlineAt = %s, want Run DeadlineAt %s", captured.DeadlineAt, store.snapshot.Run.DeadlineAt)
	}
}

func TestWorkerCancellationStopsProviderAndConfirmsAttempt(t *testing.T) {
	store, _ := newWorkerFixture()
	store.cancelOK = true
	executor := &blockingWorkerExecutor{started: make(chan struct{})}
	worker, err := NewWorker(store, executor, workerClockFake{}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
		done <- err
	}()
	<-executor.started
	if n := worker.CancelRun("run-1"); n != 1 {
		t.Fatalf("expected one active attempt cancelled, got %d", n)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if store.cancelled != 1 || store.commits != 0 {
		t.Fatalf("expected cancellation confirmation only: cancelled=%d commits=%d", store.cancelled, store.commits)
	}
}

func TestWorkerHeartbeatObservesDurableCrossProcessCancellation(t *testing.T) {
	store, _ := newWorkerFixture()
	store.renewErr = ErrRunCancellationUnavailable
	store.cancelOK = true
	executor := &blockingWorkerExecutor{started: make(chan struct{})}
	worker, err := NewWorker(store, executor, workerClockFake{}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Second, HeartbeatInterval: time.Millisecond, MaxParallel: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, executeErr := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
		done <- executeErr
	}()
	<-executor.started
	select {
	case executeErr := <-done:
		if executeErr != nil {
			t.Fatalf("durable cancellation should be confirmed, got %v", executeErr)
		}
	case <-time.After(time.Second):
		t.Fatal("Worker did not observe durable Run cancellation through lease heartbeat")
	}
	if store.cancelled != 1 || store.commits != 0 {
		t.Fatalf("expected cancellation confirmation without result commit: cancelled=%d commits=%d", store.cancelled, store.commits)
	}
}

func TestWorkerCancellationConfirmationFailureDoesNotCommit(t *testing.T) {
	store, _ := newWorkerFixture()
	store.cancelErr = errors.New("fencing conflict")
	executor := &blockingWorkerExecutor{started: make(chan struct{})}
	worker, err := NewWorker(store, executor, workerClockFake{}, WorkerConfig{
		WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
		done <- err
	}()
	<-executor.started
	worker.CancelRun("run-1")
	if err := <-done; err == nil {
		t.Fatal("expected cancellation fencing failure")
	}
	if store.commits != 0 {
		t.Fatal("must not commit after cancellation")
	}
}

func TestWorkerCancellationRegistryRemembersSignalBeforeRegistration(t *testing.T) {
	registry := newWorkerCancellationRegistry()
	if count := registry.cancelRun("run-before-register"); count != 0 {
		t.Fatalf("unexpected active count: %d", count)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	unregister := registry.register("run-before-register", "attempt-1", cancel)
	defer unregister()
	if !errors.Is(context.Cause(ctx), ErrWorkerCancelled) {
		t.Fatal("late registration must inherit prior Run cancellation")
	}
}

func TestWorkerNormalizesProviderErrorAndAppliesRetryAllowlist(t *testing.T) {
	store, _ := newWorkerFixture()
	worker, err := NewWorkerWithFaultNormalizer(store,
		workerExecutorFake{err: errors.New("upstream unavailable")}, workerClockFake{},
		WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2},
		workerFaultNormalizerFake{fault: ExecutionFault{
			FaultRef: "fault://provider-1", ReasonCode: "provider_unavailable",
			Class: "unavailable", Code: "news.provider.unavailable",
			SafeMessage: "新闻服务暂时不可用", Dependency: "news.provider.tavily", Retryable: true,
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.AttemptStatus != domain.AttemptFailed ||
		store.commit.Stage.Status != domain.StageRetryWait || store.commit.FaultRef == nil ||
		*store.commit.FaultRef != "fault://provider-1" || store.commit.Stage.RetryAt == nil ||
		len(store.commit.Stage.DiagnosticRefs) != 1 ||
		!strings.Contains(store.commit.Stage.DiagnosticRefs[0], `"safe_message":"新闻服务暂时不可用"`) ||
		strings.Contains(store.commit.Stage.DiagnosticRefs[0], "upstream unavailable") {
		t.Fatalf("expected normalized, policy-approved retry: %+v", store.commit)
	}
}

func TestWorkerPreservesTimeoutSemanticsWhenNormalizingFault(t *testing.T) {
	store, _ := newWorkerFixture()
	store.snapshot.RetryPolicy.RetryableReasonCodes = []string{"provider_timeout"}
	worker, err := NewWorkerWithFaultNormalizer(store,
		workerExecutorFake{err: errors.New("upstream timeout")}, workerClockFake{},
		WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2},
		workerFaultNormalizerFake{fault: ExecutionFault{
			FaultRef: "fault://provider-timeout", ReasonCode: "provider_timeout",
			Class: "timeout", Code: "news.provider.timeout",
			SafeMessage: "新闻服务请求超时", Dependency: "news.provider.tavily", Retryable: true,
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || store.commit.AttemptStatus != domain.AttemptTimedOut ||
		store.commit.Stage.Status != domain.StageRetryWait || store.commit.Stage.RetryAt == nil {
		t.Fatalf("normalized timeout must preserve timed_out Attempt semantics and policy retry: %+v", store.commit)
	}
}

func TestWorkerFailsClosedForUnmappedOrIncompleteExecutionFault(t *testing.T) {
	store, _ := newWorkerFixture()
	worker, err := NewWorkerWithFaultNormalizer(store,
		workerExecutorFake{err: errors.New("unknown upstream error")}, workerClockFake{},
		WorkerConfig{WorkerID: "worker-1", LeaseDuration: time.Minute, HeartbeatInterval: time.Second, MaxParallel: 2},
		workerFaultNormalizerFake{fault: ExecutionFault{FaultRef: "fault://provider-2"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Execute(context.Background(), "run-1", "stage-1", "attempt-new"); err == nil {
		t.Fatal("incomplete fault evidence must fail closed")
	}
	if store.commits != 0 {
		t.Fatal("incomplete fault evidence must not commit")
	}
}
