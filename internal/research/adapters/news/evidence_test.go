package news

import (
	"context"
	"errors"
	"testing"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
)

type evidenceQueryFake struct {
	record   newscontract.ResearchEvidenceRecord
	err      error
	requests []newscontract.GetEvidenceRequest
}

func (f *evidenceQueryFake) GetEvidence(_ context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	f.requests = append(f.requests, request)
	return f.record, f.err
}

func (f *evidenceQueryFake) ListEvidence(context.Context, newscontract.ListEvidenceRequest) (newscontract.ResearchEvidencePage, error) {
	return newscontract.ResearchEvidencePage{}, errors.New("not used")
}

type researchPortFake struct {
	command researchapp.AddEvidenceCommand
	calls   int
	err     error
}

func (f *researchPortFake) CreateContext(context.Context, researchapp.CreateContextCommand) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (f *researchPortFake) AddEvidence(_ context.Context, command researchapp.AddEvidenceCommand) (researchapp.EvidenceRecord, error) {
	f.calls++
	f.command = command
	return researchapp.EvidenceRecord{}, f.err
}

func (f *researchPortFake) GetContext(context.Context, researchapp.ContextReadRequest) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (f *researchPortFake) GetEvidence(context.Context, researchapp.EvidenceRef) (researchapp.EvidenceRecord, error) {
	return researchapp.EvidenceRecord{}, errors.New("not used")
}

func validNewsRecord(asOf time.Time) newscontract.ResearchEvidenceRecord {
	available, observed := asOf.Add(-time.Hour), asOf.Add(-30*time.Minute)
	return newscontract.ResearchEvidenceRecord{
		NewsID: "news_001", ObservationID: "obs_001", VersionID: "version_001", VersionNo: 1,
		ContentFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SourceRef:          "source_001", ProviderRef: stringPointer("brave"),
		PublisherName: stringPointer("贵州茅台"), PublisherDomain: stringPointer("www.sse.com.cn"),
		QualityStatus:         newscontract.EvidenceQualityValid,
		BusinessQualityStatus: newscontract.EvidenceBusinessQualityValid,
		AvailableAt:           &available, SystemObservedAt: observed,
		ContentLevel:   newscontract.EvidenceContentSummary,
		SystemAsOf:     asOf,
		RelationStatus: newscontract.EvidenceRelationNotProvided, RelationRefs: []string{},
	}
}

func TestImporterMapsAuthorizedPITNewsRecordToResearchEvidence(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	query, research := &evidenceQueryFake{record: validNewsRecord(asOf)}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "full", SystemAsOf: asOf, NewsID: "news_001", VersionID: "version_001",
		IdempotencyKey: "researchflow:run-evidence:run-1:news_001",
	})
	if err != nil {
		t.Fatalf("ImportEvidence() error = %v", err)
	}
	if len(query.requests) != 1 || research.calls != 1 {
		t.Fatalf("unexpected calls: query=%d research=%d", len(query.requests), research.calls)
	}
	got := research.command.Draft
	if got.EvidenceType != "reported_fact" || got.SourceOwner != "news" ||
		got.SourceRef != "source_001" || got.DiscoveryProvider == nil || *got.DiscoveryProvider != "brave" ||
		got.PublisherName == nil || *got.PublisherName != "贵州茅台" ||
		got.PublisherDomain == nil || *got.PublisherDomain != "www.sse.com.cn" || got.SourceLocator == nil || *got.SourceLocator != "news_001" ||
		got.SourceVersion == nil || *got.SourceVersion != "version_001" ||
		got.AvailableAt == nil || got.SystemAsOf != asOf ||
		got.SubjectRefs == nil || len(got.SubjectRefs) != 0 || got.DerivedFromRefs == nil || len(got.DerivedFromRefs) != 0 {
		t.Fatalf("unexpected Research Evidence mapping: %+v", got)
	}
	if research.command.CallerRef != "service:researchflow" || research.command.PurposeCode != "research_analysis" {
		t.Fatalf("trusted caller/purpose not propagated: %+v", research.command)
	}
	if research.command.IdempotencyKey != "researchflow:run-evidence:run-1:news_001" {
		t.Fatalf("Evidence idempotency identity not propagated: %q", research.command.IdempotencyKey)
	}
}

