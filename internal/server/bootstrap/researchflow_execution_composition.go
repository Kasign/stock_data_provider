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
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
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
	// Stage Output 读取 Port 由 Researchflow Persistence 创建；Quant Application 负责结果发现。
	stageOutputReader  researchflowbootstrap.StageOutputAssociationReader
	quantResultsForRun quantResultsForRunUseCase
	runRepository      researchflowbootstrap.OwnerStore
	runtimeStore       researchflowbootstrap.RuntimeStore
	outboxStore        researchflowbootstrap.OutboxStore
	templateRegistry   researchflowbootstrap.TemplatePublisher
	parameterSchemas   researchflowbootstrap.ParameterSchemaValidator
	applicability      researchflowbootstrap.ApplicabilityEvaluator
	workflowTemplates  []researchflowbootstrap.WorkflowTemplate
	resourcePolicies   researchflowbootstrap.ResourcePolicyResolver
	outputRegistries   researchflowbootstrap.StageOutputRegistryResolver
	stageExecutor      researchflowbootstrap.StageExecutor
	clock              researchflowbootstrap.DatabaseClock
	ids                researchflowbootstrap.IDGenerator
	llmProvider        llm.Provider
	llmModel           string
	llmCapabilities    llm.CapabilityState
}

func newResearchflowComposition(
	ctx context.Context,
	shared *serverresources.Resources,
	newsRepository newsmodulebootstrap.Repository,
	newsConfig newscontract.Config,
	capacity serverconfig.ResearchflowCapacity,
	dataModule *marketdatabootstrap.Module,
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
		llmProvider     llm.Provider
		llmModel        string
		llmCapabilities llm.CapabilityState
	)
	if len(llmConfigs) == 1 && llmConfigs[0].Configured {
		provider, err := llmtransport.NewResponsesAdapter(
			shared, llmConfigs[0].Provider, llmConfigs[0].APIKey,
			llmConfigs[0].Capabilities, llm.SystemClock{}, llmConfigs[0].Policy,
		)
		if err != nil {
			return nil, fmt.Errorf("compose LLM Provider: %w", err)
		}
		llmProvider = provider
		llmModel = llmConfigs[0].Provider.DefaultModel
		llmCapabilities = llmConfigs[0].Capabilities
	}

	newsCapabilities, err := newsmodulebootstrap.NewResearchflowCapabilities(
		ctx, newsConfig, shared.HTTPClient, newsRepository, newsFeedIngestID,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble News Researchflow capabilities: %w", err)
	}
	newsDeclaration := newsCapabilities.Declaration()

	var quantCapabilities *quantbootstrap.ResearchflowCapabilities
	var quantRepository quantbootstrap.ResultRepository
	if dataModule != nil {
		quantRepository, err = quantbootstrap.NewResultRepository(shared.DB)
		if err != nil {
			return nil, fmt.Errorf("create Quant module Result Repository: %w", err)
		}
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
				OrderBookSnapshotCreator: orderBookAdapter, OrderBookFactsReader: orderBookAdapter,
				LimitPoolSnapshotCreator: limitPoolAdapter, LimitPoolFactsReader: limitPoolAdapter,
				RiskDecisionIDs: quantRiskDecisionIDs{generator: researchflowIDGenerator{}},
				Repository:      quantRepository, Now: func() time.Time { return time.Now().UTC() },
				DailyBarsProviderCodes: providerCodes,
			})
			if err != nil {
				return nil, fmt.Errorf("assemble Quant Researchflow capabilities: %w", err)
			}
		}
	}
	declarations := []stageport.ModuleCapabilities{newsDeclaration}
	if quantCapabilities != nil {
		declarations = append(declarations, quantCapabilities.Declaration())
	}
	modulePolicies, err := researchflowbootstrap.BuildModuleResourcePolicies(declarations...)
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module ResourcePolicies: %w", err)
	}
	workflowSet, err := researchflowbootstrap.BuildModuleWorkflowSet(declarations, modulePolicies.Registry())
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module workflow set: %w", err)
	}
	workflowTemplates := workflowSet.Templates
	outputRegistries := workflowSet.OutputRegistries
	policyResolver := modulePolicies.Resolver()

	stageExecutor, err := researchflowbootstrap.BuildModuleStageExecutorDispatcher(declarations...)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Stage Executor dispatcher: %w", err)
	}

	persistence, err := researchflowbootstrap.NewPersistence(shared.DB, researchflowbootstrap.PersistenceConfig{
		MaxQueuedRuns: capacity.MaxQueuedRuns,
		MaxWorkers:    capacity.MaxWorkers,
	})
	if err != nil {
		return nil, fmt.Errorf("create Researchflow module persistence: %w", err)
	}
	runRepository := persistence.OwnerStore()
	runtimeStore := persistence.RuntimeStore()
	outboxStore := persistence.OutboxStore()
	templateRegistry := persistence.TemplateRegistry()
	clock := persistence.DatabaseClock()
	// Stage Output 身份读取由 Researchflow Bootstrap 创建，并供 Quant Result 与 News Evidence 关联校验复用。
	stageOutputReader := persistence.StageOutputReader()
	// 任一已装配的 Quant Stage 都要求授权读取路径：只按 quant.sma20 判断会漏掉
	// 仅含其它 Quant Stage 的装配。四个 Stage 共用同一张 quant_results 表与同一套
	// 授权读取链，因此任一已装配 Stage 的 repository 都足以建立 GetResult。
	var quantResultRepository quantbootstrap.ResultRepository
	if quantCapabilities != nil {
		quantResultRepository = quantRepository
	}
	var quantResultReader *researchflowQuantResultReader
	var quantResultsForRun quantResultsForRunUseCase
	if quantResultRepository != nil {
		associationVerifier, associationErr := quantbootstrap.NewResultAssociationVerifier(
			quantRunStageReaderAdapter{runs: runRepository},
			quantStageOutputAssociationReader{reader: stageOutputReader},
		)
		if associationErr != nil {
			return nil, fmt.Errorf("create Quant Result Association verifier: %w", associationErr)
		}
		getQuantResult, getResultErr := quantbootstrap.NewAuthorizedResultReader(
			shared.DB, quantResultRepository, associationVerifier,
			researchflowWorkerPrincipalResolver{}, func() time.Time { return time.Now().UTC() },
		)
		if getResultErr != nil {
			return nil, fmt.Errorf("create Quant authorized GetResult Application Service: %w", getResultErr)
		}
		quantResultReader = &researchflowQuantResultReader{getResult: getQuantResult}
		quantResultsForRun, err = quantbootstrap.NewGetResultsForRun(
			quantStageOutputAssociationReader{reader: stageOutputReader}, quantResultReader,
		)
		if err != nil {
			return nil, fmt.Errorf("create Quant GetResultsForRun Application Service: %w", err)
		}
	}
	if err := newsCapabilities.PublishPolicies(ctx, newsRepository); err != nil {
		return nil, fmt.Errorf("publish News Feed policy snapshots: %w", err)
	}

	// News Evidence 侧与 Quant 同构的关联校验 + 授权读取。GetEvidence 复用组合根
	// 已持有的 newsRepository，不改 News 授权读取内核，也不改 bootstrap.go 的装配顺序。
	// 与 Quant 分开：身份模型（NewsID 对内容寻址 result_id）、策略锁表与授权主体都不同。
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

	return &researchflowComposition{
		newsCapabilities: newsCapabilities, quantCapabilities: quantCapabilities,
		quantResultReader: quantResultReader, newsEvidenceReader: newsEvidenceReader,
		stageOutputReader: stageOutputReader, quantResultsForRun: quantResultsForRun,
		runRepository: runRepository, runtimeStore: runtimeStore, outboxStore: outboxStore,
		templateRegistry:  templateRegistry,
		workflowTemplates: workflowTemplates, resourcePolicies: policyResolver,
		parameterSchemas: workflowSet.ParameterSchemas, applicability: workflowSet.Applicability,
		outputRegistries: outputRegistries, stageExecutor: stageExecutor,
		clock: clock, ids: researchflowIDGenerator{},
		llmProvider: llmProvider, llmModel: llmModel, llmCapabilities: llmCapabilities,
	}, nil
}

