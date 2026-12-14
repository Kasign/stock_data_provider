package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

const (
	defaultFeedRefreshInterval = 15 * time.Minute
	feedRefreshTimeout         = 2 * time.Minute
)

type feedRefreshExecutor interface {
	Execute(context.Context, string, string, []string) (newsstage.FeedCollectionResult, error)
}

// FeedRefreshWorker refreshes configured feeds independently from Researchflow Runs.
type FeedRefreshWorker struct {
	executor     feedRefreshExecutor
	resourceRefs []string
	interval     time.Duration
	logger       *slog.Logger
	cancel       context.CancelFunc
	done         chan struct{}
	sequence     atomic.Uint64
}

func (c *ResearchflowCapabilities) NewFeedRefreshWorker(logger *slog.Logger) (*FeedRefreshWorker, error) {
	if c == nil || c.feedAdapter == nil || len(c.feedResourceRefs) == 0 {
		return nil, nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &FeedRefreshWorker{
		executor: c.feedAdapter, resourceRefs: append([]string(nil), c.feedResourceRefs...),
		interval: defaultFeedRefreshInterval, logger: logger, done: make(chan struct{}),
	}, nil
}

func (w *FeedRefreshWorker) Name() string { return "news-feed-refresh" }

func (w *FeedRefreshWorker) Start(ctx context.Context) error {
	if w == nil || ctx == nil || w.executor == nil || len(w.resourceRefs) == 0 || w.interval < time.Second {
		return errors.New("News Feed refresh worker is not configured")
	}
	if w.cancel != nil {
		return errors.New("News Feed refresh worker has already started")
	}
	runCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	go w.run(runCtx)
	return nil
}

func (w *FeedRefreshWorker) Stop(ctx context.Context) error {
	if w == nil || ctx == nil {
		return errors.New("News Feed refresh stop context is required")
	}
	if w.cancel == nil {
		return nil
	}
	w.cancel()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *FeedRefreshWorker) run(ctx context.Context) {
	defer close(w.done)
	w.runOnce(ctx)
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

func (w *FeedRefreshWorker) runOnce(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		return
	}
	runID := fmt.Sprintf("feed-refresh-%d-%d", time.Now().UTC().UnixNano(), w.sequence.Add(1))
	runCtx, cancel := context.WithTimeout(ctx, feedRefreshTimeout)
	defer cancel()
	result, err := w.executor.Execute(runCtx, runID, newsstage.CollectFeedsStageCode, append([]string(nil), w.resourceRefs...))
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			w.logger.Warn("News Feed 独立刷新失败", "error", err.Error())
		}
		return
	}
	w.logger.Info("News Feed 独立刷新完成",
		"run_id", runID,
		"output_type", result.OutputType,
		"retryable", result.Retryable,
		"reason_codes", result.ReasonCodes,
	)
}
