package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
)

type newsEvidenceQueryStub struct {
	record    newscontract.ResearchEvidenceRecord
	page      newscontract.ResearchEvidencePage
	err       error
	getCalls  int
	listCalls int
	lastGet   newscontract.GetEvidenceRequest
	lastList  newscontract.ListEvidenceRequest
}

func (s *newsEvidenceQueryStub) GetEvidence(_ context.Context, req newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	s.getCalls++
	s.lastGet = req
	return s.record, s.err
}

func (s *newsEvidenceQueryStub) ListEvidence(_ context.Context, req newscontract.ListEvidenceRequest) (newscontract.ResearchEvidencePage, error) {
	s.listCalls++
	s.lastList = req
	return s.page, s.err
}

type newsEvidenceReaderStub struct {
	record newscontract.ResearchEvidenceRecord
	err    error
	calls  int
	last   newscontract.GetEvidenceRequest
}

func (s *newsEvidenceReaderStub) Execute(_ context.Context, req newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	s.calls++
	s.last = req
	return s.record, s.err
}

func newsEvidenceCookie() *http.Cookie {
	return &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
}

func newsEvidenceRecord() newscontract.ResearchEvidenceRecord {
	now := time.Date(2026, time.December, 5, 9, 0, 0, 0, time.UTC)
	title := "示例新闻标题"
	return newscontract.ResearchEvidenceRecord{
		NewsID:                "news_01",
		ObservationID:         "obs_01",
		VersionID:             "ver_01",
		SourceRef:             "source_01",
		BusinessQualityStatus: newscontract.EvidenceBusinessQualityValid,
		QualityStatus:         newscontract.EvidenceQualityValid,
		Title:                 &title,
		PublishedAt:           &now,
		AvailableAt:           &now,
		AvailabilityStatus:    newscontract.AvailabilityVerified,
		SystemObservedAt:      now,
		ContentLevel:          newscontract.EvidenceContentSummary,
		AuthorizationStatus:   "authorized",
		SystemAsOf:            now,
		RelationStatus:        newscontract.EvidenceRelationNotProvided,
	}
}

func newNewsEvidenceTestHandler(t *testing.T, query newscontract.ResearchEvidenceQuery, reader newscontract.EvidenceReader) http.Handler {
	t.Helper()
	cookie := newsEvidenceCookie()
	authenticator := fakeSessionRequestAuthenticator{cookie: cookie}
	handler, err := newNewsEvidenceHTTPHandler(authenticator, cookie.Name, query, reader)
	if err != nil {
		t.Fatalf("newNewsEvidenceHTTPHandler: %v", err)
	}
	return handler
}

