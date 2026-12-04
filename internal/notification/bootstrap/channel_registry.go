package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/channel/wecom"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/storage"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

// ChannelConfigPager 提供有界枚举，Bootstrap 不读取 Storage 内部 SQL。
type ChannelConfigPager interface {
	ListPage(
		ctx context.Context,
		after storage.ChannelConfigCursor,
		limit int,
	) ([]domain.ChannelConfigSnapshot, storage.ChannelConfigCursor, bool, error)
}

// WeComHTTPDoer 是 WeCom Adapter 所需的最小 HTTP 出口契约；实际目标策略由 Server 绑定。\ntype WeComHTTPDoer interface {\n\tDo(*http.Request) (*http.Response, error)\n}\n\n// SecretResolver 将不可变 SecretRef 解析为 Platform Secret；调用方不得记录 Secret.Value()。
type SecretResolver interface {
	Resolve(ctx context.Context, secretRef string) (platformconfig.Secret, error)
}

// NewChannelRegistry 按持久化的每个配置版本注册受控渠道 Adapter。
// 当前只支持 WeCom 群机器人；启用但不支持的渠道类型会使启动失败，不会静默降级。
func newChannelRegistry(
	ctx context.Context,
	pager ChannelConfigPager,
	secrets SecretResolver,
	wecomDoer WeComHTTPDoer,
	pageSize int,
	maxVersions int,
) (*application.ChannelRegistry, error) {
	if ctx == nil || pager == nil || pageSize < 1 || pageSize > 1000 || maxVersions < 1 || maxVersions > 10000 {
		return nil, errors.New("notification bootstrap: invalid channel registry dependencies")
	}
	registry := application.NewChannelRegistry()
	cursor := storage.ChannelConfigCursor{}
	loaded := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		configs, next, complete, err := pager.ListPage(ctx, cursor, pageSize)
		if err != nil {
			return nil, fmt.Errorf("notification bootstrap: list channel config versions: %w", err)
		}
		if len(configs) > pageSize || loaded+len(configs) > maxVersions {
			return nil, errors.New("notification bootstrap: channel config pager exceeded requested limit")
		}
		loaded += len(configs)
		previous := cursor
		for _, snapshot := range configs {
			if err := snapshot.Validate(); err != nil {
				return nil, fmt.Errorf("notification bootstrap: invalid persisted channel config: %w", err)
			}
			if snapshot.ChannelRef < previous.ChannelRef ||
				(snapshot.ChannelRef == previous.ChannelRef && snapshot.ConfigVersion <= previous.ConfigVersion) {
				return nil, errors.New("notification bootstrap: channel config cursor did not advance")
			}
			previous = storage.ChannelConfigCursor{
				ChannelRef: snapshot.ChannelRef, ConfigVersion: snapshot.ConfigVersion,
			}
			if !snapshot.Enabled {
				continue
			}
			if snapshot.ChannelKind != "wecom_group_bot" {
				return nil, fmt.Errorf("notification bootstrap: unsupported enabled channel kind %q", snapshot.ChannelKind)
			}
			if secrets == nil || wecomDoer == nil || snapshot.SecretRef == "" {
				return nil, errors.New("notification bootstrap: enabled WeCom channel requires SecretRef resolver and bound HTTP client")
			}
			secret, err := secrets.Resolve(ctx, snapshot.SecretRef)
			if err != nil {
				return nil, fmt.Errorf("notification bootstrap: resolve WeCom SecretRef: %w", err)
			}
			adapter, err := wecom.New(snapshot, secret, wecomDoer)
			if err != nil {
				return nil, fmt.Errorf("notification bootstrap: construct WeCom adapter: %w", err)
			}
			if err := registry.RegisterSnapshot(snapshot, adapter); err != nil {
				return nil, fmt.Errorf("notification bootstrap: register WeCom channel version: %w", err)
			}
		}
		if complete {
			return registry, nil
		}
		if len(configs) == 0 || next.ChannelRef == "" ||
			next.ChannelRef < cursor.ChannelRef ||
			(next.ChannelRef == cursor.ChannelRef && next.ConfigVersion <= cursor.ConfigVersion) ||
			next != previous {
			return nil, errors.New("notification bootstrap: channel config pager returned an invalid continuation cursor")
		}
		cursor = next
	}
}
