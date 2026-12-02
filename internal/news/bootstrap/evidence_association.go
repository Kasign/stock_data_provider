package bootstrap

import (
	"encoding/json"

	"errors"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	"fmt"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// EvidenceAssociationOutputEntries returns only the News Stage outputs that
// carry persisted Evidence identities. Search candidates are intentionally excluded.
func EvidenceAssociationOutputEntries() []stageport.OutputEntry {
	descriptor := NewsStageOutputDescriptor(NewsFeedStageOutputRegistryVersion, true)
	for _, entry := range descriptor.Entries {
		if entry.StageCode == NewsFeedStageCode {
			return []stageport.OutputEntry{entry}
		}
	}
	return nil
}

// ExtractEvidenceIDs extracts News IDs only from successful Feed source outcomes.
// The caller must first validate the payload with the returned OutputEntry validator.
func ExtractEvidenceIDs(stageCode string, raw json.RawMessage) ([]string, error) {
	if stageCode != NewsFeedStageCode {
		return nil, fmt.Errorf("News Stage %q does not carry Evidence identities", stageCode)
	}
	var output newsstage.FeedCollectionOutput
	if err := json.Unmarshal(raw, &output); err != nil {
		return nil, fmt.Errorf("decode News Feed association output: %w", err)
	}
	ids := make([]string, 0)
	for _, source := range output.Sources {
		if source.Status != "success" {
			continue
		}
		ids = append(ids, source.NewsIDs...)
	}
	if ids == nil {
		return nil, errors.New("News Feed association output produced an invalid nil identity list")
	}
	return ids, nil
}

// NewRunEvidenceAssociationVerifier builds the News-owned Run↔Evidence verifier.
// Researchflow-specific persistence adapters are supplied by the Root through News Application ports.
func NewRunEvidenceAssociationVerifier(
	runs newsapp.RunEvidenceStageReader,
	outputs newsapp.EvidenceOutputReader,
) (newsapp.RunEvidenceAssociationVerifier, error) {
	entries := EvidenceAssociationOutputEntries()
	contracts := make([]newsapp.EvidenceAssociationOutputContract, 0, len(entries))
	for _, entry := range entries {
		entry := entry
		contracts = append(contracts, newsapp.EvidenceAssociationOutputContract{
			StageCode: entry.StageCode, OutputType: entry.OutputType,
			SchemaVersion: entry.SchemaVersion, PayloadSchemaRef: entry.PayloadSchemaRef,
			QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			PayloadValidator:        entry.PayloadValidator,
			QualitySummaryValidator: entry.QualitySummaryValidator,
			ExtractEvidenceIDs: func(raw json.RawMessage) ([]string, error) {
				return ExtractEvidenceIDs(entry.StageCode, raw)
			},
		})
	}
	return newsapp.NewRunEvidenceAssociationVerifier(contracts, runs, outputs)
}
