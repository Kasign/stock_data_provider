// Package bootstrap assembles the Root Server runtime from production module ports.
// Legacy Analysis has been retired; this boundary owns shared lifecycle and HTTP composition only.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/adapters/storage/mysqlredis"
	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	"example.com/stock-analysis-flow/internal/platform/config"
	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverdiagnostics "example.com/stock-analysis-flow/internal/server/diagnostics"
	serverhealth "example.com/stock-analysis-flow/internal/server/health"
	servermigration "example.com/stock-analysis-flow/internal/server/migration"
	serverrelay "example.com/stock-analysis-flow/internal/server/relay"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
	runtime "example.com/stock-analysis-flow/internal/server/runtime"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
	stockqaapp "example.com/stock-analysis-flow/internal/stockqa"
	stockqabootstrap "example.com/stock-analysis-flow/internal/stockqa/bootstrap"
)

// Run loads process configuration, assembles the currently supported runtime,
// and serves until the parent context is canceled or the HTTP server exits.
func Run(ctx context.Context) (runErr error) {
	if ctx == nil {
		return errors.New("bootstrap context is required")
	}

	if err := config.LoadDotEnvIfExists(".env"); err != nil {
		return fmt.Errorf("加载 .env 失败: %w", err)
	}

	env := config.NewEnv()
	processConfig, err := serverconfig.LoadProcess(env)
	if err != nil {
		return fmt.Errorf("Server 进程配置无效: %w", err)
	}
	slog.SetDefault(newJSONLogger(processConfig.LogLevel))

	// Server 只聚合进程级存储配置；行情 Provider 配置由 Data 模块自己的 Config Loader 解析。
	storageCfg, err := mysqlredis.LoadConfig(env)
	if err != nil {
		return fmt.Errorf("存储配置无效: %w", err)
	}
	marketDataCfg, err := marketdatacontract.LoadForRoot()
	if err != nil {
		return fmt.Errorf("Data 模块配置无效: %w", err)
	}
	newsConfig, err := newscontract.Load(env)
	if err != nil {
		return fmt.Errorf("News 配置无效: %w", err)
	}
	migrationCfg := processConfig.Migration
	serverRole := processConfig.Role
	shutdownTimeout := 10 * time.Second
	if serverRole != serverconfig.RoleWorker {
		shutdownTimeout = processConfig.HTTP.ShutdownTimeout
	}
	var authenticator *platformsecurity.Authenticator
	if serverRole != serverconfig.RoleWorker {
		authenticator, err = platformsecurity.NewAuthenticator(processConfig.Security.OwnerToken, processConfig.Security.ServiceCredentials)
		if err != nil {
			return fmt.Errorf("创建 HTTP 认证器失败: %w", err)
		}
	}

	migrationDB, migrationRegistry, err := bootstrapDatabase(ctx, storageCfg, migrationCfg.Timeout)
	if err != nil {
		return fmt.Errorf("数据库初始化失败: %w", err)
	}

	startupCtx, startupCancel := context.WithTimeout(ctx, 15*time.Second)
	storageResources, err := serverresources.OpenApplicationResources(startupCtx, storageCfg, migrationDB)
	startupCancel()
	if err != nil {
		_ = migrationDB.Close()
		return fmt.Errorf("初始化 MariaDB/Redis 应用资源失败: %w", err)
	}
	marketDataModule, err := newMarketDataModule(storageResources, marketDataCfg)
	if err != nil {
		_ = storageResources.Close()
		return fmt.Errorf("装配 Data Module 失败: %w", err)
	}
	var lifecycle *runtime.Lifecycle
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if shutdownErr := stopConsumersThenCloseResources(
			stopCtx,
			func(ctx context.Context) error {
				if lifecycle == nil {
					return nil
				}
				return lifecycle.Stop(ctx)
			},
			func() error {
				var closeErr error
				if marketDataModule != nil {
					closeErr = errors.Join(closeErr, marketDataModule.Close(stopCtx))
				}
				closeErr = errors.Join(closeErr, storageResources.Close())
				return closeErr
			},
		); shutdownErr != nil {
			slog.Error("停止 Server 并关闭共享资源失败", "error", shutdownErr.Error())
			runErr = joinShutdownError(runErr, shutdownErr)
		}
	}()

	// LLM Provider 由 Root Server 创建一次，问股和 Researchflow 共用同一个适配器实例。
	llmRuntime, err := newServerLLMComposition(storageResources, processConfig.LLM)
	if err != nil {
		return fmt.Errorf("装配共享 LLM Provider 失败: %w", err)
	}

	newsRepository, err := newsmodulebootstrap.NewRepository(storageResources.DB)
	if err != nil {
		return fmt.Errorf("创建 News Repository 失败: %w", err)
	}

	// Owner Session 只提供可信身份；Researchflow 执行依赖独立于 Owner Session 装配。
	var ownerSession *ownerSessionComposition
	if processConfig.OwnerSession.Enabled {
		ownerSession, err = newOwnerSessionComposition(storageResources, processConfig.OwnerSession)
		if err != nil {
			return fmt.Errorf("装配 Owner Session 依赖失败: %w", err)
		}
		if llmRuntime != nil {
			ownerSession.questionInterpreter, err = stockqaapp.NewLLMQuestionInterpreter(
				llmRuntime.provider, llmRuntime.providerID, llmRuntime.modelID, llmRuntime.requestTimeout,
			)
			if err != nil {
				return fmt.Errorf("装配 StockQA 问题解释器失败: %w", err)
			}
			// 最终回答与问题解释共用同一个 Provider，但用途和提示词相互独立。
			ownerSession.answerGenerator, err = stockqaapp.NewLLMQuestionAnswerGenerator(
				llmRuntime.provider, llmRuntime.providerID, llmRuntime.modelID,
				llmRuntime.requestTimeout, llmRuntime.capabilities,
			)
			if err != nil {
				return fmt.Errorf("装配 StockQA 回答生成器失败: %w", err)
			}
		}
		// 问股证券解析复用 Data 的证券目录，时间锚定复用 Platform 可信时钟。
		// 这样模型只提供名称/代码线索，不能自行决定证券身份或分析时点。
		ownerSession.securitySearch = marketDataModule
		ownerSession.timeSource = platformtime.SystemSource{}

		// 问股直接复用 Data 已装配的只读 Application Port，不另建行情 Provider 或数据访问链。
		// Quote 用于当前行情，DailyBarsV2 用于带 PIT 截止时点的历史日线。
		ownerSession.quote, err = newStockQAQuoteApplication(marketDataModule.Application())
		if err != nil {
			return fmt.Errorf("装配 StockQA 当前行情读取应用失败: %w", err)
		}
		ownerSession.dailyBars, err = newStockQADailyBarsApplication(
			marketDataModule, marketdataapp.AdjustmentBasis(marketDataCfg.Adjustment),
		)
		if err != nil {
			return fmt.Errorf("装配 StockQA 日线读取应用失败: %w", err)
		}
		// 问股完整用例复用 Owner Session Repository、Data 读取应用和共享 LLM 能力。
		ownerSession.questionApplication, err = stockqaapp.NewQuestionApplication(
			ownerSession.stockqaRepositories.Conversations,
			ownerSession.questionInterpreter, ownerSession.securitySearch, ownerSession.timeSource,
			ownerSession.quote, ownerSession.dailyBars, ownerSession.answerGenerator,
		)
		if err != nil {
			return fmt.Errorf("装配 StockQA 问股应用失败: %w", err)
		}
		ownerSession.dataPolicyManager, err = marketDataModule.DataAuthorizationPolicyOwner()
		if err != nil {
			return fmt.Errorf("装配 Data Owner Policy Application 失败: %w", err)
		}
		ownerSession.notificationAdmin, err = notificationbootstrap.NewConfigurationAdmin(storageResources.DB, notificationPayloadSchemas())
		if err != nil {
			return fmt.Errorf("装配 Notification 配置管理 Application 失败: %w", err)
		}
		// 运行配置状态只读回显 LLM 与通知渠道的装配事实；凭据只判断可解析性，不回显明文。
		ownerSession.runtimeConfig, err = newRuntimeConfigHTTPHandler(
			ownerSession.authenticator, ownerSession.cookie.Name,
			runtimeConfigFacts{
				LLM:                processConfig.LLM,
				Notification:       ownerSession.notificationAdmin,
				Secrets:            newNotificationEnvSecretResolver(env),
				NotificationWorker: serverRole != serverconfig.RoleAPI,
			},
		)
		if err != nil {
			return fmt.Errorf("装配运行配置状态 Handler 失败: %w", err)
		}
		// 网关自检是唯一能把「已装配」升级为「已连通」的证据，因此与只读回显分开挂载。
		ownerSession.llmProbe, err = newLLMProbeHTTPHandler(
			ownerSession.authenticator, ownerSession.cookie.Name, storageResources, processConfig.LLM, nil,
		)
		if err != nil {
			return fmt.Errorf("装配 LLM 网关自检 Handler 失败: %w", err)
		}
		// News Evidence 只读查询（DEC-PLAT-002-082）：单条读取不依赖 cursor 签名密钥，
		// 总是可装配；分页列表依赖可选 key ring，未配置时保持 nil 以跳过路由注册。
		ownerSession.newsGetEvidence, err = newsmodulebootstrap.NewResearchEvidenceReader(newsRepository)
		if err != nil {
			return fmt.Errorf("装配 News Evidence 单条读取失败: %w", err)
		}
		if activeKeyID, keyRing, ok := newsConfig.EvidenceCursorKeyRing(); ok {
			ownerSession.newsEvidence, err = newsmodulebootstrap.NewResearchEvidenceQuery(
				newsRepository, activeKeyID, keyRing,
			)
			if err != nil {
				return fmt.Errorf("装配 News Evidence 分页查询失败: %w", err)
			}
		}
	}
	var researchflowExecution *researchflowComposition
	feedConfigured := len(newsConfig.FeedSources()) > 0
	if feedConfigured && !processConfig.ResearchflowCapacity.Configured {
		return errors.New("NEWS_FEED_SOURCES_JSON requires explicit Researchflow capacity on every Server role")
	}
	if processConfig.ResearchflowCapacity.Configured &&
		requiresResearchflowComposition(serverRole, ownerSession != nil, feedConfigured) {
		researchflowExecution, err = newResearchflowCompositionWithLLM(
			ctx, storageResources, newsRepository, newsConfig, processConfig.ResearchflowCapacity, marketDataModule,
			llmRuntime,
		)
		if err != nil {
			return fmt.Errorf("装配 Researchflow 执行依赖失败: %w", err)
		}
		publishCtx, publishCancel := context.WithTimeout(ctx, 10*time.Second)
		publishErr := researchflowExecution.publishWorkflowTemplate(publishCtx)
		publishCancel()
		if publishErr != nil {
			return fmt.Errorf("发布 Researchflow 正式 Workflow Template 失败: %w", publishErr)
		}
		templateSummaries := researchflowExecution.workflowSet.TemplateSummaries()
		slog.Info("Researchflow 执行依赖及正式 Workflow Template 已装配",
			"template_count", len(templateSummaries))
		for _, summary := range templateSummaries {
			slog.Info("Researchflow Workflow Template 已注册",
				"template_ref", summary.Ref, "template_version", summary.Version,
				"output_registry_version", summary.OutputRegistryVersion,
				"resource_policy_ref", summary.ResourcePolicyRef)
		}
	}
	if ownerSession != nil && researchflowExecution != nil {
		ownerSession.researchflow, err = newResearchflowOwnerCompositionFromExecution(
			researchflowExecution, processConfig.ResearchflowRunDeadline,
		)
		if err != nil {
			return fmt.Errorf("装配 Researchflow Owner 内部用例失败: %w", err)
		}
		slog.Info("Researchflow Owner 内部用例已装配", "http_routes", false)
	}
	if ownerSession != nil {
		// 模板清单必须在本进程真实注册结果上生成：未注册 report.research 时，
		// 页面要明确告诉 Owner 缺少真正的运行前置条件；Feed/Search 均为可降级新闻输入。
		var templateSummaries []researchflowbootstrap.WorkflowTemplateSummary
		if researchflowExecution != nil {
			templateSummaries = researchflowExecution.workflowSet.TemplateSummaries()
		}
		blocker := researchflowBlockerProjectorNotAssembled
		switch {
		case !processConfig.ResearchflowCapacity.Configured:
			blocker = researchflowBlockerCapacityNotConfigured
		}
		ownerSession.researchflowTemplates, err = newResearchflowTemplatesHTTPHandler(
			ownerSession.authenticator, ownerSession.cookie.Name, templateSummaries, blocker,
		)
		if err != nil {
			return fmt.Errorf("装配 Researchflow 模板清单 Handler 失败: %w", err)
		}
	}

	httpConfig := processConfig.HTTP

	lifecycle, err = runtime.NewLifecycleWithRollbackTimeout(shutdownTimeout)
	if err != nil {
		return fmt.Errorf("创建 Server Lifecycle 失败: %w", err)
	}
	if err := lifecycle.Register(marketDataComponent{module: marketDataModule}); err != nil {
		return fmt.Errorf("注册 Data Module 生命周期失败: %w", err)
	}
	if serverRole != serverconfig.RoleAPI && researchflowExecution != nil && researchflowExecution.newsCapabilities != nil {
		feedWorker, workerErr := researchflowExecution.newsCapabilities.NewFeedRefreshWorker(slog.Default())
		if workerErr != nil {
			return fmt.Errorf("创建 News Feed 独立刷新 Worker 失败: %w", workerErr)
		}
		if feedWorker != nil {
			if err := lifecycle.Register(feedWorker); err != nil {
				return fmt.Errorf("注册 News Feed 独立刷新 Worker 生命周期失败: %w", err)
			}
		}
	}
	if serverRole != serverconfig.RoleAPI {
		newsRetention, retentionErr := newsmodulebootstrap.NewRetentionWorker(newsRepository, newsmodulebootstrap.RetentionConfig{
			Interval: processConfig.NewsRetention.Interval, BatchSize: processConfig.NewsRetention.BatchSize,
		}, slog.Default())
		if retentionErr != nil {
			return fmt.Errorf("创建 News 保留期清理 Worker 失败: %w", retentionErr)
		}
		if err := lifecycle.Register(newsRetention); err != nil {
			return fmt.Errorf("注册 News 保留期清理 Worker 生命周期失败: %w", err)
		}
	}
	if serverRole != serverconfig.RoleAPI {
		collectionConfig, collectionConfigErr := loadLimitPoolCollectionConfig()
		if collectionConfigErr != nil {
			return fmt.Errorf("解析涨跌停事实采集配置失败: %w", collectionConfigErr)
		}
		if collectionConfig.Enabled && marketDataModule != nil {
			collector, collectorErr := newLimitPoolCollectionComponent(marketDataModule, collectionConfig, slog.Default())
			if collectorErr != nil {
				return fmt.Errorf("创建涨跌停事实采集 Worker 失败: %w", collectorErr)
			}
			if err := lifecycle.Register(collector); err != nil {
				return fmt.Errorf("注册涨跌停事实采集 Worker 生命周期失败: %w", err)
			}
		}
	}
	if serverRole != serverconfig.RoleAPI {
		relay, relayErr := newResearchNotificationRelay(storageResources, processConfig.ResearchNotificationRelay)
		if relayErr != nil {
			return fmt.Errorf("创建 Research→Notification Outbox Relay 失败: %w", relayErr)
		}
		if err := lifecycle.Register(relay); err != nil {
			return fmt.Errorf("注册 Research→Notification Outbox Relay 生命周期失败: %w", err)
		}
		wecomDoer, bindErr := storageResources.BindHTTPDestination(platformhttpclient.DestinationPolicy{
			Dependency:     "notification.wecom",
			AllowedHosts:   []string{"qyapi.weixin.qq.com"},
			AllowedPorts:   []uint16{443},
			AllowRedirects: false,
			Idempotent:     false,
		})
		if bindErr != nil {
			return fmt.Errorf("绑定 Notification WeCom HTTP 出口策略失败: %w", bindErr)
		}
		notificationStartupCtx, notificationStartupCancel := context.WithTimeout(ctx, 15*time.Second)
		notificationWorkers, workerErr := notificationbootstrap.NewWorkerRuntime(
			notificationStartupCtx,
			notificationbootstrap.WorkerRuntimeDependencies{
				DB:             storageResources.DB,
				PayloadSchemas: notificationPayloadSchemas(),
				Clock:          platformtime.SystemClock{},
				Secrets:        newNotificationEnvSecretResolver(env),
				WeComDoer:      wecomDoer,
				Logger:         slog.Default(),
			},
			notificationbootstrap.WorkerRuntimeConfig{
				WorkerID:                       processConfig.NotificationWorkers.WorkerID,
				FanoutInterval:                 processConfig.NotificationWorkers.FanoutInterval,
				DeliveryInterval:               processConfig.NotificationWorkers.DeliveryInterval,
				LeaseRecoveryInterval:          processConfig.NotificationWorkers.LeaseRecoveryInterval,
				UnknownReconciliationInterval:  processConfig.NotificationWorkers.UnknownReconciliationInterval,
				FanoutPageSize:                 processConfig.NotificationWorkers.FanoutPageSize,
				FanoutLeaseDuration:            processConfig.NotificationWorkers.FanoutLeaseDuration,
				FanoutMaxAttempts:              int64(processConfig.NotificationWorkers.FanoutMaxAttempts),
				FanoutBaseDelay:                processConfig.NotificationWorkers.FanoutBaseDelay,
				FanoutMaxDelay:                 processConfig.NotificationWorkers.FanoutMaxDelay,
				DeliveryLeaseDuration:          processConfig.NotificationWorkers.DeliveryLeaseDuration,
				DeliveryMaxAttempts:            processConfig.NotificationWorkers.DeliveryMaxAttempts,
				DeliveryDeadlineAfter:          processConfig.NotificationWorkers.DeliveryDeadlineAfter,
				DeliveryRetryMaxElapsed:        processConfig.NotificationWorkers.DeliveryRetryMaxElapsed,
				DeliveryRetryPerAttemptTimeout: processConfig.NotificationWorkers.DeliveryRetryPerAttemptTimeout,
				DeliveryRetryBaseDelay:         processConfig.NotificationWorkers.DeliveryRetryBaseDelay,
				DeliveryRetryMaxDelay:          processConfig.NotificationWorkers.DeliveryRetryMaxDelay,
				LeaseRecoveryBatchSize:         processConfig.NotificationWorkers.LeaseRecoveryBatchSize,
				UnknownReconciliationBatchSize: processConfig.NotificationWorkers.UnknownReconciliationBatchSize,
				ChannelConfigPageSize:          processConfig.NotificationWorkers.ChannelConfigPageSize,
				MaxChannelConfigVersions:       processConfig.NotificationWorkers.MaxChannelConfigVersions,
				TemplateVersionPageSize:        processConfig.NotificationWorkers.TemplateVersionPageSize,
				MaxTemplateVersions:            processConfig.NotificationWorkers.MaxTemplateVersions,
				TemplateMaxBytes:               processConfig.NotificationWorkers.TemplateMaxBytes,
				TemplateMaxOutputBytes:         processConfig.NotificationWorkers.TemplateMaxOutputBytes,
				TemplateMaxPayloadDepth:        processConfig.NotificationWorkers.TemplateMaxPayloadDepth,
			},
		)
		notificationStartupCancel()
		if workerErr != nil {
			return fmt.Errorf("创建 Notification Worker 生产组合失败: %w", workerErr)
		}
		if err := lifecycle.Register(notificationWorkers); err != nil {
			return fmt.Errorf("注册 Notification Worker 生命周期失败: %w", err)
		}
		if processConfig.ResearchflowCapacity.Configured {
			if researchflowExecution == nil {
				return errors.New("Researchflow Notification Relay requires an execution composition")
			}
			researchflowRelay, relayErr := newResearchflowNotificationRelay(
				storageResources, researchflowExecution.persistence,
				processConfig.ResearchNotificationRelay, processConfig.ResearchflowCapacity,
			)
			if relayErr != nil {
				return fmt.Errorf("创建 Researchflow→Notification Outbox Relay 失败: %w", relayErr)
			}
			if err := lifecycle.Register(researchflowRelay); err != nil {
				return fmt.Errorf("注册 Researchflow→Notification Outbox Relay 生命周期失败: %w", err)
			}
		}
	}
	if serverRole != serverconfig.RoleAPI && processConfig.ResearchflowCapacity.Configured {
		if researchflowExecution == nil {
			return errors.New("Researchflow Worker Runtime requires an execution composition")
		}
		quantPrincipal, identityErr := quantServicePrincipal(processConfig.Security.ServiceCredentials)
		if identityErr != nil {
			return fmt.Errorf("解析 Quant 服务身份失败: %w", identityErr)
		}
		researchflowRuntime, runtimeErr := newResearchflowRuntimeComponent(
			ctx, researchflowExecution, processConfig.ResearchflowCapacity, processConfig.ResearchflowLocalWorkers,
			quantPrincipal,
		)
		if runtimeErr != nil {
			return fmt.Errorf("创建 Researchflow Worker Runtime 失败: %w", runtimeErr)
		}
		if err := lifecycle.Register(researchflowRuntime); err != nil {
			return fmt.Errorf("注册 Researchflow Worker Runtime 生命周期失败: %w", err)
		}
	}
	var httpComponent *httpServerComponent
	if serverRole != serverconfig.RoleWorker {
		diagnosticsService, err := newDiagnosticsService(storageResources, migrationRegistry, newsConfig, newsRepository, marketDataModule)
		if err != nil {
			return fmt.Errorf("创建 Server 诊断服务失败: %w", err)
		}
		healthHandler, err := serverhealth.NewHandler(diagnosticsService)
		if err != nil {
			return fmt.Errorf("创建 Health/Readiness Handler 失败: %w", err)
		}
		handler, err := newHTTPHandler(authenticator, healthHandler, marketDataModule.InProcessHandler(), ownerSession)
		if err != nil {
			return fmt.Errorf("注册 HTTP 路由失败: %w", err)
		}
		handler, err = newHTTPMiddleware(handler, httpMiddlewareConfig{
			maxRequestBodyBytes:   httpConfig.MaxRequestBodyBytes,
			maxConcurrentRequests: httpConfig.MaxConcurrentRequests,
		})
		if err != nil {
			return fmt.Errorf("配置 HTTP 请求限制失败: %w", err)
		}
		server := &http.Server{
			Addr:              httpConfig.Address,
			Handler:           handler,
			ReadHeaderTimeout: httpConfig.ReadHeaderTimeout,
			ReadTimeout:       httpConfig.ReadTimeout,
			WriteTimeout:      httpConfig.WriteTimeout,
			IdleTimeout:       httpConfig.IdleTimeout,
		}
		httpComponent, err = newHTTPServerComponent(server, httpConfig.Address, healthHandler)
		if err != nil {
			return fmt.Errorf("创建 HTTP 生命周期组件失败: %w", err)
		}
		if err := lifecycle.Register(httpComponent); err != nil {
			return fmt.Errorf("注册 HTTP Server 生命周期失败: %w", err)
		}
	}

	if err := lifecycle.Start(ctx); err != nil {
		return fmt.Errorf("启动 Server 运行组件失败: %w", err)
	}
	if serverRole == serverconfig.RoleWorker {
		slog.Info("股票分析 Worker 已启动", "service", "stock-analysis-worker", "role", serverRole)
		<-ctx.Done()
		return nil
	}

	select {
	case <-ctx.Done():
		return nil
	case <-httpComponent.Done():
		return httpComponent.Result()
	}
}

