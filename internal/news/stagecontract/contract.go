// Package stagecontract 定义 News 对其他模块公开的 Stage 身份契约。
// 所有常量与校验器以 alias 方式转发到 news/stage 的冻结定义，保证单一权威。
package stagecontract

import (
	"encoding/json"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

const (
	SearchCandidatesStageCode               = newsstage.SearchCandidatesStageCode
	SearchCandidatesOutputType              = newsstage.SearchCandidatesOutputType
	SearchCandidatesSchemaVersion           = newsstage.SearchCandidatesSchemaVersion
	SearchCandidatesPayloadSchemaRef        = newsstage.SearchCandidatesPayloadSchemaRef
	SearchCandidatesQualitySummarySchemaRef = newsstage.SearchCandidatesQualitySummarySchemaRef

	CollectFeedsStageCode               = newsstage.CollectFeedsStageCode
	CollectFeedsOutputType              = newsstage.CollectFeedsOutputType
	CollectFeedsSchemaVersion           = newsstage.CollectFeedsSchemaVersion
	CollectFeedsPayloadSchemaRef        = newsstage.CollectFeedsPayloadSchemaRef
	CollectFeedsQualitySummarySchemaRef = newsstage.CollectFeedsQualitySummarySchemaRef
)

// Stage 适配器与输出的公开别名（定义仍由 news/stage 维护）。
type (
	FeedCollectionAdapter = newsstage.FeedCollectionAdapter
	FeedCollectionOutput  = newsstage.FeedCollectionOutput
)

// PayloadValidator 是 Stage 输出 Payload/QualitySummary 的公开校验函数类型。
type PayloadValidator func(json.RawMessage) error

// 校验器转发到 news/stage 的权威实现。
var (
	ValidatePayloadJSON                  = newsstage.ValidatePayloadJSON
	ValidateQualitySummaryJSON           = newsstage.ValidateQualitySummaryJSON
	ValidateFeedCollectionPayload        = newsstage.ValidateFeedCollectionPayload
	ValidateFeedCollectionQualitySummary = newsstage.ValidateFeedCollectionQualitySummary
)
