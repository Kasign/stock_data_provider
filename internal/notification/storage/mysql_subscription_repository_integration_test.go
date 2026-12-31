package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

type subscriptionIntegrationEventTypes struct{}

func (subscriptionIntegrationEventTypes) HasEventType(eventType string) bool {
	return eventType == "quant.risk_decision.changed"
}

type subscriptionIntegrationFilterValidator struct{}

func (subscriptionIntegrationFilterValidator) ValidateFilter(eventType string, filters json.RawMessage) error {
	if eventType != "quant.risk_decision.changed" || !json.Valid(filters) {
		return errors.New("unsupported integration filter")
	}
	return nil
}

func TestNotificationMariaDBSubscriptionRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB through Platform Storage: %v", err)
	}
	defer db.Close()
	if err := initializeNotificationSchema(ctx, db); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}
	repository, err := NewMySQLSubscriptionRepository(db, subscriptionIntegrationEventTypes{}, subscriptionIntegrationFilterValidator{})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	initial := domain.Subscription{
		SubscriptionID: fmt.Sprintf("subscription-%d", time.Now().UnixNano()),
		OwnerRef:       "owner-integration", Status: domain.SubscriptionActive,
		EventType:  "quant.risk_decision.changed",
		Filters:    json.RawMessage(`{"min_severity":"high"}`),
		ChannelRef: "channel-integration", TemplateID: "template-integration",
		CreatedAt: now, UpdatedAt: now, EffectiveAt: now,
	}
	for _, tc := range []struct {
		name   string
		mutate func(*domain.Subscription)
	}{
		{name: "created_at", mutate: func(s *domain.Subscription) { s.CreatedAt = s.CreatedAt.In(time.FixedZone("UTC+8", 8*60*60)) }},
		{name: "updated_at", mutate: func(s *domain.Subscription) { s.UpdatedAt = s.UpdatedAt.In(time.FixedZone("UTC+8", 8*60*60)) }},
		{name: "effective_at", mutate: func(s *domain.Subscription) { s.EffectiveAt = s.EffectiveAt.In(time.FixedZone("UTC+8", 8*60*60)) }},
	} {
		t.Run("reject_non_utc_create_"+tc.name, func(t *testing.T) {
			invalid := initial
			invalid.SubscriptionID = fmt.Sprintf("subscription-invalid-%s-%d", tc.name, time.Now().UnixNano())
			tc.mutate(&invalid)
			if err := repository.Create(ctx, invalid); !errors.Is(err, domain.ErrInvalidSubscription) {
				t.Fatalf("non-UTC %s must be rejected before normalization, got %v", tc.name, err)
			}
		})
	}
	if err := repository.Create(ctx, initial); err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	if err := repository.Create(ctx, initial); !errors.Is(err, domain.ErrSubscriptionAlreadyExists) {
		t.Fatalf("duplicate initial subscription must conflict, got %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func(*domain.Subscription)
	}{
		{name: "updated_at", mutate: func(s *domain.Subscription) { s.UpdatedAt = s.UpdatedAt.In(time.FixedZone("UTC+8", 8*60*60)) }},
		{name: "effective_at", mutate: func(s *domain.Subscription) { s.EffectiveAt = s.EffectiveAt.In(time.FixedZone("UTC+8", 8*60*60)) }},
	} {
		t.Run("reject_non_utc_update_"+tc.name, func(t *testing.T) {
			invalid := initial
			invalid.UpdatedAt = now.Add(time.Second)
			invalid.EffectiveAt = now.Add(time.Second)
			tc.mutate(&invalid)
			if err := repository.Update(ctx, invalid); !errors.Is(err, domain.ErrInvalidSubscription) {
				t.Fatalf("non-UTC %s must be rejected before normalization, got %v", tc.name, err)
			}
		})
	}

	next := initial
	next.Status = domain.SubscriptionPaused
	next.UpdatedAt = now.Add(time.Second)
	next.EffectiveAt = now.Add(time.Second)
	if err := repository.Update(ctx, next); err != nil {
		t.Fatalf("overwrite current subscription: %v", err)
	}

	latest, found, err := repository.Get(ctx, initial.SubscriptionID)
	if err != nil || !found || latest.Status != domain.SubscriptionPaused {
		t.Fatalf("load current subscription: found=%v subscription=%+v err=%v", found, latest, err)
	}
	if latest.CreatedAt != initial.CreatedAt || latest.OwnerRef != initial.OwnerRef || !bytes.Equal(latest.Filters, initial.Filters) {
		t.Fatalf("immutable subscription identity changed: %+v", latest)
	}
	latest.Status = domain.SubscriptionDisabled
	reloaded, found, err := repository.Get(ctx, initial.SubscriptionID)
	if err != nil || !found || reloaded.Status != domain.SubscriptionPaused {
		t.Fatalf("mutating returned value must not affect persisted subscription: found=%v value=%+v err=%v", found, reloaded, err)
	}
	if _, found, err := repository.Get(ctx, initial.SubscriptionID+"-missing"); err != nil || found {
		t.Fatalf("missing subscription should return found=false: found=%v err=%v", found, err)
	}

	invalid := next
	invalid.OwnerRef = "owner-changed"
	invalid.UpdatedAt = next.UpdatedAt.Add(time.Second)
	invalid.EffectiveAt = next.EffectiveAt.Add(time.Second)
	if err := repository.Update(ctx, invalid); !errors.Is(err, domain.ErrInvalidSubscription) {
		t.Fatalf("owner mutation must fail: %v", err)
	}
}
