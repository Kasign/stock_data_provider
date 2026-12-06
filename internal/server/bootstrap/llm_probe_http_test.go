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

	"example.com/stock-analysis-flow/internal/llm"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
)

// llmProbeProviderFake 替代真实网关：handler 的职责是认证、限流、配置门禁与
// 结果折算；真实 HTTP 协议行为由 internal/server/llmtransport 的测试覆盖。
type llmProbeProviderFake struct {
	response llm.ModelResponse
	err      error
}

func (fake llmProbeProviderFake) Generate(context.Context, llm.ModelRequest) (llm.ModelResponse, error) {
	return fake.response, fake.err
}

func (fake llmProbeProviderFake) Stream(
	context.Context, llm.ModelRequest, func(llm.ModelEvent) error,
) (llm.ModelResponse, error) {
	return fake.response, fake.err
}

func llmProbeOwnerPrincipal() platformsecurity.Principal {
	return platformsecurity.Principal{
		Kind: platformsecurity.IdentityOwner, AuthMethod: platformsecurity.AuthMethodOwnerSession, Subject: "owner",
	}
}

func llmProbeTestConfig(t *testing.T) serverconfig.LLM {
	t.Helper()
	verifiedAt := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	validUntil := verifiedAt.Add(24 * time.Hour)
	return serverconfig.LLM{
		Configured: true,
		Provider: llm.ProviderConfig{
			ProviderID: "gateway-local", Protocol: llm.ProtocolOpenAIResponses,
			BaseURL: "https://llm.internal.example/v1", DefaultModel: "model-local",
			APIKeySecretRef: "SERVER_LLM_API_KEY", RequestTimeoutMS: 30000,
			CapabilityTTLMS: int64(24 * time.Hour / time.Millisecond),
			AllowedModels:   []string{"model-local"},
			MaxRequestBytes: 1 << 20, MaxResponseBytes: 1 << 20,
		},
		Capabilities: llm.CapabilityState{
			ProviderID: "gateway-local", ModelID: "model-local",
			Protocol: llm.ProtocolOpenAIResponses, GatewayVersion: "gateway-v1",
			VerifiedAt: &verifiedAt, ValidUntil: &validUntil,
			VerificationMethod: "probe", EvidenceRef: "evidence://llm/gateway-probe",
			MaxOutputTokensLimit: 4096,
			Values: map[llm.Capability]llm.CapabilityStatus{
				llm.CapabilityResponsesJSON: llm.CapabilitySupported,
			},
		},
	}
}

func llmProbeCompleteResponse() llm.ModelResponse {
	return llm.ModelResponse{
		Status: llm.ResponseCompleted, ProviderID: "gateway-local",
		ModelRequested: "model-local", ModelActual: "model-local-v2",
		ModelVersion: "2026-12", ResponseID: "resp-probe-1",
		GatewayRequestID: "gw-req-1", OutputText: "OK",
		SystemAsOf: time.Now().UTC(),
	}
}

func llmProbeTestNow() time.Time {
	return time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
}

// llmProbeMux 直接构造 handler 结构体，便于注入已装配 Provider 或占用单飞位。
func llmProbeMux(handler *llmProbeHTTPHandler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/owner/runtime-config/llm-probe", handler.postProbe)
	return mux
}

func newLLMProbeTestHandler(config serverconfig.LLM, provider llm.Provider) http.Handler {
	handler := &llmProbeHTTPHandler{
		authenticator: runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()},
		cookieName:    "owner_session",
		llm:           config,
		clock:         fixedRuntimeConfigClock{now: llmProbeTestNow()},
	}
	if provider != nil {
		handler.adapterFactory = func() (llm.Provider, error) { return provider, nil }
	}
	return llmProbeMux(handler)
}

func probeRequest() *http.Request {
	return httptest.NewRequest(http.MethodPost, "/api/v1/owner/runtime-config/llm-probe", nil)
}

func decodeLLMProbe(t *testing.T, recorder *httptest.ResponseRecorder) llmProbeResponse {
	t.Helper()
	var payload llmProbeResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析自检响应失败: %v (body=%s)", err, recorder.Body.String())
	}
	return payload
}

func TestLLMProbeReportsGatewayNotConfigured(t *testing.T) {
	response := httptest.NewRecorder()
	newLLMProbeTestHandler(serverconfig.LLM{}, nil).ServeHTTP(response, probeRequest())
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.Code)
	}
	payload := decodeLLMProbe(t, response)
	if payload.Pass || payload.Reason != "llm_gateway_not_configured" {
		t.Fatalf("未配置时不得报告通过: %+v", payload)
	}
}

