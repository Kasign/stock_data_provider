package bootstrap

import (
	"context"
	"sync"
	"testing"
	"time"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

type dailyBarsSnapshotCreatorStub struct {
	mu       sync.Mutex
	calls    int
	requests []quantcontract.SnapshotCreateRequest
}

func (stub *dailyBarsSnapshotCreatorStub) CreateDailyBarsCloseSeriesSnapshot(
	_ context.Context,
	request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.calls++
	stub.requests = append(stub.requests, request)
	return quantcontract.SnapshotReferences{
		SnapshotRef:      "snapshot:" + string(rune('0'+stub.calls)),
		AuthorizationRef: "authorization:" + string(rune('0'+stub.calls)),
	}, nil
}

func TestRunScopedDailyBarsSnapshotCreatorReusesIdenticalSnapshotWithinRun(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time {
		return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	})
	systemAsOf := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	wide := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-09-01", EndDate: "2026-12-10",
		Limit: 1000, SystemAsOf: systemAsOf, AllowedProviderCodes: []string{"eastmoney", "tushare"},
	}
	narrow := wide
	narrow.StartDate = "2026-10-01"
	narrow.EndDate = "2026-11-30"
	narrow.Limit = 61

	first, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), wide)
	if err != nil {
		t.Fatalf("create wide snapshot: %v", err)
	}
	second, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), wide)
	if err != nil {
		t.Fatalf("reuse identical snapshot: %v", err)
	}
	if base.calls != 1 || first != second {
		t.Fatalf("identical requests in one Run must reuse the same authorized references: calls=%d first=%+v second=%+v", base.calls, first, second)
	}
}
}


func TestRunScopedDailyBarsSnapshotCreatorDoesNotReuseWiderWindowForNarrowStage(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time {
		return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	})
	systemAsOf := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	wide := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-09-01", EndDate: "2026-12-10",
		Limit: 1000, SystemAsOf: systemAsOf, AllowedProviderCodes: []string{"eastmoney", "tushare"},
	}
	narrow := wide
	narrow.StartDate = "2026-10-01"
	narrow.EndDate = "2026-11-30"
	narrow.Limit = 61

	first, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-window"), wide)
	if err != nil {
		t.Fatal(err)
	}
	second, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-window"), narrow)
	if err != nil {
		t.Fatal(err)
	}
	if base.calls != 2 || first == second {
		t.Fatalf("different Stage windows must keep distinct PIT snapshots: calls=%d first=%+v second=%+v", base.calls, first, second)
	}
}

func TestRunScopedDailyBarsSnapshotCreatorDoesNotReuseAcrossRunsOrIncompatiblePIT(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time {
		return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	})
	request := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-12-10",
		Limit: 61, SystemAsOf: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		AllowedProviderCodes: []string{"eastmoney"},
	}
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), request); err != nil {
		t.Fatal(err)
	}
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-b"), request); err != nil {
		t.Fatal(err)
	}
	otherPIT := request
	otherPIT.SystemAsOf = otherPIT.SystemAsOf.Add(24 * time.Hour)
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), otherPIT); err != nil {
		t.Fatal(err)
	}
	if base.calls != 3 {
		t.Fatalf("different Run or SystemAsOf must not share a snapshot, calls=%d want=3", base.calls)
	}
}

func TestRunScopedDailyBarsSnapshotCreatorDoesNotReuseSnapshotThatCannotCoverRequest(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time {
		return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	})
	request := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-30",
		Limit: 61, SystemAsOf: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		AllowedProviderCodes: []string{"eastmoney"},
	}
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), request); err != nil {
		t.Fatal(err)
	}
	needsMore := request
	needsMore.StartDate = "2026-09-01"
	needsMore.Limit = 100
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), needsMore); err != nil {
		t.Fatal(err)
	}
	if base.calls != 2 {
		t.Fatalf("a cached snapshot that does not cover the requested window must not be reused, calls=%d want=2", base.calls)
	}
}

func TestRunScopedDailyBarsSnapshotCreatorExpiresOldRunEntries(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time { return now })
	request := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-12-10",
		Limit: 61, SystemAsOf: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		AllowedProviderCodes: []string{"eastmoney"},
	}
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), request); err != nil {
		t.Fatal(err)
	}
	now = now.Add(3 * time.Hour)
	if _, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-a"), request); err != nil {
		t.Fatal(err)
	}
	if base.calls != 2 {
		t.Fatalf("expired Run cache must not be reused, calls=%d want=2", base.calls)
	}
}

func TestRunScopedDailyBarsSnapshotCreatorSerializesConcurrentCompatibleRequests(t *testing.T) {
	base := &dailyBarsSnapshotCreatorStub{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time {
		return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	})
	request := quantcontract.SnapshotCreateRequest{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-12-10",
		Limit: 1000, SystemAsOf: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		AllowedProviderCodes: []string{"eastmoney"},
	}
	const callers = 12
	var wait sync.WaitGroup
	errors := make(chan error, callers)
	results := make(chan quantcontract.SnapshotReferences, callers)
	for i := 0; i < callers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			refs, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), "run-concurrent"), request)
			if err != nil {
				errors <- err
				return
			}
			results <- refs
		}()
	}
	wait.Wait()
	close(errors)
	close(results)
	for err := range errors {
		t.Errorf("CreateDailyBarsCloseSeriesSnapshot() error = %v", err)
	}
	var first quantcontract.SnapshotReferences
	for refs := range results {
		if first.SnapshotRef == "" {
			first = refs
			continue
		}
		if refs != first {
			t.Fatalf("concurrent compatible requests received different references: first=%+v got=%+v", first, refs)
		}
	}
	if base.calls != 1 {
		t.Fatalf("concurrent compatible requests must create one Data Snapshot, calls=%d want=1", base.calls)
	}
}
