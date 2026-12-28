package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
)

type quantStrategyDefinitionsStub struct {
	items       []quantcontract.StrategySummary
	created     quantcontract.StrategyVersion
	version     quantcontract.StrategyVersion
	getErr      error
	listErr     error
	createErr   error
	appendErr   error
	getCalls    int
	listCalls   int
	createCalls int
	appendCalls int
	cursor      *quantcontract.StrategyCursor
	limit       int
	ref         string
	versionNo   uint64
	expected    uint64
	definition  quantcontract.StrategyDefinition
}

func (s *quantStrategyDefinitionsStub) Create(_ context.Context, definition quantcontract.StrategyDefinition) (quantcontract.StrategyVersion, error) {
	s.createCalls++
	s.definition = definition
	return s.created, s.createErr
}

func (s *quantStrategyDefinitionsStub) AppendVersion(_ context.Context, ref string, expected uint64, definition quantcontract.StrategyDefinition) (quantcontract.StrategyVersion, error) {
	s.appendCalls++
	s.ref, s.expected, s.definition = ref, expected, definition
	return s.version, s.appendErr
}

func (s *quantStrategyDefinitionsStub) Get(_ context.Context, ref string) (quantcontract.StrategySummary, error) {
	s.getCalls++
	s.ref = ref
	if s.getErr != nil {
		return quantcontract.StrategySummary{}, s.getErr
	}
	if len(s.items) == 0 {
		return quantcontract.StrategySummary{}, quantcontract.ErrStrategyNotFound
	}
	return s.items[0], nil
}

func (s *quantStrategyDefinitionsStub) GetVersion(_ context.Context, ref string, version uint64) (quantcontract.StrategyVersion, error) {
	s.getCalls++
	s.ref, s.versionNo = ref, version
	if s.getErr != nil {
		return quantcontract.StrategyVersion{}, s.getErr
	}
	return s.version, nil
}

func (s *quantStrategyDefinitionsStub) List(_ context.Context, cursor *quantcontract.StrategyCursor, limit int) ([]quantcontract.StrategySummary, error) {
	s.listCalls++
	s.cursor, s.limit = cursor, limit
	return s.items, s.listErr
}

type quantStrategyTestAuthenticator struct {
	principal platformsecurity.Principal
	cookie    *http.Cookie
	err       error
}

func (a quantStrategyTestAuthenticator) Authenticate(r *http.Request) (*http.Request, *http.Cookie, error) {
	if a.err != nil {
		return nil, nil, a.err
	}
	ctx, err := platformsecurity.WithPrincipal(r.Context(), a.principal)
	if err != nil {
		return nil, nil, err
	}
	return r.WithContext(ctx), a.cookie, nil
}

func newQuantStrategyHTTPTestHandler(t *testing.T, definitions quantcontract.StrategyDefinitions) (http.Handler, *http.Cookie) {
	t.Helper()
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	owner := &ownerSessionComposition{
		authenticator: quantStrategyTestAuthenticator{
			principal: platformsecurity.Principal{
				Kind:       platformsecurity.IdentityOwner,
				AuthMethod: platformsecurity.AuthMethodOwnerSession,
				Subject:    "owner",
			},
			cookie: cookie,
		},
		cookie:       platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{strategyDefinitions: definitions},
	}
	handler, err := newQuantStrategyHTTPHandler(owner)
	if err != nil {
		t.Fatalf("newQuantStrategyHTTPHandler: %v", err)
	}
	return handler, cookie
}

