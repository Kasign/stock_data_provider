package storage

import (
	"strings"
	"testing"
)

func TestSchemaStatementsDefineCompleteNotificationBaseline(t *testing.T) {
	statements := SchemaStatements()
	if len(statements) != 11 {
		t.Fatalf("schema statement count = %d, want ten tables and revision seed", len(statements))
	}
	schema := strings.Join(strings.Fields(strings.Join(statements, "\n")), " ")
	for _, table := range []string{
		"notification_subscriptions", "notification_delivery_plans", "notification_deliveries",
		"notification_delivery_attempts", "notification_delivery_state_events", "notification_inbox",
		"notification_template_versions", "notification_channel_config_versions",
		"notification_subscription_revision", "notification_fanout_work_items",
	} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table+" (") {
			t.Errorf("baseline is missing table %s", table)
		}
	}
	for _, fragment := range []string{
		"idx_notification_deliveries_unknown_scan (status, delivery_id)",
		"INSERT IGNORE INTO notification_subscription_revision (singleton_id, current_revision) VALUES (1, 0)",
	} {
		if !strings.Contains(schema, fragment) {
			t.Errorf("baseline is missing final schema fragment %q", fragment)
		}
	}
	if strings.Contains(schema, "idx_notification_channel_config_kind") || strings.Contains(strings.ToUpper(schema), "ALTER TABLE") {
		t.Fatal("baseline must not recreate obsolete indexes or contain incremental DDL")
	}
}
