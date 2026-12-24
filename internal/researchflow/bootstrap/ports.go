package bootstrap

import (
	"context"
	"time"
)

// RequestIdentity is the trusted caller-context contract consumed by Owner use cases.
type RequestIdentity interface {
	AuthenticatedCallerRef(context.Context) (string, error)
	OriginatingRequestID(context.Context) *string
	CorrelationID(context.Context) string
}

// DatabaseClock is the database-authoritative UTC clock contract.
type DatabaseClock interface {
	NowUTC(context.Context) (time.Time, error)
}

// IDGenerator creates opaque Researchflow resource references.
type IDGenerator interface {
	NewRef(context.Context, string) (string, error)
}

// RunReader exposes only the stable Application read result required by Root adapters.
type RunReader interface {
	GetRun(context.Context, string) (CreateRunResult, error)
}

// RunStageSnapshot is the minimal persisted Run/Stage identity needed by trusted
// cross-module result/evidence association readers. It intentionally excludes
// CreateRunResult fields unrelated to Stage association.
type RunStageSnapshot struct {
	RunRef            string
	StageRef          string
	StageCode         string
	Status            string
	OutputRef         *string
	QualitySummaryRef *string
}

// RunStageSet is the Researchflow-owned read projection for Stage association.
type RunStageSet struct {
	RunRef    string
	RunStatus string
	// SystemAsOf 是 Run 创建时冻结的研究信息截止时点，不能由消费者重新取当前时间。
	SystemAsOf time.Time
	Stages     []RunStageSnapshot
}

// RunStageReader exposes only the Run/Stage fields required by association consumers.
type RunStageReader interface {
	GetRunStages(context.Context, string) (RunStageSet, error)
}
