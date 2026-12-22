package bootstrap

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// OwnerServicesDependencies are the trusted Root inputs required to assemble
// Researchflow's authenticated Run use cases. The concrete Application Services
// remain owned by Researchflow Bootstrap.
// CreateRunInputPreparer 是 Researchflow Bootstrap 对外公开的 Run 输入准备契约。
type CreateRunInputPreparer = application.CreateRunInputPreparer

type OwnerServicesDependencies struct {
	Identity    RequestIdentity
	Clock       DatabaseClock
	RunDeadline time.Duration
	IDs         IDGenerator
	WorkflowSet *ModuleWorkflowSet
	Persistence *Persistence
	// CompleteReportsAvailable declares that the composition root assembled the
	// RunResult projector. It gates admission of output_kind=complete_report
	// templates, so a deployment that cannot produce reports refuses those Runs
	// up front instead of failing after every Stage executed.
	CompleteReportsAvailable bool
	CreateRunInputPreparer   application.CreateRunInputPreparer
}

type CreateRunUseCase interface {
	CreateRun(context.Context, CreateRunCommand) (CreateRunResult, error)
}

type GetRunUseCase interface {
	GetRun(context.Context, string) (CreateRunResult, error)
}

// ListRunsUseCase 只返回当前 Owner 的 Run 历史摘要，不加载单条 Run 的 Stage 详情。
type ListRunsUseCase interface {
	ListRuns(context.Context, int, *RunHistoryCursor) (RunHistoryPage, error)
}

type GetRunAttemptsUseCase interface {
	GetRunAttempts(context.Context, string) ([]application.AttemptSnapshot, error)
}

type CancelRunUseCase interface {
	CancelRun(context.Context, string) (CancelRunResult, error)
}

type OwnerServices struct {
	CreateRun      CreateRunUseCase
	GetRun         GetRunUseCase
	ListRuns       ListRunsUseCase
	CancelRun      CancelRunUseCase
	GetRunResult   GetRunResultUseCase
	GetRunAttempts GetRunAttemptsUseCase
}

func NewOwnerServices(dependencies OwnerServicesDependencies) (*OwnerServices, error) {
	if dependencies.Identity == nil || dependencies.Clock == nil || dependencies.RunDeadline <= 0 ||
		dependencies.IDs == nil || dependencies.WorkflowSet == nil ||
		dependencies.WorkflowSet.parameterSchemas == nil || dependencies.WorkflowSet.applicability == nil ||
		dependencies.WorkflowSet.resourcePolicies == nil || dependencies.Persistence == nil || dependencies.Persistence.templates == nil {
		return nil, errors.New("Researchflow Owner services require complete trusted dependencies")
	}
	store := dependencies.Persistence.runs
	if store == nil {
		return nil, errors.New("Researchflow Owner services require the private Persistence store")
	}
	createRun, err := application.NewCreateRunService(
		dependencies.Identity, dependencies.Clock, dependencies.RunDeadline,
		dependencies.IDs, dependencies.Persistence.templates, dependencies.WorkflowSet.parameterSchemas,
		dependencies.WorkflowSet.applicability, nil, dependencies.WorkflowSet.resourcePolicies, store,
	)
	if err != nil {
		return nil, err
	}
	createRun.SetInputPreparer(dependencies.CreateRunInputPreparer)
	if dependencies.CompleteReportsAvailable {
		createRun.EnableCompleteReportProjection()
	}
	getRun, err := application.NewGetRunService(
		dependencies.Identity, store, store,
	)
	if err != nil {
		return nil, err
	}
	listRuns, err := application.NewListRunsService(dependencies.Identity, store)
	if err != nil {
		return nil, err
	}
	getRunAttempts, err := application.NewGetRunAttemptsService(getRun, store)
	if err != nil {
		return nil, err
	}
	cancelRun, err := application.NewCancelRunService(
		dependencies.Identity, store, store, store,
	)
	if err != nil {
		return nil, err
	}
	getRunResult, err := application.NewGetRunResultService(
		dependencies.Identity, store, store, store,
	)
	if err != nil {
		return nil, err
	}
	return &OwnerServices{
		CreateRun: createRun, GetRun: getRun, ListRuns: listRuns, CancelRun: cancelRun,
		GetRunResult:   getRunResultUseCase{service: getRunResult},
		GetRunAttempts: getRunAttempts,
	}, nil
}
