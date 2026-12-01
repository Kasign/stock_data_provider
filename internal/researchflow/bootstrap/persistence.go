package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/storage"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// PersistenceStore exposes only Researchflow Application ports backed by the module-owned SQL repository.
type PersistenceStore interface {
	RuntimeStore
	application.RunRepository
	application.RunAccessAuthorizer
	application.RunCancellationStore
	application.StageOutputResourceReader
	application.AttemptReader
	application.OutboxStore
}

// TemplatePublisher is the immutable template read/publish port consumed by Root composition.
type TemplatePublisher interface {
	application.TemplateRegistry
	Publish(context.Context, template.WorkflowTemplate) error
}

type PersistenceConfig struct {
	MaxQueuedRuns int
	MaxWorkers    int
}

type Persistence struct {
	runs              PersistenceStore
	templates         TemplatePublisher
	clock             application.DatabaseClock
	stageOutputReader application.StageOutputAssociationReader
}

var _ PersistenceStore = (*storage.MySQLRunRepository)(nil)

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

func (p *Persistence) RunStore() PersistenceStore {
	if p == nil {
		return nil
	}
	return p.runs
}

func (p *Persistence) TemplateRegistry() TemplatePublisher {
	if p == nil {
		return nil
	}
	return p.templates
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
