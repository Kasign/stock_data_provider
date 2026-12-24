package evidence

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestListEvidenceRequestValidate(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	request := ListEvidenceRequest{
		CallerRef:             "research",
		PurposeCode:           EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentSummary,
		SystemAsOf:            now.Add(-time.Minute),
		Filters: &EvidenceQueryFilters{
			NewsIDs:    []string{"news-1"},
			SourceRefs: []string{"source-1"},
		},
		PageSize: 20,
	}
	if err := request.Validate(now); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	request.Filters.NewsIDs = []string{"news-1", "news-1"}
	if err := request.Validate(now); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatalf("duplicate News IDs error = %v, want ErrInvalidEvidenceQuery", err)
	}
}

func TestListEvidenceRequestValidatesPublishedAtWindowAgainstPITCutoff(t *testing.T) {
	cutoff := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	from, to := cutoff.Add(-time.Hour), cutoff
	request := ListEvidenceRequest{CallerRef: "research", PurposeCode: EvidencePurposeResearchAnalysis, RequestedContentLevel: EvidenceContentSummary, SystemAsOf: cutoff, Filters: &EvidenceQueryFilters{}, PageSize: 10}
	request.Filters = &EvidenceQueryFilters{PublishedAtFrom: &from, PublishedAtTo: &to}
	if err := request.Validate(cutoff.Add(time.Hour)); err != nil {
		t.Fatalf("valid PublishedAt window rejected: %v", err)
	}
	future := cutoff.Add(time.Second)
	request.Filters.PublishedAtTo = &future
	if err := request.Validate(cutoff.Add(time.Hour)); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatal("PublishedAtTo after system_as_of must be rejected")
	}
	request.Filters.PublishedAtTo = nil
	request.Filters.PublishedAtFrom = &future
	if err := request.Validate(cutoff.Add(time.Hour)); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatal("PublishedAtFrom after system_as_of must be rejected")
	}
}

func TestGetEvidenceRequestRequiresTrustedCallerAndKnowledgeTime(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	request := GetEvidenceRequest{
		CallerRef:             "research",
		PurposeCode:           EvidencePurposeRiskReview,
		RequestedContentLevel: EvidenceContentMetadata,
		SystemAsOf:            now,
		NewsID:                "news-1",
		VersionID:             "version-1",
	}
	if err := request.Validate(now); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	request.CallerRef = ""
	if err := request.Validate(now); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatalf("missing caller error = %v, want ErrInvalidEvidenceQuery", err)
	}
}

func TestGetEvidenceRequestAllowsTradeDateCutoffAfterSystemAsOf(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	// 当天收盘后立即运行时，TradeDate 的日末可能晚于 Run 实际创建时点。
	publishedAtTo := systemAsOf.Add(12 * time.Hour)
	request := GetEvidenceRequest{
		CallerRef:             "research",
		PurposeCode:           EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentSummary,
		SystemAsOf:            systemAsOf,
		PublishedAtTo:         &publishedAtTo,
		NewsID:                "news-1",
	}
	if err := request.Validate(systemAsOf); err != nil {
		t.Fatalf("future business cutoff should be capped by SystemAsOf, not rejected: %v", err)
	}
}

func TestResearchEvidencePageInitializesEmptyCollections(t *testing.T) {
	encoded, err := json.Marshal(NewResearchEvidencePage(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded["items"]) != "[]" || string(decoded["diagnostics"]) != "[]" {
		t.Fatalf("empty collections must serialize as []: %s", encoded)
	}
}

func TestEvidenceRequestsAcceptRunCutoffAheadOfApplicationClock(t *testing.T) {
	applicationNow := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	runCutoff := applicationNow.Add(time.Second)
	getRequest := GetEvidenceRequest{
		CallerRef: "research", PurposeCode: EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentSummary, SystemAsOf: runCutoff,
		PublishedAtTo: &runCutoff, NewsID: "news-1",
	}
	if err := getRequest.Validate(applicationNow); err != nil {
		t.Fatalf("GetEvidence must accept the Run's frozen database cutoff: %v", err)
	}
	listRequest := ListEvidenceRequest{
		CallerRef: "research", PurposeCode: EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentSummary, SystemAsOf: runCutoff,
		Filters: &EvidenceQueryFilters{PublishedAtTo: &runCutoff}, PageSize: 10,
	}
	if err := listRequest.Validate(applicationNow); err != nil {
		t.Fatalf("ListEvidence must accept the Run's frozen database cutoff: %v", err)
	}
}
