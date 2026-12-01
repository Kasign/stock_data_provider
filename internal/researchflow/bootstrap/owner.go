package bootstrap

import (
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// OwnerServicesDependencies are the trusted Root inputs required to assemble
// Researchflow's authenticated Run use cases. The concrete Application Services
// remain owned by Researchflow Bootstrap.
type OwnerServicesDependencies struct {
	Identity         application.RequestIdentity
	Clock            application.DatabaseClock
	RunDeadline      time.Duration
	IDs              application.IDGenerator
	Templates        application.TemplateRegistry
	ParameterSchemas template.ParameterSchemaValidator
	Applicability    template.ApplicabilityEvaluator
	Gates            template.HardRiskGateRegistry
	ResourcePolicies application.ResourcePolicyResolver
	Store            PersistenceStore
}

type OwnerServices struct {
	CreateRun *application.CreateRunService
	GetRun    *application.GetRunService
	CancelRun *application.CancelRunService
}

func NewOwnerServices(dependencies OwnerServicesDependencies) (*OwnerServices, error) {
	if dependencies.Identity == nil || dependencies.Clock == nil || dependencies.RunDeadline <= 0 ||
		dependencies.IDs == nil || dependencies.Templates == nil || dependencies.ParameterSchemas == nil ||
		dependencies.Applicability == nil || dependencies.ResourcePolicies == nil || dependencies.Store == nil {
		return nil, errors.New("Researchflow Owner services require complete trusted dependencies")
	}
	createRun, err := application.NewCreateRunService(
		dependencies.Identity, dependencies.Clock, dependencies.RunDeadline,
		dependencies.IDs, dependencies.Templates, dependencies.ParameterSchemas,
		dependencies.Applicability, dependencies.Gates, dependencies.ResourcePolicies, dependencies.Store,
	)
	if err != nil {
		return nil, err
	}
	getRun, err := application.NewGetRunService(
		dependencies.Identity, dependencies.Store, dependencies.Store,
	)
	if err != nil {
		return nil, err
	}
	cancelRun, err := application.NewCancelRunService(
		dependencies.Identity, dependencies.Store, dependencies.Store, dependencies.Store,
	)
	if err != nil {
		return nil, err
	}
	return &OwnerServices{CreateRun: createRun, GetRun: getRun, CancelRun: cancelRun}, nil
}
