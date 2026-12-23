package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	stageport "example.com/stock-analysis-flow/internal/researchflow/stageport"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	"example.com/stock-analysis-flow/internal/server/llmtransport"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// researchflowComposition contains shared execution dependencies. Owner Session
// identity remains outside this composition so Worker-only processes can assemble it.
type researchflowComposition struct {
	newsCapabilities   *newsmodulebootstrap.ResearchflowCapabilities
	quantCapabilities  *quantbootstrap.ResearchflowCapabilities
	quantResultReader  *researchflowQuantResultReader
	newsEvidenceReader *researchflowNewsEvidenceReader
	researchService    researchbootstrap.Service
	// Stage Output 读取 Port 由 Researchflow Persistence 创建；Quant Application 负责结果发现。
	stageOutputReader  researchflowbootstrap.StageOutputAssociationReader
	quantResultsForRun quantResultsForRunUseCase
	runRepository      researchflowbootstrap.RunStageReader
	persistence        *researchflowbootstrap.Persistence
	workflowSet        *researchflowbootstrap.ModuleWorkflowSet
	moduleCapabilities []stageport.ModuleCapabilities
	clock              researchflowbootstrap.DatabaseClock
	ids                researchflowbootstrap.IDGenerator
	llmProvider        llm.Provider
	llmModel           string
	llmCapabilities    llm.CapabilityState
	// projector is the single complete-report producer. It is nil whenever the
	// deployment cannot serve a complete report; Run admission is then refused
	// for output_kind=complete_report templates.
	projector researchflowbootstrap.ReportProjector
}

func newResearchflowComposition(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository *newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	dataModule *marketdatabootstrap.Module,
	llmConfigs ...serverconfig.LLM,
) (*researchflowComposition, error) {
	return newResearchflowCompositionWithSearchProviderSet(ctx, shared, newsRepository, newsConfig, capacity, dataModule, nil, llmConfigs...)
}

// newResearchflowCompositionWithLLM 接收 Root Server 已创建的 Provider，避免在 Researchflow 内重复创建。
func newResearchflowCompositionWithLLM(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository *newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	dataModule *marketdatabootstrap.Module,
	llmRuntime *serverLLMComposition,
) (*researchflowComposition, error) {
	return newResearchflowCompositionWithDependencies(ctx, shared, newsRepository, newsConfig, capacity, dataModule, nil, llmRuntime)
}

// newResearchflowCompositionWithSearchProviderSet 是 Server 的“总接线处”。
// 它不负责执行新闻搜索或计算指标，而是把 Data、News、Quant、Researchflow 和 LLM 的现有能力连接起来。
// 可以把各模块想成独立工具箱：这里负责把正确的工具交给正确的流程，不复制工具箱内部的业务代码。
func newResearchflowCompositionWithSearchProviderSet(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository *newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	dataModule *marketdatabootstrap.Module,
	searchProviders newsapp.ProviderSet,
	llmConfigs ...serverconfig.LLM,
) (*researchflowComposition, error) {
	return newResearchflowCompositionWithDependencies(ctx, shared, newsRepository, newsConfig, capacity, dataModule, searchProviders, nil, llmConfigs...)
}

