// Package contract 定义 News 对其他模块公开的配置、证据查询、关联验证与 Repository Port。
// 跨模块 DTO 和 Port 以 alias 指向 News Application 的权威定义；消费者不直接依赖 app 包。
package contract

import (
	"context"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdiagnostics "example.com/stock-analysis-flow/internal/news/diagnostics"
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
	BochaAPIKeyEnv               = newsconfig.BochaAPIKeyEnv
	BochaEndpointEnv             = newsconfig.BochaEndpointEnv
	EvidenceCursorActiveKeyIDEnv = newsconfig.EvidenceCursorActiveKeyIDEnv
	EvidenceCursorKeyRingEnv     = newsconfig.EvidenceCursorKeyRingEnv
	FeedSourcesEnv               = newsconfig.FeedSourcesEnv
	SearXNGEndpointEnv           = newsconfig.SearXNGEndpointEnv
	TavilyAPIKeyEnv              = newsconfig.TavilyAPIKeyEnv
	TavilyEndpointEnv            = newsconfig.TavilyEndpointEnv
)

// Evidence 查询请求、响应与稳定枚举。
type (
	EvidencePurposeCode           = newsapp.EvidencePurposeCode
	EvidenceContentLevel          = newsapp.EvidenceContentLevel
	EvidenceBusinessQualityStatus = newsapp.EvidenceBusinessQualityStatus
	EvidenceQualityStatus         = newsapp.EvidenceQualityStatus
	EvidenceRelationStatus        = newsapp.EvidenceRelationStatus
	EvidenceQueryFilters          = newsapp.EvidenceQueryFilters
	GetEvidenceRequest            = newsapp.GetEvidenceRequest
	ListEvidenceRequest           = newsapp.ListEvidenceRequest
	ResearchEvidenceRecord        = newsapp.ResearchEvidenceRecord
	ResearchEvidencePage          = newsapp.ResearchEvidencePage
	ResearchEvidenceQuery         = newsapp.ResearchEvidenceQuery
)

const (
	EvidencePurposeResearchAnalysis = newsapp.EvidencePurposeResearchAnalysis
	EvidencePurposeRiskReview       = newsapp.EvidencePurposeRiskReview
	EvidencePurposeUserDisplay      = newsapp.EvidencePurposeUserDisplay

	EvidenceContentMetadata = newsapp.EvidenceContentMetadata
	EvidenceContentSummary  = newsapp.EvidenceContentSummary
	EvidenceContentSnippet  = newsapp.EvidenceContentSnippet
	EvidenceContentFull     = newsapp.EvidenceContentFull

	EvidenceBusinessQualityValid    = newsapp.EvidenceBusinessQualityValid
	EvidenceBusinessQualityDegraded = newsapp.EvidenceBusinessQualityDegraded
	EvidenceBusinessQualityInvalid  = newsapp.EvidenceBusinessQualityInvalid
	EvidenceBusinessQualityUnknown  = newsapp.EvidenceBusinessQualityUnknown

	EvidenceQualityValid    = newsapp.EvidenceQualityValid
	EvidenceQualityDegraded = newsapp.EvidenceQualityDegraded
	EvidenceQualityStale    = newsapp.EvidenceQualityStale
	EvidenceQualityInvalid  = newsapp.EvidenceQualityInvalid
	EvidenceQualityUnknown  = newsapp.EvidenceQualityUnknown

	EvidenceRelationNotProvided = newsapp.EvidenceRelationNotProvided
	EvidenceRelationProvided    = newsapp.EvidenceRelationProvided
)

// EvidenceReader is the News-owned authorized single-item read Port.
// It exposes the Application use case behavior without exposing its concrete type.
type EvidenceReader interface {
	Execute(context.Context, GetEvidenceRequest) (ResearchEvidenceRecord, error)
}

// EvidenceAssociation contracts used by the Researchflow↔News adapter.
type (
	RunEvidenceAssociationVerifier    = newsapp.RunEvidenceAssociationVerifier
	RunEvidenceStage                  = newsapp.RunEvidenceStage
	RunEvidenceStageReader            = newsapp.RunEvidenceStageReader
	EvidenceOutputExpectation         = newsapp.EvidenceOutputExpectation
	EvidenceOutputResource            = newsapp.EvidenceOutputResource
	EvidenceOutputReader              = newsapp.EvidenceOutputReader
	EvidenceAssociationOutputContract = newsapp.EvidenceAssociationOutputContract
)

var (
	ErrInvalidEvidenceQuery             = newsapp.ErrInvalidEvidenceQuery
	ErrEvidencePITNotFound              = newsapp.ErrEvidencePITNotFound
	ErrEvidenceAuthorizationUnavailable = newsapp.ErrEvidenceAuthorizationUnavailable
	ErrEvidenceAssociationNotFound      = newsapp.ErrEvidenceAssociationNotFound
	ErrEvidenceAssociationUnavailable   = newsapp.ErrEvidenceAssociationUnavailable
	ErrEvidenceAssociationIntegrity     = newsapp.ErrEvidenceAssociationIntegrity
)

// RetentionRepository is the narrow port required by News retention cleanup.
type RetentionRepository interface {
	newsapp.ObservationRetentionRepository
	newsapp.EvidenceSnapshotRetentionRepository
}

// Repository is the shared News-owned persistence capability used by News Bootstrap
// to assemble Feed, Evidence, policy, retention and diagnostics use cases.
type Repository interface {
	newsapp.IdentityRepository
	newsapp.EvidencePITRepository
	newsapp.AuthorizationSnapshotRepository
	newsapp.EvidenceAtomicContentRepository
	newsapp.CurrentNewsAuthorizationPolicyResolver
	newsapp.CurrentSourceCollectionPolicyResolver
	newsapp.AvailabilityDecisionStore
	newsapp.AvailabilityEvidenceBindingResolver
	RetentionRepository
	newsapp.EvidenceSnapshotRepository
	newsapp.NewsPolicyVersionWriter
	newsapp.ConditionalNewsPolicyVersionWriter
	newsdiagnostics.StorageProbe
	newsdiagnostics.ObservationRetentionProbe
}

// 诊断检查入口别名。
var (
	ParserChecks              = newsdiagnostics.ParserChecks
	ProviderConfigChecks      = newsdiagnostics.ProviderConfigChecks
	StorageChecks             = newsdiagnostics.StorageChecks
	ObservationRetentionCheck = newsdiagnostics.ObservationRetentionCheck
)

type (
	ObservationRetentionProbe = newsdiagnostics.ObservationRetentionProbe
	StorageProbe              = newsdiagnostics.StorageProbe
)

type DiagnosticsRepository interface {
	StorageProbe
	ObservationRetentionProbe
	newsapp.CurrentSourceCollectionPolicyResolver
}
