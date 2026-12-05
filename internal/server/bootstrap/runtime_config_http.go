package bootstrap

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
)

// runtimeConfigHTTPHandler 只回显本进程启动时真实装配的配置事实：
// LLM 是否启用、通知渠道当前最高版本、渠道 SecretRef 是否可解析。
// 它不读取浏览器配置、不返回凭据明文、不把「已配置」解释为「已连通」。
type runtimeConfigHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	facts         runtimeConfigFacts
}

type runtimeConfigFacts struct {
	LLM          serverconfig.LLM
	Notification notificationbootstrap.ConfigurationAdmin
	Secrets      notificationbootstrap.SecretResolver
	Clock        platformtime.Clock
	// NotificationWorker 表示本进程角色是否装配 Notification 投递 Worker；
	// API-only 角色不会投递通知，渠道配置存在也不等于会发送。
	NotificationWorker bool
}

type runtimeConfigResponse struct {
	SchemaVersion string                    `json:"schema_version"`
	LLM           runtimeLLMStatus          `json:"llm"`
	Notification  runtimeNotificationStatus `json:"notification"`
}

type runtimeLLMStatus struct {
	Configured           bool     `json:"configured"`
	ProviderID           string   `json:"provider_id,omitempty"`
	Protocol             string   `json:"protocol,omitempty"`
	BaseURLHost          string   `json:"base_url_host,omitempty"`
	DefaultModel         string   `json:"default_model,omitempty"`
	AllowedModels        []string `json:"allowed_models"`
	APIKeyConfigured     bool     `json:"api_key_configured"`
	StreamEnabled        bool     `json:"stream_enabled"`
	CapabilityValidUntil string   `json:"capability_valid_until,omitempty"`
	CapabilityExpired    bool     `json:"capability_expired"`
}

type runtimeNotificationStatus struct {
	ConfigurationAvailable bool                         `json:"configuration_available"`
	WorkerAssembled        bool                         `json:"worker_assembled"`
	Channels               []runtimeNotificationChannel `json:"channels"`
}

type runtimeNotificationChannel struct {
	ChannelRef       string `json:"channel_ref"`
	ChannelKind      string `json:"channel_kind"`
	ConfigVersion    int64  `json:"config_version"`
	Enabled          bool   `json:"enabled"`
	SecretRef        string `json:"secret_ref,omitempty"`
	SecretConfigured bool   `json:"secret_configured"`
}

func newRuntimeConfigHTTPHandler(
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	facts runtimeConfigFacts,
) (http.Handler, error) {
	if authenticator == nil || cookieName == "" {
		return nil, errors.New("runtime configuration status requires Owner Session authentication")
	}
	if facts.Clock == nil {
		facts.Clock = platformtime.SystemClock{}
	}
	h := &runtimeConfigHTTPHandler{authenticator: authenticator, cookieName: cookieName, facts: facts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/owner/runtime-config", h.getRuntimeConfig)
	return mux, nil
}

func (h *runtimeConfigHTTPHandler) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(r.Header.Values("Authorization")) > 0 {
		status, code, message := http.StatusUnauthorized, "server.session_unauthenticated", "Owner Session authentication is required"
		if hasCookie(r, h.cookieName) {
			status, code, message = http.StatusBadRequest, "server.ambiguous_authentication", "provide Owner Session only"
		}
		writePublicError(w, r, status, publicError{Class: "unauthenticated", Code: code, Message: message})
		return nil, false
	}
	authenticated, cookie, err := h.authenticator.Authenticate(r)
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
			Class: "forbidden", Code: "server.runtime_config_owner_required",
			Message: "runtime configuration status requires an Owner Session",
		})
		return nil, false
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	return authenticated, true
}

func (h *runtimeConfigHTTPHandler) getRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	response := runtimeConfigResponse{
		SchemaVersion: "1.0.0",
		LLM:           projectRuntimeLLM(h.facts.LLM, h.facts.Clock.Now()),
		Notification:  h.projectRuntimeNotification(authenticated),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(response)
}

// projectRuntimeLLM 只暴露证明配置生效所需的身份字段；API Key 只回显是否已解析。
func projectRuntimeLLM(llm serverconfig.LLM, now time.Time) runtimeLLMStatus {
	if !llm.Configured {
		return runtimeLLMStatus{AllowedModels: []string{}}
	}
	host := ""
	if parsed, err := url.Parse(llm.Provider.BaseURL); err == nil && parsed != nil {
		host = parsed.Hostname()
	}
	status := runtimeLLMStatus{
		Configured:       true,
		ProviderID:       llm.Provider.ProviderID,
		Protocol:         llm.Provider.Protocol,
		BaseURLHost:      host,
		DefaultModel:     llm.Provider.DefaultModel,
		AllowedModels:    append([]string{}, llm.Provider.AllowedModels...),
		APIKeyConfigured: llm.APIKey.Configured(),
		StreamEnabled:    llm.Provider.StreamEnabled,
	}
	if llm.Capabilities.ValidUntil != nil {
		status.CapabilityValidUntil = llm.Capabilities.ValidUntil.UTC().Format(time.RFC3339)
		status.CapabilityExpired = !llm.Capabilities.ValidUntil.After(now.UTC())
	}
	return status
}

// projectRuntimeNotification 把「渠道是否存在」「是否启用」「凭据是否可解析」分开回显。
// SecretRef 解析失败只标记未就绪，不把解析错误文本带进响应。
func (h *runtimeConfigHTTPHandler) projectRuntimeNotification(r *http.Request) runtimeNotificationStatus {
	status := runtimeNotificationStatus{
		Channels:        []runtimeNotificationChannel{},
		WorkerAssembled: h.facts.NotificationWorker,
	}
	if h.facts.Notification == nil {
		return status
	}
	channels, err := h.facts.Notification.ListLatestChannels(r.Context())
	if err != nil {
		return status
	}
	status.ConfigurationAvailable = true
	for _, channel := range channels {
		secretConfigured := false
		if channel.SecretRef != "" && h.facts.Secrets != nil {
			if secret, resolveErr := h.facts.Secrets.Resolve(r.Context(), channel.SecretRef); resolveErr == nil {
				secretConfigured = secret.Configured()
			}
		}
		status.Channels = append(status.Channels, runtimeNotificationChannel{
			ChannelRef:       channel.ChannelRef,
			ChannelKind:      channel.ChannelKind,
			ConfigVersion:    channel.ConfigVersion,
			Enabled:          channel.Enabled,
			SecretRef:        channel.SecretRef,
			SecretConfigured: secretConfigured,
		})
	}
	return status
}
