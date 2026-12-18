// Package evidence 定义 News Evidence 跨模块查询使用的稳定 DTO、枚举和只读 Port。
package evidence

import (
	"context"
	"encoding/json"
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
	ErrInvalidEvidenceQuery             = errors.New("news.evidence.invalid_query")
	ErrEvidencePITNotFound              = errors.New("news.evidence.pit_not_found")
	ErrEvidenceVersionAmbiguous         = errors.New("news.evidence.version_ambiguous")
	ErrEvidenceAuthorizationUnavailable = errors.New("news.evidence.authorization_unavailable")
	ErrEvidenceAuthorizationDenied      = errors.New("news.evidence.authorization_denied")
)

var (
	ErrEvidenceAssociationNotFound    = errors.New("news.evidence.association_not_found")
	ErrEvidenceAssociationUnavailable = errors.New("news.evidence.association_unavailable")
	ErrEvidenceAssociationIntegrity   = errors.New("news.evidence.association_integrity")
)

// RunEvidenceAssociationVerifier validates that a Run's persisted outputs explicitly
// associate the requested News item before News performs its authorized read.
// It also enumerates those identities so a Run-bound consumer can materialize
// exactly the Evidence the Run actually produced, never a wider set.
type RunEvidenceAssociationVerifier interface {
	VerifyEvidenceAssociation(context.Context, string, GetEvidenceRequest) error
	ListEvidenceIdentities(context.Context, string) ([]string, error)
}

type RunEvidenceStage struct {
	RunRef            string
	Ref               string
	Code              string
	Status            string
	OutputRef         *string
	QualitySummaryRef *string
}

type RunEvidenceStageReader interface {
	GetRunEvidenceStages(context.Context, string) ([]RunEvidenceStage, error)
}

type EvidenceOutputExpectation struct {
	StageCode                 string
	OutputType                string
	SchemaVersion             string
	PayloadSchemaRef          string
	QualitySummarySchemaRef   string
	ExpectedStageRef          string
	ExpectedOutputRef         string
	ExpectedQualitySummaryRef string
	PayloadValidator          func(json.RawMessage) error
	QualitySummaryValidator   func(json.RawMessage) error
}

type EvidenceOutputResource struct {
	Content []byte
}

type EvidenceOutputReader interface {
	ReadEvidenceOutput(context.Context, string, EvidenceOutputExpectation) (EvidenceOutputResource, error)
}

type EvidenceAssociationOutputContract struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	PayloadValidator        func(json.RawMessage) error
	QualitySummaryValidator func(json.RawMessage) error
	ExtractEvidenceIDs      func(json.RawMessage) ([]string, error)
}

