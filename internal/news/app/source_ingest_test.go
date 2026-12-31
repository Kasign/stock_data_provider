package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

func newSourcePersistenceMemoryRepository(registration SourceEndpointRegistration) *memoryIdentityRepository {
	return &memoryIdentityRepository{
		sourcePolicy:   registration.SourcePolicy,
		endpointPolicy: registration.EndpointPolicy,
	}
}

func sourcePersistenceRegistration() SourceEndpointRegistration {
	return SourceEndpointRegistration{
		SourceID: "source-feed", EndpointID: "endpoint-feed", Enabled: true,
		AccessMethod: domain.AccessRSS, URL: "https://feed.example/rss",
		SourcePolicy: domain.SourcePolicy{
			Status:               domain.AuthorizationApproved,
			AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
			AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:  []domain.ContentKind{domain.ContentSnippet, domain.ContentMetadata, domain.ContentAbstract},
			AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentMetadata, domain.StoragePersistentExcerpt},
			MaxRetention:         24 * time.Hour, EvidenceRef: "source-evidence",
		},
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feed.example"}},
	}
}

func sealedCollectedSourceResult() CollectSourceResult {
	return sealedCollectedSourceResultFor(sourcePersistenceRegistration())
}

func sealedCollectedSourceResultFor(registration SourceEndpointRegistration) CollectSourceResult {
	result := CollectSourceResult{
		CollectionPurpose: domain.PurposeInternalPersonalResearch,
		SourceID:          registration.SourceID,
		EndpointID:        registration.EndpointID,
		SourcePolicyHash:  testPolicyHash(registration.SourcePolicy),
		PolicyEvaluatedAt: time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC),
	}
	if registration.EndpointPolicy != nil {
		result.EndpointPolicyHash = testPolicyHash(*registration.EndpointPolicy)
	}
	_ = sealCollectSourceResult(&result)
	return result
}

func TestIngestCollectedSourceRechecksVersionAndMetadataPersistencePolicy(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "observation-feed-1" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return now }
	result := sealedCollectedSourceResult()
	result.Entries = []CollectedSourceEntry{{
		Candidate: domain.Candidate{SourceItemID: "item-1", Title: "title", ProviderSummary: "must-not-persist"},
		Content: domain.ContentLayers{
			ProviderSummary:     "must-not-persist",
			SourceSummary:       "source summary",
			SourceSummaryOrigin: domain.ContentOriginFeedSummary,
		},
	}}
	if err := sealCollectSourceResult(&result); err != nil {
		t.Fatal(err)
	}
	observations, err := usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-1",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 1 || len(repository.observations) != 1 {
		t.Fatalf("observations=%+v repository=%+v", observations, repository)
	}
	if repository.observations[0].RetentionUntil.IsZero() || repository.observations[0].RetentionUntil.Sub(repository.observations[0].ObservedAt) != time.Hour {
		t.Fatalf("actual requested retention was not persisted: %+v", repository.observations[0])
	}
	if repository.observations[0].Candidate.ProviderSummary != "" {
		t.Fatalf("provider summary leaked into persistent metadata: %+v", repository.observations[0].Candidate)
	}
	if repository.observations[0].SourcePolicyHash != testPolicyHash(sourcePersistenceRegistration().SourcePolicy) {
		t.Fatalf("policy trace mismatch: %+v", repository.observations[0])
	}
	if len(repository.newsItems) != 1 || repository.newsItems[0].Content.SourceSummary != "source summary" {
		t.Fatalf("authorized source summary was not stored: %+v", repository.newsItems)
	}
}

func TestIngestCollectedSourceWithVersionsReturnsPersistedVersion(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	usecase, err := NewIngestCollectedSource(repository, func() string { return "g4-persisted" },
		providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 3, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return now }
	result := sealedCollectedSourceResult()
	result.Entries = []CollectedSourceEntry{{
		Candidate: domain.Candidate{SourceItemID: "item-1", Title: "title"},
	}}
	if err := sealCollectSourceResult(&result); err != nil {
		t.Fatal(err)
	}
	ingested, err := usecase.ExecuteWithVersions(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-g4",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ingested) != 1 || len(repository.versions) != 1 {
		t.Fatalf("ingested=%d versions=%d", len(ingested), len(repository.versions))
	}
	got := ingested[0]
	if got.Observation.ID != "g4-persisted" || got.Version.ID != "g4-persisted-version" ||
		got.Version.NewsID != got.Observation.NewsID ||
		got.Version.ObservationID != got.Observation.ID ||
		!got.Version.ObservedAt.Equal(got.Observation.ObservedAt) {
		t.Fatalf("persisted binding=%+v", got)
	}
}

