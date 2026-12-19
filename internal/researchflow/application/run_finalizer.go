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

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
	"example.com/stock-analysis-flow/internal/researchflow/state"
)

// ErrRunResultNotAvailable means a complete-report template has no sufficient
// authoritative inputs for a report. Finalization must still persist ResultSummary.
var ErrRunResultNotAvailable = errors.New("complete report is not available")

type RunFinalizationSnapshotStore interface {
	LoadRunFinalizationSnapshot(context.Context, string) (DeadlineFinalizationSnapshot, error)
	FinalizeRunResult(context.Context, RunFinalizationRecord) (bool, error)
}

type RunFinalizationRecord struct {
	RunRef               string
	ExpectedVersion      uint64
	ResultSummaryRef     string
	SummarySchemaVersion string
	OutboxRef            string
	TerminalStatus       domain.RunStatus
	TerminationReason    string
	Summary              domain.ResultSummary
	ResultRef            string
	ResultSchemaVersion  string
	ResultPayload        json.RawMessage
}

// RunResultProjectionRequest carries only immutable Run identity to the
// projector. The projector must obtain protected source content through its
// Owner Facades; it never receives caller-controlled Run identity.
type RunResultProjectionRequest struct {
	RunRef             string
	SystemAsOf         time.Time
	DeadlineAt         time.Time
	TemplateRef        string
	TemplateVersion    string
	StageOutcomes      map[string]string
	ExcludedStageCodes []string
}

// RunResultProjection is an already validated, persistable complete report.
// An empty projection means no report is available; it must never become an
// empty-shell RunResult.
type RunResultProjection struct {
	ResultRef     string
	SchemaVersion string
	Payload       json.RawMessage
}

// RunResultProjector is the sole producer of a complete report projection.
type RunResultProjector interface {
	ProjectRunResult(context.Context, RunResultProjectionRequest) (*RunResultProjection, error)
}

// TemplateOutputKindReader resolves the declared OutputKind of the exact
// template version a Run was created from. Templates are immutable per version,
// so the answer is stable for the lifetime of the Run.
type TemplateOutputKindReader interface {
	OutputKind(context.Context, string, string) (string, error)
}

type RunFinalizerConfig struct {
	SummarySchemaVersion string
}

type RunFinalizationResult struct {
	Run       domain.Run
	Finalized bool
}

// RunFinalizer aggregates a completed Stage set and delegates the atomic
// ResultSummary + Outbox + Run transaction to Storage.
type RunFinalizer struct {
	store       RunFinalizationSnapshotStore
	clock       DatabaseClock
	ids         IDGenerator
	projector   RunResultProjector
	outputKinds TemplateOutputKindReader
	config      RunFinalizerConfig
}

func NewRunFinalizer(store RunFinalizationSnapshotStore, clock DatabaseClock, ids IDGenerator, projector RunResultProjector, outputKinds TemplateOutputKindReader, config RunFinalizerConfig) (*RunFinalizer, error) {
	if store == nil || clock == nil || ids == nil || outputKinds == nil || strings.TrimSpace(config.SummarySchemaVersion) == "" {
		return nil, errors.New("Researchflow run finalizer dependencies or configuration are invalid")
	}
	return &RunFinalizer{store: store, clock: clock, ids: ids, projector: projector, outputKinds: outputKinds, config: config}, nil
}

