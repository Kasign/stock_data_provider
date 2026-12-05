package bootstrap

import (
	"net/http"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

// authenticateOwnerSession 统一 Owner Session 专用端点的认证与错误映射。
// 它固定三条边界：不接受 Authorization 头（避免与 Cookie 混用）、
// 只接受 Owner Session 主体、不安全方法由认证器内部完成 Host/Origin 与 CSRF 校验。
// 返回的 *http.Request 携带已认证主体，调用方只能从它取身份。
func authenticateOwnerSession(
	w http.ResponseWriter,
	r *http.Request,
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	forbiddenCode string,
	forbiddenMessage string,
) (*http.Request, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(r.Header.Values("Authorization")) > 0 {
		status, code, message := http.StatusUnauthorized, "server.session_unauthenticated", "Owner Session authentication is required"
		if hasCookie(r, cookieName) {
			status, code, message = http.StatusBadRequest, "server.ambiguous_authentication", "provide Owner Session only"
		}
		writePublicError(w, r, status, publicError{Class: "unauthenticated", Code: code, Message: message})
		return nil, false
	}
	authenticated, cookie, err := authenticator.Authenticate(r)
	if err != nil {
		if !writePlatformFault(w, r, err) {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.session_authentication_failed", Message: "authentication is unavailable",
			})
		}
		return nil, false
	}
	if authenticated == nil {
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.session_authentication_failed", Message: "authentication is unavailable",
		})
		return nil, false
	}
	principal, ok := platformsecurity.PrincipalFromContextValue(authenticated.Context())
	if !ok || principal.Kind != platformsecurity.IdentityOwner ||
		principal.AuthMethod != platformsecurity.AuthMethodOwnerSession || principal.Subject != "owner" {
		writePublicError(w, r, http.StatusForbidden, publicError{
			Class: "forbidden", Code: forbiddenCode, Message: forbiddenMessage,
		})
		return nil, false
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	return authenticated, true
}
