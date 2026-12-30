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
	"example.com/stock-analysis-flow/internal/platform/fault"
)

type quantStrategyDefinitionsStub struct {
	items       []quantcontract.StrategySummary
	created     quantcontract.StrategySummary
	updated     quantcontract.StrategySummary
	getErr      error
	listErr     error
	createErr   error
	updateErr   error
	getCalls    int
	listCalls   int
	createCalls int
	updateCalls int
	cursor      *quantcontract.StrategyCursor
	limit       int
	ref         string
}

func (s *quantStrategyDefinitionsStub) Create(_ context.Context, definition quantcontract.StrategyDefinition) (quantcontract.StrategySummary, error) {
	s.createCalls++
	return s.created, s.createErr
}

func (s *quantStrategyDefinitionsStub) Update(_ context.Context, ref string, definition quantcontract.StrategyDefinition) (quantcontract.StrategySummary, error) {
	s.updateCalls++
	s.ref = ref
	return s.updated, s.updateErr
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

func (s *quantStrategyDefinitionsStub) List(_ context.Context, cursor *quantcontract.StrategyCursor, limit int) ([]quantcontract.StrategySummary, error) {
	s.listCalls++
	s.cursor = cursor
	s.limit = limit
	return s.items, s.listErr
}

type quantStrategyTestAuthenticator struct {
	principal platformsecurity.Principal
	cookie    *http.Cookie
	err       error
}

func (a quantStrategyTestAuthenticator) Authenticate(r *http.Request) (*http.Request, *http.Cookie, error) {
	if _, err := r.Cookie(a.cookie.Name); err != nil {
		return nil, nil, fault.New(fault.ClassUnauthenticated, "server.session_unauthenticated", "authentication required", err)
	}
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
	cookie := &http.Cookie{
		Name: "__Secure-owner_session", Value: strings.Repeat("s", 43),
		Path: "/api", HttpOnly: true,
	}
	owner := &ownerSessionComposition{
		authenticator: quantStrategyTestAuthenticator{
			principal: platformsecurity.Principal{
				Kind: platformsecurity.IdentityOwner, AuthMethod: platformsecurity.AuthMethodOwnerSession, Subject: "owner",
			},
			cookie: cookie,
		},
		cookie: platformsecurity.SessionCookieConfig{
			Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode,
		},
		researchflow: &researchflowOwnerComposition{strategyDefinitions: definitions},
	}
	handler, err := newQuantStrategyHTTPHandler(owner)
	if err != nil {
		t.Fatalf("newQuantStrategyHTTPHandler: %v", err)
	}
	return newOwnerSessionOrBearerDataHandler(nil, owner.authenticator, cookie.Name, handler), cookie
}

func testQuantStrategyDefinition() quantcontract.StrategyDefinition {
	return quantcontract.StrategyDefinition{
		Name: "均线策略", Description: "测试策略",
		Rules:             json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"sma","operator":"gt","threshold":"10"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"sma","operator":"lt","threshold":"8"}]}}`),
		ParameterSchema:   json.RawMessage(`{"type":"object"}`),
		DefaultParameters: json.RawMessage(`{}`),
	}
}

func TestQuantStrategyHTTPRequiresOwnerSession(t *testing.T) {
	definitions := &quantStrategyDefinitionsStub{}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, definitions)
	request := httptest.NewRequest(http.MethodGet, "/api/owner/quant/strategies", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want %d", response.Code, http.StatusUnauthorized)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/owner/quant/strategies", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || definitions.listCalls != 1 {
		t.Fatalf("Owner Session request status = %d, List calls = %d", response.Code, definitions.listCalls)
	}
}

func TestQuantStrategyHTTPCreatesAndOverwritesCurrentDefinition(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	definition := testQuantStrategyDefinition()
	stub := &quantStrategyDefinitionsStub{
		created: quantcontract.StrategySummary{
			Ref: "strategy_test", CreatedAt: now, UpdatedAt: now, Definition: definition,
		},
		updated: quantcontract.StrategySummary{
			Ref: "strategy_test", CreatedAt: now, UpdatedAt: now.Add(time.Minute), Definition: definition,
		},
	}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	body, err := json.Marshal(quantStrategyCreateRequest{Definition: definition})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/owner/quant/strategies", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || stub.createCalls != 1 {
		t.Fatalf("create status = %d, calls = %d, body = %s", response.Code, stub.createCalls, response.Body.String())
	}

	updateBody, err := json.Marshal(quantStrategyUpdateRequest{Definition: definition})
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPut, "/api/owner/quant/strategies/strategy_test", bytes.NewReader(updateBody))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.updateCalls != 1 || stub.ref != "strategy_test" {
		t.Fatalf("update status = %d, calls = %d, ref = %q, body = %s", response.Code, stub.updateCalls, stub.ref, response.Body.String())
	}
}

func TestQuantStrategyHTTPListCursorAndErrorMapping(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	item := quantcontract.StrategySummary{
		Ref: "strategy_test", CreatedAt: now, UpdatedAt: now, Definition: testQuantStrategyDefinition(),
	}
	stub := &quantStrategyDefinitionsStub{items: []quantcontract.StrategySummary{item}}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodGet, "/api/owner/quant/strategies?limit=1", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.limit != 2 {
		t.Fatalf("list status = %d, lookahead = %d, body = %s", response.Code, stub.limit, response.Body.String())
	}
	var listed quantStrategyListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].StrategyRef != "strategy_test" || listed.NextCursor != nil {
		t.Fatalf("list response mismatch: %+v", listed)
	}

	stub.getErr = quantstrategy.ErrInvalidReference
	request = httptest.NewRequest(http.MethodGet, "/api/owner/quant/strategies/invalid%20ref", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "quant.strategy_invalid_reference") {
		t.Fatalf("invalid reference status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestQuantStrategyHTTPRejectsMalformedInputBeforeApplicationCall(t *testing.T) {
	stub := &quantStrategyDefinitionsStub{}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodPost, "/api/owner/quant/strategies", strings.NewReader(`{"name":"x","unexpected":true}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || stub.createCalls != 0 {
		t.Fatalf("malformed request status = %d, create calls = %d, body = %s", response.Code, stub.createCalls, response.Body.String())
	}
}

func TestQuantStrategyHTTPStoredDefinitionCorruptionIsServerError(t *testing.T) {
	stub := &quantStrategyDefinitionsStub{
		listErr: errors.Join(quantcontract.ErrStrategyStoredDefinitionCorrupt, quantcontract.ErrStrategyInvalidDefinition),
	}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, stub)
	request := httptest.NewRequest(http.MethodGet, "/api/owner/quant/strategies", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "quant.strategy_stored_definition_corrupt") {
		t.Fatalf("stored corruption status = %d, body = %s", response.Code, response.Body.String())
	}
}
