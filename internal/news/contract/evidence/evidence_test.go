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

func TestListEvidenceRequestValidatesAvailableAtWindowAgainstPITCutoff(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	cutoff := now.Add(-time.Minute)
	from := cutoff.Add(-72 * time.Hour)
	to := cutoff
	request := ListEvidenceRequest{
		CallerRef: "research", PurposeCode: EvidencePurposeResearchAnalysis,
		RequestedContentLevel: EvidenceContentMetadata, SystemAsOf: cutoff,
		Filters:  &EvidenceQueryFilters{AvailableAtFrom: &from, AvailableAtTo: &to},
		PageSize: 100,
	}
	if err := request.Validate(now); err != nil {
		t.Fatalf("valid AvailableAt window rejected: %v", err)
	}
	future := cutoff.Add(time.Second)
	request.Filters.AvailableAtTo = &future
	if err := request.Validate(now); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatalf("AvailableAtTo after system_as_of error = %v, want ErrInvalidEvidenceQuery", err)
	}
	request.Filters.AvailableAtFrom = &future
	request.Filters.AvailableAtTo = &cutoff
	if err := request.Validate(now); !errors.Is(err, ErrInvalidEvidenceQuery) {
		t.Fatalf("reversed AvailableAt window error = %v, want ErrInvalidEvidenceQuery", err)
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