func TestIngestCollectedSourceRejectsPurposeRelabeling(t *testing.T) {
	registration := sourcePersistenceRegistration()
	registration.SourcePolicy.AllowedPurposes = []domain.Purpose{
		domain.PurposeInternalPersonalResearch,
		domain.PurposePublicDisplay,
	}
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}

	result := sealedCollectedSourceResult()
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-purpose-relabel",
		Purpose: domain.PurposePublicDisplay, Retention: time.Hour,
	})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("purpose relabeling error=%v, want ErrInvalidRequest", err)
	}
	if len(repository.observations) != 0 || len(repository.items) != 0 {
		t.Fatalf("purpose relabeling persisted data: %+v", repository)
	}
}

func TestIngestCollectedSourceFailsClosedWhenCurrentPolicyChanged(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	// 采集结果仍带采集时哈希，但事务锁定的当前策略已经覆盖。
	repository.sourcePolicy.EvidenceRef = "source-evidence-changed"
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	result := sealedCollectedSourceResult()
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-2",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, ErrSourcePersistencePolicyUnavailable) || len(repository.observations) != 0 {
		t.Fatalf("err=%v repository=%+v", err, repository)
	}
}

func TestIngestCollectedSourceFailsClosedWhenDatabasePolicyChanged(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	// SourceCatalog 仍返回采集时策略，但权威持久化策略已经覆盖。
	repository.sourcePolicy.MaxRetention = 2 * time.Hour
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist-stale-policy" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	result := sealedCollectedSourceResult()
	result.Entries = []CollectedSourceEntry{{Candidate: domain.Candidate{SourceItemID: "item-db-policy-change"}}}
	if err := sealCollectSourceResult(&result); err != nil {
		t.Fatal(err)
	}
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-db-policy-change",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, ErrSourcePersistencePolicyUnavailable) ||
		len(repository.observations) != 0 || len(repository.items) != 0 {
		t.Fatalf("err=%v repository=%+v, want stale database policy rejected before writes", err, repository)
	}
}

func TestIngestCollectedSourceRequiresSeparateMetadataPersistenceGrant(t *testing.T) {
	registration := sourcePersistenceRegistration()
	registration.SourcePolicy.AllowedStorageModes = []domain.StorageMode{domain.StorageTransient}
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC) }
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: sealedCollectedSourceResultFor(registration), IdempotencyPrefix: "collection-3",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, ErrSourcePersistencePolicyDenied) || len(repository.observations) != 0 {
		t.Fatalf("err=%v repository=%+v", err, repository)
	}
}

func TestIngestCollectedSourceRejectsTamperedEntries(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	result := sealedCollectedSourceResult()
	result.collectionSeal = [32]byte{}
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-4",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, ErrInvalidRequest) || len(repository.observations) != 0 {
		t.Fatalf("err=%v repository=%+v", err, repository)
	}
}

func TestIngestCollectedSourceRejectsTamperedPolicyHash(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	result := sealedCollectedSourceResult()
	result.SourcePolicyHash = "b8d88b4acf5c141a7f369bce14bca6757466698f4acfe161a8860abe7e50f9d8"
	_, err = usecase.Execute(context.Background(), IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-tampered",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, ErrInvalidRequest) || len(repository.observations) != 0 {
		t.Fatalf("err=%v repository=%+v", err, repository)
	}
}

func TestIngestCollectedSourceStopsAfterCatalogContextCancellation(t *testing.T) {
	registration := sourcePersistenceRegistration()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := newSourcePersistenceMemoryRepository(registration)
	ingest := newCandidateIngest(repository, func() string { return "must-not-persist-after-cancel" })
	catalog := providerIngestCatalogStub{registration: sourcePersistenceRegistration(), afterLookup: cancel}
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, catalog)
	if err != nil {
		t.Fatal(err)
	}
	_, err = usecase.Execute(ctx, IngestCollectedSourceRequest{
		Collection: sealedCollectedSourceResult(), IdempotencyPrefix: "cancelled",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error=%v, want context.Canceled", err)
	}
	if len(repository.observations) != 0 || len(repository.items) != 0 {
		t.Fatalf("cancelled ingest persisted data: %+v", repository)
	}
}

