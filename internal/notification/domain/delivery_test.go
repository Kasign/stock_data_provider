package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validDeliveryRecord() DeliveryRecord {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	return DeliveryRecord{
		DeliveryID: "delivery-1", SourceModule: "researchflow", EventID: "event-1",
		SubscriptionID: "subscription-1", SubscriptionVersion: 1,
		ChannelRef: "channel-1", ChannelConfigVersion: 1,
		TemplateID: "template-1", TemplateVersion: 1,
		PayloadFingerprint:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PlanFingerprint:        "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		DeliveryIdempotencyKey: "delivery-key-1", Status: DeliveryQueued, Version: 1,
		AttemptCount: 0, MaxAttempts: 3, DeadlineAt: now.Add(time.Hour),
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestDeliveryTransitionIncrementsVersionAndAppendsEvent(t *testing.T) {
	record := validDeliveryRecord()
	next, event, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != DeliverySending || next.Version != 2 {
		t.Fatalf("unexpected next state: status=%s version=%d", next.Status, next.Version)
	}
	if event.From != DeliveryQueued || event.To != DeliverySending || event.Version != next.Version {
		t.Fatalf("unexpected state event: %+v", event)
	}
	if record.Status != DeliveryQueued || record.Version != 1 {
		t.Fatal("transition mutated the original delivery")
	}
}

func TestDeliveryTransitionRejectsUnsafeSkippedAndTerminalChanges(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := sending.Transition(DeliveryTransition{
		To: DeliverySkipped, At: sending.UpdatedAt.Add(time.Second), ReasonCode: "subscription_revoked",
		RequestNotSent: true,
	}); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("sending->skipped without evidence must fail, got %v", err)
	}
	skipped, event, err := sending.Transition(DeliveryTransition{
		To: DeliverySkipped, At: sending.UpdatedAt.Add(time.Second),
		ReasonCode: "subscription_revoked", RequestNotSent: true, EvidenceRef: "preflight-proof-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if skipped.Status != DeliverySkipped || event.EvidenceRef == nil || *event.EvidenceRef != "preflight-proof-1" {
		t.Fatalf("sending->skipped must retain proof evidence: %+v", event)
	}
	sent, _, err := sending.Transition(DeliveryTransition{
		To: DeliverySent, At: sending.UpdatedAt.Add(time.Second), ProviderMessageRef: "provider-message-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := sent.Transition(DeliveryTransition{
		To: DeliveryQueued, At: sent.UpdatedAt.Add(time.Second),
	}); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("sent must be terminal, got %v", err)
	}
}

func TestDeliveryTransitionErrorIncludesStateContext(t *testing.T) {
	sent := validDeliveryRecord()
	sent.Status = DeliverySent
	sent.ReasonCode = nil
	if err := sent.Validate(); err != nil {
		t.Fatal(err)
	}
	_, _, err := sent.Transition(DeliveryTransition{
		To: DeliveryQueued, At: sent.UpdatedAt.Add(time.Second),
	})
	if !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("Transition() error = %v, want ErrInvalidDeliveryChange", err)
	}
	if !strings.Contains(err.Error(), "from=sent to=queued") ||
		!strings.Contains(err.Error(), "transition is not allowed by delivery state") {
		t.Fatalf("Transition() error lacks actionable state context: %v", err)
	}
}

func TestDeliveryUnknownRequiresReconciliationEvidence(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	unknown, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryUnknown, At: sending.UpdatedAt.Add(time.Second), ReasonCode: "outcome_ambiguous",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := unknown.Transition(DeliveryTransition{
		To: DeliverySent, At: unknown.UpdatedAt.Add(time.Second),
	}); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("unknown without evidence must not converge, got %v", err)
	}
	reconciled, event, err := unknown.Transition(DeliveryTransition{
		To: DeliverySent, At: unknown.UpdatedAt.Add(time.Second),
		EvidenceRef: "reconcile-1", ProviderMessageRef: "provider-message-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reconciled.Status != DeliverySent || event.EvidenceRef == nil || *event.EvidenceRef != "reconcile-1" {
		t.Fatalf("reconciliation evidence not retained: %+v", event)
	}
}

func TestDeliveryRetryWaitRequiresBoundedFutureTime(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	next := sending.UpdatedAt.Add(time.Minute)
	retry, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryRetryWait, At: sending.UpdatedAt.Add(time.Second),
		ReasonCode: "provider_retryable", ErrorCode: "rate_limited", NextAttemptAt: &next,
	})
	if err != nil {
		t.Fatal(err)
	}
	if retry.NextAttemptAt == nil || !retry.NextAttemptAt.Equal(next) {
		t.Fatal("retry_wait must retain the scheduled next attempt")
	}
	if _, _, err := retry.Transition(DeliveryTransition{
		To: DeliverySending, At: retry.UpdatedAt.Add(time.Second),
	}); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("retry must not be claimed before next_attempt_at, got %v", err)
	}
	outsideDeadline := record.DeadlineAt
	if _, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryRetryWait, At: sending.UpdatedAt.Add(time.Second),
		ReasonCode: "provider_retryable", ErrorCode: "rate_limited", NextAttemptAt: &outsideDeadline,
	}); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("retry at/after deadline must fail, got %v", err)
	}
}

