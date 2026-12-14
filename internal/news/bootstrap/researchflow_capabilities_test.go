package bootstrap

import (
	"context"
	"testing"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

func TestResearchflowCapabilitiesExposeSearchWhenFeedIsNotConfigured(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := NewResearchflowCapabilities(
		context.Background(), cfg, nil, newRepositoryForTest(&newsstorage.MySQLRepository{}), func() string { return "news-test-id" },
	)
	if err != nil {
		t.Fatal(err)
	}
	declaration := capabilities.Declaration()
	if declaration.ModuleCode != "news" || len(declaration.Stages) != 2 ||
		declaration.Stages[0].Registration.StageCode != NewsSearchStageCode ||
		declaration.Stages[1].Registration.StageCode != NewsPrepareEvidenceStageCode {
		t.Fatalf("unconfigured Feed must expose Search and Prepare Evidence capabilities: %+v", declaration)
	}
	if len(declaration.OutputRegistries) != 1 ||
		declaration.OutputRegistries[0].Version != NewsSearchStageOutputRegistryVersion {
		t.Fatalf("Search-only output registry declaration = %+v", declaration.OutputRegistries)
	}
	if err := capabilities.PublishPolicies(context.Background(), newRepositoryForTest(&newsstorage.MySQLRepository{})); err != nil {
		t.Fatalf("publishing empty Feed policy set must be a no-op: %v", err)
	}
}

func TestResearchflowCapabilitiesDeclareFeedAndReturnDefensiveCopies(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	capabilities, err := NewResearchflowCapabilities(
		context.Background(), cfg, &platformhttpclient.Client{}, newRepositoryForTest(&newsstorage.MySQLRepository{}),
		func() string { return "news-test-id" },
	)
	if err != nil {
		t.Fatal(err)
	}
	declaration := capabilities.Declaration()
	if len(declaration.Stages) != 3 ||
		declaration.Stages[0].Registration.StageCode != NewsSearchStageCode ||
		declaration.Stages[1].Registration.StageCode != NewsPrepareEvidenceStageCode ||
		declaration.Stages[2].Registration.StageCode != NewsFeedStageCode {
		t.Fatalf("Feed-enabled capability registrations = %+v", declaration.Stages)
	}
	if len(declaration.OutputRegistries) != 1 ||
		declaration.OutputRegistries[0].Version != NewsFeedStageOutputRegistryVersion {
		t.Fatalf("Feed-enabled output registry declaration = %+v", declaration.OutputRegistries)
	}
	if len(declaration.ResourceInventories) != 2 ||
		declaration.ResourceInventories[1].PolicyRef != NewsFeedConfiguredSourcesRef ||
		len(declaration.ResourceInventories[1].Values) != 1 {
		t.Fatalf("Feed source inventory is incomplete: %+v", declaration.ResourceInventories)
	}

	declaration.Stages[0].Registration.StageCode = "mutated"
	declaration.Stages[0].ResourcePolicyRefs[0] = "mutated"
	declaration.OutputRegistries[0].Entries[0].StageCode = "mutated"
	declaration.ResourceInventories[1].Values[0] = "mutated"

	fresh := capabilities.Declaration()
	if fresh.Stages[0].Registration.StageCode != NewsSearchStageCode ||
		fresh.Stages[0].ResourcePolicyRefs[0] == "mutated" ||
		fresh.OutputRegistries[0].Entries[0].StageCode == "mutated" ||
		fresh.ResourceInventories[1].Values[0] == "mutated" {
		t.Fatalf("mutating a returned declaration changed internal capability state: %+v", fresh)
	}
}

func TestNewResearchflowCapabilitiesRejectsMissingRequiredDependencies(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewResearchflowCapabilities(context.Background(), cfg, nil, nil, func() string { return "id" }); err == nil {
		t.Fatal("missing News Repository must be rejected")
	}
	if _, err := NewResearchflowCapabilities(context.Background(), cfg, nil, newRepositoryForTest(&newsstorage.MySQLRepository{}), nil); err == nil {
		t.Fatal("missing ingest ID generator must be rejected")
	}
	if _, err := NewResearchflowCapabilities(nil, cfg, nil, newRepositoryForTest(&newsstorage.MySQLRepository{}), func() string { return "id" }); err == nil {
		t.Fatal("missing startup context must be rejected")
	}
}

func TestResearchflowCapabilitiesRequireSharedHTTPClientForConfiguredSearchProvider(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == newsconfig.SearXNGEndpointEnv {
			return "https://search.example.test", true
		}
		return "", false
	}))
	if err != nil {
		t.Fatal(err)
	}
	repository := newRepositoryForTest(&newsstorage.MySQLRepository{})
	ingestID := func() string { return "news-test-id" }
	if _, err := NewResearchflowCapabilities(context.Background(), cfg, nil, repository, ingestID); err == nil {
		t.Fatal("configured Search providers must require the Server-owned shared HTTP Client")
	}

	client, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	capabilities, err := NewResearchflowCapabilities(context.Background(), cfg, client, repository, ingestID)
	if err != nil {
		t.Fatalf("configured Search providers with shared HTTP Client: %v", err)
	}
	declaration := capabilities.Declaration()
	if len(declaration.Stages) != 2 || declaration.Stages[0].Registration.StageCode != NewsSearchStageCode ||
		declaration.Stages[1].Registration.StageCode != NewsPrepareEvidenceStageCode ||
		len(declaration.OutputRegistries) != 1 || declaration.OutputRegistries[0].Version != NewsSearchStageOutputRegistryVersion {
		t.Fatalf("configured Search capabilities lost the exact News contract: %+v", declaration)
	}
}


func TestResearchflowCapabilitiesKeepProviderPoliciesWithoutFeed(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key != newsconfig.ProviderOutputPoliciesEnv {
			return "", false
		}
		return `[
			{
				"provider_code": "brave",
				"policy_ref": "brave-output",
				"policy_version": "brave-output-v1",
				"policy": {
					"status": "approved",
					"allowed_purposes": ["internal_personal_research"],
					"allowed_content_kinds": ["abstract"],
					"allow_request_processing": true,
					"allow_cross_request_cache": false,
					"max_request_retention_seconds": 3600,
					"max_cache_retention_seconds": 0,
					"allowed_storage_modes": ["persistent_excerpt"],
					"max_persistence_retention_seconds": 3600,
					"effective_at": "2026-01-01T00:00:00Z",
					"evidence_ref": "personal-use:brave-output"
				}
			}
		]`, true
	}))
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := NewResearchflowCapabilities(
		context.Background(), cfg, nil, newRepositoryForTest(&newsstorage.MySQLRepository{}),
		func() string { return "news-test-id" },
	)
	if err != nil {
		t.Fatalf("Search Provider policy must not require Feed configuration: %v", err)
	}
	if len(capabilities.feedSources) != 0 || capabilities.feedAdapter != nil {
		t.Fatalf("Feed unexpectedly configured: %+v", capabilities)
	}
	if len(capabilities.providerPolicies) != 1 ||
		capabilities.providerPolicies[0].ProviderCode != "brave" {
		t.Fatalf("Search Provider policy was not retained: %+v", capabilities.providerPolicies)
	}
}
