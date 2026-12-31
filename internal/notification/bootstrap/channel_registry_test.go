package bootstrap

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

type channelConfigPage struct {
	items    []domain.ChannelConfigSnapshot
	next     string
	complete bool
}

type fakeChannelConfigPager struct {
	pages []channelConfigPage
	index int
}

func (p *fakeChannelConfigPager) ListPage(
	_ context.Context,
	after string,
	limit int,
) ([]domain.ChannelConfigSnapshot, string, bool, error) {
	if p.index >= len(p.pages) {
		return nil, after, true, nil
	}
	page := p.pages[p.index]
	p.index++
	if len(page.items) > limit {
		return nil, after, false, context.DeadlineExceeded
	}
	return page.items, page.next, page.complete, nil
}

type fakeNotificationSecretResolver struct {
	secret platformconfig.Secret
	refs   []string
}

func (r *fakeNotificationSecretResolver) Resolve(_ context.Context, ref string) (platformconfig.Secret, error) {
	r.refs = append(r.refs, ref)
	return r.secret, nil
}

type fakeWeComDoer struct{}

func (fakeWeComDoer) Do(*http.Request) (*http.Response, error) {
	return nil, nil
}

func TestNewChannelRegistryLoadsEnabledWeComChannelsAcrossPages(t *testing.T) {
	base := domain.ChannelConfigSnapshot{
		ChannelRef: "wecom-primary", ChannelKind: "wecom_group_bot", Enabled: true,
		SecretRef: "env://NOTIFICATION_WECOM_PRIMARY",
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnsupported,
			SupportsDeliveryLookup: domain.CapabilityUnsupported,
			SupportsRetryAfter:     domain.CapabilityUnsupported,
			MaxPayloadBytes:        4096,
		},
	}
	disabled := base
	disabled.ChannelRef = "wecom-z-disabled"
	disabled.Enabled = false
	secret := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == "NOTIFICATION_WECOM_PRIMARY" {
			return "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=unit-test-secret", true
		}
		return "", false
	}).Secret("NOTIFICATION_WECOM_PRIMARY")
	resolver := &fakeNotificationSecretResolver{secret: secret}
	pager := &fakeChannelConfigPager{pages: []channelConfigPage{
		{
			items: []domain.ChannelConfigSnapshot{base},
			next:  base.ChannelRef,
		},
		{
			items:    []domain.ChannelConfigSnapshot{disabled},
			next:     disabled.ChannelRef,
			complete: true,
		},
	}}

	registry, err := newChannelRegistry(context.Background(), pager, resolver, fakeWeComDoer{}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := registry.Resolve(context.Background(), base.ChannelRef)
	if err != nil {
		t.Fatalf("resolve registered WeCom channel: %v", err)
	}
	if got := adapter.ConfigSnapshot(); got.ChannelRef != base.ChannelRef {
		t.Fatalf("registered adapter is not bound to current channel: %+v", got)
	}
	if _, err := registry.Resolve(context.Background(), disabled.ChannelRef); err == nil {
		t.Fatal("disabled channel must not be registered for sending")
	}
	if len(resolver.refs) != 1 || resolver.refs[0] != base.SecretRef {
		t.Fatalf("unexpected SecretRef resolutions: %v", resolver.refs)
	}
	if strings.Contains(secret.String(), "unit-test-secret") {
		t.Fatal("Platform Secret formatting exposed its value")
	}
}
