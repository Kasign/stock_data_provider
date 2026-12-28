package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func workflowTestExecutor(context.Context, stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded}, nil
}

type workflowTestStageExecutor struct{}

func (workflowTestStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	return workflowTestExecutor(ctx, request)
}

func workflowTestEntry(stageCode, outputType, schemaVersion, payloadRef, qualityRef string) stageport.OutputEntry {
	return stageport.OutputEntry{
		StageCode: stageCode, OutputType: outputType, SchemaVersion: schemaVersion,
		PayloadSchemaRef: payloadRef, QualitySummarySchemaRef: qualityRef,
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
	}
}

func workflowTestNewsCapabilities(withFeed bool) stageport.ModuleCapabilities {
	stages := []stageport.StageCapability{
		{
			Registration:       stageport.Registration{StageCode: newsstagecontract.SearchCandidatesStageCode, Executor: workflowTestStageExecutor{}},
			ResourcePolicyRefs: []string{stageport.NewsSearchConfiguredProvidersRef},
		},
		{Registration: stageport.Registration{StageCode: newsstagecontract.PrepareEvidenceStageCode, Executor: workflowTestStageExecutor{}}},
	}
	entries := []stageport.OutputEntry{
		workflowTestEntry(newsstagecontract.SearchCandidatesStageCode, newsstagecontract.SearchCandidatesOutputType,
			newsstagecontract.SearchCandidatesSchemaVersion, newsstagecontract.SearchCandidatesPayloadSchemaRef,
			newsstagecontract.SearchCandidatesQualitySummarySchemaRef),
		workflowTestEntry(newsstagecontract.PrepareEvidenceStageCode, newsstagecontract.PrepareEvidenceOutputType,
			newsstagecontract.PrepareEvidenceSchemaVersion, newsstagecontract.PrepareEvidencePayloadSchemaRef,
			newsstagecontract.PrepareEvidenceQualitySummarySchemaRef),
	}
	inventories := []stageport.ResourceInventory{{
		PolicyRef: stageport.NewsSearchConfiguredProvidersRef, Kind: stageport.ResourceInventoryProviderCodes,
		Values: []string{},
	}}
	if withFeed {
		stages = append(stages, stageport.StageCapability{
			Registration:       stageport.Registration{StageCode: newsstagecontract.CollectFeedsStageCode, Executor: workflowTestStageExecutor{}},
			ResourcePolicyRefs: []string{stageport.NewsFeedConfiguredSourcesRef},
		})
		entries = append(entries, workflowTestEntry(
			newsstagecontract.CollectFeedsStageCode, newsstagecontract.CollectFeedsOutputType,
			newsstagecontract.CollectFeedsSchemaVersion, newsstagecontract.CollectFeedsPayloadSchemaRef,
			newsstagecontract.CollectFeedsQualitySummarySchemaRef,
		))
		inventories = append(inventories, stageport.ResourceInventory{
			PolicyRef: stageport.NewsFeedConfiguredSourcesRef, Kind: stageport.ResourceInventorySourceEndpointRefs,
			Values: []string{"source/endpoint@" + strings.Repeat("a", 64)},
		})
	}
	version := "4.0.0"
	if withFeed {
		version = "4.1.0"
	}
	return stageport.ModuleCapabilities{
		ModuleCode: "news", Stages: stages,
		OutputRegistries:    []stageport.OutputRegistryDescriptor{{Version: version, Entries: entries}},
		ResourceInventories: inventories,
	}
}

