package bootstrap

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEvidenceAssociationOutputEntriesExposePreparedEvidenceIdentity(t *testing.T) {
	entries := evidenceAssociationOutputEntries()
	if len(entries) != 2 {
		t.Fatalf("Evidence association output entries = %d, want prepared evidence and independent Feed", len(entries))
	}
	foundPrepared, foundFeed := false, false
	for _, entry := range entries {
		if entry.OutputType == "" || entry.SchemaVersion == "" || entry.PayloadSchemaRef == "" ||
			entry.QualitySummarySchemaRef == "" || entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
			t.Fatalf("News evidence association output contract is incomplete: %+v", entry)
		}
		switch entry.StageCode {
		case NewsPrepareEvidenceStageCode:
			foundPrepared = true
		case NewsFeedStageCode:
			foundFeed = true
		}
	}
	if !foundPrepared || !foundFeed {
		t.Fatalf("prepared evidence and independent Feed outputs must both be associated: %+v", entries)
	}
}

func TestExtractEvidenceIDsUsesPreparedNewsIDs(t *testing.T) {
	raw := json.RawMessage(`{"status":"success","news_ids":["news:0001","news:0002"],"feed_news_count":1,"search_status":"success","search_failure_code":"","search_outcomes":[],"search_candidate_count":2,"search_ingested_count":2,"search_ingest_failed_count":0,"diagnostics":[]}`)
	ids, err := extractEvidenceIDs(NewsPrepareEvidenceStageCode, raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"news:0001", "news:0002"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("extractEvidenceIDs() = %v, want %v", ids, want)
	}
}

func TestExtractEvidenceIDsRejectsUnsupportedStageAndMalformedPayload(t *testing.T) {
	if _, err := extractEvidenceIDs(NewsSearchStageCode, json.RawMessage(`{"sources":[]}`)); err == nil {
		t.Fatal("News Search was accepted as an Evidence-bearing Stage")
	}
	if _, err := extractEvidenceIDs(NewsPrepareEvidenceStageCode, json.RawMessage(`{`)); err == nil {
		t.Fatal("malformed prepared evidence payload was accepted")
	}
}

func TestExtractEvidenceIDsStillSupportsIndependentFeedWorkflow(t *testing.T) {
	raw := json.RawMessage(`{"sources":[
		{"source_id":"feed-a","status":"success","news_ids":["news:feed-1"]},
		{"source_id":"feed-b","status":"failed","news_ids":["news:feed-2"]}
	]}`)
	ids, err := extractEvidenceIDs(NewsFeedStageCode, raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"news:feed-1"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("Feed workflow evidence IDs = %v, want %v", ids, want)
	}
}
