package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

var (
	ErrWorkerLeaseLost = errors.New("Researchflow worker lease lost")
	ErrWorkerDeadline  = errors.New("Researchflow run deadline exceeded")
	ErrWorkerCancelled = errors.New("Researchflow run cancelled")
)

// ReasonCodeStageParametersMissing marks a Stage whose per-Stage parameter
// subtree was absent from the persisted Run snapshot. It is deliberately not
// retryable: no retry can add a subtree that was never persisted.
const ReasonCodeStageParametersMissing = "stage_parameters_missing"

type StageExecutionSnapshot struct {
	Run                    domain.Run
	Stage                  domain.Stage
	AuthenticatedCallerRef string
	Parameters             []byte
	// ParameterScope is the immutable template parameter scope persisted at Run
	// creation. The empty value means template scope, which matches every Run
	// created before the field existed.
	ParameterScope        string
	InputSnapshotRefs     []string
	RetryPolicy           template.RetryPolicy
	OutputRegistryVersion string
	ResourcePolicy        resourcepolicy.Snapshot
}

type WorkerResultCommit struct {
	RunRef        string
	StageRef      string
	AttemptRef    string
	WorkerID      string
	FencingToken  uint64
	AttemptStatus domain.AttemptStatus
	Stage         domain.Stage
	FaultRef      *string
	OutputRef     *string
	StageOutput   *StageOutputCommit
}

// WorkerStore is the Application boundary. Its persistence adapter must map
// CommitWorkerResult to the atomic storage CommitAttemptResult transaction.
type ExecutionFault struct {
	FaultRef    string
	ReasonCode  string
	Class       string
	Code        string
	SafeMessage string
	Dependency  string
	Retryable   bool
}

// ExecutionFaultNormalizer maps provider/adapter errors to a persisted Fault
// reference and a stable reason code. Retryability remains controlled only by
// the immutable template RetryPolicy allowlist.
type ExecutionFaultNormalizer interface {
	NormalizeExecutionError(context.Context, error) (ExecutionFault, error)
}

type StageOutputCommit struct {
	Envelope                stageoutput.Envelope
	RegistryVersion         string
	RegistryFingerprint     string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
}

type StageOutputRegistry interface {
	Version() string
	Fingerprint() string
	Validate(stageoutput.Envelope, stageoutput.ValidationContext) error
	Entry(string, string, string) (stageoutput.Entry, bool)
}

type StageOutputRegistryResolver interface {
	Resolve(version string) (StageOutputRegistry, error)
}

type WorkerStore interface {
	ClaimAttempt(context.Context, string, string, string, string, time.Duration, int, int) (domain.Attempt, bool, error)
	LoadStageExecutionSnapshot(context.Context, string, string) (StageExecutionSnapshot, error)
	RenewAttemptLease(context.Context, string, string, string, string, uint64, time.Duration) (time.Time, error)
	CommitWorkerResult(context.Context, WorkerResultCommit) error
	ConfirmAttemptCancellation(context.Context, string, string, string, string, uint64, uint64) (bool, error)
}

type WorkerConfig struct {
	WorkerID          string
	LeaseDuration     time.Duration
	HeartbeatInterval time.Duration
	MaxParallel       int
}

type WorkerExecution struct {
	Attempt   domain.Attempt
	Replayed  bool
	Committed bool
}

type Worker struct {
	store                  WorkerStore
	executor               StageExecutor
	clock                  DatabaseClock
	config                 WorkerConfig
	now                    func() time.Time
	cancellations          *workerCancellationRegistry
	faultNormalizer        ExecutionFaultNormalizer
	outputRegistry         StageOutputRegistry
	outputRegistryResolver StageOutputRegistryResolver
}