func TestImporterAllowsLateObservationWhenSourceAvailabilityIsBeforeCutoff(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	lateObservedAt := asOf.Add(time.Minute)
	record.SystemObservedAt = lateObservedAt
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001", VersionID: "version_001",
	})
	if err != nil {
		t.Fatalf("late observation must not reject source-available historical Evidence: %v", err)
	}
	if research.calls != 1 || !research.command.Draft.SystemObservedAt.Equal(lateObservedAt) {
		t.Fatalf("late observation audit value was not persisted: calls=%d draft=%+v", research.calls, research.command.Draft)
	}
}

func TestImporterRejectsMissingFutureAndSubsecondAvailableAtWithoutPersisting(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*newscontract.ResearchEvidenceRecord)
		want   error
	}{
		{"missing available_at", func(r *newscontract.ResearchEvidenceRecord) { r.AvailableAt = nil }, ErrEvidenceNotPITSafe},
		{"future available_at", func(r *newscontract.ResearchEvidenceRecord) { future := asOf.Add(time.Second); r.AvailableAt = &future }, ErrEvidenceNotPITSafe},
		{"subsecond available_at", func(r *newscontract.ResearchEvidenceRecord) {
			value := asOf.Add(-time.Hour).Add(250 * time.Millisecond)
			r.AvailableAt = &value
		}, ErrEvidenceNotPITSafe},
		{"wrong cutoff", func(r *newscontract.ResearchEvidenceRecord) { r.SystemAsOf = asOf.Add(-time.Second) }, ErrEvidenceNotPITSafe},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := validNewsRecord(asOf)
			tt.mutate(&record)
			query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
			importer, _ := NewImporter(query, research)
			_, err := importer.ImportEvidence(context.Background(), ImportRequest{
				CallerRef: "service:researchflow", PurposeCode: "research_analysis",
				RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001", VersionID: "version_001",
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if research.calls != 0 {
				t.Fatal("invalid evidence must not be persisted")
			}
		})
	}
}

func TestImporterAllowsConservativeDisclosureBoundaryAfterObservation(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	available := asOf
	record.AvailableAt = &available
	if !record.SystemObservedAt.Before(available) {
		t.Fatal("fixture must place disclosure boundary after first observation")
	}
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001", VersionID: "version_001",
	})
	if err != nil {
		t.Fatalf("valid disclosure boundary at Run cutoff rejected: %v", err)
	}
	if research.calls != 1 || research.command.Draft.AvailableAt == nil ||
		!research.command.Draft.AvailableAt.Equal(available) {
		t.Fatalf("conservative availability boundary was not imported: calls=%d draft=%+v", research.calls, research.command.Draft)
	}
}

func TestAuthorizerRechecksCurrentNewsAuthorizationAndExactVersion(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	query := &evidenceQueryFake{record: validNewsRecord(asOf)}
	authorizer, err := NewAuthorizer(query)
	if err != nil {
		t.Fatal(err)
	}
	version := "version_001"
	available := asOf.Add(-time.Hour)
	newsID := "news_001"
	value := researchevidence.Evidence{
		EvidenceID: "ev_001", SourceOwner: researchevidence.SourceNews, SourceRef: "source_001",
		DiscoveryProvider: stringPointer("brave"), PublisherName: stringPointer("贵州茅台"),
		PublisherDomain: stringPointer("www.sse.com.cn"), SourceVersion: &version, SourceLocator: &newsID, AvailableAt: &available,
		SystemObservedAt: asOf.Add(-30 * time.Minute), SystemAsOf: asOf,
		ContentLevel: researchevidence.ContentSummary,
	}
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, value); err != nil {
		t.Fatalf("valid current authorization rejected: %v", err)
	}
	if len(query.requests) != 1 || query.requests[0].NewsID != "news_001" ||
		query.requests[0].VersionID != version || query.requests[0].CallerRef != "service:researchflow" {
		t.Fatalf("authorization query not bound to trusted scope: %+v", query.requests)
	}
	query.err = newscontract.ErrEvidenceAuthorizationDenied
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, value); err == nil {
		t.Fatal("denied current authorization must fail closed")
	}

	query.record = validNewsRecord(asOf)
	subsecond := available.Add(250 * time.Millisecond)
	value.AvailableAt = &subsecond
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, value); err == nil {
		t.Fatal("subsecond News available_at must fail closed")
	}
}

