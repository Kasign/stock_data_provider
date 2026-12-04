package application

import (
	"context"
	"errors"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

// ConfigurationAdmin coordinates owner-managed immutable channel and subscription versions.
type ConfigurationAdmin struct {
	channels      ChannelConfigRepository
	subscriptions SubscriptionRepository
	eventTypes    domain.EventTypeLookup
	filters       domain.FilterSchemaValidator
}

func NewConfigurationAdmin(
	channels ChannelConfigRepository,
	subscriptions SubscriptionRepository,
	eventTypes domain.EventTypeLookup,
	filters domain.FilterSchemaValidator,
) (*ConfigurationAdmin, error) {
	if channels == nil || subscriptions == nil || eventTypes == nil {
		return nil, errors.New("notification: configuration admin dependencies are required")
	}
	return &ConfigurationAdmin{
		channels: channels, subscriptions: subscriptions, eventTypes: eventTypes, filters: filters,
	}, nil
}

func (a *ConfigurationAdmin) GetLatestChannelConfig(
	ctx context.Context,
	channelRef string,
) (domain.ChannelConfigSnapshot, string, bool, error) {
	if a == nil || ctx == nil || a.channels == nil || channelRef == "" {
		return domain.ChannelConfigSnapshot{}, "", false, ErrChannelConfigRepositoryUnavailable
	}
	snapshot, digest, found, err := a.channels.GetLatest(ctx, channelRef)
	if err != nil || !found {
		return domain.ChannelConfigSnapshot{}, digest, found, err
	}
	if snapshot.Validate() != nil || snapshot.ChannelRef != channelRef || !validChannelConfigDigest(digest) {
		return domain.ChannelConfigSnapshot{}, "", false, ErrChannelConfigCorrupt
	}
	snapshot.RetryableErrorCodes = append([]string(nil), snapshot.RetryableErrorCodes...)
	return snapshot, digest, true, nil
}

func (a *ConfigurationAdmin) PublishChannelConfig(
	ctx context.Context,
	expectedCurrentVersion int64,
	snapshot domain.ChannelConfigSnapshot,
) (domain.ChannelConfigSnapshot, string, bool, error) {
	if a == nil {
		return domain.ChannelConfigSnapshot{}, "", false, ErrChannelConfigRepositoryUnavailable
	}
	return PublishChannelConfigSnapshot(ctx, a.channels, expectedCurrentVersion, snapshot)
}

func (a *ConfigurationAdmin) CreateSubscription(ctx context.Context, subscription domain.Subscription) error {
	if a == nil || ctx == nil || a.subscriptions == nil {
		return errors.New("notification: subscription administration is unavailable")
	}
	if err := subscription.Validate(a.eventTypes, a.filters); err != nil {
		return err
	}
	return a.subscriptions.Create(ctx, subscription)
}

func (a *ConfigurationAdmin) GetSubscription(
	ctx context.Context,
	subscriptionID string,
) (domain.Subscription, bool, error) {
	if a == nil || ctx == nil || a.subscriptions == nil || subscriptionID == "" {
		return domain.Subscription{}, false, errors.New("notification: subscription administration is unavailable")
	}
	subscription, found, err := a.subscriptions.GetLatest(ctx, subscriptionID)
	if err != nil || !found {
		return domain.Subscription{}, found, err
	}
	if err := subscription.Validate(a.eventTypes, a.filters); err != nil {
		return domain.Subscription{}, false, err
	}
	subscription.Filters = append([]byte(nil), subscription.Filters...)
	return subscription, true, nil
}

func (a *ConfigurationAdmin) AppendSubscriptionVersion(
	ctx context.Context,
	expectedVersion int64,
	next domain.Subscription,
) error {
	if a == nil || ctx == nil || a.subscriptions == nil || expectedVersion < 1 {
		return errors.New("notification: subscription administration is unavailable")
	}
	current, found, err := a.subscriptions.GetLatest(ctx, next.SubscriptionID)
	if err != nil {
		return err
	}
	if !found || current.Version != expectedVersion {
		return domain.ErrSubscriptionVersionConflict
	}
	if err := next.Validate(a.eventTypes, a.filters); err != nil {
		return err
	}
	if err := domain.ValidateSubscriptionVersion(current, next); err != nil {
		return err
	}
	return a.subscriptions.AppendVersion(ctx, expectedVersion, next)
}
