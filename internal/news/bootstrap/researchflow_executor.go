package bootstrap

import (
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	NewsSearchStageOutputRegistryVersion = "1.0.0"
	NewsFeedStageOutputRegistryVersion   = "1.2.0"
	NewsSearchStageCode                  = newsstage.SearchCandidatesStageCode
	NewsFeedStageCode                    = newsstage.CollectFeedsStageCode
	NewsFeedConfiguredSourcesRef         = stageport.NewsFeedConfiguredSourcesRef
)