func workflowTestQuantCapabilities() stageport.ModuleCapabilities {
	codes := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
		quantstagecontract.StrategyEvaluationStageCode, quantstagecontract.DailyBacktestStageCode,
		quantstagecontract.FactorResearchStageCode, quantstagecontract.FactorResearchSeriesStageCode,
	}
	outputTypes := []string{
		quantstagecontract.SMA20OutputType, quantstagecontract.FactorOutputType,
		quantstagecontract.TrendOutputType, quantstagecontract.RiskOutputType,
		"quant.strategy_evaluation", quantstage.DailyBacktestOutputType,
		quantstagecontract.FactorResearchOutputType, quantstagecontract.FactorResearchSeriesOutputType,
	}
	schemaVersions := []string{
		quantstagecontract.SMA20SchemaVersion, quantstage.FactorBatchSchemaVersion,
		quantstagecontract.TrendSchemaVersion, quantstagecontract.RiskSchemaVersion,
		"2.0.0", quantstage.DailyBacktestSchemaVersion,
		quantstagecontract.FactorResearchStageOutputSchemaVersion, quantstagecontract.FactorResearchSeriesStageOutputSchemaVersion,
	}
	payloadRefs := []string{
		"doc/quant/schema/QNT-CTR-005-sma20-stage-output-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-factor-stage-output-2.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-trend-stage-output-1.0.0.schema.json",
		"doc/quant/schema/quant-risk-stage-output-4.0.0.schema.json",
		"doc/quant/schema/QNT-QSR-005-strategy-evaluation-stage-output-2.0.0.schema.json",
		"doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.0.0.schema.json",
		"doc/quant/schema/quant-factor-research-stage-output-1.0.0.schema.json",
		"doc/quant/schema/quant-factor-research-series-stage-output-1.0.0.schema.json",
	}
	qualityRefs := []string{
		"doc/quant/schema/QNT-CTR-005-sma20-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-factor-quality-summary-2.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-trend-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/quant-risk-quality-summary-1.0.2.schema.json",
		"doc/quant/schema/QNT-QSR-005-strategy-evaluation-quality-summary-2.0.0.schema.json",
		"doc/quant/schema/QNT-QSR-007-daily-backtest-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/quant-factor-research-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/quant-factor-research-series-quality-summary-1.0.0.schema.json",
	}
	versions := []string{"1.1.0", "2.0.0", "1.4.0", "2.0.1", "2.1.0", "1.0.0", "1.0.1", "1.0.2"}
	stages := make([]stageport.StageCapability, 0, len(codes))
	descriptors := make([]stageport.OutputRegistryDescriptor, 0, len(codes))
	for i, code := range codes {
		stages = append(stages, stageport.StageCapability{
			Registration:       stageport.Registration{StageCode: code, Executor: workflowTestStageExecutor{}},
			ResourcePolicyRefs: []string{stageport.QuantDailyBarsProvidersRef},
		})
		descriptors = append(descriptors, stageport.OutputRegistryDescriptor{
			Version: versions[i],
			Entries: []stageport.OutputEntry{workflowTestEntry(code, outputTypes[i], schemaVersions[i], payloadRefs[i], qualityRefs[i])},
		})
	}
	return stageport.ModuleCapabilities{
		ModuleCode: "quant", Stages: stages, OutputRegistries: descriptors,
		ResourceInventories: []stageport.ResourceInventory{{
			PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes,
			Values: []string{"eastmoney"},
		}},
	}
}

func TestBuildModuleWorkflowSetBuildsNewsAndQuantTemplatesFromDeclarations(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{
		workflowTestNewsCapabilities(true),
		workflowTestQuantCapabilities(),
	}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.templates) != 11 {
		t.Fatalf("workflow template count = %d, want 11", len(set.templates))
	}
	summaries := set.TemplateSummaries()
	if len(summaries) != len(set.templates) {
		t.Fatalf("workflow template summary count = %d, want %d", len(summaries), len(set.templates))
	}
	for index, summary := range summaries {
		value := set.templates[index]
		if summary.Ref != value.Ref || summary.Version != value.Version ||
			summary.OutputRegistryVersion != value.OutputRegistryVersion ||
			summary.ResourcePolicyRef != value.ResourcePolicyRef {
			t.Fatalf("workflow template summary[%d] = %+v, want identity for %+v", index, summary, value)
		}
		// CompleteReport 是消费者唯一可用的判定，必须与本模板归一化后的
		// OutputKind 一致；两者漂移会让报告入口与 projector 装配判断分叉。
		if want := value.ResolvedOutputKind() == template.OutputKindCompleteReport; summary.CompleteReport != want {
			t.Fatalf("workflow template summary[%d] CompleteReport = %t, want %t for output_kind %q",
				index, summary.CompleteReport, want, summary.OutputKind)
		}
	}
	refs := make(map[string]bool, len(set.templates))
	for _, value := range set.templates {
		refs[value.Ref] = true
	}
	for _, ref := range []string{
		newsSearchWorkflowTemplateRef, newsFeedWorkflowTemplateRef,
		quantSMA20WorkflowTemplateRef, quantFactorWorkflowTemplateRef,
		quantTrendWorkflowTemplateRef, quantRiskWorkflowTemplateRef,
		quantResearchWorkflowTemplateRef, quantBacktestWorkflowTemplateRef, reportResearchWorkflowTemplateRef,
		quantFactorResearchWorkflowTemplateRef, quantFactorResearchSeriesWorkflowTemplateRef,
	} {
		if !refs[ref] {
			t.Fatalf("module workflow set is missing template %q", ref)
		}
	}
	for _, version := range []string{"4.1.0", "1.1.0", "2.0.0", "1.4.0", "2.0.1", "2.1.0", "1.0.1", "1.0.2", quantResearchCombinedOutputRegistryVersion, reportResearchCombinedOutputRegistryVersion} {
		if _, err := set.outputRegistries.Resolve(version); err != nil {
			t.Fatalf("Output Registry set cannot resolve version %q: %v", version, err)
		}
	}
}

func TestBuildModuleWorkflowSetOmitsUnconfiguredFeedAndQuant(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{workflowTestNewsCapabilities(false)}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.templates) != 1 || set.templates[0].Ref != newsSearchWorkflowTemplateRef {
		t.Fatalf("workflow templates = %+v, want only News Search", set.templates)
	}
}

func TestBuildModuleWorkflowSetRejectsMissingResourcePolicyRegistry(t *testing.T) {
	if _, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{workflowTestNewsCapabilities(false)}, nil); err == nil {
		t.Fatal("module workflow set accepted a nil ResourcePolicy Registry")
	}
}

