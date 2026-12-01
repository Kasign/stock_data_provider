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
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	"example.com/stock-analysis-flow/internal/server/llmtransport"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// researchflowComposition contains shared execution dependencies. Owner Session
// identity remains outside this composition so Worker-only processes can assemble it.
type researchflowComposition struct {
	newsCapabilities   *newsmodulebootstrap.ResearchflowCapabilities
	newsRegistry       *researchflowbootstrap.Registry
	quantCapabilities  *quantbootstrap.ResearchflowCapabilities
	quantResultReader  *researchflowQuantResultReader
	newsEvidenceReader *researchflowNewsEvidenceReader
	// stageOutputReader 与 quantResultRead 是阶段 2.3 结果读取的窄端口。
	// 二者复用 2.2 已装配的同一对象，不新建平行读取路径（AGENTS.md 规则 15）。
	stageOutputReader quantStageOutputReader
	quantResultRead   quantResultReadUseCase
	quantStage        *quantSMA20StageComposition
	quantFactorStage  *quantFactorStageComposition
	quantTrendStage   *quantTrendStageComposition
	quantRiskStage    *quantRiskStageComposition
	runRepository     researchflowbootstrap.PersistenceStore
	templateRegistry  researchflowbootstrap.TemplatePublisher
	workflowTemplates []researchflowbootstrap.WorkflowTemplate
	resourcePolicies  researchflowbootstrap.ResourcePolicyResolver
	parameterSchemas  *researchflowbootstrap.ParameterSchemaStore
	applicability     researchflowbootstrap.ApplicabilityEvaluator
	outputRegistries  researchflowbootstrap.StageOutputRegistryResolver
	stageExecutor     researchflowbootstrap.StageExecutor
	clock             researchflowbootstrap.DatabaseClock
	ids               researchflowbootstrap.IDGenerator
	llmProvider       llm.Provider
	llmModel          string
	llmCapabilities   llm.CapabilityState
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
	newsRegistry, err := researchflowbootstrap.BuildStageOutputRegistry(newsDeclaration.OutputRegistries[0])
	if err != nil {
		return nil, fmt.Errorf("build News Stage Output Registry: %w", err)
	}
	newsProviderCodes := []string{}
	newsSourceEndpointRefs := []string{}
	for _, inventory := range newsDeclaration.ResourceInventories {
		switch inventory.PolicyRef {
		case researchflowbootstrap.NewsSearchConfiguredProvidersRef:
			newsProviderCodes = append([]string(nil), inventory.Values...)
		case researchflowbootstrap.NewsFeedConfiguredSourcesRef:
			newsSourceEndpointRefs = append([]string(nil), inventory.Values...)
		}
	}
	policyRegistry, err := researchflowbootstrap.NewResourcePolicyRegistry()
	if err != nil {
		return nil, fmt.Errorf("create Researchflow ResourcePolicy Registry: %w", err)
	}
	providerInventories := map[string][]string{
		researchflowbootstrap.NewsSearchConfiguredProvidersRef: append([]string(nil), newsProviderCodes...),
		researchflowbootstrap.QuantDailyBarsProvidersRef:       {},
	}
	sourceEndpointInventories := make(map[string][]string)
	if len(newsSourceEndpointRefs) > 0 {
		sourceEndpointInventories[researchflowbootstrap.NewsFeedConfiguredSourcesRef] = append([]string(nil), newsSourceEndpointRefs...)
		if _, err := policyRegistry.ResolveSourceEndpoints(researchflowbootstrap.NewsFeedConfiguredSourcesRef, newsSourceEndpointRefs); err != nil {
			return nil, fmt.Errorf("validate assembled News Feed Source/Endpoint inventory: %w", err)
		}
	}
	if len(newsProviderCodes) > 0 {
		if _, err := policyRegistry.Resolve(researchflowbootstrap.NewsSearchConfiguredProvidersRef, newsProviderCodes); err != nil {
			return nil, fmt.Errorf("validate assembled News Provider inventory: %w", err)
		}
	}

	var quantCapabilities *quantbootstrap.ResearchflowCapabilities
	var quantStage *quantSMA20StageComposition
	var quantFactorStage *quantFactorStageComposition
	var quantTrendStage *quantTrendStageComposition
	var quantRiskStage *quantRiskStageComposition
	var quantRepository quantbootstrap.ResultRepository
	if dataModule != nil {
		quantRepository, err = quantbootstrap.NewResultRepository(shared.DB)
		if err != nil {
			return nil, fmt.Errorf("create Quant module Result Repository: %w", err)
		}
		providerCodes := quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)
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
				Repository: quantRepository, Now: func() time.Time { return time.Now().UTC() },
				DailyBarsProviderCodes: providerCodes,
			})
			if err != nil {
				return nil, fmt.Errorf("assemble Quant Researchflow capabilities: %w", err)
			}
		}
		quantStage, err = newQuantSMA20StageComposition(dataModule, quantRepository)
		if err != nil {
			return nil, fmt.Errorf("compose Quant SMA20 Stage: %w", err)
		}
		quantFactorStage, err = newQuantFactorStageComposition(dataModule, quantRepository)
		if err != nil {
			return nil, fmt.Errorf("compose Quant Factor Stage: %w", err)
		}
		quantTrendStage, err = newQuantTrendStageComposition(dataModule, quantRepository)
		if err != nil {
			return nil, fmt.Errorf("compose Quant Trend Stage: %w", err)
		}
		quantRiskStage, err = newQuantRiskStageComposition(dataModule, quantRepository)
		if err != nil {
			return nil, fmt.Errorf("compose Quant Risk Stage: %w", err)
		}
		if quantCapabilities != nil {
			registriesByStage := make(map[string]*researchflowbootstrap.StageOutputRegistry)
			for _, descriptor := range quantCapabilities.Declaration().OutputRegistries {
				registry, registryErr := researchflowbootstrap.BuildStageOutputRegistry(descriptor)
				if registryErr != nil {
					return nil, fmt.Errorf("build Quant Stage Output Registry %q: %w", descriptor.Version, registryErr)
				}
				for _, entry := range descriptor.Entries {
					registriesByStage[entry.StageCode] = registry
				}
			}
			if quantStage != nil {
				quantStage.registry = registriesByStage[quantbootstrap.QuantSMA20StageCode]
			}
			if quantFactorStage != nil {
				quantFactorStage.registry = registriesByStage[quantbootstrap.QuantFactorStageCode]
			}
			if quantTrendStage != nil {
				quantTrendStage.registry = registriesByStage[quantbootstrap.QuantTrendStageCode]
			}
			if quantRiskStage != nil {
				quantRiskStage.registry = registriesByStage[quantbootstrap.QuantRiskStageCode]
			}
		}
	}
	if quantCapabilities != nil {
		for _, inventory := range quantCapabilities.Declaration().ResourceInventories {
			if inventory.PolicyRef == quantbootstrap.QuantDailyBarsProvidersRef {
				providerInventories[inventory.PolicyRef] = append([]string(nil), inventory.Values...)
			}
		}
	}

	parameterSchemas, err := researchflowbootstrap.NewParameterSchemaValidator()
	if err != nil {
		return nil, fmt.Errorf("create Researchflow parameter Schema Validator: %w", err)
	}

	// All Quant templates share the Researchflow-owned parameter Schema Validator.
	// Per-Stage Applicability evaluators remain specific to their frozen rules.
	if quantStage != nil {
		quantStage.parameterSchemas = parameterSchemas
		quantStage.applicability = quantSMA20ApplicabilityEvaluator{}
	}
	if quantFactorStage != nil {
		quantFactorStage.parameterSchemas = parameterSchemas
		quantFactorStage.applicability = quantFactorApplicabilityEvaluator{}
	}
	if quantTrendStage != nil {
		quantTrendStage.parameterSchemas = parameterSchemas
		quantTrendStage.applicability = quantTrendApplicabilityEvaluator{}
	}
	if quantRiskStage != nil {
		quantRiskStage.parameterSchemas = parameterSchemas
		quantRiskStage.applicability = quantRiskApplicabilityEvaluator{}
	}

	workflowTemplates := make([]researchflowbootstrap.WorkflowTemplate, 0, 6)
	newsTemplate, err := researchflowbootstrap.BuildNewsSearchWorkflowTemplate(
		newsRegistry, policyRegistry, parameterSchemas, researchflowApplicabilityEvaluator{},
		newsmodulebootstrap.NewsSearchStageOutputRegistryVersion, newsmodulebootstrap.NewsFeedStageOutputRegistryVersion,
	)
	if err != nil {
		return nil, fmt.Errorf("preflight News Search workflow template: %w", err)
	}
	workflowTemplates = append(workflowTemplates, newsTemplate)
	if len(newsSourceEndpointRefs) > 0 {
		feedTemplate, templateErr := researchflowbootstrap.BuildNewsFeedWorkflowTemplate(
			newsRegistry, policyRegistry, parameterSchemas, researchflowApplicabilityEvaluator{},
			newsmodulebootstrap.NewsFeedStageOutputRegistryVersion, newsSourceEndpointRefs,
		)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight News Feed workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, feedTemplate)
	}
	if quantStage != nil {
		quantTemplate, templateErr := buildQuantSMA20WorkflowTemplate(quantStage, policyRegistry)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight Quant SMA20 workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, quantTemplate)
	}
	if quantFactorStage != nil {
		factorTemplate, templateErr := buildQuantFactorWorkflowTemplate(quantFactorStage, policyRegistry)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight Quant Factor workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, factorTemplate)
	}
	if quantTrendStage != nil {
		trendTemplate, templateErr := buildQuantTrendWorkflowTemplate(quantTrendStage, policyRegistry)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight Quant Trend workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, trendTemplate)
	}
	if quantRiskStage != nil {
		riskTemplate, templateErr := buildQuantRiskWorkflowTemplate(quantRiskStage, policyRegistry)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight Quant Risk workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, riskTemplate)
	}
	// The four-Stage parallel template is only assembled when every Quant Stage
	// is configured; otherwise its combined Registry would reference missing
	// entries. Same gate as the single-Stage Quant templates.
	var quantResearchRegistry *researchflowbootstrap.Registry
	if quantStage != nil && quantFactorStage != nil && quantTrendStage != nil && quantRiskStage != nil {
		researchTemplate, combined, templateErr := buildQuantResearchWorkflowTemplate(
			quantStage.registry, quantFactorStage.registry, quantTrendStage.registry, quantRiskStage.registry,
			policyRegistry,
		)
		if templateErr != nil {
			return nil, fmt.Errorf("preflight Quant Research workflow template: %w", templateErr)
		}
		workflowTemplates = append(workflowTemplates, researchTemplate)
		quantResearchRegistry = combined
	}

	policyResolver := configuredResourcePolicyResolver{
		registry: policyRegistry, providerCodesByRef: providerInventories,
		sourceEndpointRefsByRef: sourceEndpointInventories,
	}
	// News Search and Feed share the exact combined immutable Registry.
	outputRegistriesList := []*researchflowbootstrap.Registry{newsRegistry}
	if quantStage != nil {
		outputRegistriesList = append(outputRegistriesList, quantStage.registry)
	}
	if quantFactorStage != nil {
		outputRegistriesList = append(outputRegistriesList, quantFactorStage.registry)
	}
	if quantTrendStage != nil {
		outputRegistriesList = append(outputRegistriesList, quantTrendStage.registry)
	}
	if quantRiskStage != nil {
		outputRegistriesList = append(outputRegistriesList, quantRiskStage.registry)
	}
	// The combined Registry and quant.research template must be published together.
	if quantResearchRegistry != nil {
		outputRegistriesList = append(outputRegistriesList, quantResearchRegistry)
	}
	outputRegistries, err := researchflowbootstrap.NewStageOutputRegistrySet(outputRegistriesList...)
	if err != nil {
		return nil, fmt.Errorf("create immutable Researchflow Stage Output Registry set: %w", err)
	}

	stageExecutorRegistrations := make([]researchflowbootstrap.StageExecutorRegistration, 0, len(newsDeclaration.Stages)+4)
	for _, capability := range newsDeclaration.Stages {
		stageExecutorRegistrations = append(stageExecutorRegistrations, researchflowbootstrap.StageExecutorRegistration{
			StageCode: capability.Registration.StageCode,
			Executor: researchflowbootstrap.AdaptStagePortExecutor(capability.Registration.Executor),
		})
	}
	if quantCapabilities != nil {
		for _, capability := range quantCapabilities.Declaration().Stages {
			stageExecutorRegistrations = append(stageExecutorRegistrations, researchflowbootstrap.StageExecutorRegistration{
				StageCode: capability.Registration.StageCode,
				Executor: researchflowbootstrap.AdaptStagePortExecutor(capability.Registration.Executor),
			})
		}
	}
	stageExecutor, err := researchflowbootstrap.NewStageExecutorDispatcher(stageExecutorRegistrations...)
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
	runRepository := persistence.RunStore()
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
	if quantResultRepository != nil {
		associationVerifier := quantResultAssociationVerifier{runs: runRepository, outputs: stageOutputReader}
		getQuantResult, getResultErr := quantbootstrap.NewAuthorizedResultReader(
			shared.DB, quantResultRepository, associationVerifier,
			researchflowWorkerPrincipalResolver{}, func() time.Time { return time.Now().UTC() },
		)
		if getResultErr != nil {
			return nil, fmt.Errorf("create Quant authorized GetResult Application Service: %w", getResultErr)
		}
		quantResultReader = &researchflowQuantResultReader{getResult: getQuantResult}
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
	newsEvidenceReader := &researchflowNewsEvidenceReader{
		verifier: newsEvidenceAssociationVerifier{runs: runRepository, outputs: stageOutputReader},
		read:     getNewsEvidence,
	}

	return &researchflowComposition{
		newsCapabilities: newsCapabilities, newsRegistry: newsRegistry,
		quantCapabilities: quantCapabilities,
		quantStage: quantStage, quantFactorStage: quantFactorStage, quantTrendStage: quantTrendStage,
		quantRiskStage:    quantRiskStage,
		quantResultReader: quantResultReader, newsEvidenceReader: newsEvidenceReader,
		stageOutputReader: stageOutputReader, quantResultRead: quantResultReader,
		runRepository: runRepository, templateRegistry: templateRegistry,
		workflowTemplates: workflowTemplates, resourcePolicies: policyResolver,
		parameterSchemas: parameterSchemas, applicability: researchflowApplicabilityEvaluator{},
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

// configuredResourcePolicyResolver snapshots only resources assembled by Server.
type configuredResourcePolicyResolver struct {
	registry                *researchflowbootstrap.ResourcePolicyStore
	providerCodesByRef      map[string][]string
	sourceEndpointRefsByRef map[string][]string
}

func (r configuredResourcePolicyResolver) Resolve(ctx context.Context, ref string) (researchflowbootstrap.ResourcePolicySnapshot, error) {
	if ctx == nil || r.registry == nil {
		return researchflowbootstrap.ResourcePolicySnapshot{}, errors.New("Researchflow ResourcePolicy resolver is not configured")
	}
	if err := ctx.Err(); err != nil {
		return researchflowbootstrap.ResourcePolicySnapshot{}, err
	}
	if ref == researchflowbootstrap.NewsFeedConfiguredSourcesRef {
		refs, exists := r.sourceEndpointRefsByRef[ref]
		if !exists {
			return researchflowbootstrap.ResourcePolicySnapshot{}, fmt.Errorf("%w: %s", researchflowbootstrap.ErrPolicyNotFound, ref)
		}
		return r.registry.ResolveSourceEndpoints(ref, append([]string(nil), refs...))
	}
	codes, exists := r.providerCodesByRef[ref]
	if !exists {
		return researchflowbootstrap.ResourcePolicySnapshot{}, fmt.Errorf("%w: %s", researchflowbootstrap.ErrPolicyNotFound, ref)
	}
	return r.registry.Resolve(ref, append([]string(nil), codes...))
}
