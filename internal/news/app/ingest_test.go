package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

func testPolicyHash(value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return domain.HashNewsPolicyPayload(payload)
}

type memoryIdentityRepository struct {
	credentials             []domain.IdentityCredential
	observations            []domain.Observation
	items                   []string
	newsItems               []domain.NewsItem
	versions                []domain.NewsItemVersion
	failAppend              bool
	failAppendVersion       bool
	sourcePolicy            domain.SourcePolicy
	endpointPolicy          *domain.EndpointPolicy
	providerOutputPolicy    domain.ProviderOutputPolicy
	providerOutputPolicyRef string
}

type memoryIdentityTransaction struct{ repository *memoryIdentityRepository }

func (r *memoryIdentityRepository) WithinIdentityTransaction(ctx context.Context, fn func(IdentityTransaction) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	working := *r
	working.credentials = append([]domain.IdentityCredential(nil), r.credentials...)
	working.observations = append([]domain.Observation(nil), r.observations...)
	working.items = append([]string(nil), r.items...)
	working.newsItems = append([]domain.NewsItem(nil), r.newsItems...)
	working.versions = append([]domain.NewsItemVersion(nil), r.versions...)
	if err := fn(memoryIdentityTransaction{repository: &working}); err != nil {
		return err
	}
	*r = working
	return nil
}

func (tx memoryIdentityTransaction) LockCurrentIngestPolicies(
	_ context.Context, sourceID, endpointID, providerRef string,
) (LockedIngestPolicies, error) {
	r := tx.repository
	providerOnly := sourceID == "" && endpointID == "" && providerRef != ""
	if r == nil || (!providerOnly && (sourceID == "" || endpointID == "")) {
		return LockedIngestPolicies{}, ErrSourcePersistencePolicyUnavailable
	}
	if providerRef != "" && r.providerOutputPolicyRef != providerRef {
		return LockedIngestPolicies{}, ErrSourcePersistencePolicyUnavailable
	}
	result := LockedIngestPolicies{}
	if !providerOnly {
		result.SourcePolicy = r.sourcePolicy
		result.SourcePolicyHash = testPolicyHash(r.sourcePolicy)
		result.EndpointPolicy = r.endpointPolicy
		if r.endpointPolicy != nil {
			result.EndpointPolicyHash = testPolicyHash(*r.endpointPolicy)
		}
	}
	if providerRef != "" {
		policy := r.providerOutputPolicy
		result.ProviderPolicy = &policy
		result.ProviderOutputPolicyHash = testPolicyHash(policy)
	}
	return result, nil
}

func (tx memoryIdentityTransaction) FindNewsItemByCanonicalURL(_ context.Context, canonicalURL, hash string) (domain.NewsItem, bool, error) {
	for _, item := range tx.repository.newsItems {
		if item.CanonicalURLHash != hash {
			continue
		}
		if item.CanonicalURL != canonicalURL {
			return domain.NewsItem{}, false, ErrCanonicalURLHashCollision
		}
		return item, true, nil
	}
	return domain.NewsItem{}, false, nil
}

func (tx memoryIdentityTransaction) FindNewsItemByID(_ context.Context, id string) (domain.NewsItem, bool, error) {
	for _, item := range tx.repository.newsItems {
		if item.ID == id {
			return item, true, nil
		}
	}
	return domain.NewsItem{}, false, nil
}

func (tx memoryIdentityTransaction) FindIdentityCredentials(_ context.Context, sourceID string, candidates []domain.IdentityCredential) ([]domain.IdentityCredential, error) {
	var found []domain.IdentityCredential
	for _, stored := range tx.repository.credentials {
		for _, candidate := range candidates {
			if stored.SourceID == sourceID && stored.Hash == candidate.Hash {
				found = append(found, stored)
			}
		}
	}
	return found, nil
}

func (tx memoryIdentityTransaction) CreateNewsItem(_ context.Context, item domain.NewsItem) error {
	tx.repository.items = append(tx.repository.items, item.ID)
	tx.repository.newsItems = append(tx.repository.newsItems, item)
	return nil
}

func (tx memoryIdentityTransaction) UpdateNewsItem(_ context.Context, item domain.NewsItem) error {
	for i := range tx.repository.newsItems {
		if tx.repository.newsItems[i].ID == item.ID {
			tx.repository.newsItems[i] = item
			return nil
		}
	}
	return errors.New("news item not found")
}

