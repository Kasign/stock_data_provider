package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/storage"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// ownerStore is the private persistence view required by authenticated Run use cases.
type ownerStore interface {
	application.RunRepository
	application.RunReader
	application.RunHistoryReader
	application.RunAccessAuthorizer
	application.RunCancellationStore
}

// persistenceStore is the private SQL repository composition. It is never exposed to Root.
type persistenceStore interface {
	runtimeStore
	ownerStore
	RunEvidenceLedger
	application.StageOutputResourceReader
	application.AttemptReader
	application.AttemptHistoryReader
	application.OutboxStore
	application.DomainRunReader
	application.RunResultReader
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

func (p *Persistence) RunReader() RunReader {
	if p == nil {
		return nil
	}
	return p.runs
}

// RunStageReader returns a consumer-specific projection for trusted association
// checks. The full CreateRunResult remains private to Researchflow Bootstrap.
func (p *Persistence) RunStageReader() RunStageReader {
	if p == nil || p.runs == nil {
		return nil
	}
	return runStageReader{reader: p.runs}
}

type runStageReader struct {
	reader application.RunReader
}

func (reader runStageReader) GetRunStages(ctx context.Context, runRef string) (RunStageSet, error) {
	if reader.reader == nil || ctx == nil || runRef == "" {
		return RunStageSet{}, errors.New("Researchflow Run Stage reader is unavailable")
	}
	result, err := reader.reader.GetRun(ctx, runRef)
	if err != nil {
		return RunStageSet{}, err
	}
	if result.Run.RunRef != runRef {
		return RunStageSet{}, ErrStageOutputIntegrity
	}
	stages := make([]RunStageSnapshot, 0, len(result.Stages))
	for _, stage := range result.Stages {
		stages = append(stages, RunStageSnapshot{
			RunRef: stage.RunRef, StageRef: stage.StageRef, StageCode: stage.StageCode,
			Status: stage.Status, OutputRef: cloneStageAssociationRef(stage.OutputRef),
			QualitySummaryRef: cloneStageAssociationRef(stage.QualitySummaryRef),
		})
	}
	return RunStageSet{
		RunRef: result.Run.RunRef, RunStatus: result.Run.Status,
		// 将 Run 创建时冻结的 PIT 时点一起透传，供下游确认结果没有串用其他研究时点。
		SystemAsOf: result.Run.SystemAsOf.UTC(),
		Stages:     stages,
	}, nil
}

func cloneStageAssociationRef(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// PublishWorkflowSet persists the preflighted Researchflow-owned templates.
// The concrete WorkflowTemplate and template registry remain private to Bootstrap.
func (p *Persistence) PublishWorkflowSet(ctx context.Context, set *ModuleWorkflowSet) error {
	if p == nil || p.templates == nil {
		return errors.New("Researchflow template persistence is unavailable")
	}
	return set.publish(ctx, p.templates)
}

func (p *Persistence) DatabaseClock() DatabaseClock {
	if p == nil {
		return nil
	}
	return p.clock
}

func (p *Persistence) StageOutputReader() StageOutputAssociationReader {
	if p == nil || p.stageOutputReader == nil {
		return nil
	}
	return stageOutputAssociationReader{next: p.stageOutputReader}
}
