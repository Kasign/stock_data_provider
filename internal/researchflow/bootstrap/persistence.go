package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/storage"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// OwnerStore is the minimum persistence view required by authenticated Run use cases.
type OwnerStore interface {
	application.RunRepository
	application.RunReader
	application.RunAccessAuthorizer
	application.RunCancellationStore
}

// persistenceStore is the private SQL repository composition. It is never exposed to Root.
type persistenceStore interface {
	RuntimeStore
	OwnerStore
	application.StageOutputResourceReader
	application.AttemptReader
	application.OutboxStore
}

// templatePublisher is the private immutable template read/publish port.
// WorkflowTemplate never crosses the Researchflow Bootstrap boundary.
type templatePublisher interface {
	application.TemplateRegistry
	Publish(context.Context, template.WorkflowTemplate) error
}

type PersistenceConfig struct {
	MaxQueuedRuns int
	MaxWorkers    int
}

type Persistence struct {
	runs              persistenceStore
	templates         templatePublisher
	clock             application.DatabaseClock
	stageOutputReader application.StageOutputAssociationReader
}

var _ persistenceStore = (*storage.MySQLRunRepository)(nil)

func NewPersistence(db *sql.DB, config PersistenceConfig) (*Persistence, error) {
	if db == nil {
		return nil, errors.New("Researchflow persistence requires a SQL database")
	}
	limits := storage.CapacityLimits{
		MaxQueuedRuns: config.MaxQueuedRuns,
		MaxWorkers:    config.MaxWorkers,
	}
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	runs, err := storage.NewMySQLRunRepository(db, limits)
	if err != nil {
		return nil, err
	}
	templates, err := storage.NewMySQLTemplateRegistry(db, nil)
	if err != nil {
		return nil, err
	}
	clock, err := storage.NewMySQLDatabaseClock(db)
	if err != nil {
		return nil, err
	}
	stageOutputReader, err := application.NewGetStageOutputForRunStage(runs, runs, runs)
	if err != nil {
		return nil, err
	}
	return &Persistence{
		runs: runs, templates: templates, clock: clock, stageOutputReader: stageOutputReader,
	}, nil
}

func (p *Persistence) RuntimeStore() RuntimeStore {
	if p == nil {
		return nil
	}
	return p.runs
}

func (p *Persistence) OwnerStore() OwnerStore {
	if p == nil {
		return nil
	}
	return p.runs
}

func (p *Persistence) OutboxStore() application.OutboxStore {
	if p == nil {
		return nil
	}
	return p.runs
}

// PublishWorkflowSet persists the preflighted Researchflow-owned templates.
// The concrete WorkflowTemplate and template registry remain private to Bootstrap.
func (p *Persistence) PublishWorkflowSet(ctx context.Context, set *ModuleWorkflowSet) error {
	if p == nil || p.templates == nil {
		return errors.New("Researchflow template persistence is unavailable")
	}
	return set.publish(ctx, p.templates)
}

func (p *Persistence) DatabaseClock() application.DatabaseClock {
	if p == nil {
		return nil
	}
	return p.clock
}

func (p *Persistence) StageOutputReader() application.StageOutputAssociationReader {
	if p == nil {
		return nil
	}
	return p.stageOutputReader
}