func (tx memoryIdentityTransaction) SaveIdentityCredentials(_ context.Context, credentials []domain.IdentityCredential) error {
	tx.repository.credentials = append(tx.repository.credentials, credentials...)
	return nil
}

func (tx memoryIdentityTransaction) AppendObservation(_ context.Context, observation domain.Observation) (domain.Observation, error) {
	if tx.repository.failAppend {
		return domain.Observation{}, errors.New("append failed")
	}
	for _, existing := range tx.repository.observations {
		if existing.IdempotencyKey != observation.IdempotencyKey {
			continue
		}
		if existing.PayloadPurgedAt != nil {
			return domain.Observation{}, ErrObservationPayloadPurged
		}
		if !SameObservationPayload(existing, observation) {
			return domain.Observation{}, ErrObservationIdempotencyConflict
		}
		return existing, nil
	}
	tx.repository.observations = append(tx.repository.observations, observation)
	return observation, nil
}

func (tx memoryIdentityTransaction) LatestNewsItemVersion(_ context.Context, newsID string) (domain.NewsItemVersion, bool, error) {
	var latest domain.NewsItemVersion
	found := false
	for _, version := range tx.repository.versions {
		if version.NewsID == newsID && (!found || version.VersionNo > latest.VersionNo) {
			latest, found = version, true
		}
	}
	return latest, found, nil
}

func (tx memoryIdentityTransaction) NewsItemVersionByObservationID(_ context.Context, observationID string) (domain.NewsItemVersion, bool, error) {
	for _, version := range tx.repository.versions {
		if version.ObservationID == observationID {
			return version, true, nil
		}
	}
	return domain.NewsItemVersion{}, false, nil
}

func (tx memoryIdentityTransaction) AppendNewsItemVersion(_ context.Context, version domain.NewsItemVersion) error {
	if tx.repository.failAppendVersion {
		return errors.New("append version failed")
	}
	tx.repository.versions = append(tx.repository.versions, version)
	return nil
}

func TestIngestCandidateIdempotentReplayReturnsOnlyItsExactHistoricalVersion(t *testing.T) {
	ids := []string{"observation-1", "news-1", "version-1", "observation-2", "version-2", "observation-3", "replay-1", "replay-3"}
	nextID := 0
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string {
		value := ids[nextID]
		nextID++
		return value
	})
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return now }

	ingest := func(key, title string) (domain.Observation, domain.NewsItemVersion, error) {
		return usecase.executeWithPolicyTraceAndCheckAndContentWithVersion(
			context.Background(), "feed-source", key,
			domain.Candidate{
				SourceItemID: "article-1", RawURL: "https://news.example/article/1",
				Title: title,
			},
			domain.ContentLayers{}, identityURLPolicy(), identityTrace(), nil,
		)
	}

	firstObservation, firstVersion, err := ingest("run-1/article-1", "headline A")
	if err != nil {
		t.Fatal(err)
	}
	if firstVersion.ID == "" || firstVersion.ObservationID != firstObservation.ID {
		t.Fatalf("first version is not bound to its Observation: observation=%+v version=%+v", firstObservation, firstVersion)
	}

	// 第二次采集更新了新闻内容，产生更新版本；旧版本仍必须保留可回查。
	secondObservation, secondVersion, err := ingest("run-2/article-1", "headline B")
	if err != nil {
		t.Fatal(err)
	}
	if secondVersion.ID == "" || secondVersion.ID == firstVersion.ID ||
		secondVersion.ObservationID != secondObservation.ID {
		t.Fatalf("second version is not bound to its Observation: observation=%+v version=%+v", secondObservation, secondVersion)
	}

	// 第三次采集内容没有变化，因此不会创建第三个版本。
	thirdObservation, thirdVersion, err := ingest("run-3/article-1", "headline B")
	if err != nil {
		t.Fatal(err)
	}
	if thirdVersion.ID != "" {
		t.Fatalf("unchanged content must not claim an existing version as this Observation's version: %+v", thirdVersion)
	}

	// 重放第一次请求时，当前最新版本已经是第二版；仍应返回第一版，而不是空值或第二版。
	replayedFirst, replayedFirstVersion, err := ingest("run-1/article-1", "headline A")
	if err != nil {
		t.Fatal(err)
	}
	if replayedFirst.ID != firstObservation.ID || replayedFirstVersion.ID != firstVersion.ID ||
		replayedFirstVersion.ObservationID != replayedFirst.ID {
		t.Fatalf("idempotent replay did not return the original exact version: observation=%+v version=%+v wantVersion=%+v", replayedFirst, replayedFirstVersion, firstVersion)
	}

	// 重放没有产生内容版本的第三次请求时，明确返回空版本，不能按 NewsID 猜测第二版。
	replayedThird, replayedThirdVersion, err := ingest("run-3/article-1", "headline B")
	if err != nil {
		t.Fatal(err)
	}
	if replayedThird.ID != thirdObservation.ID || replayedThirdVersion.ID != "" {
		t.Fatalf("replay invented a version for an unchanged-content Observation: observation=%+v version=%+v", replayedThird, replayedThirdVersion)
	}
	if len(repository.versions) != 2 {
		t.Fatalf("idempotent replay or unchanged content unexpectedly created versions: %+v", repository.versions)
	}
}

