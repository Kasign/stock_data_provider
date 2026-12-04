package bootstrap

import (
	"context"
	"testing"
	"time"
)

func validWorkerFacadeConfig() workerFacadeConfig {
	return workerFacadeConfig{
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
	operations := workerOperations{
		Fanout:        func(context.Context, string) error { return nil },
		Delivery:      func(context.Context, string) error { return nil },
		LeaseRecovery: func(context.Context, time.Time, int) error { return nil },
	}
	if _, err := newWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil); err == nil {
		t.Fatal("worker facade must require the unknown reconciliation operation")
	}
}

func TestWorkerFacadeStartsAndStopsAllFourWorkers(t *testing.T) {
	calls := make(chan string, 4)
	operations := workerOperations{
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
		UnknownReconciliation: func(_ context.Context, cursor string, now time.Time, limit int) (unknownPageResult, error) {
			if cursor != "" || now.Location() != time.UTC || limit != 25 {
				t.Errorf("unexpected unknown reconciliation input: cursor=%q now=%v limit=%d", cursor, now, limit)
			}
			calls <- "unknown_reconciliation"
			return unknownPageResult{PageComplete: true}, nil
		},
	}
	facade, err := newWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil)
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


func TestUnknownWorkerCursorAdvancesAndResetsOnlyOnCompletePage(t *testing.T) {
	calls := 0
	operations := workerOperations{
		Fanout:        func(context.Context, string) error { return nil },
		Delivery:      func(context.Context, string) error { return nil },
		LeaseRecovery: func(context.Context, time.Time, int) error { return nil },
		UnknownReconciliation: func(_ context.Context, cursor string, _ time.Time, _ int) (unknownPageResult, error) {
			calls++
			switch calls {
			case 1:
				if cursor != "" {
					t.Fatalf("first cursor = %q, want empty", cursor)
				}
				return unknownPageResult{NextCursor: "delivery-001"}, nil
			case 2:
				if cursor != "delivery-001" {
					t.Fatalf("second cursor = %q", cursor)
				}
				return unknownPageResult{NextCursor: "delivery-002"}, nil
			default:
				if cursor != "delivery-002" {
					t.Fatalf("third cursor = %q", cursor)
				}
				return unknownPageResult{PageComplete: true}, nil
			}
		},
	}
	facade, err := newWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cursor := ""
	facade.runUnknownPage(context.Background(), &cursor)
	if cursor != "delivery-001" {
		t.Fatalf("cursor after first page = %q", cursor)
	}
	facade.runUnknownPage(context.Background(), &cursor)
	if cursor != "delivery-002" {
		t.Fatalf("cursor after second page = %q", cursor)
	}
	facade.runUnknownPage(context.Background(), &cursor)
	if cursor != "" {
		t.Fatalf("cursor after completed scan = %q, want empty", cursor)
	}
}

func TestUnknownWorkerRejectsNonAdvancingCursor(t *testing.T) {
	operations := workerOperations{
		Fanout:        func(context.Context, string) error { return nil },
		Delivery:      func(context.Context, string) error { return nil },
		LeaseRecovery: func(context.Context, time.Time, int) error { return nil },
		UnknownReconciliation: func(_ context.Context, _ string, _ time.Time, _ int) (unknownPageResult, error) {
			return unknownPageResult{NextCursor: "delivery-001", PageComplete: true}, nil
		},
	}
	facade, err := newWorkerFacade(operations, validWorkerFacadeConfig(), testClock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cursor := "delivery-001"
	facade.runUnknownPage(context.Background(), &cursor)
	if cursor != "delivery-001" {
		t.Fatalf("invalid cursor must not reset or move scan position, got %q", cursor)
	}
}
