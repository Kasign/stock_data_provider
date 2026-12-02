package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsbootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type registryTestNewsProvider struct{}

func (registryTestNewsProvider) Code() string { return "empty_provider" }

func (registryTestNewsProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate, error) {
	return nil, nil
}

func TestNewsSearchStageOutputPassesExactResearchflowRegistryValidation(t *testing.T) {
	providers := newsapp.StaticProviderSet{Providers: []newsapp.Provider{registryTestNewsProvider{}}}
	executor, err := newsbootstrap.NewNewsSearchStageExecutor(providers, newsbootstrap.NewSearchCandidatesAdapter)
	if err != nil {
		t.Fatal(err)
	}
	declaration := stageport.ModuleCapabilities{
		ModuleCode: "news",
		Stages: []stageport.StageCapability{{
			Registration:       stageport.Registration{StageCode: newsbootstrap.NewsSearchStageCode, Executor: executor},
			ResourcePolicyRefs: []string{stageport.NewsSearchConfiguredProvidersRef},
		}},
		OutputRegistries: []stageport.OutputRegistryDescriptor{
			newsbootstrap.NewsStageOutputDescriptor(newsbootstrap.NewsSearchStageOutputRegistryVersion, false),
		},
		ResourceInventories: []stageport.ResourceInventory{{
			PolicyRef: stageport.NewsSearchConfiguredProvidersRef,
			Kind:      stageport.ResourceInventoryProviderCodes,
			Values:    []string{"empty_provider"},
		}},
	}
	registries, err := buildModuleOutputRegistries(declaration)
	if err != nil {
		t.Fatal(err)
	}
	registry, ok := registries.forStage(newsbootstrap.NewsSearchStageCode)
	if !ok {
		t.Fatal("News Search Stage Output Registry is missing")
	}

	policyRegistry, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	policy, err := policyRegistry.Resolve(stageport.NewsSearchConfiguredProvidersRef, []string{"empty_provider"})
	if err != nil {
		t.Fatal(err)
	}
	adapted := application.AdaptStagePortExecutor(executor)
	result, err := adapted.ExecuteStage(context.Background(), application.StageExecutionRequest{
		Stage:          domain.Stage{Code: newsbootstrap.NewsSearchStageCode},
		Parameters:     json.RawMessage(`{"query":"market","limit":10}`),
		ResourcePolicy: policy,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ProviderResult == nil {
		t.Fatal("News Search Stage did not produce a ProviderResult")
	}

	identity := stageoutput.ExecutionIdentity{
		RunRef: "run-1", StageRef: "stage-1", AttemptRef: "attempt-1",
		StageCode: newsbootstrap.NewsSearchStageCode, TemplateVersion: "1.0.0",
		RegistryVersion: registry.Version(),
	}
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, time.Date(2026, 11, 16, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("News Search output failed exact Researchflow Registry validation: %v", err)
	}
}
