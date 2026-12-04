package config

import (
	"fmt"
	"strings"
	"time"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

// NotificationWorkers 是 Server 提供给 Notification Bootstrap 的进程级调度策略。
type NotificationWorkers struct {
	WorkerID string

	FanoutInterval                time.Duration
	DeliveryInterval              time.Duration
	LeaseRecoveryInterval         time.Duration
	UnknownReconciliationInterval time.Duration

	FanoutPageSize      int
	FanoutLeaseDuration time.Duration
	FanoutMaxAttempts   int
	FanoutBaseDelay     time.Duration
	FanoutMaxDelay      time.Duration

	DeliveryLeaseDuration          time.Duration
	DeliveryMaxAttempts            int
	DeliveryDeadlineAfter          time.Duration
	DeliveryRetryMaxElapsed        time.Duration
	DeliveryRetryPerAttemptTimeout time.Duration
	DeliveryRetryBaseDelay         time.Duration
	DeliveryRetryMaxDelay          time.Duration

	LeaseRecoveryBatchSize         int
	UnknownReconciliationBatchSize int

	ChannelConfigPageSize    int
	MaxChannelConfigVersions int
	TemplateVersionPageSize  int
	MaxTemplateVersions      int
	TemplateMaxBytes         int
	TemplateMaxOutputBytes   int
	TemplateMaxPayloadDepth  int
}

func LoadNotificationWorkers(env platformconfig.Env) (NotificationWorkers, error) {
	cfg := NotificationWorkers{
		WorkerID:       "server-notification-workers",
		FanoutInterval: time.Second, DeliveryInterval: time.Second,
		LeaseRecoveryInterval: 10 * time.Second, UnknownReconciliationInterval: 30 * time.Second,
		FanoutPageSize: 50, FanoutLeaseDuration: time.Minute,
		FanoutMaxAttempts: 5, FanoutBaseDelay: 2 * time.Second, FanoutMaxDelay: time.Minute,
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
	var err error
	if cfg.WorkerID = strings.TrimSpace(env.String("NOTIFICATION_WORKER_ID", cfg.WorkerID)); cfg.WorkerID == "" {
		return NotificationWorkers{}, fmt.Errorf("NOTIFICATION_WORKER_ID is required")
	}
	durations := []struct {
		key string
		dst *time.Duration
	}{
		{"NOTIFICATION_FANOUT_INTERVAL", &cfg.FanoutInterval},
		{"NOTIFICATION_DELIVERY_INTERVAL", &cfg.DeliveryInterval},
		{"NOTIFICATION_LEASE_RECOVERY_INTERVAL", &cfg.LeaseRecoveryInterval},
		{"NOTIFICATION_UNKNOWN_RECONCILIATION_INTERVAL", &cfg.UnknownReconciliationInterval},
		{"NOTIFICATION_FANOUT_LEASE_DURATION", &cfg.FanoutLeaseDuration},
		{"NOTIFICATION_FANOUT_RETRY_BASE_DELAY", &cfg.FanoutBaseDelay},
		{"NOTIFICATION_FANOUT_RETRY_MAX_DELAY", &cfg.FanoutMaxDelay},
		{"NOTIFICATION_DELIVERY_LEASE_DURATION", &cfg.DeliveryLeaseDuration},
		{"NOTIFICATION_DELIVERY_DEADLINE_AFTER", &cfg.DeliveryDeadlineAfter},
		{"NOTIFICATION_DELIVERY_RETRY_MAX_ELAPSED", &cfg.DeliveryRetryMaxElapsed},
		{"NOTIFICATION_DELIVERY_RETRY_ATTEMPT_TIMEOUT", &cfg.DeliveryRetryPerAttemptTimeout},
		{"NOTIFICATION_DELIVERY_RETRY_BASE_DELAY", &cfg.DeliveryRetryBaseDelay},
		{"NOTIFICATION_DELIVERY_RETRY_MAX_DELAY", &cfg.DeliveryRetryMaxDelay},
	}
	defaults := []time.Duration{
		cfg.FanoutInterval, cfg.DeliveryInterval, cfg.LeaseRecoveryInterval, cfg.UnknownReconciliationInterval,
		cfg.FanoutLeaseDuration, cfg.FanoutBaseDelay, cfg.FanoutMaxDelay, cfg.DeliveryLeaseDuration,
		cfg.DeliveryDeadlineAfter, cfg.DeliveryRetryMaxElapsed, cfg.DeliveryRetryPerAttemptTimeout,
		cfg.DeliveryRetryBaseDelay, cfg.DeliveryRetryMaxDelay,
	}
	for i, item := range durations {
		if *item.dst, err = env.Duration(item.key, defaults[i]); err != nil {
			return NotificationWorkers{}, err
		}
	}
	integers := []struct {
		key string
		dst *int
	}{
		{"NOTIFICATION_FANOUT_PAGE_SIZE", &cfg.FanoutPageSize},
		{"NOTIFICATION_FANOUT_MAX_ATTEMPTS", &cfg.FanoutMaxAttempts},
		{"NOTIFICATION_DELIVERY_MAX_ATTEMPTS", &cfg.DeliveryMaxAttempts},
		{"NOTIFICATION_LEASE_RECOVERY_BATCH_SIZE", &cfg.LeaseRecoveryBatchSize},
		{"NOTIFICATION_UNKNOWN_RECONCILIATION_BATCH_SIZE", &cfg.UnknownReconciliationBatchSize},
		{"NOTIFICATION_CHANNEL_CONFIG_PAGE_SIZE", &cfg.ChannelConfigPageSize},
		{"NOTIFICATION_MAX_CHANNEL_CONFIG_VERSIONS", &cfg.MaxChannelConfigVersions},
		{"NOTIFICATION_TEMPLATE_VERSION_PAGE_SIZE", &cfg.TemplateVersionPageSize},
		{"NOTIFICATION_MAX_TEMPLATE_VERSIONS", &cfg.MaxTemplateVersions},
		{"NOTIFICATION_TEMPLATE_MAX_BYTES", &cfg.TemplateMaxBytes},
		{"NOTIFICATION_TEMPLATE_MAX_OUTPUT_BYTES", &cfg.TemplateMaxOutputBytes},
		{"NOTIFICATION_TEMPLATE_MAX_PAYLOAD_DEPTH", &cfg.TemplateMaxPayloadDepth},
	}
	defaultInts := []int{
		cfg.FanoutPageSize, cfg.FanoutMaxAttempts, cfg.DeliveryMaxAttempts,
		cfg.LeaseRecoveryBatchSize, cfg.UnknownReconciliationBatchSize,
		cfg.ChannelConfigPageSize, cfg.MaxChannelConfigVersions, cfg.TemplateVersionPageSize, cfg.MaxTemplateVersions,
		cfg.TemplateMaxBytes, cfg.TemplateMaxOutputBytes, cfg.TemplateMaxPayloadDepth,
	}
	for i, item := range integers {
		if *item.dst, err = env.Int(item.key, defaultInts[i]); err != nil {
			return NotificationWorkers{}, err
		}
	}
	if !validRelayWorkerID(cfg.WorkerID) || len(cfg.WorkerID) > 100 ||
		cfg.FanoutInterval < time.Second || cfg.FanoutInterval > time.Minute ||
		cfg.DeliveryInterval < time.Second || cfg.DeliveryInterval > time.Minute ||
		cfg.LeaseRecoveryInterval < time.Second || cfg.LeaseRecoveryInterval > time.Hour ||
		cfg.UnknownReconciliationInterval < time.Second || cfg.UnknownReconciliationInterval > time.Hour ||
		cfg.FanoutPageSize < 1 || cfg.FanoutPageSize > 200 ||
		cfg.FanoutLeaseDuration < time.Second || cfg.FanoutLeaseDuration > 10*time.Minute ||
		cfg.FanoutMaxAttempts < 1 || cfg.FanoutMaxAttempts > 100 ||
		cfg.FanoutBaseDelay < time.Millisecond || cfg.FanoutBaseDelay > 24*time.Hour ||
		cfg.FanoutMaxDelay < cfg.FanoutBaseDelay || cfg.FanoutMaxDelay > 24*time.Hour ||
		cfg.DeliveryLeaseDuration < time.Second || cfg.DeliveryLeaseDuration > 10*time.Minute ||
		cfg.DeliveryMaxAttempts < 1 || cfg.DeliveryMaxAttempts > 100 ||
		cfg.DeliveryDeadlineAfter < time.Second || cfg.DeliveryDeadlineAfter > 30*24*time.Hour ||
		cfg.DeliveryRetryMaxElapsed < time.Millisecond || cfg.DeliveryRetryMaxElapsed > 30*24*time.Hour ||
		cfg.DeliveryRetryPerAttemptTimeout < time.Millisecond ||
		cfg.DeliveryRetryPerAttemptTimeout >= cfg.DeliveryLeaseDuration ||
		cfg.DeliveryRetryBaseDelay < time.Millisecond ||
		cfg.DeliveryRetryMaxDelay < cfg.DeliveryRetryBaseDelay || cfg.DeliveryRetryMaxDelay > 30*24*time.Hour ||
		cfg.LeaseRecoveryBatchSize < 1 || cfg.LeaseRecoveryBatchSize > 1000 ||
		cfg.UnknownReconciliationBatchSize < 1 || cfg.UnknownReconciliationBatchSize > 1000 ||
		cfg.ChannelConfigPageSize < 1 || cfg.ChannelConfigPageSize > 1000 ||
		cfg.MaxChannelConfigVersions < 1 || cfg.MaxChannelConfigVersions > 10000 ||
		cfg.TemplateVersionPageSize < 1 || cfg.TemplateVersionPageSize > 1000 ||
		cfg.MaxTemplateVersions < 1 || cfg.MaxTemplateVersions > 10000 ||
		cfg.TemplateMaxBytes < 1 || cfg.TemplateMaxBytes > 1<<20 ||
		cfg.TemplateMaxOutputBytes < 1 || cfg.TemplateMaxOutputBytes > 1<<20 ||
		cfg.TemplateMaxPayloadDepth < 1 || cfg.TemplateMaxPayloadDepth > 128 {
		return NotificationWorkers{}, fmt.Errorf("Notification Worker configuration is outside supported bounds")
	}
	return cfg, nil
}
