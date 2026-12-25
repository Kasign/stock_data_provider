package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	platformfault "example.com/stock-analysis-flow/internal/platform/fault"
	"example.com/stock-analysis-flow/internal/platform/observability"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
)

type ownerSessionLifecycleAuthenticator interface {
	ownerSessionRequestAuthenticator
	ValidateLoginOrigin(*http.Request) error
	RefreshCSRFToken(*http.Request) (*http.Request, *http.Cookie, string, error)
}

type ownerSessionHTTPHandler struct {
	lifecycle     *serversecurity.SessionLifecycleService
	credentials   platformsecurity.CredentialStore
	authenticator ownerSessionLifecycleAuthenticator
	cookie        platformsecurity.SessionCookieConfig
	resetState    *ownerSessionResetState
	setupMu       sync.Mutex
}

type ownerSessionResponse struct {
	SchemaVersion string `json:"schema_version"`
	Authenticated bool   `json:"authenticated"`
	CSRFToken     string `json:"csrf_token,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
}

type ownerLoginRequest struct {
	Password string `json:"password"`
}

type ownerPasswordChangeRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type ownerPasswordSetupRequest struct {
	NewPassword string `json:"new_password"`
}

type ownerPasswordLoginRequest struct {
	Enabled     bool   `json:"enabled"`
	NewPassword string `json:"new_password,omitempty"`
}

type ownerSetupStatusResponse struct {
	SchemaVersion string `json:"schema_version"`
	Mode          string `json:"mode"`
}

func newOwnerSessionHTTPHandler(composition *ownerSessionComposition, cookie platformsecurity.SessionCookieConfig) (http.Handler, error) {
	if composition == nil || composition.lifecycle == nil || composition.credentials == nil || composition.resetState == nil || composition.authenticator == nil {
		return nil, errors.New("Owner Session composition is required")
	}
	authenticator, ok := composition.authenticator.(ownerSessionLifecycleAuthenticator)
	if !ok {
		return nil, errors.New("Owner Session lifecycle authenticator is required")
	}
	h := &ownerSessionHTTPHandler{
		lifecycle: composition.lifecycle, credentials: composition.credentials,
		authenticator: authenticator, cookie: cookie, resetState: composition.resetState,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/owner/setup", h.setupStatus)
	mux.HandleFunc("POST /api/v1/owner/setup", h.setupPassword)
	mux.HandleFunc("POST /api/v1/owner/session", h.login)
	mux.HandleFunc("POST /api/v1/owner/session/anonymous", h.anonymousSession)
	mux.HandleFunc("PUT /api/v1/owner/password-login", h.setPasswordLogin)
	mux.HandleFunc("GET /api/v1/owner/session", h.current)
	mux.HandleFunc("DELETE /api/v1/owner/session", h.logout)
	mux.HandleFunc("POST /api/v1/owner/session/rotate", h.rotate)
	mux.HandleFunc("POST /api/v1/owner/session/csrf", h.refreshCSRF)
	mux.HandleFunc("PUT /api/v1/owner/password", h.changePassword)
	return mux, nil
}

func (h *ownerSessionHTTPHandler) setupStatus(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	credential, err := h.credentials.GetOwnerCredential(r.Context())
	mode := "login"
	if isOwnerCredentialMissing(err) {
		if h.resetState.SetupAllowed() {
			mode = "setup_required"
		} else {
			mode = "setup_blocked"
		}
	} else if err != nil {
		h.writeError(w, r, err)
		return
	} else if h.resetState.Required() {
		mode = "reset_required"
	} else if _, ok := h.credentials.(platformsecurity.OwnerPasswordLoginStore); ok && !credential.PasswordLoginEnabled {
		mode = "open"
	}
	h.writeJSON(w, http.StatusOK, ownerSetupStatusResponse{SchemaVersion: "1.0.0", Mode: mode})
}

func (h *ownerSessionHTTPHandler) setupPassword(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	if err := h.authenticator.ValidateLoginOrigin(r); err != nil {
		h.writeError(w, r, err)
		return
	}
	var input ownerPasswordSetupRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_owner_password_setup", "Owner password setup request is invalid", err))
		return
	}
	h.setupMu.Lock()
	defer h.setupMu.Unlock()
	_, err := h.credentials.GetOwnerCredential(r.Context())
	if err != nil && !isOwnerCredentialMissing(err) {
		h.writeError(w, r, err)
		return
	}
	allowReset := h.resetState.Required()
	if isOwnerCredentialMissing(err) && !h.resetState.SetupAllowed() {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_setup_disabled", "Initial Owner password setup is disabled by server configuration", nil))
		return
	}
	if err == nil && !allowReset {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_setup_not_required", "Owner password setup is not required", nil))
		return
	}
	issue, err := h.lifecycle.SetOwnerPassword(r.Context(), []byte(input.NewPassword), allowReset, observability.FromContext(r.Context()))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.resetState.Complete()
	http.SetCookie(w, issue.Cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{
		SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: issue.CSRFToken,
		ExpiresAt: issue.Cookie.Expires.UTC().Format(time.RFC3339Nano),
	})
}

// anonymousSession 在关闭密码登录时为当前浏览器签发 Owner Session。
func (h *ownerSessionHTTPHandler) anonymousSession(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	if err := h.authenticator.ValidateLoginOrigin(r); err != nil {
		h.writeError(w, r, err)
		return
	}
	credential, err := h.credentials.GetOwnerCredential(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if h.resetState.Required() {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_reset_required", "Owner password reset is required", nil))
		return
	}
	if credential.PasswordLoginEnabled {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_login_required", "Owner password login is enabled", nil))
		return
	}
	if _, ok := h.credentials.(platformsecurity.OwnerPasswordLoginStore); !ok {
		h.writeError(w, r, platformfault.New(platformfault.ClassUnavailable, "server.owner_password_login_setting_unavailable", "Owner password login setting is unavailable", nil))
		return
	}
	issue, err := h.lifecycle.CreateOwnerSession(r.Context(), observability.FromContext(r.Context()))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	http.SetCookie(w, issue.Cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: issue.CSRFToken, ExpiresAt: issue.Cookie.Expires.UTC().Format(time.RFC3339Nano)})
}

// setPasswordLogin 关闭时保留当前 Session；重新开启时设置新密码并撤销旧 Session。
func (h *ownerSessionHTTPHandler) setPasswordLogin(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	_, sessionCookie, authErr := h.authenticator.Authenticate(r)
	if authErr != nil {
		h.writeError(w, r, authErr)
		return
	}
	store, ok := h.credentials.(platformsecurity.OwnerPasswordLoginStore)
	if !ok {
		h.writeError(w, r, platformfault.New(platformfault.ClassUnavailable, "server.owner_password_login_setting_unavailable", "Owner password login setting is unavailable", nil))
		return
	}
	var input ownerPasswordLoginRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_owner_password_login_setting", "Owner password login setting is invalid", err))
		return
	}
	if input.Enabled {
		// 只有当前密码登录处于关闭状态时，才允许通过该接口设置新密码重新开启。
		// 已启用密码登录时，修改密码必须走验证旧密码的独立接口。
		credential, err := h.credentials.GetOwnerCredential(r.Context())
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		if credential.PasswordLoginEnabled {
			h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_login_already_enabled", "Owner password login is already enabled; use password change with the current password", nil))
			return
		}
		issue, err := h.lifecycle.SetOwnerPassword(r.Context(), []byte(input.NewPassword), true, observability.FromContext(r.Context()))
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		h.resetState.Complete()
		http.SetCookie(w, issue.Cookie)
		h.writeJSON(w, http.StatusOK, ownerSessionResponse{SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: issue.CSRFToken, ExpiresAt: issue.Cookie.Expires.UTC().Format(time.RFC3339Nano)})
		return
	}
	if input.NewPassword != "" {
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_owner_password_login_setting", "A new password is only accepted when enabling password login", nil))
		return
	}
	if err := store.SetOwnerPasswordLoginEnabled(r.Context(), false); err != nil {
		h.writeError(w, r, err)
		return
	}
	if sessionCookie != nil {
		http.SetCookie(w, sessionCookie)
	}
	h.writeJSON(w, http.StatusOK, ownerSetupStatusResponse{SchemaVersion: "1.0.0", Mode: "open"})
}
func isOwnerCredentialMissing(err error) bool {
	if err == nil {
		return false
	}
	var value *platformfault.Fault
	return errors.As(err, &value) && value.Class == platformfault.ClassNotFound
}

func (h *ownerSessionHTTPHandler) login(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	if err := h.authenticator.ValidateLoginOrigin(r); err != nil {
		h.writeError(w, r, err)
		return
	}
	resetRequired := h.resetState.Required()
	credential, credentialErr := h.credentials.GetOwnerCredential(r.Context())
	if resetRequired || isOwnerCredentialMissing(credentialErr) {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_setup_required", "Owner password setup must be completed before login", nil))
		return
	}
	if credentialErr != nil {
		h.writeError(w, r, credentialErr)
		return
	}
	if _, ok := h.credentials.(platformsecurity.OwnerPasswordLoginStore); ok && !credential.PasswordLoginEnabled {
		h.writeError(w, r, platformfault.New(platformfault.ClassConflict, "server.owner_password_login_disabled", "Owner password login is disabled", nil))
		return
	}
	var input ownerLoginRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_owner_login_request", "login request is invalid", err))
		return
	}
	sourceIP, err := remoteClientIP(r.RemoteAddr)
	if err != nil {
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_login_source", "login source is invalid", err))
		return
	}
	issue, err := h.lifecycle.Login(r.Context(), serversecurity.LoginInput{
		Password: []byte(input.Password), SourceIP: sourceIP, RequestID: observability.FromContext(r.Context()),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	http.SetCookie(w, issue.Cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{
		SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: issue.CSRFToken,
		ExpiresAt: issue.Cookie.Expires.UTC().Format(time.RFC3339Nano),
	})
}

func (h *ownerSessionHTTPHandler) current(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	authenticated, cookie, err := h.authenticator.Authenticate(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	_ = authenticated
	http.SetCookie(w, cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{
		SchemaVersion: "1.0.0", Authenticated: true,
		ExpiresAt: cookie.Expires.UTC().Format(time.RFC3339Nano),
	})
}

func (h *ownerSessionHTTPHandler) refreshCSRF(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	_, cookie, csrfToken, err := h.authenticator.RefreshCSRFToken(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	http.SetCookie(w, cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{
		SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: csrfToken,
	})
}

func (h *ownerSessionHTTPHandler) logout(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	_, _, err := h.authenticator.Authenticate(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	rawToken, err := h.rawSessionToken(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	cookie, err := h.lifecycle.Logout(r.Context(), rawToken, observability.FromContext(r.Context()))
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ownerSessionHTTPHandler) rotate(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	_, _, err := h.authenticator.Authenticate(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	rawToken, err := h.rawSessionToken(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	issue, err := h.lifecycle.RotateSession(r.Context(), rawToken, observability.FromContext(r.Context()))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	http.SetCookie(w, issue.Cookie)
	h.writeJSON(w, http.StatusOK, ownerSessionResponse{
		SchemaVersion: "1.0.0", Authenticated: true, CSRFToken: issue.CSRFToken,
		ExpiresAt: issue.Cookie.Expires.UTC().Format(time.RFC3339Nano),
	})
}

func (h *ownerSessionHTTPHandler) changePassword(w http.ResponseWriter, r *http.Request) {
	h.noStore(w)
	_, _, err := h.authenticator.Authenticate(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var input ownerPasswordChangeRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		h.writeError(w, r, platformfault.New(platformfault.ClassValidation, "server.invalid_password_change", "password change request is invalid", err))
		return
	}
	if err := h.lifecycle.ChangePassword(r.Context(), []byte(input.CurrentPassword), []byte(input.NewPassword),
		observability.FromContext(r.Context())); err != nil {
		h.writeError(w, r, err)
		return
	}
	cookie, err := platformsecurity.ClearSessionCookie(h.cookie)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	http.SetCookie(w, cookie)
	w.WriteHeader(http.StatusNoContent)
}

func (h *ownerSessionHTTPHandler) rawSessionToken(r *http.Request) (string, error) {
	var value string
	count := 0
	for _, cookie := range r.Cookies() {
		if cookie.Name == h.cookie.Name {
			count++
			value = cookie.Value
		}
	}
	if count != 1 || value == "" {
		return "", platformfault.New(platformfault.ClassUnauthenticated, "server.session_unauthenticated", "authentication required", nil)
	}
	return value, nil
}

func (h *ownerSessionHTTPHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var value *platformfault.Fault
	if errors.As(err, &value) && value != nil && value.Code == "server.owner_login_rate_limited" {
		writePublicError(w, r, http.StatusTooManyRequests, publicError{
			Class: string(value.Class), Code: value.Code, Message: value.SafeMessage,
		})
		return
	}
	if writePlatformFault(w, r, err) {
		return
	}
	writePublicError(w, r, http.StatusInternalServerError, publicError{
		Class: string(platformfault.ClassInternal), Code: "server.owner_session_failed",
		Message: "owner session operation failed",
	})
}

func (h *ownerSessionHTTPHandler) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (h *ownerSessionHTTPHandler) noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func decodeOwnerJSON(r *http.Request, target any) error {
	if r == nil || r.Body == nil {
		return errors.New("application/json request body is required")
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || !strings.EqualFold(mediaType, "application/json") {
		return errors.New("application/json request body is required")
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain exactly one JSON value")
		}
		return err
	}
	return nil
}

func remoteClientIP(remoteAddr string) (net.IP, error) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		return nil, fmt.Errorf("invalid direct peer address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, errors.New("direct peer is not an IP address")
	}
	return ip, nil
}
