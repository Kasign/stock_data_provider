package bootstrap

import (
	"context"
	"errors"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"

	newsdomain "example.com/stock-analysis-flow/internal/news/domain"

	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsresearchflow "example.com/stock-analysis-flow/internal/news/researchflow"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// ResearchflowCapabilities is the complete News-owned Researchflow integration.
// Concrete News adapters and provider/source configuration never escape this package.
type SecurityNameResolver interface {
	ResolveSecurityName(context.Context, string) (string, error)
}

type ResearchflowCapabilities struct {
	declaration          stageport.ModuleCapabilities
	feedSources          []newsconfig.FeedSource
	providerPolicies     []newsconfig.ProviderOutputPolicyRegistration
	searchProviderCodes  []string
	feedAdapter          *newsstage.FeedCollectionAdapter
	feedResourceRefs     []string
	searchIngestor       *SearchCandidateIngestor
	searchCandidates     *newsapp.SearchCandidates
	securityNameResolver SecurityNameResolver
	repository           *Repository
}

// NewResearchflowCapabilities assembles News Search and optional Feed execution
// capabilities from shared infrastructure borrowed from the Server composition root.
func NewResearchflowCapabilities(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository *Repository,
	ingestID func() string,
	securityNameResolvers ...SecurityNameResolver,
) (*ResearchflowCapabilities, error) {
	if ctx == nil || repository == nil || repository.ports == nil || ingestID == nil || len(securityNameResolvers) > 1 {
		return nil, errors.New("News Researchflow Bootstrap requires context, News Repository and ingest ID generator")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	providers, err := newSearchProviderSet(cfg, client)
	if err != nil {
		return nil, fmt.Errorf("assemble News Search providers: %w", err)
	}
	var securityNameResolver SecurityNameResolver
	if len(securityNameResolvers) == 1 {
		securityNameResolver = securityNameResolvers[0]
	}
	return NewResearchflowCapabilitiesWithProviderSet(ctx, cfg, client, repository, ingestID, providers, securityNameResolver)
}

// NewResearchflowCapabilitiesWithProviderSet composes the same production News
// capabilities with an explicitly supplied Provider inventory. Server normally
// uses NewResearchflowCapabilities; this entry point also supports deterministic
// in-process Provider implementations for integration acceptance.
func NewResearchflowCapabilitiesWithProviderSet(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository *Repository,
	ingestID func() string,
	providers newsapp.ProviderSet,
	securityNameResolver SecurityNameResolver,
) (*ResearchflowCapabilities, error) {
	if ctx == nil || repository == nil || repository.ports == nil || ingestID == nil || providers == nil {
		return nil, errors.New("News Researchflow Bootstrap requires context, Repository, ingest ID and ProviderSet")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	providerCodes, err := searchProviderCodes(providers)
	if err != nil {
		return nil, fmt.Errorf("declare News Search provider inventory: %w", err)
	}
	searchExecutor, err := newsresearchflow.NewSearchStageExecutor(providers)
	if err != nil {
		return nil, fmt.Errorf("assemble News Search executor: %w", err)
	}

	prepareExecutor, err := newsresearchflow.NewPrepareEvidenceStageExecutor()
	if err != nil {
		return nil, fmt.Errorf("assemble News Prepare Evidence executor: %w", err)
	}
	stages := []stageport.StageCapability{
		{
			Registration:       stageport.Registration{StageCode: NewsSearchStageCode, Executor: searchExecutor},
			ResourcePolicyRefs: []string{stageport.NewsSearchConfiguredProvidersRef},
		},
		{
			Registration: stageport.Registration{StageCode: newsstage.PrepareEvidenceStageCode, Executor: prepareExecutor},
		},
	}
	inventories := []stageport.ResourceInventory{{
		PolicyRef: stageport.NewsSearchConfiguredProvidersRef,
		Kind:      stageport.ResourceInventoryProviderCodes,
		Values:    append([]string(nil), providerCodes...),
	}}

	feed, err := newFeedStage(ctx, cfg, client, repository, ingestID)
	if err != nil {
		return nil, fmt.Errorf("assemble News Feed stage: %w", err)
	}
	if feed != nil {
		feedExecutor, executorErr := newsresearchflow.NewFeedStageExecutor(feed.Adapter)
		if executorErr != nil {
			return nil, fmt.Errorf("assemble News Feed executor: %w", executorErr)
		}
		stages = append(stages, stageport.StageCapability{
			Registration:       stageport.Registration{StageCode: NewsFeedStageCode, Executor: feedExecutor},
			ResourcePolicyRefs: []string{stageport.NewsFeedConfiguredSourcesRef},
		})
		inventories = append(inventories, stageport.ResourceInventory{
			PolicyRef: stageport.NewsFeedConfiguredSourcesRef,
			Kind:      stageport.ResourceInventorySourceEndpointRefs,
			Values:    append([]string(nil), feed.ResourceRefs...),
		})
	}

	registryVersion := NewsSearchStageOutputRegistryVersion
	if feed != nil {
		registryVersion = NewsFeedStageOutputRegistryVersion
	}
	declaration := stageport.ModuleCapabilities{
		ModuleCode: "news",
		Stages:     stages,
		OutputRegistries: []stageport.OutputRegistryDescriptor{
			newsStageOutputDescriptor(registryVersion, feed != nil),
		},
		ResourceInventories: inventories,
	}
	if err := declaration.Validate(); err != nil {
		return nil, fmt.Errorf("validate News Researchflow capabilities: %w", err)
	}

	result := &ResearchflowCapabilities{
		declaration:          declaration,
		providerPolicies:     cfg.ProviderOutputPolicies(),
		searchProviderCodes:  append([]string(nil), providerCodes...),
		searchCandidates:     newsapp.NewSearchCandidates(providers),
		securityNameResolver: securityNameResolver,
		repository:           repository,
	}
	result.searchIngestor, err = newSearchCandidateIngestor(cfg, providerCodes, repository, ingestID)
	if err != nil {
		return nil, fmt.Errorf("assemble News Search candidate ingestor: %w", err)
	}
	if feed != nil {
		result.feedSources = append([]newsconfig.FeedSource(nil), feed.SourcePolicies...)
		result.feedAdapter = feed.Adapter
		result.feedResourceRefs = append([]string(nil), feed.ResourceRefs...)
	}
	return result, nil
}

// Declaration returns a defensive copy of the public capability declaration.
func (c *ResearchflowCapabilities) Declaration() stageport.ModuleCapabilities {
	if c == nil {
		return stageport.ModuleCapabilities{}
	}
	declaration := c.declaration
	declaration.Stages = append([]stageport.StageCapability(nil), c.declaration.Stages...)
	for i := range declaration.Stages {
		declaration.Stages[i].ResourcePolicyRefs = append([]string(nil), c.declaration.Stages[i].ResourcePolicyRefs...)
		if identity := c.declaration.Stages[i].ServiceIdentity; identity != nil {
			copyIdentity := *identity
			copyIdentity.RequiredScopes = append([]string(nil), identity.RequiredScopes...)
			declaration.Stages[i].ServiceIdentity = &copyIdentity
		}
	}
	declaration.OutputRegistries = append([]stageport.OutputRegistryDescriptor(nil), c.declaration.OutputRegistries...)
	for i := range declaration.OutputRegistries {
		declaration.OutputRegistries[i].Entries = append([]stageport.OutputEntry(nil), declaration.OutputRegistries[i].Entries...)
	}
	declaration.ResourceInventories = append([]stageport.ResourceInventory(nil), c.declaration.ResourceInventories...)
	for i := range declaration.ResourceInventories {
		declaration.ResourceInventories[i].Values = append([]string(nil), declaration.ResourceInventories[i].Values...)
	}
	return declaration
}

// PublishPolicies persists trusted Provider output policies and Feed source policies.
// Provider policies are independent of Feed configuration; Server invokes this only after preflight.
func (c *ResearchflowCapabilities) PublishPolicies(ctx context.Context, repository *Repository) error {
	if c == nil {
		return errors.New("News Researchflow capabilities are unavailable")
	}
	if repository == nil || repository.ports == nil {
		return errors.New("News Feed policy publication requires the News Repository")
	}
	if err := publishFeedPolicies(ctx, c.feedSources, c.providerPolicies, repository.ports); err != nil {
		return err
	}
	return nil
}

// IngestSearchCandidates persists active-search results as News observations.
// Provider identity remains separate from the article publisher metadata.
func (c *ResearchflowCapabilities) IngestSearchCandidates(
	ctx context.Context,
	runKey string,
	targetSymbol, targetName string,
	candidates []newsdomain.Candidate,
) SearchCandidateIngestResult {
	if c == nil || c.searchIngestor == nil {
		return SearchCandidateIngestResult{Status: "skipped", FailureCode: "search_ingest_not_configured"}
	}
	return c.searchIngestor.Ingest(ctx, runKey, targetSymbol, targetName, candidates)
}