func NewWorker(store WorkerStore, executor StageExecutor, clock DatabaseClock, config WorkerConfig) (*Worker, error) {
	if store == nil || executor == nil || clock == nil || strings.TrimSpace(config.WorkerID) == "" ||
		len(config.WorkerID) > 128 || config.LeaseDuration <= 0 ||
		config.HeartbeatInterval <= 0 || config.HeartbeatInterval >= config.LeaseDuration ||
		config.MaxParallel <= 0 {
		return nil, errors.New("Researchflow worker dependencies or configuration are invalid")
	}
	return &Worker{store: store, executor: executor, clock: clock, config: config, now: time.Now, cancellations: newWorkerCancellationRegistry()}, nil
}

// NewWorkerWithStageOutputRegistry enables fail-closed Provider output validation for one immutable Registry version.
func NewWorkerWithStageOutputRegistry(store WorkerStore, executor StageExecutor, clock DatabaseClock, config WorkerConfig, registry StageOutputRegistry) (*Worker, error) {
	resolver, err := NewStageOutputRegistrySet(registry)
	if err != nil {
		return nil, err
	}
	worker, err := NewWorkerWithStageOutputRegistryResolver(store, executor, clock, config, resolver)
	if err != nil {
		return nil, err
	}
	worker.outputRegistry = registry
	return worker, nil
}

// NewWorkerWithStageOutputRegistryResolver resolves the exact immutable Registry version persisted by each Run.
func NewWorkerWithStageOutputRegistryResolver(store WorkerStore, executor StageExecutor, clock DatabaseClock, config WorkerConfig, resolver StageOutputRegistryResolver) (*Worker, error) {
	if resolver == nil {
		return nil, errors.New("Researchflow Stage Output Registry resolver is required")
	}
	worker, err := NewWorker(store, executor, clock, config)
	if err != nil {
		return nil, err
	}
	worker.outputRegistryResolver = resolver
	return worker, nil
}

// NewWorkerWithStageOutputRegistryResolverAndFaultNormalizer enables both
// persisted Output validation and safe normalization of executor errors.
func NewWorkerWithStageOutputRegistryResolverAndFaultNormalizer(
	store WorkerStore,
	executor StageExecutor,
	clock DatabaseClock,
	config WorkerConfig,
	resolver StageOutputRegistryResolver,
	normalizer ExecutionFaultNormalizer,
) (*Worker, error) {
	if normalizer == nil {
		return nil, errors.New("Researchflow execution fault normalizer is required")
	}
	worker, err := NewWorkerWithStageOutputRegistryResolver(store, executor, clock, config, resolver)
	if err != nil {
		return nil, err
	}
	worker.faultNormalizer = normalizer
	return worker, nil
}

// NewWorkerWithFaultNormalizer enables controlled Provider error normalization.
// Without this port, Provider errors remain fail-closed and are not committed.
func NewWorkerWithFaultNormalizer(store WorkerStore, executor StageExecutor, clock DatabaseClock, config WorkerConfig, normalizer ExecutionFaultNormalizer) (*Worker, error) {
	if normalizer == nil {
		return nil, errors.New("Researchflow execution fault normalizer is required")
	}
	worker, err := NewWorker(store, executor, clock, config)
	if err != nil {
		return nil, err
	}
	worker.faultNormalizer = normalizer
	return worker, nil
}

// CancelRun signals all locally active Attempts for a durably-cancelling Run.
func (w *Worker) CancelRun(runRef string) int {
	if w == nil || w.cancellations == nil || strings.TrimSpace(runRef) == "" {
		return 0
	}
	return w.cancellations.cancelRun(runRef)
}

