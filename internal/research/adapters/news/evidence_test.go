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
	published, observed := asOf.Add(-time.Hour), asOf.Add(-30*time.Minute)
	return newscontract.ResearchEvidenceRecord{
		NewsID: "news_001", ObservationID: "obs_001", VersionID: "version_001", VersionNo: 1,
		ContentFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SourceRef:          "source_001", ProviderRef: stringPointer("brave"),
		PublisherName: stringPointer("贵州茅台"), PublisherDomain: stringPointer("www.sse.com.cn"),
		QualityStatus:         newscontract.EvidenceQualityValid,
		BusinessQualityStatus: newscontract.EvidenceBusinessQualityValid,
		PublishedAt:           &published, SystemObservedAt: observed,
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
		got.PublishedAt == nil || !got.PublishedAt.Equal(asOf.Add(-time.Hour)) || got.SystemAsOf != asOf ||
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

func TestImporterAllowsLateObservationWhenPublishedAtIsBeforeCutoff(t *testing.T) {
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

func TestImporterRejectsMissingOrFuturePublishedAtWithoutPersisting(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*newscontract.ResearchEvidenceRecord)
	}{
		{"missing published_at", func(r *newscontract.ResearchEvidenceRecord) { r.PublishedAt = nil }},
		{"future published_at", func(r *newscontract.ResearchEvidenceRecord) { future := asOf.Add(time.Second); r.PublishedAt = &future }},
		{"wrong cutoff", func(r *newscontract.ResearchEvidenceRecord) { r.SystemAsOf = asOf.Add(-time.Second) }},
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
			if !errors.Is(err, ErrEvidenceNotPITSafe) || research.calls != 0 {
				t.Fatalf("invalid PublishedAt must be rejected before persistence, err=%v calls=%d", err, research.calls)
			}
		})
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
	published := asOf.Add(-time.Hour)
	newsID := "news_001"
	value := researchevidence.Evidence{
		EvidenceID: "ev_001", SourceOwner: researchevidence.SourceNews, SourceRef: "source_001",
		DiscoveryProvider: stringPointer("brave"), PublisherName: stringPointer("贵州茅台"),
		PublisherDomain: stringPointer("www.sse.com.cn"), SourceVersion: &version, SourceLocator: &newsID, PublishedAt: &published,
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
	future := asOf.Add(time.Second)
	value.PublishedAt = &future
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, value); err == nil {
		t.Fatal("future PublishedAt must fail closed")
	}
}

func TestImporterRejectsNewsWithoutPublishedAt(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.PublishedAt = nil
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, _ := NewImporter(query, research)
	_, err := importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
	})
	if !errors.Is(err, ErrEvidenceNotPITSafe) || research.calls != 0 {
		t.Fatalf("news without PublishedAt must be rejected, err=%v calls=%d", err, research.calls)
	}
}

func TestAuthorizerRejectsUnverifiedEvidence(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	query := &evidenceQueryFake{record: validNewsRecord(asOf)}
	authorizer, err := NewAuthorizer(query)
	if err != nil {
		t.Fatal(err)
	}
	version, locator := "version_001", "news_001"
	stored := researchevidence.Evidence{
		EvidenceID: "ev_001", EvidenceType: researchevidence.TypeReportedFact,
		SourceOwner: researchevidence.SourceNews, SourceRef: "source_001",
		SourceVersion: &version, SourceLocator: &locator,
		DerivedFromRefs: []string{}, SubjectRefs: []string{}, Limitations: []string{},
		PublishedAt: nil, SystemObservedAt: asOf.Add(time.Hour), SystemAsOf: asOf,
		Stance: researchevidence.StanceNeutral, QualityStatus: researchevidence.QualityValid,
		ContentLevel: researchevidence.ContentSummary,
	}
	if err := authorizer.AuthorizeEvidence(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, stored); err == nil {
		t.Fatal("Evidence without PublishedAt must not be re-authorized")
	}
	if len(query.requests) != 0 {
		t.Fatalf("unverified Evidence must be rejected before a degraded News read: %+v", query.requests)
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

func TestImporterAcceptsZeroOffsetTimeWithDifferentLocationObject(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	zeroOffset := time.FixedZone("UTC+0", 0)
	published := record.PublishedAt.In(zeroOffset)
	record.PublishedAt = &published
	record.SystemObservedAt = record.SystemObservedAt.In(zeroOffset)
	record.SystemAsOf = record.SystemAsOf.In(zeroOffset)
	query, research := &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, err := NewImporter(query, research)
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001",
	})
	if err != nil {
		t.Fatalf("equal instants with a different zero-offset Location must be accepted: %v", err)
	}
	if research.calls != 1 {
		t.Fatalf("Research Evidence writes = %d, want 1", research.calls)
	}
}

func TestImporterAcceptsDateOnlyNewsAfterShanghaiDayEnds(t *testing.T) {
	asOf := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := validNewsRecord(asOf)
	record.PublishedAt = nil
	record.PublishedDate = "2026-11-11"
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
		t.Fatalf("previous Shanghai day should be importable: %v", err)
	}
	if research.calls != 1 || research.command.Draft.PublishedAt != nil || research.command.Draft.PublishedDate != "2026-11-11" {
		t.Fatalf("date-only publication was not preserved: calls=%d draft=%+v", research.calls, research.command.Draft)
	}

	record.PublishedDate = "2026-11-12"
	query, research = &evidenceQueryFake{record: record}, &researchPortFake{}
	importer, _ = NewImporter(query, research)
	_, err = importer.ImportEvidence(context.Background(), ImportRequest{
		CallerRef: "service:researchflow", PurposeCode: "research_analysis",
		RequestedContentLevel: "summary", SystemAsOf: asOf, NewsID: "news_001", VersionID: "version_001",
	})
	if !errors.Is(err, ErrEvidenceNotPITSafe) || research.calls != 0 {
		t.Fatalf("same-day date-only publication must be rejected, err=%v calls=%d", err, research.calls)
	}
}
