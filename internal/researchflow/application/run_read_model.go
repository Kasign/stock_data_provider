package application

import "time"

// RunReadModel 是 Application 对外用例使用的稳定 Run 聚合读取模型。
// 字段不引用 Domain 类型；状态采用字符串，避免 Domain 枚举泄漏到跨层契约。
type RunReadModel struct {
	Run           RunSnapshot
	Stages        []StageSnapshot
	ResultSummary *ResultSummarySnapshot
}

type RunSnapshot struct {
	SchemaVersion        string
	RunRef               string
	Status               string
	Version              uint64
	SystemAsOf           time.Time
	DeadlineAt           time.Time
	TemplateRef          string
	TemplateVersion      string
	TemplateFingerprint  string
	InputSnapshotRefs    []string
	ResultSummaryRef     *string
	ResultRef            *string
	OriginatingRequestID *string
	CorrelationID        string
	TerminationReason    *string
	CreatedAt            time.Time
	StartedAt            *time.Time
	FinishedAt           *time.Time
}

type StageSnapshot struct {
	SchemaVersion       string
	StageRef            string
	RunRef              string
	StageCode           string
	AttemptNo           int
	Status              string
	Version             uint64
	Required            bool
	DependencyStageRefs []string
	RetryPolicyRef      string
	RetryAt             *time.Time
	OutputRef           *string
	QualitySummaryRef   *string
	DiagnosticRefs      []string
	ReasonCodes         []string
	CreatedAt           time.Time
	StartedAt           *time.Time
	FinishedAt          *time.Time
}

type ResultSummarySnapshot struct {
	StageOutcomes       map[string]string
	ExcludedStages      []ExcludedStageSnapshot
	MissingStageCodes   []string
	DegradedStageCodes  []string
	BlockedStageCodes   []string
	ReasonCodes         []string
	Coverage            float64
	QualityStatus       string
	RiskGateDecisions   map[string]string
	ActionabilityStatus string
}

type ExcludedStageSnapshot struct {
	StageCode   string
	RuleVersion string
	ReasonCode  string
}

const (
	RunStatusCreated    = "created"
	RunStatusQueued     = "queued"
	RunStatusRunning    = "running"
	RunStatusCancelling = "cancelling"
	RunStatusSucceeded  = "succeeded"
	RunStatusPartial    = "partial"
	RunStatusFailed     = "failed"
	RunStatusCancelled  = "cancelled"

	StageStatusPending   = "pending"
	StageStatusReady     = "ready"
	StageStatusRunning   = "running"
	StageStatusRetryWait = "retry_wait"
	StageStatusSucceeded = "succeeded"
	StageStatusDegraded  = "degraded"
	StageStatusSkipped   = "skipped"
	StageStatusFailed    = "failed"
	StageStatusTimedOut  = "timed_out"
	StageStatusCancelled = "cancelled"
	StageStatusBlocked   = "blocked"
)

func runStatusTerminal(status string) bool {
	switch status {
	case RunStatusSucceeded, RunStatusPartial, RunStatusFailed, RunStatusCancelled:
		return true
	default:
		return false
	}
}
