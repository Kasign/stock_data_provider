package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

type deliveryWorkerClaimerStub struct {
	claim          DeliveryClaim
	claimed        bool
	err            error
	calls          int
	workerID       string
	now            time.Time
	leaseExpiresAt time.Time
}

func (s *deliveryWorkerClaimerStub) ClaimDue(_ context.Context, workerID string, now, leaseExpiresAt time.Time) (DeliveryClaim, bool, error) {
	s.calls++
	s.workerID, s.now, s.leaseExpiresAt = workerID, now, leaseExpiresAt
	return s.claim, s.claimed, s.err
}

type deliveryWorkerEventReaderStub struct {
	event   domain.EventEnvelope
	found   bool
	err     error
	calls   int
	source  string
	eventID string
}

func (s *deliveryWorkerEventReaderStub) GetEvent(_ context.Context, sourceModule, eventID string) (domain.EventEnvelope, bool, error) {
	s.calls++
	s.source, s.eventID = sourceModule, eventID
	return s.event, s.found, s.err
}

type deliveryWorkerExecutorStub struct {
	result      DeliveryExecutionResult
	err         error
	calls       int
	claim       DeliveryClaim
	event       domain.EventEnvelope
	attemptID   string
	randomUnit  float64
	evidenceRef string
}

func (s *deliveryWorkerExecutorStub) Execute(_ context.Context, claim DeliveryClaim, event domain.EventEnvelope, attemptID string, randomUnit float64, evidenceRef string) (DeliveryExecutionResult, error) {
	s.calls++
	s.claim, s.event, s.attemptID = claim, event, attemptID
	s.randomUnit, s.evidenceRef = randomUnit, evidenceRef
	return s.result, s.err
}

type deliveryWorkerClockStub struct{ now time.Time }

func (s deliveryWorkerClockStub) Now() time.Time { return s.now }

func validDeliveryWorkerEvent() domain.EventEnvelope {
	event := domain.EventEnvelope{
		SourceModule: "quant", EventID: "event-1", EventType: "quant.risk_decision.changed",
		SchemaVersion: "1.0.0", SubjectRef: "stock:600000", OccurredAt: "2026-11-11T09:00:00Z",
		Payload: []byte(`{"decision":"watch"}`),
	}
	event.PayloadFingerprint, _ = event.CalculatePayloadFingerprint()
	return event
}

func validDeliveryWorkerClaim(now, expires time.Time) DeliveryClaim {
	event := validDeliveryWorkerEvent()
	return DeliveryClaim{
		Delivery: domain.DeliveryRecord{
			DeliveryID: "delivery-1", SourceModule: event.SourceModule, EventID: event.EventID,
			SubscriptionID: "subscription-1", SubscriptionVersion: 1,
			ChannelRef: "channel-1", ChannelConfigVersion: 1,
			TemplateID: "template-1", TemplateVersion: 1,
			PayloadFingerprint: event.PayloadFingerprint, PlanFingerprint: strings.Repeat("a", 64),
			DeliveryIdempotencyKey: "delivery-key-1",
			Status:                 domain.DeliverySending, Version: 2, AttemptCount: 0, MaxAttempts: 3,
			DeadlineAt: now.Add(time.Hour), CreatedAt: now.Add(-time.Minute), UpdatedAt: now,
		},
		Lease: DeliveryLease{WorkerID: "worker-1", FencingToken: 1, ExpiresAt: expires},
	}
}

func newDeliveryWorkerForTest(
	claimer *deliveryWorkerClaimerStub,
	events *deliveryWorkerEventReaderStub,
	executor *deliveryWorkerExecutorStub,
	now time.Time,
	ids []string,
	random float64,
) *DeliveryWorker {
	index := 0
	worker, err := NewDeliveryWorker(claimer, events, executor, deliveryWorkerClockStub{now}, DeliveryWorkerConfig{
		LeaseDuration: time.Minute,
		NewID: func() (string, error) {
			if index >= len(ids) {
				return "", errors.New("no more IDs")
			}
			value := ids[index]
			index++
			return value, nil
		},
		RandomUnit: func() (float64, error) { return random, nil },
	})
	if err != nil {
		panic(err)
	}
	return worker
}

func TestDeliveryWorkerClaimsLoadsAndExecutesOneDelivery(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	expires := now.Add(time.Minute)
	claim := validDeliveryWorkerClaim(now, expires)
	claimer := &deliveryWorkerClaimerStub{claim: claim, claimed: true}
	eventReader := &deliveryWorkerEventReaderStub{event: validDeliveryWorkerEvent(), found: true}
	executor := &deliveryWorkerExecutorStub{result: DeliveryExecutionResult{Action: DeliveryPreflightReady}}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, []string{"attempt-1", "evidence-1"}, 0.25)

	report, err := worker.RunOnce(context.Background(), "worker-1")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Claimed || report.DeliveryID != "delivery-1" || report.Execution.Action != DeliveryPreflightReady ||
		claimer.calls != 1 || eventReader.calls != 1 || executor.calls != 1 {
		t.Fatalf("unexpected worker result: report=%+v claimer=%+v events=%+v executor=%+v", report, claimer, eventReader, executor)
	}
	if claimer.workerID != "worker-1" || !claimer.now.Equal(now) || !claimer.leaseExpiresAt.Equal(expires) {
		t.Fatalf("claim request mismatch: %+v", claimer)
	}
	if eventReader.source != "quant" || eventReader.eventID != "event-1" ||
		executor.attemptID != "attempt-1" || executor.evidenceRef != "evidence-1" || executor.randomUnit != 0.25 {
		t.Fatalf("worker execution inputs mismatch: events=%+v executor=%+v", eventReader, executor)
	}
}

