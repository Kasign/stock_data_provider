package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestProviderAccessFailureProjectionSeparatesPermissionAndRateLimit 覆盖免费档最常见的两类失败：
// 上游凭据/套餐权限不足（Tushare 40203、TickFlow 403 FREE_TIER_RESTRICTED / NO_UNIVERSE_PERMISSION）
// 与上游限流（HTTP 429、中文限流文案）。修复前它们都会被压成同一个 PROVIDER_BAD_RESPONSE。
func TestProviderAccessFailureProjectionSeparatesPermissionAndRateLimit(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantStatus    int
		wantCode      string
		wantRetryable bool
	}{
		{
			name:       "tushare free-tier permission error",
			err:        errors.New("all fundamentals providers failed: Tushare provider error code=40203: 抱歉，您没有访问该接口的权限"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_PERMISSION_DENIED",
		},
		{
			name:       "tickflow free-tier restricted",
			err:        errors.New(`all sector-ranking providers failed: TickFlow HTTP status 403: {"code":"FREE_TIER_RESTRICTED","message":"免费服务不支持实时行情数据"}`),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_PERMISSION_DENIED",
		},
		{
			name:       "tickflow universe permission denied",
			err:        errors.New(`all sector-ranking providers failed: HTTP status 403: {"code":"NO_UNIVERSE_PERMISSION","message":"无标的池查询权限"}`),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_PERMISSION_DENIED",
		},
		{
			name:       "tushare permission_required marker",
			err:        errors.New("all trading-status providers failed: Tushare permission_required(40203)"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_PERMISSION_DENIED",
		},
		{
			name:       "invalid upstream credential",
			err:        errors.New("all index-catalog providers failed: HTTP status 401: invalid token"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_PERMISSION_DENIED",
		},
		{
			name:          "upstream http 429",
			err:           errors.New("all quote providers failed: HTTP status 429"),
			wantStatus:    http.StatusServiceUnavailable,
			wantCode:      "PROVIDER_RATE_LIMITED",
			wantRetryable: true,
		},
		{
			name:          "chinese rate-limit wording",
			err:           errors.New("all quote providers failed: 请求过于频繁，请稍后重试"),
			wantStatus:    http.StatusServiceUnavailable,
			wantCode:      "PROVIDER_RATE_LIMITED",
			wantRetryable: true,
		},
		{
			name:       "generic upstream failure keeps legacy code",
			err:        errors.New("provider response included token=secret and raw payload"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_BAD_RESPONSE",
		},
		{
			name:       "eastmoney push2 http 403 block is not a credential failure",
			err:        errors.New("all sector-ranking providers failed: eastmoney HTTP status 403"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_BAD_RESPONSE",
		},
		{
			name:       "eastmoney transport failure keeps legacy code",
			err:        errors.New("all order-book providers failed: eastmoney request: HTTP dependency request failed"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_BAD_RESPONSE",
		},
		{
			name:       "http 401 without credential wording is not a credential failure",
			err:        errors.New("all quote providers failed: eastmoney HTTP status 401"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_BAD_RESPONSE",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeDomainErr(rec, tt.err, "request-123")

			var body errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.wantStatus || body.Error.Code != tt.wantCode ||
				body.Error.Class != "unavailable" || body.Error.Retryable != tt.wantRetryable {
				t.Fatalf("unexpected projection: status=%d error=%+v, want status=%d code=%s class=unavailable retryable=%v",
					rec.Code, body.Error, tt.wantStatus, tt.wantCode, tt.wantRetryable)
			}
			if body.Error.RequestID != "request-123" {
				t.Fatalf("request ID compatibility field was not preserved: %+v", body.Error)
			}
			for _, secret := range []string{"secret", "raw payload", "token=", "FREE_TIER_RESTRICTED", "NO_UNIVERSE_PERMISSION"} {
				if strings.Contains(body.Error.Message, secret) {
					t.Fatalf("public message leaked internal cause %q: %q", secret, body.Error.Message)
				}
			}
		})
	}
}

// TestProviderAccessFailureDoesNotShadowExistingProjections 保护既有投影的优先级：
// 新增分类只能追加在 context/校验/无 provider 分支之后，不得抢走它们的结论。
func TestProviderAccessFailureDoesNotShadowExistingProjections(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantClass  string
	}{
		{
			name:       "no enabled provider",
			err:        errors.New("no enabled data provider is available for this capability"),
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "PROVIDER_UNAVAILABLE",
			wantClass:  "unavailable",
		},
		{
			name:       "validation error",
			err:        errors.New("invalid A-share symbol: 600519"),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
			wantClass:  "validation",
		},
		{
			name:       "deadline exceeded",
			err:        context.DeadlineExceeded,
			wantStatus: http.StatusGatewayTimeout,
			wantCode:   "PROVIDER_TIMEOUT",
			wantClass:  "timeout",
		},
		{
			name:       "request canceled",
			err:        context.Canceled,
			wantStatus: http.StatusRequestTimeout,
			wantCode:   "REQUEST_CANCELED",
			wantClass:  "timeout",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeDomainErr(rec, tt.err, "request-123")
			var body errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.wantStatus || body.Error.Code != tt.wantCode || body.Error.Class != tt.wantClass {
				t.Fatalf("existing projection changed: status=%d error=%+v, want status=%d code=%s class=%s",
					rec.Code, body.Error, tt.wantStatus, tt.wantCode, tt.wantClass)
			}
		})
	}
}
