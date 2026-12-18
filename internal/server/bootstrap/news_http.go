package bootstrap

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

// newsEvidenceHTTPHandler exposes the Owner-only, read-only News Evidence query
// surface described by DEC-PLAT-002-082. It never searches Providers, never
// collects sources, and never accepts a client-supplied CallerRef, PurposeCode
// or SystemAsOf: those are trusted in-process context injected by this handler.
type newsEvidenceHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	// evidence is the single cross-module read Port assembled by News. It may be
	// nil when the optional cursor signing key ring is not configured, in which
	// case the list route is not registered (fail-closed) while the single-item
	// route remains available through its own reader.
	evidence newscontract.ResearchEvidenceQuery
	// getEvidence is assembled independently of the cursor key ring so the
	// single-item route stays available even when pagination is not configured.
	getEvidence newscontract.EvidenceReader
}

// newNewsEvidenceHTTPHandler assembles the News Evidence HTTP surface from the
// Owner Session authenticator and the News-owned read Ports. It returns a handler
// only when at least the single-item reader is available; otherwise it returns
// nil so the composition root can skip registration entirely.
func newNewsEvidenceHTTPHandler(
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	evidence newscontract.ResearchEvidenceQuery,
	getEvidence newscontract.EvidenceReader,
) (http.Handler, error) {
	if authenticator == nil || cookieName == "" {
		return nil, errors.New("Owner Session authenticator and cookie name are required for News Evidence HTTP")
	}
	if getEvidence == nil {
		return nil, errors.New("News Evidence single-item reader is required")
	}
	handler := &newsEvidenceHTTPHandler{
		authenticator: authenticator,
		cookieName:    cookieName,
		evidence:      evidence,
		getEvidence:   getEvidence,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/owner/news/evidence/{news_id}", handler.get)
	if evidence != nil {
		mux.HandleFunc("POST /api/v1/owner/news/evidence", handler.list)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authenticated, ok := handler.authenticate(w, r)
		if !ok {
			return
		}
		mux.ServeHTTP(w, authenticated)
	}), nil
}

func (h *newsEvidenceHTTPHandler) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(r.Header.Values("Authorization")) > 0 {
		status, code := http.StatusUnauthorized, "server.session_unauthenticated"
		if hasCookie(r, h.cookieName) {
			status, code = http.StatusBadRequest, "server.ambiguous_authentication"
		}
		writePublicError(w, r, status, publicError{
			Class: "unauthenticated", Code: code,
			Message: "News Evidence API requires Owner Session authentication only",
		})
		return nil, false
	}
	authenticated, cookie, err := h.authenticator.Authenticate(r)
	if err != nil {
		if !writePlatformFault(w, r, err) {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.session_authentication_failed",
				Message: "authentication is unavailable",
			})
		}
		return nil, false
	}
	if authenticated == nil {
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.session_authentication_failed",
			Message: "authentication is unavailable",
		})
		return nil, false
	}
	principal, ok := platformsecurity.PrincipalFromContextValue(authenticated.Context())
	if !ok || principal.Kind != platformsecurity.IdentityOwner ||
		principal.AuthMethod != platformsecurity.AuthMethodOwnerSession || principal.Subject != "owner" {
		writePublicError(w, r, http.StatusForbidden, publicError{
			Class: "forbidden", Code: "server.news_owner_session_required",
			Message: "News Evidence API requires a verified Owner Session",
		})
		return nil, false
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	return authenticated, true
}

// get serves one immutable News Evidence item identified by its NewsID. The
// trusted caller context is injected here; the client supplies only the path
// segment news_id.
func (h *newsEvidenceHTTPHandler) get(w http.ResponseWriter, r *http.Request) {
	newsID := r.PathValue("news_id")
	now := time.Now().UTC()
	record, err := h.getEvidence.Execute(r.Context(), newscontract.GetEvidenceRequest{
		CallerRef:             "owner",
		PurposeCode:           newscontract.EvidencePurposeUserDisplay,
		RequestedContentLevel: newscontract.EvidenceContentSummary,
		SystemAsOf:            now,
		NewsID:                newsID,
		AvailabilityMode:      newscontract.AvailabilityModeDegraded,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeRecord(w, r, record)
}

// list serves a paginated, closed-filter set of News Evidence items. The trusted
// caller context is injected here; the client supplies only page_size, cursor,
// and the closed filter set.
func (h *newsEvidenceHTTPHandler) list(w http.ResponseWriter, r *http.Request) {
	if h.evidence == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "news.evidence_list_unavailable",
			Message: "News Evidence list is not configured",
		})
		return
	}
	var body newsEvidenceListRequest
	if err := decodeOwnerJSON(r, &body); err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "news.evidence_invalid_list_request",
			Message: "News Evidence list request is invalid",
		})
		return
	}
	request := body.toApplicationRequest(time.Now().UTC())
	page, err := h.evidence.ListEvidence(r.Context(), request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writePage(w, r, page)
}

// newsEvidenceListRequest is the HTTP-facing subset of ListEvidenceRequest. It
// deliberately omits caller_ref, purpose_code, requested_content_level and
// system_as_of, which are trusted in-process context owned by the handler.
type newsEvidenceListRequest struct {
	PageSize int                                `json:"page_size"`
	Cursor   *string                            `json:"cursor,omitempty"`
	Filters  *newscontract.EvidenceQueryFilters `json:"filters"`
}

func (b newsEvidenceListRequest) toApplicationRequest(now time.Time) newscontract.ListEvidenceRequest {
	return newscontract.ListEvidenceRequest{
		CallerRef:             "owner",
		PurposeCode:           newscontract.EvidencePurposeUserDisplay,
		RequestedContentLevel: newscontract.EvidenceContentSummary,
		SystemAsOf:            now,
		Filters:               b.Filters,
		PageSize:              b.PageSize,
		Cursor:                b.Cursor,
	}
}

