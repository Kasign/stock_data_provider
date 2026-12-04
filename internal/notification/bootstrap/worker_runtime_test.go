package bootstrap

import (
	"strings"
	"testing"
	"time"
)

func validWorkerRuntimeConfig() WorkerRuntimeConfig {
	return WorkerRuntimeConfig{
		WorkerID:       "notification-worker",
		FanoutInterval: time.Second, DeliveryInterval: time.Second,
		LeaseRecoveryInterval: 10 * time.Second, UnknownReconciliationInterval: 30 * time.Second,
		FanoutPageSize: 50, FanoutLeaseDuration: time.Minute,
		FanoutMaxAttempts: 5, FanoutBaseDelay: time.Second, FanoutMaxDelay: time.Minute,
		DeliveryLeaseDuration: 2 * time.Minute, DeliveryMaxAttempts: 3,
		DeliveryDeadlineAfter:          24 * time.Hour,
		DeliveryRetryMaxElapsed:        24 * time.Hour,
		DeliveryRetryPerAttemptTimeout: 30 * time.Second,
		DeliveryRetryBaseDelay:         5 * time.Second, DeliveryRetryMaxDelay: 15 * time.Minute,
		LeaseRecoveryBatchSize: 50, UnknownReconciliationBatchSize: 50,
		ChannelConfigPageSize: 100, MaxChannelConfigVersions: 10000,
		TemplateVersionPageSize: 100, MaxTemplateVersions: 10000,
		TemplateMaxBytes: 64 << 10, TemplateMaxOutputBytes: 64 << 10, TemplateMaxPayloadDepth: 64,
	}
}

func TestValidateWorkerRuntimeConfig(t *testing.T) {
	if err := validateWorkerRuntimeConfig(validWorkerRuntimeConfig()); err != nil {
		t.Fatalf("valid production config rejected: %v", err)
	}
}

func TestValidateWorkerRuntimeConfigRejectsAttemptTimeoutNotCoveredByLease(t *testing.T) {
	cfg := validWorkerRuntimeConfig()
	cfg.DeliveryRetryPerAttemptTimeout = cfg.DeliveryLeaseDuration
	if err := validateWorkerRuntimeConfig(cfg); err == nil {
		t.Fatal("attempt timeout must be shorter than its delivery lease")
	}
}

func TestValidateWorkerRuntimeConfigRejectsUnboundedStartupHistory(t *testing.T) {
	cfg := validWorkerRuntimeConfig()
	cfg.MaxChannelConfigVersions = 10001
	if err := validateWorkerRuntimeConfig(cfg); err == nil {
		t.Fatal("channel history limit above 10000 must be rejected")
	}
	cfg = validWorkerRuntimeConfig()
	cfg.MaxTemplateVersions = 10001
	if err := validateWorkerRuntimeConfig(cfg); err == nil {
		t.Fatal("template history limit above 10000 must be rejected")
	}
}

func TestNewNotificationOpaqueIDUsesPrefixAndUniqueRandomValue(t *testing.T) {
	first, err := newNotificationOpaqueID("attempt")
	if err != nil {
		t.Fatal(err)
	}
	second, err := newNotificationOpaqueID("attempt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "attempt-") || !strings.HasPrefix(second, "attempt-") || first == second {
		t.Fatalf("opaque IDs must have the requested prefix and be unique: %q %q", first, second)
	}
}
