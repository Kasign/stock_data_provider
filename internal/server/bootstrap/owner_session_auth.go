package bootstrap

import (
	"net/http"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

// authenticateOwnerSessionRequest 是 Owner HTTP API 共用的身份边界。
// 所有 Owner 写接口的 CSRF 校验仍由 authenticator.Authenticate 负责；这里统一拒绝 Bearer、
// 校验最终 Principal，并在认证器轮换 Cookie 时把新 Cookie 写回响应。
func authenticateOwnerSessionRequest(
	w http.ResponseWriter,
	r *http.Request,
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	serviceName string,
	forbiddenCode string,
) (*http.Request, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if authenticator == nil {
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.session_authentication_failed",
			Message: "authentication is unavailable",
		})
		return nil, false
	}
	if len(r.Header.Values("Authorization")) > 0 {
		status, code := http.StatusUnauthorized, "server.session_unauthenticated"
		if hasCookie(r, cookieName) {
			status, code = http.StatusBadRequest, "server.ambiguous_authentication"
		}
		writePublicError(w, r, status, publicError{
			Class: "unauthenticated", Code: code,
			Message: serviceName + " API requires Owner Session authentication only",
		})
		return nil, false
	}
	authenticated, cookie, err := authenticator.Authenticate(r)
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
			Class: "forbidden", Code: forbiddenCode,
			Message: serviceName + " API requires a verified Owner Session",
		})
		return nil, false
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	return authenticated, true
}
