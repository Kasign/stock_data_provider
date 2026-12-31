package bootstrap

import (
	"context"
	"errors"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

type liveChannelConfigRepository struct {
	snapshot domain.ChannelConfigSnapshot
	digest   string
	found    bool
	err      error
}

func (r liveChannelConfigRepository) Save(context.Context, domain.ChannelConfigSnapshot) (string, bool, error) {
	return r.digest, false, nil
}

func (r liveChannelConfigRepository) Get(_ context.Context, channelRef string) (domain.ChannelConfigSnapshot, string, bool, error) {
	if r.err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, r.err
	}
	if !r.found || r.snapshot.ChannelRef != channelRef {
		return domain.ChannelConfigSnapshot{}, "", false, nil
	}
	return r.snapshot, r.digest, true, nil
}

func TestLiveChannelResolverLoadsCurrentConfigOnDemand(t *testing.T) {
	snapshot := domain.ChannelConfigSnapshot{
		ChannelRef: "wecom-live", ChannelKind: "wecom_group_bot",
		Enabled: true, SecretRef: "env://NOTIFICATION_WECOM_LIVE",
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnsupported,
			SupportsDeliveryLookup: domain.CapabilityUnsupported,
			SupportsRetryAfter:     domain.CapabilityUnsupported,
			MaxPayloadBytes:        4096,
		},
	}
	secret := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		return "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=unit-test-secret", key == "NOTIFICATION_WECOM_LIVE"
	}).Secret("NOTIFICATION_WECOM_LIVE")
	secrets := &fakeNotificationSecretResolver{secret: secret}
	registry := application.NewChannelRegistry()
	resolver := &liveChannelResolver{
		registry: registry,
		repository: liveChannelConfigRepository{
			snapshot: snapshot, digest: strings.Repeat("a", 64), found: true,
		},
		secrets: secrets, wecomDoer: fakeWeComDoer{},
	}
	adapter, err := resolver.Resolve(context.Background(), snapshot.ChannelRef)
	if err != nil {
		t.Fatalf("resolve current channel config: %v", err)
	}
	if got := adapter.ConfigSnapshot(); got.ChannelRef != snapshot.ChannelRef {
		t.Fatalf("adapter was not bound to current channel config: %+v", got)
	}
	if _, err := resolver.Resolve(context.Background(), snapshot.ChannelRef); err != nil {
		t.Fatalf("resolve cached current channel: %v", err)
	}
	if len(secrets.refs) != 1 || secrets.refs[0] != snapshot.SecretRef {
		t.Fatalf("SecretRef should be resolved once: %v", secrets.refs)
	}
}

func TestLiveChannelResolverFailsClosedForMissingOrDisabledChannel(t *testing.T) {
	snapshot := domain.ChannelConfigSnapshot{
		ChannelRef: "wecom-disabled", ChannelKind: "wecom_group_bot",
		Enabled: false,
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnsupported,
			SupportsDeliveryLookup: domain.CapabilityUnsupported,
			SupportsRetryAfter:     domain.CapabilityUnsupported,
			MaxPayloadBytes:        4096,
		},
	}
	registry := application.NewChannelRegistry()
	resolver := &liveChannelResolver{
		registry:   registry,
		repository: liveChannelConfigRepository{snapshot: snapshot, digest: strings.Repeat("b", 64), found: true},
	}
	if _, err := resolver.Resolve(context.Background(), snapshot.ChannelRef); !errors.Is(err, domain.ErrChannelDisabled) {
		t.Fatalf("disabled channel must not resolve: %v", err)
	}
	if _, err := resolver.Resolve(context.Background(), "missing"); !errors.Is(err, application.ErrChannelConfigNotFound) {
		t.Fatalf("missing channel must not resolve: %v", err)
	}
}
