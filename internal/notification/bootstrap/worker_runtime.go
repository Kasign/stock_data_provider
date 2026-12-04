package bootstrap

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	mathrand "math/rand/v2"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/notification/template"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

// WorkerLifecycle 是 Root Server 可以注册的唯一 Worker 生命周期契约；
// Notification 的 Application、Repository 和 Adapter 组合细节不向 Server 暴露。
type WorkerLifecycle interface {
	Name() string
	Start(context.Context) error
	Stop(context.Context) error
}

// WorkerRuntimeDependencies 是 Notification Bootstrap 的进程资源边界。
type WorkerRuntimeDependencies struct {
	DB             *sql.DB
	PayloadSchemas []eventcontract.PayloadSchema
	Clock          Clock
	Secrets        SecretResolver
	WeComDoer      WeComHTTPDoer
	Logger         *slog.Logger
}

// WorkerRuntimeConfig 明确所有投递和恢复策略，不在 Storage 内散落默认值。
type WorkerRuntimeConfig struct {
	WorkerID string

	FanoutInterval                time.Duration
	DeliveryInterval              time.Duration
	LeaseRecoveryInterval         time.Duration
	UnknownReconciliationInterval time.Duration

	FanoutPageSize      int
	FanoutLeaseDuration time.Duration
	FanoutMaxAttempts   int64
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

type eventTypeSet map[string]struct{}

func (s eventTypeSet) HasEventType(eventType string) bool {
	_, ok := s[eventType]
	return ok
}

// NewWorkerRuntime 在 Notification 内部完成所有生产依赖组合。
// 初始化期间任何历史配置、模板、Secret 或依赖不一致都会失败，不启动半成品 Worker。
func NewWorkerRuntime(
	ctx context.Context,
	deps WorkerRuntimeDependencies,
	cfg WorkerRuntimeConfig,
) (WorkerLifecycle, error) {
	if ctx == nil || deps.DB == nil || deps.Clock == nil || len(deps.PayloadSchemas) == 0 {
		return nil, errors.New("notification bootstrap: worker runtime dependencies are incomplete")
	}
	if err := validateWorkerRuntimeConfig(cfg); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	eventTypes := make(eventTypeSet, len(deps.PayloadSchemas))
	for _, descriptor := range deps.PayloadSchemas {
		if descriptor.EventType == "" || descriptor.Version == "" {
			return nil, errors.New("notification bootstrap: producer event schema identity is invalid")
		}
		eventTypes[descriptor.EventType] = struct{}{}
	}
	if len(eventTypes) == 0 {
		return nil, errors.New("notification bootstrap: producer event types are empty")
	}

	subscriptions, err := storage.NewMySQLSubscriptionRepository(deps.DB, eventTypes, nil)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create subscription repository: %w", err)
	}
	channelConfigs, err := storage.NewMySQLChannelConfigRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create channel config repository: %w", err)
	}
	channels, err := newChannelRegistry(
		ctx, channelConfigs, deps.Secrets, deps.WeComDoer, cfg.ChannelConfigPageSize, cfg.MaxChannelConfigVersions,
	)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: load channel registry: %w", err)
	}
	channelResolver := &liveChannelResolver{
		registry: channels, repository: channelConfigs, secrets: deps.Secrets, wecomDoer: deps.WeComDoer,
	}

	templateLimits := template.Limits{
		MaxTemplateBytes: cfg.TemplateMaxBytes,
		MaxOutputBytes:   cfg.TemplateMaxOutputBytes,
		MaxPayloadDepth:  cfg.TemplateMaxPayloadDepth,
	}
	templateRepository, err := storage.NewMySQLTemplateRepository(deps.DB, templateLimits)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create template repository: %w", err)
	}
	if err := publishInitialTemplates(ctx, templateRepository, templateLimits); err != nil {
		return nil, fmt.Errorf("notification bootstrap: publish initial templates: %w", err)
	}
	templates, err := template.NewRegistry(templateLimits)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create template registry: %w", err)
	}
	if err := loadTemplateVersions(ctx, templateRepository, templates, cfg.TemplateVersionPageSize, cfg.MaxTemplateVersions); err != nil {
		return nil, fmt.Errorf("notification bootstrap: load template versions: %w", err)
	}

	channelSelector, err := storage.NewMySQLFanoutChannelConfigSelector(deps.DB, channelConfigs)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create fanout channel selector: %w", err)
	}
	templateSelector, err := storage.NewMySQLFanoutTemplateVersionSelector(deps.DB, templateRepository)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create fanout template selector: %w", err)
	}
	planFactory, err := application.NewProductionFanoutPlanFactory(nil, channelSelector, templateSelector)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create fanout plan factory: %w", err)
	}
	workItems, err := storage.NewMySQLFanoutWorkItemRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create fanout work item repository: %w", err)
	}
	planRepository, err := storage.NewMySQLDeliveryPlanRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery plan repository: %w", err)
	}
	planWriter, err := application.NewDeliveryPlanWriter(planRepository, application.DeliveryInitialization{
		MaxAttempts: cfg.DeliveryMaxAttempts, DeadlineAfter: cfg.DeliveryDeadlineAfter,
	})
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery plan writer: %w", err)
	}
	fanout, err := application.NewFanoutDispatcher(
		workItems, subscriptions, planFactory, planWriter, deps.Clock,
		application.FanoutDispatcherConfig{
			PageSize: cfg.FanoutPageSize, LeaseDuration: cfg.FanoutLeaseDuration,
			Retry: application.FanoutRetryPolicy{
				MaxAttempts: cfg.FanoutMaxAttempts, BaseDelay: cfg.FanoutBaseDelay, MaxDelay: cfg.FanoutMaxDelay,
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create fanout dispatcher: %w", err)
	}

	deliveries, err := storage.NewMySQLDeliveryRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery repository: %w", err)
	}
	attempts, err := storage.NewMySQLDeliveryAttemptRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery attempt repository: %w", err)
	}
	inboxFanoutWriter, err := storage.NewMySQLFanoutWorkItemRepository(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create inbox fanout writer: %w", err)
	}
	inbox, err := storage.NewMySQLInboxRepository(deps.DB, inboxFanoutWriter)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create inbox event reader: %w", err)
	}
	preflight, err := application.NewDeliveryPreflight(subscriptions, channelResolver)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery preflight: %w", err)
	}
	preflightCompletion, err := application.NewDeliveryPreflightCompletionService(deliveries)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create preflight completion service: %w", err)
	}
	retryPolicy := application.RetryPolicy{
		MaxAttempts: cfg.DeliveryMaxAttempts, MaxElapsed: cfg.DeliveryRetryMaxElapsed,
		PerAttemptTimeout: cfg.DeliveryRetryPerAttemptTimeout,
		BaseDelay:         cfg.DeliveryRetryBaseDelay, MaxDelay: cfg.DeliveryRetryMaxDelay,
	}
	completion, err := application.NewDeliveryCompletionService(deliveries, attempts, retryPolicy)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery completion service: %w", err)
	}
	execution, err := application.NewDeliveryExecutionService(
		preflight, preflightCompletion, templates, attempts, completion, deps.Clock,
	)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery execution service: %w", err)
	}
	deliveryWorker, err := application.NewDeliveryWorker(
		deliveries, inbox, execution, deps.Clock,
		application.DeliveryWorkerConfig{
			LeaseDuration: cfg.DeliveryLeaseDuration,
			NewID:         func() (string, error) { return newNotificationOpaqueID("attempt") },
			RandomUnit:    func() (float64, error) { return mathrand.Float64(), nil },
		},
	)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery worker: %w", err)
	}

	leaseRecovery := &application.LeaseRecoveryService{
		Scanner: deliveries, Attempts: attempts, Repository: deliveries,
		RetryPolicy: retryPolicy, RandomUnit: mathrand.Float64,
	}
	snapshotReader, err := storage.NewMySQLDeliveryConsistencySnapshotReader(deps.DB)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create delivery consistency reader: %w", err)
	}
	unknownService, err := application.NewUnknownDeliveryReconciliationService(
		snapshotReader, channelResolver, deliveries, retryPolicy,
	)
	if err != nil {
		return nil, fmt.Errorf("notification bootstrap: create unknown reconciliation service: %w", err)
	}

	operations := workerOperations{
		Fanout: func(runCtx context.Context, workerID string) error {
			_, runErr := fanout.RunOnce(runCtx, workerID)
			return runErr
		},
		Delivery: func(runCtx context.Context, workerID string) error {
			_, runErr := deliveryWorker.RunOnce(runCtx, workerID)
			return runErr
		},
		LeaseRecovery: func(runCtx context.Context, now time.Time, limit int) error {
			_, runErr := leaseRecovery.RecoverExpiredOnce(runCtx, now, limit)
			return runErr
		},
		UnknownReconciliation: func(runCtx context.Context, cursor string, now time.Time, limit int) (unknownPageResult, error) {
			report, runErr := unknownService.ReconcilePage(
				runCtx, deliveries, cursor, now, limit,
				func() (float64, error) { return mathrand.Float64(), nil },
			)
			return unknownPageResult{NextCursor: report.NextCursor, PageComplete: report.PageComplete}, runErr
		},
	}
	return newWorkerFacade(operations, workerFacadeConfig{
		WorkerID:                       cfg.WorkerID,
		FanoutInterval:                 cfg.FanoutInterval,
		DeliveryInterval:               cfg.DeliveryInterval,
		LeaseRecoveryInterval:          cfg.LeaseRecoveryInterval,
		UnknownReconciliationInterval:  cfg.UnknownReconciliationInterval,
		LeaseRecoveryBatchSize:         cfg.LeaseRecoveryBatchSize,
		UnknownReconciliationBatchSize: cfg.UnknownReconciliationBatchSize,
	}, deps.Clock, deps.Logger)
}

