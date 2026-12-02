package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

type newsStageTestProvider struct {
	code       string
	candidates []newsdomain.Candidate
	err        error
}

func (p newsStageTestProvider) Code() string { return p.code }

func (p newsStageTestProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate, error) {
	return p.candidates, p.err
}

func TestNewsSearchStageCompositionProviderCodesAreStableAndValidated(t *testing.T) {
	composition, err := newNewsSearchStageCompositionWithProviders(newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "tavily"},
		newsStageTestProvider{code: "bocha"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	codes, err := composition.providerCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 2 || codes[0] != "bocha" || codes[1] != "tavily" {
		t.Fatalf("Provider inventory is not canonical: %#v", codes)
	}

	duplicate, err := newNewsSearchStageCompositionWithProviders(newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "bocha"},
		newsStageTestProvider{code: "bocha"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := duplicate.providerCodes(); err == nil {
		t.Fatal("duplicate Provider Code was accepted")
	}
}

func TestNewsSearchStageCompositionRegistersExactOutputAndUsesPlatformClientOnlyWhenConfigured(t *testing.T) {
	unconfigured, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	composition, err := newNewsSearchStageComposition(unconfigured, nil)
	if err != nil {
		t.Fatal(err)
	}
	if composition.registry.Version() != newsSearchStageOutputRegistryVersion {
		t.Fatalf("unexpected registry version: %s", composition.registry.Version())
	}
	entry, ok := composition.registry.Entry(
		newsstage.SearchCandidatesStageCode, newsstage.SearchCandidatesOutputType, newsstage.SearchCandidatesSchemaVersion,
	)
	if !ok {
		t.Fatal("News SearchCandidates output is not registered")
	}
	if entry.PayloadSchemaRef != newsstage.SearchCandidatesPayloadSchemaRef ||
		entry.QualitySummarySchemaRef != newsstage.SearchCandidatesQualitySummarySchemaRef {
		t.Fatalf("registry schema refs do not match News contract: %+v", entry)
	}
	_ = executor
	result, err := composition.executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
		Stage:          researchflowdomain.Stage{Code: newsstage.SearchCandidatesStageCode},
		Parameters:     json.RawMessage(`{"query":"market","limit":10}`),
		ResourcePolicy: testNewsResourcePolicy(t, []string{"bocha"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != researchflowdomain.StageFailed ||
		len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "news_all_providers_skipped" {
		t.Fatalf("missing providers must fail closed: %+v", result)
	}
	if err := researchflowapplication.ValidateStageExecutionResult(result); err != nil {
		t.Fatalf("failed result is not a valid Researchflow outcome: %v", err)
	}

	configured, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == newsconfig.SearXNGEndpointEnv {
			return "https://search.example.test", true
		}
		return "", false
	}))
	if err != nil {
		t.Fatal(err)
	}
	sharedClient, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer sharedClient.CloseIdleConnections()
	if _, err := newNewsSearchStageComposition(configured, nil); err == nil {
		t.Fatal("configured providers must fail closed without the Server-owned shared HTTP Client")
	}
	withProvider, err := newNewsSearchStageComposition(configured, sharedClient)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := withProvider.registry.Entry(
		newsstage.SearchCandidatesStageCode, newsstage.SearchCandidatesOutputType, newsstage.SearchCandidatesSchemaVersion,
	); !ok {
		t.Fatal("configured composition lost the exact output registry entry")
	}
}

func TestNewsSearchStageOutputPassesExactRegistryValidation(t *testing.T) {
	composition, err := newNewsSearchStageCompositionWithProviders(newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "empty_provider"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := composition.executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
		Stage:          researchflowdomain.Stage{Code: newsstage.SearchCandidatesStageCode},
		Parameters:     json.RawMessage(`{"query":"market","limit":10}`),
		ResourcePolicy: testNewsResourcePolicy(t, []string{"empty_provider"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := stageoutput.ExecutionIdentity{
		RunRef: "run-1", StageRef: "stage-1", AttemptRef: "attempt-1",
		StageCode: newsstage.SearchCandidatesStageCode, TemplateVersion: "1.0.0",
		RegistryVersion: composition.registry.Version(),
	}
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, time.Date(2026, 11, 16, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := composition.registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("News output failed exact Registry validation: %v", err)
	}
}