func testQuantStrategyDefinition() quantcontract.StrategyDefinition {
	return quantcontract.StrategyDefinition{
		Name: "均线策略", Description: "测试策略",
		RuleSetVersion: "rules.v2", AlgorithmVersion: "strategy-evaluator.v2",
		Rules:             json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"gt","threshold":"10"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"lt","threshold":"8"}]}}`),
		ParameterSchema:   json.RawMessage(`{"type":"object"}`),
		DefaultParameters: json.RawMessage(`{}`),
	}
}

func TestQuantStrategyHTTPRequiresOwnerSession(t *testing.T) {
	definitions := &quantStrategyDefinitionsStub{}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, definitions)
	tests := []struct {
		name          string
		authorization string
		withCookie    bool
		wantStatus    int
	}{
		{name: "Owner Bearer is rejected", authorization: "Bearer " + strings.Repeat("a", 43), wantStatus: http.StatusUnauthorized},
		{name: "ambiguous credentials are rejected", authorization: "Bearer " + strings.Repeat("a", 43), withCookie: true, wantStatus: http.StatusBadRequest},
		{name: "Owner Session is accepted", withCookie: true, wantStatus: http.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies", nil)
			if test.authorization != "" {
				request.Header.Set("Authorization", test.authorization)
			}
			if test.withCookie {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.wantStatus, response.Body.String())
			}
		})
	}
	if definitions.listCalls != 1 {
		t.Fatalf("List calls = %d, want only the authenticated Owner request", definitions.listCalls)
	}
}

func TestQuantStrategyHTTPCreateAndAppendImmutableVersions(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	definition := testQuantStrategyDefinition()
	stub := &quantStrategyDefinitionsStub{
		created: quantcontract.StrategyVersion{StrategyRef: "strategy_test", Number: 1, CreatedAt: now, Definition: definition},
		version: quantcontract.StrategyVersion{StrategyRef: "strategy_test", Number: 2, CreatedAt: now.Add(time.Minute), Definition: definition},
	}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)

	body, _ := json.Marshal(quantStrategyCreateRequest{SchemaVersion: "2.0.0", Definition: definition})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/owner/quant/strategies", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || stub.createCalls != 1 {
		t.Fatalf("create status=%d calls=%d body=%s", response.Code, stub.createCalls, response.Body.String())
	}
	var created quantStrategyDefinitionResponse
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.StrategyRef != "strategy_test" || created.Version != 1 {
		t.Fatalf("created response does not expose the generated immutable version: %+v", created)
	}

	appendBody, _ := json.Marshal(quantStrategyAppendVersionRequest{SchemaVersion: "2.0.0", ExpectedVersion: 1, Definition: definition})
	request = httptest.NewRequest(http.MethodPost, "/api/v1/owner/quant/strategies/strategy_test/versions", bytes.NewReader(appendBody))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || stub.appendCalls != 1 ||
		stub.ref != "strategy_test" || stub.expected != 1 {
		t.Fatalf("append status=%d calls=%d ref=%q expected=%d body=%s",
			response.Code, stub.appendCalls, stub.ref, stub.expected, response.Body.String())
	}
}

func TestQuantStrategyHTTPListCursorAndErrorMapping(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	item := quantcontract.StrategySummary{
		Ref: "strategy_test", CurrentVersion: 3, CreatedAt: now, UpdatedAt: now,
		Definition: testQuantStrategyDefinition(),
	}
	stub := &quantStrategyDefinitionsStub{items: []quantcontract.StrategySummary{item}}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies?limit=1", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.limit != 2 {
		t.Fatalf("list status=%d lookahead limit=%d body=%s", response.Code, stub.limit, response.Body.String())
	}
	var listed quantStrategyListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].CurrentVersion != 3 || listed.NextCursor != nil {
		t.Fatalf("exact final page must not expose a false next cursor: %+v", listed)
	}

	stub.getErr = quantstrategy.ErrVersionConflict
	request = httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies/strategy_test", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "quant.strategy_version_conflict") {
		t.Fatalf("version conflict mapping status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestQuantStrategyHTTPListReturnsCursorOnlyWhenLookaheadExists(t *testing.T) {
	newer := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	stub := &quantStrategyDefinitionsStub{items: []quantcontract.StrategySummary{
		{Ref: "strategy_newer", CurrentVersion: 2, CreatedAt: newer, UpdatedAt: newer, Definition: testQuantStrategyDefinition()},
		{Ref: "strategy_older", CurrentVersion: 1, CreatedAt: older, UpdatedAt: older, Definition: testQuantStrategyDefinition()},
	}}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies?limit=1", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.limit != 2 {
		t.Fatalf("list status=%d lookahead limit=%d body=%s", response.Code, stub.limit, response.Body.String())
	}
	var listed quantStrategyListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].StrategyRef != "strategy_newer" || listed.NextCursor == nil {
		t.Fatalf("non-final page must return one visible item and a next cursor: %+v", listed)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies?limit=1&cursor="+*listed.NextCursor, nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.cursor == nil ||
		!stub.cursor.CreatedAt.Equal(newer) || stub.cursor.StrategyRef != "strategy_newer" {
		t.Fatalf("next-page cursor was not decoded from the last visible item: cursor=%+v status=%d body=%s",
			stub.cursor, response.Code, response.Body.String())
	}
}

func TestQuantStrategyHTTPRejectsMalformedInputBeforeApplicationCall(t *testing.T) {
	stub := &quantStrategyDefinitionsStub{}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/owner/quant/strategies", strings.NewReader(`{"name":"x","unexpected":true}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || stub.createCalls != 0 {
		t.Fatalf("malformed request status=%d create calls=%d body=%s", response.Code, stub.createCalls, response.Body.String())
	}

	stub.appendErr = quantstrategy.ErrVersionConflict
	if !errors.Is(stub.appendErr, quantcontract.ErrStrategyVersionConflict) {
		t.Fatal("Quant contract must preserve the domain version conflict identity")
	}
}


func TestQuantStrategyHTTPStoredDefinitionCorruptionIsServerError(t *testing.T) {
	stub := &quantStrategyDefinitionsStub{
		listErr: errors.Join(quantcontract.ErrStrategyStoredDefinitionCorrupt, quantcontract.ErrStrategyInvalidDefinition),
	}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "quant.strategy_stored_definition_corrupt") {
		t.Fatalf("stored corruption status=%d body=%s; want internal server error classification", response.Code, response.Body.String())
	}
}