func newResearchflowCompositionWithDependencies(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository *newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	dataModule *marketdatabootstrap.Module,
	searchProviders newsapp.ProviderSet,
	llmRuntime *serverLLMComposition,
	llmConfigs ...serverconfig.LLM,
) (*researchflowComposition, error) {
	if ctx == nil || shared == nil || shared.DB == nil || shared.HTTPClient == nil || newsRepository == nil {
		return nil, errors.New("Researchflow composition requires shared MariaDB and Platform HTTP Client resources")
	}
	if !capacity.Configured {
		return nil, errors.New("Researchflow composition requires explicit database-wide capacity configuration")
	}
	if len(llmConfigs) > 1 {
		return nil, errors.New("Researchflow composition accepts at most one LLM configuration")
	}
	var (
		llmProvider       llm.Provider
		llmProviderID     string
		llmModel          string
		llmRequestTimeout time.Duration
		llmCapabilities   llm.CapabilityState
	)
	if llmRuntime != nil {
		// Root Server 已创建 Provider；报告生成直接复用，不再创建第二个 Adapter。
		llmProvider = llmRuntime.provider
		llmProviderID = llmRuntime.providerID
		llmModel = llmRuntime.modelID
		llmRequestTimeout = llmRuntime.requestTimeout
		llmCapabilities = llmRuntime.capabilities
	} else if len(llmConfigs) == 1 && llmConfigs[0].Configured {
		// 保留内部构造入口供旧的组合单元测试使用；Root Server 生产路径必须走共享 Provider。
		provider, err := llmtransport.NewResponsesAdapter(
			shared, llmConfigs[0].Provider, llmConfigs[0].APIKey,
			llmConfigs[0].Capabilities, llm.SystemClock{}, llmConfigs[0].Policy,
		)
		if err != nil {
			return nil, fmt.Errorf("compose LLM Provider: %w", err)
		}
		llmProvider = provider
		llmProviderID = llmConfigs[0].Provider.ProviderID
		llmModel = llmConfigs[0].Provider.DefaultModel
		llmRequestTimeout = llmConfigs[0].RequestTimeout
		llmCapabilities = llmConfigs[0].Capabilities
	}

	var (
		err              error
		newsCapabilities *newsmodulebootstrap.ResearchflowCapabilities
	)
	if searchProviders == nil {
		newsCapabilities, err = newsmodulebootstrap.NewResearchflowCapabilities(
			ctx, newsConfig, shared.HTTPClient, newsRepository, newsFeedIngestID,
		)
	} else {
		newsCapabilities, err = newsmodulebootstrap.NewResearchflowCapabilitiesWithProviderSet(
			ctx, newsConfig, shared.HTTPClient, newsRepository, newsFeedIngestID, searchProviders,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("assemble News Researchflow capabilities: %w", err)
	}
	newsDeclaration := newsCapabilities.Declaration()

	// Quant 的输入来自 Data，因此这里先建立 Data → Quant 的适配器。
	// 适配器负责把 Data 的数据结构转换成 Quant 约定的接口，Quant 不直接依赖 Data 内部类型。
	var quantCapabilities *quantbootstrap.ResearchflowCapabilities
	if dataModule != nil {
		providerCodes := dailyBarsProviderCodes(dataModule)
		if len(providerCodes) > 0 {
			dailyBarsAdapter, adapterErr := newQuantDataSnapshotAdapter(dataModule)
			if adapterErr != nil {
				return nil, fmt.Errorf("create Quant DailyBars Snapshot bridge: %w", adapterErr)
			}
			tradingFactsAdapter, adapterErr := newQuantTradingFactsAdapter(dataModule)
			if adapterErr != nil {
				return nil, fmt.Errorf("create Quant trading-facts bridge: %w", adapterErr)
			}
			orderBookAdapter, adapterErr := newQuantOrderBookFactsAdapter(dataModule)
			if adapterErr != nil {
				return nil, fmt.Errorf("create Quant order-book bridge: %w", adapterErr)
			}
			limitPoolAdapter, adapterErr := newQuantLimitPoolFactsAdapter(dataModule)
			if adapterErr != nil {
				return nil, fmt.Errorf("create Quant limit-pool bridge: %w", adapterErr)
			}
			quantCapabilities, err = quantbootstrap.NewResearchflowCapabilities(quantbootstrap.ResearchflowDependencies{
				DailyBarsSnapshotCreator: dailyBarsAdapter, CloseSeriesSnapshotReader: dailyBarsAdapter,
				TradingFactsSnapshotCreator: tradingFactsAdapter, TradingFactsReader: tradingFactsAdapter,
				TradingFactsPreparer:     tradingFactsAdapter,
				OrderBookFactsPreparer:   orderBookAdapter,
				LimitPoolFactsPreparer:   limitPoolAdapter,
				DailyBarsPreparer:        dataModule,
				OrderBookSnapshotCreator: orderBookAdapter, OrderBookFactsReader: orderBookAdapter,
				LimitPoolSnapshotCreator: limitPoolAdapter, LimitPoolFactsReader: limitPoolAdapter,
				RiskDecisionIDs: quantRiskDecisionIDs{generator: researchflowIDGenerator{}},
				DB:              shared.DB, Now: func() time.Time { return time.Now().UTC() },
				DailyBarsProviderCodes: providerCodes,
			})
			if err != nil {
				return nil, fmt.Errorf("assemble Quant Researchflow capabilities: %w", err)
			}
		}
	}
	// 把已装配模块的能力声明收集起来。后面的 Researchflow 根据这些声明生成模板和输出注册表。
	// 注意：声明代表当前部署真实具备的能力，不是简单列出代码仓库里理论上存在的所有功能。
	declarations := []stageport.ModuleCapabilities{newsDeclaration}
	if quantCapabilities != nil {
		declarations = append(declarations, quantCapabilities.Declaration())
	}
	modulePolicies, err := researchflowbootstrap.BuildModuleResourcePolicies(declarations...)
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module ResourcePolicies: %w", err)
	}
	// 创建 Researchflow 持久化能力。Run、Stage、Attempt 和 Stage Output 都要进入数据库，
	// 不能只保存在浏览器状态里；用户换浏览器或设备后仍然需要读取同一次研究。
	persistence, err := researchflowbootstrap.NewPersistence(shared.DB, researchflowbootstrap.PersistenceConfig{
		MaxQueuedRuns: capacity.MaxQueuedRuns,
		MaxWorkers:    capacity.MaxWorkers,
	})
	if err != nil {
		return nil, fmt.Errorf("create Researchflow module persistence: %w", err)
	}
	runRepository := persistence.RunStageReader()
	clock := persistence.DatabaseClock()
	// Stage Output 身份读取由 Researchflow Bootstrap 创建，并供 Quant Result 与 News Evidence 关联校验复用。
	stageOutputReader := persistence.StageOutputReader()
	// 任一已装配的 Quant Stage 都要求授权读取路径：只按 quant.sma20 判断会漏掉
	// 仅含其它 Quant Stage 的装配。四个 Stage 共用同一张 quant_results 表与同一套
	// 授权读取链，因此任一已装配 Stage 的 repository 都足以建立 GetResult。
	// 报告生成时读取 Quant 结果，必须先证明结果属于当前 Run 的对应 Stage。
	// 因此先建立“Run ↔ Stage ↔ Output ↔ Quant Result”的关联校验，再调用 Quant 自己的授权读取用例。
	var quantResultReader *researchflowQuantResultReader
	var quantResultsForRun quantResultsForRunUseCase
	if quantCapabilities != nil {
		associationVerifier, associationErr := quantbootstrap.NewResultAssociationVerifier(
			quantRunStageReaderAdapter{runs: runRepository},
			quantStageOutputAssociationReader{reader: stageOutputReader},
		)
		if associationErr != nil {
			return nil, fmt.Errorf("create Quant Result Association verifier: %w", associationErr)
		}
		getQuantResult, getResultErr := quantCapabilities.NewGetResult(
			associationVerifier, researchflowWorkerPrincipalResolver{},
			func() time.Time { return time.Now().UTC() },
		)
		if getResultErr != nil {
			return nil, fmt.Errorf("create Quant GetResult Application Service: %w", getResultErr)
		}
		quantResultReader = &researchflowQuantResultReader{getResult: getQuantResult}
		quantResultsForRun, err = quantbootstrap.NewGetResultsForRun(
			quantRunStageReaderAdapter{runs: runRepository},
			quantStageOutputAssociationReader{reader: stageOutputReader}, quantResultReader,
		)
		if err != nil {
			return nil, fmt.Errorf("create Quant GetResultsForRun Application Service: %w", err)
		}
	}
	// 策略 Stage 需要先拿到 Researchflow 的持久化 Run/Stage Reader 和可信 Quant Result Reader。
	// 因此先完成上面的持久化与结果读取装配，再把这两个现有端口交给 Quant。
	if quantCapabilities != nil && quantResultsForRun != nil {
		if err := quantCapabilities.ConfigureStrategyEvaluation(
			quantRunStageReaderAdapter{runs: runRepository}, quantResultsForRun,
		); err != nil {
			return nil, fmt.Errorf("configure Quant strategy evaluation Stage: %w", err)
		}
		declarations[len(declarations)-1] = quantCapabilities.Declaration()
	}
	workflowSet, err := researchflowbootstrap.BuildModuleWorkflowSet(declarations, modulePolicies)
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module workflow set: %w", err)
	}

	if err := newsCapabilities.PublishPolicies(ctx, newsRepository); err != nil {
		return nil, fmt.Errorf("publish News Feed policy snapshots: %w", err)
	}

	// News Evidence 侧与 Quant 同构的关联校验 + 授权读取。GetEvidence 复用组合根
	// 已持有的 newsRepository，不改 News 授权读取内核，也不改 bootstrap.go 的装配顺序。
	// 与 Quant 分开：身份模型（NewsID 对内容寻址 result_id）、策略锁表与授权主体都不同。
	// News Evidence 使用 News 自己的授权读取逻辑。这里再增加 Run 与 Evidence 的关联验证，
	// 确保报告只能读取当前 Run 实际关联的新闻证据，而不是数据库里任意一条新闻。
	getNewsEvidence, err := newsmodulebootstrap.NewResearchEvidenceReader(newsRepository)
	if err != nil {
		return nil, fmt.Errorf("create News authorized Evidence reader: %w", err)
	}
	newsEvidenceVerifier, err := newsmodulebootstrap.NewRunEvidenceAssociationVerifier(
		newsEvidenceRunStageReaderAdapter{runs: runRepository},
		newsEvidenceStageOutputReaderAdapter{reader: stageOutputReader},
	)
	if err != nil {
		return nil, fmt.Errorf("create News Run↔Evidence association verifier: %w", err)
	}
	newsEvidenceReader := &researchflowNewsEvidenceReader{
		verifier: newsEvidenceVerifier,
		read:     getNewsEvidence,
	}

	// 报告投影是唯一一个 "Run 终态 → 完整报告" 生产者。它只在 Quant 结果读取路径
	// 已装配时构造；否则创建报告型 Run 会在准入阶段被拒绝。投影器本身由
	// Researchflow Bootstrap 组装，Server 只提供 Run 绑定的中立输入与可信身份。
	// Report Projector 是完整报告的唯一生产者：把已验证的 Quant 结果、News Evidence 和 Research 结论组合起来。
	// 如果必要的 Quant 读取能力没有装配，就不创建 Projector；报告型 Run 会在创建时被拒绝，
	// 避免所有 Stage 都执行完了，最后才发现根本没有生成完整报告的能力。
	var (
		reportProjector researchflowbootstrap.ReportProjector
		researchService researchbootstrap.Service
	)
	if quantCapabilities != nil && quantResultsForRun != nil {
		researchRepositories, repoErr := researchbootstrap.NewRepositories(shared.DB)
		if repoErr != nil {
			return nil, fmt.Errorf("assemble Research repositories for report projection: %w", repoErr)
		}
		reportCallerRef := reportProjectionCallerRef(declarations)
		var serviceErr error
		reportQuantSource := &runQuantResultSource{results: quantResultsForRun}
		researchService, serviceErr = researchbootstrap.NewServiceWithClaims(
			researchRepositories, researchEvidenceQuery{reader: getNewsEvidence}, reportCallerRef,
		)
		if serviceErr != nil {
			return nil, fmt.Errorf("assemble Research service for report projection: %w", serviceErr)
		}
		runReader := persistence.RunReader()
		materializer := &runEvidenceMaterializer{
			identities:   newsEvidenceVerifier,
			readEvidence: newsEvidenceReader.Read,
			research:     researchService,
			ledger:       persistence.RunEvidenceLedger(),
			callerRef:    reportCallerRef,
			systemAsOf: func(ctx context.Context, runRef string) (time.Time, error) {
				run, readErr := runReader.GetRun(ctx, runRef)
				if readErr != nil {
					return time.Time{}, readErr
				}
				return run.Run.SystemAsOf.UTC(), nil
			},
			publishedAtTo: func(ctx context.Context, runRef string) (time.Time, error) {
				// 复用当前 Run 已授权的 Quant 结果，取得用户实际研究的 TradeDate。
				// 新闻发布时间必须不晚于该日期，不能只按 Run 创建时的真实系统时间过滤。
				results, readErr := reportQuantSource.ReadQuantResults(ctx, runRef)
				if readErr != nil {
					return time.Time{}, readErr
				}
				return reportNewsPublishedAtCutoff(results)
			},
			now: func() time.Time { return time.Now().UTC() },
		}
		if materializer.ledger == nil {
			return nil, errors.New("Researchflow Run Evidence ledger is unavailable for report projection")
		}
		projector, projectorErr := researchflowbootstrap.NewReportProjector(
			reportProjectionInputs{
				evidence: materializer,
				quant:    reportQuantSource,
			},
			researchService,
			researchflowbootstrap.ReportProjectionConfig{
				CallerRef: reportCallerRef, Purpose: reportProjectionPurpose,
				NowUTC:                clock.NowUTC,
				Model:                 llmProvider,
				ModelProviderID:       llmProviderID,
				ModelID:               llmModel,
				MaxOutputTokens:       reportProjectionMaxOutputTokens,
				ModelTimeout:          llmRequestTimeout,
				IDs:                   researchflowIDGenerator{},
				QuantStageResultTypes: quantCapabilities.ResearchflowStageResultTypes(),
			},
		)
		if projectorErr != nil {
			return nil, fmt.Errorf("assemble complete report projector: %w", projectorErr)
		}
		reportProjector = projector
	}

	return &researchflowComposition{
		newsCapabilities: newsCapabilities, quantCapabilities: quantCapabilities,
		quantResultReader: quantResultReader, newsEvidenceReader: newsEvidenceReader,
		stageOutputReader: stageOutputReader, quantResultsForRun: quantResultsForRun,
		runRepository: runRepository,
		persistence:   persistence, workflowSet: workflowSet,
		moduleCapabilities: declarations,
		clock:              clock, ids: researchflowIDGenerator{},
		llmProvider: llmProvider, llmModel: llmModel, llmCapabilities: llmCapabilities,
		projector: reportProjector, researchService: researchService,
	}, nil
}

