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
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformfault "example.com/stock-analysis-flow/internal/platform/fault"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
)

type ownerHTTPTestCredentials struct {
	credential           platformsecurity.OwnerCredential
	passwordLoginEnabled bool
}

func (s *ownerHTTPTestCredentials) GetOwnerCredential(context.Context) (platformsecurity.OwnerCredential, error) {
	if s.credential.Subject == "" {
		return platformsecurity.OwnerCredential{}, platformfault.New(platformfault.ClassNotFound, "platform.owner_credential_not_found", "Owner credential not found", nil)
	}
	credential := s.credential
	credential.PasswordLoginEnabled = s.passwordLoginEnabled
	return credential, nil
}
func (s *ownerHTTPTestCredentials) InitializeOwnerCredential(_ context.Context, hash string) (platformsecurity.OwnerCredential, error) {
	if s.credential.Subject != "" {
		return platformsecurity.OwnerCredential{}, errors.New("credential already exists")
	}
	s.credential = platformsecurity.OwnerCredential{Subject: "owner", CredentialVersion: 1, PasswordHash: hash, PasswordLoginEnabled: true}
	s.passwordLoginEnabled = true
	return s.credential, nil
}
func (s *ownerHTTPTestCredentials) UpdateOwnerPassword(_ context.Context, version uint64, hash string) (platformsecurity.OwnerCredential, error) {
	if version != s.credential.CredentialVersion {
		return platformsecurity.OwnerCredential{}, errors.New("credential version conflict")
	}
	s.credential.PasswordHash = hash
	s.credential.CredentialVersion++
	s.passwordLoginEnabled = true
	return s.credential, nil
}

func (s *ownerHTTPTestCredentials) SetOwnerPasswordLoginEnabled(_ context.Context, enabled bool) error {
	s.passwordLoginEnabled = enabled
	return nil
}

type ownerHTTPTestSessions struct {
	records     map[string]platformsecurity.SessionRecord
	touches     int
	csrfTouches int
}

func (s *ownerHTTPTestSessions) Create(_ context.Context, digest string, record platformsecurity.SessionRecord) error {
	if s.records == nil {
		s.records = make(map[string]platformsecurity.SessionRecord)
	}
	if _, exists := s.records[digest]; exists {
		return platformsecurity.ErrSessionConflict
	}
	s.records[digest] = record
	return nil
}
func (s *ownerHTTPTestSessions) LookupAndTouch(_ context.Context, digest string, now time.Time, idle time.Duration) (platformsecurity.SessionRecord, error) {
	s.touches++
	record, ok := s.records[digest]
	if !ok {
		return platformsecurity.SessionRecord{}, platformsecurity.ErrSessionNotFound
	}
	record.LastSeenAt = now
	record.IdleExpiresAt = minOwnerHTTPTime(now.Add(idle), record.AbsoluteExpiresAt)
	s.records[digest] = record
	return record, nil
}
func (s *ownerHTTPTestSessions) LookupAndTouchWithCSRF(_ context.Context, digest, csrfDigest string, now time.Time, idle time.Duration) (platformsecurity.SessionRecord, error) {
	s.csrfTouches++
	record, ok := s.records[digest]
	if !ok {
		return platformsecurity.SessionRecord{}, platformsecurity.ErrSessionNotFound
	}
	if record.CSRFTokenDigest != csrfDigest {
		return platformsecurity.SessionRecord{}, platformsecurity.ErrSessionCSRFRejected
	}
	record.LastSeenAt = now
	record.IdleExpiresAt = minOwnerHTTPTime(now.Add(idle), record.AbsoluteExpiresAt)
	s.records[digest] = record
	return record, nil
}
func (s *ownerHTTPTestSessions) Rotate(_ context.Context, oldDigest, newDigest string, record platformsecurity.SessionRecord, _ time.Time) error {
	if _, ok := s.records[oldDigest]; !ok {
		return platformsecurity.ErrSessionNotFound
	}
	delete(s.records, oldDigest)
	s.records[newDigest] = record
	return nil
}
func (s *ownerHTTPTestSessions) RotateCSRFToken(_ context.Context, digest, newCSRFDigest string, version uint64, now time.Time, idle time.Duration) (platformsecurity.SessionRecord, error) {
	record, ok := s.records[digest]
	if !ok || record.CredentialVersion != version {
		return platformsecurity.SessionRecord{}, platformsecurity.ErrSessionNotFound
	}
	record.CSRFTokenDigest = newCSRFDigest
	record.LastSeenAt = now
	record.IdleExpiresAt = minOwnerHTTPTime(now.Add(idle), record.AbsoluteExpiresAt)
	s.records[digest] = record
	return record, nil
}
func (s *ownerHTTPTestSessions) Revoke(_ context.Context, digest string) error {
	delete(s.records, digest)
	return nil
}

