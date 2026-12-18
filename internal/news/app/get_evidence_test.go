package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

type getEvidencePITRepositoryStub struct {
	record           EvidencePITRecord
	err              error
	afterRead        func()
	afterContentRead func()
}

func (s getEvidencePITRepositoryStub) GetEvidenceVersionAt(context.Context, GetEvidenceRequest) (EvidencePITRecord, error) {
	if s.afterRead != nil {
		s.afterRead()
	}
	record := s.record
	record.Version.Content = domain.ContentLayers{}
	return record, s.err
}
func (s getEvidencePITRepositoryStub) ListEvidenceVersionsAt(context.Context, ListEvidenceRequest) ([]EvidencePITRecord, error) {
	return nil, ErrInvalidEvidenceQuery
}
func (s getEvidencePITRepositoryStub) GetEvidenceContentWithCurrentAuthorization(
	ctx context.Context, observation domain.Observation, purpose string, level domain.AuthorizationContentLevel,
	version domain.NewsItemVersion, _ time.Time,
	authorize func(context.Context, domain.CurrentAuthorizationPolicySet, domain.Observation) error,
	_ ...*time.Time,
) (domain.ContentLayers, domain.Observation, error) {
	current := domain.CurrentAuthorizationPolicySet{EvaluatedAt: time.Now().UTC(), Policies: []domain.CurrentAuthorizationPolicy{{
		PolicyType: domain.NewsPolicyTypeSource, PolicyRef: observation.SourceID,
		PolicyVersion: observation.SourcePolicyVersionID, Status: domain.AuthorizationApproved, Allows: true,
	}}}
	if err := authorize(ctx, current, observation); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	if s.afterContentRead != nil {
		s.afterContentRead()
	}
	return s.record.Version.Content, s.record.Observation, s.err
}

type getEvidenceAuthorizerStub struct {
	err          error
	calls        int
	observation  domain.Observation
	purpose      string
	level        domain.AuthorizationContentLevel
	afterExecute func()
}

func (s *getEvidenceAuthorizerStub) ExecuteWithCurrentPolicies(_ context.Context, observation domain.Observation, purpose string, level domain.AuthorizationContentLevel, _ domain.CurrentAuthorizationPolicySet) error {
	s.calls++
	s.observation, s.purpose, s.level = observation, purpose, level
	if s.afterExecute != nil {
		s.afterExecute()
	}
	return s.err
}

func validGetEvidenceFixture(now time.Time) (GetEvidenceRequest, EvidencePITRecord) {
	observedAt := now.Add(-2 * time.Hour).UTC()
	observation := domain.Observation{
		ID: "observation-evidence-1", NewsID: "news-evidence-1", SourceID: "source-evidence-1",
		SourcePolicyVersionID: "source-policy-v1", IdentityStatus: domain.ObservationMatched,
		ObservedAt: observedAt, Candidate: domain.Candidate{PublishedAtRaw: "2026-11-09T07:00:00Z"},
		RetentionUntil: now.Add(time.Hour).UTC(),
	}
	version := domain.NewsItemVersion{
		ID: "version-evidence-1", NewsID: "news-evidence-1", VersionNo: 1,
		Fingerprint: strings.Repeat("b", 64), Title: "headline",
		PublisherName: "publisher", PublisherDomain: "publisher.example",
		ObservedAt: observedAt, ObservationID: observation.ID,
		Content: domain.ContentLayers{
			SourceSummary: "source summary",
			Body:          &domain.ContentPayload{Origin: domain.ContentOriginFeedBody, Format: domain.ContentFormatPlainText, Kind: domain.ContentFullText, Text: "full article body"},
		},
	}
	request := GetEvidenceRequest{
		CallerRef: "service:research", PurposeCode: EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentSummary, SystemAsOf: now.Add(-time.Hour).UTC(),
		NewsID: version.NewsID, VersionID: version.ID,
	}
	availableAt := observedAt.Add(-time.Minute)
	return request, EvidencePITRecord{SourceRef: observation.SourceID, CanonicalURL: "https://publisher.example/article/1", Observation: observation, Version: version, AvailableAt: &availableAt}
}