func validateWorkerRuntimeConfig(cfg WorkerRuntimeConfig) error {
	if cfg.WorkerID == "" || cfg.WorkerID != strings.TrimSpace(cfg.WorkerID) ||
		len(cfg.WorkerID) > 100 ||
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
		cfg.DeliveryRetryMaxElapsed < time.Millisecond ||
		cfg.DeliveryRetryPerAttemptTimeout < time.Millisecond ||
		cfg.DeliveryRetryPerAttemptTimeout >= cfg.DeliveryLeaseDuration ||
		cfg.DeliveryRetryMaxElapsed > 30*24*time.Hour ||
		cfg.DeliveryRetryBaseDelay < time.Millisecond ||
		cfg.DeliveryRetryMaxDelay < cfg.DeliveryRetryBaseDelay || cfg.DeliveryRetryMaxDelay > 30*24*time.Hour ||
		cfg.LeaseRecoveryBatchSize < 1 || cfg.LeaseRecoveryBatchSize > 1000 ||
		cfg.UnknownReconciliationBatchSize < 1 || cfg.UnknownReconciliationBatchSize > 1000 ||
		cfg.ChannelConfigPageSize < 1 || cfg.ChannelConfigPageSize > 1000 ||
		cfg.MaxChannelConfigVersions < 1 || cfg.MaxChannelConfigVersions > 10000 ||
		cfg.TemplateVersionPageSize < 1 || cfg.TemplateVersionPageSize > 1000 ||
		cfg.MaxTemplateVersions < len(defaultTemplateDefinitions()) || cfg.MaxTemplateVersions > 10000 ||
		cfg.TemplateMaxBytes < 1 || cfg.TemplateMaxBytes > 1<<20 ||
		cfg.TemplateMaxOutputBytes < 1 || cfg.TemplateMaxOutputBytes > 1<<20 ||
		cfg.TemplateMaxPayloadDepth < 1 || cfg.TemplateMaxPayloadDepth > 128 {
		return errors.New("notification bootstrap: worker runtime configuration is invalid")
	}
	retryPolicy := application.RetryPolicy{
		MaxAttempts: cfg.DeliveryMaxAttempts, MaxElapsed: cfg.DeliveryRetryMaxElapsed,
		PerAttemptTimeout: cfg.DeliveryRetryPerAttemptTimeout,
		BaseDelay:         cfg.DeliveryRetryBaseDelay, MaxDelay: cfg.DeliveryRetryMaxDelay,
	}
	if err := retryPolicy.Validate(); err != nil {
		return err
	}
	return template.Limits{
		MaxTemplateBytes: cfg.TemplateMaxBytes,
		MaxOutputBytes:   cfg.TemplateMaxOutputBytes,
		MaxPayloadDepth:  cfg.TemplateMaxPayloadDepth,
	}.Validate()
}

