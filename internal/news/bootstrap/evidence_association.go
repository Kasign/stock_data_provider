package bootstrap

import (
	"encoding/json"
	"errors"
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
