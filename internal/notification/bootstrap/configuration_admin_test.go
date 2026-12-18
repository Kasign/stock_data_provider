package bootstrap

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

func TestConfigurationAdminDTOsDoNotAliasDomainTypes(t *testing.T) {
	if reflect.TypeOf(ChannelConfigSnapshot{}) == reflect.TypeOf(domain.ChannelConfigSnapshot{}) {
		t.Fatal("ChannelConfigSnapshot must be owned by Notification Bootstrap")
	}
	if reflect.TypeOf(Subscription{}) == reflect.TypeOf(domain.Subscription{}) {
		t.Fatal("Subscription must be owned by Notification Bootstrap")
	}
}

func TestConfigurationAdminDTOConversionsPreserveValuesAndCopyMutableData(t *testing.T) {
	channel := domain.ChannelConfigSnapshot{
		ChannelRef: "primary", ConfigVersion: 3, ChannelKind: "wecom_group_bot", Enabled: true,
		SecretRef: "env://NOTIFICATION_WECOM_PRIMARY",
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnknown,
			SupportsDeliveryLookup: domain.CapabilityUnsupported,
			SupportsRetryAfter:     domain.CapabilityUnknown,
			MaxPayloadBytes:        4096,
		},
		RetryableErrorCodes: []string{"provider_busy"},
	}
	channelDTO := channelConfigSnapshotFromDomain(channel)
	channel.RetryableErrorCodes[0] = "mutated"
	if channelDTO.RetryableErrorCodes[0] != "provider_busy" {
		t.Fatal("channel DTO must own its retryable error code slice")
	}
	channelRoundTrip := channelConfigSnapshotToDomain(channelDTO)
	if channelRoundTrip.ChannelRef != "primary" ||
		channelRoundTrip.ConfigVersion != 3 ||
		channelRoundTrip.Capabilities.MaxPayloadBytes != 4096 ||
		channelRoundTrip.Capabilities.SupportsDeliveryLookup != domain.CapabilityUnsupported ||
		channelRoundTrip.RetryableErrorCodes[0] != "provider_busy" {
		t.Fatalf("channel DTO conversion lost values: %+v", channelRoundTrip)
	}

	now := time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)
	subscription := domain.Subscription{
		SubscriptionID: "sub-1", OwnerRef: "owner", Version: 2,
		Status: domain.SubscriptionActive, EventType: "research.run.completed",
		FilterSchemaVersion: "1.0.0", Filters: json.RawMessage(`{"symbols":["600000"]}`),
		ChannelRef: "primary", TemplateID: "run-completed",
		CreatedAt: now, UpdatedAt: now, EffectiveAt: now,
	}
	subscriptionDTO := subscriptionFromDomain(subscription)
	subscription.Filters[0] = ' '
	if string(subscriptionDTO.Filters) != `{"symbols":["600000"]}` {
		t.Fatal("subscription DTO must own its filter bytes")
	}
	subscriptionRoundTrip := subscriptionToDomain(subscriptionDTO)
	if subscriptionRoundTrip.SubscriptionID != "sub-1" ||
		subscriptionRoundTrip.Status != domain.SubscriptionActive ||
		subscriptionRoundTrip.TemplateID != "run-completed" ||
		!subscriptionRoundTrip.EffectiveAt.Equal(now) {
		t.Fatalf("subscription DTO conversion lost values: %+v", subscriptionRoundTrip)
	}
}
