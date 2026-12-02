// Package bootstrap 的公开 API 层：只保留稳定 Application DTO 与错误哨兵别名。
// 跨模块使用的基础 Port 和资源 DTO 由 Bootstrap 自己定义，避免公开 Application 实现层接口。
package bootstrap

import (
	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// 跨模块消费的稳定 Application DTO 别名。
type (
	CreateRunCommand = application.CreateRunCommand
	CreateRunResult  = application.CreateRunResult
	CancelRunResult  = application.CancelRunResult
	RunReadModel     = application.RunReadModel
	RunSnapshot      = application.RunSnapshot
	StageSnapshot    = application.StageSnapshot
)

// 错误哨兵别名（值与内部包完全相同，errors.Is 可跨别名判断）。
var (
	ErrUnauthenticated            = application.ErrUnauthenticated
	ErrRunAccessDenied            = application.ErrRunAccessDenied
	ErrIdempotencyConflict        = application.ErrIdempotencyConflict
	ErrRunVersionConflict         = application.ErrRunVersionConflict
	ErrRunCancellationDenied      = application.ErrRunCancellationDenied
	ErrRunAlreadyTerminal         = application.ErrRunAlreadyTerminal
	ErrRunCancellationUnavailable = application.ErrRunCancellationUnavailable
	ErrStageOutputIntegrity       = application.ErrStageOutputIntegrity
	ErrStageOutputUnavailable     = application.ErrStageOutputUnavailable
	ErrInvalidCommand             = application.ErrInvalidCommand
)