func TestBuildModuleWorkflowSetPreservesQuantTemplateContracts(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{workflowTestQuantCapabilities()}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	templates := make(map[string]template.WorkflowTemplate, len(set.templates))
	for _, value := range set.templates {
		templates[value.Ref] = value
	}
	want := []struct {
		ref                  string
		version              string
		schemaRef            string
		stageCode            string
		registryVersion      string
		applicabilityRef     string
		applicabilityVersion string
		maxAttempts          int
	}{
		{quantSMA20WorkflowTemplateRef, quantSMA20WorkflowTemplateVersion, quantSMA20ParameterSchemaRef, quantstagecontract.SMA20StageCode, "1.1.0", quantSMA20ApplicabilityRuleRef, quantSMA20ApplicabilityVersion, 2},
		{quantFactorWorkflowTemplateRef, quantFactorWorkflowTemplateVersion, quantFactorParameterSchemaRef, quantstagecontract.FactorStageCode, "2.0.0", quantFactorApplicabilityRuleRef, quantFactorApplicabilityVersion, 2},
		{quantTrendWorkflowTemplateRef, quantTrendWorkflowTemplateVersion, quantTrendParameterSchemaRef, quantstagecontract.TrendStageCode, "1.4.0", quantTrendApplicabilityRuleRef, quantTrendApplicabilityVersion, 2},
		{quantRiskWorkflowTemplateRef, quantRiskWorkflowTemplateVersion, quantRiskParameterSchemaRef, quantstagecontract.RiskStageCode, "2.0.1", quantRiskApplicabilityRuleRef, quantRiskApplicabilityVersion, 2},
		{quantBacktestWorkflowTemplateRef, quantBacktestWorkflowTemplateVersion, quantBacktestParameterSchemaRef, quantstagecontract.DailyBacktestStageCode, "1.0.0", quantBacktestApplicabilityRuleRef, quantBacktestApplicabilityVersion, 2},
	}
	for _, tc := range want {
		value, ok := templates[tc.ref]
		if !ok {
			t.Fatalf("module workflow set is missing %q", tc.ref)
		}
		if value.Version != tc.version || value.ParameterSchemaRef != tc.schemaRef ||
			value.OutputRegistryVersion != tc.registryVersion ||
			value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
			value.RequiresHardRiskGate || len(value.Stages) != 1 {
			t.Errorf("%s has unexpected frozen template contract: %+v", tc.ref, value)
			continue
		}
		stage := value.Stages[0]
		if stage.Code != tc.stageCode || !stage.Required ||
			stage.Applicability.RuleRef != tc.applicabilityRef ||
			stage.Applicability.RuleVersion != tc.applicabilityVersion ||
			stage.Retry.MaxAttempts != tc.maxAttempts ||
			len(stage.Retry.RetryableReasonCodes) != 0 {
			t.Errorf("%s has unexpected Stage contract: %+v", tc.ref, stage)
		}
		if stage.Propagation.OnDegraded != domain.PropagateAccept ||
			stage.Propagation.OnSkipped != domain.PropagateFail ||
			stage.Propagation.OnFailed != domain.PropagateFail ||
			stage.Propagation.OnTimedOut != domain.PropagateFail ||
			stage.Propagation.OnBlocked != domain.PropagateFail {
			t.Errorf("%s has unexpected propagation policy: %+v", tc.ref, stage.Propagation)
		}
	}
	combined, ok := templates[quantResearchWorkflowTemplateRef]
	if !ok {
		t.Fatal("module workflow set is missing quant.research")
	}
	if combined.Version != quantResearchWorkflowTemplateVersion ||
		combined.ParameterSchemaRef != quantResearchParameterSchemaRef ||
		combined.ParameterScope != template.ParameterScopePerStage ||
		combined.OutputRegistryVersion != quantResearchCombinedOutputRegistryVersion ||
		combined.RequiresHardRiskGate || len(combined.Stages) != 5 {
		t.Fatalf("quant.research has unexpected frozen template contract: %+v", combined)
	}
	wantCombinedStages := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
		quantstagecontract.StrategyEvaluationStageCode,
	}
	for index, stage := range combined.Stages {
		if stage.Code != wantCombinedStages[index] || stage.Required ||
			stage.Propagation.OnDegraded != domain.PropagateAccept ||
			stage.Propagation.OnFailed != domain.PropagatePartial ||
			stage.Propagation.OnTimedOut != domain.PropagatePartial ||
			stage.Propagation.OnBlocked != domain.PropagatePartial {
			t.Errorf("quant.research Stage %d violates frozen contract: %+v", index, stage)
		}
		if stage.Retry.MaxAttempts != 2 || len(stage.Retry.RetryableReasonCodes) != 0 {
			t.Errorf("quant.research Stage %q must allow one expired-Lease recovery without business retries: %+v", stage.Code, stage.Retry)
		}
		if index < 4 {
			wantSkipped := domain.PropagatePartial
			if index == 1 {
				wantSkipped = domain.PropagateNoImpact
			}
			if stage.Propagation.OnSkipped != wantSkipped {
				t.Errorf("quant.research independent Stage %d skip propagation = %q, want %q", index, stage.Propagation.OnSkipped, wantSkipped)
			}
		}
		if index == 4 && (stage.Propagation.OnSkipped != domain.PropagateNoImpact ||
			len(stage.Dependencies) != 2 ||
			stage.Dependencies[0] != quantstagecontract.SMA20StageCode ||
			stage.Dependencies[1] != quantstagecontract.FactorStageCode) {
			t.Errorf("strategy Stage must be optional and wait for SMA20/Factor: %+v", stage)
		}
	}
}