// Finalize 在所有 Stage 到达可汇总状态后，计算 Run 的最终状态并保存结果。
// 它先生成 ResultSummary（说明哪些步骤成功、降级、阻断），再根据模板声明决定是否还要生成完整报告。
// 即使完整报告不可用，也应保留 ResultSummary，让用户仍能看到实际执行到了哪一步。
func (f *RunFinalizer) Finalize(ctx context.Context, runRef string) (RunFinalizationResult, error) {
	if f == nil || f.store == nil || f.clock == nil || f.ids == nil {
		return RunFinalizationResult{}, errors.New("Researchflow run finalizer is not configured")
	}
	if strings.TrimSpace(runRef) == "" {
		return RunFinalizationResult{}, errors.New("Researchflow Run reference is required")
	}
	snapshot, err := f.store.LoadRunFinalizationSnapshot(ctx, runRef)
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("load Researchflow Run finalization snapshot: %w", err)
	}
	if snapshot.Run.Ref != runRef || snapshot.Run.Version == 0 ||
		snapshot.Run.Status != domain.RunRunning || snapshot.Run.TerminationReason != "" {
		return RunFinalizationResult{}, errors.New("Researchflow Run is not eligible for normal finalization")
	}
	now, err := f.clock.NowUTC(ctx)
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("read database UTC time for Run finalization: %w", err)
	}
	// AggregateRun 根据每个 Stage/Attempt 的真实状态，计算整次 Run 是 succeeded、partial 还是 failed。
	// 这里会应用模板冻结的依赖传播和必要 Risk Gate 规则；不能因为某个指标分数高就覆盖 Risk 结论。
	run, err := state.AggregateRun(snapshot.Run, snapshot.Stages, snapshot.Attempts,
		snapshot.PropagationPolicies, snapshot.HardRiskStageCodes, snapshot.RequiresHardRiskGate, now.UTC())
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("aggregate Researchflow Run: %w", err)
	}
	if run.ResultSummary == nil || !run.Status.Terminal() {
		return RunFinalizationResult{}, errors.New("Researchflow aggregation did not produce a terminal ResultSummary")
	}
	summaryRef, err := f.ids.NewRef(ctx, "result_summary")
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("generate Researchflow ResultSummary reference: %w", err)
	}
	outboxRef, err := f.ids.NewRef(ctx, "outbox")
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("generate Researchflow Outbox reference: %w", err)
	}
	record := RunFinalizationRecord{
		RunRef: runRef, ExpectedVersion: snapshot.Run.Version,
		ResultSummaryRef: summaryRef, SummarySchemaVersion: f.config.SummarySchemaVersion,
		OutboxRef: outboxRef, TerminalStatus: run.Status, Summary: *run.ResultSummary,
	}
	// 只有正常完成且模板明确声明“需要完整报告”的 Run，才进入报告投影。
	// summary_only 模板只保存摘要，不应该因为 Server 恰好装配了 LLM 就额外生成完整报告。
	if reportBearingTerminal(run.Status, run.TerminationReason) {
		// Only a template that explicitly declares a complete report may produce
		// one. A summary-only template must never emit a RunResult, even when a
		// projector happens to be assembled.
		outputKind, err := f.outputKinds.OutputKind(ctx, snapshot.Run.TemplateRef, snapshot.Run.TemplateVersion)
		if err != nil {
			return RunFinalizationResult{}, fmt.Errorf("read workflow template output kind: %w", err)
		}
		switch outputKind {
		case "", "summary_only":
		case "complete_report":
			if f.projector == nil {
				return RunFinalizationResult{}, errors.New("workflow template declares a complete report but no RunResult projector is configured")
			}
			// Stage 可以在 Deadline 前完成、随后等待汇总持久化；但报告投影本身不能越过 Run Deadline。
			// 截止后不再启动 LLM/报告投影，保留 ResultSummary 并明确降为 partial。
			if !snapshot.Run.DeadlineAt.IsZero() && !now.Before(snapshot.Run.DeadlineAt) {
				slog.Warn("Researchflow complete report projection skipped after Run deadline",
					"run_ref", runRef,
					"reason_code", "complete_report_deadline_exceeded",
					"deadline_at", snapshot.Run.DeadlineAt,
					"finalization_at", now,
				)
				run = markCompleteReportDeadlineExceeded(run)
				record.TerminalStatus = run.Status
				record.Summary = *run.ResultSummary
				break
			}
			projectionCtx := ctx
			var cancelProjection context.CancelFunc
			if !snapshot.Run.DeadlineAt.IsZero() {
				projectionCtx, cancelProjection = context.WithDeadline(ctx, snapshot.Run.DeadlineAt)
				defer cancelProjection()
			}
			// 把冻结的 Run 身份、研究截止时间、模板版本和各 Stage 终态交给报告投影器。
			// 投影器只能读取属于这个 Run 的权威数据；它不能自行改研究截止时间或借用其他 Run 的结果。
			// 在真正开始组装报告前再读取一次数据库时间。
			// 这既用于确认没有越过 Run Deadline，也用于记录 Context 的真实组装时刻；
			// 不能把历史研究截止时间 SystemAsOf 写成当前的组装时间。
			projectionStartedAt, clockErr := f.clock.NowUTC(ctx)
			if clockErr != nil {
				return RunFinalizationResult{}, fmt.Errorf("read database UTC time before Researchflow RunResult projection: %w", clockErr)
			}
			if projectionStartedAt.IsZero() || projectionStartedAt.Location() != time.UTC {
				return RunFinalizationResult{}, errors.New("Researchflow report projection clock must return a non-zero UTC timestamp")
			}
			if !snapshot.Run.DeadlineAt.IsZero() && !projectionStartedAt.Before(snapshot.Run.DeadlineAt) {
				slog.Warn("Researchflow complete report projection skipped after Run deadline",
					"run_ref", runRef,
					"reason_code", "complete_report_deadline_exceeded",
					"deadline_at", snapshot.Run.DeadlineAt,
					"projection_started_at", projectionStartedAt,
				)
				run = markCompleteReportDeadlineExceeded(run)
				record.TerminalStatus = run.Status
				record.Summary = *run.ResultSummary
				break
			}
			projection, err := f.projector.ProjectRunResult(projectionCtx, RunResultProjectionRequest{
				RunRef:             runRef,
				SystemAsOf:         snapshot.Run.SystemAsOf,
				AssembledAt:        projectionStartedAt.UTC(),
				DeadlineAt:         snapshot.Run.DeadlineAt,
				TemplateRef:        snapshot.Run.TemplateRef,
				TemplateVersion:    snapshot.Run.TemplateVersion,
				StageOutcomes:      stageOutcomeStrings(run.ResultSummary.StageOutcomes),
				ExcludedStageCodes: excludedStageCodes(run.ResultSummary.ExcludedStages),
			})
			// 投影器可能不响应取消信号；返回后再次读取数据库时间，禁止迟到结果进入完整报告。
			if !snapshot.Run.DeadlineAt.IsZero() {
				completedAt, clockErr := f.clock.NowUTC(ctx)
				if clockErr != nil {
					return RunFinalizationResult{}, fmt.Errorf("verify Researchflow RunResult projection completion time: %w", clockErr)
				}
				if !completedAt.Before(snapshot.Run.DeadlineAt) {
					slog.Warn("Researchflow complete report projection completed after Run deadline",
						"run_ref", runRef,
						"reason_code", "complete_report_deadline_exceeded",
						"deadline_at", snapshot.Run.DeadlineAt,
						"projection_completed_at", completedAt,
					)
					run = markCompleteReportDeadlineExceeded(run)
					record.TerminalStatus = run.Status
					record.Summary = *run.ResultSummary
					break
				}
			}
			if errors.Is(err, ErrRunResultNotAvailable) {
				// 完整报告不可用时，保留 Stage 结果并将 Run 降为 partial。
				// 同时记录投影器的具体原因，避免对外只有 complete_report_unavailable 而无法定位根因。
				slog.Warn("Researchflow complete report is unavailable",
					"run_ref", runRef,
					"reason_code", "complete_report_unavailable",
					"error", err,
				)
				run = markCompleteReportUnavailable(run)
				record.TerminalStatus = run.Status
				record.Summary = *run.ResultSummary
				break
			}
			if err != nil {
				return RunFinalizationResult{}, fmt.Errorf("project Researchflow RunResult: %w", err)
			}
			if err := validateRunResultProjection(projection, runRef, snapshot.Run.SystemAsOf); err != nil {
				return RunFinalizationResult{}, err
			}
			resultRef, err := f.ids.NewRef(ctx, "run_result")
			if err != nil {
				return RunFinalizationResult{}, fmt.Errorf("generate Researchflow RunResult reference: %w", err)
			}
			record.ResultRef = resultRef
			record.ResultSchemaVersion = projection.SchemaVersion
			record.ResultPayload = append(json.RawMessage(nil), projection.Payload...)
		default:
			return RunFinalizationResult{}, fmt.Errorf("workflow template declares unsupported output kind %q", outputKind)
		}
	}
	// 最后由 Storage 原子保存 ResultSummary、可用的完整报告、Outbox 和 Run 终态。
	// 如果并发情况下 Run 已被其他流程更新，Storage 会用 ExpectedVersion 拒绝过期写入。
	finalized, err := f.store.FinalizeRunResult(ctx, record)
	if err != nil {
		return RunFinalizationResult{}, fmt.Errorf("persist Researchflow Run finalization: %w", err)
	}
	if finalized {
		run.ResultSummaryRef = &summaryRef
		if record.ResultRef != "" {
			value := record.ResultRef
			run.ResultRef = &value
		}
	}
	return RunFinalizationResult{Run: run, Finalized: finalized}, nil
}