func TestImporterDegradedModeImportsUnverifiedAvailabilityWithLimitation(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.AvailableAt = nil
	record.AvailabilityStatus = newscontract.AvailabilityUnverified
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
		AvailabilityMode: newscontract.AvailabilityModeDegraded,
	})
	if err != nil {
		t.Fatalf("degraded import must succeed: %v", err)
	}
	if len(query.requests) != 1 || query.requests[0].AvailabilityMode != newscontract.AvailabilityModeDegraded {
		t.Fatalf("degraded mode was not propagated to News: %+v", query.requests)
	}
	got := research.command.Draft
	if got.AvailableAt != nil {
		t.Fatalf("degraded evidence must not invent available_at: %+v", got.AvailableAt)
	}
	if got.SourceVersion == nil || *got.SourceVersion != "version_001" {
		t.Fatalf("resolved version must be recorded: %+v", got.SourceVersion)
	}
	found := false
	for _, limitation := range got.Limitations {
		if limitation == "news_available_at_unverified" {
			found = true
		}
	}
	if !found {
		t.Fatalf("degraded evidence must carry the unverified limitation: %v", got.Limitations)
	}
}

func TestImporterDegradedModeStillRequiresNewsToMarkUnverified(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.AvailableAt = nil
	record.AvailabilityStatus = newscontract.AvailabilityVerified
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, _ := NewImporter(query, research)
	_, err := importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
		AvailabilityMode: newscontract.AvailabilityModeDegraded,
	})
	if !errors.Is(err, ErrEvidenceNotPITSafe) || research.calls != 0 {
		t.Fatalf("a self-contradicting News record must be refused, err=%v calls=%d", err, research.calls)
	}
}

func TestImporterRejectsUnknownAvailabilityMode(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	query, research := &evidenceQueryFake{record: validNewsRecord(asOf)}, &researchPortFake{}
	importer, _ := NewImporter(query, research)
	_, err := importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
		AvailabilityMode: "best_effort",
	})
	if !errors.Is(err, ErrInvalidRequest) || len(query.requests) != 0 || research.calls != 0 {
		t.Fatalf("unknown availability mode must fail before any read, err=%v", err)
	}
}

func TestAuthorizerReauthorizesDegradedEvidenceWithExplicitUnverifiedMarker(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.AvailableAt = nil
	record.AvailabilityStatus = newscontract.AvailabilityUnverified
	query := &evidenceQueryFake{record: record}
	authorizer, err := NewAuthorizer(query)
	if err != nil {
		t.Fatal(err)
	}
	version, locator := record.VersionID, record.NewsID
	stored := researchevidence.Evidence{
		EvidenceType: researchevidence.TypeReportedFact,
		SourceOwner:  researchevidence.SourceNews, SourceRef: record.SourceRef,
		DiscoveryProvider: stringPointer("brave"), PublisherName: stringPointer("贵州茅台"),
		PublisherDomain: stringPointer("www.sse.com.cn"),
		SourceVersion:   &version, SourceLocator: &locator,
		DerivedFromRefs: []string{}, SubjectRefs: []string{}, Limitations: []string{"news_available_at_unverified"},
		AvailableAt:      nil,
		SystemObservedAt: record.SystemObservedAt, SystemAsOf: asOf,
		Stance: researchevidence.StanceNeutral, QualityStatus: researchevidence.QualityValid,
		ContentLevel: researchevidence.ContentSummary,
	}
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, stored); err != nil {
		t.Fatalf("degraded evidence with an explicit unverified marker must re-authorize: %v", err)
	}
	if len(query.requests) != 1 || query.requests[0].AvailabilityMode != newscontract.AvailabilityModeDegraded {
		t.Fatalf("degraded re-authorization must ask News for the degraded mode: %+v", query.requests)
	}

	// News claiming a verified availability while Research holds none is a
	// contradiction and must never be authorized.
	contradicting := &evidenceQueryFake{record: validNewsRecord(asOf)}
	strictAuthorizer, _ := NewAuthorizer(contradicting)
	if err := strictAuthorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, stored); !errors.Is(err, ErrEvidenceNotAuthorized) {
		t.Fatalf("contradicting availability must be denied, got %v", err)
	}
}

func TestImporterMapsNewsSubjectReferencesIntoResearchEvidence(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.RelationStatus = newscontract.EvidenceRelationProvided
	record.RelationRefs = []string{"000001.SZ"}
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
		IdempotencyKey: "run-news-subject-ref",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(research.command.Draft.SubjectRefs) != 1 || research.command.Draft.SubjectRefs[0] != "000001.SZ" {
		t.Fatalf("News subject references were not preserved: %+v", research.command.Draft)
	}
	for _, limitation := range research.command.Draft.Limitations {
		if limitation == "news_subject_refs_not_provided" {
			t.Fatalf("provided subject relation was incorrectly marked missing: %v", research.command.Draft.Limitations)
		}
	}
}

func stringPointer(value string) *string { return &value }
