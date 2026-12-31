package storage

import (
	"context"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/template"
)

func TestNotificationMariaDBFanoutPlanSelectorsIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initializeNotificationSchema(ctx, db); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}
	channelRepository, err := NewMySQLChannelConfigRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	templateRepository, err := NewMySQLTemplateRepository(db, template.Limits{
		MaxTemplateBytes: 4096, MaxOutputBytes: 4096, MaxPayloadDepth: 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	channelSelector, err := NewMySQLFanoutChannelConfigSelector(db, channelRepository)
	if err != nil {
		t.Fatal(err)
	}
	templateSelector, err := NewMySQLFanoutTemplateSelector(db, templateRepository)
	if err != nil {
		t.Fatal(err)
	}

	channel := domain.ChannelConfigSnapshot{
		ChannelRef: "fanout-selector-channel", ChannelKind: "email", Enabled: true,
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnknown,
			SupportsDeliveryLookup: domain.CapabilityUnknown,
			SupportsRetryAfter:     domain.CapabilityUnknown,
			MaxPayloadBytes:        4096,
		},
	}
	if _, _, err := channelRepository.Save(ctx, channel); err != nil {
		t.Fatal(err)
	}
	selectedChannel, err := channelSelector.ResolveForFanout(ctx, domain.Subscription{ChannelRef: channel.ChannelRef})
	if err != nil {
		t.Fatal(err)
	}
	if selectedChannel.ChannelRef != channel.ChannelRef || !selectedChannel.Enabled {
		t.Fatalf("expected current channel config, got %+v", selectedChannel)
	}

	definition := template.Definition{
		TemplateID: "fanout-selector-template",
		EventType:  "quant.risk_decision.changed",
		Format:     template.FormatText, BodyTemplate: "Risk: {{.status}}",
		VariableBindings: map[string]string{"status": "/status"},
	}
	if _, _, err := templateRepository.Save(ctx, definition); err != nil {
		t.Fatal(err)
	}
	if err := templateSelector.ResolveForFanout(
		ctx, definition.TemplateID, definition.EventType,
	); err != nil {
		t.Fatal(err)
	}
	if err := templateSelector.ResolveForFanout(
		ctx, definition.TemplateID, "unknown.event.type",
	); err == nil {
		t.Fatal("unknown event type must not fall back to another template")
	}
}

var _ application.FanoutChannelConfigSelector = (*MySQLFanoutChannelConfigSelector)(nil)
var _ application.FanoutTemplateSelector = (*MySQLFanoutTemplateSelector)(nil)