// readQuantResultForRun is the single domain entry point for post-terminal
// "result read-back verification". It goes exclusively through
// researchflowQuantResultReader.Read so the trusted in-process Worker identity
// is injected at that boundary only: HTTP input cannot construct the marker and
// cannot bypass the Run/Stage association check or the current-policy guard.
func (composition *researchflowComposition) readQuantResultForRun(
	ctx context.Context,
	runRef, resultID string,
) (quantresult.Envelope, error) {
	if composition == nil || composition.quantResultReader == nil {
		return quantresult.Envelope{}, errResearchflowWorkerPrincipalUnavailable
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
	request newsapp.GetEvidenceRequest,
) (newsapp.ResearchEvidenceRecord, error) {
	if composition == nil || composition.newsEvidenceReader == nil {
		return newsapp.ResearchEvidenceRecord{}, newsapp.ErrEvidenceAssociationUnavailable
	}
	return composition.newsEvidenceReader.Read(ctx, runRef, request)
}

// publishWorkflowTemplate publishes each preflighted immutable definition.
// Existing identical versions are idempotent; conflicting content aborts Server startup.
func (c *researchflowComposition) publishWorkflowTemplate(ctx context.Context) error {
	if c == nil || c.templateRegistry == nil || len(c.workflowTemplates) == 0 {
		return errors.New("Researchflow workflow template registry is not configured")
	}
	if ctx == nil {
		return errors.New("Researchflow workflow template publication context is required")
	}
	for _, workflowTemplate := range c.workflowTemplates {
		if err := c.templateRegistry.Publish(ctx, workflowTemplate); err != nil {
			return fmt.Errorf("publish Researchflow workflow template %s@%s: %w", workflowTemplate.Ref, workflowTemplate.Version, err)
		}
	}
	return nil
}
