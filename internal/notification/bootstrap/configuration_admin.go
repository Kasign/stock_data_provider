package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

// CapabilityState and ChannelCapabilities are stable Notification Bootstrap DTOs.
type CapabilityState string

const (
	CapabilityUnknown     CapabilityState = "unknown"
	CapabilitySupported   CapabilityState = "supported"
	CapabilityUnsupported CapabilityState = "unsupported"
)

type ChannelCapabilities struct {
	SupportsIdempotency    CapabilityState `json:"supports_idempotency"`
	SupportsDeliveryLookup CapabilityState `json:"supports_delivery_lookup"`
	SupportsRetryAfter     CapabilityState `json:"supports_retry_after"`
	MaxPayloadBytes        int64           `json:"max_payload_bytes"`
}

type ChannelConfigSnapshot struct {
	ChannelRef          string              `json:"channel_ref"`
	ConfigVersion       int64               `json:"config_version"`
	ChannelKind         string              `json:"channel_kind"`
	Enabled             bool                `json:"enabled"`
	SecretRef           string              `json:"secret_ref,omitempty"`
	Capabilities        ChannelCapabilities `json:"capabilities"`
	RetryableErrorCodes []string            `json:"retryable_error_codes"`
}

type SubscriptionStatus string

const (
	SubscriptionActive   SubscriptionStatus = "active"
	SubscriptionPaused   SubscriptionStatus = "paused"
	SubscriptionDisabled SubscriptionStatus = "disabled"
)

type Subscription struct {
	SubscriptionID      string             `json:"subscription_id"`
	OwnerRef            string             `json:"owner_ref"`
	Version             int64              `json:"version"`
	Status              SubscriptionStatus `json:"status"`
	EventType           string             `json:"event_type"`
	FilterSchemaVersion string             `json:"filter_schema_version"`
	Filters             json.RawMessage    `json:"filters"`
	ChannelRef          string             `json:"channel_ref"`
	TemplateID          string             `json:"template_id"`
	CreatedAt           time.Time          `json:"created_at"`
	UpdatedAt           time.Time          `json:"updated_at"`
	EffectiveAt         time.Time          `json:"effective_at"`
}

var (
	ErrChannelConfigVersionConflict = application.ErrChannelConfigVersionConflict
	ErrInvalidChannelConfig         = domain.ErrInvalidChannelConfig
	ErrInvalidSubscription          = domain.ErrInvalidSubscription
	ErrSubscriptionVersionConflict  = domain.ErrSubscriptionVersionConflict
)

// ConfigurationAdmin is the stable Root Server boundary. Domain entities stay inside Notification.
type ConfigurationAdmin interface {
	GetLatestChannelConfig(ctx context.Context, channelRef string) (ChannelConfigSnapshot, string, bool, error)
	// ListLatestChannels 返回每个渠道当前最高版本，只用于只读状态回显；不返回历史版本与 Digest。
	ListLatestChannels(ctx context.Context) ([]ChannelConfigSnapshot, error)
	PublishChannelConfig(ctx context.Context, expectedCurrentVersion int64, snapshot ChannelConfigSnapshot) (ChannelConfigSnapshot, string, bool, error)
	CreateSubscription(ctx context.Context, subscription Subscription) error
	GetSubscription(ctx context.Context, subscriptionID string) (Subscription, bool, error)
	AppendSubscriptionVersion(ctx context.Context, expectedVersion int64, next Subscription) error
}

type configurationAdminApplication interface {
	GetLatestChannelConfig(context.Context, string) (domain.ChannelConfigSnapshot, string, bool, error)
	PublishChannelConfig(context.Context, int64, domain.ChannelConfigSnapshot) (domain.ChannelConfigSnapshot, string, bool, error)
	CreateSubscription(context.Context, domain.Subscription) error
	GetSubscription(context.Context, string) (domain.Subscription, bool, error)
	AppendSubscriptionVersion(context.Context, int64, domain.Subscription) error
}

