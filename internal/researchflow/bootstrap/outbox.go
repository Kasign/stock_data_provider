package bootstrap

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// TerminalOutboxEvent is the validated event contract delivered to cross-module consumers.
type TerminalOutboxEvent struct {
	Ref            string
	RunRef         string
	EventType      string
	SchemaVersion  string
	IdempotencyKey string
	CorrelationID  string
	Payload        TerminalOutboxPayload
	CreatedAt      time.Time
}

// OutboxPublisher receives only validated terminal-event data, not lease or storage metadata.
type OutboxPublisher interface {
	Publish(context.Context, TerminalOutboxEvent) error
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
	payload, err := application.ValidateTerminalOutboxMessage(message)
	if err != nil {
		return err
	}
	return a.next.Publish(ctx, TerminalOutboxEvent{
		Ref: message.Ref, RunRef: message.RunRef, EventType: message.EventType,
		SchemaVersion: message.SchemaVersion, IdempotencyKey: message.IdempotencyKey,
		CorrelationID: message.CorrelationID,
		Payload: TerminalOutboxPayload{
			SourceEventRef: payload.SourceEventRef, RunRef: payload.RunRef, Status: payload.Status,
			TerminationReason: payload.TerminationReason, SystemAsOf: payload.SystemAsOf,
			FinishedAt: payload.FinishedAt, ResultSummaryRef: payload.ResultSummaryRef,
			TemplateRef: payload.TemplateRef, TemplateVersion: payload.TemplateVersion,
		},
		CreatedAt: message.CreatedAt,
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