func requiresResearchflowComposition(role serverconfig.Role, ownerSessionEnabled, feedConfigured bool) bool {
	return role != serverconfig.RoleAPI || ownerSessionEnabled || feedConfigured
}

type notificationReceiverAdapter struct {
	receiver notificationbootstrap.EventReceiver
}

func (a notificationReceiverAdapter) Receive(ctx context.Context, raw []byte) error {
	if a.receiver == nil {
		return errors.New("Notification EventReceiver is not configured")
	}
	return a.receiver.Receive(ctx, raw)
}

// notificationPayloadSchemas collects producer-owned event schemas at the composition root.
func notificationPayloadSchemas() []eventcontract.PayloadSchema {
	payloadSchemas := researchflowbootstrap.NotificationPayloadSchemas()
	payloadSchemas = append(payloadSchemas, quantbootstrap.NotificationPayloadSchemas()...)
	return append(payloadSchemas, researchbootstrap.NotificationPayloadSchemas()...)
}

// newNotificationEventReceiver constructs Notification's validated Inbox acceptance path.
// Both Research and Researchflow relays share this stateless receiver over the same
// module-owned Inbox and FanoutWorkItem repositories.
func newNotificationEventReceiver(shared *serverresources.Resources, cfg serverconfig.ResearchNotificationRelay) (notificationbootstrap.EventReceiver, error) {
	if shared == nil || shared.DB == nil {
		return nil, errors.New("shared MariaDB resource is required for Notification EventReceiver")
	}
	receiver, err := notificationbootstrap.NewEventReceiver(
		shared.DB, os.DirFS("doc/notification/schema"), cfg.EventLimits, notificationPayloadSchemas(), platformtime.SystemClock{},
	)
	if err != nil {
		return nil, fmt.Errorf("创建 Notification EventReceiver 失败: %w", err)
	}
	return receiver, nil
}

