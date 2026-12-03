package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

// RetentionConfig controls bounded News payload and evidence-snapshot cleanup.
type RetentionConfig struct {
	Interval  time.Duration
	BatchSize int
}

// RetentionWorker owns the News retention cleanup schedule and lifecycle.
type RetentionWorker struct {
	observationCleaner *newsapp.ObservationRetentionCleaner
	snapshotCleaner    *newsapp.EvidenceSnapshotRetentionCleaner
	config             RetentionConfig
	clock              platformtime.Clock
	logger             *slog.Logger
	cancel             context.CancelFunc
	done               chan struct{}
}

func NewRetentionWorker(
	repository *Repository,
	cfg RetentionConfig,
	logger *slog.Logger,
) (*RetentionWorker, error) {
	if repository == nil || repository.ports == nil {
		return nil, errors.New("News retention repository is required")
	}
	return newRetentionWorker(repository.ports, cfg, logger)
}

func newRetentionWorker(
	repository interface {
		newsapp.ObservationRetentionRepository
		newsapp.EvidenceSnapshotRetentionRepository
	},
	cfg RetentionConfig,
	logger *slog.Logger,
) (*RetentionWorker, error) {
	if repository == nil {
		return nil, errors.New("News retention repository is required")
	}
	observationCleaner, err := newsapp.NewObservationRetentionCleaner(repository)
	if err != nil {
		return nil, err
	}
	snapshotCleaner, err := newsapp.NewEvidenceSnapshotRetentionCleaner(repository)
	if err != nil {
		return nil, err
	}
	if cfg.Interval < time.Second || cfg.Interval > 24*time.Hour || cfg.BatchSize < 1 || cfg.BatchSize > 1000 {
		return nil, errors.New("News retention configuration is invalid")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RetentionWorker{
		observationCleaner: observationCleaner,
		snapshotCleaner:    snapshotCleaner,
		config:             cfg,
		clock:              platformtime.SystemClock{},
		logger:             logger,
		done:               make(chan struct{}),
	}, nil
}

func (c *RetentionWorker) Name() string { return "news-retention-cleaner" }

func (c *RetentionWorker) Start(ctx context.Context) error {
	if c == nil || ctx == nil || c.observationCleaner == nil || c.snapshotCleaner == nil {
		return errors.New("News retention component is not configured")
	}
	if c.cancel != nil {
		return errors.New("News retention component has already started")
	}
	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	go c.run(runCtx)
	return nil
}

func (c *RetentionWorker) Stop(ctx context.Context) error {
	if c == nil || ctx == nil {
		return errors.New("News retention stop context is required")
	}
	if c.cancel == nil {
		return nil
	}
	c.cancel()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *RetentionWorker) run(ctx context.Context) {
	defer close(c.done)
	c.runOnce(ctx)
	ticker := time.NewTicker(c.config.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.runOnce(ctx)
		}
	}
}

func (c *RetentionWorker) runOnce(ctx context.Context) {
	now := c.clock.Now().UTC()
	observation, observationErr := c.observationCleaner.Execute(ctx, now, c.config.BatchSize)
	if observationErr != nil && !errors.Is(observationErr, context.Canceled) {
		c.logger.Warn("News Observation 保留期清理失败", "error", observationErr.Error())
	}
	snapshots, snapshotErr := c.snapshotCleaner.Execute(ctx, now, c.config.BatchSize)
	if snapshotErr != nil && !errors.Is(snapshotErr, context.Canceled) {
		c.logger.Warn("News Evidence Snapshot 清理失败", "error", snapshotErr.Error())
	}
	if observationErr == nil && snapshotErr == nil &&
		(observation.Purged > 0 || observation.EvidencePurged > 0 || snapshots > 0) {
		c.logger.Info("News 保留期清理完成",
			"observation_payloads", observation.Purged,
			"availability_evidence_payloads", observation.EvidencePurged,
			"evidence_snapshots", snapshots,
		)
	}
}
