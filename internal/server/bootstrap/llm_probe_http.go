package bootstrap

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	"example.com/stock-analysis-flow/internal/server/llmtransport"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// llmProbeHTTPHandler 执行一次真实的、受控的 LLM 网关自检。
// 它与 cmd/llm-gateway-check 共用 llmtransport 中的唯一实现，区别只是结果
// 以脱敏 JSON 返回给 Owner Session 页面，而不是打印到终端。
// 它不写入配置、不落库、不返回凭据或 endpoint。
type llmProbeHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	resources     *serverresources.Resources
	llm           serverconfig.LLM
	clock         platformtime.Clock
	running       atomic.Bool
	// adapterFactory 仅用于测试注入已装配的 Provider；生产路径保持 nil，
	// 由 Server 在请求内按当前配置构造，避免自检与执行组合互相依赖。
	adapterFactory func() (llm.Provider, error)
}

type llmProbeResponse struct {
	SchemaVersion  string `json:"schema_version"`
	Pass           bool   `json:"pass"`
	Status         string `json:"status,omitempty"`
	ProviderID     string `json:"provider_id,omitempty"`
	ModelRequested string `json:"model_requested,omitempty"`
	ModelActual    string `json:"model_actual,omitempty"`
	ModelVersion   string `json:"model_version,omitempty"`
	ResponseID     string `json:"response_id,omitempty"`
	OutputChars    int    `json:"output_chars"`
	Reason         string `json:"reason,omitempty"`
	CheckedAt      string `json:"checked_at,omitempty"`
}

func newLLMProbeHTTPHandler(
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	resources *serverresources.Resources,
	llmConfig serverconfig.LLM,
	clock platformtime.Clock,
) (http.Handler, error) {
	if authenticator == nil || cookieName == "" {
		return nil, errors.New("LLM gateway probe requires Owner Session authentication")
	}
	if clock == nil {
		clock = platformtime.SystemClock{}
	}
	h := &llmProbeHTTPHandler{
		authenticator: authenticator, cookieName: cookieName,
		resources: resources, llm: llmConfig, clock: clock,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/owner/runtime-config/llm-probe", h.postProbe)
	return mux, nil
}

func (h *llmProbeHTTPHandler) postProbe(w http.ResponseWriter, r *http.Request) {
	// 认证器对不安全方法同时校验 Host/Origin 与 CSRF token。
	if _, ok := authenticateOwnerSession(
		w, r, h.authenticator, h.cookieName,
		"server.runtime_config_owner_required", "LLM gateway probe requires an Owner Session",
	); !ok {
		return
	}
	// 一次只允许一个自检在跑：每次自检都会真实调用网关并产生费用。
	if !h.running.CompareAndSwap(false, true) {
		writePublicError(w, r, http.StatusTooManyRequests, publicError{
			Class: "rate_limited", Code: "server.llm_probe_in_progress",
			Message: "an LLM gateway probe is already running",
		})
		return
	}
	defer h.running.Store(false)

	h.writeProbeResult(w, r)
}

// writeProbeResult 把「未配置」「装配不可用」「调用结果」都折算为同一种脱敏响应。
// 自检未通过不是服务端错误：请求已被理解，结论就是未通过。
func (h *llmProbeHTTPHandler) writeProbeResult(w http.ResponseWriter, r *http.Request) {
	checkedAt := h.clock.Now().UTC()
	response := llmProbeResponse{
		SchemaVersion: "1.0.0",
		CheckedAt:     checkedAt.Format(time.RFC3339),
	}
	if !h.llm.Configured {
		response.Reason = llmtransport.ProbeReasonConfigMissing
		writeJSONOK(w, response)
		return
	}
	request, err := llmtransport.BuildProbeRequest(h.llm.Provider, h.llm.Capabilities, checkedAt)
	if err != nil {
		// 能力证据过期、默认模型不在允许列表等都属于可预期的未通过状态。
		response.Reason = "llm_probe_request_invalid"
		writeJSONOK(w, response)
		return
	}
	provider, reason := h.provider()
	if provider == nil {
		response.Reason = reason
		writeJSONOK(w, response)
		return
	}
	timeout := time.Duration(h.llm.Provider.RequestTimeoutMS) * time.Millisecond
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	modelResponse, callErr := provider.Generate(ctx, request)
	report := llmtransport.EvaluateProbe(modelResponse, callErr)
	response.Pass = report.Pass
	response.Status = report.Status
	response.ProviderID = report.ProviderID
	response.ModelRequested = report.ModelRequested
	response.ModelActual = report.ModelActual
	response.ModelVersion = report.ModelVersion
	response.ResponseID = report.ResponseID
	response.OutputChars = report.OutputChars
	response.Reason = report.Reason
	writeJSONOK(w, response)
}

// provider 返回自检使用的 Provider。生产路径按当前进程配置构造，装配失败时
// 返回固定 reason，不把底层错误文本带给浏览器。
func (h *llmProbeHTTPHandler) provider() (llm.Provider, string) {
	if h.adapterFactory != nil {
		provider, err := h.adapterFactory()
		if err != nil {
			return nil, "llm_probe_composition_failed"
		}
		return provider, ""
	}
	if h.resources == nil {
		return nil, "llm_probe_unavailable"
	}
	adapter, err := llmtransport.NewResponsesAdapter(
		h.resources, h.llm.Provider, h.llm.APIKey, h.llm.Capabilities, llm.SystemClock{}, h.llm.Policy,
	)
	if err != nil {
		return nil, "llm_probe_composition_failed"
	}
	return adapter, ""
}
