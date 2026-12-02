package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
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
