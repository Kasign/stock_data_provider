package bootstrap

import (
	"context"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
)

type newsRetentionTestRepository struct {
	observationCalls int
	snapshotCalls    int
	observationNow   time.Time
	snapshotNow      time.Time
	observationLimit int
	snapshotLimit    int
}

func (r *newsRetentionTestRepository) PurgeExpiredObservationPayloads(
	_ context.Context, now time.Time, limit int,
) (newsapp.ObservationPayloadPurgeResult, error) {
	r.observationCalls++
	r.observationNow = now
	r.observationLimit = limit
	return newsapp.ObservationPayloadPurgeResult{Scanned: 2, Purged: 2, EvidenceScanned: 1, EvidencePurged: 1}, nil
}

func (r *newsRetentionTestRepository) DeleteExpiredEvidenceSnapshots(
	_ context.Context, now time.Time, limit int,
) (int64, error) {
	r.snapshotCalls++
	r.snapshotNow = now
	r.snapshotLimit = limit
	return 3, nil
}

type newsRetentionTestClock struct{ now time.Time }

func (c newsRetentionTestClock) Now() time.Time { return c.now }

func TestRetentionWorkerRunsBothCleanersWithBoundedBatch(t *testing.T) {
	repository := &newsRetentionTestRepository{}
	worker, err := newRetentionWorker(repository, RetentionConfig{Interval: time.Minute, BatchSize: 25}, nil)
	if err != nil {
		t.Fatalf("NewRetentionWorker() error = %v", err)
	}
	now := time.Date(2026, 11, 18, 12, 30, 0, 123456789, time.FixedZone("UTC+8", 8*60*60))
	worker.clock = newsRetentionTestClock{now: now}
	worker.runOnce(context.Background())
	wantNow := now.UTC()
	if repository.observationCalls != 1 || repository.snapshotCalls != 1 {
		t.Fatalf("cleaner calls = observation:%d snapshot:%d, want 1 each", repository.observationCalls, repository.snapshotCalls)
	}
	if !repository.observationNow.Equal(wantNow) || !repository.snapshotNow.Equal(wantNow) {
		t.Fatalf("cleaner times = observation:%s snapshot:%s, want UTC %s", repository.observationNow, repository.snapshotNow, wantNow)
	}
	if repository.observationLimit != 25 || repository.snapshotLimit != 25 {
		t.Fatalf("cleaner limits = observation:%d snapshot:%d, want 25 each", repository.observationLimit, repository.snapshotLimit)
	}
}

type newsRetentionLifecycleRepository struct {
	observationCalled chan struct{}
	snapshotCalled    chan struct{}
}

func (r *newsRetentionLifecycleRepository) PurgeExpiredObservationPayloads(
	_ context.Context, _ time.Time, _ int,
) (newsapp.ObservationPayloadPurgeResult, error) {
	select {
	case r.observationCalled <- struct{}{}:
	default:
	}
	return newsapp.ObservationPayloadPurgeResult{}, nil
}
func (r *newsRetentionLifecycleRepository) DeleteExpiredEvidenceSnapshots(
	_ context.Context, _ time.Time, _ int,
) (int64, error) {
	select {
	case r.snapshotCalled <- struct{}{}:
	default:
	}
	return 0, nil
}

func TestRetentionWorkerLifecycleStopsCleanly(t *testing.T) {
	repository := &newsRetentionLifecycleRepository{
		observationCalled: make(chan struct{}, 1), snapshotCalled: make(chan struct{}, 1),
	}
	worker, err := NewRetentionWorker(repository, RetentionConfig{Interval: time.Hour, BatchSize: 10}, nil)
	if err != nil {
		t.Fatalf("NewRetentionWorker() error = %v", err)
	}
	if err := worker.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	for name, called := range map[string]<-chan struct{}{"observation": repository.observationCalled, "snapshot": repository.snapshotCalled} {
		select {
		case <-called:
		case <-time.After(time.Second):
			t.Fatalf("%s cleaner was not executed on startup", name)
		}
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := worker.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	select {
	case <-worker.done:
	default:
		t.Fatal("retention worker goroutine is still running after Stop()")
	}
}

func TestNewRetentionWorkerRejectsInvalidConfiguration(t *testing.T) {
	repository := &newsRetentionTestRepository{}
	cases := []RetentionConfig{
		{Interval: time.Second - 1, BatchSize: 1},
		{Interval: 24*time.Hour + 1, BatchSize: 1},
		{Interval: time.Second, BatchSize: 0},
		{Interval: time.Second, BatchSize: 1001},
	}
	for _, cfg := range cases {
		if _, err := NewRetentionWorker(repository, cfg, nil); err == nil {
			t.Fatalf("NewRetentionWorker accepted invalid config: %+v", cfg)
		}
	}
	if _, err := newRetentionWorker(nil, RetentionConfig{Interval: time.Minute, BatchSize: 10}, nil); err == nil {
		t.Fatal("NewRetentionWorker accepted a nil repository")
	}
}