func markCompleteReportUnavailable(run domain.Run) domain.Run {
	if run.ResultSummary == nil {
		return run
	}
	if run.Status == domain.RunSucceeded {
		run.Status = domain.RunPartial
	}
	summary := *run.ResultSummary
	summary.QualityStatus = "degraded"
	if summary.ActionabilityStatus == "actionable" {
		summary.ActionabilityStatus = "blocked"
	}
	found := false
	for _, reason := range summary.ReasonCodes {
		if reason == "complete_report_unavailable" {
			found = true
			break
		}
	}
	if !found {
		summary.ReasonCodes = append(append([]string(nil), summary.ReasonCodes...), "complete_report_unavailable")
		sort.Strings(summary.ReasonCodes)
	}
	run.ResultSummary = &summary
	return run
}

// markCompleteReportDeadlineExceeded 保留已完成 Stage 的摘要，但不把超时后的投影结果当作完整报告。
func markCompleteReportDeadlineExceeded(run domain.Run) domain.Run {
	run = markCompleteReportUnavailable(run)
	if run.ResultSummary == nil {
		return run
	}
	summary := *run.ResultSummary
	for _, reason := range summary.ReasonCodes {
		if reason == "complete_report_deadline_exceeded" {
			return run
		}
	}
	summary.ReasonCodes = append(append([]string(nil), summary.ReasonCodes...), "complete_report_deadline_exceeded")
	sort.Strings(summary.ReasonCodes)
	run.ResultSummary = &summary
	return run
}

