package bootstrap

import (
	"context"
	"testing"
	"time"
)

func validWorkerFacadeConfig() WorkerFacadeConfig {
	return WorkerFacadeConfig{
		WorkerID:                       "notification-test",
		FanoutInterval:                 time.Hour,
		DeliveryInterval:               time.Hour,
		LeaseRecoveryInterval:          time.Hour,
		UnknownReconciliationInterval:  time.Hour,
		LeaseRecoveryBatchSize:         25,
		UnknownReconciliationBatchSize: 25,
	}
}

func TestNewWorkerFacadeRequiresAllOperations(t *testing.T) {
	operations := WorkerOperations{
		Fanout:        func(context.Context, string) error { return nil },
		Delivery:      func(context.Context, string) error { return nil },
		LeaseRecovery: func(context.Context, time.Time, int) error { return nil },
	}
	if _, err := NewWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil); err == nil {
		t.Fatal("worker facade must require the unknown reconciliation operation")
	}
}

func TestWorkerFacadeStartsAndStopsAllFourWorkers(t *testing.T) {
	calls := make(chan string, 4)
	operations := WorkerOperations{
		Fanout: func(_ context.Context, workerID string) error {
			if workerID != "notification-test/fanout" {
				t.Errorf("unexpected fanout worker ID: %s", workerID)
			}
			calls <- "fanout"
			return nil
		},
		Delivery: func(_ context.Context, workerID string) error {
			if workerID != "notification-test/delivery" {
				t.Errorf("unexpected delivery worker ID: %s", workerID)
			}
			calls <- "delivery"
			return nil
		},
		LeaseRecovery: func(_ context.Context, now time.Time, limit int) error {
			if now.Location() != time.UTC || limit != 25 {
				t.Errorf("unexpected lease recovery input: now=%v limit=%d", now, limit)
			}
			calls <- "lease_recovery"
			return nil
		},
		UnknownReconciliation: func(_ context.Context, cursor string, now time.Time, limit int) (UnknownPageResult, error) {
			if cursor != "" || now.Location() != time.UTC || limit != 25 {
				t.Errorf("unexpected unknown reconciliation input: cursor=%q now=%v limit=%d", cursor, now, limit)
			}
			calls <- "unknown_reconciliation"
			return UnknownPageResult{PageComplete: true}, nil
		},
	}
	facade, err := NewWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := facade.Start(context.Background()); err != nil {
		t.Fatalf("start facade: %v", err)
	}

	seen := make(map[string]bool, 4)
	deadline := time.After(2 * time.Second)
	for len(seen) < 4 {
		select {
		case name := <-calls:
			seen[name] = true
		case <-deadline:
			t.Fatalf("not all four workers started: %v", seen)
		}
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := facade.Stop(stopCtx); err != nil {
		t.Fatalf("stop facade: %v", err)
	}
	if err := facade.Start(context.Background()); err == nil {
		t.Fatal("worker facade must not restart after stop")
	}
}