// newResearchNotificationRelay connects the Research-owned Outbox Port to
// Notification's validated Inbox acceptance path. Both modules keep their own
// persistence and transaction boundaries.
func newResearchNotificationRelay(shared *serverresources.Resources, cfg serverconfig.ResearchNotificationRelay) (*serverrelay.ResearchOutboxRelay, error) {
	if shared == nil || shared.DB == nil {
		return nil, errors.New("shared MariaDB resource is required for Research Notification relay")
	}
	outbox, err := researchbootstrap.NewOutboxService(shared.DB)
	if err != nil {
		return nil, fmt.Errorf("创建 Research Outbox Service 失败: %w", err)
	}
	receiver, err := newNotificationEventReceiver(shared, cfg)
	if err != nil {
		return nil, err
	}
	return serverrelay.NewResearchOutboxRelay(outbox, notificationReceiverAdapter{receiver: receiver}, serverrelay.Config{
		WorkerID: cfg.WorkerID, BatchSize: cfg.BatchSize,
		PollInterval: cfg.PollInterval, LeaseDuration: cfg.LeaseDuration,
		RetryDelay: cfg.RetryDelay,
	}, slog.Default())
}

// newResearchflowNotificationRelay connects the Researchflow terminal Outbox
// to the same Notification EventReceiver. Capacity is explicit because the
// Run repository constructor requires the same database-wide admission limits
// used by CreateRun and Worker claims.
func newResearchflowNotificationRelay(
	shared *serverresources.Resources,
	persistence *researchflowbootstrap.Persistence,
	cfg serverconfig.ResearchNotificationRelay,
	capacity serverconfig.ResearchflowCapacity,
) (*serverrelay.ResearchflowNotificationRelay, error) {
	if shared == nil || shared.DB == nil || persistence == nil || !capacity.Configured {
		return nil, errors.New("shared MariaDB resource, Researchflow persistence and explicit capacity are required")
	}
	receiver, err := newNotificationEventReceiver(shared, cfg)
	if err != nil {
		return nil, err
	}
	publisher := serverrelay.NewResearchflowNotificationPublisher(notificationReceiverAdapter{receiver: receiver})
	dispatcher, err := persistence.NewOutboxDispatcher(publisher, researchflowbootstrap.OutboxDispatchConfig{
		WorkerID: cfg.WorkerID, BatchSize: cfg.BatchSize, MaxConcurrency: cfg.BatchSize,
		LeaseDuration: cfg.LeaseDuration, PublishTimeout: cfg.LeaseDuration / 2,
	})
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Outbox dispatcher: %w", err)
	}
	return serverrelay.NewResearchflowNotificationRelay(dispatcher, serverrelay.ResearchflowNotificationConfig{
		WorkerID: cfg.WorkerID, BatchSize: cfg.BatchSize,
		PollInterval: cfg.PollInterval, LeaseDuration: cfg.LeaseDuration,
		PublishTimeout: cfg.LeaseDuration / 2,
	}, slog.Default())
}