func identityTrace() ObservationPolicyTrace {
	now := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	return ObservationPolicyTrace{SourcePolicyHash: "b6112f60d206fe384a939d855db79c43eff1b3d9c4b63c7e6dc46cfb19e2cd16", PolicyEvaluatedAt: now, Retention: time.Hour}
}

func identityURLPolicy() domain.SourceURLPolicy {
	return domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"news.example"}}
}

func TestIngestCandidateRejectsProviderOutputWithoutPolicyTrace(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "observation-provider-policy-required" })
	_, err := usecase.executeUnscoped(context.Background(), "source-1", "provider-result-key",
		domain.Candidate{ProviderCode: "brave", SourceItemID: "item-1"}, domain.SourceURLPolicy{})
	if !errors.Is(err, ErrProviderOutputPolicyRequired) || len(repository.observations) != 0 {
		t.Fatalf("err=%v repo=%+v", err, repository)
	}
}

func TestIngestCandidateCreatesCurrentNewsAndInitialVersionAtomically(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "observation-1" })
	observation, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "run-1/item-1",
		domain.Candidate{SourceItemID: "item-1", Title: "headline"}, domain.SourceURLPolicy{}, identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if observation.IdentityStatus != domain.ObservationNew || observation.NewsID == "" {
		t.Fatalf("observation=%+v", observation)
	}
	if len(repository.newsItems) != 1 || len(repository.versions) != 1 || len(repository.credentials) != 1 || len(repository.observations) != 1 {
		t.Fatalf("repo=%+v", repository)
	}
	if repository.newsItems[0].Title != "headline" || repository.newsItems[0].ContentFingerprint == "" ||
		repository.versions[0].ObservationID != observation.ID || repository.versions[0].VersionNo != 1 {
		t.Fatalf("current item/version not persisted: items=%+v versions=%+v", repository.newsItems, repository.versions)
	}
}

func TestIngestCandidateUsesCanonicalURLAsGlobalIdentityWithoutNativeID(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "url-only" })
	observation, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "url-only-key",
		domain.Candidate{RawURL: "https://news.example/story", Title: "headline"}, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if observation.IdentityStatus != domain.ObservationNew || len(repository.newsItems) != 1 || len(repository.credentials) != 0 {
		t.Fatalf("observation=%+v repo=%+v", observation, repository)
	}
	if repository.newsItems[0].CanonicalURL != "https://news.example/story" || repository.newsItems[0].CanonicalURLHash == "" {
		t.Fatalf("URL identity not persisted: %+v", repository.newsItems[0])
	}
}

