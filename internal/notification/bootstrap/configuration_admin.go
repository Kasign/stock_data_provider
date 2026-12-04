package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

// ChannelConfigSnapshot 与 Subscription 是 Notification Bootstrap 对 Root Server 的稳定 DTO 类型别名。
type ChannelConfigSnapshot = domain.ChannelConfigSnapshot
type Subscription = domain.Subscription
type SubscriptionStatus = domain.SubscriptionStatus

var (
	ErrChannelConfigVersionConflict = application.ErrChannelConfigVersionConflict
	ErrInvalidChannelConfig         = domain.ErrInvalidChannelConfig
	ErrInvalidSubscription          = domain.ErrInvalidSubscription
	ErrSubscriptionVersionConflict  = domain.ErrSubscriptionVersionConflict
)

// ConfigurationAdmin 是 Root Server 使用的 Notification 配置管理边界。
type ConfigurationAdmin interface {
	GetLatestChannelConfig(ctx context.Context, channelRef string) (domain.ChannelConfigSnapshot, string, bool, error)
	PublishChannelConfig(ctx context.Context, expectedCurrentVersion int64, snapshot domain.ChannelConfigSnapshot) (domain.ChannelConfigSnapshot, string, bool, error)
	CreateSubscription(ctx context.Context, subscription domain.Subscription) error
	GetSubscription(ctx context.Context, subscriptionID string) (domain.Subscription, bool, error)
	AppendSubscriptionVersion(ctx context.Context, expectedVersion int64, next domain.Subscription) error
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
	return application.NewConfigurationAdmin(channels, subscriptions, eventTypes, nil)
}


// NewSubscriptionID generates an opaque Notification-owned subscription identity.
func NewSubscriptionID() (string, error) {
	return newNotificationOpaqueID("sub")
}
