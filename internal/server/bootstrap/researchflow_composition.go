package bootstrap

import (
	"context"
	"errors"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	"fmt"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// researchflowOwnerComposition adds authenticated Owner use cases to the shared
// execution composition. Worker Runtime does not depend on this type.
type researchflowCreateRunUseCase interface {
	CreateRun(context.Context, researchflowapplication.CreateRunCommand) (researchflowapplication.CreateRunResult, error)
}

type researchflowGetRunUseCase interface {
	GetRun(context.Context, string) (researchflowapplication.CreateRunResult, error)
}

type researchflowCancelRunUseCase interface {
	CancelRun(context.Context, string) (researchflowapplication.CancelRunResult, error)
}

type researchflowOwnerComposition struct {
	execution        *researchflowComposition
	newsStage        *newsmodulebootstrap.ResearchflowCapabilities
	createRun        researchflowCreateRunUseCase
	getRun           researchflowGetRunUseCase
	cancelRun        researchflowCancelRunUseCase
	resourcePolicies researchflowbootstrap.ResourcePolicyResolver
}

func newResearchflowOwnerComposition(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository newsmodulebootstrap.Repository,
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
	services, err := researchflowbootstrap.NewOwnerServices(researchflowbootstrap.OwnerServicesDependencies{
		Identity: identity, Clock: execution.clock, RunDeadline: runDeadline,
		IDs: execution.ids, Templates: execution.templateRegistry, WorkflowSet: execution.workflowSet,
		ResourcePolicies: execution.resourcePolicies, Store: execution.runRepository,
	})
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Owner Application services: %w", err)
	}
	return &researchflowOwnerComposition{
		execution: execution, newsStage: execution.newsCapabilities,
		createRun: services.CreateRun, getRun: services.GetRun, cancelRun: services.CancelRun,
		resourcePolicies: execution.resourcePolicies,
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
