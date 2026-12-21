package llmtransport

import (
	"errors"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
)

// Probe 是 LLM 网关连通性自检的唯一实现，同时供 CLI（cmd/llm-gateway-check）
// 与 Owner Session 只读/受控端点复用。它只发一次非流式请求，不落库、不改配置。
const (
	ProbeReasonIdentityIncomplete = "llm_identity_incomplete"
	ProbeReasonStatusNotCompleted = "response_status_not_completed"
	ProbeReasonEmptyOutput        = "empty_output"
	ProbeReasonCallFailed         = "gateway_call_failed"
	ProbeReasonConfigMissing      = "llm_gateway_not_configured"
	ProbeRequestID                = "llm-gateway-check"
	ProbeCorrelationID            = "llm-gateway-check"
	ProbeMaxOutputTokens          = 64
	ProbeTimeout                  = 30 * time.Second
)

// ProbeReport 是脱敏的自检结果：不含凭据、endpoint、原始响应体或上游错误详情。
type ProbeReport struct {
	Pass             bool   `json:"pass"`
	Status           string `json:"status,omitempty"`
	ProviderID       string `json:"provider_id,omitempty"`
	ModelRequested   string `json:"model_requested,omitempty"`
	ModelActual      string `json:"model_actual,omitempty"`
	ModelVersion     string `json:"model_version,omitempty"`
	ResponseID       string `json:"response_id,omitempty"`
	GatewayRequestID string `json:"gateway_request_id,omitempty"`
	OutputChars      int    `json:"output_chars"`
	Reason           string `json:"reason,omitempty"`
}

// BuildProbeRequest 构造能通过当前 Provider 配置与能力证据校验的最小请求。
// 它不请求 tools 与结构化输出，因此只依赖 responses_json 基线能力。
func BuildProbeRequest(
	provider llm.ProviderConfig,
	capabilities llm.CapabilityState,
	now time.Time,
) (llm.ModelRequest, error) {
	if err := provider.Validate(); err != nil {
		return llm.ModelRequest{}, err
	}
	if err := provider.ValidateCapabilityStateAt(capabilities, now); err != nil {
		return llm.ModelRequest{}, err
	}
	maxTokens := ProbeMaxOutputTokens
	if capabilities.MaxOutputTokensLimit > 0 && capabilities.MaxOutputTokensLimit < maxTokens {
		maxTokens = capabilities.MaxOutputTokensLimit
	}
	if maxTokens <= 0 {
		return llm.ModelRequest{}, errors.New("verified max_output_tokens_limit must be positive")
	}
	utcNow := now.UTC()
	return llm.ModelRequest{
		ProviderID:      provider.ProviderID,
		RequestID:       ProbeRequestID,
		CorrelationID:   ProbeCorrelationID,
		PurposeCode:     "gateway.probe",
		Model:           provider.DefaultModel,
		Instructions:    "Reply with the single word OK. Do not use tools.",
		InputText:       "Reply with OK.",
		MaxOutputTokens: maxTokens,
		DeadlineAt:      utcNow.Add(ProbeTimeout),
		SystemAsOf:      utcNow,
	}, nil
}

// EvaluateProbe 把一次 Generate 结果折算为脱敏报告。任一身份字段缺失都按
// fail-closed 处理，因为完整报告投影的 ComposeResult 会拒绝同样的字段。
// 错误详情只保留 AdapterError 的安全消息或固定 reason，绝不透出原始错误文本。
func EvaluateProbe(response llm.ModelResponse, callErr error) ProbeReport {
	report := ProbeReport{
		Status:           string(response.Status),
		ProviderID:       response.ProviderID,
		ModelRequested:   response.ModelRequested,
		ModelActual:      response.ModelActual,
		ModelVersion:     response.ModelVersion,
		ResponseID:       response.ResponseID,
		GatewayRequestID: response.GatewayRequestID,
		OutputChars:      len([]rune(response.OutputText)),
	}
	if callErr != nil {
		var adapterErr *llm.AdapterError
		if errors.As(callErr, &adapterErr) && adapterErr.Info != nil &&
			strings.TrimSpace(adapterErr.Info.SafeMessage) != "" {
			report.Reason = adapterErr.Info.SafeMessage
		} else {
			report.Reason = ProbeReasonCallFailed
		}
		return report
	}
	if response.Status != llm.ResponseCompleted {
		report.Reason = ProbeReasonStatusNotCompleted
		return report
	}
	if strings.TrimSpace(response.ModelActual) == "" ||
		strings.TrimSpace(response.ModelVersion) == "" ||
		strings.TrimSpace(response.ResponseID) == "" {
		report.Reason = ProbeReasonIdentityIncomplete
		return report
	}
	if strings.TrimSpace(response.OutputText) == "" {
		report.Reason = ProbeReasonEmptyOutput
		return report
	}
	report.Pass = true
	return report
}
