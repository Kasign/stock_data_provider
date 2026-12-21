package application

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

type fanoutChannelSelectorStub struct {
	snapshot domain.ChannelConfigSnapshot
	err      error
}

func (s fanoutChannelSelectorStub) ResolveForFanout(context.Context, domain.Subscription) (domain.ChannelConfigSnapshot, error) {
	return s.snapshot, s.err
}

type fanoutTemplateSelectorStub struct {
	version int64
	err     error
}

func (s fanoutTemplateSelectorStub) ResolveForFanout(context.Context, string, string, string) (int64, error) {
	return s.version, s.err
}

type fanoutFilterMatcherStub struct {
	matched bool
	err     error
	calls   int
}

func (s *fanoutFilterMatcherStub) Matches(context.Context, domain.EventEnvelope, domain.Subscription) (bool, error) {
	s.calls++
	return s.matched, s.err
}

func productionFanoutInputs() (domain.EventEnvelope, domain.Subscription, domain.ChannelConfigSnapshot) {
	event := validFanoutEvent()
	channel := domain.ChannelConfigSnapshot{
		ChannelRef: "channel-1", ConfigVersion: 2, ChannelKind: "wecom", Enabled: true,
		SecretRef: "secret:notification/wecom",
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnknown,
			SupportsDeliveryLookup: domain.CapabilityUnknown,
			SupportsRetryAfter:     domain.CapabilityUnknown,
			MaxPayloadBytes:        4096,
		},
	}
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	subscription := domain.Subscription{
		SubscriptionID: "sub-1", OwnerRef: "owner-1", Version: 3,
		Status: domain.SubscriptionActive, EventType: event.EventType,
		ChannelRef: channel.ChannelRef, TemplateID: "template-1",
		CreatedAt: now, UpdatedAt: now, EffectiveAt: now,
	}
	return event, subscription, channel
}

func TestProductionFanoutPlanFactoryBuildsDeterministicImmutablePlan(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	factory, err := NewProductionFanoutPlanFactory(nil, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{version: 7})
	if err != nil {
		t.Fatal(err)
	}
	first, err := factory.Build(context.Background(), event, subscription)
	if err != nil {
		t.Fatal(err)
	}
	second, err := factory.Build(context.Background(), event, subscription)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Matched || !second.Matched || !reflect.DeepEqual(first.Plan, second.Plan) {
		t.Fatalf("same immutable inputs must produce same plan: %+v %+v", first, second)
	}
	if err := first.Plan.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := first.Plan.VerifyFingerprint(); err != nil {
		t.Fatal(err)
	}
	if first.Plan.ChannelRef != channel.ChannelRef || first.Plan.ChannelConfigVersion != channel.ConfigVersion || first.Plan.TemplateVersion != 7 {
		t.Fatalf("plan did not freeze channel/template version: %+v", first.Plan)
	}
}

func TestProductionFanoutPlanFactoryDoesNotRequireFilterMatcherForNullFilters(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	subscription.Filters = []byte("null")
	factory, err := NewProductionFanoutPlanFactory(nil, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{version: 1})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := factory.Build(context.Background(), event, subscription)
	if err != nil || !decision.Matched {
		t.Fatalf("null filters should match: decision=%+v err=%v", decision, err)
	}
}

func TestProductionFanoutPlanFactoryFailsClosedWhenFilterMatcherMissing(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	subscription.Filters = []byte(`{"status":"reject"}`)
	subscription.FilterSchemaVersion = "1.0.0"
	factory, err := NewProductionFanoutPlanFactory(nil, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{version: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, err = factory.Build(context.Background(), event, subscription)
	if !errors.Is(err, ErrFanoutFilterMatcherUnavailable) {
		t.Fatalf("expected fail-closed filter error, got %v", err)
	}
}

func TestProductionFanoutPlanFactoryReturnsUnmatchedForFilterMismatch(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	subscription.Filters = []byte(`{"status":"reject"}`)
	subscription.FilterSchemaVersion = "1.0.0"
	matcher := &fanoutFilterMatcherStub{matched: false}
	factory, err := NewProductionFanoutPlanFactory(matcher, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{version: 1})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := factory.Build(context.Background(), event, subscription)
	if err != nil || decision.Matched || matcher.calls != 1 {
		t.Fatalf("filter mismatch should not create plan: %+v calls=%d err=%v", decision, matcher.calls, err)
	}
}

func TestProductionFanoutPlanFactoryPreservesDependencyFailure(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	dependencyErr := errors.New("template repository unavailable")
	factory, _ := NewProductionFanoutPlanFactory(nil, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{err: dependencyErr})
	_, err := factory.Build(context.Background(), event, subscription)
	if !errors.Is(err, dependencyErr) {
		t.Fatalf("dependency failure must remain an error: %v", err)
	}
}

func TestProductionFanoutPlanFactoryRejectsInvalidSubscription(t *testing.T) {
	event, subscription, channel := productionFanoutInputs()
	subscription.FilterSchemaVersion = "1.0.0"
	factory, _ := NewProductionFanoutPlanFactory(nil, fanoutChannelSelectorStub{snapshot: channel}, fanoutTemplateSelectorStub{version: 1})
	if _, err := factory.Build(context.Background(), event, subscription); !errors.Is(err, domain.ErrInvalidSubscription) {
		t.Fatalf("expected invalid subscription, got %v", err)
	}
}
