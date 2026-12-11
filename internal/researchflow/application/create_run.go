package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/gowebpki/jcs"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

var (
	ErrUnauthenticated         = errors.New("authenticated caller is required")
	ErrTemplateVersionMismatch = errors.New("template registry returned a different version")
	// ErrReportProjectionUnavailable means the requested template declares a
	// complete report but this deployment assembled no RunResult projector.
	// The Run is refused at admission instead of failing after every Stage ran.
	ErrReportProjectionUnavailable = errors.New("complete report projection is not available in this deployment")
	ErrIdempotencyConflict         = domain.ErrIdempotencyConflict
	ErrInvalidCommand              = domain.ErrInvalidCommand
)

type RequestIdentity interface {
	AuthenticatedCallerRef(context.Context) (string, error)
	OriginatingRequestID(context.Context) *string
	CorrelationID(context.Context) string
}

type DatabaseClock interface {
	NowUTC(context.Context) (time.Time, error)
}

type IDGenerator interface {
	NewRef(context.Context, string) (string, error)
}

type TemplateRegistry interface {
	Get(context.Context, string, string) (template.WorkflowTemplate, error)
}

type ResourcePolicyResolver interface {
	Resolve(context.Context, string) (resourcepolicy.Snapshot, error)
}

type IdempotencyScope struct {
	CallerRef string
	Operation string
	Key       string
}

type CreateRunResult struct {
	Run           RunSnapshot
	Stages        []StageSnapshot
	ResultSummary *ResultSummarySnapshot
	Replayed      bool
}

type CreateRunRecord struct {
	Scope            IdempotencyScope
	Fingerprint      string
	Run              domain.Run
	Stages           []domain.Stage
	ResolvedTemplate template.ResolvedTemplate
	Parameters       json.RawMessage
}

// RunSnapshotStage carries one executable Stage's already-resolved parameter subtree
// to a module-owned Run snapshot preparer. Researchflow does not interpret its fields.
type RunSnapshotStage struct {
	StageCode  string
	Parameters json.RawMessage
}

// RunSnapshotPreparation is the immutable Run context available before persistence.
type RunSnapshotPreparation struct {
	RunRef               string
	SystemAsOf           time.Time
	AllowedProviderCodes []string
	Stages               []RunSnapshotStage
}

// RunSnapshotPreparer lets an assembled module pre-create reusable PIT snapshots
// before the Run becomes visible to the scheduler.
type RunSnapshotPreparer interface {
	PrepareRunSnapshots(context.Context, RunSnapshotPreparation) error
}

// RunRepository must enforce the idempotency unique key and persist the complete
// Run, Stage set, resolved-template snapshot, parameters and idempotency record
// in one transaction. It must recheck deadline_at against database UTC time at commit.
// A concurrent duplicate with the same fingerprint returns the original result
// with Replayed=true; a different fingerprint returns ErrIdempotencyConflict.
// Terminal finalization must allocate result_summary_ref and persist the ResultSummary
// resource and terminal Run atomically; terminal Run DTOs without that ref are invalid.
type RunRepository interface {
	FindIdempotentRun(context.Context, IdempotencyScope) (CreateRunResult, string, bool, error)
	CreateRunAtomic(context.Context, CreateRunRecord) (CreateRunResult, error)
}

type runDeadlineContextKey struct{}

// WithRunDeadline 标记创建请求应持久化到 Run 的统一绝对 Deadline。
// 普通调用级 context timeout 不应意外缩短 Run 的业务总预算。
func WithRunDeadline(ctx context.Context, deadline time.Time) context.Context {
	return context.WithValue(ctx, runDeadlineContextKey{}, deadline)
}

func runDeadlineFromContext(ctx context.Context) (time.Time, bool) {
	deadline, ok := ctx.Value(runDeadlineContextKey{}).(time.Time)
	return deadline, ok && !deadline.IsZero()
}

type CreateRunService struct {
	identity         RequestIdentity
	clock            DatabaseClock
	runDeadline      time.Duration
	ids              IDGenerator
	templates        TemplateRegistry
	schemas          template.ParameterSchemaValidator
	applicability    template.ApplicabilityEvaluator
	gates            template.HardRiskGateRegistry
	resourcePolicies ResourcePolicyResolver
	runs             RunRepository
	snapshotPreparer RunSnapshotPreparer
	completeReports  bool
}

