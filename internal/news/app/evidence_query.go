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

	evidenceSortVersion = "news-evidence-v1"
	evidenceCursorTTL   = 15 * time.Minute
)

var (
	ErrInvalidEvidenceQuery = evidence.ErrInvalidEvidenceQuery
	ErrEvidencePITNotFound  = evidence.ErrEvidencePITNotFound
	NewResearchEvidencePage = evidence.NewResearchEvidencePage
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
	SourceRef   string
	ProviderRef string
	AvailableAt *time.Time
	Observation domain.Observation
	Version     domain.NewsItemVersion
}

// EvidencePITRepository is the storage port used only by the News query Facade.
// Both the selected version and its owning Observation must be visible at T.
type EvidencePITRepository interface {
	GetEvidenceVersionAt(context.Context, GetEvidenceRequest) (EvidencePITRecord, error)
	ListEvidenceVersionsAt(context.Context, ListEvidenceRequest) ([]EvidencePITRecord, error)
}

// validEvidenceUTC is retained for validating storage-backed PIT records inside News.
func validEvidenceUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