// Execute claims and runs one Stage. The store remains the concurrency,
// deadline, lease and fencing authority; this method only coordinates ports.
func (w *Worker) Execute(ctx context.Context, runRef, stageRef, attemptRef string) (WorkerExecution, error) {
	if strings.TrimSpace(runRef) == "" || strings.TrimSpace(stageRef) == "" || strings.TrimSpace(attemptRef) == "" {
		return WorkerExecution{}, errors.New("Researchflow worker references are required")
	}
	policySnapshot, err := w.store.LoadStageExecutionSnapshot(ctx, runRef, stageRef)
	if err != nil {
		return WorkerExecution{}, fmt.Errorf("load Researchflow retry policy snapshot: %w", err)
	}
	if policySnapshot.Run.Ref != runRef || policySnapshot.Stage.Ref != stageRef ||
		policySnapshot.Stage.RunRef != runRef || policySnapshot.RetryPolicy.MaxAttempts <= 0 ||
		validateWorkerResourcePolicySnapshot(policySnapshot.ResourcePolicy) != nil ||
		strings.TrimSpace(policySnapshot.AuthenticatedCallerRef) == "" {
		return WorkerExecution{}, errors.New("Researchflow retry policy snapshot is inconsistent")
	}
	attempt, replayed, err := w.store.ClaimAttempt(ctx, runRef, stageRef, attemptRef, w.config.WorkerID,
		w.config.LeaseDuration, policySnapshot.RetryPolicy.MaxAttempts, w.config.MaxParallel)
	if err != nil {
		return WorkerExecution{}, fmt.Errorf("claim Researchflow Stage: %w", err)
	}
	if replayed {
		return WorkerExecution{Attempt: attempt, Replayed: true}, nil
	}

	snapshot, err := w.store.LoadStageExecutionSnapshot(ctx, runRef, stageRef)
	if err != nil {
		return WorkerExecution{Attempt: attempt}, fmt.Errorf("load Researchflow execution snapshot: %w", err)
	}
	if snapshot.Run.Ref != runRef || snapshot.Stage.Ref != stageRef ||
		snapshot.Stage.RunRef != runRef || snapshot.Stage.Status != domain.StageRunning ||
		snapshot.Stage.AttemptNo != attempt.Number || snapshot.Run.Status != domain.RunRunning ||
		snapshot.Run.DeadlineAt.IsZero() ||
		snapshot.OutputRegistryVersion != policySnapshot.OutputRegistryVersion ||
		snapshot.AuthenticatedCallerRef != policySnapshot.AuthenticatedCallerRef ||
		strings.TrimSpace(snapshot.AuthenticatedCallerRef) == "" ||
		!reflect.DeepEqual(snapshot.RetryPolicy, policySnapshot.RetryPolicy) ||
		!reflect.DeepEqual(snapshot.ResourcePolicy, policySnapshot.ResourcePolicy) ||
		validateWorkerResourcePolicySnapshot(snapshot.ResourcePolicy) != nil {
		return WorkerExecution{Attempt: attempt}, errors.New("Researchflow execution snapshot is inconsistent with claimed Attempt")
	}
	// DeadlineAt 与 Attempt.StartedAt 均由数据库写入，必须使用同一数据库时钟
	// 计算剩余时长，不能用 Worker 主机时钟直接比较绝对时间。
	databaseNow, clockErr := w.clock.NowUTC(ctx)
	if clockErr != nil {
		return WorkerExecution{Attempt: attempt}, fmt.Errorf("read database UTC time before Stage execution: %w", clockErr)
	}
	runRemaining := snapshot.Run.DeadlineAt.Sub(databaseNow.UTC())
	if runRemaining <= 0 {
		return WorkerExecution{Attempt: attempt}, ErrWorkerDeadline
	}

	runCtx, cancelRun := context.WithTimeout(ctx, runRemaining)
	defer cancelRun()
	baseExecCtx, cancelExecutionCause := context.WithCancelCause(runCtx)
	defer cancelExecutionCause(nil)
	// Stage/Attempt 不设独立业务超时；所有执行统一受 Run 的绝对 Deadline 约束。
	execCtx := baseExecCtx
	unregisterCancellation := w.cancellations.register(runRef, attempt.Ref, cancelExecutionCause)
	defer unregisterCancellation()
	stopHeartbeat := make(chan struct{})
	heartbeatDone := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	go w.heartbeat(runCtx, cancelExecutionCause, snapshot, attempt, stopHeartbeat, heartbeatDone, heartbeatErr)

	stageParameters, parametersErr := template.StageParameters(snapshot.ParameterScope, snapshot.Parameters, snapshot.Stage.Code)
	var result StageExecutionResult
	var executeErr error
	if parametersErr != nil {
		// 参数无法切片说明持久化快照与模板契约不一致。绝不能传空参数交给执行器，
		// 否则会被解码成"字段缺失"，把配置错误伪装成业务参数错误。
		result = StageExecutionResult{
			AttemptStatus: domain.AttemptFailed,
			StageStatus:   domain.StageRetryWait,
			ReasonCodes:   []string{ReasonCodeStageParametersMissing},
		}
	} else {
		request := StageExecutionRequest{
			Run:                    snapshot.Run,
			Stage:                  snapshot.Stage,
			Attempt:                attempt,
			AuthenticatedCallerRef: snapshot.AuthenticatedCallerRef,
			Parameters:             stageParameters,
			InputSnapshotRefs:      append([]string(nil), snapshot.InputSnapshotRefs...),
			SystemAsOf:             snapshot.Run.SystemAsOf,
			DeadlineAt:             snapshot.Run.DeadlineAt,
			CorrelationID:          snapshot.Run.CorrelationID,
			ResourcePolicy:         cloneResourcePolicySnapshot(snapshot.ResourcePolicy),
		}
		result, executeErr = w.executor.ExecuteStage(execCtx, request)
	}
	close(stopHeartbeat)
	<-heartbeatDone
	select {
	case heartbeatFailure := <-heartbeatErr:
		if errors.Is(heartbeatFailure, ErrWorkerDeadline) {
			return WorkerExecution{Attempt: attempt}, ErrWorkerDeadline
		}
		if errors.Is(heartbeatFailure, ErrRunCancellationUnavailable) {
			cancelExecutionCause(ErrWorkerCancelled)
		} else {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("%w: %v", ErrWorkerLeaseLost, heartbeatFailure)
		}
	default:
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return WorkerExecution{Attempt: attempt}, ErrWorkerDeadline
	}
	// 即使本地执行上下文尚未超时，提交前仍用数据库时钟复核 Deadline。
	completedAt, clockErr := w.clock.NowUTC(ctx)
	if clockErr != nil {
		return WorkerExecution{Attempt: attempt}, fmt.Errorf("read database UTC time after Stage execution: %w", clockErr)
	}
	if !completedAt.UTC().Before(snapshot.Run.DeadlineAt.UTC()) {
		return WorkerExecution{Attempt: attempt}, ErrWorkerDeadline
	}
	if errors.Is(context.Cause(execCtx), ErrWorkerCancelled) {
		confirmed, confirmErr := w.store.ConfirmAttemptCancellation(ctx, runRef, stageRef, attempt.Ref, w.config.WorkerID, attempt.FencingToken, snapshot.Stage.Version)
		if confirmErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("confirm Researchflow Attempt cancellation: %w", confirmErr)
		}
		if !confirmed {
			return WorkerExecution{Attempt: attempt}, ErrWorkerLeaseLost
		}
		return WorkerExecution{Attempt: attempt}, nil
	}
	if executeErr != nil {
		if execCtx.Err() != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("Researchflow Stage execution context ended: %w", execCtx.Err())
		}
		if w.faultNormalizer == nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("execute Researchflow Stage: %w", executeErr)
		}
		fault, normalizeErr := w.faultNormalizer.NormalizeExecutionError(ctx, executeErr)
		if normalizeErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("normalize Researchflow execution fault: %w", normalizeErr)
		}
		if strings.TrimSpace(fault.FaultRef) == "" || strings.TrimSpace(fault.ReasonCode) == "" ||
			strings.TrimSpace(fault.Class) == "" || strings.TrimSpace(fault.Code) == "" ||
			strings.TrimSpace(fault.SafeMessage) == "" {
			return WorkerExecution{Attempt: attempt}, errors.New("Researchflow execution fault normalizer returned incomplete evidence")
		}
		faultRef := fault.FaultRef
		attemptStatus := domain.AttemptFailed
		if fault.Class == "timeout" {
			attemptStatus = domain.AttemptTimedOut
		}
		diagnostic, marshalErr := json.Marshal(struct {
			Kind          string `json:"kind"`
			FaultRef      string `json:"fault_ref"`
			ReasonCode    string `json:"reason_code"`
			Class         string `json:"class"`
			Code          string `json:"code"`
			SafeMessage   string `json:"safe_message"`
			Dependency    string `json:"dependency,omitempty"`
			RetryableHint bool   `json:"retryable_hint"`
		}{
			Kind: "execution_fault", FaultRef: fault.FaultRef, ReasonCode: fault.ReasonCode,
			Class: fault.Class, Code: fault.Code, SafeMessage: fault.SafeMessage,
			Dependency: fault.Dependency, RetryableHint: fault.Retryable,
		})
		if marshalErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("encode Researchflow execution fault diagnostic: %w", marshalErr)
		}
		result = StageExecutionResult{
			AttemptStatus:  attemptStatus,
			StageStatus:    domain.StageRetryWait,
			FaultRef:       &faultRef,
			ReasonCodes:    []string{fault.ReasonCode},
			DiagnosticRefs: []string{string(diagnostic)},
		}
	}
	if err := ValidateStageExecutionResult(result); err != nil {
		return WorkerExecution{Attempt: attempt}, err
	}
	var stageOutput *StageOutputCommit
	if result.StageStatus == domain.StageSucceeded || result.StageStatus == domain.StageDegraded ||
		((result.StageStatus == domain.StageFailed || result.StageStatus == domain.StageRetryWait) && result.ProviderResult != nil) {
		outputRegistry := w.outputRegistry
		if w.outputRegistryResolver != nil {
			outputRegistry, err = w.outputRegistryResolver.Resolve(snapshot.OutputRegistryVersion)
			if err != nil {
				return WorkerExecution{Attempt: attempt}, fmt.Errorf("resolve Researchflow Stage Output Registry %q: %w", snapshot.OutputRegistryVersion, err)
			}
		}
		if outputRegistry == nil || outputRegistry.Version() != snapshot.OutputRegistryVersion || strings.TrimSpace(outputRegistry.Fingerprint()) == "" {
			return WorkerExecution{Attempt: attempt}, errors.New("Researchflow Stage Output Registry is missing or differs from the persisted template")
		}
		providerResult := *result.ProviderResult
		identity := stageoutput.ExecutionIdentity{
			RunRef: snapshot.Run.Ref, StageRef: snapshot.Stage.Ref, AttemptRef: attempt.Ref,
			StageCode: snapshot.Stage.Code, TemplateVersion: snapshot.Run.TemplateVersion,
			RegistryVersion: snapshot.OutputRegistryVersion,
		}
		envelope, buildErr := stageoutput.BuildEnvelope(identity, providerResult, completedAt.UTC())
		if buildErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("build Researchflow Stage Provider Envelope: %w", buildErr)
		}
		validationContext := stageoutput.ValidationContext{Identity: identity}
		if validateErr := outputRegistry.Validate(envelope, validationContext); validateErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("validate Researchflow Stage Provider Envelope: %w", validateErr)
		}
		entry, ok := outputRegistry.Entry(envelope.StageCode, envelope.OutputType, envelope.SchemaVersion)
		if !ok {
			return WorkerExecution{Attempt: attempt}, errors.New("validated Researchflow Stage Output Registry entry disappeared")
		}
		result.DiagnosticRefs = append([]string(nil), envelope.DiagnosticRefs...)
		stageOutput = &StageOutputCommit{
			Envelope: envelope, RegistryVersion: outputRegistry.Version(),
			RegistryFingerprint: outputRegistry.Fingerprint(),
			PayloadSchemaRef:    entry.PayloadSchemaRef, QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
		}
	}
	if result.StageStatus == domain.StageRetryWait {
		retryNow, retryErr := w.clock.NowUTC(ctx)
		if retryErr != nil {
			return WorkerExecution{Attempt: attempt}, fmt.Errorf("read database UTC time for retry policy: %w", retryErr)
		}
		retryAt, retryAllowed, retryErr := CalculateRetryAt(snapshot.RetryPolicy, attempt.Number, result.ReasonCodes, retryNow, CryptoRetryJitter{})
		if retryErr != nil {
			return WorkerExecution{Attempt: attempt}, retryErr
		}
		if retryAllowed {
			result.RetryAt = &retryAt
		} else {
			if result.AttemptStatus == domain.AttemptTimedOut {
				result.StageStatus = domain.StageTimedOut
			} else {
				result.StageStatus = domain.StageFailed
			}
			result.RetryAt = nil
		}
	}

	stage := snapshot.Stage
	if stage.Version == ^uint64(0) {
		return WorkerExecution{Attempt: attempt}, errors.New("Researchflow Stage version exhausted")
	}
	stage.Version++
	stage.Status = result.StageStatus
	stage.RetryAt = cloneTime(result.RetryAt)
	stage.OutputRef = nil
	stage.QualitySummaryRef = nil
	stage.DiagnosticRefs = append([]string(nil), result.DiagnosticRefs...)
	stage.ReasonCodes = append([]string(nil), result.ReasonCodes...)
	stage.QualityStatus = result.QualityStatus
	stage.RiskDecision = result.RiskDecision
	stage.FinishedAt = nil
	commit := WorkerResultCommit{
		RunRef: runRef, StageRef: stageRef, AttemptRef: attempt.Ref,
		WorkerID: w.config.WorkerID, FencingToken: attempt.FencingToken,
		AttemptStatus: result.AttemptStatus, Stage: stage,
		FaultRef: cloneString(result.FaultRef), StageOutput: stageOutput,
	}
	if err := w.store.CommitWorkerResult(ctx, commit); err != nil {
		return WorkerExecution{Attempt: attempt}, fmt.Errorf("commit Researchflow Stage result: %w", err)
	}
	return WorkerExecution{Attempt: attempt, Committed: true}, nil
}