func TestLLMProbePassesCompleteResponse(t *testing.T) {
	response := httptest.NewRecorder()
	newLLMProbeTestHandler(llmProbeTestConfig(t), llmProbeProviderFake{response: llmProbeCompleteResponse()}).
		ServeHTTP(response, probeRequest())
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.Code)
	}
	payload := decodeLLMProbe(t, response)
	if !payload.Pass {
		t.Fatalf("完整响应必须通过: %+v", payload)
	}
	if payload.ProviderID != "gateway-local" || payload.ModelActual != "model-local-v2" ||
		payload.ModelVersion != "2026-12" || payload.ResponseID != "resp-probe-1" {
		t.Fatalf("自检响应丢失身份字段: %+v", payload)
	}
	if payload.CheckedAt != llmProbeTestNow().Format(time.RFC3339) {
		t.Fatalf("checked_at = %q，期望使用注入时钟", payload.CheckedAt)
	}
}

func TestLLMProbeReportsCallFailureWithoutLeakingSecret(t *testing.T) {
	const secret = "sk-probe-secret-must-not-leak"
	response := httptest.NewRecorder()
	newLLMProbeTestHandler(llmProbeTestConfig(t), llmProbeProviderFake{
		err: errors.New("failed with Bearer " + secret + " at https://llm.internal.example"),
	}).ServeHTTP(response, probeRequest())
	payload := decodeLLMProbe(t, response)
	if payload.Pass {
		t.Fatalf("调用失败不得报告通过: %+v", payload)
	}
	if payload.Reason != "gateway_call_failed" {
		t.Fatalf("reason = %q，期望 gateway_call_failed", payload.Reason)
	}
	body := response.Body.String()
	if strings.Contains(body, secret) || strings.Contains(body, "Bearer") ||
		strings.Contains(body, "llm.internal.example") {
		t.Fatalf("自检响应泄漏凭据或 endpoint: %s", body)
	}
}

func TestLLMProbeRejectsNonOwnerSessionPrincipal(t *testing.T) {
	handler := &llmProbeHTTPHandler{
		authenticator: runtimeConfigAuthenticatorFake{principal: platformsecurity.Principal{
			Kind: platformsecurity.IdentityService, AuthMethod: platformsecurity.AuthMethodServiceBearer, Subject: "worker",
			Scopes: []string{platformsecurity.ScopeDataRead},
		}},
		cookieName: "owner_session", llm: llmProbeTestConfig(t),
		clock: fixedRuntimeConfigClock{now: llmProbeTestNow()},
	}
	response := httptest.NewRecorder()
	llmProbeMux(handler).ServeHTTP(response, probeRequest())
	if response.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403", response.Code)
	}
}

func TestLLMProbeRejectsConcurrentProbe(t *testing.T) {
	handler := &llmProbeHTTPHandler{
		authenticator: runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()},
		cookieName:    "owner_session", llm: llmProbeTestConfig(t),
		clock: fixedRuntimeConfigClock{now: llmProbeTestNow()},
	}
	handler.running.Store(true)
	response := httptest.NewRecorder()
	llmProbeMux(handler).ServeHTTP(response, probeRequest())
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d，期望 429", response.Code)
	}
}

func TestLLMProbeAcceptsExpiredCapabilityEvidence(t *testing.T) {
	config := llmProbeTestConfig(t)
	handler := &llmProbeHTTPHandler{
		authenticator: runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()},
		cookieName:    "owner_session", llm: config,
		clock: fixedRuntimeConfigClock{now: config.Capabilities.ValidUntil.Add(time.Hour)},
		adapterFactory: func() (llm.Provider, error) {
			return llmProbeProviderFake{response: llmProbeCompleteResponse()}, nil
		},
	}
	response := httptest.NewRecorder()
	llmProbeMux(handler).ServeHTTP(response, probeRequest())
	payload := decodeLLMProbe(t, response)
	if !payload.Pass || payload.Reason == "llm_probe_request_invalid" {
		t.Fatalf("能力证据过期不得再拒绝自检: %+v", payload)
	}
}

func TestLLMProbeWithoutSharedResourcesReportsUnavailable(t *testing.T) {
	response := httptest.NewRecorder()
	newLLMProbeTestHandler(llmProbeTestConfig(t), nil).ServeHTTP(response, probeRequest())
	payload := decodeLLMProbe(t, response)
	if payload.Pass || payload.Reason != "llm_probe_unavailable" {
		t.Fatalf("没有共享 HTTP 资源时不得伪造通过: %+v", payload)
	}
}

func TestLLMProbeRejectsGetMethod(t *testing.T) {
	response := httptest.NewRecorder()
	newLLMProbeTestHandler(llmProbeTestConfig(t), nil).ServeHTTP(
		response, httptest.NewRequest(http.MethodGet, "/api/v1/owner/runtime-config/llm-probe", nil),
	)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 状态码 = %d，期望 405", response.Code)
	}
}
