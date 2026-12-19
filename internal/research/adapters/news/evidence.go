// Package news adapts the public News Evidence Query Port to Research.
package news

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
)

var (
	ErrInvalidRequest        = errors.New("research news evidence request is invalid")
	ErrEvidenceNotPITSafe    = errors.New("news evidence is not eligible for strict PIT")
	ErrEvidenceNotAuthorized = errors.New("news evidence is not currently authorized")
	ErrEvidenceMapping       = errors.New("news evidence cannot be mapped to Research")
)

type ImportRequest struct {
	CallerRef             string
	PurposeCode           string
	RequestedContentLevel string
	SystemAsOf            time.Time
	NewsID                string
	// VersionID is optional. Empty means "the PIT-visible version at SystemAsOf",
	// which is resolved by News and then asserted against the returned record.
	VersionID string
	// AvailabilityMode mirrors the News read mode. Empty is strict: Evidence
	// whose availability time cannot be verified is refused. "degraded" imports
	// it with an explicit unverified limitation instead.
	AvailabilityMode string
	// IdempotencyKey 用于同一 Run/News 身份的导入重试复用 Evidence。
	IdempotencyKey string
}

// EvidenceQuery is the single-item News read the Research adapter needs. It is
// deliberately narrower than the full News query port: importing or
// re-authorizing one Evidence must never require the cursor-signed page API.
type EvidenceQuery interface {
	GetEvidence(context.Context, newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error)
}

type Importer struct {
	query    EvidenceQuery
	research researchapp.Port
}

func NewImporter(query EvidenceQuery, research researchapp.Port) (*Importer, error) {
	if query == nil || research == nil {
		return nil, ErrInvalidRequest
	}
	return &Importer{query: query, research: research}, nil
}

