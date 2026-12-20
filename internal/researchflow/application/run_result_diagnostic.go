package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

// runResultDiagnosticPayload 是无法生成完整研究报告时仍然保存的 Run 执行报告。
// 它只记录真实的 Run 状态、Stage 汇总和失败原因，不伪造 Quant、News 或 Risk 内容。
type runResultDiagnosticPayload struct {
	SchemaVersion     string               `json:"schema_version"`
	RunRef            string               `json:"run_ref"`
	SystemAsOf        string               `json:"system_as_of,omitempty"`
	ReportStatus      string               `json:"report_status"`
	RunStatus         domain.RunStatus     `json:"run_status"`
	TerminationReason string               `json:"termination_reason,omitempty"`
	ReportDiagnostic  reportDiagnostic     `json:"report_diagnostic"`
	ResultSummary     domain.ResultSummary `json:"result_summary"`
}

type reportDiagnostic struct {
	ReasonCode string `json:"reason_code"`
	Message    string `json:"message"`
}

// buildDiagnosticRunResult 在完整报告不可用时生成可持久化的诊断报告。
// 这不是空壳完整报告：Web 会明确显示诊断状态，并展示真实的 Stage 执行摘要。
func buildDiagnosticRunResult(run domain.Run, reasonCode, message string) (*RunResultProjection, error) {
	if strings.TrimSpace(run.Ref) == "" || run.ResultSummary == nil ||
		strings.TrimSpace(reasonCode) == "" || strings.TrimSpace(message) == "" {
		return nil, errors.New("Researchflow diagnostic RunResult inputs are incomplete")
	}
	payload := runResultDiagnosticPayload{
		SchemaVersion:     resultvalidation.RunResultPayloadSchemaVersion,
		RunRef:            run.Ref,
		ReportStatus:      "diagnostic",
		RunStatus:         run.Status,
		TerminationReason: run.TerminationReason,
		ReportDiagnostic:  reportDiagnostic{ReasonCode: reasonCode, Message: message},
		ResultSummary:     *run.ResultSummary,
	}
	// SystemAsOf 是 Run 创建时冻结的研究时点；未知或非 UTC 时不伪造时间。
	if !run.SystemAsOf.IsZero() && run.SystemAsOf.Location() == time.UTC {
		payload.SystemAsOf = run.SystemAsOf.UTC().Format(time.RFC3339Nano)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &RunResultProjection{ResultRef: run.Ref, SchemaVersion: payload.SchemaVersion, Payload: raw}, nil
}