// readQuantResultForRun is the single domain entry point for post-terminal
// "result read-back verification". It goes exclusively through
// researchflowQuantResultReader.Read so the trusted in-process Worker identity
// is injected at that boundary only: HTTP input cannot construct the marker and
// cannot bypass the Run/Stage association check or the Run association check.
func (composition *researchflowComposition) readQuantResultForRun(
	ctx context.Context,
	runRef, resultID string,
) (quantcontract.ResultEnvelope, error) {
	if composition == nil || composition.quantResultReader == nil {
		return quantcontract.ResultEnvelope{}, errResearchflowWorkerPrincipalUnavailable
	}
	return composition.quantResultReader.Read(ctx, runRef, resultID)
}

// readNewsEvidenceForRun is the News-side counterpart of readQuantResultForRun.
// The reader verifies the Run↔Evidence association before delegating to the
// existing News GetEvidence use case; runRef is supplied by the trusted
// in-process execution boundary, never by HTTP input.
func (composition *researchflowComposition) readNewsEvidenceForRun(
	ctx context.Context,
	runRef string,
	request newscontract.GetEvidenceRequest,
) (newscontract.ResearchEvidenceRecord, error) {
	if composition == nil || composition.newsEvidenceReader == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAssociationUnavailable
	}
	return composition.newsEvidenceReader.Read(ctx, runRef, request)
}

// publishWorkflowTemplate publishes each preflighted immutable definition.
// Existing identical versions are idempotent; conflicting content aborts Server startup.
func (c *researchflowComposition) publishWorkflowTemplate(ctx context.Context) error {
	if c == nil || c.persistence == nil || c.workflowSet == nil {
		return errors.New("Researchflow workflow template registry is not configured")
	}
	if ctx == nil {
		return errors.New("Researchflow workflow template publication context is required")
	}
	return c.persistence.PublishWorkflowSet(ctx, c.workflowSet)
}
