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
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// researchflowOwnerComposition adds authenticated Owner use cases to the shared
// execution composition. Worker Runtime does not depend on this type.
type researchflowCreateRunUseCase interface {
	CreateRun(context.Context, researchflowbootstrap.CreateRunCommand) (researchflowbootstrap.CreateRunResult, error)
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
	execution        *researchflowComposition
	runDeadline      time.Duration
	newsStage        *newsmodulebootstrap.ResearchflowCapabilities
	createRun        researchflowCreateRunUseCase
	prepareRunInputs researchflowRunInputPreparer
	getRun           researchflowGetRunUseCase
	cancelRun        researchflowCancelRunUseCase
	getRunResult     researchflowGetRunResultUseCase
	getRunAttempts   researchflowGetRunAttemptsUseCase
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
	return newResearchflowOwnerCompositionFromExecution(execution, runDeadline, nil)
}

func newResearchflowOwnerCompositionFromExecution(
	execution *researchflowComposition,
	runDeadline time.Duration,
	quantPrincipal *platformsecurity.Principal,
) (*researchflowOwnerComposition, error) {
	if execution == nil || runDeadline <= 0 {
		return nil, errors.New("Researchflow Owner composition requires execution dependencies and a positive Run Deadline")
	}
	identity := ownerSessionResearchflowIdentity{}
	var runSnapshotPreparer researchflowbootstrap.RunSnapshotPreparer
	if execution.quantCapabilities != nil && quantPrincipal != nil {
		runSnapshotPreparer = quantRunSnapshotPreparer{
			capabilities: execution.quantCapabilities,
			principal:    *quantPrincipal,
		}
	}
	services, err := researchflowbootstrap.NewOwnerServices(researchflowbootstrap.OwnerServicesDependencies{
		Identity: identity, Clock: execution.clock, RunDeadline: runDeadline,
		IDs: execution.ids, WorkflowSet: execution.workflowSet,
		Persistence: execution.persistence, RunSnapshotPreparer: runSnapshotPreparer,
		CompleteReportsAvailable: execution.projector != nil,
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
		getRun: services.GetRun, cancelRun: services.CancelRun,
		getRunAttempts: services.GetRunAttempts,
		getRunResult:   services.GetRunResult,
	}, nil
}

// quantRunSnapshotPreparer attaches the same trusted service identity used by Quant Stage execution
// and translates the Researchflow-owned Run preparation DTO into Quant's module-owned request.
type quantRunSnapshotPreparer struct {
	capabilities *quantbootstrap.ResearchflowCapabilities
	principal    platformsecurity.Principal
}

func (p quantRunSnapshotPreparer) PrepareRunSnapshots(
	ctx context.Context,
	request researchflowbootstrap.RunSnapshotPreparation,
) error {
	if p.capabilities == nil {
		return errors.New("Quant Run snapshot preparation capability is unavailable")
	}
	trustedContext, err := platformsecurity.WithPrincipal(ctx, p.principal)
	if err != nil {
		return fmt.Errorf("attach Quant service identity for Run snapshot preparation: %w", err)
	}
	stages := make([]quantbootstrap.RunSnapshotStage, 0, len(request.Stages))
	for _, stage := range request.Stages {
		stages = append(stages, quantbootstrap.RunSnapshotStage{
			StageCode: stage.StageCode, Parameters: append(json.RawMessage(nil), stage.Parameters...),
		})
	}
	return p.capabilities.PrepareRunSnapshots(trustedContext, quantbootstrap.RunSnapshotPreparation{
		RunRef: request.RunRef, SystemAsOf: request.SystemAsOf,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
		Stages:               stages,
	})
}

// publishWorkflowTemplate remains an Owner composition convenience for existing
// bootstrap call sites; publication belongs to the shared execution composition.
func (c *researchflowOwnerComposition) publishWorkflowTemplate(ctx context.Context) error {
	if c == nil || c.execution == nil {
		return errors.New("Researchflow execution composition is not configured")
	}
	return c.execution.publishWorkflowTemplate(ctx)
}
