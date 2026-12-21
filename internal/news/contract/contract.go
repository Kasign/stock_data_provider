// Package contract 定义 News 对其他模块公开的配置、证据查询与关联验证契约。
// Evidence DTO 与查询 Port 由 contract/evidence 定义；News 持久化 Port 由 Bootstrap 内部封装。
package contract

import (
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
)

// 配置 DTO 与入口别名。
type (
	Config                           = newsconfig.Config
	FeedSource                       = newsconfig.FeedSource
	ProviderOutputPolicyRegistration = newsconfig.ProviderOutputPolicyRegistration
)

var Load = newsconfig.Load

// 配置环境变量常量别名。
const (
	BochaEnabledEnv              = newsconfig.BochaEnabledEnv
	BochaAPIKeyEnv               = newsconfig.BochaAPIKeyEnv
	BochaEndpointEnv             = newsconfig.BochaEndpointEnv
	TavilyEnabledEnv             = newsconfig.TavilyEnabledEnv
	TavilyAPIKeyEnv              = newsconfig.TavilyAPIKeyEnv
	TavilyEndpointEnv            = newsconfig.TavilyEndpointEnv
	BraveEnabledEnv              = newsconfig.BraveEnabledEnv
	BraveAPIKeyEnv               = newsconfig.BraveAPIKeyEnv
	BraveEndpointEnv             = newsconfig.BraveEndpointEnv
	SearXNGEnabledEnv            = newsconfig.SearXNGEnabledEnv
	SearXNGEndpointEnv           = newsconfig.SearXNGEndpointEnv
	CNINFOEnabledEnv             = newsconfig.CNINFOEnabledEnv
	CNINFOPageSizeEnv            = newsconfig.CNINFOPageSizeEnv
	CNINFOLookbackDaysEnv        = newsconfig.CNINFOLookbackDaysEnv
	CNINFOMarketsEnv             = newsconfig.CNINFOMarketsEnv
	EvidenceCursorActiveKeyIDEnv = newsconfig.EvidenceCursorActiveKeyIDEnv
	EvidenceCursorKeyRingEnv     = newsconfig.EvidenceCursorKeyRingEnv
)

// Run 新闻候选查询与正式入库 DTO。
type (
	SearchCandidate               = SearchCandidate
	SearchProviderOutcome         = SearchProviderOutcome
	SearchCandidateResult         = SearchCandidateResult
	FeedCandidate                 = FeedCandidate
	SearchProviderIngestOutcome   = SearchProviderIngestOutcome
	SearchCandidateIngestResult   = SearchCandidateIngestResult
)

// Evidence 查询请求、响应与稳定枚举。
type (
	EvidencePurposeCode           = evidencecontract.EvidencePurposeCode
	EvidenceContentLevel          = evidencecontract.EvidenceContentLevel
	EvidenceBusinessQualityStatus = evidencecontract.EvidenceBusinessQualityStatus
	EvidenceQualityStatus         = evidencecontract.EvidenceQualityStatus
	EvidenceRelationStatus        = evidencecontract.EvidenceRelationStatus
	EvidenceQueryFilters          = evidencecontract.EvidenceQueryFilters
	GetEvidenceRequest            = evidencecontract.GetEvidenceRequest
	ListEvidenceRequest           = evidencecontract.ListEvidenceRequest
	ResearchEvidenceRecord        = evidencecontract.ResearchEvidenceRecord
	ResearchEvidencePage          = evidencecontract.ResearchEvidencePage
	ResearchEvidenceQuery         = evidencecontract.ResearchEvidenceQuery
)

const (
	EvidencePurposeResearchAnalysis = evidencecontract.EvidencePurposeResearchAnalysis
	EvidencePurposeRiskReview       = evidencecontract.EvidencePurposeRiskReview
	EvidencePurposeUserDisplay      = evidencecontract.EvidencePurposeUserDisplay

	EvidenceContentMetadata = evidencecontract.EvidenceContentMetadata
	EvidenceContentSummary  = evidencecontract.EvidenceContentSummary
	EvidenceContentSnippet  = evidencecontract.EvidenceContentSnippet
	EvidenceContentFull     = evidencecontract.EvidenceContentFull

	EvidenceBusinessQualityValid    = evidencecontract.EvidenceBusinessQualityValid
	EvidenceBusinessQualityDegraded = evidencecontract.EvidenceBusinessQualityDegraded
	EvidenceBusinessQualityInvalid  = evidencecontract.EvidenceBusinessQualityInvalid
	EvidenceBusinessQualityUnknown  = evidencecontract.EvidenceBusinessQualityUnknown

	EvidenceQualityValid    = evidencecontract.EvidenceQualityValid
	EvidenceQualityDegraded = evidencecontract.EvidenceQualityDegraded
	EvidenceQualityStale    = evidencecontract.EvidenceQualityStale
	EvidenceQualityInvalid  = evidencecontract.EvidenceQualityInvalid
	EvidenceQualityUnknown  = evidencecontract.EvidenceQualityUnknown

	EvidenceRelationNotProvided = evidencecontract.EvidenceRelationNotProvided
	EvidenceRelationProvided    = evidencecontract.EvidenceRelationProvided
)

// EvidenceReader is the News-owned authorized single-item read Port.
// It exposes the Application use case behavior without exposing its concrete type.
type EvidenceReader = evidencecontract.EvidenceReader

// EvidenceAssociation contracts used by the Researchflow↔News adapter.
type (
	RunEvidenceAssociationVerifier    = evidencecontract.RunEvidenceAssociationVerifier
	RunEvidenceStage                  = evidencecontract.RunEvidenceStage
	RunEvidenceStageReader            = evidencecontract.RunEvidenceStageReader
	EvidenceOutputExpectation         = evidencecontract.EvidenceOutputExpectation
	EvidenceOutputResource            = evidencecontract.EvidenceOutputResource
	EvidenceOutputReader              = evidencecontract.EvidenceOutputReader
	EvidenceAssociationOutputContract = evidencecontract.EvidenceAssociationOutputContract
)

var (
	ErrInvalidEvidenceQuery             = evidencecontract.ErrInvalidEvidenceQuery
	ErrEvidencePITNotFound              = evidencecontract.ErrEvidencePITNotFound
	ErrEvidenceAuthorizationUnavailable = evidencecontract.ErrEvidenceAuthorizationUnavailable
	ErrEvidenceAuthorizationDenied      = evidencecontract.ErrEvidenceAuthorizationDenied
	ErrEvidenceAssociationNotFound      = evidencecontract.ErrEvidenceAssociationNotFound
	ErrEvidenceAssociationUnavailable   = evidencecontract.ErrEvidenceAssociationUnavailable
	ErrEvidenceAssociationIntegrity     = evidencecontract.ErrEvidenceAssociationIntegrity
)