func (w *Worker) heartbeat(ctx context.Context, cancel context.CancelCauseFunc, snapshot StageExecutionSnapshot, attempt domain.Attempt,
	stop <-chan struct{}, done chan<- struct{}, failures chan<- error) {
	defer close(done)
	ticker := time.NewTicker(w.config.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				select {
				case failures <- ErrWorkerDeadline:
				default:
				}
			}
			return
		case <-ticker.C:
			if _, err := w.store.RenewAttemptLease(ctx, snapshot.Run.Ref, snapshot.Stage.Ref,
				attempt.Ref, w.config.WorkerID, attempt.FencingToken, w.config.LeaseDuration); err != nil {
				select {
				case failures <- err:
				default:
				}
				if errors.Is(err, ErrRunCancellationUnavailable) {
					cancel(ErrWorkerCancelled)
				} else {
					cancel(ErrWorkerLeaseLost)
				}
				return
			}
		}
	}
}

func validateWorkerResourcePolicySnapshot(snapshot resourcepolicy.Snapshot) error {
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		return err
	}
	return registry.ValidateSnapshot(snapshot)
}

func cloneResourcePolicySnapshot(snapshot resourcepolicy.Snapshot) resourcepolicy.Snapshot {
	snapshot.AllowedProviderCodes = append([]string(nil), snapshot.AllowedProviderCodes...)
	return snapshot
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
