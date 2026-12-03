// Package evidence 定义 News Evidence 跨模块查询使用的稳定 DTO、枚举和只读 Port。
package evidence

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
)

type EvidencePurposeCode string

const (
	EvidencePurposeResearchAnalysis EvidencePurposeCode = "research_analysis"
	EvidencePurposeRiskReview       EvidencePurposeCode = "risk_review"
	EvidencePurposeUserDisplay      EvidencePurposeCode = "user_display"
)

type EvidenceContentLevel string

const (
	EvidenceContentMetadata EvidenceContentLevel = "metadata"
	EvidenceContentSummary  EvidenceContentLevel = "summary"
	EvidenceContentSnippet  EvidenceContentLevel = "snippet"
	EvidenceContentFull     EvidenceContentLevel = "full"
)

type EvidenceBusinessQualityStatus string

const (
	EvidenceBusinessQualityValid    EvidenceBusinessQualityStatus = "valid"
	EvidenceBusinessQualityDegraded EvidenceBusinessQualityStatus = "degraded"
	EvidenceBusinessQualityInvalid  EvidenceBusinessQualityStatus = "invalid"
	EvidenceBusinessQualityUnknown  EvidenceBusinessQualityStatus = "unknown"
)

type EvidenceQualityStatus string

type EvidenceRelationStatus string

const (
	EvidenceRelationNotProvided EvidenceRelationStatus = "not_provided"
	EvidenceRelationProvided    EvidenceRelationStatus = "provided"
)

const (
	EvidenceQualityValid    EvidenceQualityStatus = "valid"
	EvidenceQualityDegraded EvidenceQualityStatus = "degraded"
	EvidenceQualityStale    EvidenceQualityStatus = "stale"
	EvidenceQualityInvalid  EvidenceQualityStatus = "invalid"
	EvidenceQualityUnknown  EvidenceQualityStatus = "unknown"
)

const (
	evidenceSortVersion = "news-evidence-v1"
	evidenceCursorTTL   = 15 * time.Minute
)

var (
	ErrInvalidEvidenceQuery = errors.New("news.evidence.invalid_query")
	ErrEvidencePITNotFound  = errors.New("news.evidence.pit_not_found")
)

// EvidenceQueryFilters is a closed filter set. It deliberately has no SQL,
// field-name, URL, or caller-supplied ordering fields.
type EvidenceQueryFilters struct {
	NewsIDs         []string   `json:"news_ids,omitempty"`
	SourceRefs      []string   `json:"source_refs,omitempty"`
	PublishedAtFrom *time.Time `json:"published_at_from,omitempty"`
	PublishedAtTo   *time.Time `json:"published_at_to,omitempty"`
}

// ListEvidenceRequest is an in-process Application request. CallerRef must be
// injected from trusted call context; it must never be copied from an untrusted
// public HTTP request.
type ListEvidenceRequest struct {
	CallerRef             string                `json:"caller_ref"`
	PurposeCode           EvidencePurposeCode   `json:"purpose_code"`
	RequestedContentLevel EvidenceContentLevel  `json:"requested_content_level"`
	SystemAsOf            time.Time             `json:"system_as_of"`
	Filters               *EvidenceQueryFilters `json:"filters"`
	PageSize              int                   `json:"page_size"`
	Cursor                *string               `json:"cursor,omitempty"`
}

// GetEvidenceRequest identifies one News Item and an optional immutable
// version. CallerRef must be injected from trusted in-process context. SystemAsOf
// is mandatory even when VersionID is supplied.
type GetEvidenceRequest struct {
	CallerRef             string               `json:"caller_ref"`
	PurposeCode           EvidencePurposeCode  `json:"purpose_code"`
	RequestedContentLevel EvidenceContentLevel `json:"requested_content_level"`
	SystemAsOf            time.Time            `json:"system_as_of"`
	NewsID                string               `json:"news_id"`
	VersionID             string               `json:"version_id,omitempty"`
}

// ResearchEvidenceRecord is the stable, read-only DTO consumed by Research.
// Nullable source times remain nil when News has no verifiable evidence.
type ResearchEvidenceRecord struct {
	NewsID                string                        `json:"news_id"`
	ObservationID         string                        `json:"observation_id"`
	VersionID             string                        `json:"version_id"`
	VersionNo             int                           `json:"version_no"`
	ContentFingerprint    string                        `json:"content_fingerprint"`
	SourceRef             string                        `json:"source_ref"`
	ProviderRef           *string                       `json:"provider_ref,omitempty"`
	IdentityStatus        string                        `json:"identity_status"`
	BusinessQualityStatus EvidenceBusinessQualityStatus `json:"business_quality_status"`
	QualityStatus         EvidenceQualityStatus         `json:"quality_status"`
	Title                 *string                       `json:"title,omitempty"`
	PublisherName         *string                       `json:"publisher_name,omitempty"`
	PublisherDomain       *string                       `json:"publisher_domain,omitempty"`
	PublishedAt           *time.Time                    `json:"published_at"`
	PublishedAtRaw        *string                       `json:"published_at_raw,omitempty"`
	AvailableAt           *time.Time                    `json:"available_at"`
	SystemObservedAt      time.Time                     `json:"system_observed_at"`
	FetchedAt             *time.Time                    `json:"fetched_at,omitempty"`
	NormalizedAt          *time.Time                    `json:"normalized_at,omitempty"`
	ContentLevel          EvidenceContentLevel          `json:"content_level"`
	ContentRef            *string                       `json:"content_ref,omitempty"`
	ContentExcerpt        *string                       `json:"content_excerpt,omitempty"`
	AuthorizationRef      string                        `json:"authorization_ref"`
	AuthorizationStatus   string                        `json:"authorization_status"`
	SystemAsOf            time.Time                     `json:"system_as_of"`
	RelationStatus        EvidenceRelationStatus        `json:"relation_status"`
	RelationRefs          []string                      `json:"relation_refs"`
}

type ResearchEvidencePage struct {
	Items       []ResearchEvidenceRecord `json:"items"`
	NextCursor  *string                  `json:"next_cursor"`
	SnapshotRef string                   `json:"snapshot_ref"`
	SystemAsOf  time.Time                `json:"system_as_of"`
	Diagnostics []string                 `json:"diagnostics"`
}

func NewResearchEvidencePage(systemAsOf time.Time) ResearchEvidencePage {
	return ResearchEvidencePage{
		Items:       make([]ResearchEvidenceRecord, 0),
		Diagnostics: make([]string, 0),
		SystemAsOf:  systemAsOf.UTC(),
	}
}

// ResearchEvidenceQuery is the only cross-module read port. It never searches
// Providers or triggers source collection.
type ResearchEvidenceQuery interface {
	GetEvidence(context.Context, GetEvidenceRequest) (ResearchEvidenceRecord, error)
	ListEvidence(context.Context, ListEvidenceRequest) (ResearchEvidencePage, error)
}

