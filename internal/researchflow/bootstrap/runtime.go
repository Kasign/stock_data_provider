package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	application "example.com/stock-analysis-flow/internal/researchflow/application"
)

// runtimeStore is the private persistence port set required by the execution lifecycle.
type runtimeStore interface {
	application.WorkerStore
	application.RunReader
	application.DomainRunReader
	application.SchedulePlanStore
	application.SchedulableRunCandidateReader
	application.ExpiredAttemptCandidateReader
	application.DeadlineExpirationStore
	application.CancellationAttemptRecoveryStore
	application.FinalizableRunCandidateReader
	application.RunFinalizationRouterStore
	application.RunFinalizationSnapshotStore
	application.DeadlineFinalizationStore
	application.CancellationFinalizationStore
}

type RuntimeDependencies struct {
	Persistence *Persistence
	WorkflowSet *ModuleWorkflowSet
	Clock       DatabaseClock
	IDs         IDGenerator
	Executor    *ModuleStageExecutor
	// Projector is optional. It becomes mandatory as soon as any assembled
	// template declares output_kind=complete_report; NewRuntime fails closed
	// otherwise so a report-bearing template can never silently produce no
	// report at runtime.
	Projector application.RunResultProjector
}

// templateOutputKindReader reads the declared output kind of the exact
// immutable template version a Run was created from.
type templateOutputKindReader struct {
	templates application.TemplateRegistry
}

func (r templateOutputKindReader) OutputKind(ctx context.Context, templateRef, templateVersion string) (string, error) {
	if r.templates == nil {
		return "", errors.New("Researchflow workflow template registry is not configured")
	}
	value, err := r.templates.Get(ctx, templateRef, templateVersion)
	if err != nil {
		return "", err
	}
	if value.Ref != templateRef || value.Version != templateVersion {
		return "", errors.New("stored workflow template identity does not match the requested version")
	}
	return value.ResolvedOutputKind(), nil
}

type RuntimeConfig struct {
	MaxWorkers           int
	LocalWorkers         int
	MaxReplans           int
	BatchSize            int
	LeaseDuration        time.Duration
	HeartbeatInterval    time.Duration
	SummarySchemaVersion string
}

// Runtime owns only the in-process execution lifecycle.
// Its durable state, admission limits and recovery decisions remain in MariaDB.
type Runtime struct {
	pool                   *application.WorkerPool
	ids                    application.IDGenerator
	scheduler              *application.Scheduler
	schedulerCandidates    *application.SchedulerCandidateScanner
	expiredAttempts        *application.ExpiredAttemptScanner
	deadlines              *application.DeadlineScanner
	cancellations          *application.CancellationRecoveryScanner
	finalizationCandidates *application.RunFinalizationCandidateScanner
	finalizer              *application.RunFinalizationCoordinator

	logger *slog.Logger
	cancel context.CancelFunc
	done   chan struct{}

	taskSlots chan struct{}
	taskMu    sync.Mutex
	inFlight  map[string]struct{}
	tasks     sync.WaitGroup

	schedulerCursor    string
	expiredRunCursor   string
	expiredStageCursor string
	cancelRunCursor    string
	cancelStageCursor  string
	finalizerCursor    string
}

func validateRuntimeProjector(workflowSet *ModuleWorkflowSet, projector application.RunResultProjector) error {
	if workflowSet != nil && workflowSet.RequiresCompleteReportProjector() && projector == nil {
		return errors.New("Researchflow Runtime requires a RunResult projector for complete-report templates")
	}
	return nil
}

