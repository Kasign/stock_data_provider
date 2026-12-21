package storage

import (
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

func TestValidateDeliveryPlanColumns(t *testing.T) {
	plan := domain.DeliveryPlan{
		DeliveryID: "delivery-1", SourceModule: "quant", EventID: "event-1",
		SubscriptionID: "subscription-1", SubscriptionVersion: 2,
		ChannelRef: "channel-1", ChannelConfigVersion: 3,
		TemplateID: "template-1", TemplateVersion: 4,
		PayloadFingerprint:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PlanFingerprint:        "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		DeliveryIdempotencyKey: "idempotency-1",
	}
	columns := deliveryPlanColumns{
		deliveryID: plan.DeliveryID, sourceModule: plan.SourceModule, eventID: plan.EventID,
		subscriptionID: plan.SubscriptionID, subscriptionVersion: plan.SubscriptionVersion,
		channelRef: plan.ChannelRef, channelConfigVersion: plan.ChannelConfigVersion,
		templateID: plan.TemplateID, templateVersion: plan.TemplateVersion,
		payloadFingerprint: plan.PayloadFingerprint, planFingerprint: plan.PlanFingerprint,
		deliveryIdempotencyKey: plan.DeliveryIdempotencyKey,
	}
	if err := validateDeliveryPlanColumns(plan, columns); err != nil {
		t.Fatalf("matching persisted columns rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*deliveryPlanColumns)
	}{
		{"delivery id", func(c *deliveryPlanColumns) { c.deliveryID = "other" }},
		{"identity", func(c *deliveryPlanColumns) { c.eventID = "other" }},
		{"version", func(c *deliveryPlanColumns) { c.subscriptionVersion++ }},
		{"payload fingerprint", func(c *deliveryPlanColumns) { c.payloadFingerprint = "other" }},
		{"plan fingerprint", func(c *deliveryPlanColumns) { c.planFingerprint = "other" }},
		{"idempotency key", func(c *deliveryPlanColumns) { c.deliveryIdempotencyKey = "other" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			copy := columns
			test.mutate(&copy)
			if err := validateDeliveryPlanColumns(plan, copy); !errors.Is(err, errDeliveryPlanSnapshotColumnsMismatch) {
				t.Fatalf("expected mismatch, got %v", err)
			}
		})
	}
}