// EnableCompleteReportProjection declares that this deployment assembles the
// RunResult projector. Only then may a Run be created from a template that
// declares output_kind=complete_report.
func (s *CreateRunService) EnableCompleteReportProjection() {
	if s != nil {
		s.completeReports = true
	}
}

func NewCreateRunService(
	identity RequestIdentity,
	clock DatabaseClock,
	runDeadline time.Duration,
	ids IDGenerator,
	templates TemplateRegistry,
	schemas template.ParameterSchemaValidator,
	applicability template.ApplicabilityEvaluator,
	gates template.HardRiskGateRegistry,
	resourcePolicies ResourcePolicyResolver,
	runs RunRepository,
	snapshotPreparers ...RunSnapshotPreparer,
) (*CreateRunService, error) {
	if identity == nil || clock == nil || runDeadline <= 0 || ids == nil || templates == nil || schemas == nil ||
		applicability == nil || resourcePolicies == nil || runs == nil || len(snapshotPreparers) > 1 {
		return nil, errors.New("create run service dependencies are incomplete")
	}
	var snapshotPreparer RunSnapshotPreparer
	if len(snapshotPreparers) == 1 {
		snapshotPreparer = snapshotPreparers[0]
	}
	return &CreateRunService{
		identity: identity, clock: clock, runDeadline: runDeadline, ids: ids, templates: templates,
		schemas: schemas, applicability: applicability, gates: gates,
		resourcePolicies: resourcePolicies, runs: runs, snapshotPreparer: snapshotPreparer,
	}, nil
}