type ownerHTTPTestRateLimiter struct{}

func (ownerHTTPTestRateLimiter) Check(context.Context, string, string) (platformsecurity.LoginRateLimitResult, error) {
	return platformsecurity.LoginRateLimitResult{Allowed: true}, nil
}
func (ownerHTTPTestRateLimiter) RecordFailure(context.Context, string, string, platformsecurity.LoginRateLimitPolicy) (platformsecurity.LoginRateLimitResult, error) {
	return platformsecurity.LoginRateLimitResult{Allowed: true}, nil
}
func (ownerHTTPTestRateLimiter) ResetAccount(context.Context, string) error { return nil }

type ownerHTTPTestHasher struct{}

func (ownerHTTPTestHasher) Hash(password []byte) (string, error) {
	return "hash:" + string(password), nil
}
func (ownerHTTPTestHasher) Verify(encoded string, password []byte) (bool, error) {
	return encoded == "hash:"+string(password), nil
}

type ownerHTTPTestAudit struct{}

func (ownerHTTPTestAudit) Write(context.Context, platformsecurity.SecurityAuditEvent) error {
	return nil
}

func minOwnerHTTPTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func newOwnerHTTPTestHandler(t *testing.T, sessions *ownerHTTPTestSessions, credentials *ownerHTTPTestCredentials) http.Handler {
	return newOwnerHTTPTestHandlerWithReset(t, sessions, credentials, false)
}

func newOwnerHTTPTestHandlerWithReset(t *testing.T, sessions *ownerHTTPTestSessions, credentials *ownerHTTPTestCredentials, resetRequired bool, setupEnabled ...bool) http.Handler {
	t.Helper()
	if credentials.credential.Subject != "" && !credentials.passwordLoginEnabled {
		credentials.passwordLoginEnabled = true
	}
	cookie := platformsecurity.SessionCookieConfig{
		Name: "__Secure-owner_session", Path: "/api", Secure: true, SameSite: http.SameSiteLaxMode,
	}
	policy := platformsecurity.LoginRateLimitPolicy{
		AccountMaxFailures: 5, IPMaxFailures: 10, Window: time.Minute,
		BaseBackoff: time.Second, MaxBackoff: time.Minute,
	}
	lifecycle, err := serversecurity.NewSessionLifecycleService(serversecurity.SessionLifecycleDependencies{
		Credentials: credentials, Sessions: sessions, RateLimiter: ownerHTTPTestRateLimiter{},
		Hasher: ownerHTTPTestHasher{}, Audit: ownerHTTPTestAudit{},
	}, serversecurity.SessionLifecycleConfig{
		Cookie: cookie, IdleTTL: time.Hour, AbsoluteTTL: 24 * time.Hour,
		RateLimitPolicy: policy,
	})
	if err != nil {
		t.Fatal(err)
	}
	setupAllowed := true
	if len(setupEnabled) > 0 {
		setupAllowed = setupEnabled[0]
	}
	resetState := &ownerSessionResetState{required: resetRequired, setupEnabled: setupAllowed}
	sessionCredentials := ownerSessionCredentialGate{credentials: credentials, resetState: resetState}
	authenticator, err := serversecurity.NewSessionAuthenticator(sessions, sessionCredentials, serversecurity.SessionAuthenticatorConfig{
		Cookie: cookie, PublicOrigin: "https://stocks.example.com", CSRFHeader: "X-CSRF-Token", IdleTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	composition := &ownerSessionComposition{
		lifecycle: lifecycle, credentials: credentials, authenticator: authenticator,
		cookie: cookie, resetState: resetState,
		dataPolicyManager: &ownerHTTPTestDataPolicyManager{},
	}
	ownerToken := strings.Repeat("a", 43)
	env := platformconfigForOwnerHTTP(ownerToken)
	bearer, err := platformsecurity.NewAuthenticator(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	health := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	marketData := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler, err := newHTTPHandler(bearer, health, marketData, composition)
	if err != nil {
		t.Fatal(err)
	}
	handler, err = newHTTPMiddleware(handler, httpMiddlewareConfig{maxRequestBodyBytes: 64 * 1024, maxConcurrentRequests: 8})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

type ownerHTTPTestDataPolicyManager struct{}

func (ownerHTTPTestDataPolicyManager) CurrentFor(context.Context, string) (marketdataauthorization.CurrentPolicy, error) {
	return marketdataauthorization.CurrentPolicy{}, marketdataapplication.ErrDataPolicyNotPublished
}

func (ownerHTTPTestDataPolicyManager) PublishFor(context.Context, string, string, string, marketdataauthorization.DataAccessPolicy) (marketdataauthorization.CurrentPolicy, error) {
	return marketdataauthorization.CurrentPolicy{}, marketdataapplication.ErrDataPolicyInvalidChange
}

func platformconfigForOwnerHTTP(token string) platformconfig.Secret {
	return platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == "PLATFORM_ADMIN_TOKEN" {
			return token, true
		}
		return "", false
	}).Secret("PLATFORM_ADMIN_TOKEN")
}

func TestOwnerSessionSetupCanBeDisabledByServerConfig(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{}
	handler := newOwnerHTTPTestHandlerWithReset(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials, false, false)
	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/setup", nil))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"mode":"setup_blocked"`) {
		t.Fatalf("setup status = %d %s, want setup_blocked", status.Code, status.Body.String())
	}
	request := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/setup", strings.NewReader(`{"new_password":"new-owner-password"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://stocks.example.com")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "server.owner_password_setup_disabled") {
		t.Fatalf("setup while disabled = %d %s, want 409", recorder.Code, recorder.Body.String())
	}
}

