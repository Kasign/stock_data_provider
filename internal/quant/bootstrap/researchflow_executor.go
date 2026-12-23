package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/risk"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// quantStageFailed 是四个 Quant Stage 共用的失败投影：
// 对外只返回冻结契约内的 reason code，对内把原始错误连同 Stage 身份写入服务端日志。
//
// 存在的理由：历史上四个 Stage 的兜底分支只产出 execution_failed，底层 error 被
// 完全丢弃，导致"输入缺失/日历降级/基础设施故障"在运维侧不可区分。对外契约不能
// 携带内部错误文本，因此原始错误只进日志，不改变对外 reason code 的可枚举性。
func quantStageFailed(
	request stageport.StageExecutionRequest,
	reasonCode string,
	cause error,
) stageport.StageExecutionResult {
	slog.Error("Quant Stage execution failed",
		"stage_code", request.StageCode,
		"reason_code", reasonCode,
		"run_ref", request.RunRef,
		"stage_ref", request.StageRef,
		"attempt_ref", request.AttemptRef,
		"correlation_id", request.CorrelationID,
		"system_as_of", request.SystemAsOf,
		"error", cause,
	)
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptFailed,
		StageStatus:   stageport.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

// stageBlockDiagnostic 是 Stage 因输入不适用而 blocked 时落库的结构化诊断。
// 它把"请求了什么"（请求参数，含日期区间）与"为什么失败"（reason code + 输入
// 质量事实）合并为一份 JSON，供前端诊断直接还原上下文，而不是只剩一个 code。
type stageBlockDiagnostic struct {
	ReasonCode   string                              `json:"reason_code"`
	SystemAsOf   string                              `json:"system_as_of"`
	Parameters   json.RawMessage                     `json:"parameters,omitempty"`
	InputQuality *quantapplication.InputQualityFacts `json:"input_quality,omitempty"`
}

// quantStageBlocked 表示输入不满足计算前提（PIT 缺口、质量不足、覆盖不足）：
// Stage 没有产出结果，但这不是执行故障。Run 是否因此失败由模板的 on_blocked
// 决定；量化链路选择 partial，让其余能独立判定的 Stage 保留自己的结果。
//
// 除 reason code 外，它把"请求参数（含日期区间）+ system_as_of + 输入质量事实"
// 序列化为一份 stageBlockDiagnostic 落进 DiagnosticRefs，使诊断 JSON 能看到
// 每个 Stage 请求了哪天数据、系统按哪天算、日历/覆盖率实际是什么状态。序列化
// 失败不影响 Stage 结果（诊断属 best-effort，缺失仅意味着诊断降级）。
func quantStageBlocked(
	request stageport.StageExecutionRequest,
	reasonCode string,
	cause error,
) stageport.StageExecutionResult {
	slog.Warn("Quant Stage blocked by unavailable input",
		"stage_code", request.StageCode,
		"reason_code", reasonCode,
		"run_ref", request.RunRef,
		"stage_ref", request.StageRef,
		"attempt_ref", request.AttemptRef,
		"correlation_id", request.CorrelationID,
		"system_as_of", request.SystemAsOf,
		"error", cause,
	)
	diagnostic := stageBlockDiagnostic{
		ReasonCode:   reasonCode,
		SystemAsOf:   formatStageSystemAsOf(request.SystemAsOf),
		Parameters:   request.Parameters,
		InputQuality: inputApplicabilityDetails(cause),
	}
	diagnosticRefs := []string{}
	if encoded, err := json.Marshal(diagnostic); err == nil {
		diagnosticRefs = append(diagnosticRefs, string(encoded))
	}
	return stageport.StageExecutionResult{
		AttemptStatus:  stageport.AttemptFailed,
		StageStatus:    stageport.StageBlocked,
		ReasonCodes:    []string{reasonCode},
		DiagnosticRefs: diagnosticRefs,
	}
}

// formatStageSystemAsOf 把 system_as_of 规范化为 RFC3339 UTC 字符串，零值时留空。
func formatStageSystemAsOf(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

// inputApplicabilityDetails 从错误链中提取 InputNotApplicableError 的 Details。
// 仅当错误确属"输入存在但不适用"且调用方填充了 Details 时返回非 nil。
func inputApplicabilityDetails(err error) *quantapplication.InputQualityFacts {
	var applicability *quantapplication.InputNotApplicableError
	if !errors.As(err, &applicability) {
		return nil
	}
	return applicability.Details
}

const (
	QuantSMA20StageCode  = quantstage.SMA20StageCode
	QuantFactorStageCode = quantstage.FactorStageCode
	QuantTrendStageCode  = quantstage.TrendStageCode
	QuantRiskStageCode   = quantstage.RiskStageCode
)

type quantSMA20StageParameters struct {
	Symbol    string `json:"symbol"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Limit     int    `json:"limit"`
}

type sma20StageAdapter interface {
	Execute(context.Context, quantstage.SMA20Request) (quantstage.SMA20Output, quantstage.SMA20QualitySummary, error)
}

type quantSMA20StageExecutor struct {
	adapter sma20StageAdapter
}

func (executor quantSMA20StageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.StageCode != quantstage.SMA20StageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant SMA20 Stage Executor is unavailable")
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return quantStageFailed(request, "quant_resource_policy_invalid", err), nil
	}
	var parameters quantSMA20StageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&parameters); err == nil {
		err = ensureQuantJSONEOF(decoder)
	}
	if err != nil {
		return quantStageFailed(request, "quant_sma20_invalid_parameters", err), nil
	}
	ctx = withQuantRunRef(ctx, request.RunRef)
	output, quality, err := executor.adapter.Execute(ctx, quantstage.SMA20Request{
		Symbol: parameters.Symbol, StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf, AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptTimedOut,
				StageStatus:   stageport.StageTimedOut,
				ReasonCodes:   []string{"quant_sma20_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptCancelled,
				StageStatus:   stageport.StageCancelled,
				ReasonCodes:   []string{"quant_sma20_cancelled"},
			}, nil
		case marketdataapp.ClassifyAuthorizationError(err) != marketdataapp.AuthorizationNone:
			return quantStageFailed(request, dataAuthorizationReasonCode(marketdataapp.ClassifyAuthorizationError(err)), err), nil
		default:
			if reasonCode, ok := quantcontract.InputInapplicableReasonCode("quant_sma20_", err); ok {
				return quantStageBlocked(request, reasonCode, err), nil
			}
			return quantStageFailed(request, "quant_sma20_execution_failed", err), nil
		}
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_sma20_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return quantStageFailed(request, "quant_sma20_quality_encoding_failed", err), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType:     quantstage.SMA20OutputType,
		SchemaVersion:  quantstage.SMA20SchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	switch output.MetricStatus {
	case "available":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptSucceeded,
			StageStatus:    stageport.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "insufficient_data":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptDegraded,
			StageStatus:    stageport.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_sma20_insufficient_data"},
		}, nil
	default:
		return quantStageFailed(request, "quant_sma20_result_status_invalid",
			fmt.Errorf("unexpected metric status %q", output.MetricStatus)), nil
	}
}

// resolveQuantDailyBarsProviders 从独立 Quant 策略或报告组合策略中提取 Data 的 DailyBars 来源集合。
// 组合策略还包含 Feed 引用；Quant 只消费其中已校验的 DailyBars Provider 白名单。
func resolveQuantDailyBarsProviders(snapshot stageport.ResourcePolicySnapshot) ([]string, error) {
	if snapshot.PolicyRef != stageport.QuantDailyBarsProvidersRef &&
		snapshot.PolicyRef != stageport.ReportResearchCompositeRef {
		return nil, fmt.Errorf("unexpected Quant ResourcePolicy ref %q", snapshot.PolicyRef)
	}
	if err := stageport.ValidateSnapshot(snapshot); err != nil {
		return nil, err
	}
	if len(snapshot.AllowedProviderCodes) == 0 {
		return nil, stageport.ErrInvalidResourcePolicy
	}
	return append([]string(nil), snapshot.AllowedProviderCodes...), nil
}

func dataAuthorizationReasonCode(kind marketdataapp.AuthorizationKind) string {
	switch kind {
	case marketdataapp.AuthorizationDenied:
		return "data_authorization_denied"
	case marketdataapp.AuthorizationUnavailable:
		return "data_authorization_unavailable"
	case marketdataapp.AuthorizationInvalid:
		return "data_authorization_reference_invalid"
	default:
		return "data_authorization_unavailable"
	}
}

func ensureQuantJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("Quant stage parameters contain trailing JSON")
	}
	return nil
}

func containsQuantProviderCode(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

var _ stageport.Executor = quantSMA20StageExecutor{}

type quantFactorStageParameters struct {
	FactorCodes []string `json:"factor_codes"`
	Symbol string `json:"symbol"`
	StartDate string `json:"start_date"`
	EndDate string `json:"end_date"`
	Limit int `json:"limit"`
}

type factorStageAdapter interface {
	ExecuteBatch(context.Context, quantstage.FactorBatchRequest) ([]quantstage.FactorOutput, []quantstage.FactorQualitySummary, error)
}

type quantFactorStageExecutor struct { adapter factorStageAdapter }

func (executor quantFactorStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.StageCode != quantstage.FactorStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant Factor Stage Executor is unavailable")
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil { return quantStageFailed(request, "quant_resource_policy_invalid", err), nil }
	var parameters quantFactorStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&parameters); err == nil { err = ensureQuantJSONEOF(decoder) }
	if err != nil {
		return quantStageFailed(request, "quant_factor_invalid_parameters", err), nil
	}
	// 策略只引用 SMA 指标时，不需要生产 Factor 结果；将该 Stage 标记为跳过即可。
	if len(parameters.FactorCodes) == 0 {
		return stageport.StageExecutionResult{
			AttemptStatus: stageport.AttemptSkipped,
			StageStatus:   stageport.StageSkipped,
			ReasonCodes:   []string{"quant_factor_not_required"},
		}, nil
	}
	ctx = withQuantRunRef(ctx, request.RunRef)
	outputs, qualities, err := executor.adapter.ExecuteBatch(ctx, quantstage.FactorBatchRequest{
		FactorCodes: parameters.FactorCodes, Symbol: parameters.Symbol, StartDate: parameters.StartDate,
		EndDate: parameters.EndDate, Limit: parameters.Limit, SystemAsOf: request.SystemAsOf,
		AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptTimedOut, StageStatus: stageport.StageTimedOut, ReasonCodes: []string{"quant_factor_deadline_exceeded"}}, nil
		case errors.Is(err, context.Canceled):
			return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptCancelled, StageStatus: stageport.StageCancelled, ReasonCodes: []string{"quant_factor_cancelled"}}, nil
		case marketdataapp.ClassifyAuthorizationError(err) != marketdataapp.AuthorizationNone:
			return quantStageFailed(request, dataAuthorizationReasonCode(marketdataapp.ClassifyAuthorizationError(err)), err), nil
		case errors.Is(err, quantstage.ErrInvalidFactorStageRequest):
			return quantStageFailed(request, "quant_factor_invalid_parameters", err), nil
		default:
			if reasonCode, ok := quantcontract.InputInapplicableReasonCode("quant_factor_", err); ok { return quantStageBlocked(request, reasonCode, err), nil }
			return quantStageFailed(request, "quant_factor_execution_failed", err), nil
		}
	}
	if len(outputs) == 0 || len(outputs) != len(qualities) {
		return quantStageFailed(request, "quant_factor_result_status_invalid", errors.New("Factor outputs and quality summaries do not match")), nil
	}
	payload, err := json.Marshal(quantstage.FactorBatchOutput{SchemaVersion: quantstage.FactorBatchSchemaVersion, Results: outputs})
	if err != nil { return quantStageFailed(request, "quant_factor_output_encoding_failed", err), nil }
	qualityJSON, err := json.Marshal(quantstage.FactorBatchQualitySummary{SchemaVersion: quantstage.FactorBatchQualitySchemaVersion, Results: qualities})
	if err != nil { return quantStageFailed(request, "quant_factor_quality_encoding_failed", err), nil }
	if err := quantstage.ValidateFactorBatchOutputJSON(payload); err != nil { return quantStageFailed(request, "quant_factor_output_invalid", err), nil }
	if err := quantstage.ValidateFactorBatchQualitySummaryJSON(qualityJSON); err != nil { return quantStageFailed(request, "quant_factor_quality_invalid", err), nil }
	providerResult := &stageport.ProviderResult{OutputType: quantstage.FactorOutputType, SchemaVersion: quantstage.FactorBatchSchemaVersion, Payload: payload, QualitySummary: qualityJSON, DiagnosticRefs: []string{}}
	for _, output := range outputs {
		if output.MetricStatus == "insufficient_data" {
			return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded, ProviderResult: providerResult, ReasonCodes: []string{"quant_factor_insufficient_data"}}, nil
		}
	}
	return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded, ProviderResult: providerResult}, nil
}

var _ stageport.Executor = quantFactorStageExecutor{}

type quantTrendStageParameters struct {
	Symbol    string `json:"symbol"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Limit     int    `json:"limit"`
}

type trendStageAdapter interface {
	Execute(context.Context, quantstage.TrendRequest) (quantstage.TrendOutput, quantstage.TrendQualitySummary, error)
}

type quantTrendStageExecutor struct {
	adapter trendStageAdapter
}

func (executor quantTrendStageExecutor) ExecuteStage(
	ctx context.Context,
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.StageCode != quantstage.TrendStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant Trend Stage Executor is unavailable")
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return quantStageFailed(request, "quant_resource_policy_invalid", err), nil
	}
	var parameters quantTrendStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&parameters); err == nil {
		err = ensureQuantJSONEOF(decoder)
	}
	if err != nil {
		return quantStageFailed(request, "quant_trend_invalid_parameters", err), nil
	}
	ctx = withQuantRunRef(ctx, request.RunRef)
	output, quality, err := executor.adapter.Execute(ctx, quantstage.TrendRequest{
		Symbol:    parameters.Symbol,
		StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf, AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptTimedOut,
				StageStatus:   stageport.StageTimedOut,
				ReasonCodes:   []string{"quant_trend_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptCancelled,
				StageStatus:   stageport.StageCancelled,
				ReasonCodes:   []string{"quant_trend_cancelled"},
			}, nil
		case marketdataapp.ClassifyAuthorizationError(err) != marketdataapp.AuthorizationNone:
			return quantStageFailed(request, dataAuthorizationReasonCode(marketdataapp.ClassifyAuthorizationError(err)), err), nil
		case errors.Is(err, quantstage.ErrInvalidTrendStageRequest):
			return quantStageFailed(request, "quant_trend_invalid_parameters", err), nil
		default:
			if reasonCode, ok := quantcontract.InputInapplicableReasonCode("quant_trend_", err); ok {
				return quantStageBlocked(request, reasonCode, err), nil
			}
			return quantStageFailed(request, "quant_trend_execution_failed", err), nil
		}
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_trend_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return quantStageFailed(request, "quant_trend_quality_encoding_failed", err), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType:     quantstage.TrendOutputType,
		SchemaVersion:  quantstage.TrendSchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	switch output.ResultStatus {
	case "completed":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptSucceeded,
			StageStatus:    stageport.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "insufficient_data":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptDegraded,
			StageStatus:    stageport.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_trend_insufficient_data"},
		}, nil
	default:
		return quantStageFailed(request, "quant_trend_result_status_invalid",
			fmt.Errorf("unexpected result status %q", output.ResultStatus)), nil
	}
}

