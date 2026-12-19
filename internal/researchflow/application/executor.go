package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

// StageExecutionRequest is the immutable execution envelope assembled by the
// Researchflow Worker. Provider implementations must treat its references,
// timestamps and snapshots as authoritative and must not mutate them.
	// StageExecutionRequest 是 Worker 交给业务模块的“执行说明书”。
	// Run、Stage、Attempt 分别代表整次研究、其中一个步骤、这个步骤的一次实际尝试。
	// 业务模块应使用这里提供的时间和输入引用，不要自行改用当前时间或其他 Run 的数据。
type StageExecutionRequest struct {
	Run                    domain.Run
	Stage                  domain.Stage
	Attempt                domain.Attempt
	AuthenticatedCallerRef string
	Parameters             json.RawMessage
	InputSnapshotRefs      []string
	SystemAsOf             time.Time
	DeadlineAt             time.Time
	CorrelationID          string
	ResourcePolicy         resourcepolicy.Snapshot
}

// StageExecutionResult is a provider outcome before it is committed by the
// Worker. Providers return domain payloads only; Researchflow owns references
// and persists the validated Envelope.
	// StageExecutionResult 是业务模块执行后的回执，还不是最终数据库记录。
	// 模块只返回业务结果和状态；OutputRef 等持久化身份由 Researchflow Worker 统一生成。
type StageExecutionResult struct {
	AttemptStatus     domain.AttemptStatus
	StageStatus       domain.StageStatus
	ProviderResult    *stageoutput.ProviderResult
	OutputRef         *string // Deprecated: provider-owned references are rejected.
	QualitySummaryRef *string // Deprecated: provider-owned references are rejected.
	DiagnosticRefs    []string
	ReasonCodes       []string
	QualityStatus     string
	RiskDecision      string
	FaultRef          *string
	RetryAt           *time.Time
}

// StageExecutor is the module-owned execution port. Concrete Data/News/Quant/
// Research/LLM adapters are injected by the Server composition root.
	// StageExecutor 是 Researchflow 调用业务模块的统一接口。
	// News、Quant 等模块各自实现这个接口，Server 负责把实现传进来；Researchflow 不需要
	// 知道某个指标具体怎么算，只需要知道如何按 Stage Code 找到对应执行器。
type StageExecutor interface {
	ExecuteStage(context.Context, StageExecutionRequest) (StageExecutionResult, error)
}

// StageExecutorRegistration binds a module-owned Stage Code to its public executor Port.
type StageExecutorRegistration struct {
	StageCode string
	Executor  StageExecutor
}

var ErrInvalidStageExecutionResult = errors.New("invalid Researchflow stage execution result")

// ValidateStageExecutionResult rejects outcomes that cannot be committed by
// CommitAttemptResult. Retry policy and reason-code allowlisting are evaluated
// by the Application state transition before persistence.
	// 这里检查执行回执是否自洽，而不是检查指标数值是否正确。
	// 例如 succeeded 必须对应成功的 Attempt 且有业务输出；blocked 必须有原因码且不能带结果。
	// 如果状态和内容对不上，就拒绝保存，避免后续报告把错误状态当成真实结论。
func ValidateStageExecutionResult(result StageExecutionResult) error {
	switch result.StageStatus {
	case domain.StageSucceeded:
		if result.AttemptStatus != domain.AttemptSucceeded || result.ProviderResult == nil || result.OutputRef != nil || result.QualitySummaryRef != nil || result.RetryAt != nil {
			return fmt.Errorf("%w: succeeded requires a succeeded Attempt, output_ref and no retry_at", ErrInvalidStageExecutionResult)
		}
	case domain.StageDegraded:
		if result.AttemptStatus != domain.AttemptDegraded || result.ProviderResult == nil || result.OutputRef != nil || result.QualitySummaryRef != nil || result.RetryAt != nil {
			return fmt.Errorf("%w: degraded requires a degraded Attempt, output_ref and no retry_at", ErrInvalidStageExecutionResult)
		}
		// retry_wait 表示本次尝试失败了，但策略允许稍后再试。
		// 下一次重试时间由 Researchflow 根据冻结的 RetryPolicy 计算，不由 Provider 自己指定。
	case domain.StageRetryWait:
		if (result.AttemptStatus != domain.AttemptFailed && result.AttemptStatus != domain.AttemptTimedOut) ||
			result.RetryAt != nil || result.OutputRef != nil {
			return fmt.Errorf("%w: retry_wait requires a failed/timed_out Attempt, no provider retry_at and no output_ref", ErrInvalidStageExecutionResult)
		}
	case domain.StageFailed:
		if (result.AttemptStatus != domain.AttemptFailed && result.AttemptStatus != domain.AttemptTimedOut) ||
			result.RetryAt != nil {
			return fmt.Errorf("%w: failed requires a failed/timed_out Attempt and no retry_at", ErrInvalidStageExecutionResult)
		}
	case domain.StageTimedOut:
		if result.AttemptStatus != domain.AttemptTimedOut || result.RetryAt != nil {
			return fmt.Errorf("%w: timed_out requires a timed_out Attempt and no retry_at", ErrInvalidStageExecutionResult)
		}
	case domain.StageBlocked:
		// 输入不可用是"无法评估"，不是"执行出错"：Attempt 确实执行并失败，
		// 但 Stage 没有产出结果。blocked 必须携带原因码，否则无法定位缺口。
		if result.AttemptStatus != domain.AttemptFailed || result.ProviderResult != nil ||
			result.RetryAt != nil || len(result.ReasonCodes) == 0 {
			return fmt.Errorf("%w: blocked requires a failed Attempt, at least one reason code, no provider result and no retry_at", ErrInvalidStageExecutionResult)
		}
	case domain.StageCancelled:
		if result.AttemptStatus != domain.AttemptCancelled || result.RetryAt != nil {
			return fmt.Errorf("%w: cancelled requires a cancelled Attempt and no retry_at", ErrInvalidStageExecutionResult)
		}
	default:
		return fmt.Errorf("%w: unsupported Stage status %q", ErrInvalidStageExecutionResult, result.StageStatus)
	}
	if result.OutputRef != nil {
		return fmt.Errorf("%w: Provider cannot supply output_ref", ErrInvalidStageExecutionResult)
	}
	if result.QualitySummaryRef != nil {
		return fmt.Errorf("%w: Provider cannot supply quality_summary_ref", ErrInvalidStageExecutionResult)
	}
	if result.OutputRef != nil && strings.TrimSpace(*result.OutputRef) == "" {
		return fmt.Errorf("%w: output_ref must be null or non-empty", ErrInvalidStageExecutionResult)
	}

	if result.FaultRef != nil && strings.TrimSpace(*result.FaultRef) == "" {
		return fmt.Errorf("%w: fault_ref must be null or non-empty", ErrInvalidStageExecutionResult)
	}
	if result.StageStatus == domain.StageSucceeded || result.StageStatus == domain.StageDegraded {
		if result.FaultRef != nil {
			return fmt.Errorf("%w: successful outcome cannot carry fault_ref", ErrInvalidStageExecutionResult)
		}
	}
	for _, ref := range result.DiagnosticRefs {
		if strings.TrimSpace(ref) == "" {
			return fmt.Errorf("%w: diagnostic_refs must contain only non-empty references", ErrInvalidStageExecutionResult)
		}
	}
	for _, code := range result.ReasonCodes {
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("%w: reason_codes must contain only non-empty codes", ErrInvalidStageExecutionResult)
		}
	}
	return nil
}

func nonEmptyRef(ref *string) bool {
	return ref != nil && strings.TrimSpace(*ref) != ""
}
