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
	items []quantcontract.StrategySummary
	created quantcontract.StrategySummary
	updated quantcontract.StrategySummary
	getErr, listErr, createErr, updateErr error
	getCalls, listCalls, createCalls, updateCalls int
	cursor *quantcontract.StrategyCursor
	limit int
	ref string
	definition quantcontract.StrategyDefinition
}

func (s *quantStrategyDefinitionsStub) Create(_ context.Context, definition quantcontract.StrategyDefinition) (quantcontract.StrategySummary, error) {
	s.createCalls++
	s.definition = definition
	return s.created, s.createErr
}
func (s *quantStrategyDefinitionsStub) Update(_ context.Context, ref string, definition quantcontract.StrategyDefinition) (quantcontract.StrategySummary, error) {
	s.updateCalls++
	s.ref, s.definition = ref, definition
	return s.updated, s.updateErr
}
func (s *quantStrategyDefinitionsStub) Get(_ context.Context, ref string) (quantcontract.StrategySummary, error) {
	s.getCalls++
	s.ref = ref
	if s.getErr != nil { return quantcontract.StrategySummary{}, s.getErr }
	if len(s.items) == 0 { return quantcontract.StrategySummary{}, quantcontract.ErrStrategyNotFound }
	return s.items[0], nil
}
func (s *quantStrategyDefinitionsStub) List(_ context.Context, cursor *quantcontract.StrategyCursor, limit int) ([]quantcontract.StrategySummary, error) {
	s.listCalls++
	s.cursor, s.limit = cursor, limit
	return s.items, s.listErr
}

type quantStrategyTestAuthenticator struct {
	principal platformsecurity.Principal
	cookie *http.Cookie
	err error
}
func (a quantStrategyTestAuthenticator) Authenticate(r *http.Request) (*http.Request, *http.Cookie, error) {
	if a.err != nil { return nil, nil, a.err }
	ctx, err := platformsecurity.WithPrincipal(r.Context(), a.principal)
	if err != nil { return nil, nil, err }
	return r.WithContext(ctx), a.cookie, nil
}

func newQuantStrategyHTTPTestHandler(t *testing.T, definitions quantcontract.StrategyDefinitions) (http.Handler, *http.Cookie) {
	t.Helper()
	cookie := &http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("s", 43), Path: "/api", HttpOnly: true}
	owner := &ownerSessionComposition{
		authenticator: quantStrategyTestAuthenticator{principal: platformsecurity.Principal{
			Kind: platformsecurity.IdentityOwner, AuthMethod: platformsecurity.AuthMethodOwnerSession, Subject: "owner",
		}, cookie: cookie},
		cookie: platformsecurity.SessionCookieConfig{Name: cookie.Name, Path: "/api", SameSite: http.SameSiteLaxMode},
		researchflow: &researchflowOwnerComposition{strategyDefinitions: definitions},
	}
	handler, err := newQuantStrategyHTTPHandler(owner)
	if err != nil { t.Fatalf("newQuantStrategyHTTPHandler: %v", err) }
	return handler, cookie
}

