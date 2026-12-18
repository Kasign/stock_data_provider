package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type capabilityTestExecutor struct {
	calls int
}

func (e *capabilityTestExecutor) ExecuteStage(context.Context, stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	e.calls++
	return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded}, nil
}

func capabilityTestModule(moduleCode string, stageCodes ...string) stageport.ModuleCapabilities {
	executor := &capabilityTestExecutor{}
	entries := make([]stageport.OutputEntry, 0, len(stageCodes))
	stages := make([]stageport.StageCapability, 0, len(stageCodes))
	for _, code := range stageCodes {
		stages = append(stages, stageport.StageCapability{
			Registration: stageport.Registration{StageCode: code, Executor: executor},
		})
		entries = append(entries, stageport.OutputEntry{
			StageCode: code, OutputType: code + ".output", SchemaVersion: "1.0.0",
			PayloadSchemaRef: code + ".payload", QualitySummarySchemaRef: code + ".quality",
			PayloadValidator:        func(json.RawMessage) error { return nil },
			QualitySummaryValidator: func(json.RawMessage) error { return nil },
		})
	}
	return stageport.ModuleCapabilities{
		ModuleCode:       moduleCode,
		Stages:           stages,
		OutputRegistries: []stageport.OutputRegistryDescriptor{{Version: map[string]string{"news": "1.0.0", "quant": "1.0.1", "first": "1.0.2", "second": "1.0.3", "sample": "1.0.4"}[moduleCode], Entries: entries}},
	}
}

func TestBuildModuleOutputRegistriesBuildsEachDescriptorOnceAndMapsEveryStage(t *testing.T) {
	news := capabilityTestModule("news", "news.search", "news.feed")
	quant := capabilityTestModule("quant", "quant.sma20", "quant.risk")
	registries, err := buildModuleOutputRegistries(news, quant)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(registries.all()); got != 2 {
		t.Fatalf("Registry count = %d, want 2", got)
	}
	for _, code := range []string{"news.search", "news.feed"} {
		registry, ok := registries.forStage(code)
		if !ok || registry.Version() != "1.0.0" {
			t.Fatalf("Stage %q Registry = %v, found=%t", code, registry, ok)
		}
	}
	for _, code := range []string{"quant.sma20", "quant.risk"} {
		registry, ok := registries.forStage(code)
		if !ok || registry.Version() != "1.0.1" {
			t.Fatalf("Stage %q Registry = %v, found=%t", code, registry, ok)
		}
	}
	copy := registries.all()
	copy[0] = nil
	if registries.all()[0] == nil {
		t.Fatal("mutating returned Registry slice changed internal Registry set")
	}
}

func TestBuildModuleOutputRegistriesRejectsDuplicateStageOwnership(t *testing.T) {
	first := capabilityTestModule("first", "shared.stage")
	second := capabilityTestModule("second", "shared.stage")
	if _, err := buildModuleOutputRegistries(first, second); err == nil {
		t.Fatal("duplicate Stage Output Registry ownership was accepted")
	}
}

func TestBuildModuleStageExecutorDispatcherConsumesModuleDeclarations(t *testing.T) {
	executor := &capabilityTestExecutor{}
	declaration := capabilityTestModule("sample", "sample.one", "sample.two")
	declaration.Stages[0].Registration.Executor = executor
	declaration.Stages[1].Registration.Executor = executor
	dispatcher, err := BuildModuleStageExecutorDispatcher(declaration)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"sample.one", "sample.two"} {
		if _, err := dispatcher.executor.ExecuteStage(context.Background(), application.StageExecutionRequest{
			Stage: domain.Stage{Code: code},
		}); err != nil {
			t.Fatalf("dispatch %s: %v", code, err)
		}
	}
	if executor.calls != 2 {
		t.Fatalf("Executor calls = %d, want 2", executor.calls)
	}
}

func TestBuildModuleCapabilityProjectionsFailClosedOnInvalidDeclaration(t *testing.T) {
	invalid := stageport.ModuleCapabilities{ModuleCode: "empty"}
	if _, err := buildModuleOutputRegistries(invalid); err == nil {
		t.Fatal("invalid empty module declaration was accepted for Output Registry construction")
	}
	if _, err := BuildModuleStageExecutorDispatcher(invalid); err == nil {
		t.Fatal("invalid empty module declaration was accepted for Dispatcher construction")
	}
}