func TestIngestCandidateReusesGlobalURLAcrossSources(t *testing.T) {
	repository := &memoryIdentityRepository{}
	next := 0
	usecase := newCandidateIngest(repository, func() string { next++; return "id-" + string(rune('0'+next)) })
	candidate := domain.Candidate{SourceItemID: "native-1", RawURL: "https://news.example/story", Title: "headline"}
	first, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "source-1-key", candidate, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	second, err := usecase.executeWithPolicyTrace(context.Background(), "source-2", "source-2-key", candidate, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if first.NewsID != second.NewsID || len(repository.newsItems) != 1 || len(repository.credentials) != 2 || len(repository.versions) != 1 {
		t.Fatalf("first=%+v second=%+v repo=%+v", first, second, repository)
	}
}

func TestSearchProviderObservationPreservesExistingPublisherContent(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "feed-observation" })
	publishedAt := time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC)
	_, _, err := usecase.executeCoreWithVersion(
		context.Background(), "feed-source", "feed-item-key",
		domain.Candidate{
			SourceItemID: "feed-item", RawURL: "https://news.example/story",
			Title: "publisher headline", PublisherName: "publisher", PublisherDomain: "news.example",
			PublishedAt: &publishedAt,
		},
		domain.ContentLayers{
			SourceSummary: "publisher summary",
			Body: &domain.ContentPayload{Origin: domain.ContentOriginFeedBody, Format: domain.ContentFormatPlainText,
				Kind: domain.ContentFullText, Text: "publisher article body"},
		}, identityURLPolicy(), identityTrace(), nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	searchTrace := ObservationPolicyTrace{
		ProviderOutputPolicyRef: "brave-output", ProviderOutputPolicyHash: "72993b6cb83904d39a8c73bd0651aa6251288ede5dbc2c7bcbdc54cc5bbf5d77",
		PolicyEvaluatedAt: publishedAt.Add(time.Hour), Retention: time.Hour,
		PreserveExistingContent: true,
	}
	searchObservation, _, err := newCandidateIngest(repository, func() string { return "search-observation" }).executeCoreWithVersion(
		context.Background(), "search-brave", "search-item-key",
		domain.Candidate{
			ProviderCode: "brave", SourceItemID: "search-item", RawURL: "https://news.example/story",
			Title: "provider headline", ProviderSummary: "search provider excerpt",
		}, domain.ContentLayers{},
		domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowAnyHost: true}, searchTrace, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if searchObservation.NewsID == "" || searchObservation.IdentityStatus != domain.ObservationMatched ||
		searchObservation.Candidate.ProviderSummary != "search provider excerpt" {
		t.Fatalf("search observation did not reuse the publisher News identity: %+v", searchObservation)
	}
	if len(repository.versions) != 1 || repository.newsItems[0].Title != "publisher headline" ||
		repository.newsItems[0].PublisherName != "publisher" ||
		repository.newsItems[0].Content.SourceSummary != "publisher summary" ||
		repository.newsItems[0].Content.Body == nil || repository.newsItems[0].Content.Body.Text != "publisher article body" {
		t.Fatalf("search observation overwrote publisher content: items=%+v versions=%+v", repository.newsItems, repository.versions)
	}
}

func TestIngestCandidateRejectsDifferentURLForExistingNativeID(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "first" })
	first, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "first-key",
		domain.Candidate{SourceItemID: "native-1", RawURL: "https://news.example/one", Title: "one"}, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	next := newCandidateIngest(repository, func() string { return "second" })
	second, err := next.executeWithPolicyTrace(context.Background(), "source-1", "second-key",
		domain.Candidate{SourceItemID: "native-1", RawURL: "https://news.example/two", Title: "two"}, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if second.IdentityStatus != domain.ObservationConflict || second.ReasonCode != "news.identity.canonical_url_mismatch" ||
		second.NewsID != "" || first.NewsID == "" || len(repository.newsItems) != 1 {
		t.Fatalf("first=%+v second=%+v repo=%+v", first, second, repository)
	}
}

