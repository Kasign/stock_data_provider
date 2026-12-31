package domain

import (
	"strings"
	"testing"
)

func validDeliveryPlan() DeliveryPlan {
	return DeliveryPlan{
		SourceModule: "quant", EventID: "event-1",
		SubscriptionID: "sub-1", ChannelRef: "channel-1", TemplateID: "template-1", PayloadFingerprint: strings.Repeat("a", 64),
		DeliveryID: "delivery-1", DeliveryIdempotencyKey: "delivery-key-1",
	}
}

func TestDeliveryPlanFingerprintIncludesImmutableChannelAndPayload(t *testing.T) {
	plan := validDeliveryPlan()
	first, err := plan.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	changed := plan
	changed.ChannelRef = "channel-2"
	second, err := changed.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("channel ref must change plan fingerprint")
	}
	changed = plan
	changed.PayloadFingerprint = strings.Repeat("b", 64)
	third, err := changed.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("payload fingerprint must change plan fingerprint")
	}
}

func TestDeliveryPlanUniqueKeyAndFingerprint(t *testing.T) {
	plan := validDeliveryPlan()
	plan.PlanFingerprint, _ = plan.CalculateFingerprint()
	if err := plan.VerifyFingerprint(); err != nil {
		t.Fatal(err)
	}
	other := plan
	other.PlanFingerprint = strings.Repeat("0", 64)
	if !plan.SameUniqueKey(other) {
		t.Fatal("same delivery tuple should share unique key")
	}
	other.ChannelRef = "channel-2"
	if plan.SameUniqueKey(other) {
		t.Fatal("different channel ref must not share delivery unique key")
	}
}

func TestDeliveryPlanReplayRequiresSameImmutableSnapshot(t *testing.T) {
	plan := validDeliveryPlan()
	plan.PlanFingerprint, _ = plan.CalculateFingerprint()
	replay := plan
	if err := ValidateDeliveryPlanReplay(plan, replay); err != nil {
		t.Fatal(err)
	}
	replay.TemplateID = "template-2"
	if err := ValidateDeliveryPlanReplay(plan, replay); err != ErrDeliveryPlanConflict {
		t.Fatalf("expected replay conflict, got %v", err)
	}
}
