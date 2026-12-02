// Package bootstrap 的公开 API 层：把跨模块消费者需要的端口类型与错误哨兵
// 以 alias 方式暴露，避免 Server 直接 import Researchflow 内部 application/domain 包。
// 所有定义仍由内部包维护，本文件不复制任何权威类型或错误值，errors.Is 语义不变。
package bootstrap

import (
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// 跨模块消费的端口类型别名。
type (
	RequestIdentity              = application.RequestIdentity
	RunReader                    = application.RunReader
	DatabaseClock                = application.DatabaseClock
	IDGenerator                  = application.IDGenerator
	StageOutputExpectation       = application.StageOutputExpectation
	StageOutputResource          = application.StageOutputResource
	StageOutputAssociationReader = application.StageOutputAssociationReader

	CancelRunService = application.CancelRunService
	CreateRunService = application.CreateRunService
	GetRunService    = application.GetRunService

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
	ErrInvalidCommand             = domain.ErrInvalidCommand
)