func TestIngestCandidateRejectsURLAndNativeIDPointingToDifferentItems(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "first" })
	first, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "first-key",
		domain.Candidate{SourceItemID: "native-1", Title: "one"}, domain.SourceURLPolicy{}, identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	second, err := newCandidateIngest(repository, func() string { return "second" }).executeWithPolicyTrace(
		context.Background(), "source-2", "second-key",
		domain.Candidate{RawURL: "https://news.example/two", Title: "two"}, identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if first.NewsID == second.NewsID {
		t.Fatalf("test setup must create distinct news IDs: %+v %+v", first, second)
	}

	// 将来源原生 ID 指向第一篇、URL 指向第二篇，验证身份冲突不会自动合并。
	credential, _ := domain.BuildIdentityCredentials("source-1", "native-1")
	repository.newsItems[1].CanonicalURL = "https://news.example/two"
	repository.newsItems[1].CanonicalURLHash = canonicalHashForTest("https://news.example/two")
	repository.credentials = append(repository.credentials, domain.IdentityCredential{
		SourceID: credential[0].SourceID, Value: credential[0].Value, Hash: credential[0].Hash, NewsID: first.NewsID,
	})
	conflict, err := newCandidateIngest(repository, func() string { return "third" }).executeWithPolicyTrace(
		context.Background(), "source-1", "third-key",
		domain.Candidate{SourceItemID: "native-1", RawURL: "https://news.example/two", Title: "two"},
		identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if conflict.IdentityStatus != domain.ObservationConflict || conflict.ReasonCode != "news.identity.multiple_items" {
		t.Fatalf("conflict=%+v", conflict)
	}
}

func TestIngestCandidateDoesNotCreateItemWithoutIdentity(t *testing.T) {
	repository := &memoryIdentityRepository{}
	observation, err := newCandidateIngest(repository, func() string { return "unidentified" }).executeWithPolicyTrace(
		context.Background(), "source-1", "unidentified-key",
		domain.Candidate{Title: "unidentified"}, domain.SourceURLPolicy{}, identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if observation.IdentityStatus != domain.ObservationUnidentified || len(repository.newsItems) != 0 || len(repository.observations) != 1 {
		t.Fatalf("observation=%+v repo=%+v", observation, repository)
	}
}

func TestIngestCandidateRollsBackWhenObservationAppendFails(t *testing.T) {
	repository := &memoryIdentityRepository{failAppend: true}
	_, err := newCandidateIngest(repository, func() string { return "rollback" }).executeWithPolicyTrace(
		context.Background(), "source-1", "rollback-key", domain.Candidate{SourceItemID: "item-1"},
		domain.SourceURLPolicy{}, identityTrace())
	if !errors.Is(err, ErrIdentityTransaction) {
		t.Fatalf("err=%v", err)
	}
	if len(repository.newsItems) != 0 || len(repository.credentials) != 0 || len(repository.observations) != 0 || len(repository.versions) != 0 {
		t.Fatalf("transaction was not rolled back: %+v", repository)
	}
}

func TestIngestCandidateRollsBackWhenVersionAppendFails(t *testing.T) {
	repository := &memoryIdentityRepository{failAppendVersion: true}
	_, err := newCandidateIngest(repository, func() string { return "version-rollback" }).executeWithPolicyTrace(
		context.Background(), "source-1", "version-rollback-key",
		domain.Candidate{SourceItemID: "item-1", Title: "headline"},
		domain.SourceURLPolicy{}, identityTrace(),
	)
	if !errors.Is(err, ErrIdentityTransaction) {
		t.Fatalf("err=%v", err)
	}
	if len(repository.newsItems) != 0 || len(repository.credentials) != 0 ||
		len(repository.observations) != 0 || len(repository.versions) != 0 {
		t.Fatalf("version append failure did not roll back complete ingest: %+v", repository)
	}
}

func TestIngestCandidateReportsCanonicalURLHashCollision(t *testing.T) {
	candidateURL := "https://news.example/target"
	repository := &memoryIdentityRepository{
		newsItems: []domain.NewsItem{{
			ID: "existing-news", CanonicalURL: "https://news.example/different",
			CanonicalURLHash:   canonicalHashForTest(candidateURL),
			ContentFingerprint: strings.Repeat("0", 64),
		}},
	}
	observation, err := newCandidateIngest(repository, func() string { return "url-hash-collision" }).executeWithPolicyTrace(
		context.Background(), "source-1", "url-hash-collision-key",
		domain.Candidate{RawURL: candidateURL, Title: "target"},
		identityURLPolicy(), identityTrace(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if observation.IdentityStatus != domain.ObservationConflict ||
		observation.ReasonCode != "news.identity.canonical_url_hash_collision" ||
		observation.NewsID != "" || len(repository.newsItems) != 1 {
		t.Fatalf("hash collision was not rejected: observation=%+v repo=%+v", observation, repository)
	}
}

func TestIngestCandidateIdempotencyAndContentVersioning(t *testing.T) {
	repository := &memoryIdentityRepository{}
	next := 0
	usecase := newCandidateIngest(repository, func() string { next++; return "generated-" + string(rune('0'+next)) })
	trace := identityTrace()
	firstCandidate := domain.Candidate{SourceItemID: "item-1", Title: "headline A"}
	first, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "version-a", firstCandidate, domain.SourceURLPolicy{}, trace)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "version-a", firstCandidate, domain.SourceURLPolicy{}, trace)
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != first.ID || len(repository.versions) != 1 || len(repository.observations) != 1 {
		t.Fatalf("idempotent replay changed state: first=%+v replay=%+v repo=%+v", first, replay, repository)
	}
	changed := firstCandidate
	changed.Title = "headline B"
	if _, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "version-b", changed, domain.SourceURLPolicy{}, trace); err != nil {
		t.Fatal(err)
	}
	if len(repository.versions) != 2 || repository.versions[1].VersionNo != 2 ||
		repository.newsItems[0].Title != "headline B" || repository.newsItems[0].ContentFingerprint != repository.versions[1].Fingerprint {
		t.Fatalf("content change did not append/update version: %+v", repository)
	}
}

func TestIngestCandidatePersistsCanonicalURLWhenNativeIdentityAlreadyExists(t *testing.T) {
	repository := &memoryIdentityRepository{}
	first, err := newCandidateIngest(repository, func() string { return "native-first" }).executeWithPolicyTrace(
		context.Background(), "source-1", "native-first-key",
		domain.Candidate{SourceItemID: "native-1", Title: "same headline"},
		domain.SourceURLPolicy{}, identityTrace())
	if err != nil {
		t.Fatal(err)
	}

	second, err := newCandidateIngest(repository, func() string { return "native-second" }).executeWithPolicyTrace(
		context.Background(), "source-1", "native-second-key",
		domain.Candidate{SourceItemID: "native-1", RawURL: "https://news.example/story", Title: "same headline"},
		identityURLPolicy(), identityTrace())
	if err != nil {
		t.Fatal(err)
	}
	if second.NewsID != first.NewsID {
		t.Fatalf("native identity should retain the same news item: first=%+v second=%+v", first, second)
	}
	item := repository.newsItems[0]
	if item.CanonicalURL != "https://news.example/story" ||
		item.CanonicalURLHash != canonicalHashForTest("https://news.example/story") {
		t.Fatalf("new canonical URL was not persisted: %+v", item)
	}
	if len(repository.versions) != 1 {
		t.Fatalf("URL identity enrichment must not create a content version: %+v", repository.versions)
	}
}

func TestIngestCandidateRejectsChangedRetentionForSameIdempotencyKey(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "retention" })
	base := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase.now = func() time.Time { return base }
	trace := identityTrace()
	trace.PolicyEvaluatedAt = base
	if _, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "same-key", domain.Candidate{SourceItemID: "item-1"}, domain.SourceURLPolicy{}, trace); err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return base.Add(time.Minute) }
	trace.PolicyEvaluatedAt = base.Add(time.Minute)
	trace.Retention = 2 * time.Hour
	_, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "same-key", domain.Candidate{SourceItemID: "item-1"}, domain.SourceURLPolicy{}, trace)
	if !errors.Is(err, ErrIdentityTransaction) || !errors.Is(err, ErrObservationIdempotencyConflict) {
		t.Fatalf("changed retention must conflict, got %v", err)
	}
}

