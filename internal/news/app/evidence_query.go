package app

import (
	"context"
	"time"

	"example.com/stock-analysis-flow/internal/news/contract/evidence"
	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	EvidencePurposeResearchAnalysis = evidence.EvidencePurposeResearchAnalysis
	EvidencePurposeRiskReview       = evidence.EvidencePurposeRiskReview
	EvidencePurposeUserDisplay      = evidence.EvidencePurposeUserDisplay

	EvidenceContentMetadata = evidence.EvidenceContentMetadata
	EvidenceContentSummary  = evidence.EvidenceContentSummary
	EvidenceContentSnippet  = evidence.EvidenceContentSnippet
	EvidenceContentFull     = evidence.EvidenceContentFull

	EvidenceBusinessQualityValid    = evidence.EvidenceBusinessQualityValid
	EvidenceBusinessQualityDegraded = evidence.EvidenceBusinessQualityDegraded
	EvidenceBusinessQualityInvalid  = evidence.EvidenceBusinessQualityInvalid
	EvidenceBusinessQualityUnknown  = evidence.EvidenceBusinessQualityUnknown

	EvidenceQualityValid    = evidence.EvidenceQualityValid
	EvidenceQualityDegraded = evidence.EvidenceQualityDegraded
	EvidenceQualityStale    = evidence.EvidenceQualityStale
	EvidenceQualityInvalid  = evidence.EvidenceQualityInvalid
	EvidenceQualityUnknown  = evidence.EvidenceQualityUnknown

	EvidenceRelationNotProvided = evidence.EvidenceRelationNotProvided
	EvidenceRelationProvided    = evidence.EvidenceRelationProvided

	AvailabilityModeStrict   = evidence.AvailabilityModeStrict
	AvailabilityModeDegraded = evidence.AvailabilityModeDegraded
	AvailabilityVerified     = evidence.AvailabilityVerified
	AvailabilityUnverified   = evidence.AvailabilityUnverified

	evidenceSortVersion = "news-evidence-v1"
	evidenceCursorTTL   = 15 * time.Minute
)

var (
	ErrInvalidEvidenceQuery     = evidence.ErrInvalidEvidenceQuery
	ErrEvidencePITNotFound      = evidence.ErrEvidencePITNotFound
	ErrEvidenceVersionAmbiguous = evidence.ErrEvidenceVersionAmbiguous
	NewResearchEvidencePage     = evidence.NewResearchEvidencePage
)

// Evidence query DTOs are aliases to the stable News contract definitions.
type (
	EvidencePurposeCode           = evidence.EvidencePurposeCode
	EvidenceContentLevel          = evidence.EvidenceContentLevel
	EvidenceBusinessQualityStatus = evidence.EvidenceBusinessQualityStatus
	EvidenceQualityStatus         = evidence.EvidenceQualityStatus
	EvidenceRelationStatus        = evidence.EvidenceRelationStatus
	EvidenceQueryFilters          = evidence.EvidenceQueryFilters
	GetEvidenceRequest            = evidence.GetEvidenceRequest
	ListEvidenceRequest           = evidence.ListEvidenceRequest
	ResearchEvidenceRecord        = evidence.ResearchEvidenceRecord
	ResearchEvidencePage          = evidence.ResearchEvidencePage
	ResearchEvidenceQuery         = evidence.ResearchEvidenceQuery
)

// EvidencePITRecord is an internal repository result. It must pass authorization
// before any title, summary, or content is disclosed to a cross-module caller.
type EvidencePITRecord struct {
	SourceRef    string
	CanonicalURL string
	ProviderRef  string
	AvailableAt  *time.Time
	Observation  domain.Observation
	Version      domain.NewsItemVersion
}

// EvidencePITRepository is the storage port used only by the News query Facade.
// 历史准入按具体版本的来源业务可用时间判断；Observation/Version 的观察时间只作审计。
type EvidencePITRepository interface {
	GetEvidenceVersionAt(context.Context, GetEvidenceRequest) (EvidencePITRecord, error)
	ListEvidenceVersionsAt(context.Context, ListEvidenceRequest) ([]EvidencePITRecord, error)
}

// Internal aliases keep storage/snapshot validation on the same rules as the public contract.
var (
	validEvidenceCaller       = evidence.ValidCallerRef
	validEvidenceOpaqueRef    = evidence.ValidOpaqueRef
	validEvidencePurpose      = evidence.ValidPurposeCode
	validEvidenceContentLevel = evidence.ValidContentLevel
	hasEvidenceControl        = evidence.HasControlCharacter
)

// validEvidenceUTC is retained for validating storage-backed PIT records inside News.
func validEvidenceUTC(value time.Time) bool {
	return evidence.ValidUTC(value)
}
