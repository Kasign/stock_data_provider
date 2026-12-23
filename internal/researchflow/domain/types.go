package domain

import (
	"encoding/json"
	"time"
)

type RunStatus string
type StageStatus string
type AttemptStatus string
type Propagation string

// DependencyFailurePolicy 决定依赖 Stage 失败后，下游是否仍可继续执行。
type DependencyFailurePolicy string

const (
	RunCreated    RunStatus = "created"
	RunQueued     RunStatus = "queued"
	RunRunning    RunStatus = "running"
	RunCancelling RunStatus = "cancelling"
	RunSucceeded  RunStatus = "succeeded"
	RunPartial    RunStatus = "partial"
	RunFailed     RunStatus = "failed"
	RunCancelled  RunStatus = "cancelled"

	StagePending   StageStatus = "pending"
	StageReady     StageStatus = "ready"
	StageRunning   StageStatus = "running"
	StageRetryWait StageStatus = "retry_wait"
	StageSucceeded StageStatus = "succeeded"
	StageDegraded  StageStatus = "degraded"
	StageSkipped   StageStatus = "skipped"
	StageFailed    StageStatus = "failed"
	StageTimedOut  StageStatus = "timed_out"
	StageCancelled StageStatus = "cancelled"
	StageBlocked   StageStatus = "blocked"

	AttemptRunning   AttemptStatus = "running"
	AttemptSucceeded AttemptStatus = "succeeded"
	AttemptDegraded  AttemptStatus = "degraded"
	AttemptFailed    AttemptStatus = "failed"
	AttemptTimedOut  AttemptStatus = "timed_out"
	AttemptCancelled AttemptStatus = "cancelled"

	PropagateAccept   Propagation = "accept"
	PropagatePartial  Propagation = "partial"
	PropagateFail     Propagation = "fail"
	PropagateNoImpact Propagation = "no_impact"

	// DependencyFailureBlock 保持默认行为：依赖失败或输出不可用时阻断下游。
	DependencyFailureBlock DependencyFailurePolicy = "block"
	// DependencyFailureContinue 只等待依赖结束，不要求依赖成功或产出可用 Output。
	DependencyFailureContinue DependencyFailurePolicy = "continue"
)

type CreateRunCommand struct {
	SchemaVersion     string          `json:"schema_version"`
	IdempotencyKey    string          `json:"idempotency_key"`
	TemplateRef       string          `json:"template_ref"`
	TemplateVersion   string          `json:"template_version"`
	InputSnapshotRefs []string        `json:"input_snapshot_refs"`
	Parameters        json.RawMessage `json:"parameters"`
}

type Run struct {
	Ref                  string          `json:"run_ref"`
	SchemaVersion        string          `json:"schema_version"`
	Status               RunStatus       `json:"status"`
	Version              uint64          `json:"version"`
	SystemAsOf           time.Time       `json:"system_as_of"`
	DeadlineAt           time.Time       `json:"deadline_at"`
	TemplateRef          string          `json:"template_ref"`
	TemplateVersion      string          `json:"template_version"`
	TemplateFingerprint  string          `json:"template_fingerprint"`
	InputSnapshotRefs    []string        `json:"input_snapshot_refs"`
	ResultSummary        *ResultSummary  `json:"result_summary,omitempty"`
	ResultSummaryRef     *string         `json:"-"`
	ResultRef            *string         `json:"-"`
	ExcludedStages       []ExcludedStage `json:"-"`
	OriginatingRequestID *string         `json:"originating_request_id"`
	CorrelationID        string          `json:"correlation_id"`
	TerminationReason    string          `json:"termination_reason,omitempty"`
	CreatedAt            time.Time       `json:"created_at"`
	StartedAt            *time.Time      `json:"started_at,omitempty"`
	FinishedAt           *time.Time      `json:"finished_at,omitempty"`
}

