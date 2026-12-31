package bootstrap

import (
	"context"
	"fmt"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/channel/wecom"
	"example.com/stock-analysis-flow/internal/notification/domain"
)

// liveChannelResolver 在进程运行期间按当前渠道配置加载 Adapter。
// 管理 API 保存新配置后，无需重启 Worker；发送始终使用最新定义。
type liveChannelResolver struct {
	registry   *application.ChannelRegistry
	repository application.ChannelConfigRepository
	secrets    SecretResolver
	wecomDoer  WeComHTTPDoer
}

func (r *liveChannelResolver) Resolve(ctx context.Context, channelRef string) (application.ChannelAdapter, error) {
	if r == nil || ctx == nil || r.registry == nil || r.repository == nil {
		return nil, application.ErrChannelAdapterUnavailable
	}
	snapshot, err := application.LoadChannelConfigSnapshot(ctx, r.repository, channelRef)
	if err != nil {
		return nil, err
	}
	if !snapshot.Enabled {
		return nil, domain.ErrChannelDisabled
	}
	if adapter, resolveErr := r.registry.Resolve(ctx, channelRef); resolveErr == nil {
		if equalSnapshot := adapter.ConfigSnapshot(); equalChannelSnapshot(equalSnapshot, snapshot) {
			return adapter, nil
		}
	}
	if snapshot.ChannelKind != "wecom_group_bot" || r.secrets == nil || r.wecomDoer == nil || snapshot.SecretRef == "" {
		return nil, fmt.Errorf("%w: channel configuration cannot be resolved", application.ErrChannelAdapterUnavailable)
	}
	secret, err := r.secrets.Resolve(ctx, snapshot.SecretRef)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: resolve channel SecretRef: %w", err)
	}
	adapter, err := wecom.New(snapshot, secret, r.wecomDoer)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: construct channel adapter: %w", err)
	}
	if err := r.registry.RegisterSnapshot(snapshot, adapter); err != nil {
		return nil, err
	}
	return r.registry.Resolve(ctx, channelRef)
}

func equalChannelSnapshot(left, right domain.ChannelConfigSnapshot) bool {
	if left.ChannelRef != right.ChannelRef || left.ChannelKind != right.ChannelKind ||
		left.Enabled != right.Enabled || left.SecretRef != right.SecretRef ||
		left.Capabilities != right.Capabilities ||
		len(left.RetryableErrorCodes) != len(right.RetryableErrorCodes) {
		return false
	}
	for i := range left.RetryableErrorCodes {
		if left.RetryableErrorCodes[i] != right.RetryableErrorCodes[i] {
			return false
		}
	}
	return true
}

// Snapshot 读取当前渠道配置快照。
func (r *liveChannelResolver) Snapshot(ctx context.Context, channelRef string) (domain.ChannelConfigSnapshot, error) {
	adapter, err := r.Resolve(ctx, channelRef)
	if err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	return adapter.ConfigSnapshot(), nil
}

// LookupUnknownDelivery 先按当前渠道配置解析 Adapter，再委托 Registry 查询。
func (r *liveChannelResolver) LookupUnknownDelivery(
	ctx context.Context,
	delivery domain.DeliveryRecord,
	channel domain.ChannelConfigSnapshot,
	attempt domain.DeliveryAttempt,
) (application.UnknownDeliveryEvidence, error) {
	if _, err := r.Resolve(ctx, channel.ChannelRef); err != nil {
		return application.UnknownDeliveryEvidence{}, err
	}
	return r.registry.LookupUnknownDelivery(ctx, delivery, channel, attempt)
}
