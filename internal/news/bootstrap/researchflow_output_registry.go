package bootstrap

import (
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// newsStageOutputDescriptor declares the News Stage output contract for the module's own composition.
func newsStageOutputDescriptor(version string, includeFeed bool) stageport.OutputRegistryDescriptor {
	entries := []stageport.OutputEntry{{
		StageCode: newsstage.SearchCandidatesStageCode, OutputType: newsstage.SearchCandidatesOutputType,
		SchemaVersion:           newsstage.SearchCandidatesSchemaVersion,
		PayloadSchemaRef:        newsstage.SearchCandidatesPayloadSchemaRef,
		QualitySummarySchemaRef: newsstage.SearchCandidatesQualitySummarySchemaRef,
		PayloadValidator:        stageport.PayloadValidator(newsstage.ValidatePayloadJSON),
		QualitySummaryValidator: stageport.PayloadValidator(newsstage.ValidateQualitySummaryJSON),
	}}
	if includeFeed {
		entries = append(entries, stageport.OutputEntry{
			StageCode: newsstage.CollectFeedsStageCode, OutputType: newsstage.CollectFeedsOutputType,
			SchemaVersion:           newsstage.CollectFeedsSchemaVersion,
			PayloadSchemaRef:        newsstage.CollectFeedsPayloadSchemaRef,
			QualitySummarySchemaRef: newsstage.CollectFeedsQualitySummarySchemaRef,
			PayloadValidator:        stageport.PayloadValidator(newsstage.ValidateFeedCollectionPayload),
			QualitySummaryValidator: stageport.PayloadValidator(newsstage.ValidateFeedCollectionQualitySummary),
		})
	}
	return stageport.OutputRegistryDescriptor{Version: version, Entries: entries}
}
