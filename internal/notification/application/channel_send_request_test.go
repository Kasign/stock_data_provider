package application

import (
	"example.com/stock-analysis-flow/internal/notification/domain"
	"strings"
	"testing"
)

func TestBuildChannelSendRequestBindsFrozenDeliverySnapshot(t *testing.T) {
	d := validDeliveryForRepository()
	c := channelRegistryTestSnapshot()
	c.ConfigVersion = d.ChannelConfigVersion
	content := domain.RenderedContent{TemplateID: d.TemplateID, TemplateVersion: d.TemplateVersion, TemplateDigest: strings.Repeat("a", 64), EventPayloadFingerprint: d.PayloadFingerprint, Format: domain.TemplateFormatText, Body: "message"}
	r, err := BuildChannelSendRequest(d, c, content)
	if err != nil {
		t.Fatal(err)
	}
	if r.DeliveryID != d.DeliveryID || r.Content.TemplateID != d.TemplateID {
		t.Fatalf("unexpected request: %+v", r)
	}
}
func TestBuildChannelSendRequestRejectsCrossDeliverySnapshots(t *testing.T) {
	d := validDeliveryForRepository()
	c := channelRegistryTestSnapshot()
	c.ConfigVersion = d.ChannelConfigVersion
	content := domain.RenderedContent{TemplateID: d.TemplateID, TemplateVersion: d.TemplateVersion, TemplateDigest: strings.Repeat("a", 64), EventPayloadFingerprint: d.PayloadFingerprint, Format: domain.TemplateFormatText, Body: "message"}
	cases := []struct {
		name   string
		mutate func(*domain.DeliveryRecord, *domain.ChannelConfigSnapshot, *domain.RenderedContent)
	}{{"wrong channel version", func(_ *domain.DeliveryRecord, c *domain.ChannelConfigSnapshot, _ *domain.RenderedContent) {
		c.ConfigVersion++
	}}, {"wrong template", func(_ *domain.DeliveryRecord, _ *domain.ChannelConfigSnapshot, c *domain.RenderedContent) {
		c.TemplateVersion++
	}}, {"wrong payload", func(_ *domain.DeliveryRecord, _ *domain.ChannelConfigSnapshot, c *domain.RenderedContent) {
		c.EventPayloadFingerprint = strings.Repeat("b", 64)
	}}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d1, c1, cnt := d, c, content
			tc.mutate(&d1, &c1, &cnt)
			if _, err := BuildChannelSendRequest(d1, c1, cnt); err == nil {
				t.Fatal("expected mismatch to be rejected")
			}
		})
	}
}
func TestBuildChannelSendRequestDoesNotSendUnverifiedIdempotencyKey(t *testing.T) {
	d := validDeliveryForRepository()
	c := channelRegistryTestSnapshot()
	c.ConfigVersion = d.ChannelConfigVersion
	c.Capabilities.SupportsIdempotency = domain.CapabilityUnknown
	content := domain.RenderedContent{TemplateID: d.TemplateID, TemplateVersion: d.TemplateVersion, TemplateDigest: strings.Repeat("a", 64), EventPayloadFingerprint: d.PayloadFingerprint, Format: domain.TemplateFormatText, Body: "message"}
	r, err := BuildChannelSendRequest(d, c, content)
	if err != nil {
		t.Fatal(err)
	}
	if r.IdempotencyKey != "" {
		t.Fatal("unverified idempotency key must not be sent")
	}
}