func TestOwnerAnonymousSessionCannotBypassForcedPasswordReset(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{
		credential:           platformsecurity.OwnerCredential{Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1},
		passwordLoginEnabled: false,
	}
	handler := newOwnerHTTPTestHandlerWithReset(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials, true)
	request := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session/anonymous", nil)
	request.Header.Set("Origin", "https://stocks.example.com")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "server.owner_password_reset_required") {
		t.Fatalf("anonymous session during forced reset = %d %s, want 409", recorder.Code, recorder.Body.String())
	}
}

func TestOwnerPasswordLoginCanBeDisabledAndReenabledWithNewPassword(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1}, passwordLoginEnabled: true}
	sessions := &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}
	handler := newOwnerHTTPTestHandler(t, sessions, credentials)
	login := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session", strings.NewReader(`{"password":"correct"}`))
	login.Header.Set("Content-Type", "application/json")
	login.Header.Set("Origin", "https://stocks.example.com")
	login.RemoteAddr = "192.0.2.10:4321"
	loginRecorder := httptest.NewRecorder()
	handler.ServeHTTP(loginRecorder, login)
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("login = %d %s", loginRecorder.Code, loginRecorder.Body.String())
	}
	var loginBody ownerSessionResponse
	if err := json.Unmarshal(loginRecorder.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	oldCookie := loginRecorder.Result().Cookies()[0]
	// 密码登录仍启用时，不能借助“重新开启”接口绕过旧密码验证来替换密码。
	prematureEnable := httptest.NewRequest(http.MethodPut, "https://stocks.example.com/api/v1/owner/password-login", strings.NewReader(`{"enabled":true,"new_password":"bypass-old-password"}`))
	prematureEnable.Header.Set("Content-Type", "application/json")
	prematureEnable.Header.Set("Origin", "https://stocks.example.com")
	prematureEnable.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	prematureEnable.AddCookie(oldCookie)
	prematureEnableRecorder := httptest.NewRecorder()
	handler.ServeHTTP(prematureEnableRecorder, prematureEnable)
	if prematureEnableRecorder.Code != http.StatusConflict {
		t.Fatalf("re-enable while already enabled = %d %s, want 409", prematureEnableRecorder.Code, prematureEnableRecorder.Body.String())
	}
	if credentials.credential.CredentialVersion != 1 || credentials.credential.PasswordHash != "hash:correct" {
		t.Fatalf("password changed without old-password verification: %+v", credentials.credential)
	}
	disable := httptest.NewRequest(http.MethodPut, "https://stocks.example.com/api/v1/owner/password-login", strings.NewReader(`{"enabled":false}`))
	disable.Header.Set("Content-Type", "application/json")
	disable.Header.Set("Origin", "https://stocks.example.com")
	disable.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	disable.AddCookie(oldCookie)
	disabled := httptest.NewRecorder()
	handler.ServeHTTP(disabled, disable)
	if disabled.Code != http.StatusOK || !strings.Contains(disabled.Body.String(), `"mode":"open"`) {
		t.Fatalf("disable password login = %d %s", disabled.Code, disabled.Body.String())
	}
	anonymous := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session/anonymous", nil)
	anonymous.Header.Set("Origin", "https://stocks.example.com")
	anonymousRecorder := httptest.NewRecorder()
	handler.ServeHTTP(anonymousRecorder, anonymous)
	if anonymousRecorder.Code != http.StatusOK {
		t.Fatalf("anonymous session = %d %s", anonymousRecorder.Code, anonymousRecorder.Body.String())
	}
	var anonymousBody ownerSessionResponse
	if err := json.Unmarshal(anonymousRecorder.Body.Bytes(), &anonymousBody); err != nil {
		t.Fatal(err)
	}
	newCookie := anonymousRecorder.Result().Cookies()[0]
	enable := httptest.NewRequest(http.MethodPut, "https://stocks.example.com/api/v1/owner/password-login", strings.NewReader(`{"enabled":true,"new_password":"new-owner-password"}`))
	enable.Header.Set("Content-Type", "application/json")
	enable.Header.Set("Origin", "https://stocks.example.com")
	enable.Header.Set("X-CSRF-Token", anonymousBody.CSRFToken)
	enable.AddCookie(newCookie)
	enabled := httptest.NewRecorder()
	handler.ServeHTTP(enabled, enable)
	if enabled.Code != http.StatusOK {
		t.Fatalf("enable password login = %d %s", enabled.Code, enabled.Body.String())
	}
	if credentials.credential.CredentialVersion != 2 || !credentials.passwordLoginEnabled || credentials.credential.PasswordHash != "hash:new-owner-password" {
		t.Fatalf("password was not replaced: %+v", credentials.credential)
	}
	oldSession := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
	oldSession.AddCookie(oldCookie)
	oldSessionRecorder := httptest.NewRecorder()
	handler.ServeHTTP(oldSessionRecorder, oldSession)
	if oldSessionRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("old session after password reset = %d, want 401", oldSessionRecorder.Code)
	}
}