func TestBuildModuleResourcePoliciesAggregatesDeclaredInventories(t *testing.T) {
	news := capabilityTestModule("news", "news.search", "news.feed")
	news.Stages[0].ResourcePolicyRefs = []string{stageport.NewsSearchConfiguredProvidersRef}
	news.Stages[1].ResourcePolicyRefs = []string{stageport.NewsFeedConfiguredSourcesRef}
	news.ResourceInventories = []stageport.ResourceInventory{
		{PolicyRef: stageport.NewsSearchConfiguredProvidersRef, Kind: stageport.ResourceInventoryProviderCodes, Values: []string{"bocha", "tavily"}},
		{PolicyRef: stageport.NewsFeedConfiguredSourcesRef, Kind: stageport.ResourceInventorySourceEndpointRefs, Values: []string{"source/endpoint@" + strings.Repeat("a", 64)}},
	}
	quant := capabilityTestModule("quant", "quant.sma20")
	quant.Stages[0].ResourcePolicyRefs = []string{stageport.QuantDailyBarsProvidersRef}
	quant.ResourceInventories = []stageport.ResourceInventory{
		{PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes, Values: []string{"eastmoney"}},
	}
	policies, err := BuildModuleResourcePolicies(news, quant)
	if err != nil {
		t.Fatal(err)
	}
	providers, err := policies.resolver.Resolve(context.Background(), stageport.NewsSearchConfiguredProvidersRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers.AllowedProviderCodes) != 2 || providers.AllowedProviderCodes[0] != "bocha" || providers.AllowedProviderCodes[1] != "tavily" {
		t.Fatalf("News provider snapshot = %#v", providers)
	}
	feed, err := policies.resolver.Resolve(context.Background(), stageport.NewsFeedConfiguredSourcesRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.AllowedSourceEndpointRefs) != 1 {
		t.Fatalf("News Feed source snapshot = %#v", feed)
	}
	quantSnapshot, err := policies.resolver.Resolve(context.Background(), stageport.QuantDailyBarsProvidersRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(quantSnapshot.AllowedProviderCodes) != 1 || quantSnapshot.AllowedProviderCodes[0] != "eastmoney" {
		t.Fatalf("Quant provider snapshot = %#v", quantSnapshot)
	}
	if err := policies.registry.ValidateSnapshot(quantSnapshot); err != nil {
		t.Fatalf("validate Quant snapshot: %v", err)
	}
}

func TestBuildModuleResourcePoliciesRejectsDuplicatePolicyOwnership(t *testing.T) {
	first := capabilityTestModule("first", "first.stage")
	first.Stages[0].ResourcePolicyRefs = []string{stageport.QuantDailyBarsProvidersRef}
	first.ResourceInventories = []stageport.ResourceInventory{{
		PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes, Values: []string{"eastmoney"},
	}}
	second := capabilityTestModule("second", "second.stage")
	second.Stages[0].ResourcePolicyRefs = []string{stageport.QuantDailyBarsProvidersRef}
	second.ResourceInventories = []stageport.ResourceInventory{{
		PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes, Values: []string{"eastmoney"},
	}}
	if _, err := BuildModuleResourcePolicies(first, second); err == nil {
		t.Fatal("duplicate ResourcePolicy ownership was accepted")
	}
}

func TestModuleResourcePolicyResolverRejectsUndeclaredInventoryAndHonorsContext(t *testing.T) {
	module := capabilityTestModule("quant", "quant.sma20")
	module.Stages[0].ResourcePolicyRefs = []string{stageport.QuantDailyBarsProvidersRef}
	module.ResourceInventories = []stageport.ResourceInventory{{
		PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes, Values: []string{"eastmoney"},
	}}
	policies, err := BuildModuleResourcePolicies(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policies.resolver.Resolve(context.Background(), stageport.NewsSearchConfiguredProvidersRef); !errors.Is(err, resourcepolicy.ErrPolicyNotFound) {
		t.Fatalf("undeclared policy error = %v, want ErrPolicyNotFound", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := policies.resolver.Resolve(ctx, stageport.QuantDailyBarsProvidersRef); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v, want context.Canceled", err)
	}
}

func TestBuildModuleResourcePoliciesCreatesCompositeReportPolicy(t *testing.T) {
	news := capabilityTestModule("news", "news.feed")
	news.Stages[0].ResourcePolicyRefs = []string{stageport.NewsFeedConfiguredSourcesRef}
	news.ResourceInventories = []stageport.ResourceInventory{{
		PolicyRef: stageport.NewsFeedConfiguredSourcesRef, Kind: stageport.ResourceInventorySourceEndpointRefs,
		Values: []string{"source/endpoint@" + strings.Repeat("a", 64)},
	}}
	quant := capabilityTestModule("quant", "quant.sma20")
	quant.Stages[0].ResourcePolicyRefs = []string{stageport.QuantDailyBarsProvidersRef}
	quant.ResourceInventories = []stageport.ResourceInventory{{
		PolicyRef: stageport.QuantDailyBarsProvidersRef, Kind: stageport.ResourceInventoryProviderCodes,
		Values: []string{"eastmoney"},
	}}
	policies, err := BuildModuleResourcePolicies(news, quant)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := policies.resolver.Resolve(context.Background(), resourcepolicy.ReportResearchCompositeRef)
	if err != nil {
		t.Fatalf("composite report policy must resolve when both inventories exist: %v", err)
	}
	if len(snapshot.AllowedProviderCodes) != 1 || len(snapshot.AllowedSourceEndpointRefs) != 1 {
		t.Fatalf("composite snapshot must carry both inventories: %#v", snapshot)
	}

	onlyQuant, err := BuildModuleResourcePolicies(quant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := onlyQuant.resolver.Resolve(context.Background(), resourcepolicy.ReportResearchCompositeRef); !errors.Is(err, resourcepolicy.ErrPolicyNotFound) {
		t.Fatalf("composite policy must be undeclared without the Feed inventory, got %v", err)
	}
}