func NewRuntime(ctx context.Context, dependencies RuntimeDependencies, config RuntimeConfig) (*Runtime, error) {
	if ctx == nil || dependencies.Persistence == nil || dependencies.Persistence.runs == nil ||
		dependencies.WorkflowSet == nil || dependencies.WorkflowSet.outputRegistries == nil ||
		dependencies.Clock == nil || dependencies.IDs == nil ||
		dependencies.Executor == nil || dependencies.Executor.executor == nil ||
		config.MaxWorkers <= 0 || config.LocalWorkers <= 0 || config.MaxReplans <= 0 ||
		config.BatchSize <= 0 || config.BatchSize > 1000 ||
		config.LeaseDuration <= 0 || config.HeartbeatInterval <= 0 ||
		config.HeartbeatInterval >= config.LeaseDuration || strings.TrimSpace(config.SummarySchemaVersion) == "" {
		return nil, errors.New("Researchflow Runtime dependencies or configuration are invalid")
	}

	if err := validateRuntimeProjector(dependencies.WorkflowSet, dependencies.Projector); err != nil {
		return nil, err
	}

	workerID, err := dependencies.IDs.NewRef(ctx, "worker")
	if err != nil {
		return nil, fmt.Errorf("generate process-unique Researchflow Worker ID: %w", err)
	}
	faultNormalizer, err := newExecutionFaultNormalizer(dependencies.IDs)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow execution fault normalizer: %w", err)
	}
	worker, err := application.NewWorkerWithStageOutputRegistryResolverAndFaultNormalizer(
		dependencies.Persistence.runs,
		dependencies.Executor.executor,
		dependencies.Clock,
		application.WorkerConfig{
			WorkerID:          workerID,
			LeaseDuration:     config.LeaseDuration,
			HeartbeatInterval: config.HeartbeatInterval,
			MaxParallel:       config.MaxWorkers,
		},
		dependencies.WorkflowSet.outputRegistries,
		faultNormalizer,
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Worker: %w", err)
	}
	pool, err := application.NewWorkerPool(
		worker,
		application.WorkerPoolConfig{Workers: config.LocalWorkers},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Worker Pool: %w", err)
	}

	scheduler, err := application.NewScheduler(
		dependencies.Persistence.runs,
		dependencies.Persistence.runs,
		dependencies.Clock,
		dependencies.IDs,
		nil,
		pool,
		application.SchedulerConfig{MaxParallel: config.MaxWorkers, MaxReplans: config.MaxReplans},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Scheduler: %w", err)
	}
	schedulerCandidates, err := application.NewSchedulerCandidateScanner(dependencies.Persistence.runs, config.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Scheduler Candidate Scanner: %w", err)
	}
	expiredAttempts, err := application.NewExpiredAttemptScanner(dependencies.Persistence.runs, config.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Expired Attempt Scanner: %w", err)
	}
	deadlines, err := application.NewDeadlineScanner(
		dependencies.Persistence.runs,
		application.DeadlineScanConfig{BatchSize: config.BatchSize},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Deadline Scanner: %w", err)
	}
	cancellations, err := application.NewCancellationRecoveryScanner(dependencies.Persistence.runs, config.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Cancellation Recovery Scanner: %w", err)
	}
	finalizationCandidates, err := application.NewRunFinalizationCandidateScanner(dependencies.Persistence.runs, config.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Finalization Candidate Scanner: %w", err)
	}

	normalFinalizer, err := application.NewRunFinalizer(
		dependencies.Persistence.runs,
		dependencies.Clock,
		dependencies.IDs,
		dependencies.Projector,
		templateOutputKindReader{templates: dependencies.Persistence.templates},
		application.RunFinalizerConfig{SummarySchemaVersion: config.SummarySchemaVersion},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Run Finalizer: %w", err)
	}
	deadlineFinalizer, err := application.NewDeadlineFinalizer(
		dependencies.Persistence.runs,
		dependencies.Clock,
		dependencies.IDs,
		application.DeadlineFinalizerConfig{SummarySchemaVersion: config.SummarySchemaVersion},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Deadline Finalizer: %w", err)
	}
	cancellationFinalizer, err := application.NewCancellationFinalizer(
		dependencies.Persistence.runs,
		dependencies.Clock,
		dependencies.IDs,
		application.CancellationFinalizerConfig{SummarySchemaVersion: config.SummarySchemaVersion},
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Cancellation Finalizer: %w", err)
	}
	finalizer, err := application.NewRunFinalizationCoordinator(
		dependencies.Persistence.runs,
		normalFinalizer,
		deadlineFinalizer,
		cancellationFinalizer,
	)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Run Finalization Coordinator: %w", err)
	}

	return &Runtime{
		pool:                   pool,
		ids:                    dependencies.IDs,
		scheduler:              scheduler,
		schedulerCandidates:    schedulerCandidates,
		expiredAttempts:        expiredAttempts,
		deadlines:              deadlines,
		cancellations:          cancellations,
		finalizationCandidates: finalizationCandidates,
		finalizer:              finalizer,
		logger:                 slog.Default(),
		done:                   make(chan struct{}),
		taskSlots:              make(chan struct{}, config.LocalWorkers),
		inFlight:               make(map[string]struct{}),
	}, nil
}