func TestOwnerSessionFirstSetupAndForcedReset(t *testing.T) {
	for _, tc := range []struct {
		name        string
		credential  platformsecurity.OwnerCredential
		reset       bool
		wantMode    string
		wantVersion uint64
	}{
		{name: "first setup", wantMode: "setup_required", wantVersion: 1},
		{name: "forced reset", credential: platformsecurity.OwnerCredential{Subject: "owner", CredentialVersion: 3, PasswordHash: "hash:old"}, reset: true, wantMode: "reset_required", wantVersion: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credentials := &ownerHTTPTestCredentials{credential: tc.credential}
			handler := newOwnerHTTPTestHandlerWithReset(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials, tc.reset)
			status := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/setup", nil)
			statusRecorder := httptest.NewRecorder()
			handler.ServeHTTP(statusRecorder, status)
			if statusRecorder.Code != http.StatusOK || !strings.Contains(statusRecorder.Body.String(), tc.wantMode) {
				t.Fatalf("setup status = %d %s, want %s", statusRecorder.Code, statusRecorder.Body.String(), tc.wantMode)
			}
			if tc.reset {
				rawToken, digest, tokenErr := platformsecurity.NewSessionToken()
				if tokenErr != nil {
					t.Fatal(tokenErr)
				}
				_, csrfDigest, csrfErr := platformsecurity.NewCSRFToken()
				if csrfErr != nil {
					t.Fatal(csrfErr)
				}
				now := time.Now().UTC()
				sessions := &ownerHTTPTestSessions{records: map[string]platformsecurity.SessionRecord{
					digest: {Subject: "owner", CreatedAt: now, LastSeenAt: now, IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(24 * time.Hour), CredentialVersion: tc.credential.CredentialVersion, CSRFTokenDigest: csrfDigest},
				}}
				handler = newOwnerHTTPTestHandlerWithReset(t, sessions, credentials, tc.reset)
				oldSession := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
				oldSession.Header.Set("Origin", "https://stocks.example.com")
				oldSession.AddCookie(&http.Cookie{Name: "__Secure-owner_session", Value: rawToken, Path: "/api", Secure: true})
				oldSessionRecorder := httptest.NewRecorder()
				handler.ServeHTTP(oldSessionRecorder, oldSession)
				if oldSessionRecorder.Code != http.StatusUnauthorized {
					t.Fatalf("old Session during forced reset = %d %s, want 401", oldSessionRecorder.Code, oldSessionRecorder.Body.String())
				}
			}
			login := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session", strings.NewReader(`{"password":"old"}`))
			login.Header.Set("Content-Type", "application/json")
			login.Header.Set("Origin", "https://stocks.example.com")
			loginRecorder := httptest.NewRecorder()
			handler.ServeHTTP(loginRecorder, login)
			if loginRecorder.Code != http.StatusConflict || !strings.Contains(loginRecorder.Body.String(), "server.owner_password_setup_required") {
				t.Fatalf("login during setup mode = %d %s, want forced setup rejection", loginRecorder.Code, loginRecorder.Body.String())
			}
			request := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/setup", strings.NewReader(`{"new_password":"new-owner-password"}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "https://stocks.example.com")
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"authenticated":true`) {
				t.Fatalf("password setup = %d %s", recorder.Code, recorder.Body.String())
			}
			if credentials.credential.CredentialVersion != tc.wantVersion || credentials.credential.PasswordHash != "hash:new-owner-password" {
				t.Fatalf("credential after setup = %+v", credentials.credential)
			}
			cookies := recorder.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("setup should establish a Session cookie")
			}
			current := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
			current.Header.Set("Origin", "https://stocks.example.com")
			current.AddCookie(cookies[0])
			currentRecorder := httptest.NewRecorder()
			handler.ServeHTTP(currentRecorder, current)
			if currentRecorder.Code != http.StatusOK {
				t.Fatalf("new Session after setup = %d %s", currentRecorder.Code, currentRecorder.Body.String())
			}
			statusRecorder = httptest.NewRecorder()
			handler.ServeHTTP(statusRecorder, httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/setup", nil))
			if !strings.Contains(statusRecorder.Body.String(), `"mode":"login"`) {
				t.Fatalf("setup mode should return to login after success: %s", statusRecorder.Body.String())
			}
		})
	}
}

func TestOwnerSessionHTTPLoginRefreshCSRFAndLogout(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{
		Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1,
	}}
	sessions := &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}
	handler := newOwnerHTTPTestHandler(t, sessions, credentials)

	login := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session", strings.NewReader(`{"password":"correct"}`))
	login.Header.Set("Content-Type", "application/json; charset=utf-8")
	login.Header.Set("Origin", "https://stocks.example.com")
	login.RemoteAddr = "192.0.2.10:4321"
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginResponse.Code, loginResponse.Body.String())
	}
	cookies := loginResponse.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value == "" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("login did not issue a secure HttpOnly cookie: %+v", cookies)
	}
	csrfToken := struct {
		CSRFToken string `json:"csrf_token"`
	}{}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &csrfToken); err != nil || csrfToken.CSRFToken == "" {
		t.Fatalf("login did not return CSRF token: %v body=%s", err, loginResponse.Body.String())
	}

	current := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
	current.AddCookie(cookies[0])
	currentResponse := httptest.NewRecorder()
	handler.ServeHTTP(currentResponse, current)
	if currentResponse.Code != http.StatusOK {
		t.Fatalf("current session status=%d body=%s", currentResponse.Code, currentResponse.Body.String())
	}

	refresh := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session/csrf", nil)
	refresh.AddCookie(cookies[0])
	refresh.Header.Set("Origin", "https://stocks.example.com")
	refreshResponse := httptest.NewRecorder()
	handler.ServeHTTP(refreshResponse, refresh)
	if refreshResponse.Code != http.StatusOK {
		t.Fatalf("CSRF refresh status=%d body=%s", refreshResponse.Code, refreshResponse.Body.String())
	}
	var refreshed struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(refreshResponse.Body.Bytes(), &refreshed); err != nil || refreshed.CSRFToken == "" || refreshed.CSRFToken == csrfToken.CSRFToken {
		t.Fatalf("CSRF refresh did not rotate token: %v body=%s", err, refreshResponse.Body.String())
	}

	digest, err := platformsecurity.SessionTokenDigest(cookies[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	recordBefore := sessions.records[digest]
	badWrite := httptest.NewRequest(http.MethodDelete, "https://stocks.example.com/api/v1/owner/session", nil)
	badWrite.AddCookie(cookies[0])
	badWrite.Header.Set("Origin", "https://stocks.example.com")
	badWrite.Header.Set("X-CSRF-Token", csrfToken.CSRFToken)
	badWriteResponse := httptest.NewRecorder()
	handler.ServeHTTP(badWriteResponse, badWrite)
	if badWriteResponse.Code != http.StatusForbidden {
		t.Fatalf("old CSRF status=%d body=%s", badWriteResponse.Code, badWriteResponse.Body.String())
	}
	if sessions.records[digest].LastSeenAt != recordBefore.LastSeenAt {
		t.Fatal("rejected CSRF changed session activity")
	}

	logout := httptest.NewRequest(http.MethodDelete, "https://stocks.example.com/api/v1/owner/session", nil)
	logout.AddCookie(cookies[0])
	logout.Header.Set("Origin", "https://stocks.example.com")
	logout.Header.Set("X-CSRF-Token", refreshed.CSRFToken)
	logoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(logoutResponse, logout)
	if logoutResponse.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", logoutResponse.Code, logoutResponse.Body.String())
	}
	if len(logoutResponse.Result().Cookies()) != 1 || logoutResponse.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("logout did not clear the Session Cookie")
	}
	if _, ok := sessions.records[digest]; ok {
		t.Fatal("logout did not revoke the Session")
	}
}

func TestOwnerSessionHTTPRejectsLoginOriginMismatch(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{
		Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1,
	}}
	handler := newOwnerHTTPTestHandler(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials)
	request := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session", strings.NewReader(`{"password":"correct"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin login status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestOwnerSessionHTTPRotateAndChangePassword(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{
		Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1,
	}}
	sessions := &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}
	handler := newOwnerHTTPTestHandler(t, sessions, credentials)

	login := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session", strings.NewReader(`{"password":"correct"}`))
	login.Header.Set("Content-Type", "application/json")
	login.Header.Set("Origin", "https://stocks.example.com")
	login.RemoteAddr = "192.0.2.10:4321"
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginResponse.Code, loginResponse.Body.String())
	}
	loginCookies := loginResponse.Result().Cookies()
	if len(loginCookies) != 1 {
		t.Fatalf("login cookie count=%d", len(loginCookies))
	}
	var loginBody ownerSessionResponse
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil || loginBody.CSRFToken == "" {
		t.Fatalf("login response missing CSRF token: %v", err)
	}
	oldDigest, err := platformsecurity.SessionTokenDigest(loginCookies[0].Value)
	if err != nil {
		t.Fatal(err)
	}

	rotate := httptest.NewRequest(http.MethodPost, "https://stocks.example.com/api/v1/owner/session/rotate", nil)
	rotate.AddCookie(loginCookies[0])
	rotate.Header.Set("Origin", "https://stocks.example.com")
	rotate.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	rotateResponse := httptest.NewRecorder()
	handler.ServeHTTP(rotateResponse, rotate)
	if rotateResponse.Code != http.StatusOK {
		t.Fatalf("rotate status=%d body=%s", rotateResponse.Code, rotateResponse.Body.String())
	}
	rotatedCookies := rotateResponse.Result().Cookies()
	if len(rotatedCookies) != 1 || rotatedCookies[0].Value == loginCookies[0].Value {
		t.Fatalf("rotation did not issue a new cookie: %+v", rotatedCookies)
	}
	if _, exists := sessions.records[oldDigest]; exists {
		t.Fatal("rotation did not revoke the previous session token")
	}
	var rotateBody ownerSessionResponse
	if err := json.Unmarshal(rotateResponse.Body.Bytes(), &rotateBody); err != nil || rotateBody.CSRFToken == "" || rotateBody.CSRFToken == loginBody.CSRFToken {
		t.Fatalf("rotation did not issue a new CSRF token: %v", err)
	}

	change := httptest.NewRequest(http.MethodPut, "https://stocks.example.com/api/v1/owner/password", strings.NewReader(`{"current_password":"correct","new_password":"new-correct"}`))
	change.AddCookie(rotatedCookies[0])
	change.Header.Set("Content-Type", "application/json")
	change.Header.Set("Origin", "https://stocks.example.com")
	change.Header.Set("X-CSRF-Token", rotateBody.CSRFToken)
	changeResponse := httptest.NewRecorder()
	handler.ServeHTTP(changeResponse, change)
	if changeResponse.Code != http.StatusNoContent {
		t.Fatalf("password change status=%d body=%s", changeResponse.Code, changeResponse.Body.String())
	}
	if credentials.credential.CredentialVersion != 2 || credentials.credential.PasswordHash != "hash:new-correct" {
		t.Fatalf("password change did not update credential version/hash: %+v", credentials.credential)
	}
	cleared := changeResponse.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatal("password change did not clear the current Session Cookie")
	}

	current := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
	current.AddCookie(rotatedCookies[0])
	currentResponse := httptest.NewRecorder()
	handler.ServeHTTP(currentResponse, current)
	if currentResponse.Code != http.StatusUnauthorized {
		t.Fatalf("old credential-version session status=%d body=%s", currentResponse.Code, currentResponse.Body.String())
	}
}