// EvidenceQueryFilters is a closed filter set. It deliberately has no SQL,
// field-name, URL, or caller-supplied ordering fields.
type EvidenceQueryFilters struct {
	NewsIDs         []string   `json:"news_ids,omitempty"`
	SourceRefs      []string   `json:"source_refs,omitempty"`
	PublishedAtFrom *time.Time `json:"published_at_from,omitempty"`
	PublishedAtTo   *time.Time `json:"published_at_to,omitempty"`
	AvailableAtFrom *time.Time `json:"available_at_from,omitempty"`
	AvailableAtTo   *time.Time `json:"available_at_to,omitempty"`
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

// Availability modes select how News treats Evidence whose source-verified
// availability time is unknown. The zero value is strict: such Evidence is not
// served at all. Degraded mode serves it with an explicit unverified marker so
// downstream consumers can build a degraded result instead of nothing.
const (
	AvailabilityModeStrict   = ""
	AvailabilityModeDegraded = "degraded"
)

// Availability status values carried on ResearchEvidenceRecord.
const (
	AvailabilityVerified   = "verified"
	AvailabilityUnverified = "unverified"
)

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
	AvailabilityMode      string               `json:"availability_mode,omitempty"`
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
	CanonicalURL          string                        `json:"canonical_url,omitempty"`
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
	AvailabilityStatus    string                        `json:"availability_status,omitempty"`
	SystemObservedAt      time.Time                     `json:"system_observed_at"`
	FetchedAt             *time.Time                    `json:"fetched_at,omitempty"`
	NormalizedAt          *time.Time                    `json:"normalized_at,omitempty"`
	ContentLevel          EvidenceContentLevel          `json:"content_level"`
	ContentRef            *string                       `json:"content_ref,omitempty"`
	ContentExcerpt        *string                       `json:"content_excerpt,omitempty"`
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

// EvidenceReader is the News-owned authorized single-item read Port.
type EvidenceReader interface {
	Execute(context.Context, GetEvidenceRequest) (ResearchEvidenceRecord, error)
}

// ResearchEvidenceQuery is the only cross-module read port. It never searches
// Providers or triggers source collection.
type ResearchEvidenceQuery interface {
	GetEvidence(context.Context, GetEvidenceRequest) (ResearchEvidenceRecord, error)
	ListEvidence(context.Context, ListEvidenceRequest) (ResearchEvidencePage, error)
}

func (r GetEvidenceRequest) Validate(now time.Time) error {
	if !validEvidenceCaller(r.CallerRef) ||
		!validEvidencePurpose(r.PurposeCode) ||
		!validEvidenceContentLevel(r.RequestedContentLevel) ||
		!validEvidenceTime(r.SystemAsOf, now) ||
		!validEvidenceOpaqueRef(r.NewsID) ||
		(r.VersionID != "" && !validEvidenceOpaqueRef(r.VersionID)) ||
		(r.AvailabilityMode != AvailabilityModeStrict && r.AvailabilityMode != AvailabilityModeDegraded) {
		return ErrInvalidEvidenceQuery
	}
	return nil
}

// DegradesAvailability reports whether unknown availability is served instead of
// refused. Only the explicit degraded mode widens the PIT contract.
func (r GetEvidenceRequest) DegradesAvailability() bool {
	return r.AvailabilityMode == AvailabilityModeDegraded
}

func (r ListEvidenceRequest) Validate(now time.Time) error {
	if !validEvidenceCaller(r.CallerRef) ||
		!validEvidencePurpose(r.PurposeCode) ||
		!validEvidenceContentLevel(r.RequestedContentLevel) ||
		!validEvidenceTime(r.SystemAsOf, now) ||
		r.Filters == nil ||
		r.PageSize < 1 || r.PageSize > 100 ||
		(r.Cursor != nil && (*r.Cursor == "" || len(*r.Cursor) > 4096 || hasEvidenceControl(*r.Cursor))) {
		return ErrInvalidEvidenceQuery
	}
	filters := r.Filters
	if !validEvidenceRefList(filters.NewsIDs, 100) ||
		!validEvidenceRefList(filters.SourceRefs, 50) ||
		!validEvidenceOptionalTime(filters.PublishedAtFrom) ||
		!validEvidenceOptionalTime(filters.PublishedAtTo) ||
		!orderedEvidenceTimes(filters.PublishedAtFrom, filters.PublishedAtTo) ||
		!validEvidenceOptionalTime(filters.AvailableAtFrom) ||
		!validEvidenceOptionalTime(filters.AvailableAtTo) ||
		!orderedEvidenceTimes(filters.AvailableAtFrom, filters.AvailableAtTo) ||
		(filters.AvailableAtFrom != nil && filters.AvailableAtFrom.After(r.SystemAsOf)) ||
		(filters.AvailableAtTo != nil && filters.AvailableAtTo.After(r.SystemAsOf)) {
		return ErrInvalidEvidenceQuery
	}
	return nil
}

// ValidCallerRef reports whether a trusted in-process caller reference is valid.
func ValidCallerRef(value string) bool { return validEvidenceCaller(value) }

// ValidOpaqueRef reports whether an opaque News resource reference is valid.
func ValidOpaqueRef(value string) bool { return validEvidenceOpaqueRef(value) }

// ValidPurposeCode reports whether a caller may request the given Evidence purpose.
func ValidPurposeCode(value EvidencePurposeCode) bool { return validEvidencePurpose(value) }

// ValidContentLevel reports whether the requested Evidence content level is supported.
func ValidContentLevel(value EvidenceContentLevel) bool { return validEvidenceContentLevel(value) }

// ValidUTC reports whether a timestamp carries a zero UTC offset.
func ValidUTC(value time.Time) bool { return validEvidenceUTC(value) }

func validEvidenceCaller(value string) bool {
	return validEvidenceOpaqueRef(value)
}

func validEvidenceOpaqueRef(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && len(value) <= 256 && !hasEvidenceControl(value)
}

func validEvidencePurpose(value EvidencePurposeCode) bool {
	switch value {
	case EvidencePurposeResearchAnalysis, EvidencePurposeRiskReview, EvidencePurposeUserDisplay:
		return true
	default:
		return false
	}
}

func validEvidenceContentLevel(value EvidenceContentLevel) bool {
	switch value {
	case EvidenceContentMetadata, EvidenceContentSummary, EvidenceContentSnippet, EvidenceContentFull:
		return true
	default:
		return false
	}
}

func validEvidenceRefList(values []string, maximum int) bool {
	if len(values) > maximum {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !validEvidenceOpaqueRef(value) {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func validEvidenceTime(value, now time.Time) bool {
	return !value.IsZero() && !value.After(now) && validEvidenceUTC(value)
}

func validEvidenceOptionalTime(value *time.Time) bool {
	return value == nil || (!value.IsZero() && validEvidenceUTC(*value))
}

func validEvidenceUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}

func orderedEvidenceTimes(from, to *time.Time) bool {
	return from == nil || to == nil || !from.After(*to)
}

// HasControlCharacter reports whether a string contains a Unicode control character.
func HasControlCharacter(value string) bool { return hasEvidenceControl(value) }

func hasEvidenceControl(value string) bool {
	return strings.IndexFunc(value, unicode.IsControl) >= 0
}
