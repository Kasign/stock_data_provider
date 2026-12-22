package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// researchflowOwnerComposition adds authenticated Owner use cases to the shared
// execution composition. Worker Runtime does not depend on this type.
type researchflowCreateRunUseCase interface {
	CreateRun(context.Context, researchflowbootstrap.CreateRunCommand) (researchflowbootstrap.CreateRunResult, error)
}

// researchflowListRunsUseCase 是 Server 对 Researchflow 历史查询的最窄调用边界。
type researchflowListRunsUseCase interface {
	ListRuns(context.Context, int, *researchflowbootstrap.RunHistoryCursor) (researchflowbootstrap.RunHistoryPage, error)
}

type researchflowGetRunUseCase interface {
	GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error)
}

// researchflowGetRunResultUseCase is the authorized complete-report read. It is
// deliberately separate from the domain result read: a Run can have authorized
// Quant results and still have no complete report.
type researchflowRunInputPreparer interface {
	PrepareRunInputs(context.Context, json.RawMessage) error
}

type researchflowGetRunAttemptsUseCase interface {
	GetRunAttempts(context.Context, string) ([]researchflowbootstrap.AttemptSnapshot, error)
}

type researchflowGetRunResultUseCase interface {
	GetRunResult(context.Context, string) (researchflowbootstrap.RunResultRecord, error)
}

type researchflowCancelRunUseCase interface {
	CancelRun(context.Context, string) (researchflowbootstrap.CancelRunResult, error)
}

type researchflowOwnerComposition struct {
	execution           *researchflowComposition
	runDeadline         time.Duration
	newsStage           *newsmodulebootstrap.ResearchflowCapabilities
	createRun           researchflowCreateRunUseCase
	prepareRunInputs    researchflowRunInputPreparer
	getRun              researchflowGetRunUseCase
	listRuns            researchflowListRunsUseCase
	cancelRun           researchflowCancelRunUseCase
	getRunResult        researchflowGetRunResultUseCase
	getRunAttempts      researchflowGetRunAttemptsUseCase
	strategyDefinitions quantcontract.StrategyDefinitions // Owner API 只暴露 Quant 自己装配的策略定义服务。
}

func newResearchflowOwnerComposition(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository *newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	runDeadline time.Duration,
	dataModule *marketdatabootstrap.Module,
) (*researchflowOwnerComposition, error) {
	execution, err := newResearchflowComposition(ctx, shared, newsRepository, newsConfig, capacity, dataModule)
	if err != nil {
		return nil, err
	}
	return newResearchflowOwnerCompositionFromExecution(execution, runDeadline)
}

func newResearchflowOwnerCompositionFromExecution(
	execution *researchflowComposition,
	runDeadline time.Duration,
) (*researchflowOwnerComposition, error) {
	if execution == nil || runDeadline <= 0 {
		return nil, errors.New("Researchflow Owner composition requires execution dependencies and a positive Run Deadline")
	}
	identity := ownerSessionResearchflowIdentity{}
	var err error
	var inputPreparer researchflowbootstrap.CreateRunInputPreparer
	if execution.researchService != nil {
		inputPreparer, err = researchflowbootstrap.NewNewsRunInputPreparer(execution.newsCapabilities, execution.researchService)
		if err != nil {
			return nil, fmt.Errorf("create Researchflow News Run input preparer: %w", err)
		}
	}
	services, err := researchflowbootstrap.NewOwnerServices(researchflowbootstrap.OwnerServicesDependencies{
		Identity: identity, Clock: execution.clock, RunDeadline: runDeadline,
		IDs: execution.ids, WorkflowSet: execution.workflowSet,
		Persistence:              execution.persistence,
		CompleteReportsAvailable: execution.projector != nil,
		CreateRunInputPreparer:   inputPreparer,
	})
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Owner Application services: %w", err)
	}
	var prepareRunInputs researchflowRunInputPreparer
	if execution.quantCapabilities != nil {
		prepareRunInputs = execution.quantCapabilities
	}
	return &researchflowOwnerComposition{
		execution: execution, runDeadline: runDeadline, newsStage: execution.newsCapabilities,
		createRun: services.CreateRun, prepareRunInputs: prepareRunInputs,
		getRun: services.GetRun, listRuns: services.ListRuns, cancelRun: services.CancelRun,
		getRunAttempts:      services.GetRunAttempts,
		getRunResult:        services.GetRunResult,
		strategyDefinitions: func() quantcontract.StrategyDefinitions {
			if execution.quantCapabilities == nil {
				return nil
			}
			return execution.quantCapabilities.StrategyDefinitions()
		}(),
	}, nil
}

// publishWorkflowTemplate remains an Owner composition convenience for existing
// bootstrap call sites; publication belongs to the shared execution composition.
func (c *researchflowOwnerComposition) publishWorkflowTemplate(ctx context.Context) error {
	if c == nil || c.execution == nil {
		return errors.New("Researchflow execution composition is not configured")
	}
	return c.execution.publishWorkflowTemplate(ctx)
}
