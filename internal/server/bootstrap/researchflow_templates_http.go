package bootstrap

import (
	"errors"
	"net/http"

	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// researchflowTemplatesHTTPHandler 只读回显本进程实际注册的 Workflow Template。
// 它是「完整报告能不能创建」的唯一可信来源：前端据此启用或禁用报告入口，
// 不再靠猜测模板是否注册。
type researchflowTemplatesHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	templates     []researchflowbootstrap.WorkflowTemplateSummary
	blocker       string
}

type researchflowTemplatesResponse struct {
	SchemaVersion           string                      `json:"schema_version"`
	Templates               []researchflowTemplateEntry `json:"templates"`
	CompleteReportAvailable bool                        `json:"complete_report_available"`
	Blocker                 string                      `json:"blocker,omitempty"`
}

type researchflowTemplateEntry struct {
	TemplateRef     string `json:"template_ref"`
	TemplateVersion string `json:"template_version"`
	OutputKind      string `json:"output_kind"`
}

// 完整报告不可用的稳定原因码。前端只做文案映射，不解析自由文本。
const (
	researchflowBlockerCapacityNotConfigured = "researchflow_capacity_not_configured"
	researchflowBlockerNewsFeedNotConfigured = "news_feed_sources_not_configured"
	researchflowBlockerProjectorNotAssembled = "complete_report_projector_unavailable"
)

func newResearchflowTemplatesHTTPHandler(
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	templates []researchflowbootstrap.WorkflowTemplateSummary,
	blocker string,
) (http.Handler, error) {
	if authenticator == nil || cookieName == "" {
		return nil, errors.New("researchflow template catalog requires Owner Session authentication")
	}
	h := &researchflowTemplatesHTTPHandler{
		authenticator: authenticator, cookieName: cookieName,
		templates: append([]researchflowbootstrap.WorkflowTemplateSummary(nil), templates...),
		blocker:   blocker,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/owner/researchflow/templates", h.getTemplates)
	return mux, nil
}

func (h *researchflowTemplatesHTTPHandler) getTemplates(w http.ResponseWriter, r *http.Request) {
	if _, ok := authenticateOwnerSession(
		w, r, h.authenticator, h.cookieName,
		"server.runtime_config_owner_required", "researchflow template catalog requires an Owner Session",
	); !ok {
		return
	}
	response := researchflowTemplatesResponse{
		SchemaVersion: "1.0.0",
		Templates:     []researchflowTemplateEntry{},
	}
	for _, summary := range h.templates {
		entry := researchflowTemplateEntry{
			TemplateRef:     summary.Ref,
			TemplateVersion: summary.Version,
			OutputKind:      summary.OutputKind,
		}
		if entry.OutputKind == template.OutputKindCompleteReport {
			response.CompleteReportAvailable = true
		}
		response.Templates = append(response.Templates, entry)
	}
	if !response.CompleteReportAvailable {
		response.Blocker = h.blocker
	}
	writeJSONOK(w, response)
}