func stageOutcomeStrings(values map[string]domain.StageStatus) map[string]string {
	out := make(map[string]string, len(values))
	for code, status := range values {
		out[code] = string(status)
	}
	return out
}

func excludedStageCodes(values []domain.ExcludedStage) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, value.StageCode)
	}
	return out
}

func reportBearingTerminal(status domain.RunStatus, terminationReason string) bool {
	return terminationReason == "" &&
		(status == domain.RunSucceeded || status == domain.RunPartial || status == domain.RunFailed)
}

func validateRunResultProjection(projection *RunResultProjection, trustedRunRef string, expectedSystemAsOf time.Time) error {
	if projection == nil {
		return errors.New("Researchflow RunResult projector returned no projection")
	}
	if strings.TrimSpace(projection.ResultRef) == "" || projection.ResultRef != strings.TrimSpace(projection.ResultRef) ||
		projection.SchemaVersion != resultvalidation.RunResultPayloadSchemaVersion ||
		len(projection.Payload) == 0 || !json.Valid(projection.Payload) ||
		expectedSystemAsOf.IsZero() || expectedSystemAsOf.Location() != time.UTC {
		return errors.New("Researchflow RunResult projection is incomplete or invalid")
	}
	var identity struct {
		SchemaVersion string `json:"schema_version"`
		RunRef        string `json:"run_ref"`
		SystemAsOf    string `json:"system_as_of"`
	}
	if err := json.Unmarshal(projection.Payload, &identity); err != nil ||
		identity.SchemaVersion != projection.SchemaVersion || identity.RunRef != trustedRunRef ||
		identity.SystemAsOf != expectedSystemAsOf.UTC().Format(time.RFC3339Nano) {
		return errors.New("Researchflow RunResult payload is not bound to the finalizing Run and its SystemAsOf")
	}
	return nil
}