func TestGetEvidenceAppliesCurrentAuthorizationBeforeReturningDTO(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	contentRead, authorizationBeforeContent := false, false
	authorizer := &getEvidenceAuthorizerStub{afterExecute: func() { authorizationBeforeContent = !contentRead }}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit, afterContentRead: func() { contentRead = true }}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if authorizer.calls != 1 || !authorizationBeforeContent || !contentRead || result.Title == nil || *result.Title != "headline" || result.CanonicalURL != "https://publisher.example/article/1" {
		t.Fatalf("unexpected authorized evidence result: %+v calls=%d", result, authorizer.calls)
	}
	if result.ContentLevel != EvidenceContentSummary || result.AvailableAt == nil || result.ContentExcerpt == nil ||
		strings.Contains(*result.ContentExcerpt, "full article body") {
		t.Fatalf("content level or PIT availability was not preserved: %+v", result)
	}
	if authorizer.purpose != string(request.PurposeCode) || authorizer.level != domain.AuthorizationContentSummary {
		t.Fatalf("request scope was not passed to current policy check: %+v", authorizer)
	}
}

func TestGetEvidenceExposesProviderSummaryWithExplicitOrigin(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	pit.ProviderRef = "brave"
	pit.Observation.ProviderCode = "brave"
	pit.Observation.Candidate.ProviderSummary = "search provider excerpt"
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, &getEvidenceAuthorizerStub{})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.ContentExcerpt == nil ||
		!strings.Contains(*result.ContentExcerpt, "搜索 Provider 摘要（brave）：search provider excerpt") ||
		!strings.Contains(*result.ContentExcerpt, "source summary") {
		t.Fatalf("Provider and publisher summaries were not distinguished: %+v", result)
	}

	request.RequestedContentLevel = EvidenceContentMetadata
	metadata, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.ContentExcerpt != nil {
		t.Fatalf("metadata-only read exposed Provider summary: %+v", metadata)
	}
}

func TestGetEvidenceAllowsConservativeDisclosureBoundaryAfterObservation(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	availableAt := request.SystemAsOf
	pit.AvailableAt = &availableAt
	if !pit.Observation.ObservedAt.Before(availableAt) {
		t.Fatal("fixture must place the conservative disclosure boundary after first observation")
	}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, &getEvidenceAuthorizerStub{})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("valid disclosure-date boundary at the inclusive Run cutoff was rejected: %v", err)
	}
	if result.AvailableAt == nil || !result.AvailableAt.Equal(availableAt) {
		t.Fatalf("available_at = %v, want inclusive cutoff %s", result.AvailableAt, availableAt)
	}
}

func TestGetEvidenceAllowsLateObservationWhenSourceVersionWasAlreadyAvailable(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	lateObservedAt := request.SystemAsOf.Add(time.Minute)
	pit.Observation.ObservedAt = lateObservedAt
	pit.Version.ObservedAt = lateObservedAt
	pit.Version.ObservationID = pit.Observation.ID
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, &getEvidenceAuthorizerStub{})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("late observation must not reject verified historical source content: %v", err)
	}
	if result.AvailableAt == nil || result.AvailableAt.After(request.SystemAsOf) ||
		!result.SystemObservedAt.Equal(lateObservedAt) {
		t.Fatalf("business availability or audit observation was not preserved: %+v", result)
	}
}

func TestGetEvidenceRejectsPITRecordOutsideRequestedBoundary(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	availableAt := request.SystemAsOf.Add(time.Second)
	pit.AvailableAt = &availableAt
	authorizer := &getEvidenceAuthorizerStub{}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if !errors.Is(err, ErrInvalidEvidenceQuery) || authorizer.calls != 0 || result.Title != nil {
		t.Fatalf("PIT boundary violation was not rejected: result=%+v err=%v calls=%d", result, err, authorizer.calls)
	}
}

