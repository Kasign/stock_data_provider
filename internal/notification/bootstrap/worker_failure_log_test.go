package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// 现场证据：delivery worker 每秒打一条 `Notification Worker 执行失败`，
// 只有 error_type、没有 error 内容，日志被完全淹没且无法归因。
// 这组测试固定住两条要求：失败必须带真实错误文本；同一错误重复失败必须节流。

type mutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func newMutableClock(now time.Time) *mutableClock {
	return &mutableClock{now: now}
}

func (c *mutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mutableClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

func noopWorkerOperations() workerOperations {
	return workerOperations{
		Fanout:        func(context.Context, string) error { return nil },
		Delivery:      func(context.Context, string) error { return nil },
		LeaseRecovery: func(context.Context, time.Time, int) error { return nil },
		UnknownReconciliation: func(context.Context, string, time.Time, int) (unknownPageResult, error) {
			return unknownPageResult{PageComplete: true}, nil
		},
	}
}

func countWorkerFailureLogs(output string) int {
	count := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "Notification Worker 执行失败") {
			count++
		}
	}
	return count
}

func TestWorkerFailureLogCarriesErrorAndThrottlesRepeats(t *testing.T) {
	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	clock := newMutableClock(time.Date(2026, 12, 5, 13, 11, 0, 0, time.UTC))
	facade, err := newWorkerFacade(noopWorkerOperations(), validWorkerFacadeConfig(), clock, logger)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("notification delivery: channel webhook returned 502")
	failing := func(context.Context) error { return failure }

	for i := 0; i < 5; i++ {
		facade.runAndLog(context.Background(), "delivery", failing)
	}
	if got := countWorkerFailureLogs(logged.String()); got != 1 {
		t.Fatalf("same failure logged %d times within one interval, want 1: %s", got, logged.String())
	}
	if !strings.Contains(logged.String(), "channel webhook returned 502") {
		t.Fatalf("failure log dropped the real error text: %s", logged.String())
	}
	if !strings.Contains(logged.String(), "consecutive_failures=1") {
		t.Fatalf("failure log is missing the consecutive counter: %s", logged.String())
	}

	// 超过节流窗口后必须再报一次，并带上累计失败次数。
	clock.Advance(workerFailureLogInterval + time.Second)
	facade.runAndLog(context.Background(), "delivery", failing)
	if got := countWorkerFailureLogs(logged.String()); got != 2 {
		t.Fatalf("failure was not re-logged after the throttle window: %d logs", got)
	}
	if !strings.Contains(logged.String(), "consecutive_failures=6") {
		t.Fatalf("re-logged failure lost the accumulated count: %s", logged.String())
	}

	// 错误内容变化说明是另一个问题，必须立即输出，不能继续压着。
	facade.runAndLog(context.Background(), "delivery", func(context.Context) error {
		return errors.New("notification delivery: token expired")
	})
	if got := countWorkerFailureLogs(logged.String()); got != 3 {
		t.Fatalf("a new failure was throttled away: %d logs", got)
	}
	if !strings.Contains(logged.String(), "consecutive_failures=1") {
		t.Fatalf("new failure should restart its own counter: %s", logged.String())
	}

	// 恢复成功后再失败，必须重新计数，不能沿用旧状态。
	facade.runAndLog(context.Background(), "delivery", func(context.Context) error { return nil })
	facade.runAndLog(context.Background(), "delivery", failing)
	if got := countWorkerFailureLogs(logged.String()); got != 4 {
		t.Fatalf("failure after recovery was suppressed: %d logs", got)
	}
}

func TestWorkerFailureThrottleIsPerWorker(t *testing.T) {
	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	clock := newMutableClock(time.Date(2026, 12, 5, 13, 11, 0, 0, time.UTC))
	facade, err := newWorkerFacade(noopWorkerOperations(), validWorkerFacadeConfig(), clock, logger)
	if err != nil {
		t.Fatal(err)
	}
	failing := func(context.Context) error { return errors.New("boom") }
	facade.runAndLog(context.Background(), "delivery", failing)
	facade.runAndLog(context.Background(), "fanout", failing)
	if got := countWorkerFailureLogs(logged.String()); got != 2 {
		t.Fatalf("one worker's throttle suppressed another worker: %d logs", got)
	}
}

func TestWorkerFailureLogSkipsCancellation(t *testing.T) {
	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	clock := newMutableClock(time.Date(2026, 12, 5, 13, 11, 0, 0, time.UTC))
	facade, err := newWorkerFacade(noopWorkerOperations(), validWorkerFacadeConfig(), clock, logger)
	if err != nil {
		t.Fatal(err)
	}
	facade.runAndLog(context.Background(), "delivery", func(context.Context) error {
		return context.Canceled
	})
	if got := countWorkerFailureLogs(logged.String()); got != 0 {
		t.Fatalf("shutdown cancellation must not be logged as a failure: %s", logged.String())
	}
}