func TestIngestCandidateRejectsReplayAfterObservationPayloadPurge(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "purged" })
	candidate := domain.Candidate{SourceItemID: "item-1", Title: "private"}
	if _, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "purged-key", candidate, domain.SourceURLPolicy{}, identityTrace()); err != nil {
		t.Fatal(err)
	}
	purgedAt := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	repository.observations[0].Candidate = domain.Candidate{}
	repository.observations[0].PayloadPurgedAt = &purgedAt
	_, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "purged-key", candidate, domain.SourceURLPolicy{}, identityTrace())
	if !errors.Is(err, ErrIdentityTransaction) || !errors.Is(err, ErrObservationPayloadPurged) {
		t.Fatalf("err=%v", err)
	}
	if len(repository.versions) != 1 || repository.observations[0].PayloadPurgedAt == nil {
		t.Fatalf("purged payload restored: %+v", repository)
	}
}

func TestIngestCandidateRejectsIdempotencyKeyPayloadReuse(t *testing.T) {
	repository := &memoryIdentityRepository{}
	usecase := newCandidateIngest(repository, func() string { return "fixed" })
	if _, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "same-key", domain.Candidate{SourceItemID: "item-1"}, domain.SourceURLPolicy{}, identityTrace()); err != nil {
		t.Fatal(err)
	}
	_, err := usecase.executeWithPolicyTrace(context.Background(), "source-1", "same-key", domain.Candidate{SourceItemID: "item-2"}, domain.SourceURLPolicy{}, identityTrace())
	if !errors.Is(err, ErrIdentityTransaction) || !errors.Is(err, ErrObservationIdempotencyConflict) {
		t.Fatalf("err=%v", err)
	}
	if len(repository.newsItems) != 1 || len(repository.observations) != 1 {
		t.Fatalf("repo=%+v", repository)
	}
}

