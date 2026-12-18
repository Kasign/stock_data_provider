package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
)

type runtimeConfigAuthenticatorFake struct {
	principal platformsecurity.Principal
}

func (fake runtimeConfigAuthenticatorFake) Authenticate(request *http.Request) (*http.Request, *http.Cookie, error) {
	ctx, err := platformsecurity.WithPrincipal(request.Context(), fake.principal)
	if err != nil {
		return nil, nil, err
	}
	return request.WithContext(ctx), nil, nil
}

type runtimeConfigAdminFake struct {
	channels []notificationbootstrap.ChannelConfigSnapshot
	err      error
}

func (fake *runtimeConfigAdminFake) GetLatestChannelConfig(
	context.Context, string,
) (notificationbootstrap.ChannelConfigSnapshot, string, bool, error) {
	return notificationbootstrap.ChannelConfigSnapshot{}, "", false, nil
}

func (fake *runtimeConfigAdminFake) ListLatestChannels(
	context.Context,
) ([]notificationbootstrap.ChannelConfigSnapshot, error) {
	if fake.err != nil {
		return nil, fake.err
	}
	return fake.channels, nil
}

func (fake *runtimeConfigAdminFake) PublishChannelConfig(
	context.Context, int64, notificationbootstrap.ChannelConfigSnapshot,
) (notificationbootstrap.ChannelConfigSnapshot, string, bool, error) {
	return notificationbootstrap.ChannelConfigSnapshot{}, "", false, nil
}

func (fake *runtimeConfigAdminFake) CreateSubscription(context.Context, notificationbootstrap.Subscription) error {
	return nil
}

func (fake *runtimeConfigAdminFake) GetSubscription(
	context.Context, string,
) (notificationbootstrap.Subscription, bool, error) {
	return notificationbootstrap.Subscription{}, false, nil
}

func (fake *runtimeConfigAdminFake) AppendSubscriptionVersion(
	context.Context, int64, notificationbootstrap.Subscription,
) error {
	return nil
}

// runtimeConfigSecretsFake 只按 env://KEY 形式解析，未登记的 Key 视为未配置。
type runtimeConfigSecretsFake struct {
	configured map[string]bool
}

func (fake runtimeConfigSecretsFake) Resolve(_ context.Context, secretRef string) (platformconfig.Secret, error) {
	env := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if fake.configured[secretRef] {
			return "resolved", true
		}
		return "", false
	})
	secret := env.Secret("RUNTIME_CONFIG_TEST")
	if !secret.Configured() {
		return platformconfig.Secret{}, errors.New("unconfigured")
	}
	return secret, nil
}

func runtimeConfigOwnerPrincipal() platformsecurity.Principal {
	return platformsecurity.Principal{
		Kind:       platformsecurity.IdentityOwner,
		AuthMethod: platformsecurity.AuthMethodOwnerSession,
		Subject:    "owner",
	}
}

func newRuntimeConfigTestHandler(t *testing.T, facts runtimeConfigFacts) http.Handler {
	t.Helper()
	handler, err := newRuntimeConfigHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: runtimeConfigOwnerPrincipal()}, "owner_session", facts,
	)
	if err != nil {
		t.Fatalf("构造运行配置 Handler 失败: %v", err)
	}
	return handler
}