// newDiagnosticsService composes Server resource/schema checks with the
// deterministic News parser self-checks. Domain checks remain owned by News.
func newDiagnosticsService(
	shared *serverresources.Resources,
	registry *servermigration.Registry,
	newsConfig newscontract.Config,
	newsRepository *newsmodulebootstrap.Repository,
	marketDataModule *marketdatabootstrap.Module,
) (*serverdiagnostics.Service, error) {
	retentionBacklogCheck := newsmodulebootstrap.ObservationRetentionCheck(newsRepository)
	// Retention backlog is an operational signal, not an API process dependency;
	// it must be visible without taking the whole API process out of readiness.
	retentionBacklogCheck.Required = false
	newsChecks := []platformdiagnostics.Check{retentionBacklogCheck}
	feedChecks, err := newsmodulebootstrap.FeedSourceDiagnostics(newsConfig.FeedSources(), newsRepository)
	if err != nil {
		return nil, fmt.Errorf("创建 News Feed 诊断检查失败: %w", err)
	}
	newsChecks = append(newsChecks, feedChecks...)
	return serverdiagnostics.NewServiceWithMigration(
		shared, registry,
		newsmodulebootstrap.StorageChecks(newsRepository),
		newsmodulebootstrap.ParserChecks(),
		newsmodulebootstrap.ProviderConfigChecks(newsConfig),
		newsChecks,
		marketDataReadinessChecks(marketDataModule),
	)
}

