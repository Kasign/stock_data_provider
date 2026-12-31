package application

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

type subscriptionTestEventTypes struct{}

func (subscriptionTestEventTypes) HasEventType(eventType string) bool {
	return eventType == "quant.risk_decision.changed"
}

type memorySubscriptions struct {
	mu              sync.RWMutex
	current         map[string]domain.Subscription
	eventTypes      domain.EventTypeLookup
	filterValidator domain.FilterSchemaValidator
	failNextCreate  bool
	failNextUpdate  bool
}

func newMemorySubscriptions() *memorySubscriptions {
	return &memorySubscriptions{
		current:    make(map[string]domain.Subscription),
		eventTypes: subscriptionTestEventTypes{},
	}
}

func cloneSubscription(subscription domain.Subscription) domain.Subscription {
	cloned := subscription
	cloned.Filters = append(json.RawMessage(nil), subscription.Filters...)
	return cloned
}

func (m *memorySubscriptions) Create(ctx context.Context, subscription domain.Subscription) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := subscription.Validate(m.eventTypes, m.filterValidator); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNextCreate {
		m.failNextCreate = false
		return errInjectedRepositoryFailure
	}
	if _, exists := m.current[subscription.SubscriptionID]; exists {
		return domain.ErrSubscriptionAlreadyExists
	}
	m.current[subscription.SubscriptionID] = cloneSubscription(subscription)
	return nil
}

func (m *memorySubscriptions) Get(ctx context.Context, subscriptionID string) (domain.Subscription, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.Subscription{}, false, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	subscription, exists := m.current[subscriptionID]
	if !exists {
		return domain.Subscription{}, false, nil
	}
	return cloneSubscription(subscription), true, nil
}

func (m *memorySubscriptions) Update(ctx context.Context, next domain.Subscription) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	previous, exists := m.current[next.SubscriptionID]
	if !exists {
		return domain.ErrSubscriptionNotFound
	}
	if err := domain.ValidateSubscriptionUpdate(previous, next); err != nil {
		return err
	}
	if err := next.Validate(m.eventTypes, m.filterValidator); err != nil {
		return err
	}
	if m.failNextUpdate {
		m.failNextUpdate = false
		return errInjectedRepositoryFailure
	}
	m.current[next.SubscriptionID] = cloneSubscription(next)
	return nil
}

func validApplicationSubscription() domain.Subscription {
	now := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	return domain.Subscription{
		SubscriptionID: "sub-1", OwnerRef: "owner-1",
		Status: domain.SubscriptionActive, EventType: "quant.risk_decision.changed",
		ChannelRef: "channel-1", TemplateID: "template-1",
		CreatedAt: now, UpdatedAt: now, EffectiveAt: now,
	}
}

func nextSubscription(previous domain.Subscription) domain.Subscription {
	next := cloneSubscription(previous)
	next.UpdatedAt = previous.UpdatedAt.Add(time.Second)
	next.EffectiveAt = previous.EffectiveAt.Add(time.Second)
	return next
}

func TestSubscriptionRepositoryCreatesAndOverwritesCurrentDefinition(t *testing.T) {
	repository := newMemorySubscriptions()
	ctx := context.Background()
	initial := validApplicationSubscription()
	if err := repository.Create(ctx, initial); err != nil {
		t.Fatal(err)
	}
	if err := repository.Create(ctx, initial); !errors.Is(err, domain.ErrSubscriptionAlreadyExists) {
		t.Fatalf("duplicate subscription create should conflict, got %v", err)
	}

	next := nextSubscription(initial)
	next.Status = domain.SubscriptionPaused
	if err := repository.Update(ctx, next); err != nil {
		t.Fatalf("overwrite current subscription: %v", err)
	}

	latest, found, err := repository.Get(ctx, initial.SubscriptionID)
	if err != nil || !found {
		t.Fatalf("get current subscription: found=%v err=%v", found, err)
	}
	if latest.Status != domain.SubscriptionPaused {
		t.Fatalf("unexpected current subscription: %+v", latest)
	}

	latest.Filters = json.RawMessage(`{"mutated":true}`)
	reloaded, _, err := repository.Get(ctx, initial.SubscriptionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Filters) != 0 {
		t.Fatal("mutating a returned subscription must not mutate repository state")
	}
}

func TestSubscriptionRepositoryRejectsMissingAndInvalidUpdates(t *testing.T) {
	repository := newMemorySubscriptions()
	ctx := context.Background()
	initial := validApplicationSubscription()
	if err := repository.Create(ctx, initial); err != nil {
		t.Fatal(err)
	}

	missing := nextSubscription(initial)
	missing.SubscriptionID = "missing"
	if err := repository.Update(ctx, missing); !errors.Is(err, domain.ErrSubscriptionNotFound) {
		t.Fatalf("missing subscription should fail, got %v", err)
	}

	invalid := nextSubscription(initial)
	invalid.OwnerRef = "different-owner"
	if err := repository.Update(ctx, invalid); !errors.Is(err, domain.ErrInvalidSubscription) {
		t.Fatalf("owner mutation should fail, got %v", err)
	}
}

func TestSubscriptionRepositoryConcurrentUpdateOverwritesCurrentRow(t *testing.T) {
	repository := newMemorySubscriptions()
	ctx := context.Background()
	initial := validApplicationSubscription()
	if err := repository.Create(ctx, initial); err != nil {
		t.Fatal(err)
	}
	next := nextSubscription(initial)
	next.Status = domain.SubscriptionPaused

	const workers = 32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := repository.Update(ctx, next); err != nil {
				t.Errorf("concurrent overwrite should succeed: %v", err)
			}
		}()
	}
	wg.Wait()

	latest, found, err := repository.Get(ctx, initial.SubscriptionID)
	if err != nil || !found || latest.Status != domain.SubscriptionPaused {
		t.Fatalf("expected current paused subscription, latest=%+v found=%v err=%v", latest, found, err)
	}
}
