package domain

import (
	"strings"
	"testing"
)

func validDeliveryPlan() DeliveryPlan {
	return DeliveryPlan{
		SourceModule: "quant", EventID: "event-1",
		SubscriptionID: "sub-1", SubscriptionVersion: 2,
		ChannelRef: "channel-1", ChannelConfigVersion: 3,
		TemplateID: "template-1", TemplateVersion: 4,
		PayloadFingerprint: strings.Repeat("a", 64),
		DeliveryID:         "delivery-1", DeliveryIdempotencyKey: "delivery-key-1",
	}
}

func TestDeliveryPlanFingerprintIncludesImmutableChannelAndPayload(t *testing.T) {
	plan := validDeliveryPlan()
	first, err := plan.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	changed := plan
	changed.ChannelConfigVersion++
	second, err := changed.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("channel config version must change plan fingerprint")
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
	other.ChannelConfigVersion++
	if plan.SameUniqueKey(other) {
		t.Fatal("different channel config version must not share delivery unique key")
	}
}

func TestDeliveryPlanReplayRequiresSameImmutableSnapshot(t *testing.T) {
	plan := validDeliveryPlan()
	plan.PlanFingerprint, _ = plan.CalculateFingerprint()
	replay := plan
	if err := ValidateDeliveryPlanReplay(plan, replay); err != nil {
		t.Fatal(err)
	}
	replay.TemplateVersion++
	if err := ValidateDeliveryPlanReplay(plan, replay); err != ErrDeliveryPlanConflict {
		t.Fatalf("expected replay conflict, got %v", err)
	}
}