type configurationAdminAdapter struct {
	service  configurationAdminApplication
	channels *storage.MySQLChannelConfigRepository
}

const (
	latestChannelPageSize  = 200
	maxLatestChannelCount  = 500
	latestChannelScanLimit = 20000
)

// ListLatestChannels 有界遍历不可变版本，只保留每个 channel_ref 的最高版本。
// 渠道数量与版本数量都设上限，避免只读状态接口被异常数据拖成全表扫描。
func (a configurationAdminAdapter) ListLatestChannels(ctx context.Context) ([]ChannelConfigSnapshot, error) {
	if ctx == nil || a.channels == nil {
		return nil, errors.New("notification bootstrap: channel config repository is not assembled")
	}
	latest := make(map[string]domain.ChannelConfigSnapshot)
	order := make([]string, 0, 8)
	cursor := storage.ChannelConfigCursor{}
	scanned := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, next, complete, err := a.channels.ListPage(ctx, cursor, latestChannelPageSize)
		if err != nil {
			return nil, err
		}
		scanned += len(page)
		if scanned > latestChannelScanLimit {
			return nil, errors.New("notification bootstrap: channel config versions exceed the read limit")
		}
		for _, snapshot := range page {
			if _, ok := latest[snapshot.ChannelRef]; !ok {
				order = append(order, snapshot.ChannelRef)
				if len(order) > maxLatestChannelCount {
					return nil, errors.New("notification bootstrap: channel count exceeds the read limit")
				}
			}
			latest[snapshot.ChannelRef] = snapshot
		}
		if complete {
			break
		}
		if next == cursor {
			return nil, errors.New("notification bootstrap: channel config cursor did not advance")
		}
		cursor = next
	}
	result := make([]ChannelConfigSnapshot, 0, len(order))
	for _, channelRef := range order {
		result = append(result, channelConfigSnapshotFromDomain(latest[channelRef]))
	}
	return result, nil
}

func (a configurationAdminAdapter) GetLatestChannelConfig(ctx context.Context, channelRef string) (ChannelConfigSnapshot, string, bool, error) {
	value, digest, found, err := a.service.GetLatestChannelConfig(ctx, channelRef)
	return channelConfigSnapshotFromDomain(value), digest, found, err
}

func (a configurationAdminAdapter) PublishChannelConfig(ctx context.Context, expected int64, snapshot ChannelConfigSnapshot) (ChannelConfigSnapshot, string, bool, error) {
	value, digest, duplicate, err := a.service.PublishChannelConfig(ctx, expected, channelConfigSnapshotToDomain(snapshot))
	return channelConfigSnapshotFromDomain(value), digest, duplicate, err
}

func (a configurationAdminAdapter) CreateSubscription(ctx context.Context, subscription Subscription) error {
	return a.service.CreateSubscription(ctx, subscriptionToDomain(subscription))
}

func (a configurationAdminAdapter) GetSubscription(ctx context.Context, subscriptionID string) (Subscription, bool, error) {
	value, found, err := a.service.GetSubscription(ctx, subscriptionID)
	return subscriptionFromDomain(value), found, err
}

func (a configurationAdminAdapter) AppendSubscriptionVersion(ctx context.Context, expected int64, next Subscription) error {
	return a.service.AppendSubscriptionVersion(ctx, expected, subscriptionToDomain(next))
}

func channelConfigSnapshotFromDomain(value domain.ChannelConfigSnapshot) ChannelConfigSnapshot {
	return ChannelConfigSnapshot{
		ChannelRef: value.ChannelRef, ConfigVersion: value.ConfigVersion, ChannelKind: value.ChannelKind,
		Enabled: value.Enabled, SecretRef: value.SecretRef,
		Capabilities: ChannelCapabilities{
			SupportsIdempotency:    CapabilityState(value.Capabilities.SupportsIdempotency),
			SupportsDeliveryLookup: CapabilityState(value.Capabilities.SupportsDeliveryLookup),
			SupportsRetryAfter:     CapabilityState(value.Capabilities.SupportsRetryAfter),
			MaxPayloadBytes:        value.Capabilities.MaxPayloadBytes,
		},
		RetryableErrorCodes: append([]string(nil), value.RetryableErrorCodes...),
	}
}

