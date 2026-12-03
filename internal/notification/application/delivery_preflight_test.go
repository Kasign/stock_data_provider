package application

import (
	"context"
	"errors"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"testing"
)

type nilChannelResolver struct{}

func (nilChannelResolver) Resolve(context.Context, string, int64) (ChannelAdapter, error) {
	return nil, nil
}
func preflightFixture(t *testing.T) (*DeliveryPreflight, domain.DeliveryRecord) {
	t.Helper()
	d := validDeliveryForRepository()
	d.Status = domain.DeliverySending
	d.Version = 2
	s := validApplicationSubscription()
	s.SubscriptionID = d.SubscriptionID
	s.ChannelRef = d.ChannelRef
	s.TemplateID = d.TemplateID
	subs := newMemorySubscriptions()
	if err := subs.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	next := nextSubscriptionVersion(s)
	if err := subs.AppendVersion(context.Background(), s.Version, next); err != nil {
		t.Fatal(err)
	}
	snap := channelRegistryTestSnapshot()
	snap.ConfigVersion = d.ChannelConfigVersion
	adapter := &fakeChannelAdapter{snapshot: snap}
	registry := NewChannelRegistry()
	if err := registry.Register(adapter); err != nil {
		t.Fatal(err)
	}
	p, err := NewDeliveryPreflight(subs, registry)
	if err != nil {
		t.Fatal(err)
	}
	return p, d
}
func TestDeliveryPreflightUsesCurrentSubscriptionAndExactHistoricalChannel(t *testing.T) {
	p, d := preflightFixture(t)
	r, err := p.Check(context.Background(), d)
	if err != nil || r.Action != DeliveryPreflightReady || r.CurrentSubscription.Version != 2 || r.ChannelSnapshot.ConfigVersion != d.ChannelConfigVersion {
		t.Fatalf("expected ready preflight: %+v %v", r, err)
	}
}
func TestDeliveryPreflightSkipsInactiveSubscription(t *testing.T) {
	p, d := preflightFixture(t)
	initial := validApplicationSubscription()
	initial.SubscriptionID = d.SubscriptionID
	repo := newMemorySubscriptions()
	if err := repo.Create(context.Background(), initial); err != nil {
		t.Fatal(err)
	}
	s := nextSubscriptionVersion(initial)
	s.Status = domain.SubscriptionPaused
	if err := repo.AppendVersion(context.Background(), initial.Version, s); err != nil {
		t.Fatal(err)
	}
	p.subscriptions = repo
	r, err := p.Check(context.Background(), d)
	if err != nil || r.Action != DeliveryPreflightSkip || r.ReasonCode != "subscription_inactive" {
		t.Fatalf("inactive subscription must skip: %+v %v", r, err)
	}
}
func TestDeliveryPreflightBlocksMissingOrDisabledChannel(t *testing.T) {
	p, d := preflightFixture(t)
	p.channels = NewChannelRegistry()
	r, err := p.Check(context.Background(), d)
	if !errors.Is(err, ErrChannelVersionNotFound) || r.Action != DeliveryPreflightBlock {
		t.Fatalf("missing channel must block: %+v %v", r, err)
	}
	p, d = preflightFixture(t)
	p.channels = nilChannelResolver{}
	r, err = p.Check(context.Background(), d)
	if !errors.Is(err, ErrChannelAdapterUnavailable) || r.Action != DeliveryPreflightBlock {
		t.Fatalf("nil adapter must block: %+v %v", r, err)
	}
	p, d = preflightFixture(t)
	snap := channelRegistryTestSnapshot()
	snap.ConfigVersion = d.ChannelConfigVersion
	snap.Enabled = false
	adapter := &fakeChannelAdapter{snapshot: snap}
	registry := NewChannelRegistry()
	if err := registry.Register(adapter); err != nil {
		t.Fatal(err)
	}
	p.channels = registry
	r, err = p.Check(context.Background(), d)
	if err != nil || r.Action != DeliveryPreflightBlock || r.ReasonCode != "channel_disabled" {
		t.Fatalf("disabled channel must block: %+v %v", r, err)
	}
}
func TestDeliveryPreflightRejectsNonSendingDelivery(t *testing.T) {
	p, d := preflightFixture(t)
	d.Status = domain.DeliveryQueued
	if _, err := p.Check(context.Background(), d); !errors.Is(err, ErrDeliveryPreflightNotApplicable) {
		t.Fatalf("unexpected result: %v", err)
	}
}