func TestBuildModuleWorkflowSetFreezesNewsAndQuantRetryContracts(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{
		workflowTestNewsCapabilities(true),
		workflowTestQuantCapabilities(),
	}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	byRef := make(map[string]template.WorkflowTemplate, len(set.templates))
	for _, value := range set.templates {
		byRef[value.Ref] = value
	}

	search := byRef[newsSearchWorkflowTemplateRef]
	if search.Version != newsSearchWorkflowTemplateWithFeedVersion ||
		search.ParameterSchemaRef != newsSearchParameterSchemaRef ||
		search.OutputRegistryVersion != "4.1.0" ||
		search.ResourcePolicyRef != resourcepolicy.NewsSearchConfiguredProvidersRef ||
		!search.AllowEmptyInputs || search.RequiresHardRiskGate || len(search.Stages) != 1 {
		t.Fatalf("News Search frozen template drifted: %+v", search)
	}
	searchStage := search.Stages[0]
	if searchStage.Code != newsstagecontract.SearchCandidatesStageCode || !searchStage.Required ||
		searchStage.Applicability.RuleRef != newsSearchApplicabilityRuleRef ||
		searchStage.Applicability.RuleVersion != newsSearchApplicabilityVersion ||
		searchStage.Retry.Ref != newsSearchRetryPolicyRef ||
		searchStage.Retry.MaxAttempts != 2 ||
		searchStage.Retry.Backoff.Algorithm != "exponential_full_jitter_v1" ||
		searchStage.Retry.Backoff.BaseDelayMS != 100 ||
		searchStage.Retry.Backoff.MaxDelayMS != 1000 ||
		len(searchStage.Retry.RetryableReasonCodes) != 1 ||
		searchStage.Retry.RetryableReasonCodes[0] != "news_provider_retryable_failure" {
		t.Fatalf("News Search Stage retry/applicability contract drifted: %+v", searchStage)
	}
	if searchStage.Propagation.OnDegraded != domain.PropagateAccept ||
		searchStage.Propagation.OnSkipped != domain.PropagateFail ||
		searchStage.Propagation.OnFailed != domain.PropagateFail ||
		searchStage.Propagation.OnTimedOut != domain.PropagateFail ||
		searchStage.Propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("News Search propagation contract drifted: %+v", searchStage.Propagation)
	}

	feed := byRef[newsFeedWorkflowTemplateRef]
	if feed.Version != newsFeedWorkflowTemplateVersion ||
		feed.ParameterSchemaRef != newsFeedParameterSchemaRef ||
		feed.OutputRegistryVersion != "4.1.0" ||
		feed.ResourcePolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		!feed.AllowEmptyInputs || feed.RequiresHardRiskGate || len(feed.Stages) != 1 {
		t.Fatalf("News Feed frozen template drifted: %+v", feed)
	}
	feedStage := feed.Stages[0]
	if feedStage.Code != newsstagecontract.CollectFeedsStageCode || !feedStage.Required ||
		feedStage.Applicability.RuleRef != newsFeedApplicabilityRuleRef ||
		feedStage.Applicability.RuleVersion != newsFeedApplicabilityVersion ||
		feedStage.Retry.Ref != newsFeedRetryPolicyRef ||
		feedStage.Retry.MaxAttempts != 3 ||
		feedStage.Retry.Backoff.Algorithm != "exponential_full_jitter_v1" ||
		feedStage.Retry.Backoff.BaseDelayMS != 1000 ||
		feedStage.Retry.Backoff.MaxDelayMS != 30000 ||
		len(feedStage.Retry.RetryableReasonCodes) != 1 ||
		feedStage.Retry.RetryableReasonCodes[0] != "news_feed_retryable_source_failure" {
		t.Fatalf("News Feed Stage retry/applicability contract drifted: %+v", feedStage)
	}
	if feedStage.Propagation.OnDegraded != domain.PropagatePartial ||
		feedStage.Propagation.OnSkipped != domain.PropagateFail ||
		feedStage.Propagation.OnFailed != domain.PropagateFail ||
		feedStage.Propagation.OnTimedOut != domain.PropagateFail ||
		feedStage.Propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("News Feed propagation contract drifted: %+v", feedStage.Propagation)
	}

	quantCases := []struct {
		ref, version, schemaRef, stageCode, registryVersion, retryRef string
	}{
		{quantSMA20WorkflowTemplateRef, quantSMA20WorkflowTemplateVersion, quantSMA20ParameterSchemaRef, quantstagecontract.SMA20StageCode, "1.1.0", quantSMA20RetryPolicyRef},
		{quantFactorWorkflowTemplateRef, quantFactorWorkflowTemplateVersion, quantFactorParameterSchemaRef, quantstagecontract.FactorStageCode, "2.0.0", quantFactorRetryPolicyRef},
		{quantTrendWorkflowTemplateRef, quantTrendWorkflowTemplateVersion, quantTrendParameterSchemaRef, quantstagecontract.TrendStageCode, "1.4.0", quantTrendRetryPolicyRef},
		{quantRiskWorkflowTemplateRef, quantRiskWorkflowTemplateVersion, quantRiskParameterSchemaRef, quantstagecontract.RiskStageCode, "2.0.1", quantRiskRetryPolicyRef},
	}
	for _, tc := range quantCases {
		value, ok := byRef[tc.ref]
		if !ok {
			t.Fatalf("module workflow set is missing %q", tc.ref)
		}
		if value.Version != tc.version || value.ParameterSchemaRef != tc.schemaRef ||
			value.OutputRegistryVersion != tc.registryVersion ||
			value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
			!value.AllowEmptyInputs || value.RequiresHardRiskGate || len(value.Stages) != 1 {
			t.Errorf("%s frozen template drifted: %+v", tc.ref, value)
			continue
		}
		stage := value.Stages[0]
		if stage.Code != tc.stageCode || !stage.Required ||
			stage.Retry.Ref != tc.retryRef || stage.Retry.MaxAttempts != 2 ||
			len(stage.Retry.RetryableReasonCodes) != 0 {
			t.Errorf("%s Stage retry contract drifted: %+v", tc.ref, stage)
		}
		if stage.Propagation.OnDegraded != domain.PropagateAccept ||
			stage.Propagation.OnSkipped != domain.PropagateFail ||
			stage.Propagation.OnFailed != domain.PropagateFail ||
			stage.Propagation.OnTimedOut != domain.PropagateFail ||
			stage.Propagation.OnBlocked != domain.PropagateFail {
			t.Errorf("%s Stage propagation contract drifted: %+v", tc.ref, stage.Propagation)
		}
	}
	risk := byRef[quantRiskWorkflowTemplateRef]
	if risk.RequiresHardRiskGate {
		t.Fatal("Quant RiskDecision must not silently become a Run-level hard gate")
	}
}

