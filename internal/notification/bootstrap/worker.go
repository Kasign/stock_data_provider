// Package bootstrap exposes Notification-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

var ErrWorkerFacadeConfiguration = errors.New("notification: worker facade configuration is invalid")

// WorkerOperations 是 Notification 内部用例的窄适配面；Server 只持有 WorkerFacade 生命周期。
type WorkerOperations struct {
	Fanout                func(context.Context, string) error
	Delivery              func(context.Context, string) error
	LeaseRecovery         func(context.Context, time.Time, int) error
	UnknownReconciliation func(context.Context, string, time.Time, int) (UnknownPageResult, error)
}

// UnknownPageResult 将分页游标留在 Notification Worker 内部，不暴露 Delivery/Attempt 数据。
type UnknownPageResult struct {
	NextCursor   string
	PageComplete bool
}

// WorkerFacadeConfig 定义四类 Notification Worker 的调度参数。
type WorkerFacadeConfig struct {
	WorkerID                       string
	FanoutInterval                 time.Duration
	DeliveryInterval               time.Duration
	LeaseRecoveryInterval          time.Duration
	UnknownReconciliationInterval  time.Duration
	LeaseRecoveryBatchSize         int
	UnknownReconciliationBatchSize int
}

// WorkerFacade 是 Notification 对外唯一的投递 Worker 生命周期入口。
type WorkerFacade interface {
	Name() string
	Start(context.Context) error
	Stop(context.Context) error
}

type workerFacade struct {
	operations WorkerOperations
	config     WorkerFacadeConfig
	clock      Clock
	logger     *slog.Logger

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func NewWorkerFacade(
	operations WorkerOperations,
	config WorkerFacadeConfig,
	clock Clock,
	logger *slog.Logger,
) (WorkerFacade, error) {
	if operations.Fanout == nil || operations.Delivery == nil ||
		operations.LeaseRecovery == nil || operations.UnknownReconciliation == nil ||
		clock == nil || strings.TrimSpace(config.WorkerID) == "" ||
		config.WorkerID != strings.TrimSpace(config.WorkerID) || len(config.WorkerID) > 100 ||
		config.FanoutInterval < time.Second || config.DeliveryInterval < time.Second ||
		config.LeaseRecoveryInterval < time.Second || config.UnknownReconciliationInterval < time.Second ||
		config.LeaseRecoveryBatchSize < 1 || config.LeaseRecoveryBatchSize > 1000 ||
		config.UnknownReconciliationBatchSize < 1 || config.UnknownReconciliationBatchSize > 1000 {
		return nil, ErrWorkerFacadeConfiguration
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &workerFacade{
		operations: operations, config: config, clock: clock, logger: logger,
		done: make(chan struct{}),
	}, nil
}

func (w *workerFacade) Name() string { return "notification-workers" }

func (w *workerFacade) Start(ctx context.Context) error {
	if w == nil || ctx == nil {
		return ErrWorkerFacadeConfiguration
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started {
		return errors.New("notification: worker facade has already started")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.started = true

	var workers sync.WaitGroup
	workers.Add(4)
	go func() {
		defer workers.Done()
		w.runPeriodic(runCtx, "fanout", w.config.FanoutInterval, func(ctx context.Context) error {
			return w.operations.Fanout(ctx, w.config.WorkerID+"/fanout")
		})
	}()
	go func() {
		defer workers.Done()
		w.runPeriodic(runCtx, "delivery", w.config.DeliveryInterval, func(ctx context.Context) error {
			return w.operations.Delivery(ctx, w.config.WorkerID+"/delivery")
		})
	}()
	go func() {
		defer workers.Done()
		w.runPeriodic(runCtx, "lease_recovery", w.config.LeaseRecoveryInterval, func(ctx context.Context) error {
			now, err := w.now()
			if err != nil {
				return err
			}
			return w.operations.LeaseRecovery(ctx, now, w.config.LeaseRecoveryBatchSize)
		})
	}()
	go func() {
		defer workers.Done()
		w.runUnknown(runCtx)
	}()
	go func() {
		workers.Wait()
		close(w.done)
	}()
	return nil
}

func (w *workerFacade) Stop(ctx context.Context) error {
	if w == nil || ctx == nil {
		return ErrWorkerFacadeConfiguration
	}
	w.mu.Lock()
	if !w.started {
		w.mu.Unlock()
		return nil
	}
	cancel := w.cancel
	done := w.done
	w.mu.Unlock()
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *workerFacade) runPeriodic(
	ctx context.Context,
	name string,
	interval time.Duration,
	operation func(context.Context) error,
) {
	w.runAndLog(ctx, name, operation)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runAndLog(ctx, name, operation)
		}
	}
}

func (w *workerFacade) runUnknown(ctx context.Context) {
	cursor := ""
	interval := w.config.UnknownReconciliationInterval
	w.runUnknownPage(ctx, &cursor)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runUnknownPage(ctx, &cursor)
		}
	}
}

func (w *workerFacade) runUnknownPage(ctx context.Context, cursor *string) {
	if ctx.Err() != nil {
		return
	}
	now, err := w.now()
	if err != nil {
		w.logger.Warn("Notification Worker 执行失败", "worker", "unknown_reconciliation", "error_type", fmt.Sprintf("%T", err))
		return
	}
	result, runErr := w.operations.UnknownReconciliation(
		ctx, *cursor, now, w.config.UnknownReconciliationBatchSize,
	)
	if result.NextCursor != "" {
		*cursor = result.NextCursor
	}
	if result.PageComplete {
		*cursor = ""
	} else if runErr == nil && result.NextCursor == "" {
		runErr = errors.New("notification: unknown reconciliation cursor did not advance")
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		w.logger.Warn("Notification Worker 执行失败", "worker", "unknown_reconciliation", "error_type", fmt.Sprintf("%T", runErr))
	}
}

func (w *workerFacade) runAndLog(ctx context.Context, name string, operation func(context.Context) error) {
	if ctx.Err() != nil {
		return
	}
	if err := operation(ctx); err != nil && !errors.Is(err, context.Canceled) {
		w.logger.Warn("Notification Worker 执行失败", "worker", name, "error_type", fmt.Sprintf("%T", err))
	}
}

func (w *workerFacade) now() (time.Time, error) {
	now := w.clock.Now()
	if now.IsZero() || now.Location() != time.UTC {
		return time.Time{}, fmt.Errorf("%w: clock must return UTC", ErrWorkerFacadeConfiguration)
	}
	return now.UTC().Truncate(time.Microsecond), nil
}
