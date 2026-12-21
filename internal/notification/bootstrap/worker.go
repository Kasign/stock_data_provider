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

var errWorkerFacadeConfiguration = errors.New("notification: worker facade configuration is invalid")

// workerFailureLogInterval 是同一 worker 重复同一错误时重新打日志的最小间隔。
// 没有它，持续失败（例如上下游 502）会按 tick 每秒刷一条 WARN，把真正需要
// 排查的信息淹没；错误内容变化时必须立即输出，不受此间隔限制。
const workerFailureLogInterval = time.Minute

// workerOperations 是 Notification 内部用例的窄适配面；Server 只持有 workerFacade 生命周期。
type workerOperations struct {
	Fanout                func(context.Context, string) error
	Delivery              func(context.Context, string) error
	LeaseRecovery         func(context.Context, time.Time, int) error
	UnknownReconciliation func(context.Context, string, time.Time, int) (unknownPageResult, error)
}

// unknownPageResult 将分页游标留在 Notification Worker 内部，不暴露 Delivery/Attempt 数据。
type unknownPageResult struct {
	NextCursor   string
	PageComplete bool
}

// workerFacadeConfig 定义四类 Notification Worker 的调度参数。
type workerFacadeConfig struct {
	WorkerID                       string
	FanoutInterval                 time.Duration
	DeliveryInterval               time.Duration
	LeaseRecoveryInterval          time.Duration
	UnknownReconciliationInterval  time.Duration
	LeaseRecoveryBatchSize         int
	UnknownReconciliationBatchSize int
}

type workerFacade struct {
	operations workerOperations
	config     workerFacadeConfig
	clock      Clock
	logger     *slog.Logger

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}

	// failures 记录每个 worker 当前的连续失败状态，用于节流重复日志。
	// 与生命周期锁分开，避免日志路径阻塞 Start/Stop。
	failureMu sync.Mutex
	failures  map[string]*workerFailureState
}

// workerFailureState 跟踪同一 worker 的连续失败：只有错误内容变化、
// 或距上次输出超过 workerFailureLogInterval 时才再次打日志。
type workerFailureState struct {
	lastMessage string
	lastLogged  time.Time
	consecutive int
}

func newWorkerFacade(
	operations workerOperations,
	config workerFacadeConfig,
	clock Clock,
	logger *slog.Logger,
) (*workerFacade, error) {
	if operations.Fanout == nil || operations.Delivery == nil ||
		operations.LeaseRecovery == nil || operations.UnknownReconciliation == nil ||
		clock == nil || strings.TrimSpace(config.WorkerID) == "" ||
		config.WorkerID != strings.TrimSpace(config.WorkerID) || len(config.WorkerID) > 100 ||
		config.FanoutInterval < time.Second || config.DeliveryInterval < time.Second ||
		config.LeaseRecoveryInterval < time.Second || config.UnknownReconciliationInterval < time.Second ||
		config.LeaseRecoveryBatchSize < 1 || config.LeaseRecoveryBatchSize > 1000 ||
		config.UnknownReconciliationBatchSize < 1 || config.UnknownReconciliationBatchSize > 1000 {
		return nil, errWorkerFacadeConfiguration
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
		return errWorkerFacadeConfiguration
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
		return errWorkerFacadeConfiguration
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
		w.logFailure("unknown_reconciliation", err)
		return
	}
	previousCursor := *cursor
	invalidCursor := false
	result, runErr := w.operations.UnknownReconciliation(
		ctx, previousCursor, now, w.config.UnknownReconciliationBatchSize,
	)
	if result.NextCursor != "" {
		if result.NextCursor <= previousCursor {
			invalidCursor = true
			runErr = errors.Join(runErr, errors.New("notification: unknown reconciliation cursor did not advance in ASCII binary order"))
		} else {
			*cursor = result.NextCursor
		}
	}
	if result.PageComplete && !invalidCursor {
		*cursor = ""
	} else if runErr == nil && result.NextCursor == "" {
		runErr = errors.New("notification: unknown reconciliation cursor did not advance")
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		w.logFailure("unknown_reconciliation", runErr)
		return
	}
	if runErr == nil {
		w.clearFailure("unknown_reconciliation")
	}
}

func (w *workerFacade) runAndLog(ctx context.Context, name string, operation func(context.Context) error) {
	if ctx.Err() != nil {
		return
	}
	err := operation(ctx)
	if err == nil {
		w.clearFailure(name)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	w.logFailure(name, err)
}

// logFailure 输出失败日志并做节流：首次失败与错误内容变化立即输出，
// 同一错误在 workerFailureLogInterval 内只输出一次，并带上累计失败次数。
func (w *workerFacade) logFailure(worker string, err error) {
	if err == nil {
		return
	}
	now := w.clock.Now().UTC()
	message := err.Error()

	w.failureMu.Lock()
	if w.failures == nil {
		w.failures = make(map[string]*workerFailureState)
	}
	state := w.failures[worker]
	if state == nil {
		state = &workerFailureState{}
		w.failures[worker] = state
	}
	if state.lastMessage != message {
		// 错误内容变化说明是另一个问题，重置计数并立即输出。
		state.consecutive = 0
		state.lastLogged = time.Time{}
	}
	state.consecutive++
	if !state.lastLogged.IsZero() && now.Sub(state.lastLogged) < workerFailureLogInterval {
		w.failureMu.Unlock()
		return
	}
	consecutive := state.consecutive
	state.lastMessage = message
	state.lastLogged = now
	w.failureMu.Unlock()

	w.logger.Warn("Notification Worker 执行失败", "worker", worker,
		"error", message, "consecutive_failures", consecutive)
}

// clearFailure 在 worker 恢复成功后清空失败状态，避免下一次失败沿用旧的节流窗口。
func (w *workerFacade) clearFailure(worker string) {
	w.failureMu.Lock()
	defer w.failureMu.Unlock()
	if w.failures != nil {
		delete(w.failures, worker)
	}
}

func (w *workerFacade) now() (time.Time, error) {
	now := w.clock.Now()
	if now.IsZero() || now.Location() != time.UTC {
		return time.Time{}, fmt.Errorf("%w: clock must return UTC", errWorkerFacadeConfiguration)
	}
	return now.UTC().Truncate(time.Microsecond), nil
}
