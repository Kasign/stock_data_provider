// Package contract 定义 News 对其他模块公开的配置、证据查询、关联验证与 Repository Port。
// Evidence DTO 与查询 Port 由 contract/evidence 定义；其余 Application Port 通过 alias 对外发布。
package contract

import (
	"context"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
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
	ErrEvidenceAuthorizationUnavailable = newsapp.ErrEvidenceAuthorizationUnavailable
	ErrEvidenceAssociationNotFound      = evidencecontract.ErrEvidenceAssociationNotFound
	ErrEvidenceAssociationUnavailable   = evidencecontract.ErrEvidenceAssociationUnavailable
	ErrEvidenceAssociationIntegrity     = evidencecontract.ErrEvidenceAssociationIntegrity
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
