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
type OwnerServicesDependencies struct {
	Identity         application.RequestIdentity
	Clock            application.DatabaseClock
	RunDeadline      time.Duration
	IDs              application.IDGenerator
	WorkflowSet      *ModuleWorkflowSet
	ResourcePolicies application.ResourcePolicyResolver
	Persistence      *Persistence
}

type CreateRunUseCase interface {
	CreateRun(context.Context, application.CreateRunCommand) (application.CreateRunResult, error)
}

type GetRunUseCase interface {
	GetRun(context.Context, string) (application.CreateRunResult, error)
}

type CancelRunUseCase interface {
	CancelRun(context.Context, string) (application.CancelRunResult, error)
}

type OwnerServices struct {
	CreateRun CreateRunUseCase
	GetRun    GetRunUseCase
	CancelRun CancelRunUseCase
}

func NewOwnerServices(dependencies OwnerServicesDependencies) (*OwnerServices, error) {
	if dependencies.Identity == nil || dependencies.Clock == nil || dependencies.RunDeadline <= 0 ||
		dependencies.IDs == nil || dependencies.WorkflowSet == nil ||
		dependencies.WorkflowSet.parameterSchemas == nil || dependencies.WorkflowSet.applicability == nil ||
		dependencies.ResourcePolicies == nil || dependencies.Persistence == nil || dependencies.Persistence.templates == nil {
		return nil, errors.New("Researchflow Owner services require complete trusted dependencies")
	}
	store := dependencies.Persistence.OwnerStore()
	if store == nil {
		return nil, errors.New("Researchflow Owner services require the Persistence OwnerStore")
	}
	createRun, err := application.NewCreateRunService(
		dependencies.Identity, dependencies.Clock, dependencies.RunDeadline,
		dependencies.IDs, dependencies.Persistence.templates, dependencies.WorkflowSet.parameterSchemas,
		dependencies.WorkflowSet.applicability, nil, dependencies.ResourcePolicies, store,
	)
	if err != nil {
		return nil, err
	}
	getRun, err := application.NewGetRunService(
		dependencies.Identity, store, store,
	)
	if err != nil {
		return nil, err
	}
	cancelRun, err := application.NewCancelRunService(
		dependencies.Identity, store, store, store,
	)
	if err != nil {
		return nil, err
	}
	return &OwnerServices{CreateRun: createRun, GetRun: getRun, CancelRun: cancelRun}, nil
}