func testQuantStrategyDefinition() quantcontract.StrategyDefinition {
	return quantcontract.StrategyDefinition{
		Name: "均线策略", Description: "测试策略", RuleSetVersion: "rules.v2", AlgorithmVersion: "strategy-evaluator.v2",
		Rules: json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"gt","threshold":"10"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"lt","threshold":"8"}]}}`),
		ParameterSchema: json.RawMessage(`{"type":"object"}`), DefaultParameters: json.RawMessage(`{}`),
	}
}

func TestQuantStrategyHTTPRequiresOwnerSession(t *testing.T) {
	definitions := &quantStrategyDefinitionsStub{}
	handler, cookie := newQuantStrategyHTTPTestHandler(t, definitions)
	cases := []struct{name, authorization string; withCookie bool; wantStatus int}{
		{name:"Owner Bearer is rejected", authorization:"Bearer "+strings.Repeat("a",43), wantStatus:http.StatusUnauthorized},
		{name:"ambiguous credentials are rejected", authorization:"Bearer "+strings.Repeat("a",43), withCookie:true, wantStatus:http.StatusBadRequest},
		{name:"Owner Session is accepted", withCookie:true, wantStatus:http.StatusOK},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/owner/quant/strategies", nil)
		if tc.authorization != "" { req.Header.Set("Authorization", tc.authorization) }
		if tc.withCookie { req.AddCookie(cookie) }
		res := httptest.NewRecorder(); handler.ServeHTTP(res, req)
		if res.Code != tc.wantStatus { t.Fatalf("status=%d want=%d body=%s",res.Code,tc.wantStatus,res.Body.String()) }
	}) }
	if definitions.listCalls != 1 { t.Fatalf("List calls=%d, want authenticated Owner request only",definitions.listCalls) }
}

func TestQuantStrategyHTTPCreateAndOverwriteCurrentDefinition(t *testing.T) {
	now := time.Date(2026,12,22,8,0,0,0,time.UTC)
	definition := testQuantStrategyDefinition()
	stub := &quantStrategyDefinitionsStub{
		created: quantcontract.StrategySummary{Ref:"strategy_test",CreatedAt:now,UpdatedAt:now,Definition:definition},
		updated: quantcontract.StrategySummary{Ref:"strategy_test",CreatedAt:now,UpdatedAt:now.Add(time.Minute),Definition:definition},
	}
	handler,cookie := newQuantStrategyHTTPTestHandler(t,stub)
	body,_ := json.Marshal(quantStrategyCreateRequest{SchemaVersion:"2.0.0",Definition:definition})
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/owner/quant/strategies",bytes.NewReader(body))
	req.Header.Set("Content-Type","application/json"); req.AddCookie(cookie)
	res:=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusCreated || stub.createCalls!=1 { t.Fatalf("create status=%d calls=%d body=%s",res.Code,stub.createCalls,res.Body.String()) }
	var created quantStrategyDefinitionResponse
	if err:=json.Unmarshal(res.Body.Bytes(),&created); err!=nil { t.Fatal(err) }
	if created.StrategyRef!="strategy_test" || created.Name!=definition.Name { t.Fatalf("created response mismatch: %+v",created) }

	updateBody,_:=json.Marshal(quantStrategyUpdateRequest{SchemaVersion:"2.0.0",Definition:definition})
	req=httptest.NewRequest(http.MethodPut,"/api/v1/owner/quant/strategies/strategy_test",bytes.NewReader(updateBody))
	req.Header.Set("Content-Type","application/json"); req.AddCookie(cookie)
	res=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusOK || stub.updateCalls!=1 || stub.ref!="strategy_test" { t.Fatalf("update status=%d calls=%d ref=%q body=%s",res.Code,stub.updateCalls,stub.ref,res.Body.String()) }
}

func TestQuantStrategyHTTPListCursorAndErrorMapping(t *testing.T) {
	now:=time.Date(2026,12,22,8,0,0,0,time.UTC)
	item:=quantcontract.StrategySummary{Ref:"strategy_test",CreatedAt:now,UpdatedAt:now,Definition:testQuantStrategyDefinition()}
	stub:=&quantStrategyDefinitionsStub{items:[]quantcontract.StrategySummary{item}}
	handler,cookie:=newQuantStrategyHTTPTestHandler(t,stub)
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/owner/quant/strategies?limit=1",nil); req.AddCookie(cookie)
	res:=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusOK || stub.limit!=2 { t.Fatalf("list status=%d lookahead=%d body=%s",res.Code,stub.limit,res.Body.String()) }
	var listed quantStrategyListResponse
	if err:=json.Unmarshal(res.Body.Bytes(),&listed); err!=nil { t.Fatal(err) }
	if len(listed.Items)!=1 || listed.Items[0].StrategyRef!="strategy_test" || listed.NextCursor!=nil { t.Fatalf("final page mismatch: %+v",listed) }
	stub.getErr=quantstrategy.ErrInvalidReference
	req=httptest.NewRequest(http.MethodGet,"/api/v1/owner/quant/strategies/invalid%20ref",nil); req.AddCookie(cookie)
	res=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusBadRequest || !strings.Contains(res.Body.String(),"quant.strategy_invalid_reference") { t.Fatalf("invalid reference mapping status=%d body=%s",res.Code,res.Body.String()) }
}

func TestQuantStrategyHTTPListReturnsCursorOnlyWhenLookaheadExists(t *testing.T) {
	newer:=time.Date(2026,12,23,8,0,0,0,time.UTC); older:=newer.Add(-time.Hour)
	stub:=&quantStrategyDefinitionsStub{items:[]quantcontract.StrategySummary{
		{Ref:"strategy_newer",CreatedAt:newer,UpdatedAt:newer,Definition:testQuantStrategyDefinition()},
		{Ref:"strategy_older",CreatedAt:older,UpdatedAt:older,Definition:testQuantStrategyDefinition()},
	}}
	handler,cookie:=newQuantStrategyHTTPTestHandler(t,stub)
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/owner/quant/strategies?limit=1",nil); req.AddCookie(cookie)
	res:=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusOK || stub.limit!=2 { t.Fatalf("list status=%d lookahead=%d body=%s",res.Code,stub.limit,res.Body.String()) }
	var listed quantStrategyListResponse
	if err:=json.Unmarshal(res.Body.Bytes(),&listed); err!=nil { t.Fatal(err) }
	if len(listed.Items)!=1 || listed.Items[0].StrategyRef!="strategy_newer" || listed.NextCursor==nil { t.Fatalf("non-final page mismatch: %+v",listed) }
	req=httptest.NewRequest(http.MethodGet,"/api/v1/owner/quant/strategies?limit=1&cursor="+*listed.NextCursor,nil); req.AddCookie(cookie)
	res=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusOK || stub.cursor==nil || !stub.cursor.CreatedAt.Equal(newer) || stub.cursor.StrategyRef!="strategy_newer" {
		t.Fatalf("cursor was not decoded from last visible item: cursor=%+v status=%d body=%s",stub.cursor,res.Code,res.Body.String())
	}
}

func TestQuantStrategyHTTPRejectsMalformedInputBeforeApplicationCall(t *testing.T) {
	stub:=&quantStrategyDefinitionsStub{}
	handler,cookie:=newQuantStrategyHTTPTestHandler(t,stub)
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/owner/quant/strategies",strings.NewReader(`{"name":"x","unexpected":true}`))
	req.Header.Set("Content-Type","application/json"); req.AddCookie(cookie)
	res:=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusBadRequest || stub.createCalls!=0 { t.Fatalf("malformed request status=%d create calls=%d body=%s",res.Code,stub.createCalls,res.Body.String()) }
}

func TestQuantStrategyHTTPStoredDefinitionCorruptionIsServerError(t *testing.T) {
	stub:=&quantStrategyDefinitionsStub{listErr:errors.Join(quantcontract.ErrStrategyStoredDefinitionCorrupt,quantcontract.ErrStrategyInvalidDefinition)}
	handler,cookie:=newQuantStrategyHTTPTestHandler(t,stub)
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/owner/quant/strategies",nil); req.AddCookie(cookie)
	res:=httptest.NewRecorder(); handler.ServeHTTP(res,req)
	if res.Code!=http.StatusInternalServerError || !strings.Contains(res.Body.String(),"quant.strategy_stored_definition_corrupt") {
		t.Fatalf("stored corruption status=%d body=%s",res.Code,res.Body.String())
	}
}
