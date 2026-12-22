package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

type researchflowHTTPListRunsStub struct {
	page   researchflowbootstrap.RunHistoryPage
	err    error
	calls  int
	limit  int
	cursor *researchflowbootstrap.RunHistoryCursor
}

func (s *researchflowHTTPListRunsStub) ListRuns(_ context.Context, limit int, cursor *researchflowbootstrap.RunHistoryCursor) (researchflowbootstrap.RunHistoryPage, error) {
	s.calls++
	s.limit = limit
	s.cursor = cursor
	return s.page, s.err
}

func TestResearchflowHistoryRouteReturnsOwnerRunSummariesAndCursor(t *testing.T) {
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	now := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	next := researchflowbootstrap.RunHistoryCursor{CreatedAt: now.Add(-time.Minute), RunRef: "run-history-1"}
	list := &researchflowHTTPListRunsStub{page: researchflowbootstrap.RunHistoryPage{
		Items: []researchflowbootstrap.RunHistoryItem{{
			RunRef: "run-history-1", Status: researchflowbootstrap.RunStatusFailed,
			TemplateRef: "quant.research", TemplateVersion: "1.0.0",
			SystemAsOf: now.Add(-time.Hour), CreatedAt: now, ResultAvailable: true,
		}},
		NextCursor: &next,
	}}
	owner := &ownerSessionComposition{
		authenticator: fakeSessionRequestAuthenticator{cookie: cookie},
		cookie:        platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{
			createRun: &researchflowHTTPCreateRunStub{},
			getRun:    &researchflowHTTPGetRunStub{},
			cancelRun: &researchflowHTTPCancelRunStub{},
			listRuns:  list,
		},
	}
	handler, err := newResearchflowHTTPHandler(owner)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs?limit=1", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if list.calls != 1 || list.limit != 1 || list.cursor != nil {
		t.Fatalf("ListRuns call = %#v", list)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", response.Header().Get("Cache-Control"))
	}
	var payload researchflowHistoryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SchemaVersion != "1.0.0" || len(payload.Items) != 1 ||
		payload.Items[0].RunRef != "run-history-1" || payload.Items[0].Status != researchflowbootstrap.RunStatusFailed ||
		!payload.Items[0].ResultAvailable || payload.NextCursor == nil {
		t.Fatalf("history response = %#v", payload)
	}
	decoded, err := decodeResearchflowHistoryCursor(*payload.NextCursor)
	if err != nil || decoded.RunRef != next.RunRef || !decoded.CreatedAt.Equal(next.CreatedAt) {
		t.Fatalf("decoded next cursor = %#v err=%v", decoded, err)
	}
}

func TestResearchflowHistoryRouteRejectsInvalidLimitAndCursor(t *testing.T) {
	for _, target := range []string{
		"/api/v1/researchflow/runs?limit=0",
		"/api/v1/researchflow/runs?limit=51",
		"/api/v1/researchflow/runs?cursor=not-a-valid-cursor",
	} {
		t.Run(target, func(t *testing.T) {
			list := &researchflowHTTPListRunsStub{}
			handler := &researchflowHTTPHandler{listRuns: list}
			request := httptest.NewRequest(http.MethodGet, target, nil)
			response := httptest.NewRecorder()
			handler.list(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if list.calls != 0 {
				t.Fatal("invalid pagination input reached Application")
			}
		})
	}
}
