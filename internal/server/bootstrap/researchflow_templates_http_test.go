package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

func decodeTemplateCatalog(t *testing.T, recorder *httptest.ResponseRecorder) researchflowTemplatesResponse {
	t.Helper()
	var payload researchflowTemplatesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析模板清单失败: %v (body=%s)", err, recorder.Body.String())
	}
	return payload
}

func TestResearchflowTemplatesReportsCompleteReportAvailable(t *testing.T) {
	handler, err := newResearchflowTemplatesHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()}, "owner_session",
		[]researchflowbootstrap.WorkflowTemplateSummary{
			{Ref: "quant.research", Version: "1.0.1", OutputKind: "summary_only"},
			{Ref: "report.research", Version: "1.0.1", OutputKind: "complete_report", CompleteReport: true},
		},
		researchflowBlockerNewsFeedNotConfigured,
	)
	if err != nil {
		t.Fatalf("构造 Handler 失败: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/v1/owner/researchflow/templates", nil,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.Code)
	}
	payload := decodeTemplateCatalog(t, response)
	if !payload.CompleteReportAvailable {
		t.Fatalf("注册了完整报告模板时必须报告可用: %+v", payload)
	}
	if payload.Blocker != "" {
		t.Fatalf("可用时不得携带 blocker: %q", payload.Blocker)
	}
	if len(payload.Templates) != 2 || payload.Templates[1].OutputKind != "complete_report" {
		t.Fatalf("模板条目丢失输出类型: %+v", payload.Templates)
	}
}

func TestResearchflowTemplatesReportsBlockerWhenReportMissing(t *testing.T) {
	handler, err := newResearchflowTemplatesHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()}, "owner_session",
		[]researchflowbootstrap.WorkflowTemplateSummary{
			{Ref: "quant.research", Version: "1.0.1", OutputKind: "summary_only"},
		},
		researchflowBlockerNewsFeedNotConfigured,
	)
	if err != nil {
		t.Fatalf("构造 Handler 失败: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/v1/owner/researchflow/templates", nil,
	))
	payload := decodeTemplateCatalog(t, response)
	if payload.CompleteReportAvailable {
		t.Fatalf("未注册完整报告模板时不得报告可用: %+v", payload)
	}
	if payload.Blocker != researchflowBlockerNewsFeedNotConfigured {
		t.Fatalf("blocker = %q，期望 %q", payload.Blocker, researchflowBlockerNewsFeedNotConfigured)
	}
}

func TestResearchflowTemplatesRejectsNonOwnerSessionPrincipal(t *testing.T) {
	handler, err := newResearchflowTemplatesHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: platformsecurity.Principal{
			Kind: platformsecurity.IdentityService, AuthMethod: platformsecurity.AuthMethodServiceBearer,
			Subject: "worker", Scopes: []string{platformsecurity.ScopeDataRead},
		}}, "owner_session", nil, "",
	)
	if err != nil {
		t.Fatalf("构造 Handler 失败: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/v1/owner/researchflow/templates", nil,
	))
	if response.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403", response.Code)
	}
}

func TestResearchflowTemplatesEmptyCatalogStillReturnsArray(t *testing.T) {
	handler, err := newResearchflowTemplatesHTTPHandler(
		runtimeConfigAuthenticatorFake{principal: llmProbeOwnerPrincipal()}, "owner_session",
		nil, researchflowBlockerCapacityNotConfigured,
	)
	if err != nil {
		t.Fatalf("构造 Handler 失败: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(
		http.MethodGet, "/api/v1/owner/researchflow/templates", nil,
	))
	payload := decodeTemplateCatalog(t, response)
	if payload.Templates == nil || len(payload.Templates) != 0 {
		t.Fatalf("空清单必须是空数组而不是 null: %s", response.Body.String())
	}
	if payload.Blocker != researchflowBlockerCapacityNotConfigured {
		t.Fatalf("blocker = %q，期望 %q", payload.Blocker, researchflowBlockerCapacityNotConfigured)
	}
}