type Stage struct {
	Ref          string      `json:"stage_ref"`
	RunRef       string      `json:"run_ref"`
	Code         string      `json:"stage_code"`
	Status       StageStatus `json:"status"`
	Version      uint64      `json:"version"`
	Required     bool        `json:"required"`
	Dependencies []string    `json:"dependency_stage_refs"`
	// DependencyFailurePolicy 来自 Run 创建时冻结的模板快照，由调度器加载时恢复。
	DependencyFailurePolicy DependencyFailurePolicy `json:"dependency_failure_policy,omitempty"`
	RetryPolicyRef          string                  `json:"retry_policy_ref"`
	AttemptNo               int                     `json:"attempt_no"`
	RetryAt                 *time.Time              `json:"retry_at,omitempty"`
	OutputRef               *string                 `json:"output_ref"`
	QualitySummaryRef       *string                 `json:"quality_summary_ref"`
	DiagnosticRefs          []string                `json:"diagnostic_refs"`
	QualityStatus           string                  `json:"quality_status,omitempty"`
	ReasonCodes             []string                `json:"reason_codes"`
	RiskDecision            string                  `json:"risk_decision,omitempty"`
	CreatedAt               time.Time               `json:"created_at"`
	StartedAt               *time.Time              `json:"started_at,omitempty"`
	FinishedAt              *time.Time              `json:"finished_at,omitempty"`
}

type Attempt struct {
	Ref            string        `json:"attempt_ref"`
	StageRef       string        `json:"stage_ref"`
	Number         int           `json:"attempt_no"`
	Status         AttemptStatus `json:"status"`
	LeaseOwner     string        `json:"lease_owner,omitempty"`
	LeaseExpiresAt *time.Time    `json:"lease_expires_at,omitempty"`
	FencingToken   uint64        `json:"fencing_token"`
	StartedAt      time.Time     `json:"started_at"`
	FinishedAt     *time.Time    `json:"finished_at,omitempty"`
	FaultRef       *string       `json:"fault_ref"`
	OutputRef      *string       `json:"output_ref"`
	ReasonCodes    []string      `json:"reason_codes"`
	DiagnosticRefs []string      `json:"diagnostic_refs"`
}

type ExcludedStage struct {
	StageCode   string `json:"stage_code"`
	RuleVersion string `json:"rule_version"`
	ReasonCode  string `json:"reason_code"`
}

type ResultSummary struct {
	StageOutcomes       map[string]StageStatus `json:"stage_outcomes"`
	ExcludedStages      []ExcludedStage        `json:"excluded_stages"`
	MissingStageCodes   []string               `json:"missing_stage_codes"`
	DegradedStageCodes  []string               `json:"degraded_stage_codes"`
	BlockedStageCodes   []string               `json:"blocked_stage_codes"`
	ReasonCodes         []string               `json:"reason_codes"`
	Coverage            float64                `json:"coverage"`       // Execution coverage across instantiated, applicable Stages; excluded Stages are outside the denominator.
	QualityStatus       string                 `json:"quality_status"` // Quality of available Stage outputs, independent from Run execution status; current producer values are valid/degraded.
	RiskGateDecisions   map[string]string      `json:"risk_gate_decisions"`
	ActionabilityStatus string                 `json:"actionability_status"` // Hard-risk evaluation result; it never replaces Run status or QualityStatus.
}

func (s StageStatus) Terminal() bool {
	switch s {
	case StageSucceeded, StageDegraded, StageSkipped, StageFailed, StageTimedOut, StageCancelled, StageBlocked:
		return true
	default:
		return false
	}
}
func (a AttemptStatus) Terminal() bool {
	return a == AttemptSucceeded || a == AttemptDegraded || a == AttemptFailed || a == AttemptTimedOut || a == AttemptCancelled
}
func (r RunStatus) Terminal() bool {
	return r == RunSucceeded || r == RunPartial || r == RunFailed || r == RunCancelled
}