// ImportEvidence 先通过 News 的正式读取入口取得当前授权的精确版本，再映射成 Research Evidence。
// Research 不直接访问 News 数据表，也不复制新闻正文；这里登记的是来源身份、时间、质量和内容指纹。
func (i *Importer) ImportEvidence(ctx context.Context, request ImportRequest) (researchapp.EvidenceRecord, error) {
	if i == nil || i.query == nil || i.research == nil || ctx == nil ||
		strings.TrimSpace(request.CallerRef) == "" || !validPurpose(request.PurposeCode) ||
		!validContentLevel(request.RequestedContentLevel) || request.SystemAsOf.IsZero() ||
		!isUTC(request.SystemAsOf) || strings.TrimSpace(request.NewsID) == "" ||
		strings.TrimSpace(request.VersionID) != request.VersionID ||
		(request.AvailabilityMode != "" && request.AvailabilityMode != newscontract.AvailabilityModeDegraded) {
		return researchapp.EvidenceRecord{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	record, err := i.query.GetEvidence(ctx, newscontract.GetEvidenceRequest{
		CallerRef:             request.CallerRef,
		PurposeCode:           newscontract.EvidencePurposeCode(request.PurposeCode),
		RequestedContentLevel: newscontract.EvidenceContentLevel(request.RequestedContentLevel),
		SystemAsOf:            request.SystemAsOf,
		NewsID:                request.NewsID,
		VersionID:             request.VersionID,
		AvailabilityMode:      request.AvailabilityMode,
	})
	if err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	if err := ctx.Err(); err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	draft, err := mapNewsEvidence(record, request)
	if err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	return i.research.AddEvidence(ctx, researchapp.AddEvidenceCommand{
		CallerRef: request.CallerRef, PurposeCode: request.PurposeCode,
		IdempotencyKey: request.IdempotencyKey, Draft: draft,
	})
}

// Authorizer rechecks current News policy authorization for every Research Evidence read/write.
type Authorizer struct {
	query EvidenceQuery
}

func NewAuthorizer(query EvidenceQuery) (*Authorizer, error) {
	if query == nil {
		return nil, ErrInvalidRequest
	}
	return &Authorizer{query: query}, nil
}

// AuthorizeEvidence 在 Research 每次读取/写入 Evidence 时回到 News 复核当前权限。
// 除了检查 News 是否仍授权，还逐项比较来源版本、来源引用、内容级别和 PIT 时间，防止引用被替换。
func (a *Authorizer) AuthorizeEvidence(ctx context.Context, callerRef string, purpose researchevidence.PurposeCode, value researchevidence.Evidence) error {
	if a == nil || a.query == nil || ctx == nil || strings.TrimSpace(callerRef) == "" ||
		value.SourceOwner != researchevidence.SourceNews || value.SourceVersion == nil || value.SourceLocator == nil ||
		!validPurpose(string(purpose)) || !validContentLevel(string(value.ContentLevel)) {
		return researchapp.NewAuthorizationError(researchapp.AuthorizationInternal, ErrInvalidRequest)
	}
	if err := ctx.Err(); err != nil {
		return researchapp.NewAuthorizationError(researchapp.AuthorizationTimeout, err)
	}
	// Stored Evidence that carries no availability time can only be re-authorized
	// in the explicit degraded mode; verified Evidence keeps the strict read.
	availabilityMode := newscontract.AvailabilityModeStrict
	if value.AvailableAt == nil {
		availabilityMode = newscontract.AvailabilityModeDegraded
	}
	record, err := a.query.GetEvidence(ctx, newscontract.GetEvidenceRequest{
		CallerRef:             callerRef,
		PurposeCode:           newscontract.EvidencePurposeCode(purpose),
		RequestedContentLevel: newscontract.EvidenceContentLevel(value.ContentLevel),
		SystemAsOf:            value.SystemAsOf,
		NewsID:                *value.SourceLocator,
		VersionID:             *value.SourceVersion,
		AvailabilityMode:      availabilityMode,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return researchapp.NewAuthorizationError(researchapp.AuthorizationTimeout, err)
		case errors.Is(err, context.Canceled), errors.Is(err, newscontract.ErrEvidenceAuthorizationUnavailable):
			return researchapp.NewAuthorizationError(researchapp.AuthorizationUnavailable, err)
		case errors.Is(err, newscontract.ErrEvidencePITNotFound), errors.Is(err, newscontract.ErrEvidenceAuthorizationDenied):
			return researchapp.NewAuthorizationError(researchapp.AuthorizationDenied, err)
		default:
			return researchapp.NewAuthorizationError(researchapp.AuthorizationInternal, err)
		}
	}
	if record.NewsID != *value.SourceLocator || record.SourceRef != value.SourceRef || record.VersionID != *value.SourceVersion ||
		!sameOptionalNewsString(record.ProviderRef, value.DiscoveryProvider) ||
		!sameOptionalNewsString(record.PublisherName, value.PublisherName) ||
		!sameOptionalNewsString(record.PublisherDomain, value.PublisherDomain) ||
		record.SystemAsOf.IsZero() || !record.SystemAsOf.Equal(value.SystemAsOf) ||
		record.SystemObservedAt.IsZero() || !record.SystemObservedAt.Equal(value.SystemObservedAt) ||
		string(record.ContentLevel) != string(value.ContentLevel) {
		return researchapp.NewAuthorizationError(researchapp.AuthorizationDenied, ErrEvidenceNotAuthorized)
	}
	if value.AvailableAt == nil {
		// Unknown availability must stay unknown on both sides and must be
		// explicitly marked unverified by News; it never silently becomes verified.
		if record.AvailableAt != nil || record.AvailabilityStatus != newscontract.AvailabilityUnverified {
			return researchapp.NewAuthorizationError(researchapp.AuthorizationDenied, ErrEvidenceNotAuthorized)
		}
	} else if record.AvailableAt == nil ||
		record.AvailabilityStatus == newscontract.AvailabilityUnverified ||
		record.AvailableAt.Nanosecond() != 0 || value.AvailableAt.Nanosecond() != 0 ||
		record.AvailableAt.After(record.SystemAsOf) || value.AvailableAt.After(value.SystemAsOf) ||
		!record.AvailableAt.Equal(*value.AvailableAt) {
		return researchapp.NewAuthorizationError(researchapp.AuthorizationDenied, ErrEvidenceNotAuthorized)
	}
	return nil
}

func mapNewsEvidence(record newscontract.ResearchEvidenceRecord, request ImportRequest) (researchapp.EvidenceDraft, error) {
	if record.NewsID != request.NewsID || record.VersionID == "" ||
		(request.VersionID != "" && record.VersionID != request.VersionID) ||
		record.VersionNo < 1 || record.SourceRef == "" ||
		len(record.ContentFingerprint) != 64 || strings.ToLower(record.ContentFingerprint) != record.ContentFingerprint {
		return researchapp.EvidenceDraft{}, ErrEvidenceMapping
	}
	if _, err := hex.DecodeString(record.ContentFingerprint); err != nil {
		return researchapp.EvidenceDraft{}, ErrEvidenceMapping
	}
	// SystemObservedAt 是采集审计时间，晚于研究截止点不代表来源业务时间晚于截止点。
	if record.SystemAsOf.IsZero() || !isUTC(record.SystemAsOf) ||
		!record.SystemAsOf.Equal(request.SystemAsOf) ||
		record.SystemObservedAt.IsZero() || !isUTC(record.SystemObservedAt) {
		return researchapp.EvidenceDraft{}, ErrEvidenceNotPITSafe
	}
	switch {
	case record.AvailableAt == nil:
		// Only the explicit degraded mode may import an unverified availability
		// time, and the News record must say so itself. Research then keeps the
		// Evidence strictly non-PIT-verified through a limitation.
		if request.AvailabilityMode != newscontract.AvailabilityModeDegraded ||
			record.AvailabilityStatus != newscontract.AvailabilityUnverified {
			return researchapp.EvidenceDraft{}, ErrEvidenceNotPITSafe
		}
	case record.AvailableAt.IsZero() || !isUTC(*record.AvailableAt) || record.AvailableAt.Nanosecond() != 0 ||
		record.AvailableAt.After(request.SystemAsOf):
		return researchapp.EvidenceDraft{}, ErrEvidenceNotPITSafe
	}
	if record.PublishedAt != nil && (record.PublishedAt.IsZero() || !isUTC(*record.PublishedAt)) {
		return researchapp.EvidenceDraft{}, ErrEvidenceMapping
	}
	if !validContentLevel(string(record.ContentLevel)) ||
		contentLevelRank(string(record.ContentLevel)) > contentLevelRank(request.RequestedContentLevel) {
		return researchapp.EvidenceDraft{}, ErrEvidenceMapping
	}

	version := record.VersionID
	locator := record.NewsID
	limitations := []string{}
	if len(record.RelationRefs) == 0 {
		limitations = append(limitations, "news_subject_refs_not_provided")
	}
	if record.AvailableAt == nil {
		limitations = append(limitations, "news_available_at_unverified")
	}
	quality := mapNewsQuality(record.QualityStatus, record.BusinessQualityStatus)
	if quality == researchevidence.QualityDegraded {
		limitations = append(limitations, "news_source_quality_degraded_or_stale")
	}
	return researchapp.EvidenceDraft{
		EvidenceType:      string(researchevidence.TypeReportedFact),
		SourceOwner:       string(researchevidence.SourceNews),
		SourceRef:         record.SourceRef,
		DiscoveryProvider: cloneOptionalNewsString(record.ProviderRef),
		PublisherName:     cloneOptionalNewsString(record.PublisherName),
		PublisherDomain:   cloneOptionalNewsString(record.PublisherDomain),
		SourceVersion:     &version,
		SourceLocator:     &locator,
		DerivedFromRefs:   []string{},
		ClaimRef:          nil,
		SubjectRefs:       append([]string{}, record.RelationRefs...),
		PublishedAt:       cloneTime(record.PublishedAt),
		AvailableAt:       cloneTime(record.AvailableAt),
		SystemObservedAt:  record.SystemObservedAt.UTC(),
		SystemAsOf:        request.SystemAsOf.UTC(),
		Stance:            string(researchevidence.StanceNeutral),
		QualityStatus:     string(quality),
		ContentLevel:      string(record.ContentLevel),
		Limitations:       limitations,
	}, nil
}

func mapNewsQuality(quality newscontract.EvidenceQualityStatus, business newscontract.EvidenceBusinessQualityStatus) researchevidence.QualityStatus {
	switch {
	case quality == newscontract.EvidenceQualityInvalid || business == newscontract.EvidenceBusinessQualityInvalid:
		return researchevidence.QualityInvalid
	case quality == newscontract.EvidenceQualityUnknown || business == newscontract.EvidenceBusinessQualityUnknown:
		return researchevidence.QualityUnknown
	case quality == newscontract.EvidenceQualityDegraded || quality == newscontract.EvidenceQualityStale ||
		business == newscontract.EvidenceBusinessQualityDegraded:
		return researchevidence.QualityDegraded
	case quality == newscontract.EvidenceQualityValid && business == newscontract.EvidenceBusinessQualityValid:
		return researchevidence.QualityValid
	default:
		return researchevidence.QualityUnknown
	}
}

func validPurpose(value string) bool {
	switch value {
	case string(newscontract.EvidencePurposeResearchAnalysis), string(newscontract.EvidencePurposeRiskReview), string(newscontract.EvidencePurposeUserDisplay):
		return true
	default:
		return false
	}
}

func validContentLevel(value string) bool {
	switch value {
	case string(newscontract.EvidenceContentMetadata), string(newscontract.EvidenceContentSummary),
		string(newscontract.EvidenceContentSnippet), string(newscontract.EvidenceContentFull):
		return true
	default:
		return false
	}
}

func contentLevelRank(value string) int {
	switch value {
	case string(newscontract.EvidenceContentMetadata):
		return 1
	case string(newscontract.EvidenceContentSummary):
		return 2
	case string(newscontract.EvidenceContentSnippet):
		return 3
	case string(newscontract.EvidenceContentFull):
		return 4
	default:
		return 0
	}
}

func isUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0 && value.Location() == time.UTC
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	clone := value.UTC()
	return &clone
}

var _ researchapp.EvidenceAuthorizer = (*Authorizer)(nil)

func cloneOptionalNewsString(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func sameOptionalNewsString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
