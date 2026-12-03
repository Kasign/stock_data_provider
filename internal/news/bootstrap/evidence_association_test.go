package bootstrap

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEvidenceAssociationOutputEntriesOnlyExposeFeedEvidenceIdentity(t *testing.T) {
	entries := evidenceAssociationOutputEntries()
	if len(entries) != 1 {
		t.Fatalf("Evidence association output entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.StageCode != NewsFeedStageCode || entry.OutputType == "" || entry.SchemaVersion == "" ||
		entry.PayloadSchemaRef == "" || entry.QualitySummarySchemaRef == "" ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		t.Fatalf("News Feed association output contract is incomplete: %+v", entry)
	}
}

func TestExtractEvidenceIDsUsesOnlySuccessfulFeedSources(t *testing.T) {
	raw := json.RawMessage(`{"sources":[
		{"source_id":"a","status":"success","news_ids":["news:0001","news:0002"]},
		{"source_id":"b","status":"failed","news_ids":["news:0003"]},
		{"source_id":"c","status":"empty","news_ids":[]}
	]}`)
	ids, err := extractEvidenceIDs(NewsFeedStageCode, raw)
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
	if _, err := extractEvidenceIDs(NewsFeedStageCode, json.RawMessage(`{`)); err == nil {
		t.Fatal("malformed Feed payload was accepted")
	}
}
