package stagecontract

import (
	"testing"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

func TestStageIdentityContractMatchesNewsAuthority(t *testing.T) {
	if SearchCandidatesStageCode != newsstage.SearchCandidatesStageCode ||
		CollectFeedsOutputType != newsstage.CollectFeedsOutputType ||
		CollectFeedsPayloadSchemaRef != newsstage.CollectFeedsPayloadSchemaRef ||
		SearchCandidatesQualitySummarySchemaRef != newsstage.SearchCandidatesQualitySummarySchemaRef {
		t.Fatal("stage identity constants drifted from news/stage authority")
	}
}
