package bootstrap

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// OutboxMessage is the stable delivery DTO consumed by the Notification adapter.
type OutboxMessage struct {
	Ref                string
	RunRef             string
	EventType          string
	SchemaVersion      string
	IdempotencyKey     string
	CorrelationID      string
	PayloadFingerprint string
	Payload            string
	CreatedAt          time.Time
	AttemptCount       uint32
	LeaseGeneration    uint64
}

// OutboxPublisher receives immutable Researchflow Outbox messages.
type OutboxPublisher interface {
	Publish(context.Context, OutboxMessage) error
}

// OutboxDispatchConfig configures Researchflow-owned Outbox claiming and retries.
type OutboxDispatchConfig struct {
	WorkerID       string
	BatchSize      int
	MaxConcurrency int
	LeaseDuration  time.Duration
	PublishTimeout time.Duration
}

// OutboxDispatchResult reports one dispatch batch without exposing Application types.
type OutboxDispatchResult struct {
	Claimed   int
	Published int
	Retried   int
	Stale     int
}

// OutboxDispatchPort is the only execution surface exposed to the Server lifecycle owner.
type OutboxDispatchPort interface {
	DispatchBatch(context.Context) (OutboxDispatchResult, error)
}

type outboxPublisherAdapter struct {
	next OutboxPublisher
}

func (a outboxPublisherAdapter) Publish(ctx context.Context, message application.OutboxMessage) error {
	if a.next == nil {
		return errors.New("Researchflow Outbox Publisher is unavailable")
	}
	return a.next.Publish(ctx, OutboxMessage{
		Ref: message.Ref, RunRef: message.RunRef, EventType: message.EventType,
		SchemaVersion: message.SchemaVersion, IdempotencyKey: message.IdempotencyKey,
		CorrelationID: message.CorrelationID, PayloadFingerprint: message.PayloadFingerprint,
		Payload: message.Payload, CreatedAt: message.CreatedAt,
		AttemptCount: message.AttemptCount, LeaseGeneration: message.LeaseGeneration,
	})
}

type outboxDispatcher struct {
	next *application.OutboxDispatcher
}

func (d outboxDispatcher) DispatchBatch(ctx context.Context) (OutboxDispatchResult, error) {
	if d.next == nil {
		return OutboxDispatchResult{}, errors.New("Researchflow Outbox Dispatcher is unavailable")
	}
	result, err := d.next.DispatchBatch(ctx)
	return OutboxDispatchResult{
		Claimed: result.Claimed, Published: result.Published,
		Retried: result.Retried, Stale: result.Stale,
	}, err
}

// NewOutboxDispatcher constructs the Researchflow-owned Dispatcher over private persistence.
func (p *Persistence) NewOutboxDispatcher(
	publisher OutboxPublisher,
	config OutboxDispatchConfig,
) (OutboxDispatchPort, error) {
	if p == nil || p.runs == nil || publisher == nil {
		return nil, errors.New("Researchflow Outbox Dispatcher requires Persistence and Publisher")
	}
	dispatcher, err := application.NewOutboxDispatcher(p.runs, outboxPublisherAdapter{next: publisher}, application.OutboxDispatcherConfig{
		WorkerID: config.WorkerID, BatchSize: config.BatchSize,
		MaxConcurrency: config.MaxConcurrency, LeaseDuration: config.LeaseDuration,
		PublishTimeout: config.PublishTimeout,
	})
	if err != nil {
		return nil, err
	}
	return outboxDispatcher{next: dispatcher}, nil
}