func TestGetEvidenceReturnsNoDTOWhenCurrentAuthorizationDenies(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	denied := errors.New("current policy revoked")
	authorizer := &getEvidenceAuthorizerStub{err: denied}
	contentRead := false
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit, afterContentRead: func() { contentRead = true }}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if !errors.Is(err, denied) || result.Title != nil || result.ContentExcerpt != nil || contentRead {
		t.Fatalf("denied request disclosed evidence: result=%+v err=%v content_read=%v", result, err, contentRead)
	}
}

func TestGetEvidenceMapsCurrentPolicyStorageFailureToStableUnavailable(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	contentRead := false
	authorizer := &getEvidenceAuthorizerStub{err: ErrNewsCurrentPolicyUnavailable}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{
		record: pit, afterContentRead: func() { contentRead = true },
	}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if !errors.Is(err, ErrEvidenceAuthorizationUnavailable) || result.Title != nil || contentRead {
		t.Fatalf("policy storage failure was not mapped to unavailable before disclosure: result=%+v err=%v content_read=%v", result, err, contentRead)
	}
}

func TestGetEvidenceAllowsExpiredRetentionWhenPayloadIsStillPresent(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	expiredRetention := now.Add(-time.Minute)
	pit.Observation.RetentionUntil = expiredRetention
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, &getEvidenceAuthorizerStub{})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("expired retention must not hide payload that has not been purged: %v", err)
	}
	if result.PublishedAtRaw == nil || *result.PublishedAtRaw != "2026-11-09T07:00:00Z" {
		t.Fatalf("unpurged observation metadata was cleared by retention time: %+v", result)
	}
}

func TestGetEvidencePreservesObservationTombstone(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	purgedAt := pit.Observation.RetentionUntil
	pit.Observation.PayloadPurgedAt = &purgedAt
	pit.Observation.Candidate = domain.Candidate{}
	authorizer := &getEvidenceAuthorizerStub{}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if authorizer.calls != 1 || !reflect.DeepEqual(authorizer.observation.Candidate, domain.Candidate{}) ||
		authorizer.observation.PayloadPurgedAt == nil || result.PublishedAtRaw != nil || result.FetchedAt != nil {
		t.Fatalf("purged observation metadata was disclosed: %+v", result)
	}
}

func TestGetEvidenceDegradedModeKeepsUnknownAvailabilityExplicit(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	pit.AvailableAt = nil
	request.AvailabilityMode = AvailabilityModeDegraded
	authorizer := &getEvidenceAuthorizerStub{}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.AvailableAt != nil || result.AvailabilityStatus != AvailabilityUnverified || authorizer.calls != 1 {
		t.Fatalf("degraded read did not preserve unknown availability: %+v", result)
	}
}

func TestGetEvidenceStopsAfterContextCancellation(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := getEvidencePITRepositoryStub{record: pit, afterRead: cancel}
	authorizer := &getEvidenceAuthorizerStub{}
	usecase, err := NewGetEvidence(repository, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	if _, err := usecase.Execute(ctx, request); !errors.Is(err, context.Canceled) || authorizer.calls != 0 {
		t.Fatalf("canceled request reached authorization: err=%v calls=%d", err, authorizer.calls)
	}
}

func TestGetEvidenceExposesCandidateSubjectReferences(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	request, pit := validGetEvidenceFixture(now)
	pit.Observation.Candidate.SubjectRefs = []string{"000001.SZ"}
	usecase, err := NewGetEvidence(getEvidencePITRepositoryStub{record: pit}, &getEvidenceAuthorizerStub{})
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }
	result, err := usecase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.RelationStatus != EvidenceRelationProvided || len(result.RelationRefs) != 1 ||
		result.RelationRefs[0] != "000001.SZ" {
		t.Fatalf("subject relation was not exposed: %+v", result)
	}
}