func (c *Runtime) Name() string { return "researchflow-runtime" }

func (c *Runtime) Start(ctx context.Context) error {
	if c == nil || ctx == nil || c.pool == nil || c.done == nil {
		return errors.New("Researchflow Runtime and start context are required")
	}
	if err := c.pool.Start(context.WithoutCancel(ctx)); err != nil {
		close(c.done)
		return fmt.Errorf("start Researchflow Worker Pool: %w", err)
	}
	loopCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.cancel = cancel
	go c.run(loopCtx)
	return nil
}

func (c *Runtime) Stop(ctx context.Context) error {
	if c == nil || ctx == nil {
		return errors.New("Researchflow Runtime and stop context are required")
	}
	if c.cancel != nil {
		c.cancel()
	}
	select {
	case <-c.done:
	case <-ctx.Done():
		return fmt.Errorf("wait for Researchflow scan loop: %w", ctx.Err())
	}
	tasksDone := make(chan struct{})
	go func() {
		c.tasks.Wait()
		close(tasksDone)
	}()
	select {
	case <-tasksDone:
	case <-ctx.Done():
		return fmt.Errorf("wait for Researchflow execution tasks: %w", ctx.Err())
	}
	if err := c.pool.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutdown Researchflow Worker Pool: %w", err)
	}
	return nil
}

