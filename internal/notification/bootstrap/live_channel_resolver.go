package bootstrap

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/channel/wecom"
	"example.com/stock-analysis-flow/internal/notification/domain"
)

// liveChannelResolver 在进程运行期间按精确版本惰性加载新发布的渠道配置。
// 管理 API 发布新版本后，无需重启 Worker；历史版本仍由不可变 Registry 缓存。
type liveChannelResolver struct {
	registry   *application.ChannelRegistry
	repository application.ChannelConfigRepository
	secrets    SecretResolver
	wecomDoer  WeComHTTPDoer
}

func (r *liveChannelResolver) Resolve(ctx context.Context, channelRef string, configVersion int64) (application.ChannelAdapter, error) {
	if r == nil || ctx == nil || r.registry == nil || r.repository == nil {
		return nil, application.ErrChannelAdapterUnavailable
	}
	adapter, err := r.registry.Resolve(ctx, channelRef, configVersion)
	if err == nil {
		return adapter, nil
	}
	if !errors.Is(err, application.ErrChannelVersionNotFound) {
		return nil, err
	}
	snapshot, err := application.LoadChannelConfigSnapshot(ctx, r.repository, channelRef, configVersion)
	if err != nil {
		return nil, err
	}
	if !snapshot.Enabled {
		return nil, domain.ErrChannelDisabled
	}
	if snapshot.ChannelKind != "wecom_group_bot" || r.secrets == nil || r.wecomDoer == nil || snapshot.SecretRef == "" {
		return nil, fmt.Errorf("%w: channel configuration cannot be resolved", application.ErrChannelAdapterUnavailable)
	}
	secret, err := r.secrets.Resolve(ctx, snapshot.SecretRef)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: resolve channel SecretRef: %w", err)
	}
	adapter, err = wecom.New(snapshot, secret, r.wecomDoer)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: construct channel adapter: %w", err)
	}
	if err := r.registry.RegisterSnapshot(snapshot, adapter); err != nil &&
		!errors.Is(err, application.ErrChannelAlreadyRegistered) {
		return nil, err
	}
	return r.registry.Resolve(ctx, channelRef, configVersion)
}


// SnapshotForVersion resolves and returns the immutable exact channel version.
func (r *liveChannelResolver) SnapshotForVersion(ctx context.Context, channelRef string, configVersion int64) (domain.ChannelConfigSnapshot, error) {
	adapter, err := r.Resolve(ctx, channelRef, configVersion)
	if err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	return adapter.ConfigSnapshot(), nil
}

// LookupUnknownDelivery resolves the exact historical version before delegating
// provider lookup to the immutable registry.
func (r *liveChannelResolver) LookupUnknownDelivery(
	ctx context.Context,
	delivery domain.DeliveryRecord,
	channel domain.ChannelConfigSnapshot,
	attempt domain.DeliveryAttempt,
) (application.UnknownDeliveryEvidence, error) {
	if _, err := r.Resolve(ctx, channel.ChannelRef, channel.ConfigVersion); err != nil {
		return application.UnknownDeliveryEvidence{}, err
	}
	return r.registry.LookupUnknownDelivery(ctx, delivery, channel, attempt)
}