func loadTemplateVersions(
	ctx context.Context,
	repository *storage.MySQLTemplateRepository,
	registry *template.Registry,
	pageSize, maximum int,
) error {
	cursor := storage.TemplateVersionCursor{}
	loaded := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		refs, next, complete, err := repository.ListVersionRefsPage(ctx, cursor, pageSize)
		if err != nil {
			return err
		}
		if len(refs) > pageSize || loaded+len(refs) > maximum {
			return errors.New("notification bootstrap: persisted template version count exceeds configured limit")
		}
		if len(refs) > 0 {
			if err := registry.LoadVersionsFromRepository(ctx, repository, refs); err != nil {
				return err
			}
			last := refs[len(refs)-1]
			expected := storage.TemplateVersionCursor{TemplateID: last.TemplateID, Version: last.Version}
			if next != expected {
				return errors.New("notification bootstrap: template version cursor does not match page")
			}
		} else if !complete {
			return errors.New("notification bootstrap: template version pager made no progress")
		}
		loaded += len(refs)
		if complete {
			return nil
		}
		if next.TemplateID == "" ||
			next.TemplateID < cursor.TemplateID ||
			(next.TemplateID == cursor.TemplateID && next.Version <= cursor.Version) {
			return errors.New("notification bootstrap: template version cursor did not advance")
		}
		cursor = next
	}
}

func newNotificationOpaqueID(prefix string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("notification bootstrap: generate opaque ID: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(raw[:]), nil
}