func TestRuntimeConfigReportsLLMAndChannelFacts(t *testing.T) {
	validUntil := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	env := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == "SERVER_LLM_API_KEY" {
			return "secret", true
		}
		return "", false
	})
	facts := runtimeConfigFacts{
		LLM: serverconfig.LLM{
			Configured: true,
			Provider: llm.ProviderConfig{
				ProviderID:    "gateway-local",
				Protocol:      llm.ProtocolOpenAIResponses,
				BaseURL:       "https://llm.internal.example/v1",
				DefaultModel:  "model-local",
				AllowedModels: []string{"model-local"},
				StreamEnabled: false,
			},
			Capabilities: llm.CapabilityState{ModelID: "model-local", ValidUntil: &validUntil},
			APIKey:       env.Secret("SERVER_LLM_API_KEY"),
		},
		Notification: &runtimeConfigAdminFake{channels: []notificationbootstrap.ChannelConfigSnapshot{
			{
				ChannelRef: "wecom-primary", ConfigVersion: 2, ChannelKind: "wecom_group_bot",
				Enabled: true, SecretRef: "env://NOTIFICATION_WECOM_PRIMARY",
			},
			{
				ChannelRef: "wecom-secondary", ConfigVersion: 1, ChannelKind: "wecom_group_bot",
				Enabled: false, SecretRef: "env://NOTIFICATION_WECOM_SECONDARY",
			},
		}},
		Secrets: runtimeConfigSecretsFake{configured: map[string]bool{
			"env://NOTIFICATION_WECOM_PRIMARY": true,
		}},
		Clock:              fixedRuntimeConfigClock{now: time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)},
		NotificationWorker: true,
	}

	response := httptest.NewRecorder()
	newRuntimeConfigTestHandler(t, facts).ServeHTTP(
		response, httptest.NewRequest(http.MethodGet, "/api/v1/owner/runtime-config", nil),
	)
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200，响应=%s", response.Code, response.Body.String())
	}
	var payload runtimeConfigResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if payload.SchemaVersion != "1.0.0" {
		t.Fatalf("schema_version = %q，期望 1.0.0", payload.SchemaVersion)
	}
	if !payload.LLM.Configured || payload.LLM.ProviderID != "gateway-local" ||
		payload.LLM.BaseURLHost != "llm.internal.example" || payload.LLM.DefaultModel != "model-local" {
		t.Fatalf("LLM 投影不符合配置事实: %+v", payload.LLM)
	}
	if !payload.LLM.APIKeyConfigured {
		t.Fatal("API Key 已配置但投影为未配置")
	}
	if payload.LLM.CapabilityExpired {
		t.Fatal("能力证据尚未过期却被标记为过期")
	}
	if payload.LLM.CapabilityValidUntil != "2026-12-05T20:00:00Z" {
		t.Fatalf("能力有效期 = %q", payload.LLM.CapabilityValidUntil)
	}
	if !payload.Notification.ConfigurationAvailable || !payload.Notification.WorkerAssembled ||
		len(payload.Notification.Channels) != 2 {
		t.Fatalf("通知渠道投影不符合事实: %+v", payload.Notification)
	}
	first := payload.Notification.Channels[0]
	if first.ChannelRef != "wecom-primary" || first.ConfigVersion != 2 || !first.Enabled || !first.SecretConfigured {
		t.Fatalf("首个渠道投影错误: %+v", first)
	}
	second := payload.Notification.Channels[1]
	if second.ChannelRef != "wecom-secondary" || second.SecretConfigured {
		t.Fatalf("未配置凭据的渠道被标记为已就绪: %+v", second)
	}
}

func TestRuntimeConfigReportsDisabledLLMWithEmptyModelList(t *testing.T) {
	response := httptest.NewRecorder()
	newRuntimeConfigTestHandler(t, runtimeConfigFacts{
		Notification: &runtimeConfigAdminFake{},
		Clock:        fixedRuntimeConfigClock{now: time.Now()},
	}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/owner/runtime-config", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.Code)
	}
	var payload runtimeConfigResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if payload.LLM.Configured {
		t.Fatal("未配置 LLM 却被投影为已启用")
	}
	if payload.LLM.AllowedModels == nil || len(payload.LLM.AllowedModels) != 0 {
		t.Fatalf("未配置时 allowed_models 必须是空数组，实际 %#v", payload.LLM.AllowedModels)
	}
	if !payload.Notification.ConfigurationAvailable || payload.Notification.Channels == nil {
		t.Fatalf("空渠道列表必须投影为空数组: %+v", payload.Notification)
	}
}

func TestRuntimeConfigKeepsChannelListEmptyWhenReadFails(t *testing.T) {
	response := httptest.NewRecorder()
	newRuntimeConfigTestHandler(t, runtimeConfigFacts{
		Notification: &runtimeConfigAdminFake{err: errors.New("db down")},
		Clock:        fixedRuntimeConfigClock{now: time.Now()},
	}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/owner/runtime-config", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.Code)
	}
	var payload runtimeConfigResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if payload.Notification.ConfigurationAvailable || len(payload.Notification.Channels) != 0 {
		t.Fatalf("渠道读取失败时不得声称配置可用: %+v", payload.Notification)
	}
}

func TestRuntimeConfigRejectsBearerAuthorization(t *testing.T) {
	handler, err := newRuntimeConfigHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: runtimeConfigOwnerPrincipal()},
		"owner_session", runtimeConfigFacts{Clock: fixedRuntimeConfigClock{now: time.Now()}},
	)
	if err != nil {
		t.Fatalf("构造 Handler 失败: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/runtime-config", nil)
	request.Header.Set("Authorization", "Bearer owner-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401", response.Code)
	}
}

type fixedRuntimeConfigClock struct{ now time.Time }

func (clock fixedRuntimeConfigClock) Now() time.Time { return clock.now }
