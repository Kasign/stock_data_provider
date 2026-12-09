package bootstrap

import (
	"context"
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

type researchflowHTTPGetAttemptsStub struct {
	attempts []researchflowbootstrap.AttemptSnapshot
	runRef   string
	calls    int
}

func (s *researchflowHTTPGetAttemptsStub) GetRunAttempts(_ context.Context, runRef string) ([]researchflowbootstrap.AttemptSnapshot, error) {
	s.calls++
	s.runRef = runRef
	return s.attempts, nil
}

func TestResearchflowHTTPAttemptsRouteReturnsPersistedHistoryProjection(t *testing.T) {
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	attempts := &researchflowHTTPGetAttemptsStub{attempts: []researchflowbootstrap.AttemptSnapshot{{
		AttemptRef: "attempt-1", RunRef: "run-1", StageRef: "stage-1", AttemptNo: 1,
		Status: "failed", StartedAt: now,
	}}}
	owner := &ownerSessionComposition{
		authenticator: fakeSessionRequestAuthenticator{cookie: cookie},
		cookie:        platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{
			createRun: &researchflowHTTPCreateRunStub{}, getRun: &researchflowHTTPGetRunStub{}, cancelRun: &researchflowHTTPCancelRunStub{},
			getRunAttempts: attempts,
		},
	}
	handler, err := newResearchflowHTTPHandler(owner)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/researchflow/runs/run-1/attempts", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if attempts.calls != 1 || attempts.runRef != "run-1" {
		t.Fatalf("unexpected query: %+v", attempts)
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	items, ok := payload["attempts"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("unexpected attempts payload: %#v", payload)
	}
	item := items[0].(map[string]any)
	if item["attempt_ref"] != "attempt-1" || item["stage_ref"] != "stage-1" || item["status"] != "failed" {
		t.Fatalf("Attempt response does not match persisted history: %#v", item)
	}
	if _, exists := item["fencing_token"]; exists {
		t.Fatal("HTTP response leaked fencing_token")
	}
}