var _ stageport.Executor = quantTrendStageExecutor{}

type quantRiskStageParameters struct {
	Symbol    string `json:"symbol"`
	TradeDate string `json:"trade_date"`
}

type riskStageAdapter interface {
	Execute(context.Context, quantstage.RiskRequest) (quantstage.RiskOutput, quantstage.RiskQualitySummary, error)
}

type quantRiskStageExecutor struct {
	adapter riskStageAdapter
}

// quantRiskStageDiagnostic 只暴露解释输入质量所需的稳定字段，不复制 RiskDecision 明细。
// Risk 门禁结论仍以受保护的 Stage Output 为准，诊断引用只帮助定位哪些事实缺失或降级。
type quantRiskStageDiagnostic struct {
	ReasonCode         string   `json:"reason_code"`
	QualityStatus      string   `json:"quality_status"`
	DecisionStatus     string   `json:"decision_status"`
	ResultStatus       string   `json:"result_status"`
	MissingFacts       []string `json:"missing_facts"`
	MissingFactReasons []string `json:"missing_fact_reasons"`
	BlockingFacts      []string `json:"blocking_facts"`
}

func (executor quantRiskStageExecutor) ExecuteStage(
	ctx context.Context,
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.StageCode != quantstage.RiskStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant Risk Stage Executor is unavailable")
	}
	var parameters quantRiskStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	decodeErr := decoder.Decode(&parameters)
	if decodeErr == nil {
		decodeErr = ensureQuantJSONEOF(decoder)
	}
	if decodeErr != nil {
		return quantStageFailed(request, "quant_risk_invalid_parameters", decodeErr), nil
	}
	// 参数 Schema 在创建 Run 时已校验过，但执行期仍要自己把关：
	// 空 symbol/trade_date 会让 Data 用空值去查 PIT，属于必须前置拦掉的错配。
	if parameters.Symbol == "" || parameters.TradeDate == "" {
		return quantStageFailed(request, "quant_risk_invalid_parameters",
			errors.New("risk stage requires non-empty symbol and trade_date")), nil
	}
	output, quality, err := executor.adapter.Execute(ctx, quantstage.RiskRequest{
		Symbol: parameters.Symbol, TradeDate: parameters.TradeDate, SystemAsOf: request.SystemAsOf,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptTimedOut,
				StageStatus:   stageport.StageTimedOut,
				ReasonCodes:   []string{"quant_risk_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return stageport.StageExecutionResult{
				AttemptStatus: stageport.AttemptCancelled,
				StageStatus:   stageport.StageCancelled,
				ReasonCodes:   []string{"quant_risk_cancelled"},
			}, nil
		case marketdataapp.ClassifyAuthorizationError(err) != marketdataapp.AuthorizationNone:
			return quantStageFailed(request, dataAuthorizationReasonCode(marketdataapp.ClassifyAuthorizationError(err)), err), nil
		case errors.Is(err, quantstage.ErrInvalidRiskStageRequest),
			errors.Is(err, quantapplication.ErrInvalidCreateRiskRequest):
			return quantStageFailed(request, "quant_risk_invalid_parameters", err), nil
		case errors.Is(err, quantapplication.ErrInvalidRiskSnapshot),
			errors.Is(err, quantapplication.ErrInvalidTradingFactsSnapshot),
			errors.Is(err, quantapplication.ErrInvalidOrderBookFactsSnapshot):
			return quantStageFailed(request, "quant_risk_invalid_facts_snapshot", err), nil
		default:
			if reasonCode, ok := quantcontract.InputInapplicableReasonCode("quant_risk_", err); ok {
				return quantStageBlocked(request, reasonCode, err), nil
			}
			return quantStageFailed(request, "quant_risk_execution_failed", err), nil
		}
	}
	// 规则执行失败（unknown）不是"评估完成"：不产出可读的 Stage Output，
	// 否则下游会把 failed 的决策当成一次正常评估结果。
	if output.Status != risk.DecisionPass && output.Status != risk.DecisionReject {
		return quantStageFailed(request, "quant_risk_decision_unknown",
			fmt.Errorf("unexpected risk decision status %q", output.Status)), nil
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_risk_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return quantStageFailed(request, "quant_risk_quality_encoding_failed", err), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType:     quantstage.RiskOutputType,
		SchemaVersion:  quantstage.RiskSchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	if quality.QualityStatus == "degraded" {
		// Run Event 直接携带轻量诊断，避免只能拿到笼统的 degraded_facts；
		// 完整结果仍由 ProviderResult 持久化，诊断中不包含 RiskDecision 原始内容。
		diagnostic := quantRiskStageDiagnostic{
			ReasonCode: "quant_risk_degraded_facts", QualityStatus: quality.QualityStatus,
			DecisionStatus: quality.DecisionStatus, ResultStatus: quality.ResultStatus,
			MissingFacts:       append([]string{}, quality.MissingFacts...),
			MissingFactReasons: append([]string{}, quality.MissingFactReasons...),
			BlockingFacts:      append([]string{}, quality.BlockingFacts...),
		}
		diagnosticRefs := []string{}
		if encoded, encodeErr := json.Marshal(diagnostic); encodeErr == nil {
			diagnosticRefs = append(diagnosticRefs, string(encoded))
		}
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptDegraded,
			StageStatus:    stageport.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_risk_degraded_facts"},
			DiagnosticRefs: diagnosticRefs,
		}, nil
	}
	return stageport.StageExecutionResult{
		AttemptStatus:  stageport.AttemptSucceeded,
		StageStatus:    stageport.StageSucceeded,
		ProviderResult: providerResult,
	}, nil
}

var _ stageport.Executor = quantRiskStageExecutor{}

func newQuantSMA20StageExecutor(adapter sma20StageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant SMA20 executor requires the Quant Stage adapter")
	}
	return quantSMA20StageExecutor{adapter: adapter}, nil
}

func newQuantFactorStageExecutor(adapter factorStageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Factor executor requires the Quant Stage adapter")
	}
	return quantFactorStageExecutor{adapter: adapter}, nil
}

func newQuantTrendStageExecutor(adapter trendStageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Trend executor requires the Quant Stage adapter")
	}
	return quantTrendStageExecutor{adapter: adapter}, nil
}

func newQuantRiskStageExecutor(adapter riskStageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Risk executor requires the Quant Stage adapter")
	}
	return quantRiskStageExecutor{adapter: adapter}, nil
}
