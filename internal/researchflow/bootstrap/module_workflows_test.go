package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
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
