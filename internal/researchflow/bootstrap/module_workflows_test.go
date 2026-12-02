package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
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
	stages := []stageport.StageCapability{{
		Registration:       stageport.Registration{StageCode: newsstagecontract.SearchCandidatesStageCode, Executor: workflowTestStageExecutor{}},
		ResourcePolicyRefs: []string{stageport.NewsSearchConfiguredProvidersRef},
	}}
	entries := []stageport.OutputEntry{workflowTestEntry(
		newsstagecontract.SearchCandidatesStageCode, newsstagecontract.SearchCandidatesOutputType,
		newsstagecontract.SearchCandidatesSchemaVersion, newsstagecontract.SearchCandidatesPayloadSchemaRef,
		newsstagecontract.SearchCandidatesQualitySummarySchemaRef,
	)}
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
	version := "1.0.0"
	if withFeed {
		version = "1.2.0"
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
	}
	outputTypes := []string{
		quantstagecontract.SMA20OutputType, quantstagecontract.FactorOutputType,
		quantstagecontract.TrendOutputType, quantstagecontract.RiskOutputType,
	}
	schemaVersions := []string{
		quantstagecontract.SMA20SchemaVersion, quantstagecontract.FactorSchemaVersion,
		quantstagecontract.TrendSchemaVersion, quantstagecontract.RiskSchemaVersion,
	}
	payloadRefs := []string{
		"doc/quant/schema/QNT-CTR-005-sma20-stage-output-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-factor-stage-output-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-trend-stage-output-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-risk-stage-output-3.0.0.schema.json",
	}
	qualityRefs := []string{
		"doc/quant/schema/QNT-CTR-005-sma20-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-factor-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-trend-quality-summary-1.0.0.schema.json",
		"doc/quant/schema/QNT-CTR-003-risk-quality-summary-1.0.1.schema.json",
	}
	versions := []string{"1.1.0", "1.3.0", "1.4.0", "1.9.0"}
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
	set, err := BuildModuleWorkflowSet(declarations, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Templates) != 7 {
		t.Fatalf("workflow template count = %d, want 7", len(set.Templates))
	}
	refs := make(map[string]bool, len(set.Templates))
	for _, value := range set.Templates {
		refs[value.Ref] = true
	}
	for _, ref := range []string{
		NewsSearchWorkflowTemplateRef, NewsFeedWorkflowTemplateRef,
		QuantSMA20WorkflowTemplateRef, QuantFactorWorkflowTemplateRef,
		QuantTrendWorkflowTemplateRef, QuantRiskWorkflowTemplateRef,
		QuantResearchWorkflowTemplateRef,
	} {
		if !refs[ref] {
			t.Fatalf("module workflow set is missing template %q", ref)
		}
	}
	for _, version := range []string{"1.2.0", "1.1.0", "1.3.0", "1.4.0", "1.9.0", QuantResearchCombinedOutputRegistryVersion} {
		if _, err := set.OutputRegistries.Resolve(version); err != nil {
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
	set, err := BuildModuleWorkflowSet(declarations, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Templates) != 1 || set.Templates[0].Ref != NewsSearchWorkflowTemplateRef {
		t.Fatalf("workflow templates = %+v, want only News Search", set.Templates)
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
	set, err := BuildModuleWorkflowSet(declarations, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	templates := make(map[string]template.WorkflowTemplate, len(set.Templates))
	for _, value := range set.Templates {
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
		timeoutMS            int64
	}{
		{QuantSMA20WorkflowTemplateRef, QuantSMA20WorkflowTemplateVersion, QuantSMA20ParameterSchemaRef, quantstagecontract.SMA20StageCode, "1.1.0", QuantSMA20ApplicabilityRuleRef, QuantSMA20ApplicabilityVersion, 120000},
		{QuantFactorWorkflowTemplateRef, QuantFactorWorkflowTemplateVersion, QuantFactorParameterSchemaRef, quantstagecontract.FactorStageCode, "1.3.0", QuantFactorApplicabilityRuleRef, QuantFactorApplicabilityVersion, 120000},
		{QuantTrendWorkflowTemplateRef, QuantTrendWorkflowTemplateVersion, QuantTrendParameterSchemaRef, quantstagecontract.TrendStageCode, "1.4.0", QuantTrendApplicabilityRuleRef, QuantTrendApplicabilityVersion, 120000},
		{QuantRiskWorkflowTemplateRef, QuantRiskWorkflowTemplateVersion, QuantRiskParameterSchemaRef, quantstagecontract.RiskStageCode, "1.9.0", QuantRiskApplicabilityRuleRef, QuantRiskApplicabilityVersion, 60000},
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
			stage.Retry.MaxAttempts != 1 || stage.Retry.AttemptTimeoutMS != tc.timeoutMS {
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
	combined, ok := templates[QuantResearchWorkflowTemplateRef]
	if !ok {
		t.Fatal("module workflow set is missing quant.research")
	}
	if combined.Version != QuantResearchWorkflowTemplateVersion ||
		combined.ParameterSchemaRef != QuantResearchParameterSchemaRef ||
		combined.ParameterScope != template.ParameterScopePerStage ||
		combined.OutputRegistryVersion != QuantResearchCombinedOutputRegistryVersion ||
		combined.RequiresHardRiskGate || len(combined.Stages) != 4 {
		t.Fatalf("quant.research has unexpected frozen template contract: %+v", combined)
	}
	wantCombinedStages := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
	}
	for index, stage := range combined.Stages {
		if stage.Code != wantCombinedStages[index] || !stage.Required ||
			stage.Propagation.OnDegraded != domain.PropagateAccept ||
			stage.Propagation.OnSkipped != domain.PropagateFail ||
			stage.Propagation.OnFailed != domain.PropagateFail ||
			stage.Propagation.OnTimedOut != domain.PropagateFail ||
			stage.Propagation.OnBlocked != domain.PropagateFail {
			t.Errorf("quant.research Stage %d violates frozen contract: %+v", index, stage)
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
	set, err := BuildModuleWorkflowSet(declarations, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	byRef := make(map[string]template.WorkflowTemplate, len(set.Templates))
	for _, value := range set.Templates {
		byRef[value.Ref] = value
	}

	search := byRef[NewsSearchWorkflowTemplateRef]
	if search.Version != NewsSearchWorkflowTemplateWithFeedVersion ||
		search.ParameterSchemaRef != NewsSearchParameterSchemaRef ||
		search.OutputRegistryVersion != "1.2.0" ||
		search.ResourcePolicyRef != resourcepolicy.NewsSearchConfiguredProvidersRef ||
		!search.AllowEmptyInputs || search.RequiresHardRiskGate || len(search.Stages) != 1 {
		t.Fatalf("News Search frozen template drifted: %+v", search)
	}
	searchStage := search.Stages[0]
	if searchStage.Code != newsstagecontract.SearchCandidatesStageCode || !searchStage.Required ||
		searchStage.Applicability.RuleRef != NewsSearchApplicabilityRuleRef ||
		searchStage.Applicability.RuleVersion != NewsSearchApplicabilityVersion ||
		searchStage.Retry.Ref != NewsSearchRetryPolicyRef ||
		searchStage.Retry.MaxAttempts != 2 ||
		searchStage.Retry.AttemptTimeoutMS != 30000 ||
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

	feed := byRef[NewsFeedWorkflowTemplateRef]
	if feed.Version != NewsFeedWorkflowTemplateVersion ||
		feed.ParameterSchemaRef != NewsFeedParameterSchemaRef ||
		feed.OutputRegistryVersion != "1.2.0" ||
		feed.ResourcePolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		!feed.AllowEmptyInputs || feed.RequiresHardRiskGate || len(feed.Stages) != 1 {
		t.Fatalf("News Feed frozen template drifted: %+v", feed)
	}
	feedStage := feed.Stages[0]
	if feedStage.Code != newsstagecontract.CollectFeedsStageCode || !feedStage.Required ||
		feedStage.Applicability.RuleRef != NewsFeedApplicabilityRuleRef ||
		feedStage.Applicability.RuleVersion != NewsFeedApplicabilityVersion ||
		feedStage.Retry.Ref != NewsFeedRetryPolicyRef ||
		feedStage.Retry.MaxAttempts != 3 ||
		feedStage.Retry.AttemptTimeoutMS != 60000 ||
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
		timeoutMS                                                     int64
	}{
		{QuantSMA20WorkflowTemplateRef, QuantSMA20WorkflowTemplateVersion, QuantSMA20ParameterSchemaRef, quantstagecontract.SMA20StageCode, "1.1.0", QuantSMA20RetryPolicyRef, 120000},
		{QuantFactorWorkflowTemplateRef, QuantFactorWorkflowTemplateVersion, QuantFactorParameterSchemaRef, quantstagecontract.FactorStageCode, "1.3.0", QuantFactorRetryPolicyRef, 120000},
		{QuantTrendWorkflowTemplateRef, QuantTrendWorkflowTemplateVersion, QuantTrendParameterSchemaRef, quantstagecontract.TrendStageCode, "1.4.0", QuantTrendRetryPolicyRef, 120000},
		{QuantRiskWorkflowTemplateRef, QuantRiskWorkflowTemplateVersion, QuantRiskParameterSchemaRef, quantstagecontract.RiskStageCode, "1.9.0", QuantRiskRetryPolicyRef, 60000},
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
			stage.Retry.Ref != tc.retryRef || stage.Retry.MaxAttempts != 1 ||
			stage.Retry.AttemptTimeoutMS != tc.timeoutMS ||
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
	risk := byRef[QuantRiskWorkflowTemplateRef]
	if risk.RequiresHardRiskGate {
		t.Fatal("Quant RiskDecision must not silently become a Run-level hard gate")
	}
}

func workflowTestNewsOutputRegistry(t *testing.T, withFeed bool) *StageOutputRegistry {
	t.Helper()
	declaration := workflowTestNewsCapabilities(withFeed)
	outputs, err := BuildModuleOutputRegistries(declaration)
	if err != nil {
		t.Fatal(err)
	}
	stageCode := newsstagecontract.SearchCandidatesStageCode
	if withFeed {
		stageCode = newsstagecontract.CollectFeedsStageCode
	}
	registry, ok := outputs.ForStage(stageCode)
	if !ok {
		t.Fatalf("News Output Registry missing Stage %q", stageCode)
	}
	return registry
}

func workflowTestQuantTemplateInputs(t *testing.T, stageCode string) (*StageOutputRegistry, *resourcepolicy.Registry, *parameterschema.Validator, QuantStageTemplateIdentity) {
	t.Helper()
	outputs, err := BuildModuleOutputRegistries(workflowTestQuantCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	registry, ok := outputs.ForStage(stageCode)
	if !ok {
		t.Fatalf("Quant Output Registry missing Stage %q", stageCode)
	}
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	identity := QuantStageTemplateIdentity{RegistryVersion: registry.Version(), ProviderCode: quantbootstrap.QuantProviderCode}
	switch stageCode {
	case quantstagecontract.SMA20StageCode:
		identity.StageCode = quantbootstrap.QuantSMA20StageCode
		identity.OutputType = quantbootstrap.SMA20OutputType
		identity.SchemaVersion = quantbootstrap.SMA20SchemaVersion
		identity.PayloadSchemaRef = quantbootstrap.SMA20PayloadSchemaRef
		identity.QualitySummarySchemaRef = quantbootstrap.SMA20QualitySchemaRef
		identity.ProviderCode = quantbootstrap.SMA20ProviderCode
	case quantstagecontract.FactorStageCode:
		identity.StageCode = quantbootstrap.QuantFactorStageCode
		identity.OutputType = quantbootstrap.FactorOutputType
		identity.SchemaVersion = quantbootstrap.FactorSchemaVersion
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
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	value, err := BuildNewsSearchWorkflowTemplate(
		registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, registry.Version(), "",
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := template.Validate(value, nil); err != nil {
		t.Fatalf("News Search frozen template is invalid: %v", err)
	}
	if value.Ref != NewsSearchWorkflowTemplateRef ||
		value.Version != NewsSearchWorkflowTemplateVersion ||
		value.ParameterSchemaRef != NewsSearchParameterSchemaRef ||
		value.OutputRegistryVersion != registry.Version() ||
		value.ResourcePolicyRef != resourcepolicy.NewsSearchConfiguredProvidersRef ||
		!value.AllowEmptyInputs || value.RequiresHardRiskGate || len(value.Stages) != 1 {
		t.Fatalf("News Search template identity drifted: %+v", value)
	}
	stage := value.Stages[0]
	if stage.Code != newsstagecontract.SearchCandidatesStageCode || !stage.Required ||
		stage.Applicability.RuleRef != NewsSearchApplicabilityRuleRef ||
		stage.Applicability.RuleVersion != NewsSearchApplicabilityVersion ||
		stage.Retry.Ref != NewsSearchRetryPolicyRef || stage.Retry.MaxAttempts != 2 ||
		stage.Retry.AttemptTimeoutMS != 30000 ||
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
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	value, err := BuildNewsSearchWorkflowTemplate(
		registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, "", registry.Version(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if value.OutputRegistryVersion != registry.Version() ||
		value.Version != NewsSearchWorkflowTemplateWithFeedVersion {
		t.Fatalf("combined News Registry must publish the immutable Search template version: %+v", value)
	}
}

func TestBuildNewsSearchWorkflowTemplateFailsClosedOnMissingPrerequisites(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, false)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator := ResearchflowApplicabilityEvaluator{}
	if _, err := BuildNewsSearchWorkflowTemplate(nil, policies, schemas, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing Output Registry was accepted")
	}
	if _, err := BuildNewsSearchWorkflowTemplate(registry, nil, schemas, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing ResourcePolicy Registry was accepted")
	}
	if _, err := BuildNewsSearchWorkflowTemplate(registry, policies, nil, evaluator, registry.Version(), ""); err == nil {
		t.Fatal("missing parameter Schema validator was accepted")
	}
	if _, err := BuildNewsSearchWorkflowTemplate(registry, policies, schemas, nil, registry.Version(), ""); err == nil {
		t.Fatal("missing Applicability evaluator was accepted")
	}
}

func TestBuildNewsFeedWorkflowTemplateFreezesConfiguredSourcesAndRetryContract(t *testing.T) {
	registry := workflowTestNewsOutputRegistry(t, true)
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{"source-a/primary@" + strings.Repeat("a", 64), "source-b/primary@" + strings.Repeat("b", 64)}
	value, err := BuildNewsFeedWorkflowTemplate(
		registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, registry.Version(), refs,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := template.Validate(value, nil); err != nil {
		t.Fatalf("News Feed frozen template is invalid: %v", err)
	}
	if value.Ref != NewsFeedWorkflowTemplateRef ||
		value.Version != NewsFeedWorkflowTemplateVersion ||
		value.ParameterSchemaRef != NewsFeedParameterSchemaRef ||
		value.OutputRegistryVersion != registry.Version() ||
		value.ResourcePolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		!value.AllowEmptyInputs || value.RequiresHardRiskGate || len(value.Stages) != 1 {
		t.Fatalf("News Feed template identity drifted: %+v", value)
	}
	stage := value.Stages[0]
	if stage.Code != newsstagecontract.CollectFeedsStageCode || !stage.Required ||
		stage.Applicability.RuleRef != NewsFeedApplicabilityRuleRef ||
		stage.Applicability.RuleVersion != NewsFeedApplicabilityVersion ||
		stage.Retry.Ref != NewsFeedRetryPolicyRef || stage.Retry.MaxAttempts != 3 ||
		stage.Retry.AttemptTimeoutMS != 60000 ||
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
	schemas, err := NewParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildNewsFeedWorkflowTemplate(
		registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, registry.Version(), nil,
	); err == nil {
		t.Fatal("News Feed workflow template accepted empty source inventory")
	}
}

func TestBuildQuantSMA20WorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.SMA20StageCode)
	value, err := BuildQuantSMA20WorkflowTemplate(registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != QuantSMA20WorkflowTemplateRef || value.Version != QuantSMA20WorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantSMA20ParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != QuantSMA20RetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 1 || value.Stages[0].Retry.AttemptTimeoutMS != 120000 {
		t.Fatalf("Quant SMA20 frozen template drifted: %+v", value)
	}
}

func TestBuildQuantFactorWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.FactorStageCode)
	value, err := BuildQuantFactorWorkflowTemplate(registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != QuantFactorWorkflowTemplateRef || value.Version != QuantFactorWorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantFactorParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != QuantFactorRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 1 || value.Stages[0].Retry.AttemptTimeoutMS != 120000 {
		t.Fatalf("Quant Factor frozen template drifted: %+v", value)
	}
}

func TestBuildQuantTrendWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.TrendStageCode)
	value, err := BuildQuantTrendWorkflowTemplate(registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != QuantTrendWorkflowTemplateRef || value.Version != QuantTrendWorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantTrendParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode ||
		value.Stages[0].Retry.Ref != QuantTrendRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 1 || value.Stages[0].Retry.AttemptTimeoutMS != 120000 {
		t.Fatalf("Quant Trend frozen template drifted: %+v", value)
	}
}

func TestBuildQuantRiskWorkflowTemplateFreezesItsModuleContract(t *testing.T) {
	registry, policies, schemas, identity := workflowTestQuantTemplateInputs(t, quantstagecontract.RiskStageCode)
	value, err := BuildQuantRiskWorkflowTemplate(registry, policies, schemas, ResearchflowApplicabilityEvaluator{}, identity)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != QuantRiskWorkflowTemplateRef || value.Version != QuantRiskWorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantRiskParameterSchemaRef ||
		value.OutputRegistryVersion != identity.RegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		value.RequiresHardRiskGate || len(value.Stages) != 1 ||
		value.Stages[0].Code != identity.StageCode || value.Stages[0].GateType != "" ||
		value.Stages[0].Retry.Ref != QuantRiskRetryPolicyRef ||
		value.Stages[0].Retry.MaxAttempts != 1 || value.Stages[0].Retry.AttemptTimeoutMS != 60000 {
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
	combined, err := BuildQuantResearchOutputRegistry(
		declaration.OutputRegistries, discriminators, QuantResearchCombinedOutputRegistryVersion,
	)
	if err != nil {
		t.Fatal(err)
	}
	if combined.Version() != QuantResearchCombinedOutputRegistryVersion {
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
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.1.0", "1.3.0", "1.4.0", "1.9.0", QuantResearchCombinedOutputRegistryVersion} {
		registry, resolveErr := set.OutputRegistries.Resolve(version)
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
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	var value *template.WorkflowTemplate
	for index := range set.Templates {
		if set.Templates[index].Ref == QuantResearchWorkflowTemplateRef {
			value = &set.Templates[index]
			break
		}
	}
	if value == nil {
		t.Fatal("module workflow set is missing quant.research")
	}
	if value.Version != QuantResearchWorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantResearchParameterSchemaRef ||
		value.ParameterScope != template.ParameterScopePerStage ||
		value.OutputRegistryVersion != QuantResearchCombinedOutputRegistryVersion ||
		value.RequiresHardRiskGate || len(value.Stages) != 4 {
		t.Fatalf("quant.research frozen template shape drifted: %+v", *value)
	}
	wantCodes := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
	}
	propagation := QuantResearchPropagation()
	for index, stage := range value.Stages {
		if stage.Code != wantCodes[index] || !stage.Required || len(stage.Dependencies) != 0 {
			t.Errorf("quant.research Stage %d shape drifted: %+v", index, stage)
		}
		if stage.Propagation != propagation {
			t.Errorf("quant.research Stage %s propagation = %+v, want %+v", stage.Code, stage.Propagation, propagation)
		}
		if stage.Retry.MaxAttempts != 1 || stage.Retry.AttemptTimeoutMS <= 0 {
			t.Errorf("quant.research Stage %s retry policy is not bounded: %+v", stage.Code, stage.Retry)
		}
	}
	if propagation.OnDegraded != domain.PropagateAccept ||
		propagation.OnSkipped != domain.PropagateFail ||
		propagation.OnFailed != domain.PropagateFail ||
		propagation.OnTimedOut != domain.PropagateFail ||
		propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("quant.research propagation policy drifted: %+v", propagation)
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
	combined, err := BuildQuantResearchOutputRegistry(
		declaration.OutputRegistries, discriminators, QuantResearchCombinedOutputRegistryVersion,
	)
	if err != nil {
		t.Fatal(err)
	}
	if combined.Version() != QuantResearchCombinedOutputRegistryVersion {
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
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.1.0", "1.3.0", "1.4.0", "1.9.0", QuantResearchCombinedOutputRegistryVersion} {
		registry, resolveErr := set.OutputRegistries.Resolve(version)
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
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies.Registry())
	if err != nil {
		t.Fatal(err)
	}
	var value *template.WorkflowTemplate
	for index := range set.Templates {
		if set.Templates[index].Ref == QuantResearchWorkflowTemplateRef {
			value = &set.Templates[index]
			break
		}
	}
	if value == nil {
		t.Fatal("module workflow set is missing quant.research")
	}
	if value.Version != QuantResearchWorkflowTemplateVersion ||
		value.ParameterSchemaRef != QuantResearchParameterSchemaRef ||
		value.ParameterScope != template.ParameterScopePerStage ||
		value.OutputRegistryVersion != QuantResearchCombinedOutputRegistryVersion ||
		value.RequiresHardRiskGate || len(value.Stages) != 4 {
		t.Fatalf("quant.research frozen template shape drifted: %+v", *value)
	}
	wantCodes := []string{
		quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
	}
	propagation := QuantResearchPropagation()
	for index, stage := range value.Stages {
		if stage.Code != wantCodes[index] || !stage.Required || len(stage.Dependencies) != 0 {
			t.Errorf("quant.research Stage %d shape drifted: %+v", index, stage)
		}
		if stage.Propagation != propagation {
			t.Errorf("quant.research Stage %s propagation = %+v, want %+v", stage.Code, stage.Propagation, propagation)
		}
		if stage.Retry.MaxAttempts != 1 || stage.Retry.AttemptTimeoutMS <= 0 {
			t.Errorf("quant.research Stage %s retry policy is not bounded: %+v", stage.Code, stage.Retry)
		}
	}
	if propagation.OnDegraded != domain.PropagateAccept ||
		propagation.OnSkipped != domain.PropagateFail ||
		propagation.OnFailed != domain.PropagateFail ||
		propagation.OnTimedOut != domain.PropagateFail ||
		propagation.OnBlocked != domain.PropagateFail {
		t.Fatalf("quant.research propagation policy drifted: %+v", propagation)
	}
}