func (s *CreateRunService) createRunDomain(ctx context.Context, command domain.CreateRunCommand) (CreateRunResult, error) {
	callerRef, err := s.identity.AuthenticatedCallerRef(ctx)
	if err != nil || strings.TrimSpace(callerRef) == "" {
		return CreateRunResult{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	originatingRequestID := cloneString(s.identity.OriginatingRequestID(ctx))
	correlationID := strings.TrimSpace(s.identity.CorrelationID(ctx))
	if err := domain.ValidateCreateRunCommand(command, true); err != nil {
		return CreateRunResult{}, err
	}
	fingerprint, err := domain.RequestFingerprint(callerRef, command)
	if err != nil {
		return CreateRunResult{}, err
	}
	scope := IdempotencyScope{CallerRef: callerRef, Operation: "CreateRun", Key: command.IdempotencyKey}
	existing, existingFingerprint, found, err := s.runs.FindIdempotentRun(ctx, scope)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("lookup create run idempotency: %w", err)
	}
	if found {
		if err := domain.ValidateIdempotentReplay(existingFingerprint, fingerprint); err != nil {
			return CreateRunResult{}, err
		}
		existing.Replayed = true
		return existing, nil
	}
	if correlationID == "" {
		correlationID, err = s.ids.NewRef(ctx, "correlation")
		if err != nil {
			return CreateRunResult{}, fmt.Errorf("generate correlation id: %w", err)
		}
	}

	tmpl, err := s.templates.Get(ctx, command.TemplateRef, command.TemplateVersion)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("load workflow template %q version %q: %w", command.TemplateRef, command.TemplateVersion, err)
	}
	if tmpl.Ref != command.TemplateRef || tmpl.Version != command.TemplateVersion {
		return CreateRunResult{}, ErrTemplateVersionMismatch
	}
	if tmpl.ResolvedOutputKind() == template.OutputKindCompleteReport && !s.completeReports {
		return CreateRunResult{}, fmt.Errorf("%w: %w: template %q version %q", domain.ErrInvalidCommand,
			ErrReportProjectionUnavailable, command.TemplateRef, command.TemplateVersion)
	}
	if err := domain.ValidateCreateRunCommand(command, tmpl.AllowEmptyInputs); err != nil {
		return CreateRunResult{}, err
	}

	resolved, err := template.Resolve(ctx, tmpl, command.Parameters, s.schemas, s.applicability, s.gates)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("resolve workflow template: %w", err)
	}
	if err := validatePerStageParameterBinding(tmpl, resolved, command.Parameters); err != nil {
		return CreateRunResult{}, err
	}
	resourceSnapshot, err := s.resourcePolicies.Resolve(ctx, resolved.ResourcePolicyRef)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("resolve Researchflow resource policy: %w", err)
	}
	resolved, err = template.BindResourcePolicySnapshot(resolved, resourceSnapshot)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("bind Researchflow resource policy snapshot: %w", err)
	}
	runRef, err := s.ids.NewRef(ctx, "run")
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("generate run ref: %w", err)
	}

	stageRefs := make(map[string]string, len(resolved.Stages))
	for _, stage := range resolved.Stages {
		ref, err := s.ids.NewRef(ctx, "stage")
		if err != nil {
			return CreateRunResult{}, fmt.Errorf("generate stage ref: %w", err)
		}
		stageRefs[stage.Definition.Code] = ref
	}
	command.InputSnapshotRefs = append([]string(nil), command.InputSnapshotRefs...)
	sort.Strings(command.InputSnapshotRefs)
	canonicalParameters, err := jcs.Transform(command.Parameters)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("%w: canonicalize parameters for snapshot: %v", domain.ErrInvalidCommand, err)
	}
	now, err := s.clock.NowUTC(ctx)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("read database UTC clock: %w", err)
	}
	now = now.UTC()
	deadlineBudget := s.runDeadline
	// HTTP 创建请求从进入 Handler 起就开始消耗同一份预算。
	// CreateRun 在输入准备完成后调用，因此必须扣除准备阶段已耗时长。
	if requestDeadline, ok := runDeadlineFromContext(ctx); ok {
		remaining := time.Until(requestDeadline)
		if remaining <= 0 {
			return CreateRunResult{}, context.DeadlineExceeded
		}
		if remaining < deadlineBudget {
			deadlineBudget = remaining
		}
	}
	deadlineAt := now.Add(deadlineBudget)
	if !deadlineAt.After(now) || deadlineAt.Year() > 9999 {
		return CreateRunResult{}, fmt.Errorf("%w: configured Run Deadline is outside the supported database time range", domain.ErrInvalidCommand)
	}
	stages := make([]domain.Stage, 0, len(resolved.Stages))
	for _, resolvedStage := range resolved.Stages {
		definition := resolvedStage.Definition
		dependencies := make([]string, 0, len(resolvedStage.Dependencies))
		for _, code := range resolvedStage.Dependencies {
			ref, ok := stageRefs[code]
			if !ok {
				return CreateRunResult{}, fmt.Errorf("resolved dependency %q has no stage reference", code)
			}
			dependencies = append(dependencies, ref)
		}
		initialStatus := resolvedStage.InitialStatus
		if initialStatus == "" {
			initialStatus = domain.StagePending
		}
		reasonCodes := append([]string(nil), resolvedStage.ReasonCodes...)
		if reasonCodes == nil {
			reasonCodes = []string{}
		}
		stages = append(stages, domain.Stage{
			Ref: stageRefs[definition.Code], RunRef: runRef, Code: definition.Code,
			Status: initialStatus, Version: 1, Required: definition.Required,
			Dependencies: dependencies, RetryPolicyRef: definition.Retry.Ref,
			AttemptNo: 0, ReasonCodes: reasonCodes, CreatedAt: now,
		})
	}
	run := domain.Run{
		Ref: runRef, SchemaVersion: command.SchemaVersion, Status: domain.RunCreated, Version: 1,
		SystemAsOf: now, DeadlineAt: deadlineAt,
		TemplateRef: resolved.Ref, TemplateVersion: resolved.Version, TemplateFingerprint: resolved.Fingerprint,
		ExcludedStages:       cloneExcludedStages(resolved.Excluded),
		InputSnapshotRefs:    append([]string{}, command.InputSnapshotRefs...),
		OriginatingRequestID: originatingRequestID, CorrelationID: correlationID,
		CreatedAt: now,
	}
	record := CreateRunRecord{
		Scope: scope, Fingerprint: fingerprint, Run: run, Stages: stages,
		ResolvedTemplate: resolved, Parameters: append(json.RawMessage(nil), canonicalParameters...),
	}
	if s.snapshotPreparer != nil {
		preparationStages := make([]RunSnapshotStage, 0, len(resolved.Stages))
		for _, resolvedStage := range resolved.Stages {
			if resolvedStage.InitialStatus != domain.StagePending {
				continue
			}
			stageParameters, parameterErr := template.StageParameters(
				resolved.ParameterScope, canonicalParameters, resolvedStage.Definition.Code,
			)
			if parameterErr != nil {
				return CreateRunResult{}, fmt.Errorf("resolve snapshot preparation parameters for Stage %q: %w",
					resolvedStage.Definition.Code, parameterErr)
			}
			preparationStages = append(preparationStages, RunSnapshotStage{
				StageCode:  resolvedStage.Definition.Code,
				Parameters: append(json.RawMessage(nil), stageParameters...),
			})
		}
		if len(preparationStages) > 0 {
			preparationErr := s.snapshotPreparer.PrepareRunSnapshots(ctx, RunSnapshotPreparation{
				RunRef: run.Ref, SystemAsOf: run.SystemAsOf,
				AllowedProviderCodes: append([]string(nil), resolved.ResourcePolicy.AllowedProviderCodes...),
				Stages:               preparationStages,
			})
			if preparationErr != nil {
				if contextErr := ctx.Err(); contextErr != nil {
					return CreateRunResult{}, contextErr
				}
				slog.Warn("Researchflow Run PIT snapshot preparation failed; continuing Stage execution",
					"run_ref", run.Ref, "system_as_of", run.SystemAsOf, "error", preparationErr)
			}
		}
	}
	result, err := s.runs.CreateRunAtomic(ctx, record)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("persist create run atomically: %w", err)
	}
	return result, nil
}