func workflowTestNewsOutputRegistry(t *testing.T, withFeed bool) *stageOutputRegistry {
	t.Helper()
	declaration := workflowTestNewsCapabilities(withFeed)
	outputs, err := buildModuleOutputRegistries(declaration)
	if err != nil {
		t.Fatal(err)
	}
	stageCode := newsstagecontract.SearchCandidatesStageCode
	if withFeed {
		stageCode = newsstagecontract.CollectFeedsStageCode
	}
	registry, ok := outputs.forStage(stageCode)
	if !ok {
		t.Fatalf("News Output Registry missing Stage %q", stageCode)
	}
	return registry
}

func workflowTestQuantTemplateInputs(t *testing.T, stageCode string) (*stageOutputRegistry, *resourcepolicy.Registry, *parameterschema.Validator, quantStageTemplateIdentity) {
	t.Helper()
	outputs, err := buildModuleOutputRegistries(workflowTestQuantCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	registry, ok := outputs.forStage(stageCode)
	if !ok {
		t.Fatalf("Quant Output Registry missing Stage %q", stageCode)
	}
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	identity := quantStageTemplateIdentity{RegistryVersion: registry.Version(), ProviderCodes: []string{"eastmoney"}}
	switch stageCode {
	case quantstagecontract.SMA20StageCode:
		identity.StageCode = quantbootstrap.QuantSMA20StageCode
		identity.OutputType = quantbootstrap.SMA20OutputType
		identity.SchemaVersion = quantbootstrap.SMA20SchemaVersion
		identity.PayloadSchemaRef = quantbootstrap.SMA20PayloadSchemaRef
		identity.QualitySummarySchemaRef = quantbootstrap.SMA20QualitySchemaRef
		identity.ProviderCodes = []string{"eastmoney"}
	case quantstagecontract.FactorStageCode:
		identity.StageCode = quantbootstrap.QuantFactorStageCode
		identity.OutputType = quantbootstrap.FactorOutputType
		identity.SchemaVersion = quantstage.FactorBatchSchemaVersion
		identity.PayloadSchemaRef = quantbootstrap.FactorPayloadSchemaRef
		identity.QualitySummarySchemaRef = quantbootstrap.FactorQualitySchemaRef
	case quantstagecontract.TrendStageCode:
		identity.StageCode = quantbootstrap.QuantTrendStageCode
		identity.OutputType = quantbootstrap.TrendOutputType
		identity.SchemaVersion = quantbootstrap.TrendSchemaVersion
		identity.PayloadSchemaRef = quantbootstrap.TrendPayloadSchemaRef
		identity.QualitySummarySchemaRef = quantbootstrap.TrendQualitySchemaRef
	case quantstagecontract.RiskStageCode:
		identity.StageCode = quantbootstrap.QuantRiskStageCode
		identity.OutputType = quantbootstrap.RiskOutputType
		identity.SchemaVersion = quantbootstrap.RiskSchemaVersion
		identity.PayloadSchemaRef = quantbootstrap.RiskPayloadSchemaRef
		identity.QualitySummarySchemaRef = quantbootstrap.RiskQualitySchemaRef
	default:
		t.Fatalf("unsupported Quant template test Stage %q", stageCode)
	}
	return registry, policies, schemas, identity
}

func TestBuildNewsSearchWorkflowTemplateFreezesRetryAndPropagationContract(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, false)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	value, err := buildNewsSearchWorkflowTemplate(
		registry, policies, schemas, researchflowApplicabilityEvaluator{}, registry.Version(), "",
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := template.Validate(value, nil); err != nil {
		t.Fatalf("News Search frozen template is invalid: %v", err)
	}
	if value.Ref != newsSearchWorkflowTemplateRef ||
		value.Version != newsSearchWorkflowTemplateVersion ||
		value.ParameterSchemaRef != newsSearchParameterSchemaRef ||
		value.OutputRegistryVersion != registry.Version() ||
		value.ResourcePolicyRef != resourcepolicy.NewsSearchConfiguredProvidersRef ||
		!value.AllowEmptyInputs || value.RequiresHardRiskGate || len(value.Stages) != 1 {
		t.Fatalf("News Search template identity drifted: %+v", value)
	}
	stage := value.Stages[0]
	if stage.Code != newsstagecontract.SearchCandidatesStageCode || !stage.Required ||
		stage.Applicability.RuleRef != newsSearchApplicabilityRuleRef ||
		stage.Applicability.RuleVersion != newsSearchApplicabilityVersion ||
		stage.Retry.Ref != newsSearchRetryPolicyRef || stage.Retry.MaxAttempts != 2 ||
		stage.Retry.Backoff.Algorithm != "exponential_full_jitter_v1" ||
		stage.Retry.Backoff.BaseDelayMS != 100 || stage.Retry.Backoff.MaxDelayMS != 1000 ||
		len(stage.Retry.RetryableReasonCodes) != 1 ||
		stage.Retry.RetryableReasonCodes[0] != "news_provider_retryable_failure" {
		t.Fatalf("News Search Stage contract drifted: %+v", stage)
	}
	if stage.Propagation.OnDegraded != domain.PropagateAccept ||
		stage.Propagation.OnSkipped != domain.PropagateFail ||
		stage.Propagation.OnFailed != domain.PropagateFail ||
		stage.Propagation.OnTimedOut != domain.PropagateFail ||
		stage.Propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("News Search propagation drifted: %+v", stage.Propagation)
	}
}

