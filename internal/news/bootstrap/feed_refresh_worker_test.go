package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

type feedRefreshExecutorStub struct {
	mu     sync.Mutex
	calls  int
	err    error
	called chan struct{}
}

func (s *feedRefreshExecutorStub) Execute(_ context.Context, runID, stageCode string, refs []string) (newsstage.FeedCollectionResult, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	if s.called != nil {
		select {
		case s.called <- struct{}{}:
		default:
		}
	}
	if runID == "" || stageCode != newsstage.CollectFeedsStageCode || len(refs) != 1 || refs[0] != "source/endpoint" {
		return newsstage.FeedCollectionResult{}, errors.New("unexpected feed refresh request")
	}
	return newsstage.FeedCollectionResult{OutputType: "news.feed_collection"}, s.err
}

func TestFeedRefreshWorkerRefreshesImmediatelyAndStops(t *testing.T) {
	executor := &feedRefreshExecutorStub{called: make(chan struct{}, 1)}
	worker := &FeedRefreshWorker{
		executor: executor, resourceRefs: []string{"source/endpoint"},
		interval: time.Hour, logger: slog.New(slog.NewTextHandler(discardWriter{}, nil)), done: make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-executor.called:
	case <-time.After(time.Second):
		t.Fatal("worker did not perform its initial refresh")
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
	defer stopCancel()
	if err := worker.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	executor.mu.Lock()
	calls := executor.calls
	executor.mu.Unlock()
	if calls != 1 {
		t.Fatalf("refresh calls = %d, want 1", calls)
	}
}

func TestFeedRefreshWorkerNoSourcesIsNotCreated(t *testing.T) {
	worker, err := (&ResearchflowCapabilities{}).NewFeedRefreshWorker(nil)
	if err != nil {
		t.Fatal(err)
	}
	if worker != nil {
		t.Fatalf("worker = %#v, want nil when no Feed sources are configured", worker)
	}
}

type discardWriter struct{}

func (discardWriter) Write(value []byte) (int, error) { return len(value), nil }
