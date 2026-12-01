package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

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
			PayloadValidator: func(json.RawMessage) error { return nil },
			QualitySummaryValidator: func(json.RawMessage) error { return nil },
		})
	}
	return stageport.ModuleCapabilities{
		ModuleCode: moduleCode,
		Stages: stages,
		OutputRegistries: []stageport.OutputRegistryDescriptor{{Version: map[string]string{"news": "1.0.0", "quant": "1.0.1", "first": "1.0.2", "second": "1.0.3", "sample": "1.0.4"}[moduleCode], Entries: entries}},
	}
}

func TestBuildModuleOutputRegistriesBuildsEachDescriptorOnceAndMapsEveryStage(t *testing.T) {
	news := capabilityTestModule("news", "news.search", "news.feed")
	quant := capabilityTestModule("quant", "quant.sma20", "quant.risk")
	registries, err := BuildModuleOutputRegistries(news, quant)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(registries.Registries()); got != 2 {
		t.Fatalf("Registry count = %d, want 2", got)
	}
	for _, code := range []string{"news.search", "news.feed"} {
		registry, ok := registries.ForStage(code)
		if !ok || registry.Version() != "1.0.0" {
			t.Fatalf("Stage %q Registry = %v, found=%t", code, registry, ok)
		}
	}
	for _, code := range []string{"quant.sma20", "quant.risk"} {
		registry, ok := registries.ForStage(code)
		if !ok || registry.Version() != "1.0.1" {
			t.Fatalf("Stage %q Registry = %v, found=%t", code, registry, ok)
		}
	}
	copy := registries.Registries()
	copy[0] = nil
	if registries.Registries()[0] == nil {
		t.Fatal("mutating returned Registry slice changed internal Registry set")
	}
}

func TestBuildModuleOutputRegistriesRejectsDuplicateStageOwnership(t *testing.T) {
	first := capabilityTestModule("first", "shared.stage")
	second := capabilityTestModule("second", "shared.stage")
	if _, err := BuildModuleOutputRegistries(first, second); err == nil {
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
		if _, err := dispatcher.ExecuteStage(context.Background(), StageExecutionRequest{
			Stage: Stage{Code: code},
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
	if _, err := BuildModuleOutputRegistries(invalid); err == nil {
		t.Fatal("invalid empty module declaration was accepted for Output Registry construction")
	}
	if _, err := BuildModuleStageExecutorDispatcher(invalid); err == nil {
		t.Fatal("invalid empty module declaration was accepted for Dispatcher construction")
	}
}