func TestIngestCandidatePropagatesCancellationAfterTransactionCommit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repository := &memoryIdentityRepository{}
	wrapped := cancelAfterIdentityTransactionRepository{inner: repository, cancel: cancel}
	_, err := newCandidateIngest(wrapped, func() string { return "cancel" }).executeWithPolicyTrace(
		ctx, "source-1", "cancel-key", domain.Candidate{SourceItemID: "item-1"}, domain.SourceURLPolicy{}, identityTrace())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if len(repository.observations) != 1 {
		t.Fatalf("committed observation lost: %+v", repository.observations)
	}
}

type cancelAfterIdentityTransactionRepository struct {
	inner  *memoryIdentityRepository
	cancel context.CancelFunc
}

func (r cancelAfterIdentityTransactionRepository) WithinIdentityTransaction(ctx context.Context, fn func(IdentityTransaction) error) error {
	err := r.inner.WithinIdentityTransaction(ctx, fn)
	r.cancel()
	return err
}

func canonicalHashForTest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestMemoryIdentityTransactionLocksProviderOnlyPolicy(t *testing.T) {
	repository := &memoryIdentityRepository{
		providerOutputPolicy:    domain.ProviderOutputPolicy{Status: domain.AuthorizationApproved},
		providerOutputPolicyRef: "provider-ref",
	}
	err := repository.WithinIdentityTransaction(context.Background(), func(tx IdentityTransaction) error {
		policyTx, ok := tx.(CurrentIngestPolicyIdentityTransaction)
		if !ok {
			t.Fatal("identity transaction does not expose policy locking")
		}
		locked, lockErr := policyTx.LockCurrentIngestPolicies(context.Background(), "", "", "provider-ref")
		if lockErr != nil || locked.EndpointPolicy != nil || locked.ProviderPolicy == nil || locked.ProviderPolicy.Status != domain.AuthorizationApproved {
			t.Fatalf("provider-only policy lock failed: locked=%+v err=%v", locked, lockErr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestIngestCandidateSameContentAcrossRunsCannotBindNewObservationToExistingVersion
// 验证跨 Run 重采集相同内容时，系统会保留新的 Observation，但不会伪造一个新的内容版本。
// 这也暴露了当前 G4 恢复边界：新 Observation 不能直接绑定到由旧 Observation 创建的版本。
func TestIngestCandidateSameContentAcrossRunsCannotBindNewObservationToExistingVersion(t *testing.T) {
	repository := &memoryIdentityRepository{}
	next := 0
	usecase := newCandidateIngest(repository, func() string {
		next++
		return "cross-run-" + string(rune('0'+next))
	})
	candidate := domain.Candidate{SourceItemID: "item-1", Title: "same headline"}
	trace := identityTrace()

	firstObservation, firstVersion, err := usecase.executeCoreWithVersion(
		context.Background(), "source-1", "run-1/news.collect_feeds/source-1/primary",
		candidate, domain.ContentLayers{}, domain.SourceURLPolicy{}, trace, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if firstVersion.ID == "" || firstVersion.ObservationID != firstObservation.ID {
		t.Fatalf("first persisted binding is invalid: observation=%+v version=%+v", firstObservation, firstVersion)
	}

	secondObservation, secondVersion, err := usecase.executeCoreWithVersion(
		context.Background(), "source-1", "run-2/news.collect_feeds/source-1/primary",
		candidate, domain.ContentLayers{}, domain.SourceURLPolicy{}, trace, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if secondObservation.ID == firstObservation.ID || secondObservation.NewsID != firstObservation.NewsID {
		t.Fatalf("second run should create a new observation for the same News: first=%+v second=%+v", firstObservation, secondObservation)
	}
	if secondVersion.ID != "" || len(repository.versions) != 1 || len(repository.observations) != 2 {
		t.Fatalf("same content must not create a duplicate version: second_version=%+v observations=%d versions=%d",
			secondVersion, len(repository.observations), len(repository.versions))
	}

}