func channelConfigSnapshotToDomain(value ChannelConfigSnapshot) domain.ChannelConfigSnapshot {
	return domain.ChannelConfigSnapshot{
		ChannelRef: value.ChannelRef, ConfigVersion: value.ConfigVersion, ChannelKind: value.ChannelKind,
		Enabled: value.Enabled, SecretRef: value.SecretRef,
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityState(value.Capabilities.SupportsIdempotency),
			SupportsDeliveryLookup: domain.CapabilityState(value.Capabilities.SupportsDeliveryLookup),
			SupportsRetryAfter:     domain.CapabilityState(value.Capabilities.SupportsRetryAfter),
			MaxPayloadBytes:        value.Capabilities.MaxPayloadBytes,
		},
		RetryableErrorCodes: append([]string(nil), value.RetryableErrorCodes...),
	}
}

func subscriptionFromDomain(value domain.Subscription) Subscription {
	return Subscription{
		SubscriptionID: value.SubscriptionID, OwnerRef: value.OwnerRef, Version: value.Version,
		Status: SubscriptionStatus(value.Status), EventType: value.EventType,
		FilterSchemaVersion: value.FilterSchemaVersion, Filters: append(json.RawMessage(nil), value.Filters...),
		ChannelRef: value.ChannelRef, TemplateID: value.TemplateID,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, EffectiveAt: value.EffectiveAt,
	}
}

func subscriptionToDomain(value Subscription) domain.Subscription {
	return domain.Subscription{
		SubscriptionID: value.SubscriptionID, OwnerRef: value.OwnerRef, Version: value.Version,
		Status: domain.SubscriptionStatus(value.Status), EventType: value.EventType,
		FilterSchemaVersion: value.FilterSchemaVersion, Filters: append(json.RawMessage(nil), value.Filters...),
		ChannelRef: value.ChannelRef, TemplateID: value.TemplateID,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, EffectiveAt: value.EffectiveAt,
	}
}

// NewConfigurationAdmin 只组装 Notification 自己的管理用例；Server 不直接访问 Repository。
func NewConfigurationAdmin(db *sql.DB, payloadSchemas []eventcontract.PayloadSchema) (ConfigurationAdmin, error) {
	if db == nil || len(payloadSchemas) == 0 {
		return nil, errors.New("notification bootstrap: configuration admin dependencies are incomplete")
	}
	eventTypes := make(eventTypeSet, len(payloadSchemas))
	for _, schema := range payloadSchemas {
		if schema.EventType == "" || schema.Version == "" {
			return nil, errors.New("notification bootstrap: producer event schema identity is invalid")
		}
		eventTypes[schema.EventType] = struct{}{}
	}
	if len(eventTypes) == 0 {
		return nil, errors.New("notification bootstrap: producer event types are empty")
	}
	channels, err := storage.NewMySQLChannelConfigRepository(db)
	if err != nil {
		return nil, err
	}
	subscriptions, err := storage.NewMySQLSubscriptionRepository(db, eventTypes, nil)
	if err != nil {
		return nil, err
	}
	service, err := application.NewConfigurationAdmin(channels, subscriptions, eventTypes, nil)
	if err != nil {
		return nil, err
	}
	return configurationAdminAdapter{service: service, channels: channels}, nil
}

// NewSubscriptionID generates an opaque Notification-owned subscription identity.
func NewSubscriptionID() (string, error) {
	return newNotificationOpaqueID("sub")
}
