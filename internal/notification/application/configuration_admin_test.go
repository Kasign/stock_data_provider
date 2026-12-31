package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

func TestConfigurationAdminCreatesReadsAndOverwritesCurrentSubscription(t *testing.T) {
	repository := newMemorySubscriptions()
	admin, err := NewConfigurationAdmin(
		channelConfigRepositoryStub{}, repository, subscriptionTestEventTypes{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	initial := validApplicationSubscription()
	if err := admin.CreateSubscription(ctx, initial); err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	loaded, found, err := admin.GetSubscription(ctx, initial.SubscriptionID)
	if err != nil || !found || loaded.Status != domain.SubscriptionActive {
		t.Fatalf("get subscription: found=%v value=%+v err=%v", found, loaded, err)
	}
	loaded.Filters = json.RawMessage(`{"changed":true}`)
	again, _, err := admin.GetSubscription(ctx, initial.SubscriptionID)
	if err != nil || len(again.Filters) != 0 {
		t.Fatalf("returned subscription filters must be isolated: value=%+v err=%v", again, err)
	}

	next := nextSubscription(initial)
	next.Status = domain.SubscriptionPaused
	if err := admin.UpdateSubscription(ctx, next); err != nil {
		t.Fatalf("overwrite subscription: %v", err)
	}
	updated, found, err := admin.GetSubscription(ctx, initial.SubscriptionID)
	if err != nil || !found || updated.Status != domain.SubscriptionPaused {
		t.Fatalf("updated subscription: found=%v value=%+v err=%v", found, updated, err)
	}
}

func TestConfigurationAdminRejectsFiltersWithoutRegisteredMatcher(t *testing.T) {
	admin, err := NewConfigurationAdmin(
		channelConfigRepositoryStub{}, newMemorySubscriptions(), subscriptionTestEventTypes{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	subscription := validApplicationSubscription()
	subscription.Filters = json.RawMessage(`{"status":"reject"}`)
	if err := admin.CreateSubscription(context.Background(), subscription); !errors.Is(err, domain.ErrInvalidSubscription) {
		t.Fatalf("non-empty filters must fail closed without matcher: %v", err)
	}
}