// validatePerStageParameterBinding enforces the per-Stage envelope contract
// before anything is persisted.
//
// The template's parameter Schema owns value constraints. This check owns the
// binding between Stage codes and subtrees, which no Schema can express:
//   - the key set must not name a Stage the template does not declare, so a
//     typo cannot silently leave a Stage without parameters;
//   - every Stage that will actually execute must be addressed. Stages that the
//     applicability rules exclude are not executable, so their subtree is
//     optional and a caller that always sends every declared Stage is still
//     accepted.
//
// Rejecting here is fail-fast: the alternative is discovering the miss at
// execution time, after the Run row exists.
func validatePerStageParameterBinding(tmpl template.WorkflowTemplate, resolved template.ResolvedTemplate, parameters json.RawMessage) error {
	if tmpl.ParameterScope != template.ParameterScopePerStage {
		return nil
	}
	split, err := template.SplitPerStageParameters(parameters)
	if err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidCommand, err)
	}
	declared := make(map[string]struct{}, len(tmpl.Stages))
	for _, stage := range tmpl.Stages {
		declared[stage.Code] = struct{}{}
	}
	unknown := make([]string, 0, len(split))
	for code := range split {
		if _, ok := declared[code]; !ok {
			unknown = append(unknown, code)
		}
	}
	missing := make([]string, 0, len(resolved.Stages))
	for _, stage := range resolved.Stages {
		if stage.InitialStatus != domain.StagePending {
			continue
		}
		if _, ok := split[stage.Definition.Code]; !ok {
			missing = append(missing, stage.Definition.Code)
		}
	}
	sort.Strings(unknown)
	sort.Strings(missing)
	if len(unknown) > 0 {
		return fmt.Errorf("%w: per-Stage parameters address stages the template does not declare: %s",
			domain.ErrInvalidCommand, strings.Join(unknown, ","))
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: per-Stage parameters are missing executable stages: %s",
			domain.ErrInvalidCommand, strings.Join(missing, ","))
	}
	return nil
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneExcludedStages(values []domain.ExcludedStage) []domain.ExcludedStage {
	if values == nil {
		return []domain.ExcludedStage{}
	}
	return append([]domain.ExcludedStage(nil), values...)
}