func TestBuildNewsSearchWorkflowTemplateUsesNewVersionForCombinedRegistry(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, true)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	value, err := buildNewsSearchWorkflowTemplate(
		registry, policies, schemas, researchflowApplicabilityEvaluator{}, "", registry.Version(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if value.OutputRegistryVersion != registry.Version() ||
		value.Version != newsSearchWorkflowTemplateWithFeedVersion {
		t.Fatalf("combined News Registry must publish the immutable Search template version: %+v", value)
	}
}

func TestBuildNewsSearchWorkflowTemplateFailsClosedOnMissingPrerequisites(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, false)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator := researchflowApplicabilityEvaluator{}
	if _, err := buildNewsSearchWorkflowTemplate(nil, policies, schemas, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing Output Registry was accepted")
	}
	if _, err := buildNewsSearchWorkflowTemplate(registry, nil, schemas, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing ResourcePolicy Registry was accepted")
	}
	if _, err := buildNewsSearchWorkflowTemplate(registry, policies, nil, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing parameter Schema validator was accepted")
	}
	if _, err := buildNewsSearchWorkflowTemplate(registry, policies, schemas, nil, registry.Version(), ""); err == nil {
		t.Fatal("missing Applicability evaluator was accepted")
	}
}

func TestBuildNewsFeedWorkflowTemplateFreezesConfiguredSourcesAndRetryContract(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, true)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{"source-a/primary@" + strings.Repeat("a", 64), "source-b/primary@" + strings.Repeat("b", 64)}
	value, err := buildNewsFeedWorkflowTemplate(
		registry, policies, schemas, researchflowApplicabilityEvaluator{}, registry.Version(), refs,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := template.Validate(value, nil); err != nil {
		t.Fatalf("News Feed frozen template is invalid: %v", err)
	}
	if value.Ref != newsFeedWorkflowTemplateRef ||
		value.Version != newsFeedWorkflowTemplateVersion ||
		value.ParameterSchemaRef != newsFeedParameterSchemaRef ||
		value.OutputRegistryVersion != registry.Version() ||
		value.ResourcePolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		!value.AllowEmptyInputs || value.RequiresHardRiskGate || len(value.Stages) != 1 {
		t.Fatalf("News Feed template identity drifted: %+v", value)
	}
	stage := value.Stages[0]
	if stage.Code != newsstagecontract.CollectFeedsStageCode || !stage.Required ||
		stage.Applicability.RuleRef != newsFeedApplicabilityRuleRef ||
		stage.Applicability.RuleVersion != newsFeedApplicabilityVersion ||
		stage.Retry.Ref != newsFeedRetryPolicyRef || stage.Retry.MaxAttempts != 3 ||
		stage.Retry.Backoff.Algorithm != "exponential_full_jitter_v1" ||
		stage.Retry.Backoff.BaseDelayMS != 1000 || stage.Retry.Backoff.MaxDelayMS != 30000 ||
		len(stage.Retry.RetryableReasonCodes) != 1 ||
		stage.Retry.RetryableReasonCodes[0] != "news_feed_retryable_source_failure" {
		t.Fatalf("News Feed Stage contract drifted: %+v", stage)
	}
	if stage.Propagation.OnDegraded != domain.PropagatePartial ||
		stage.Propagation.OnSkipped != domain.PropagateFail ||
		stage.Propagation.OnFailed != domain.PropagateFail ||
		stage.Propagation.OnTimedOut != domain.PropagateFail ||
		stage.Propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("News Feed propagation drifted: %+v", stage.Propagation)
	}
}