func TestNewsEvidenceGetInjectsTrustedContextAndProjectsRestrictedView(t *testing.T) {
	reader := &newsEvidenceReaderStub{record: newsEvidenceRecord()}
	handler := newNewsEvidenceTestHandler(t, nil, reader)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/news/evidence/news_01", nil)
	request.SetPathValue("news_id", "news_01")
	request.AddCookie(newsEvidenceCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if reader.calls != 1 {
		t.Fatalf("reader calls = %d", reader.calls)
	}
	// The trusted context must be injected by the handler, never from the client.
	if reader.last.CallerRef != "owner" {
		t.Fatalf("CallerRef = %q, want owner", reader.last.CallerRef)
	}
	if reader.last.PurposeCode != newscontract.EvidencePurposeUserDisplay {
		t.Fatalf("PurposeCode = %q", reader.last.PurposeCode)
	}
	if reader.last.RequestedContentLevel != newscontract.EvidenceContentSummary {
		t.Fatalf("ContentLevel = %q", reader.last.RequestedContentLevel)
	}
	if reader.last.AvailabilityMode != newscontract.AvailabilityModeDegraded {
		t.Fatalf("AvailabilityMode = %q", reader.last.AvailabilityMode)
	}
	if reader.last.NewsID != "news_01" {
		t.Fatalf("NewsID = %q", reader.last.NewsID)
	}
	if reader.last.SystemAsOf.IsZero() {
		t.Fatal("SystemAsOf must be server-injected")
	}

	var body newsEvidenceItemResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.SchemaVersion != "1.0.0" || body.ResourceKind != "news_evidence" {
		t.Fatalf("envelope = %+v", body)
	}
	if body.Item.NewsID != "news_01" || body.Item.SourceRef != "source_01" {
		t.Fatalf("item = %+v", body.Item)
	}
	// The restricted projection must not leak authorization_ref or content_ref.
	if strings.Contains(response.Body.String(), "authorization_ref") {
		t.Fatalf("restricted view leaked authorization_ref: %s", response.Body.String())
	}
}

func TestNewsEvidenceListInjectsTrustedContextAndRequiresQuery(t *testing.T) {
	query := &newsEvidenceQueryStub{page: newscontract.ResearchEvidencePage{
		Items:       []newscontract.ResearchEvidenceRecord{newsEvidenceRecord()},
		SnapshotRef: "snap_01",
		SystemAsOf:  time.Date(2026, time.December, 5, 9, 0, 0, 0, time.UTC),
	}}
	handler := newNewsEvidenceTestHandler(t, query, &newsEvidenceReaderStub{})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/owner/news/evidence", strings.NewReader(
		`{"page_size": 10, "filters": {"source_refs": ["source_01"]}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(newsEvidenceCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if query.listCalls != 1 {
		t.Fatalf("list calls = %d", query.listCalls)
	}
	if query.lastList.CallerRef != "owner" ||
		query.lastList.PurposeCode != newscontract.EvidencePurposeUserDisplay ||
		query.lastList.RequestedContentLevel != newscontract.EvidenceContentSummary {
		t.Fatalf("list trusted context = %+v", query.lastList)
	}
	if query.lastList.PageSize != 10 {
		t.Fatalf("PageSize = %d", query.lastList.PageSize)
	}
	if query.lastList.Filters == nil || len(query.lastList.Filters.SourceRefs) != 1 {
		t.Fatalf("Filters = %+v", query.lastList.Filters)
	}
}

func TestNewsEvidenceListUnavailableWhenQueryNotAssembled(t *testing.T) {
	handler := newNewsEvidenceTestHandler(t, nil, &newsEvidenceReaderStub{})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/owner/news/evidence", strings.NewReader(
		`{"page_size": 10, "filters": {}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(newsEvidenceCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", response.Code, response.Body.String())
	}
}

func TestNewsEvidenceRejectsBearerCredentials(t *testing.T) {
	reader := &newsEvidenceReaderStub{record: newsEvidenceRecord()}
	handler := newNewsEvidenceTestHandler(t, nil, reader)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/news/evidence/news_01", nil)
	request.SetPathValue("news_id", "news_01")
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 43))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || reader.calls != 0 {
		t.Fatalf("Bearer-authenticated read = %d, calls = %d", response.Code, reader.calls)
	}
}

func TestNewsEvidenceMapsErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "invalid query", err: newscontract.ErrInvalidEvidenceQuery, wantStatus: http.StatusBadRequest, wantCode: "news.evidence_invalid_query"},
		{name: "not found", err: newscontract.ErrEvidencePITNotFound, wantStatus: http.StatusNotFound, wantCode: "news.evidence_not_found"},
		{name: "authorization unavailable", err: newscontract.ErrEvidenceAuthorizationUnavailable, wantStatus: http.StatusServiceUnavailable, wantCode: "news.evidence_authorization_unavailable"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader := &newsEvidenceReaderStub{err: test.err}
			handler := newNewsEvidenceTestHandler(t, nil, reader)
			request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/news/evidence/news_01", nil)
			request.SetPathValue("news_id", "news_01")
			request.AddCookie(newsEvidenceCookie())
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantCode) {
				t.Fatalf("mapping = %d %s, want %d %s", response.Code, response.Body.String(), test.wantStatus, test.wantCode)
			}
		})
	}
}
