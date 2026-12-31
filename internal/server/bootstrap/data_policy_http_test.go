package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	marketdataauthorization "example.com/stock-analysis-flow/internal/marketdata/authorization"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

type dataPolicyHTTPAuthenticatorFake struct {
	principal platformsecurity.Principal
	err       error
	calls     int
	method    string
}

func (fake *dataPolicyHTTPAuthenticatorFake) Authenticate(request *http.Request) (*http.Request, *http.Cookie, error) {
	fake.calls++
	fake.method = request.Method
	if fake.err != nil {
		return nil, nil, fake.err
	}
	ctx, err := platformsecurity.WithPrincipal(request.Context(), fake.principal)
	if err != nil {
		return nil, nil, err
	}
	return request.WithContext(ctx), nil, nil
}

type dataPolicyHTTPManagerFake struct {
	current     marketdataauthorization.CurrentPolicy
	currentErr  error
	saveErr     error
	savedPolicy marketdataauthorization.DataAccessPolicy
	saveCalls   int
}

func (fake *dataPolicyHTTPManagerFake) Current(context.Context) (marketdataauthorization.CurrentPolicy, error) {
	return fake.current, fake.currentErr
}

func (fake *dataPolicyHTTPManagerFake) Save(
	_ context.Context, policy marketdataauthorization.DataAccessPolicy,
) (marketdataauthorization.CurrentPolicy, error) {
	fake.saveCalls++
	fake.savedPolicy = policy
	if fake.saveErr != nil {
		return marketdataauthorization.CurrentPolicy{}, fake.saveErr
	}
	fake.current.Policy = policy
	return fake.current, nil
}

func (fake *dataPolicyHTTPManagerFake) CurrentFor(
	ctx context.Context, policyRef string,
) (marketdataauthorization.CurrentPolicy, error) {
	if policyRef != marketdataauthorization.DailyBarsPolicyRef {
		return marketdataauthorization.CurrentPolicy{}, marketdataapplication.ErrDataPolicyOwnerUnavailable
	}
	return fake.Current(ctx)
}

func (fake *dataPolicyHTTPManagerFake) SaveFor(
	ctx context.Context, policyRef string, policy marketdataauthorization.DataAccessPolicy,
) (marketdataauthorization.CurrentPolicy, error) {
	if policyRef != marketdataauthorization.DailyBarsPolicyRef {
		return marketdataauthorization.CurrentPolicy{}, marketdataapplication.ErrDataPolicyOwnerUnavailable
	}
	return fake.Save(ctx, policy)
}

// dataPolicyHTTPRefManagerFake 按数据类读写，用于验证交易状态事实策略不会复用日线策略。
type dataPolicyHTTPRefManagerFake struct {
	*dataPolicyHTTPManagerFake
	currentRefs   []string
	savedRefs     []string
	refCurrent    marketdataauthorization.CurrentPolicy
	refCurrentErr error
	refSaveErr    error
	refSavePolicy marketdataauthorization.DataAccessPolicy
	refSaveCalled int
}

func (fake *dataPolicyHTTPRefManagerFake) CurrentFor(
	_ context.Context, policyRef string,
) (marketdataauthorization.CurrentPolicy, error) {
	fake.currentRefs = append(fake.currentRefs, policyRef)
	return fake.refCurrent, fake.refCurrentErr
}

func (fake *dataPolicyHTTPRefManagerFake) SaveFor(
	_ context.Context, policyRef string, policy marketdataauthorization.DataAccessPolicy,
) (marketdataauthorization.CurrentPolicy, error) {
	fake.refSaveCalled++
	fake.savedRefs = append(fake.savedRefs, policyRef)
	fake.refSavePolicy = policy
	if fake.refSaveErr != nil {
		return marketdataauthorization.CurrentPolicy{}, fake.refSaveErr
	}
	fake.refCurrent.Policy = policy
	return fake.refCurrent, nil
}

