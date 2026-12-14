package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsbootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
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

type registryTestNewsExecutor struct {
	adapter *newsstage.SearchCandidatesAdapter
}

func (e registryTestNewsExecutor) ExecuteStage(
	ctx context.Context,
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	parameters, err := newsstage.DecodeParameters(request.Parameters)
	if err != nil {
		return stageport.StageExecutionResult{}, err
	}
	result, err := e.adapter.Execute(ctx, parameters)
	if err != nil {
		return stageport.StageExecutionResult{}, err
	}
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptSucceeded,
		StageStatus:   stageport.StageSucceeded,
		ProviderResult: &stageport.ProviderResult{
			OutputType: result.OutputType, SchemaVersion: result.SchemaVersion,
			Payload: result.Payload, QualitySummary: result.QualitySummary,
		},
	}, nil
}

func TestNewsSearchStageOutputPassesExactResearchflowRegistryValidation(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	repository, err := newsbootstrap.NewRepository(&sql.DB{})
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := newsbootstrap.NewResearchflowCapabilities(
		context.Background(), cfg, nil, repository, func() string { return "news-test-id" },
	)
	if err != nil {
		t.Fatal(err)
	}
	declaration := capabilities.Declaration()
	if len(declaration.Stages) != 2 ||
		declaration.Stages[0].Registration.StageCode != newsbootstrap.NewsSearchStageCode ||
		declaration.Stages[1].Registration.StageCode != newsbootstrap.NewsPrepareEvidenceStageCode ||
		len(declaration.OutputRegistries) != 1 {
		t.Fatalf("unconfigured Feed must expose Search and Prepare Evidence capabilities with their output contract: %+v", declaration)
	}

	adapter, err := newsstage.NewSearchCandidatesAdapter(newsapp.NewSearchCandidates(
		newsapp.StaticProviderSet{Providers: []newsapp.Provider{registryTestNewsProvider{}}},
	))
	if err != nil {
		t.Fatal(err)
	}
	declaration.Stages[0].Registration.Executor = registryTestNewsExecutor{adapter: adapter}
	declaration.ResourceInventories[0].Values = []string{"empty_provider"}
	if err := declaration.Validate(); err != nil {
		t.Fatalf("News public capability declaration is invalid: %v", err)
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
	adapted := application.AdaptStagePortExecutor(declaration.Stages[0].Registration.Executor)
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
		StageCode: newsbootstrap.NewsSearchStageCode, TemplateVersion: newsSearchWorkflowTemplateVersion,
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