type failNthIdentityTransactionRepository struct {
	inner  IdentityRepository
	calls  int
	failAt int
}

func (r *failNthIdentityTransactionRepository) WithinIdentityTransaction(ctx context.Context, fn func(IdentityTransaction) error) error {
	r.calls++
	if r.calls == r.failAt {
		return errors.New("injected identity transaction failure")
	}
	return r.inner.WithinIdentityTransaction(ctx, fn)
}

func TestIngestCollectedSourcePartialCommitCanBeSafelyRetried(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	failingRepository := &failNthIdentityTransactionRepository{
		inner:  repository,
		failAt: 2,
	}
	ingest := newCandidateIngest(failingRepository, func() string { return "observation-batch" })
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return now }
	result := sealedCollectedSourceResult()
	result.Entries = []CollectedSourceEntry{
		{Candidate: domain.Candidate{SourceItemID: "item-1", Title: "first"}},
		{Candidate: domain.Candidate{SourceItemID: "item-2", Title: "second"}},
	}
	if err := sealCollectSourceResult(&result); err != nil {
		t.Fatal(err)
	}
	request := IngestCollectedSourceRequest{
		Collection: result, IdempotencyPrefix: "collection-partial",
		Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
	}
	observations, err := usecase.Execute(context.Background(), request)
	if !errors.Is(err, ErrIdentityTransaction) {
		t.Fatalf("expected second item transaction failure, got %v", err)
	}
	if observations != nil || len(repository.observations) != 1 {
		t.Fatalf("expected one committed item and no success page, returned=%+v persisted=%+v", observations, repository.observations)
	}

	// 每条 Observation 独立事务；重试必须复用相同幂等前缀，已提交条目会重放既有记录。
	retryIngest := newCandidateIngest(repository, func() string { return "observation-batch-retry" })
	retryUsecase, err := NewIngestCollectedSource(retryIngest.repository, retryIngest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	retryUsecase.now = func() time.Time { return now }
	retried, err := retryUsecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(retried) != 2 || len(repository.observations) != 2 {
		t.Fatalf("retry did not converge the batch: returned=%+v persisted=%+v", retried, repository.observations)
	}
	if retried[0].ID != repository.observations[0].ID {
		t.Fatalf("retry did not reuse the first committed observation: returned=%+v persisted=%+v", retried, repository.observations)
	}
}

func TestIngestCollectedSourceContentChangeCreatesNewObservationAndVersion(t *testing.T) {
	registration := sourcePersistenceRegistration()
	repository := newSourcePersistenceMemoryRepository(registration)
	nextID := 0
	newID := func() string {
		nextID++
		return fmt.Sprintf("feed-observation-%d", nextID)
	}
	ingest := newCandidateIngest(repository, newID)
	usecase, err := NewIngestCollectedSource(ingest.repository, ingest.newID, providerIngestCatalogStub{registration: registration})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return now }
	makeRequest := func(summary string) IngestCollectedSourceRequest {
		result := sealedCollectedSourceResult()
		result.Entries = []CollectedSourceEntry{{
			Candidate: domain.Candidate{SourceItemID: "item-1", Title: "same title"},
			Content:   domain.ContentLayers{SourceSummary: summary, SourceSummaryOrigin: domain.ContentOriginFeedSummary},
		}}
		if err := sealCollectSourceResult(&result); err != nil {
			t.Fatal(err)
		}
		return IngestCollectedSourceRequest{
			Collection: result, IdempotencyPrefix: "same-collection-prefix",
			Purpose: domain.PurposeInternalPersonalResearch, Retention: time.Hour,
		}
	}
	first, err := usecase.Execute(context.Background(), makeRequest("summary A"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := usecase.Execute(context.Background(), makeRequest("summary B"))
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || len(second) != 1 || first[0].ID == second[0].ID ||
		first[0].NewsID != second[0].NewsID || len(repository.newsItems) != 1 ||
		len(repository.observations) != 2 || len(repository.versions) != 2 {
		t.Fatalf("content update did not create a new observation/version: first=%+v second=%+v repo=%+v", first, second, repository)
	}
	if repository.newsItems[0].Content.SourceSummary != "summary B" ||
		repository.versions[1].VersionNo != 2 || repository.versions[1].Content.SourceSummary != "summary B" {
		t.Fatalf("current content/version did not advance: items=%+v versions=%+v", repository.newsItems, repository.versions)
	}
}