func newDataPolicyHTTPTestHandler(t *testing.T, auth *dataPolicyHTTPAuthenticatorFake, manager any) http.Handler {
	t.Helper()
	resolved, ok := manager.(dataAuthorizationPolicyManager)
	if !ok {
		t.Fatal("test manager must implement dataAuthorizationPolicyManager")
	}
	handler, err := newDataPolicyHTTPHandlerWithDependencies(auth, "owner_session", resolved)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func dataPolicyHTTPTestPrincipal(method platformsecurity.AuthMethod) platformsecurity.Principal {
	principal := platformsecurity.Principal{Kind: platformsecurity.IdentityOwner, AuthMethod: method, Subject: "owner"}
	if method == platformsecurity.AuthMethodOwnerBearer {
		principal.Scopes = []string{platformsecurity.ScopePlatformAdmin}
	}
	return principal
}

func dataPolicyHTTPTestCurrent() marketdataauthorization.CurrentPolicy {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	policy := marketdataauthorization.DataAccessPolicy{
		Status:          marketdataauthorization.PolicyApproved,
		AllowedSubjects: []string{"principal:service:quant"},
		AllowedPurposes: []string{"quant_analysis"},
		RequiredScopes:  []string{"data:read"},
		EffectiveAt:     now.Add(-time.Minute),
	}
	return marketdataauthorization.CurrentPolicy{
		Record: marketdataauthorization.PolicyRecord{
			PolicyType:  marketdataauthorization.DataAccessPolicyType,
			PolicyRef:   marketdataauthorization.DailyBarsPolicyRef,
			PayloadHash: strings.Repeat("a", 64),
			UpdatedAt:   now,
		},
		Policy: policy,
	}
}

func TestDataPolicyHTTPGetCurrentPolicy(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)
	request := httptest.NewRequest(http.MethodGet, "/api/owner/data/daily-bars-access-policy", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing: %+v", response.Header())
	}
	var body dataPolicyResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.PayloadHash != strings.Repeat("a", 64) || body.Policy.Status != marketdataauthorization.PolicyApproved {
		t.Fatalf("unexpected policy response: %+v", body)
	}
	if auth.calls != 1 || auth.method != http.MethodGet {
		t.Fatalf("Owner Session authenticator calls=%d method=%q", auth.calls, auth.method)
	}
}

func TestDataPolicyHTTPGetNotPublishedReturns404(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPManagerFake{currentErr: marketdataapplication.ErrDataPolicyNotPublished}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/owner/data/daily-bars-access-policy", nil))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "server.data_policy_not_published") {
		t.Fatalf("GET not-published response = %d %s", response.Code, response.Body.String())
	}
}

func TestDataPolicyHTTPPutSavesCurrentPolicy(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)
	body := `{
		"policy":{
			"status":"approved",
			"allowed_subjects":["principal:service:quant"],
			"allowed_purposes":["quant_analysis"],
			"required_scopes":["data:read"],
			"effective_at":"2026-11-23T11:59:00Z",
			"expires_at":null
		}
	}`
	request := httptest.NewRequest(http.MethodPut, "/api/owner/data/daily-bars-access-policy", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", response.Code, response.Body.String())
	}
	if manager.saveCalls != 1 || manager.savedPolicy.Status != marketdataauthorization.PolicyApproved {
		t.Fatalf("unexpected Save call: %+v", manager)
	}
	if auth.calls != 1 || auth.method != http.MethodPut {
		t.Fatalf("Owner Session authenticator calls=%d method=%q", auth.calls, auth.method)
	}
}

func TestDataPolicyHTTPPutRejectsInvalidBody(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)
	invalid := httptest.NewRequest(http.MethodPut, "/api/owner/data/daily-bars-access-policy", strings.NewReader(`{`))
	invalid.Header.Set("Content-Type", "application/json")
	invalidResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusBadRequest || manager.saveCalls != 0 {
		t.Fatalf("invalid JSON response = %d, save calls=%d", invalidResponse.Code, manager.saveCalls)
	}
}

func TestDataPolicyHTTPRejectsBearerAndMixedCredentials(t *testing.T) {
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	for _, test := range []struct {
		name          string
		principal     platformsecurity.Principal
		authorization string
		cookie        string
		want          int
	}{
		{name: "Owner Bearer", principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerBearer), want: http.StatusForbidden},
		{name: "Authorization without Session", authorization: "Bearer token", want: http.StatusUnauthorized},
		{name: "mixed Session and Authorization", authorization: "Bearer token", cookie: "owner_session=session", want: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			auth := &dataPolicyHTTPAuthenticatorFake{principal: test.principal}
			handler := newDataPolicyHTTPTestHandler(t, auth, manager)
			request := httptest.NewRequest(http.MethodGet, "/api/owner/data/daily-bars-access-policy", nil)
			if test.authorization != "" {
				request.Header.Set("Authorization", test.authorization)
			}
			if test.cookie != "" {
				request.Header.Set("Cookie", test.cookie)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("status=%d want=%d body=%s", response.Code, test.want, response.Body.String())
			}
			if test.authorization != "" && auth.calls != 0 {
				t.Fatalf("ambiguous/bearer request reached Session authenticator %d times", auth.calls)
			}
		})
	}
}