func (c *Runtime) run(ctx context.Context) {
	defer close(c.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		c.scanCycle(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// launchTask runs a blocking Application operation outside the scan loop.
// The local slot bound prevents an unbounded goroutine backlog; inFlight prevents
// repeated scans from launching the same durable candidate concurrently.
func (c *Runtime) launchTask(ctx context.Context, key string, execute func()) bool {
	if c == nil || ctx == nil || strings.TrimSpace(key) == "" || execute == nil || ctx.Err() != nil {
		return false
	}
	select {
	case c.taskSlots <- struct{}{}:
	default:
		return false
	}
	c.taskMu.Lock()
	if _, exists := c.inFlight[key]; exists {
		c.taskMu.Unlock()
		<-c.taskSlots
		return false
	}
	c.inFlight[key] = struct{}{}
	c.tasks.Add(1)
	c.taskMu.Unlock()

	go func() {
		defer func() {
			c.taskMu.Lock()
			delete(c.inFlight, key)
			c.taskMu.Unlock()
			<-c.taskSlots
			c.tasks.Done()
		}()
		execute()
	}()
	return true
}

func (c *Runtime) scanCycle(ctx context.Context) {
	if _, err := c.deadlines.ScanBatch(ctx); err != nil && ctx.Err() == nil {
		c.logger.Error("Researchflow Deadline 扫描失败", "error", err)
	}
	c.scanCancellationRecovery(ctx)
	c.scanExpiredAttempts(ctx)
	c.scanSchedulableRuns(ctx)
	c.scanFinalizableRuns(ctx)
}

func (c *Runtime) scanCancellationRecovery(ctx context.Context) {
	for pageCount := 0; pageCount < 10; pageCount++ {
		page, err := c.cancellations.ListNextPage(ctx, c.cancelRunCursor, c.cancelStageCursor)
		if err != nil {
			if ctx.Err() == nil {
				c.logger.Error("Researchflow Cancellation Recovery 候选扫描失败", "error", err)
			}
			return
		}
		for _, candidate := range page.Candidates {
			one := application.CancellationRecoveryPage{Candidates: []application.ExpiredCancellationAttemptCandidate{candidate}}
			if _, err := c.cancellations.RecoverPage(ctx, one); err != nil && ctx.Err() == nil {
				c.logger.Error("Researchflow Cancellation Attempt 恢复失败", "run_ref", candidate.RunRef, "stage_ref", candidate.StageRef, "error", err)
			}
		}
		if !page.HasMore {
			c.cancelRunCursor, c.cancelStageCursor = "", ""
			return
		}
		c.cancelRunCursor, c.cancelStageCursor = page.NextRunRef, page.NextStageRef
	}
}

func (c *Runtime) scanExpiredAttempts(ctx context.Context) {
	for pageCount := 0; pageCount < 10; pageCount++ {
		page, err := c.expiredAttempts.ListNextPage(ctx, c.expiredRunCursor, c.expiredStageCursor)
		if err != nil {
			if ctx.Err() == nil {
				c.logger.Error("Researchflow Expired Attempt 候选扫描失败", "error", err)
			}
			return
		}
		for _, candidate := range page.Candidates {
			candidate := candidate
			key := "stage:" + candidate.RunRef + ":" + candidate.StageRef
			c.launchTask(ctx, key, func() {
				attemptRef, idErr := c.ids.NewRef(ctx, "attempt")
				if idErr != nil {
					if ctx.Err() == nil {
						c.logger.Error("生成 Researchflow 恢复 Attempt ID 失败", "error", idErr)
					}
					return
				}
				if _, executeErr := c.pool.Execute(ctx, candidate.RunRef, candidate.StageRef, attemptRef); executeErr != nil && ctx.Err() == nil {
					c.logger.Error("Researchflow Expired Attempt 恢复执行失败", "run_ref", candidate.RunRef, "stage_ref", candidate.StageRef, "error", executeErr)
				}
			})
		}
		if !page.HasMore {
			c.expiredRunCursor, c.expiredStageCursor = "", ""
			return
		}
		c.expiredRunCursor, c.expiredStageCursor = page.NextRunRef, page.NextStageRef
	}
}

func (c *Runtime) scanSchedulableRuns(ctx context.Context) {
	for pageCount := 0; pageCount < 10; pageCount++ {
		page, err := c.schedulerCandidates.ListNextPage(ctx, c.schedulerCursor)
		if err != nil {
			if ctx.Err() == nil {
				c.logger.Error("Researchflow Scheduler 候选扫描失败", "error", err)
			}
			return
		}
		for _, runRef := range page.RunRefs {
			runRef := runRef
			c.launchTask(ctx, "run:"+runRef, func() {
				if _, scheduleErr := c.scheduler.ScheduleRun(ctx, runRef); scheduleErr != nil && ctx.Err() == nil {
					c.logger.Error("Researchflow Run 调度失败", "run_ref", runRef, "error", scheduleErr)
				}
			})
		}
		if !page.HasMore {
			c.schedulerCursor = ""
			return
		}
		c.schedulerCursor = page.NextCursor
	}
}

func (c *Runtime) scanFinalizableRuns(ctx context.Context) {
	for pageCount := 0; pageCount < 10; pageCount++ {
		page, err := c.finalizationCandidates.ListNextPage(ctx, c.finalizerCursor)
		if err != nil {
			if ctx.Err() == nil {
				c.logger.Error("Researchflow Run Finalization 候选扫描失败", "error", err)
			}
			return
		}
		for _, runRef := range page.RunRefs {
			runRef := runRef
			c.launchTask(ctx, "finalize:"+runRef, func() {
				if _, finalizeErr := c.finalizer.Finalize(ctx, runRef); finalizeErr != nil && ctx.Err() == nil {
					c.logger.Error("Researchflow Run Finalization 失败", "run_ref", runRef, "error", finalizeErr)
				}
			})
		}
		if !page.HasMore {
			c.finalizerCursor = ""
			return
		}
		c.finalizerCursor = page.NextCursor
	}
}
