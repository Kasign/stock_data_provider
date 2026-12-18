// Package relay contains Server-owned cross-module delivery components.
package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	notificationerrors "example.com/stock-analysis-flow/internal/notification/errors"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

type ResearchflowNotificationConfig struct {
	WorkerID       string
	BatchSize      int
	PollInterval   time.Duration
	LeaseDuration  time.Duration
	PublishTimeout time.Duration
}

type researchflowEventReceiver interface {
	Receive(context.Context, []byte) error
}

type researchflowNotificationPublisher struct {
	receiver researchflowEventReceiver
}

type researchflowPublishError struct {
	code string
	err  error
}

func (e *researchflowPublishError) Error() string {
	if e == nil || e.err == nil {
		return "Researchflow Notification publish failed"
	}
	return e.err.Error()
}

func (e *researchflowPublishError) Unwrap() error { return e.err }
func (e *researchflowPublishError) Code() string  { return e.code }

func (p researchflowNotificationPublisher) Publish(ctx context.Context, message researchflowbootstrap.TerminalOutboxEvent) error {
	if p.receiver == nil || ctx == nil {
		return &researchflowPublishError{code: "notification_event_invalid", err: errors.New("Researchflow Notification Publisher is not configured")}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	publishedAt := message.CreatedAt.UTC()
	payload, err := json.Marshal(message.Payload)
	if err != nil {
		return &researchflowPublishError{code: "notification_event_invalid", err: fmt.Errorf("encode validated Researchflow terminal payload: %w", err)}
	}
	envelope := notificationbootstrap.EventEnvelope{
		EventID: message.Ref, EventType: message.EventType,
		SchemaVersion: message.SchemaVersion, SourceModule: "researchflow",
		OccurredAt:  message.Payload.FinishedAt,
		PublishedAt: publishedAt.Format(time.RFC3339Nano),
		SubjectRef:  message.RunRef, IdempotencyKey: message.IdempotencyKey,
		CorrelationID: message.CorrelationID, Payload: json.RawMessage(payload),
	}
	envelope.PayloadFingerprint, err = envelope.CalculatePayloadFingerprint()
	if err != nil {
		return &researchflowPublishError{code: "notification_event_invalid", err: fmt.Errorf("calculate Notification envelope fingerprint: %w", err)}
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return &researchflowPublishError{code: "notification_event_invalid", err: fmt.Errorf("encode Notification envelope: %w", err)}
	}
	if err := p.receiver.Receive(ctx, raw); err != nil {
		var publishErr *researchflowPublishError
		if errors.As(err, &publishErr) {
			return err
		}
		if notificationerrors.IsPermanentEventError(err) {
			return &researchflowPublishError{code: "notification_event_invalid", err: fmt.Errorf("Notification rejected Researchflow terminal event: %w", err)}
		}
		return &researchflowPublishError{code: "notification_receive_unavailable", err: fmt.Errorf("Notification Inbox acceptance is unavailable: %w", err)}
	}
	return nil
}

func NewResearchflowNotificationPublisher(receiver researchflowEventReceiver) researchflowbootstrap.OutboxPublisher {
	return researchflowNotificationPublisher{receiver: receiver}
}

type ResearchflowNotificationRelay struct {
	dispatcher researchflowbootstrap.OutboxDispatchPort
	config     ResearchflowNotificationConfig
	logger     *slog.Logger

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func NewResearchflowNotificationRelay(
	dispatcher researchflowbootstrap.OutboxDispatchPort,
	config ResearchflowNotificationConfig,
	logger *slog.Logger,
) (*ResearchflowNotificationRelay, error) {
	if dispatcher == nil {
		return nil, errors.New("Researchflow Notification relay dispatcher is required")
	}
	if strings.TrimSpace(config.WorkerID) == "" || len(config.WorkerID) > 128 ||
		config.BatchSize < 1 || config.BatchSize > 100 ||
		config.PollInterval < 10*time.Millisecond || config.PollInterval > time.Minute ||
		config.LeaseDuration < time.Second || config.LeaseDuration > 5*time.Minute ||
		config.PublishTimeout <= 0 || config.PublishTimeout >= config.LeaseDuration {
		return nil, errors.New("Researchflow Notification relay configuration is invalid")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &ResearchflowNotificationRelay{dispatcher: dispatcher, config: config, logger: logger}, nil
}

func (r *ResearchflowNotificationRelay) Name() string {
	return "researchflow-notification-outbox-relay"
}

func (r *ResearchflowNotificationRelay) Start(ctx context.Context) error {
	if r == nil || ctx == nil {
		return errors.New("Researchflow Notification relay and start context are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil || r.done != nil {
		return errors.New("Researchflow Notification relay has already been started")
	}
	workerCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.cancel = cancel
	r.done = make(chan struct{})
	go func() {
		defer close(r.done)
		r.run(workerCtx)
	}()
	return nil
}

func (r *ResearchflowNotificationRelay) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("Researchflow Notification relay stop context is required")
	}
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel == nil || done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *ResearchflowNotificationRelay) run(ctx context.Context) {
	ticker := time.NewTicker(r.config.PollInterval)
	defer ticker.Stop()
	for {
		if _, err := r.ProcessOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.logger.Error("Researchflow Notification relay batch failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *ResearchflowNotificationRelay) ProcessOnce(ctx context.Context) (researchflowbootstrap.OutboxDispatchResult, error) {
	if r == nil || r.dispatcher == nil || ctx == nil {
		return researchflowbootstrap.OutboxDispatchResult{}, errors.New("Researchflow Notification relay is not configured")
	}
	return r.dispatcher.DispatchBatch(ctx)
}