func TestDataPolicyHTTPAuthenticationFailureStopsApplicationCall(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{err: errors.New("session invalid")}
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/owner/data/daily-bars-access-policy", nil))
	if response.Code != http.StatusInternalServerError || manager.saveCalls != 0 {
		t.Fatalf("authentication failure response=%d manager save calls=%d", response.Code, manager.saveCalls)
	}
}

func TestDataPolicyHTTPSecurityStatusFactsPolicyRejectsDayOnlyManager(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/security-status-facts-access-policy", nil,
	))
	if response.Code != http.StatusServiceUnavailable ||
		!strings.Contains(response.Body.String(), "server.data_policy_unavailable") {
		t.Fatalf("facts GET with day-only manager = %d %s", response.Code, response.Body.String())
	}

	saveBody := `{"policy":{"status":"approved","allowed_subjects":["principal:service:quant"],"allowed_purposes":["risk_review"],"required_scopes":["data:read"],"effective_at":"2026-11-23T11:59:00Z","expires_at":null}}`
	saveRequest := httptest.NewRequest(
		http.MethodPut, "/api/owner/data/security-status-facts-access-policy", strings.NewReader(saveBody),
	)
	saveRequest.Header.Set("Content-Type", "application/json")
	saveResponse := httptest.NewRecorder()
	handler.ServeHTTP(saveResponse, saveRequest)
	if saveResponse.Code != http.StatusServiceUnavailable ||
		!strings.Contains(saveResponse.Body.String(), "server.data_policy_unavailable") {
		t.Fatalf("facts PUT with day-only manager = %d %s", saveResponse.Code, saveResponse.Body.String())
	}
	if manager.saveCalls != 0 {
		t.Fatalf("day-only Save called %d times for the facts data class", manager.saveCalls)
	}
}

func TestDataPolicyHTTPSecurityStatusFactsPolicyUsesOwnPolicyRef(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPRefManagerFake{
		dataPolicyHTTPManagerFake: &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()},
		refCurrent:                dataPolicyHTTPTestCurrent(),
	}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)

	factsResponse := httptest.NewRecorder()
	handler.ServeHTTP(factsResponse, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/security-status-facts-access-policy", nil,
	))
	if factsResponse.Code != http.StatusOK {
		t.Fatalf("facts GET status = %d, body=%s", factsResponse.Code, factsResponse.Body.String())
	}
	if len(manager.currentRefs) != 1 ||
		manager.currentRefs[0] != marketdataauthorization.SecurityStatusFactsPolicyRef {
		t.Fatalf("facts GET current refs = %v", manager.currentRefs)
	}

	dayResponse := httptest.NewRecorder()
	handler.ServeHTTP(dayResponse, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/daily-bars-access-policy", nil,
	))
	if dayResponse.Code != http.StatusOK {
		t.Fatalf("daily-bars GET status = %d, body=%s", dayResponse.Code, dayResponse.Body.String())
	}
	if len(manager.currentRefs) != 2 ||
		manager.currentRefs[0] != marketdataauthorization.SecurityStatusFactsPolicyRef ||
		manager.currentRefs[1] != marketdataauthorization.DailyBarsPolicyRef {
		t.Fatalf("facts and daily-bars GET must each resolve their own policy ref, refs = %v", manager.currentRefs)
	}

	saveBody := `{"policy":{"status":"approved","allowed_subjects":["principal:service:quant"],"allowed_purposes":["risk_review"],"required_scopes":["data:read"],"effective_at":"2026-11-23T11:59:00Z","expires_at":null}}`
	saveRequest := httptest.NewRequest(
		http.MethodPut, "/api/owner/data/security-status-facts-access-policy", strings.NewReader(saveBody),
	)
	saveRequest.Header.Set("Content-Type", "application/json")
	saveResponse := httptest.NewRecorder()
	handler.ServeHTTP(saveResponse, saveRequest)
	if saveResponse.Code != http.StatusOK {
		t.Fatalf("facts PUT status = %d, body=%s", saveResponse.Code, saveResponse.Body.String())
	}
	if manager.refSaveCalled != 1 || manager.saveCalls != 0 {
		t.Fatalf("ref saves=%d day saves=%d", manager.refSaveCalled, manager.saveCalls)
	}
	if len(manager.savedRefs) != 1 ||
		manager.savedRefs[0] != marketdataauthorization.SecurityStatusFactsPolicyRef {
		t.Fatalf("facts PUT saved refs = %v", manager.savedRefs)
	}
}

