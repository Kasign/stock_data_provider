package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

var (
	ErrDeliveryWorkerConfiguration = errors.New("notification: delivery worker configuration is invalid")
	ErrDeliveryWorkerClaimInvalid  = errors.New("notification: delivery worker received an invalid claim")
	ErrDeliveryEventNotFound       = errors.New("notification: delivery event was not found in inbox")
)

// DeliveryClaimer atomically claims one due Delivery and returns its fencing lease.
type DeliveryClaimer interface {
	ClaimDue(ctx context.Context, workerID string, now, leaseExpiresAt time.Time) (claim DeliveryClaim, claimed bool, err error)
}

// DeliveryEventReader loads the immutable event snapshot captured by a Delivery.
type DeliveryEventReader interface {
	GetEvent(ctx context.Context, sourceModule, eventID string) (event domain.EventEnvelope, found bool, err error)
}

// DeliveryExecutor executes one claimed Delivery. DeliveryExecutionService implements this port.
type DeliveryExecutor interface {
	Execute(
		ctx context.Context,
		claim DeliveryClaim,
		event domain.EventEnvelope,
		attemptID string,
		randomUnit float64,
		evidenceRef string,
	) (DeliveryExecutionResult, error)
}

type DeliveryWorkerConfig struct {
	LeaseDuration time.Duration
	NewID         func() (string, error)
	RandomUnit    func() (float64, error)
}

type DeliveryWorkerReport struct {
	Claimed    bool
	DeliveryID string
	Execution  DeliveryExecutionResult
}

// DeliveryWorker coordinates one claim/read/execute pass. It does not own a timer or goroutine;
// the module Bootstrap exposes it opaquely and Server owns lifecycle and scheduling.
type DeliveryWorker struct {
	claimer  DeliveryClaimer
	events   DeliveryEventReader
	executor DeliveryExecutor
	clock    Clock
	config   DeliveryWorkerConfig
}

func NewDeliveryWorker(
	claimer DeliveryClaimer,
	events DeliveryEventReader,
	executor DeliveryExecutor,
	clock Clock,
	config DeliveryWorkerConfig,
) (*DeliveryWorker, error) {
	if claimer == nil || events == nil || executor == nil || clock == nil ||
		config.LeaseDuration < time.Microsecond || config.NewID == nil || config.RandomUnit == nil {
		return nil, ErrDeliveryWorkerConfiguration
	}
	return &DeliveryWorker{
		claimer: claimer, events: events, executor: executor, clock: clock, config: config,
	}, nil
}

// RunOnce claims at most one due Delivery. If event lookup or execution fails after Claim,
// the lease is deliberately left for the existing expiry-recovery path; this method never
// guesses whether a previous write or external send succeeded.
func (w *DeliveryWorker) RunOnce(ctx context.Context, workerID string) (DeliveryWorkerReport, error) {
	var report DeliveryWorkerReport
	if w == nil || w.claimer == nil || w.events == nil || w.executor == nil || w.clock == nil ||
		w.config.NewID == nil || w.config.RandomUnit == nil ||
		ctx == nil || workerID == "" || len(workerID) > 128 {
		return report, ErrDeliveryWorkerConfiguration
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	now := w.clock.Now()
	if !isRecoveryUTC(now) {
		return report, ErrDeliveryWorkerConfiguration
	}
	now = now.Truncate(time.Microsecond)
	leaseExpiresAt := now.Add(w.config.LeaseDuration).Truncate(time.Microsecond)
	if !leaseExpiresAt.After(now) {
		return report, ErrDeliveryWorkerConfiguration
	}

	claim, claimed, err := w.claimer.ClaimDue(ctx, workerID, now, leaseExpiresAt)
	if err != nil {
		return report, err
	}
	if !claimed {
		return report, nil
	}
	report.Claimed = true
	report.DeliveryID = claim.Delivery.DeliveryID

	if err := claim.Delivery.Validate(); err != nil ||
		claim.Delivery.Status != domain.DeliverySending ||
		!claim.Delivery.DeadlineAt.After(now) ||
		claim.Delivery.AttemptCount >= claim.Delivery.MaxAttempts ||
		(claim.Delivery.NextAttemptAt != nil && claim.Delivery.NextAttemptAt.After(now)) ||
		claim.Lease.WorkerID != workerID || claim.Lease.FencingToken < 1 ||
		!isRecoveryUTC(claim.Lease.ExpiresAt) || !claim.Lease.ExpiresAt.Equal(leaseExpiresAt) {
		return report, fmt.Errorf("%w: claim snapshot is not due or lease does not match the requested claim", ErrDeliveryWorkerClaimInvalid)
	}

	event, found, err := w.events.GetEvent(ctx, claim.Delivery.SourceModule, claim.Delivery.EventID)
	if err != nil {
		return report, err
	}
	if !found {
		return report, ErrDeliveryEventNotFound
	}
	if event.SourceModule != claim.Delivery.SourceModule ||
		event.EventID != claim.Delivery.EventID ||
		event.PayloadFingerprint != claim.Delivery.PayloadFingerprint ||
		event.VerifyPayloadFingerprint() != nil {
		return report, ErrDeliveryExecutionEventMismatch
	}

	attemptID, err := w.config.NewID()
	if err != nil {
		return report, fmt.Errorf("notification: generate delivery attempt ID: %w", err)
	}
	evidenceRef, err := w.config.NewID()
	if err != nil {
		return report, fmt.Errorf("notification: generate delivery evidence reference: %w", err)
	}
	if attemptID == "" || evidenceRef == "" || attemptID == evidenceRef {
		return report, ErrDeliveryWorkerConfiguration
	}
	randomUnit, err := w.config.RandomUnit()
	if err != nil {
		return report, fmt.Errorf("notification: generate delivery retry entropy: %w", err)
	}
	if math.IsNaN(randomUnit) || math.IsInf(randomUnit, 0) || randomUnit < 0 || randomUnit >= 1 {
		return report, ErrDeliveryWorkerConfiguration
	}

	report.Execution, err = w.executor.Execute(ctx, claim, event, attemptID, randomUnit, evidenceRef)
	return report, err
}
