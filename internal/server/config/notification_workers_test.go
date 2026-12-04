package config

import (
	"testing"
	"time"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

func TestLoadNotificationWorkersDefaults(t *testing.T) {
	cfg, err := LoadNotificationWorkers(platformconfig.NewEnvWithLookup(func(string) (string, bool) {
		return "", false
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WorkerID != "server-notification-workers" ||
		cfg.FanoutInterval != time.Second || cfg.DeliveryInterval != time.Second ||
		cfg.LeaseRecoveryInterval != 10*time.Second ||
		cfg.UnknownReconciliationInterval != 30*time.Second ||
		cfg.FanoutMaxAttempts != 5 || cfg.DeliveryMaxAttempts != 3 ||
		cfg.DeliveryDeadlineAfter != 24*time.Hour ||
		cfg.TemplateMaxBytes != 64<<10 || cfg.MaxTemplateVersions != 10000 {
		t.Fatalf("unexpected Notification Worker defaults: %+v", cfg)
	}
}

func TestLoadNotificationWorkersAcceptsOverrides(t *testing.T) {
	values := map[string]string{
		"NOTIFICATION_WORKER_ID":               "worker-a",
		"NOTIFICATION_FANOUT_INTERVAL":         "2s",
		"NOTIFICATION_DELIVERY_MAX_ATTEMPTS":   "4",
		"NOTIFICATION_DELIVERY_DEADLINE_AFTER": "48h",
		"NOTIFICATION_TEMPLATE_MAX_BYTES":      "131072",
	}
	cfg, err := LoadNotificationWorkers(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WorkerID != "worker-a" || cfg.FanoutInterval != 2*time.Second ||
		cfg.DeliveryMaxAttempts != 4 || cfg.DeliveryDeadlineAfter != 48*time.Hour ||
		cfg.TemplateMaxBytes != 131072 {
		t.Fatalf("Notification Worker overrides were not loaded: %+v", cfg)
	}
}

func TestLoadNotificationWorkersRejectsInvalidBounds(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "fanout interval too short", key: "NOTIFICATION_FANOUT_INTERVAL", value: "500ms"},
		{name: "delivery retry timeout exceeds lease", key: "NOTIFICATION_DELIVERY_RETRY_ATTEMPT_TIMEOUT", value: "3m"},
		{name: "invalid delivery attempts", key: "NOTIFICATION_DELIVERY_MAX_ATTEMPTS", value: "0"},
		{name: "template count too large", key: "NOTIFICATION_MAX_TEMPLATE_VERSIONS", value: "10001"},
		{name: "unknown batch too large", key: "NOTIFICATION_UNKNOWN_RECONCILIATION_BATCH_SIZE", value: "1001"},
		{name: "invalid duration", key: "NOTIFICATION_DELIVERY_INTERVAL", value: "fast"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
				if key == test.key {
					return test.value, true
				}
				return "", false
			})
			if _, err := LoadNotificationWorkers(env); err == nil {
				t.Fatal("LoadNotificationWorkers() error = nil, want validation error")
			}
		})
	}
}