func joinShutdownError(runErr, shutdownErr error) error {
	if shutdownErr == nil {
		return runErr
	}
	return errors.Join(runErr, fmt.Errorf("Server shutdown: %w", shutdownErr))
}

// stopConsumersThenCloseResources enforces the ownership boundary: all
// lifecycle-managed consumers must stop successfully before shared DB/Redis/HTTP
// resources close. If shutdown fails or times out, keep resources open so an
// in-flight consumer cannot use a closed connection pool; the process owner
// should then terminate the process rather than continue serving.
func stopConsumersThenCloseResources(
	ctx context.Context,
	stopConsumers func(context.Context) error,
	closeResources func() error,
) error {
	if stopConsumers != nil {
		if err := stopConsumers(ctx); err != nil {
			return fmt.Errorf("停止生命周期消费者失败；为避免在途任务访问已关闭资源，保留共享资源: %w", err)
		}
	}
	if closeResources == nil {
		return nil
	}
	return closeResources()
}

func newJSONLogger(rawLevel string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel(rawLevel)}))
}

func logLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// newMigrationRegistry assembles only module migrations already present in this
// root Go module. Module SQL remains in each module's storage package.
func newMigrationRegistry() (*servermigration.Registry, error) {
	registry := servermigration.NewRegistry()
	registrations := []struct {
		namespace  string
		migrations []platformstorage.Migration
	}{
		{namespace: marketdatabootstrap.MigrationNamespace, migrations: marketdatabootstrap.MigrationDefinitions()},
		{namespace: newsmodulebootstrap.MigrationNamespace, migrations: newsmodulebootstrap.MigrationDefinitions()},
		{namespace: platformsecurity.OwnerCredentialMigrationNamespace, migrations: platformsecurity.OwnerCredentialMigrations()},
		{namespace: researchbootstrap.MigrationNamespace, migrations: researchbootstrap.MigrationDefinitions()},
		{namespace: researchflowbootstrap.MigrationNamespace, migrations: researchflowbootstrap.MigrationDefinitions()},
		{namespace: quantbootstrap.MigrationNamespace, migrations: quantbootstrap.MigrationDefinitions()},
		{namespace: stockqabootstrap.MigrationNamespace, migrations: stockqabootstrap.MigrationDefinitions()},
		{namespace: notificationbootstrap.MigrationNamespace, migrations: notificationbootstrap.MigrationDefinitions()},
		{namespace: serversecurity.SecurityAuditMigrationNamespace, migrations: serversecurity.SecurityAuditMigrations()},
	}
	for _, registration := range registrations {
		if err := registry.Register(registration.namespace, registration.migrations); err != nil {
			return nil, fmt.Errorf("注册 %s Migration: %w", registration.namespace, err)
		}
	}
	return registry, nil
}
