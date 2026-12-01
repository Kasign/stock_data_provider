package stagecontract

import (
	"testing"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

func TestStageContractAliasesMatchAuthority(t *testing.T) {
	if SearchCandidatesStageCode != newsstage.SearchCandidatesStageCode ||
		CollectFeedsOutputType != newsstage.CollectFeedsOutputType ||
		CollectFeedsPayloadSchemaRef != newsstage.CollectFeedsPayloadSchemaRef ||
		SearchCandidatesQualitySummarySchemaRef != newsstage.SearchCandidatesQualitySummarySchemaRef {
		t.Fatal("stage identity constants drifted from news/stage authority")
	}
}

func TestStageValidatorsArePresent(t *testing.T) {
	if ValidatePayloadJSON == nil || ValidateQualitySummaryJSON == nil ||
		ValidateFeedCollectionPayload == nil || ValidateFeedCollectionQualitySummary == nil {
		t.Fatal("all validator aliases must be non-nil")
	}
}
