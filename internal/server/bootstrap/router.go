package bootstrap

import (
	"errors"
	"net/http"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

// ownerSessionRequestAuthenticator is the narrow Server-side boundary used by
// Data routes. The concrete implementation is Platform-backed SessionAuthenticator.
type ownerSessionRequestAuthenticator interface {
	Authenticate(*http.Request) (*http.Request, *http.Cookie, error)
}

// newHTTPHandler registers every currently supported endpoint through explicit
// route policies. Data routes use a dedicated Server dispatcher only when Owner
// Session is enabled; otherwise they remain Owner Bearer-only.
func newHTTPHandler(authenticator *platformsecurity.Authenticator, health, marketData http.Handler, ownerSession *ownerSessionComposition) (http.Handler, error) {
	if authenticator == nil || health == nil || marketData == nil {
		return nil, errors.New("HTTP authenticator, health and Market Data handlers are required")
	}
	router := platformsecurity.NewRouter()
	dataPatterns := []string{
		"/api/v1/quotes/",
		"/api/v1/bars/",
		"/api/v1/bundles/",
		"/api/v1/data-sources",
		"/api/v1/data-sources/",
		"/api/v1/market/",
		"/api/v1/stocks/",
	}
	routes := []struct {
		pattern string
		policy  platformsecurity.RoutePolicy
		handler http.Handler
	}{
		{pattern: "GET /healthz", policy: platformsecurity.AnonymousAccess(), handler: health},
		{pattern: "HEAD /healthz", policy: platformsecurity.AnonymousAccess(), handler: health},
		{pattern: "GET /readyz", policy: platformsecurity.OwnerAccess(), handler: health},
		{pattern: "HEAD /readyz", policy: platformsecurity.OwnerAccess(), handler: health},
		{pattern: "GET /diagnostics", policy: platformsecurity.OwnerAccess(), handler: health},
		{pattern: "HEAD /diagnostics", policy: platformsecurity.OwnerAccess(), handler: health},
		{pattern: "GET /{$}", policy: platformsecurity.OwnerAccess(), handler: health},
	}
	// The browser-visible readiness alias stays under /api so the HttpOnly
	// Owner Session cookie remains scoped to the API path.
	if ownerSession == nil {
		routes = append(routes, struct {
			pattern string
			policy  platformsecurity.RoutePolicy
			handler http.Handler
		}{pattern: "GET /api/readyz", policy: platformsecurity.OwnerAccess(), handler: rewriteURLPath(health, "/readyz")})
	}
	for _, route := range routes {
		if err := router.Handle(route.pattern, authenticator, route.policy, route.handler); err != nil {
			return nil, err
		}
	}
	legacyHandler := router.Handler()
	mux := http.NewServeMux()
	if ownerSession == nil {
		// No Owner Session means no browser identity is available; retain the
		// explicit Owner Bearer policy for every Data route.
		for _, pattern := range dataPatterns {
			if err := router.Handle(pattern, authenticator, platformsecurity.OwnerAccess(), marketData); err != nil {
				return nil, err
			}
		}
		legacyHandler = router.Handler()
	} else {
		ownerHandler, err := newOwnerSessionHTTPHandler(ownerSession, ownerSessionCookie(ownerSession))
		if err != nil {
			return nil, err
		}
		dataHandler := newOwnerSessionOrBearerDataHandler(
			authenticator, ownerSession.authenticator, ownerSession.cookie.Name, marketData,
		)
		for _, pattern := range dataPatterns {
			mux.Handle(pattern, dataHandler)
		}
		readinessHandler := newOwnerSessionOrBearerDataHandler(
			authenticator, ownerSession.authenticator, ownerSession.cookie.Name,
			rewriteURLPath(health, "/readyz"),
		)
		mux.Handle("/api/readyz", readinessHandler)
		// /diagnostics 与 /readyz 同属 OwnerAccess 的顶层路径，但浏览器 Owner Session
		// Cookie Path 限定在 /api，无法到达顶层 /diagnostics。这里提供 /api/diagnostics
		// 别名（复用同一 diagnostics Service，不新增检查），供浏览器按 check_id 前缀
		// 过滤展示各模块诊断事实（DEC-PLAT-002-082 后续要求）。
		diagnosticsHandler := newOwnerSessionOrBearerDataHandler(
			authenticator, ownerSession.authenticator, ownerSession.cookie.Name,
			rewriteURLPath(health, "/diagnostics"),
		)
		mux.Handle("/api/diagnostics", diagnosticsHandler)
		if ownerSession.dataPolicyManager == nil {
			return nil, errors.New("Owner Session is enabled but Data authorization policy Application is not assembled")
		}
		dataPolicyHandler, dataPolicyErr := newDataPolicyHTTPHandler(ownerSession)
		if dataPolicyErr != nil {
			return nil, dataPolicyErr
		}
		// Data policy Handler 内部维护各数据类的精确路由；Root 只挂载该模块化路由域，
		// 避免新增事实策略时还要在组合根重复登记每条业务路径。
		mux.Handle("/api/v1/owner/data/", dataPolicyHandler)
		if ownerSession.notificationAdmin != nil {
			notificationAdminHandler, notificationAdminErr := newNotificationAdminHTTPHandler(
				ownerSession.authenticator, ownerSession.cookie.Name, ownerSession.notificationAdmin,
			)
			if notificationAdminErr != nil {
				return nil, notificationAdminErr
			}
			mux.Handle("/api/v1/owner/notification/", notificationAdminHandler)
		}
		if ownerSession.runtimeConfig != nil {
			mux.Handle("/api/v1/owner/runtime-config", ownerSession.runtimeConfig)
		}
		if ownerSession.llmProbe != nil {
			mux.Handle("/api/v1/owner/runtime-config/llm-probe", ownerSession.llmProbe)
		}
		if ownerSession.researchflow != nil && ownerSession.researchflow.strategyDefinitions != nil {
			strategyHandler, strategyErr := newQuantStrategyHTTPHandler(ownerSession)
			if strategyErr != nil {
				return nil, strategyErr
			}
			mux.Handle("/api/v1/owner/quant/strategies", strategyHandler)
			mux.Handle("/api/v1/owner/quant/strategies/", strategyHandler)
		}
		if ownerSession.researchflowTemplates != nil {
			mux.Handle("/api/v1/owner/researchflow/templates", ownerSession.researchflowTemplates)
		}
		if ownerSession.newsGetEvidence != nil {
			newsEvidenceHandler, newsEvidenceErr := newNewsEvidenceHTTPHandler(
				ownerSession.authenticator, ownerSession.cookie.Name,
				ownerSession.newsEvidence, ownerSession.newsGetEvidence,
			)
			if newsEvidenceErr != nil {
				return nil, newsEvidenceErr
			}
			mux.Handle("/api/v1/owner/news/evidence", newsEvidenceHandler)
			mux.Handle("/api/v1/owner/news/evidence/", newsEvidenceHandler)
		}
		// StockQA 历史接口由 Server 暴露；业务数据仍只经 StockQA Repository 读写。
		if ownerSession.stockqaRepositories != nil {
			stockQAHandler, stockQAErr := newStockQAConversationHTTPHandler(ownerSession)
			if stockQAErr != nil {
				return nil, stockQAErr
			}
			mux.Handle("/api/v1/owner/stockqa/conversations", stockQAHandler)
			mux.Handle("/api/v1/owner/stockqa/conversations/", stockQAHandler)
		}
		mux.Handle("/api/v1/owner/", ownerHandler)
		if ownerSession.researchflow != nil {
			researchflowHandler, handlerErr := newResearchflowHTTPHandler(ownerSession)
			if handlerErr != nil {
				return nil, handlerErr
			}
			mux.Handle("/api/v1/researchflow/runs", researchflowHandler)
			mux.Handle("/api/v1/researchflow/runs/", researchflowHandler)
		}
	}
	mux.Handle("/", legacyHandler)
	return mux, nil
}

// newOwnerSessionOrBearerDataHandler implements the explicit SRV-CTR-002 Data
// route policy. Bearer calls are checked by the Platform OwnerAccess guard;
// browser calls are independently authenticated as owner_session. The Session
// authenticator performs Host/Origin and atomic CSRF checks for unsafe methods.
func newOwnerSessionOrBearerDataHandler(
	bearerAuthenticator *platformsecurity.Authenticator,
	sessionAuthenticator ownerSessionRequestAuthenticator,
	sessionCookieName string,
	next http.Handler,
) http.Handler {
	bearerHandler := platformsecurity.Guard(bearerAuthenticator, platformsecurity.OwnerAccess(), next)
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if len(request.Header.Values("Authorization")) > 0 {
			if hasCookie(request, sessionCookieName) {
				writePublicError(w, request, http.StatusBadRequest, publicError{
					Class: "validation", Code: "server.ambiguous_authentication",
					Message: "provide either Owner Bearer or Owner Session, not both",
				})
				return
			}
			bearerHandler.ServeHTTP(w, request)
			return
		}
		if sessionAuthenticator == nil {
			writePublicError(w, request, http.StatusUnauthorized, publicError{
				Class: "unauthenticated", Code: "server.session_unauthenticated",
				Message: "authentication required",
			})
			return
		}
		authenticated, cookie, err := sessionAuthenticator.Authenticate(request)
		if err != nil {
			if !writePlatformFault(w, request, err) {
				writePublicError(w, request, http.StatusInternalServerError, publicError{
					Class: "internal", Code: "server.session_authentication_failed",
					Message: "authentication is unavailable",
				})
			}
			return
		}
		if authenticated == nil {
			writePublicError(w, request, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.session_authentication_failed",
				Message: "authentication is unavailable",
			})
			return
		}
		if cookie != nil {
			http.SetCookie(w, cookie)
		}
		next.ServeHTTP(w, authenticated)
	})
}

func hasCookie(request *http.Request, name string) bool {
	if request == nil || name == "" {
		return false
	}
	for _, cookie := range request.Cookies() {
		if cookie.Name == name {
			return true
		}
	}
	return false
}

func ownerSessionCookie(composition *ownerSessionComposition) platformsecurity.SessionCookieConfig {
	return composition.cookie
}

// rewriteURLPath adapts the browser-visible /api/readyz alias to the existing
// Root readiness handler without duplicating readiness logic or diagnostics.
func rewriteURLPath(next http.Handler, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if next == nil {
			http.NotFound(w, request)
			return
		}
		clone := request.Clone(request.Context())
		urlCopy := *request.URL
		urlCopy.Path = path
		urlCopy.RawPath = ""
		clone.URL = &urlCopy
		next.ServeHTTP(w, clone)
	})
}