func (h *newsEvidenceHTTPHandler) writeRecord(w http.ResponseWriter, r *http.Request, record newscontract.ResearchEvidenceRecord) {
	response := newsEvidenceItemResponse{
		SchemaVersion: "1.0.0",
		ResourceKind:  "news_evidence",
		Item:          projectNewsEvidenceItem(record),
	}
	writeJSONOK(w, response)
}

func (h *newsEvidenceHTTPHandler) writePage(w http.ResponseWriter, r *http.Request, page newscontract.ResearchEvidencePage) {
	items := make([]newsEvidenceItem, 0, len(page.Items))
	for _, record := range page.Items {
		items = append(items, projectNewsEvidenceItem(record))
	}
	response := newsEvidencePageResponse{
		SchemaVersion: "1.0.0",
		ResourceKind:  "news_evidence_page",
		SnapshotRef:   page.SnapshotRef,
		SystemAsOf:    page.SystemAsOf,
		NextCursor:    page.NextCursor,
		Items:         items,
	}
	writeJSONOK(w, response)
}

func (h *newsEvidenceHTTPHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, newscontract.ErrInvalidEvidenceQuery):
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "news.evidence_invalid_query",
			Message: "News Evidence query is invalid",
		})
	case errors.Is(err, newscontract.ErrEvidencePITNotFound):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "news.evidence_not_found",
			Message: "News Evidence was not found",
		})
	case errors.Is(err, newscontract.ErrEvidenceAuthorizationUnavailable):
		writePublicError(w, r, http.StatusServiceUnavailable, publicError{
			Class: "unavailable", Code: "news.evidence_authorization_unavailable",
			Message: "News Evidence authorization is temporarily unavailable",
		})
	case errors.Is(err, newscontract.ErrEvidenceAuthorizationDenied):
		writePublicError(w, r, http.StatusForbidden, publicError{
			Class: "forbidden", Code: "news.evidence_access_denied",
			Message: "News Evidence is not currently authorized for this request",
		})
	case errors.Is(err, newscontract.ErrEvidenceAssociationUnavailable),
		errors.Is(err, newscontract.ErrEvidenceAssociationNotFound),
		errors.Is(err, newscontract.ErrEvidenceAssociationIntegrity):
		writePublicError(w, r, http.StatusServiceUnavailable, publicError{
			Class: "unavailable", Code: "news.evidence_read_unavailable",
			Message: "News Evidence read is temporarily unavailable",
		})
	default:
		if !writePlatformFault(w, r, err) {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.news_evidence_request_failed",
				Message: "News Evidence request failed",
			})
		}
	}
}

// newsEvidenceItemResponse wraps one Evidence item. The item is a restricted
// projection of ResearchEvidenceRecord; it never carries the full content_ref
// payload or internal storage fields.
type newsEvidenceItemResponse struct {
	SchemaVersion string           `json:"schema_version"`
	ResourceKind  string           `json:"resource_kind"`
	Item          newsEvidenceItem `json:"item"`
}

type newsEvidencePageResponse struct {
	SchemaVersion string             `json:"schema_version"`
	ResourceKind  string             `json:"resource_kind"`
	SnapshotRef   string             `json:"snapshot_ref"`
	SystemAsOf    time.Time          `json:"system_as_of"`
	NextCursor    *string            `json:"next_cursor,omitempty"`
	Items         []newsEvidenceItem `json:"items"`
}

// newsEvidenceItem is the restricted public view of one News Evidence record.
// It exposes only the News identity, quality and PIT fields needed for owner display.
type newsEvidenceItem struct {
	NewsID                string     `json:"news_id"`
	ObservationID         string     `json:"observation_id"`
	VersionID             string     `json:"version_id"`
	SourceRef             string     `json:"source_ref"`
	BusinessQualityStatus string     `json:"business_quality_status"`
	QualityStatus         string     `json:"quality_status"`
	Title                 *string    `json:"title,omitempty"`
	PublisherName         *string    `json:"publisher_name,omitempty"`
	PublisherDomain       *string    `json:"publisher_domain,omitempty"`
	PublishedAt           *time.Time `json:"published_at,omitempty"`
	AvailableAt           *time.Time `json:"available_at,omitempty"`
	AvailabilityStatus    string     `json:"availability_status,omitempty"`
	SystemObservedAt      time.Time  `json:"system_observed_at"`
	ContentLevel          string     `json:"content_level"`
	ContentExcerpt        *string    `json:"content_excerpt,omitempty"`
	SystemAsOf            time.Time  `json:"system_as_of"`
	RelationStatus        string     `json:"relation_status"`
}

func projectNewsEvidenceItem(record newscontract.ResearchEvidenceRecord) newsEvidenceItem {
	return newsEvidenceItem{
		NewsID:                record.NewsID,
		ObservationID:         record.ObservationID,
		VersionID:             record.VersionID,
		SourceRef:             record.SourceRef,
		BusinessQualityStatus: string(record.BusinessQualityStatus),
		QualityStatus:         string(record.QualityStatus),
		Title:                 record.Title,
		PublisherName:         record.PublisherName,
		PublisherDomain:       record.PublisherDomain,
		PublishedAt:           record.PublishedAt,
		AvailableAt:           record.AvailableAt,
		AvailabilityStatus:    record.AvailabilityStatus,
		SystemObservedAt:      record.SystemObservedAt,
		ContentLevel:          string(record.ContentLevel),
		ContentExcerpt:        record.ContentExcerpt,
		SystemAsOf:            record.SystemAsOf,
		RelationStatus:        string(record.RelationStatus),
	}
}

func writeJSONOK(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(value)
}
