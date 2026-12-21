package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

type CreateRunInputPreparer interface {
	PrepareCreateRunParameters(context.Context, string, string, json.RawMessage) (json.RawMessage, error)
}

// IdempotentCreateRunInputPreparer 可选扩展：将 CreateRun 请求幂等键传给输入准备器。
type IdempotentCreateRunInputPreparer interface {
	PrepareCreateRunParametersWithIdempotency(context.Context, string, string, string, json.RawMessage) (json.RawMessage, error)
}

type CreateRunService struct {
	inputPreparer    CreateRunInputPreparer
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
	completeReports  bool
}

// EnableCompleteReportProjection declares that this deployment assembles the
// RunResult projector. Only then may a Run be created from a template that
// declares output_kind=complete_report.
func (s *CreateRunService) SetInputPreparer(preparer CreateRunInputPreparer) {
	if s != nil {
		s.inputPreparer = preparer
	}
}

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
) (*CreateRunService, error) {
	if identity == nil || clock == nil || runDeadline <= 0 || ids == nil || templates == nil || schemas == nil ||
		applicability == nil || resourcePolicies == nil || runs == nil {
		return nil, errors.New("create run service dependencies are incomplete")
	}
	return &CreateRunService{
		identity: identity, clock: clock, runDeadline: runDeadline, ids: ids, templates: templates,
		schemas: schemas, applicability: applicability, gates: gates,
		resourcePolicies: resourcePolicies, runs: runs,
	}, nil
}

// createRunDomain 是“创建一次研究任务”的入口。
// 它只负责把请求整理成可持久化的 Run 和 Stage，不在这里计算指标或抓取新闻。
// 真正的业务执行会由后续 Scheduler 找到可执行的 Stage，再交给 Worker。
//
// 这段流程的顺序很重要：先确认请求身份和是否重复提交，再准备输入、解析模板、
// 冻结研究时间和参数，最后把 Run 与全部 Stage 一次性写入数据库。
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
	// 把“是谁提交的”和“提交了什么”计算成一个指纹。
	// 后面如果用户用相同幂等键重复提交，就能判断是不是同一份请求，避免重复创建 Run。
	fingerprint, err := domain.RequestFingerprint(callerRef, command)
	if err != nil {
		return CreateRunResult{}, err
	}
	scope := IdempotencyScope{CallerRef: callerRef, Operation: "CreateRun", Key: command.IdempotencyKey}
	// 先查数据库里有没有相同幂等键的 Run。
	// 幂等（Idempotency）可以理解为：网络超时后用户点了第二次提交，系统仍只创建一次任务。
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
	// 只有确认不是重复请求，才准备外部输入，例如补齐本次分析需要的行情参数。
	// 如果是重放请求，直接返回第一次创建的 Run，不能重新取一遍数据覆盖原来的输入快照。
	// Prepare optional external inputs only after idempotency replay has been ruled out.
	// The original request fingerprint remains the idempotency identity; prepared
	// parameters are frozen into this Run and are never re-fetched on replay.
	if s.inputPreparer != nil {
		var prepared json.RawMessage
		var prepareErr error
		inputParameters := append(json.RawMessage(nil), command.Parameters...)
		if idempotentPreparer, ok := s.inputPreparer.(IdempotentCreateRunInputPreparer); ok {
			prepared, prepareErr = idempotentPreparer.PrepareCreateRunParametersWithIdempotency(
				ctx, command.IdempotencyKey, command.TemplateRef, command.TemplateVersion, inputParameters,
			)
		} else {
			prepared, prepareErr = s.inputPreparer.PrepareCreateRunParameters(
				ctx, command.TemplateRef, command.TemplateVersion, inputParameters,
			)
		}
		if prepareErr != nil {
			return CreateRunResult{}, fmt.Errorf("prepare CreateRun inputs: %w", prepareErr)
		}
		command.Parameters = append(json.RawMessage(nil), prepared...)
	}
	if correlationID == "" {
		correlationID, err = s.ids.NewRef(ctx, "correlation")
		if err != nil {
			return CreateRunResult{}, fmt.Errorf("generate correlation id: %w", err)
		}
	}

	// 根据模板编号和版本读取分析流程定义。模板决定本次研究有哪些步骤、步骤之间有什么依赖。
	// 后面会把解析后的模板版本和指纹保存进 Run，保证历史 Run 不会被后来升级的模板改变。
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

	// Resolve 会做两件事：检查参数是否符合模板 Schema，并判断每个 Stage 在本次请求中是否适用。
	// “不适用”会记录为 Excluded；“适用但数据暂时缺失”则应由执行阶段明确降级或阻断，
	// 不能把这两种情况混为一谈。
	resolved, err := template.Resolve(ctx, tmpl, command.Parameters, s.schemas, s.applicability, s.gates)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("resolve workflow template: %w", err)
	}
	if err := validatePerStageParameterBinding(tmpl, resolved, command.Parameters); err != nil {
		return CreateRunResult{}, err
	}
	// 读取本次工作流要使用的资源策略，并把解析结果冻结到模板快照。
	// 例如允许使用哪些 Provider。Run 创建后，执行过程使用这份快照，不跟随运行中配置变化。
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
	// 将 JSON 参数转换成确定性的标准格式：相同内容会得到相同字节顺序。
	// 这样保存的参数快照和指纹不会因为 JSON 字段排列顺序不同而产生差异。
	canonicalParameters, err := jcs.Transform(command.Parameters)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("%w: canonicalize parameters for snapshot: %v", domain.ErrInvalidCommand, err)
	}
	// 使用数据库 UTC 时钟作为 Run 创建时刻，避免 Server 主机和数据库时间不一致。
	// 注意：创建时刻不是历史研究的截止时间，下面会单独计算 SystemAsOf。
	now, err := s.clock.NowUTC(ctx)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("read database UTC clock: %w", err)
	}
	now = now.UTC()
	// SystemAsOf 表示“这次研究站在什么时候，只允许使用截至该时刻已经公开的信息”。
	// 普通实时研究默认使用当前数据库时间；历史研究则从请求参数读取指定的历史截止时间。
	// 采集时间可以晚于 SystemAsOf，但来源业务时间必须证明信息在截止时点前已可用。
	systemAsOf := now
	if historicalAsOf, applies, resolveErr := resolveHistoricalResearchSystemAsOf(command.TemplateRef, command.Parameters); resolveErr != nil {
		return CreateRunResult{}, fmt.Errorf("%w: resolve historical system_as_of: %v", domain.ErrInvalidCommand, resolveErr)
	} else if applies {
		if historicalAsOf.After(now) {
			return CreateRunResult{}, fmt.Errorf("%w: historical system_as_of is later than Run creation time", domain.ErrInvalidCommand)
		}
		systemAsOf = historicalAsOf
	}
	// Deadline 是整次 Run 的执行时间预算，与 SystemAsOf 完全不同。
	// SystemAsOf 限制能看哪些历史信息；Deadline 限制任务最晚什么时候必须结束。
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
	// 给每个解析后需要保存的 Stage 分配独立记录。
	// 模板里依赖关系写的是 Stage Code，这里把它转换成数据库中的 Stage Ref，
	// 后续调度器就能根据这些引用判断“上一步是否已经完成”。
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
		SystemAsOf: systemAsOf, DeadlineAt: deadlineAt,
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
	// 最后一次性保存 Run、Stage 列表、模板快照、参数快照和幂等记录。
	// 必须原子提交：不能出现 Run 已经创建成功，但它下面的 Stage 没有保存成功的半成品。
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
