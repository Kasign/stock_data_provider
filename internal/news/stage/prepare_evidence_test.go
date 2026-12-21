package stage

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func validPreparedEvidenceParameters() PreparedEvidenceParameters {
	return PreparedEvidenceParameters{
		Status: "partial", NewsIDs: []string{"news_001"}, FeedNewsCount: 1,
		SearchStatus: "partial", SearchFailureCode: "provider_partial_failure",
		SearchOutcomes: []PreparedProviderOutcome{{
			ProviderCode: "brave", Status: "success", CandidateCount: 1,
			ObservedAt:   time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC),
			IngestStatus: "success", IngestedCount: 1,
		}},
		SearchCandidateCount: 1, SearchIngestedCount: 1,
		SearchIngestFailedCount: 0, Diagnostics: []string{"news_online_search_degraded"},
	}
}

func TestPrepareEvidenceAdapterReturnsFrozenIDsAndQuality(t *testing.T) {
	raw, err := json.Marshal(validPreparedEvidenceParameters())
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewPrepareEvidenceAdapter().ExecuteParameters(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if result.OutputType != PrepareEvidenceOutputType || result.SchemaVersion != PrepareEvidenceSchemaVersion {
		t.Fatalf("unexpected output contract: %+v", result)
	}
	if err := ValidatePreparedEvidencePayload(result.Payload); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePreparedEvidenceQualitySummary(result.QualitySummary); err != nil {
		t.Fatal(err)
	}
	var output PreparedEvidenceOutput
	if err := json.Unmarshal(result.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if len(output.NewsIDs) != 1 || output.NewsIDs[0] != "news_001" || output.Status != "partial" {
		t.Fatalf("prepared evidence output = %+v", output)
	}
}

func TestDecodePreparedEvidenceRejectsDuplicateIDsAndUnknownFields(t *testing.T) {
	value := validPreparedEvidenceParameters()
	value.NewsIDs = []string{"news_001", "news_001"}
	raw, _ := json.Marshal(value)
	if _, err := DecodePreparedEvidenceParameters(raw); err == nil {
		t.Fatal("duplicate News IDs were accepted")
	}
	if _, err := DecodePreparedEvidenceParameters(json.RawMessage(`{"status":"empty","unknown":true}`)); err == nil {
		t.Fatal("unknown parameter fields were accepted")
	}
}
