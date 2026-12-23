package bootstrap

import (
	"encoding/json"
	"testing"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
)

func TestResultAssociationOutputEntriesCoverAllQuantResultStages(t *testing.T) {
	entries := resultAssociationOutputEntries()
	if len(entries) != 4 {
		t.Fatalf("association output entry count = %d, want 4", len(entries))
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, exists := seen[entry.StageCode]; exists {
			t.Fatalf("duplicate association output entry for Stage %q", entry.StageCode)
		}
		seen[entry.StageCode] = struct{}{}
		if entry.OutputType == "" || entry.SchemaVersion == "" || entry.PayloadSchemaRef == "" ||
			entry.QualitySummarySchemaRef == "" || entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
			t.Fatalf("incomplete association output entry: %+v", entry)
		}
	}
	for _, code := range []string{
		quantstagecontract.SMA20StageCode,
		quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode,
		quantstagecontract.RiskStageCode,
	} {
		if _, ok := seen[code]; !ok {
			t.Fatalf("Quant result-bearing Stage %q has no association output entry", code)
		}
	}
}

func TestExtractResultIDsUsesStageOwnedOutputDTO(t *testing.T) {
	const resultID = "quant_result:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	payload := json.RawMessage(`{"result_id":"` + resultID + `"}`)
	factorPayload, err := json.Marshal(quantstage.FactorBatchOutput{
		SchemaVersion: quantstage.FactorBatchSchemaVersion,
		Results:       []quantstage.FactorOutput{{ResultID: resultID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stageCode := range []string{
		quantstagecontract.SMA20StageCode,
		quantstagecontract.FactorStageCode,
		quantstagecontract.TrendStageCode,
		quantstagecontract.RiskStageCode,
	} {
		stagePayload := payload
		if stageCode == quantstagecontract.FactorStageCode {
			stagePayload = factorPayload
		}
		got, err := extractResultIDs(stageCode, stagePayload)
		if err != nil {
			t.Fatalf("extractResultIDs(%q): %v", stageCode, err)
		}
		if len(got) != 1 || got[0] != resultID {
			t.Fatalf("extractResultIDs(%q) = %v, want [%q]", stageCode, got, resultID)
		}
	}
}

func TestExtractResultIDsRejectsUnknownStageAndMalformedPayload(t *testing.T) {
	if _, err := extractResultIDs("news.search", json.RawMessage(`{"result_id":"x"}`)); err == nil {
		t.Fatal("unknown Stage code was accepted")
	}
	if _, err := extractResultIDs(quantstagecontract.SMA20StageCode, json.RawMessage(`{`)); err == nil {
		t.Fatal("malformed Quant payload was accepted")
	}
	if _, err := extractResultIDs(quantstagecontract.SMA20StageCode, nil); err == nil {
		t.Fatal("empty Quant payload was accepted")
	}
}