func TestDeliveryManualRetryRequiresAuditedAuthorization(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	failed, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryFailed, At: sending.UpdatedAt.Add(time.Second), ReasonCode: "permanent_rejection",
	})
	if err != nil {
		t.Fatal(err)
	}
	change := DeliveryTransition{To: DeliveryQueued, At: failed.UpdatedAt.Add(time.Second)}
	if _, _, err := failed.Transition(change); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("unauthorized manual retry must fail, got %v", err)
	}
	change.AuthorizedManualRetry = true
	change.ActorRef = "owner-1"
	change.RequestID = "request-1"
	change.ManualRetryReason = "修复渠道配置后人工重试"
	next, event, err := failed.Transition(change)
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != DeliveryQueued || event.ActorRef == nil || event.RequestID == nil {
		t.Fatalf("manual retry audit data missing: %+v", event)
	}
}

func TestDeliveryValidationRejectsInconsistentNullableFields(t *testing.T) {
	record := validDeliveryRecord()
	next := record.UpdatedAt.Add(time.Minute)
	record.NextAttemptAt = &next
	if !errors.Is(record.Validate(), ErrInvalidDelivery) {
		t.Fatal("non-retry_wait delivery must reject next_attempt_at")
	}

	record = validDeliveryRecord()
	nonUTC := record.UpdatedAt.In(time.FixedZone("UTC+8", 8*60*60))
	record.UpdatedAt = nonUTC
	if !errors.Is(record.Validate(), ErrInvalidDelivery) {
		t.Fatal("non-UTC timestamps must be rejected")
	}
}

func TestValidateDeliveryStateEventRejectsControlCharactersInManualRetryReason(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	failed, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryFailed, At: sending.UpdatedAt.Add(time.Second), ReasonCode: "manual_review",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, event, err := failed.Transition(DeliveryTransition{
		To: DeliveryQueued, At: failed.UpdatedAt.Add(time.Second),
		AuthorizedManualRetry: true, ActorRef: "owner-1", RequestID: "request-1",
		ManualRetryReason: "配置修复后重试",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"包含\n换行", "包含\r回车", "包含\x00空字符"} {
		corrupted := event
		value := reason
		corrupted.ActorReason = &value
		if err := ValidateDeliveryStateEvent(DeliveryFailed, corrupted); !errors.Is(err, ErrInvalidDeliveryChange) {
			t.Errorf("reason %q must be rejected, got %v", reason, err)
		}
	}
}

func TestValidateDeliveryStateEventRejectsActorMetadataOutsideManualRetry(t *testing.T) {
	record := validDeliveryRecord()
	_, event, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	actor := "unexpected-actor"
	event.ActorRef = &actor
	if err := ValidateDeliveryStateEvent(DeliveryQueued, event); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("automatic transition must reject manual actor metadata, got %v", err)
	}
}

func TestValidateDeliveryStateEventRequiresIdentityAndTransitionVersion(t *testing.T) {
	record := validDeliveryRecord()
	_, event, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDeliveryStateEvent(DeliveryQueued, event); err != nil {
		t.Fatalf("valid state event rejected: %v", err)
	}

	invalidID := event
	invalidID.DeliveryID = ""
	if err := ValidateDeliveryStateEvent(DeliveryQueued, invalidID); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("state event without delivery identity must fail, got %v", err)
	}

	invalidVersion := event
	invalidVersion.Version = 1
	if err := ValidateDeliveryStateEvent(DeliveryQueued, invalidVersion); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("creation snapshot version must not be represented as a state event, got %v", err)
	}
}

func TestDeliveryTransitionRejectsManualAuditOutsideManualRetry(t *testing.T) {
	record := validDeliveryRecord()
	change := DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
		ActorRef: "operator-1", RequestID: "request-1",
		ManualRetryReason: "仅人工重试允许携带",
	}
	if _, _, err := record.Transition(change); !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("automatic transition must reject manual retry audit fields, got %v", err)
	}
}

func TestDeliveryManualRetryEventPassesEventValidation(t *testing.T) {
	record := validDeliveryRecord()
	sending, _, err := record.Transition(DeliveryTransition{
		To: DeliverySending, At: record.UpdatedAt.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	failed, _, err := sending.Transition(DeliveryTransition{
		To: DeliveryFailed, At: sending.UpdatedAt.Add(time.Second), ReasonCode: "permanent_rejection",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, event, err := failed.Transition(DeliveryTransition{
		To: DeliveryQueued, At: failed.UpdatedAt.Add(time.Second),
		AuthorizedManualRetry: true, ActorRef: "operator-1", RequestID: "request-1",
		ManualRetryReason: "配置修复后人工重试",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDeliveryStateEvent(DeliveryFailed, event); err != nil {
		t.Fatalf("manual retry event must pass its event validator: %v", err)
	}
}

func TestDeliveryManualRetryRejectsExhaustedAttemptBudget(t *testing.T) {
	record := validDeliveryRecord()
	record.Status = DeliveryFailed
	record.Version = 2
	record.AttemptCount = record.MaxAttempts
	record.ReasonCode = stringPointer("retry_budget_exhausted")
	record.UpdatedAt = record.CreatedAt.Add(time.Minute)
	_, _, err := record.Transition(DeliveryTransition{
		To: DeliveryQueued, At: record.UpdatedAt.Add(time.Second),
		AuthorizedManualRetry: true, ActorRef: "operator-1", RequestID: "request-1",
		ManualRetryReason: "人工重试",
	})
	if !errors.Is(err, ErrInvalidDeliveryChange) {
		t.Fatalf("manual retry must not create an unclaimable queued delivery after budget exhaustion, got %v", err)
	}
}
