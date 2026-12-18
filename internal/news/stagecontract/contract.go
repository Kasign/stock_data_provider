// Package stagecontract 只定义 News 对 Researchflow 等消费者公开的 Stage 身份契约。
// Feed Adapter、Output DTO 和运行时 Validator 由 News 模块内部管理。
package stagecontract

import newsstage "example.com/stock-analysis-flow/internal/news/stage"

const (
	SearchCandidatesStageCode               = newsstage.SearchCandidatesStageCode
	SearchCandidatesOutputType              = newsstage.SearchCandidatesOutputType
	SearchCandidatesSchemaVersion           = newsstage.SearchCandidatesSchemaVersion
	SearchCandidatesPayloadSchemaRef        = newsstage.SearchCandidatesPayloadSchemaRef
	SearchCandidatesQualitySummarySchemaRef = newsstage.SearchCandidatesQualitySummarySchemaRef
	PrepareEvidenceStageCode                = newsstage.PrepareEvidenceStageCode
	PrepareEvidenceOutputType               = newsstage.PrepareEvidenceOutputType
	PrepareEvidenceSchemaVersion            = newsstage.PrepareEvidenceSchemaVersion
	PrepareEvidencePayloadSchemaRef         = newsstage.PrepareEvidencePayloadSchemaRef
	PrepareEvidenceQualitySummarySchemaRef  = newsstage.PrepareEvidenceQualitySummarySchemaRef
	CollectFeedsStageCode                   = newsstage.CollectFeedsStageCode
	CollectFeedsOutputType                  = newsstage.CollectFeedsOutputType
	CollectFeedsSchemaVersion               = newsstage.CollectFeedsSchemaVersion
	CollectFeedsPayloadSchemaRef            = newsstage.CollectFeedsPayloadSchemaRef
	CollectFeedsQualitySummarySchemaRef     = newsstage.CollectFeedsQualitySummarySchemaRef
)
