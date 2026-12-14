package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// evidenceAssociationOutputEntries returns only the News Stage outputs that
// carry persisted Evidence identities. Search candidates are intentionally excluded.
func evidenceAssociationOutputEntries() []stageport.OutputEntry {
	descriptor := newsStageOutputDescriptor(NewsFeedStageOutputRegistryVersion, true)
	entries := make([]stageport.OutputEntry, 0, 2)
	for _, entry := range descriptor.Entries {
		if entry.StageCode == NewsPrepareEvidenceStageCode || entry.StageCode == NewsFeedStageCode {
			entries = append(entries, entry)
		}
	}
	return entries
}

// extractEvidenceIDs extracts the frozen News IDs prepared before Run creation.
// The caller must first validate the payload with the returned OutputEntry validator.
func extractEvidenceIDs(stageCode string, raw json.RawMessage) ([]string, error) {
	switch stageCode {
	case NewsPrepareEvidenceStageCode:
		var output newsstage.PreparedEvidenceOutput
		if err := json.Unmarshal(raw, &output); err != nil {
			return nil, fmt.Errorf("decode News Prepare Evidence association output: %w", err)
		}
		if output.NewsIDs == nil {
			return nil, errors.New("News Prepare Evidence output produced an invalid nil identity list")
		}
		return append([]string{}, output.NewsIDs...), nil
	case NewsFeedStageCode:
		var output newsstage.FeedCollectionOutput
		if err := json.Unmarshal(raw, &output); err != nil {
			return nil, fmt.Errorf("decode News Feed association output: %w", err)
		}
		ids := make([]string, 0)
		for _, source := range output.Sources {
			if source.Status == "success" {
				ids = append(ids, source.NewsIDs...)
			}
		}
		return ids, nil
	default:
		return nil, fmt.Errorf("News Stage %q does not carry Evidence identities", stageCode)
	}
}

// NewRunEvidenceAssociationVerifier builds the News-owned Run↔Evidence verifier.
// Researchflow-specific persistence adapters are supplied by the Root through News Application ports.
func NewRunEvidenceAssociationVerifier(
	runs newscontract.RunEvidenceStageReader,
	outputs newscontract.EvidenceOutputReader,
) (newscontract.RunEvidenceAssociationVerifier, error) {
	entries := evidenceAssociationOutputEntries()
	contracts := make([]newscontract.EvidenceAssociationOutputContract, 0, len(entries))
	for _, entry := range entries {
		entry := entry
		contracts = append(contracts, newscontract.EvidenceAssociationOutputContract{
			StageCode: entry.StageCode, OutputType: entry.OutputType,
			SchemaVersion: entry.SchemaVersion, PayloadSchemaRef: entry.PayloadSchemaRef,
			QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			PayloadValidator:        entry.PayloadValidator,
			QualitySummaryValidator: entry.QualitySummaryValidator,
			ExtractEvidenceIDs: func(raw json.RawMessage) ([]string, error) {
				return extractEvidenceIDs(entry.StageCode, raw)
			},
		})
	}
	return newsapp.NewRunEvidenceAssociationVerifier(contracts, runs, outputs)
}