func TestBuildNewsFeedWorkflowTemplateRejectsMissingSourceInventory(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, true)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildNewsFeedWorkflowTemplate(
		registry, policies, schemas, researchflowApplicabilityEvaluator{}, registry.Version(), nil,
	); err == nil {
		t.Fatal("News Feed workflow template accepted empty source inventory")
	}
}

func TestBuildQuantSMA20WorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.SMA20StageCode)
	value, err := buildQuantSMA20WorkflowTemplate(registry, policies, schemas, researchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != quantSMA20WorkflowTemplateRef || value.Version != quantSMA20WorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantSMA20ParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != quantSMA20RetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 2 {
		t.Fatalf("Quant SMA20 frozen template drifted: %+v", value)
	}
}

func TestBuildQuantFactorWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.FactorStageCode)
	value, err := buildQuantFactorWorkflowTemplate(registry, policies, schemas, researchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != quantFactorWorkflowTemplateRef || value.Version != quantFactorWorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantFactorParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != quantFactorRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 2 {
		t.Fatalf("Quant Factor frozen template drifted: %+v", value)
	}
}

func TestBuildQuantTrendWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.TrendStageCode)
	value, err := buildQuantTrendWorkflowTemplate(registry, policies, schemas, researchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != quantTrendWorkflowTemplateRef || value.Version != quantTrendWorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantTrendParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != quantTrendRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 2 {
		t.Fatalf("Quant Trend frozen template drifted: %+v", value)
	}
}

func TestBuildQuantRiskWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.RiskStageCode)
	value, err := buildQuantRiskWorkflowTemplate(registry, policies, schemas, researchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != quantRiskWorkflowTemplateRef || value.Version != quantRiskWorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantRiskParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode || value.Stages[0].GateType != "" ||
		value.Stages[0].Retry.Ref != quantRiskRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 2 {
		t.Fatalf("Quant Risk frozen template drifted: %+v", value)
	}
}

func TestQuantResearchCombinedOutputRegistryContainsAllStagesAndUniqueVersions(t *testing.T) {
	declaration := workflowTestQuantCapabilities()
	discriminators := make([][3]string, 0, len(declaration.OutputRegistries))
	for _, descriptor := range declaration.OutputRegistries {
		if len(descriptor.Entries) != 1 {
			t.Fatalf("Quant Stage descriptor has %d entries, want 1", len(descriptor.Entries))
		}
		entry := descriptor.Entries[0]
		discriminators = append(discriminators, [3]string{entry.StageCode, entry.OutputType, entry.SchemaVersion})
	}
	combined, err := buildQuantResearchOutputRegistry(
		declaration.OutputRegistries, discriminators, quantResearchCombinedOutputRegistryVersion,
	)
	if err != nil {
		t.Fatal(err)
	}
	if combined.Version() != quantResearchCombinedOutputRegistryVersion {
		t.Fatalf("combined Registry version = %q", combined.Version())
	}
	for _, descriptor := range declaration.OutputRegistries {
		entry := descriptor.Entries[0]
		if _, ok := combined.Entry(entry.StageCode, entry.OutputType, entry.SchemaVersion); !ok {
			t.Fatalf("combined Registry is missing %s/%s@%s", entry.StageCode, entry.OutputType, entry.SchemaVersion)
		}
	}

	policies, err := BuildModuleResourcePolicies(declaration)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.1.0", "2.0.0", "1.4.0", "2.0.1", "2.1.0", "1.0.0", "1.0.1", "1.0.2", quantResearchCombinedOutputRegistryVersion} {
		registry, resolveErr := set.outputRegistries.Resolve(version)
		if resolveErr != nil {
			t.Fatalf("Registry Set cannot resolve %q: %v", version, resolveErr)
		}
		if registry.Version() != version {
			t.Fatalf("resolved Registry version = %q, want %q", registry.Version(), version)
		}
	}
}