func TestDeliveryWorkerDoesNothingWhenNoDeliveryIsDue(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claimer := &deliveryWorkerClaimerStub{}
	eventReader := &deliveryWorkerEventReaderStub{}
	executor := &deliveryWorkerExecutorStub{}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, nil, 0.5)

	report, err := worker.RunOnce(context.Background(), "worker-1")
	if err != nil || report.Claimed || claimer.calls != 1 || eventReader.calls != 0 || executor.calls != 0 {
		t.Fatalf("empty queue must be a no-op: report=%+v err=%v claimer=%+v events=%+v executor=%+v", report, err, claimer, eventReader, executor)
	}
}

func TestDeliveryWorkerLeavesClaimForRecoveryWhenInboxEventIsMissing(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claimer := &deliveryWorkerClaimerStub{claim: validDeliveryWorkerClaim(now, now.Add(time.Minute)), claimed: true}
	eventReader := &deliveryWorkerEventReaderStub{}
	executor := &deliveryWorkerExecutorStub{}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, []string{"attempt-1", "evidence-1"}, 0.5)

	report, err := worker.RunOnce(context.Background(), "worker-1")
	if !errors.Is(err, ErrDeliveryEventNotFound) || !report.Claimed || executor.calls != 0 {
		t.Fatalf("missing event must fail without sending: report=%+v err=%v executor=%+v", report, err, executor)
	}
}

func TestDeliveryWorkerRejectsMismatchedClaimBeforeReadingEvent(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claim := validDeliveryWorkerClaim(now, now.Add(time.Minute))
	claim.Lease.WorkerID = "other-worker"
	claimer := &deliveryWorkerClaimerStub{claim: claim, claimed: true}
	eventReader := &deliveryWorkerEventReaderStub{event: validDeliveryWorkerEvent(), found: true}
	executor := &deliveryWorkerExecutorStub{}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, []string{"attempt-1", "evidence-1"}, 0.5)

	_, err := worker.RunOnce(context.Background(), "worker-1")
	if !errors.Is(err, ErrDeliveryWorkerClaimInvalid) || eventReader.calls != 0 || executor.calls != 0 {
		t.Fatalf("mismatched claim must fail closed: err=%v events=%+v executor=%+v", err, eventReader, executor)
	}
}

func TestDeliveryWorkerRejectsClaimThatIsNoLongerDue(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claim := validDeliveryWorkerClaim(now, now.Add(time.Minute))
	claim.Delivery.DeadlineAt = now
	claimer := &deliveryWorkerClaimerStub{claim: claim, claimed: true}
	eventReader := &deliveryWorkerEventReaderStub{event: validDeliveryWorkerEvent(), found: true}
	executor := &deliveryWorkerExecutorStub{}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, []string{"attempt-1", "evidence-1"}, 0.5)

	_, err := worker.RunOnce(context.Background(), "worker-1")
	if !errors.Is(err, ErrDeliveryWorkerClaimInvalid) || eventReader.calls != 0 || executor.calls != 0 {
		t.Fatalf("expired delivery must fail closed before reading or sending: err=%v events=%+v executor=%+v", err, eventReader, executor)
	}
}

func TestDeliveryWorkerRejectsInvalidEventSnapshotBeforeExecution(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claimer := &deliveryWorkerClaimerStub{claim: validDeliveryWorkerClaim(now, now.Add(time.Minute)), claimed: true}
	event := validDeliveryWorkerEvent()
	event.Payload = []byte(`{"decision":"changed"}`)
	eventReader := &deliveryWorkerEventReaderStub{event: event, found: true}
	executor := &deliveryWorkerExecutorStub{}
	worker := newDeliveryWorkerForTest(claimer, eventReader, executor, now, []string{"attempt-1", "evidence-1"}, 0.5)

	_, err := worker.RunOnce(context.Background(), "worker-1")
	if !errors.Is(err, ErrDeliveryExecutionEventMismatch) || executor.calls != 0 {
		t.Fatalf("invalid event snapshot must fail closed: err=%v executor=%+v", err, executor)
	}
}

func TestNewDeliveryWorkerRejectsMissingDependenciesAndInvalidLease(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	claimer := &deliveryWorkerClaimerStub{}
	events := &deliveryWorkerEventReaderStub{}
	executor := &deliveryWorkerExecutorStub{}
	config := DeliveryWorkerConfig{
		LeaseDuration: time.Minute,
		NewID:         func() (string, error) { return "id", nil },
		RandomUnit:    func() (float64, error) { return 0.5, nil },
	}
	if _, err := NewDeliveryWorker(nil, events, executor, deliveryWorkerClockStub{now}, config); !errors.Is(err, ErrDeliveryWorkerConfiguration) {
		t.Fatalf("missing claimer must be rejected, got %v", err)
	}
	config.LeaseDuration = time.Nanosecond
	if _, err := NewDeliveryWorker(claimer, events, executor, deliveryWorkerClockStub{now}, config); !errors.Is(err, ErrDeliveryWorkerConfiguration) {
		t.Fatalf("sub-microsecond lease must be rejected, got %v", err)
	}
}
