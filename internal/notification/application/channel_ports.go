package application

import (
	"context"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

// ChannelAdapter 绑定当前渠道配置。
// Implementations receive Platform config.Secret and a policy-bound HTTP
// doer through construction; plaintext secrets and destinations stay inside
// the concrete adapter. ConfigSnapshot must return the current snapshot
// used by Send. If Send returns an error, Outcome must still be classified;
// use ambiguous unless the adapter can prove the request was not sent.
type ChannelAdapter interface {
	ConfigSnapshot() domain.ChannelConfigSnapshot
	Send(ctx context.Context, request domain.ChannelSendRequest) (domain.ChannelSendResult, error)
}

// ChannelResolver 解析当前渠道配置对应的 Adapter。
type ChannelResolver interface {
	Resolve(ctx context.Context, channelRef string) (ChannelAdapter, error)
}

// UnknownDeliveryChannelResolver 暴露当前渠道快照和可选的 Provider 查询，用于对账结果不确定的投递。
type UnknownDeliveryChannelResolver interface {
	Snapshot(ctx context.Context, channelRef string) (domain.ChannelConfigSnapshot, error)
	LookupUnknownDelivery(ctx context.Context, delivery domain.DeliveryRecord, channel domain.ChannelConfigSnapshot, attempt domain.DeliveryAttempt) (UnknownDeliveryEvidence, error)
}