func TestQuantResearchWorkflowTemplatePreservesShapeAndPropagation(t *testing.T) {
	declaration := workflowTestQuantCapabilities()
	policies, err := BuildModuleResourcePolicies(declaration)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies)
	if err != nil {
		t.Fatal(err)
	}
	var value *template.WorkflowTemplate
	for index := range set.templates {
		if set.templates[index].Ref == quantResearchWorkflowTemplateRef {
			value = &set.templates[index]
			break
		}
	}
	if value == nil {
		t.Fatal("module workflow set is missing quant.research")
	}
	if value.Version != quantResearchWorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantResearchParameterSchemaRef ||
		value.ParameterScope != template.ParameterScopePerStage ||
		value.OutputRegistryVersion != quantResearchCombinedOutputRegistryVersion ||
		value.RequiresHardRiskGate || len(value.Stages) != 5 {
		t.Fatalf("quant.research frozen template shape drifted: %+v", *value)
	}
	wantCodes := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
		quantstagecontract.StrategyEvaluationStageCode,
	}
	propagation := quantResearchPartialPropagation()
	for index, stage := range value.Stages {
		if stage.Code != wantCodes[index] || stage.Required {
			t.Errorf("quant.research Stage %d shape drifted: %+v", index, stage)
		}
		if index < 4 {
			wantPropagation := propagation
			if index == 1 {
				wantPropagation.OnSkipped = domain.PropagateNoImpact
			}
			if len(stage.Dependencies) != 0 || stage.Propagation != wantPropagation {
				t.Errorf("quant.research independent Stage %s shape/propagation drifted: %+v", stage.Code, stage)
			}
		} else if len(stage.Dependencies) != 2 ||
			stage.Dependencies[0] != quantstagecontract.SMA20StageCode ||
			stage.Dependencies[1] != quantstagecontract.FactorStageCode ||
			stage.Propagation.OnSkipped != domain.PropagateNoImpact {
			t.Errorf("quant.research strategy Stage dependencies/skip propagation drifted: %+v", stage)
		}
		if stage.Retry.MaxAttempts != 2 {
			t.Errorf("quant.research Stage %s retry policy is not bounded: %+v", stage.Code, stage)
		}
	}
	if propagation.OnDegraded != domain.PropagateAccept ||
		propagation.OnSkipped != domain.PropagatePartial ||
		propagation.OnFailed != domain.PropagatePartial ||
		propagation.OnTimedOut != domain.PropagatePartial ||
		propagation.OnBlocked != domain.PropagatePartial {
		t.Fatalf("quant.research propagation policy drifted: %+v", propagation)
	}
}

func TestBuildModuleWorkflowSetDeclaresExactlyOneCompleteReportTemplate(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{
		workflowTestNewsCapabilities(true),
		workflowTestQuantCapabilities(),
	}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	if !set.RequiresCompleteReportProjector() {
		t.Fatal("the assembled set contains report.research and must require a RunResult projector at startup")
	}
	var complete []string
	for _, value := range set.templates {
		if value.ResolvedOutputKind() == template.OutputKindCompleteReport {
			complete = append(complete, value.Ref+"@"+value.Version)
		}
	}
	if len(complete) != 1 || complete[0] != reportResearchWorkflowTemplateRef+"@"+reportResearchWorkflowTemplateVersion {
		t.Fatalf("complete_report templates = %v, want only %s", complete, reportResearchWorkflowTemplateRef)
	}
}

func TestModuleWorkflowSetWithoutReportTemplateDoesNotRequireProjector(t *testing.T) {
	news := []stageport.ModuleCapabilities{workflowTestNewsCapabilities(true)}
	policies, err := BuildModuleResourcePolicies(news...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(news, policies)
	if err != nil {
		t.Fatal(err)
	}
	if set.RequiresCompleteReportProjector() {
		t.Fatal("a News-only set has no complete_report template and must not require a projector")
	}
	var empty *ModuleWorkflowSet
	if empty.RequiresCompleteReportProjector() {
		t.Fatal("nil workflow set must not require a projector")
	}
}

func TestBuildModuleWorkflowSetDeclaresCompleteReportWithoutFeedSources(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{
		workflowTestNewsCapabilities(false),
		workflowTestQuantCapabilities(),
	}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	var report *template.WorkflowTemplate
	for index := range set.templates {
		if set.templates[index].Ref == reportResearchWorkflowTemplateRef {
			report = &set.templates[index]
			break
		}
	}
	if report == nil {
		t.Fatal("report.research must remain available when News Feed sources are not configured")
	}
	if !set.RequiresCompleteReportProjector() {
		t.Fatal("report.research must still require its complete-report projector")
	}
	for _, stage := range report.Stages {
		if stage.Code == newsstagecontract.CollectFeedsStageCode {
			t.Fatal("report.research must not depend on the Feed collection Stage")
		}
	}
}