func TestOwnerSessionDoesNotInheritBearerOrAuthorizeLegacyRoutes(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{
		Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1,
	}}
	handler := newOwnerHTTPTestHandler(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials)

	ownerSessionOnLegacyRoute := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/readyz", nil)
	ownerSessionOnLegacyRoute.AddCookie(&http.Cookie{Name: "__Secure-owner_session", Value: strings.Repeat("a", 43)})
	legacyResponse := httptest.NewRecorder()
	handler.ServeHTTP(legacyResponse, ownerSessionOnLegacyRoute)
	if legacyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("Owner Session unexpectedly authorized legacy Owner Bearer route: status=%d", legacyResponse.Code)
	}

	bearerOnSessionRoute := httptest.NewRequest(http.MethodGet, "https://stocks.example.com/api/v1/owner/session", nil)
	bearerOnSessionRoute.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 43))
	bearerResponse := httptest.NewRecorder()
	handler.ServeHTTP(bearerResponse, bearerOnSessionRoute)
	if bearerResponse.Code != http.StatusUnauthorized {
		t.Fatalf("Owner Bearer unexpectedly authorized Owner Session route: status=%d", bearerResponse.Code)
	}
}

func TestOwnerSessionDataFactsPolicyRoutesAreMounted(t *testing.T) {
	credentials := &ownerHTTPTestCredentials{credential: platformsecurity.OwnerCredential{
		Subject: "owner", PasswordHash: "hash:correct", CredentialVersion: 1,
	}}
	handler := newOwnerHTTPTestHandler(t, &ownerHTTPTestSessions{records: make(map[string]platformsecurity.SessionRecord)}, credentials)

	tests := []struct {
		name, method, path string
	}{
		{name: "交易状态事实策略读取", method: http.MethodGet, path: "/api/v1/owner/data/security-status-facts-access-policy"},
		{name: "交易状态事实策略发布", method: http.MethodPost, path: "/api/v1/owner/data/security-status-facts-access-policy/versions"},
		{name: "盘口事实策略读取", method: http.MethodGet, path: "/api/v1/owner/data/order-book-facts-access-policy"},
		{name: "盘口事实策略发布", method: http.MethodPost, path: "/api/v1/owner/data/order-book-facts-access-policy/versions"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, "https://stocks.example.com"+test.path, nil)
			request.Header.Set("Origin", "https://stocks.example.com")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d (route must reach Owner Session authentication); body=%s",
					response.Code, http.StatusUnauthorized, response.Body.String())
			}
		})
	}
}
