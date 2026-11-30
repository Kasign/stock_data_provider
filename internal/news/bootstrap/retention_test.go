package bootstrap

import (
	"context"
	"log/slog"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
)

func TestNewRetentionWorkerRejectsInvalidConfiguration(t *testing.T) {
	repository := retentionRepositoryStub{}
	cases := []RetentionConfig{
		{Interval: time.Second - 1, BatchSize: 1},
		{Interval: 24*time.Hour + 1, BatchSize: 1},
		{Interval: time.Second, BatchSize: 0},
		{Interval: time.Second, BatchSize: 1001},
	}
	for _, cfg := range cases {
		if _, err := NewRetentionWorker(repository, cfg, slog.Default()); err == nil {
			t.Fatalf("NewRetentionWorker accepted invalid config: %+v", cfg)
		}
	}
}

func TestNewRetentionWorkerRequiresRepository(t *testing.T) {
	if _, err := NewRetentionWorker(nil, RetentionConfig{Interval: time.Minute, BatchSize: 10}, nil); err == nil {
		t.Fatal("NewRetentionWorker accepted a nil repository")
	}
}

type retentionRepositoryStub struct{}

func (retentionRepositoryStub) PurgeExpiredObservationPayloads(_ context.Context, _ time.Time, _ int) (newsapp.ObservationPayloadPurgeResult, error) {
	return newsapp.ObservationPayloadPurgeResult{}, nil
}
func (retentionRepositoryStub) DeleteExpiredEvidenceSnapshots(_ context.Context, _ time.Time, _ int) (int64, error) {
	return 0, nil
}
