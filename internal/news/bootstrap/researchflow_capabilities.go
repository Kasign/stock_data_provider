package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsresearchflow "example.com/stock-analysis-flow/internal/news/researchflow"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

var errResearchFeedEvidenceLimitExceeded = errors.New("news.feed.evidence_limit_exceeded")

// ResearchflowCapabilities is the complete News-owned Researchflow integration.
// Concrete News adapters and provider/source configuration never escape this package.
type ResearchflowCapabilities struct {
	declaration         stageport.ModuleCapabilities
	feedSources         []newsconfig.FeedSource
	providerPolicies    []newsconfig.ProviderOutputPolicyRegistration
	searchProviderCodes []string
	feedAdapter         *newsstage.FeedCollectionAdapter
	feedResourceRefs    []string
	searchIngestor      *searchCandidateIngestor
	searchCandidates    *newsapp.SearchCandidates
	evidenceReader      newscontract.EvidenceReader
	repository          *Repository
}

// NewResearchflowCapabilities assembles News Search and optional Feed execution
// capabilities from shared infrastructure borrowed from the Server composition root.
func NewResearchflowCapabilities(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository *Repository,
	ingestID func() string,
) (*ResearchflowCapabilities, error) {
	if ctx == nil || repository == nil || repository.ports == nil || ingestID == nil {
		return nil, errors.New("News Researchflow Bootstrap requires context, News Repository and ingest ID generator")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	providers, err := newSearchProviderSet(cfg, client)
	if err != nil {
		return nil, fmt.Errorf("assemble News Search providers: %w", err)
	}
	return NewResearchflowCapabilitiesWithProviderSet(ctx, cfg, client, repository, ingestID, providers)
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

	evidenceReader, err := NewResearchEvidenceReader(repository)
	if err != nil {
		return nil, fmt.Errorf("assemble authorized News Evidence reader for Researchflow Feed candidates: %w", err)
	}
	result := &ResearchflowCapabilities{
		declaration:         declaration,
		providerPolicies:    cfg.ProviderOutputPolicies(),
		searchProviderCodes: append([]string(nil), providerCodes...),
		searchCandidates:    newsapp.NewSearchCandidates(providers),
		evidenceReader:      evidenceReader,
		repository:          repository,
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

// EvidenceReader 返回 News 已装配的授权 Evidence 读取能力，供 Server 的 Run 关联读取复用。
//
// Reader 仍由 News 创建和维护；调用方只能通过公开 Contract 读取，不会获得 Repository 或授权器。
func (c *ResearchflowCapabilities) EvidenceReader() newscontract.EvidenceReader {
	if c == nil {
		return nil
	}
	return c.evidenceReader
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

// SearchForResearch 获取目标证券研究所需的 Search 候选。
// 查询范围由调用方构造并显式传入，News 只执行 Provider 搜索，不判断证券关联。
func (c *ResearchflowCapabilities) SearchForResearch(
	ctx context.Context,
	query string,
	queryDimension string,
	limit int,
) newscontract.SearchCandidateResult {
	if c == nil || c.searchCandidates == nil {
		return newscontract.SearchCandidateResult{Status: string(newsdomain.SearchSkipped), FailureCode: "provider_set_not_configured"}
	}
	result := c.searchCandidates.Execute(ctx, newsdomain.SearchRequest{
		Query: query, QueryDimension: queryDimension, Limit: limit,
	})
	out := newscontract.SearchCandidateResult{
		Status: string(result.Status), FailureCode: result.FailureCode,
		Candidates: make([]newscontract.SearchCandidate, 0, len(result.Candidates)),
		Outcomes:   make([]newscontract.SearchProviderOutcome, 0, len(result.Outcomes)),
	}
	for _, candidate := range result.Candidates {
		out.Candidates = append(out.Candidates, searchCandidateToContract(candidate))
	}
	for _, outcome := range result.Outcomes {
		out.Outcomes = append(out.Outcomes, newscontract.SearchProviderOutcome{
			ProviderCode: outcome.ProviderCode, QueryDimension: outcome.QueryDimension,
			Status: string(outcome.Status), CandidateCount: outcome.CandidateCount,
			ErrorCode: outcome.ErrorCode, Retryable: outcome.Retryable,
			DurationNS: outcome.Duration.Nanoseconds(), ObservedAt: outcome.ObservedAt.UTC(),
		})
	}
	return out
}

// ListFeedCandidates 读取已正式入库且处于发布时间窗口内的 Feed 新闻。
// 这里只返回候选事实和既有 NewsID，是否关联目标证券由 Research 判断。
func (c *ResearchflowCapabilities) ListFeedCandidates(
	ctx context.Context,
	from, to, systemAsOf time.Time,
) ([]newscontract.FeedCandidate, []string, error) {
	if c == nil || c.repository == nil || c.repository.ports == nil || len(c.feedSources) == 0 {
		return []newscontract.FeedCandidate{}, []string{}, nil
	}
	if c.evidenceReader == nil {
		return nil, nil, newscontract.ErrEvidenceAuthorizationUnavailable
	}
	if ctx == nil || from.IsZero() || to.IsZero() || systemAsOf.IsZero() || from.After(to) || to.After(systemAsOf) {
		return nil, nil, newsapp.ErrInvalidEvidenceQuery
	}
	sourceRefs := make([]string, 0, len(c.feedSources))
	seenSources := make(map[string]struct{}, len(c.feedSources))
	for _, source := range c.feedSources {
		if source.SourceID == "" {
			continue
		}
		if _, exists := seenSources[source.SourceID]; exists {
			continue
		}
		seenSources[source.SourceID] = struct{}{}
		sourceRefs = append(sourceRefs, source.SourceID)
	}
	if len(sourceRefs) == 0 {
		return []newscontract.FeedCandidate{}, []string{}, nil
	}
	if len(sourceRefs) > 50 {
		sourceRefs = sourceRefs[:50]
	}
	request := newsapp.ListEvidenceRequest{
		CallerRef: "service:researchflow", PurposeCode: newsapp.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: newsapp.EvidenceContentMetadata, SystemAsOf: systemAsOf.UTC(),
		Filters:  &newsapp.EvidenceQueryFilters{SourceRefs: sourceRefs, PublishedAtFrom: &from, PublishedAtTo: &to},
		PageSize: 100,
	}
	diagnostics := []string{}
	if diagnosticReader, ok := c.repository.ports.(interface {
		CountAmbiguousEvidenceVersionsAt(context.Context, newsapp.ListEvidenceRequest) (int, error)
	}); ok {
		count, err := diagnosticReader.CountAmbiguousEvidenceVersionsAt(ctx, request)
		if err != nil {
			diagnostics = append(diagnostics, "news_feed_version_ambiguity_check_failed")
		} else if count > 0 {
			diagnostics = append(diagnostics, "news_evidence_version_ambiguous")
		}
	}
	records, err := c.repository.ports.ListEvidenceVersionsAt(ctx, request)
	if err != nil {
		return nil, diagnostics, err
	}
	if len(records) > newsapp.MaximumEvidenceSnapshotSize {
		return nil, append(diagnostics, "news_feed_evidence_limit_exceeded"), errResearchFeedEvidenceLimitExceeded
	}
	candidates := make([]newscontract.FeedCandidate, 0, len(records))
	authorizationDenied := false
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, diagnostics, err
		}
		if record.Version.NewsID == "" || record.Version.ID == "" ||
			(record.Version.PublishedAt == nil && record.Version.PublishedDate == "") ||
			(record.Version.PublishedAt != nil && record.Version.PublishedDate != "") {
			continue
		}

		// Feed 候选也必须经过 News 的正式读取授权。
		// 先申请摘要级别，让 Research 可以使用允许披露的标题/摘要做关联判断；
		// 如果来源只允许元数据，则降级为元数据读取，不直接从 Repository 偷读摘要。
		readRequest := newscontract.GetEvidenceRequest{
			CallerRef: "service:researchflow", PurposeCode: newscontract.EvidencePurposeResearchAnalysis,
			RequestedContentLevel: newscontract.EvidenceContentSummary, SystemAsOf: systemAsOf.UTC(),
			PublishedAtTo: cloneNewsTime(&to), NewsID: record.Version.NewsID, VersionID: record.Version.ID,
		}
		authorized, readErr := c.evidenceReader.Execute(ctx, readRequest)
		if errors.Is(readErr, newscontract.ErrEvidenceAuthorizationDenied) {
			readRequest.RequestedContentLevel = newscontract.EvidenceContentMetadata
			authorized, readErr = c.evidenceReader.Execute(ctx, readRequest)
		}
		if errors.Is(readErr, newscontract.ErrEvidenceAuthorizationDenied) {
			if !authorizationDenied {
				diagnostics = append(diagnostics, "news_feed_candidate_not_authorized")
				authorizationDenied = true
			}
			continue
		}
		if errors.Is(readErr, newscontract.ErrEvidencePITNotFound) {
			diagnostics = append(diagnostics, "news_feed_candidate_pit_unavailable")
			continue
		}
		if readErr != nil {
			return nil, diagnostics, readErr
		}
		if authorized.NewsID != record.Version.NewsID || authorized.VersionID != record.Version.ID ||
			authorized.SourceRef == "" || authorized.SourceRef != record.SourceRef ||
			!authorized.SystemAsOf.Equal(systemAsOf.UTC()) ||
			!newsPublicationAtOrBefore(authorized.PublishedAt, authorized.PublishedDate, systemAsOf) ||
			!newsPublicationAtOrBefore(authorized.PublishedAt, authorized.PublishedDate, to) {
			return nil, diagnostics, newsapp.ErrInvalidEvidenceQuery
		}

		title, summary := "", ""
		if authorized.Title != nil {
			title = *authorized.Title
		}
		if authorized.ContentExcerpt != nil {
			summary = *authorized.ContentExcerpt
		}
		candidates = append(candidates, newscontract.FeedCandidate{
			NewsID: authorized.NewsID, SourceRef: authorized.SourceRef,
			PublishedAt: cloneNewsTime(authorized.PublishedAt), PublishedDate: authorized.PublishedDate,
			SubjectRefs: append([]string(nil), authorized.RelationRefs...),
			Title:       title, Summary: summary,
		})
	}
	return candidates, diagnostics, nil
}

// IngestResearchSearchCandidates 只接收 Research 已准入的候选并执行正式入库。
func (c *ResearchflowCapabilities) IngestResearchSearchCandidates(
	ctx context.Context,
	runKey string,
	candidates []newscontract.SearchCandidate,
) newscontract.SearchCandidateIngestResult {
	domainCandidates := make([]newsdomain.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		domainCandidates = append(domainCandidates, searchCandidateFromContract(candidate))
	}
	result := c.ingestSearchCandidates(ctx, runKey, domainCandidates)
	out := newscontract.SearchCandidateIngestResult{
		Status: result.Status, NewsIDs: append([]string(nil), result.NewsIDs...),
		Ingested: result.Ingested, Failed: result.Failed, FailureCode: result.FailureCode,
		FailureReasons:   cloneSearchFailureReasons(result.FailureReasons),
		IngestIdentities: make([]newscontract.SearchCandidateIngestIdentity, 0, len(result.Ingest)),
		ProviderRuns:     make([]newscontract.SearchProviderIngestOutcome, 0, len(result.ProviderRuns)),
	}
	for _, identity := range result.Ingest {
		out.IngestIdentities = append(out.IngestIdentities, newscontract.SearchCandidateIngestIdentity{
			NewsID: identity.Observation.NewsID, ObservationID: identity.Observation.ID,
			VersionID: identity.Version.ID, VersionNo: identity.Version.VersionNo,
		})
	}
	for _, value := range result.ProviderRuns {
		out.ProviderRuns = append(out.ProviderRuns, newscontract.SearchProviderIngestOutcome{
			ProviderCode: value.ProviderCode, Status: value.Status, Ingested: value.Ingested,
			Failed: value.Failed, FailureCode: value.FailureCode,
			FailureReasons: cloneSearchFailureReasons(value.FailureReasons),
		})
	}
	return out
}

func searchCandidateToContract(value newsdomain.Candidate) newscontract.SearchCandidate {
	return newscontract.SearchCandidate{
		ProviderCode: value.ProviderCode, ProviderItemID: value.ProviderItemID, SourceItemID: value.SourceItemID,
		PublisherName: value.PublisherName, Author: value.Author, PublisherDomain: value.PublisherDomain,
		Title: value.Title, ProviderSummary: value.ProviderSummary, SubjectRefs: append([]string(nil), value.SubjectRefs...),
		RawURL: value.RawURL, CanonicalURL: value.CanonicalURL, PublishedAtRaw: value.PublishedAtRaw,
		PublishedAt: cloneNewsTime(value.PublishedAt), PublishedDate: value.PublishedDate, FetchedAt: cloneNewsTime(value.FetchedAt),
		NormalizedAt: cloneNewsTime(value.NormalizedAt), ObservedAt: value.ObservedAt,
		QueryDimension: value.QueryDimension, MissingFields: append([]string(nil), value.MissingFields...),
	}
}

func searchCandidateFromContract(value newscontract.SearchCandidate) newsdomain.Candidate {
	return newsdomain.Candidate{
		ProviderCode: value.ProviderCode, ProviderItemID: value.ProviderItemID, SourceItemID: value.SourceItemID,
		PublisherName: value.PublisherName, Author: value.Author, PublisherDomain: value.PublisherDomain,
		Title: value.Title, ProviderSummary: value.ProviderSummary, SubjectRefs: append([]string(nil), value.SubjectRefs...),
		RawURL: value.RawURL, CanonicalURL: value.CanonicalURL, PublishedAtRaw: value.PublishedAtRaw,
		PublishedAt: cloneNewsTime(value.PublishedAt), PublishedDate: value.PublishedDate, FetchedAt: cloneNewsTime(value.FetchedAt),
		NormalizedAt: cloneNewsTime(value.NormalizedAt), ObservedAt: value.ObservedAt,
		QueryDimension: value.QueryDimension, MissingFields: append([]string(nil), value.MissingFields...),
	}
}

func newsPublicationAtOrBefore(publishedAt *time.Time, publishedDate string, cutoff time.Time) bool {
	if publishedAt != nil {
		return publishedDate == "" && !publishedAt.IsZero() && !publishedAt.After(cutoff)
	}
	if publishedDate == "" {
		return false
	}
	parsed, err := time.Parse("2006-01-02", publishedDate)
	if err != nil || parsed.Format("2006-01-02") != publishedDate {
		return false
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return publishedDate < cutoff.In(location).Format("2006-01-02")
}

func cloneNewsTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

func cloneSearchFailureReasons(values map[string]int) map[string]int {
	if values == nil {
		return map[string]int{}
	}
	out := make(map[string]int, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// IngestSearchCandidates persists active-search results as News observations.
// Provider identity remains separate from the article publisher metadata.
func (c *ResearchflowCapabilities) ingestSearchCandidates(
	ctx context.Context,
	runKey string,
	candidates []newsdomain.Candidate,
) searchCandidateIngestResult {
	if c == nil || c.searchIngestor == nil {
		return searchCandidateIngestResult{Status: "skipped", FailureCode: "search_ingest_not_configured"}
	}
	return c.searchIngestor.ingest(ctx, runKey, candidates)
}