func TestDataPolicyHTTPOrderBookFactsPolicyUsesOwnPolicyRef(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPRefManagerFake{
		dataPolicyHTTPManagerFake: &dataPolicyHTTPManagerFake{current: dataPolicyHTTPTestCurrent()},
		refCurrent:                dataPolicyHTTPTestCurrent(),
	}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/order-book-facts-access-policy", nil,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("order-book GET status = %d, body=%s", response.Code, response.Body.String())
	}
	if len(manager.currentRefs) != 1 ||
		manager.currentRefs[0] != marketdataauthorization.OrderBookFactsPolicyRef {
		t.Fatalf("order-book GET current refs = %v", manager.currentRefs)
	}
}

func TestDataPolicyHTTPSecurityStatusFactsPolicyProjectionErrors(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	manager := &dataPolicyHTTPRefManagerFake{
		dataPolicyHTTPManagerFake: &dataPolicyHTTPManagerFake{},
		refCurrentErr:             marketdataapplication.ErrDataPolicyNotPublished,
		refSaveErr:                marketdataapplication.ErrDataPolicyInvalidChange,
	}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)

	notPublished := httptest.NewRecorder()
	handler.ServeHTTP(notPublished, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/security-status-facts-access-policy", nil,
	))
	if notPublished.Code != http.StatusNotFound ||
		!strings.Contains(notPublished.Body.String(), "server.data_policy_not_published") {
		t.Fatalf("facts GET not-published = %d %s", notPublished.Code, notPublished.Body.String())
	}

	saveBody := `{"policy":{"status":"approved","allowed_subjects":["principal:service:quant"],"allowed_purposes":["risk_review"],"required_scopes":["data:read"],"effective_at":"2026-11-23T11:59:00Z","expires_at":null}}`
	saveRequest := httptest.NewRequest(
		http.MethodPut, "/api/owner/data/security-status-facts-access-policy", strings.NewReader(saveBody),
	)
	saveRequest.Header.Set("Content-Type", "application/json")
	invalid := httptest.NewRecorder()
	handler.ServeHTTP(invalid, saveRequest)
	if invalid.Code != http.StatusBadRequest ||
		!strings.Contains(invalid.Body.String(), "server.invalid_data_policy_request") {
		t.Fatalf("facts PUT invalid = %d %s", invalid.Code, invalid.Body.String())
	}
}

func TestDataPolicyHTTPCrossSectionalResearchPolicyUsesIndependentRoute(t *testing.T) {
	auth := &dataPolicyHTTPAuthenticatorFake{principal: dataPolicyHTTPTestPrincipal(platformsecurity.AuthMethodOwnerSession)}
	current := dataPolicyHTTPTestCurrent()
	current.Record.PolicyRef = marketdataauthorization.CrossSectionalResearchPolicyRef
	manager := &dataPolicyHTTPRefManagerFake{
		dataPolicyHTTPManagerFake: &dataPolicyHTTPManagerFake{},
		refCurrent:                current,
	}
	handler := newDataPolicyHTTPTestHandler(t, auth, manager)

	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, httptest.NewRequest(
		http.MethodGet, "/api/owner/data/cross-sectional-research-access-policy", nil,
	))
	if getResponse.Code != http.StatusOK {
		t.Fatalf("cross-sectional policy GET = %d %s", getResponse.Code, getResponse.Body.String())
	}
	var body dataPolicyResponse
	if err := json.Unmarshal(getResponse.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.PolicyRef != marketdataauthorization.CrossSectionalResearchPolicyRef ||
		len(manager.currentRefs) != 1 || manager.currentRefs[0] != marketdataauthorization.CrossSectionalResearchPolicyRef {
		t.Fatalf("cross-sectional policy GET reused another data class: body=%+v refs=%v", body, manager.currentRefs)
	}

	saveBody := `{
		"policy":{
			"status":"approved",
			"allowed_subjects":["principal:service:quant"],
			"allowed_purposes":["quant_analysis"],
			"required_scopes":["data:read"],
			"effective_at":"2026-11-23T11:59:00Z",
			"expires_at":null
		}
	}`
	saveRequest := httptest.NewRequest(
		http.MethodPut, "/api/owner/data/cross-sectional-research-access-policy",
		strings.NewReader(saveBody),
	)
	saveRequest.Header.Set("Content-Type", "application/json")
	saveResponse := httptest.NewRecorder()
	handler.ServeHTTP(saveResponse, saveRequest)
	if saveResponse.Code != http.StatusOK {
		t.Fatalf("cross-sectional policy PUT = %d %s", saveResponse.Code, saveResponse.Body.String())
	}
	if manager.refSaveCalled != 1 || len(manager.savedRefs) != 1 ||
		manager.savedRefs[0] != marketdataauthorization.CrossSectionalResearchPolicyRef {
		t.Fatalf("cross-sectional policy PUT used another data class: calls=%d refs=%v",
			manager.refSaveCalled, manager.savedRefs)
	}
}
