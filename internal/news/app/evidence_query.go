package app

import (
	"context"
		"time"

	"example.com/stock-analysis-flow/internal/news/domain"
	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
)

// Evidence query DTOs are defined by the stable News contract package.
type (
	EvidencePurposeCode = evidencecontract.EvidencePurposeCode
	EvidenceContentLevel = evidencecontract.EvidenceContentLevel
	EvidenceBusinessQualityStatus = evidencecontract.EvidenceBusinessQualityStatus
	EvidenceQualityStatus = evidencecontract.EvidenceQualityStatus
	EvidenceRelationStatus = evidencecontract.EvidenceRelationStatus
	EvidenceQueryFilters = evidencecontract.EvidenceQueryFilters
	GetEvidenceRequest = evidencecontract.GetEvidenceRequest
	ListEvidenceRequest = evidencecontract.ListEvidenceRequest
	ResearchEvidenceRecord = evidencecontract.ResearchEvidenceRecord
	ResearchEvidencePage = evidencecontract.ResearchEvidencePage
	ResearchEvidenceQuery = evidencecontract.ResearchEvidenceQuery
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
