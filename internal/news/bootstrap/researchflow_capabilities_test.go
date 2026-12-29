package bootstrap

import (
	"context"
	"testing"
	"time"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

type researchflowFeedRepositoryFake struct {
	repositoryPorts
	records []newsapp.EvidencePITRecord
}

func (f *researchflowFeedRepositoryFake) ListEvidenceVersionsAt(_ context.Context, request newsapp.ListEvidenceRequest) ([]newsapp.EvidencePITRecord, error) {
	return append([]newsapp.EvidencePITRecord(nil), f.records...), nil
}

type researchflowEvidenceReaderFake struct {
	denied   map[string]map[newscontract.EvidenceContentLevel]bool
	records  map[string]newscontract.ResearchEvidenceRecord
	requests []newscontract.GetEvidenceRequest
}

func (f *researchflowEvidenceReaderFake) Execute(_ context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	f.requests = append(f.requests, request)
	if f.denied[request.NewsID][request.RequestedContentLevel] {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAuthorizationDenied
	}
	return f.records[request.NewsID], nil
}

func TestListFeedCandidatesUsesNewsAuthorizedEvidenceReader(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	published := systemAsOf.Add(-time.Hour)
	title := "浦发银行公告"
	relationRefs := []string{"security:600000.SH"}
	repository := &researchflowFeedRepositoryFake{records: []newsapp.EvidencePITRecord{
		{
			SourceRef: "feed-source-1",
			Observation: newsdomain.Observation{
				ID: "observation-1", SourceID: "feed-source-1", ProviderCode: "provider-1",
				Candidate: newsdomain.Candidate{
					SubjectRefs: relationRefs, ProviderSummary: "600000.SH 这段摘要不应绕过授权读取",
				},
			},
			Version: newsdomain.NewsItemVersion{ID: "version-1", NewsID: "news-1", PublishedAt: &published, Title: title},
		},
		{
			SourceRef: "feed-source-2",
			Observation: newsdomain.Observation{
				ID: "observation-2", SourceID: "feed-source-2", ProviderCode: "provider-1",
				Candidate: newsdomain.Candidate{ProviderSummary: "600000.SH 已撤销来源的摘要"},
			},
			Version: newsdomain.NewsItemVersion{ID: "version-2", NewsID: "news-2", PublishedAt: &published, Title: "普通标题"},
		},
	}}
	metadataRecord := newscontract.ResearchEvidenceRecord{
		NewsID: "news-1", VersionID: "version-1", SourceRef: "feed-source-1",
		Title: &title, PublishedAt: &published, RelationRefs: relationRefs,
		SystemAsOf: systemAsOf, ContentLevel: newscontract.EvidenceContentMetadata,
	}
	reader := &researchflowEvidenceReaderFake{
		denied: map[string]map[newscontract.EvidenceContentLevel]bool{
			"news-1": {newscontract.EvidenceContentSummary: true},
			"news-2": {
				newscontract.EvidenceContentSummary:  true,
				newscontract.EvidenceContentMetadata: true,
			},
		},
		records: map[string]newscontract.ResearchEvidenceRecord{"news-1": metadataRecord},
	}
	capabilities := &ResearchflowCapabilities{
		repository: newRepositoryForTest(repository), evidenceReader: reader,
		feedSources: []newsconfig.FeedSource{{SourceID: "feed-source-1"}, {SourceID: "feed-source-2"}},
	}
	from := published.Add(-24 * time.Hour)
	to := systemAsOf
	candidates, diagnostics, err := capabilities.ListFeedCandidates(context.Background(), from, to, systemAsOf)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].NewsID != "news-1" ||
		candidates[0].Title != title || candidates[0].Summary != "" ||
		len(candidates[0].SubjectRefs) != 1 || candidates[0].SubjectRefs[0] != relationRefs[0] {
		t.Fatalf("Feed candidates must contain only authorized metadata: %+v", candidates)
	}
	// 两条候选都先申请摘要；第二条在摘要和元数据两级均被拒绝，因此共四次读取。
	if len(reader.requests) != 4 ||
		reader.requests[0].NewsID != "news-1" ||
		reader.requests[1].NewsID != "news-1" ||
		reader.requests[2].NewsID != "news-2" ||
		reader.requests[3].NewsID != "news-2" ||
		reader.requests[0].RequestedContentLevel != newscontract.EvidenceContentSummary ||
		reader.requests[1].RequestedContentLevel != newscontract.EvidenceContentMetadata ||
		reader.requests[2].RequestedContentLevel != newscontract.EvidenceContentSummary ||
		reader.requests[3].RequestedContentLevel != newscontract.EvidenceContentMetadata {
		t.Fatalf("unexpected authorized read sequence: %+v", reader.requests)
	}
	if len(diagnostics) != 1 || diagnostics[0] != "news_feed_candidate_not_authorized" {
		t.Fatalf("unauthorized Feed candidate should be diagnosed and skipped: %v", diagnostics)
	}
}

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
	if capabilities.EvidenceReader() == nil {
		t.Fatal("News Researchflow capabilities must expose the already assembled authorized Evidence reader")
	}
	var unavailable *ResearchflowCapabilities
	if unavailable.EvidenceReader() != nil {
		t.Fatal("nil News capabilities must not expose an Evidence reader")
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
		len(declaration.ResourceInventories[1].Values) != 2 {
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
		if key == newsconfig.SearXNGEnabledEnv {
			return "true", true
		}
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
		switch key {
		case newsconfig.BraveEnabledEnv:
			return "true", true
		case newsconfig.BraveAPIKeyEnv:
			return "test-brave-key", true
		default:
			return "", false
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	client, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	capabilities, err := NewResearchflowCapabilities(
		context.Background(), cfg, client, newRepositoryForTest(&newsstorage.MySQLRepository{}),
		func() string { return "news-test-id" },
	)
	if err != nil {
		t.Fatalf("enabled Search Provider policy must not require Feed configuration: %v", err)
	}
	if len(capabilities.feedSources) != 0 || capabilities.feedAdapter != nil {
		t.Fatalf("Feed unexpectedly configured: %+v", capabilities)
	}
	if len(capabilities.providerPolicies) != 1 ||
		capabilities.providerPolicies[0].ProviderCode != "brave_news" {
		t.Fatalf("Search Provider policy was not retained: %+v", capabilities.providerPolicies)
	}
}
