// Package bootstrap 的公开 API 层：只保留稳定 Application DTO 与错误哨兵别名。
// 跨模块使用的基础 Port 和资源 DTO 由 Bootstrap 自己定义，避免公开 Application 实现层接口。
package bootstrap

import (
	"context"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// 跨模块消费的稳定 Application DTO 别名。
type (
	CreateRunCommand       = application.CreateRunCommand
	CreateRunResult        = application.CreateRunResult
	CancelRunResult        = application.CancelRunResult
	RunReadModel           = application.RunReadModel
	RunSnapshot            = application.RunSnapshot
	StageSnapshot          = application.StageSnapshot
	ResultSummarySnapshot  = application.ResultSummarySnapshot
	AttemptSnapshot        = application.AttemptSnapshot
	RunSnapshotStage       = application.RunSnapshotStage
	RunSnapshotPreparation = application.RunSnapshotPreparation
	RunSnapshotPreparer    = application.RunSnapshotPreparer
)

// Run/Stage status values are part of the stable Bootstrap read contract.
const (
	RunStatusCreated    = application.RunStatusCreated
	RunStatusQueued     = application.RunStatusQueued
	RunStatusRunning    = application.RunStatusRunning
	RunStatusCancelling = application.RunStatusCancelling
	RunStatusSucceeded  = application.RunStatusSucceeded
	RunStatusPartial    = application.RunStatusPartial
	RunStatusFailed     = application.RunStatusFailed
	RunStatusCancelled  = application.RunStatusCancelled

	StageStatusPending   = application.StageStatusPending
	StageStatusReady     = application.StageStatusReady
	StageStatusRunning   = application.StageStatusRunning
	StageStatusRetryWait = application.StageStatusRetryWait
	StageStatusSucceeded = application.StageStatusSucceeded
	StageStatusDegraded  = application.StageStatusDegraded
	StageStatusSkipped   = application.StageStatusSkipped
	StageStatusFailed    = application.StageStatusFailed
	StageStatusTimedOut  = application.StageStatusTimedOut
	StageStatusCancelled = application.StageStatusCancelled
	StageStatusBlocked   = application.StageStatusBlocked
)

// 错误哨兵别名（值与内部包完全相同，errors.Is 可跨别名判断）。
var (
	ErrUnauthenticated            = application.ErrUnauthenticated
	ErrRunNotFound                = application.ErrRunNotFound
	ErrRunAccessDenied            = application.ErrRunAccessDenied
	ErrRunResultNotFound          = application.ErrRunResultNotFound
	ErrIdempotencyConflict        = application.ErrIdempotencyConflict
	ErrRunVersionConflict         = application.ErrRunVersionConflict
	ErrRunCancellationDenied      = application.ErrRunCancellationDenied
	ErrRunAlreadyTerminal         = application.ErrRunAlreadyTerminal
	ErrRunCancellationUnavailable = application.ErrRunCancellationUnavailable
	ErrStageOutputIntegrity       = application.ErrStageOutputIntegrity
	ErrInvalidCommand             = application.ErrInvalidCommand
)

// WithRunDeadline 将 HTTP 创建入口确定的统一绝对 Deadline 传递给 CreateRun。
func WithRunDeadline(ctx context.Context, deadline time.Time) context.Context {
	return application.WithRunDeadline(ctx, deadline)
}
