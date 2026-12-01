package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/risk"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const (
	QuantSMA20StageCode = quantstage.SMA20StageCode
	QuantFactorStageCode = quantstage.FactorStageCode
	QuantTrendStageCode = quantstage.TrendStageCode
	QuantRiskStageCode = quantstage.RiskStageCode
)

type quantSMA20StageParameters struct {
	Symbol    string `json:"symbol"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Limit     int    `json:"limit"`
}

type SMA20StageAdapter interface {
	Execute(context.Context, quantstage.SMA20Request) (quantstage.SMA20Output, quantstage.SMA20QualitySummary, error)
}

type quantSMA20StageExecutor struct {
	adapter SMA20StageAdapter
}

func (executor quantSMA20StageExecutor) ExecuteStage(ctx context.Context, request application.StageExecutionRequest) (application.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.Stage.Code != quantstage.SMA20StageCode {
		return application.StageExecutionResult{}, errors.New("Quant SMA20 Stage Executor is unavailable")
	}
	providers, err := ResolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return failedQuantSMA20Stage("quant_resource_policy_invalid"), nil
	}
	var parameters quantSMA20StageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil || EnsureQuantJSONEOF(decoder) != nil {
		return failedQuantSMA20Stage("quant_sma20_invalid_parameters"), nil
	}
	output, quality, err := executor.adapter.Execute(ctx, quantstage.SMA20Request{
		Symbol: parameters.Symbol, StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf, AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptTimedOut,
				StageStatus:   domain.StageTimedOut,
				ReasonCodes:   []string{"quant_sma20_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptCancelled,
				StageStatus:   domain.StageCancelled,
				ReasonCodes:   []string{"quant_sma20_cancelled"},
			}, nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationDenied):
			return failedQuantSMA20Stage("data_authorization_denied"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationUnavailable):
			return failedQuantSMA20Stage("data_authorization_unavailable"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationInvalid):
			return failedQuantSMA20Stage("data_authorization_reference_invalid"), nil
		default:
			if reasonCode, ok := QuantInputInapplicableReasonCode("quant_sma20_", err); ok {
				return failedQuantSMA20Stage(reasonCode), nil
			}
			return failedQuantSMA20Stage("quant_sma20_execution_failed"), nil
		}
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return failedQuantSMA20Stage("quant_sma20_output_encoding_failed"), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return failedQuantSMA20Stage("quant_sma20_quality_encoding_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType:     quantstage.SMA20OutputType,
		SchemaVersion:  quantstage.SMA20SchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	switch output.MetricStatus {
	case "available":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptSucceeded,
			StageStatus:    domain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "insufficient_data":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptDegraded,
			StageStatus:    domain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_sma20_insufficient_data"},
		}, nil
	default:
		return failedQuantSMA20Stage("quant_sma20_result_status_invalid"), nil
	}
}

func ResolveQuantDailyBarsProviders(snapshot resourcepolicy.Snapshot) ([]string, error) {
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		return nil, err
	}
	if snapshot.PolicyRef != resourcepolicy.QuantDailyBarsProvidersRef {
		return nil, fmt.Errorf("unexpected Quant ResourcePolicy ref %q", snapshot.PolicyRef)
	}
	if err := registry.ValidateSnapshot(snapshot); err != nil {
		return nil, err
	}
	if len(snapshot.AllowedProviderCodes) != 1 || snapshot.AllowedProviderCodes[0] != quantstage.SMA20ProviderCode {
		return nil, resourcepolicy.ErrInvalidInventory
	}
	return append([]string(nil), snapshot.AllowedProviderCodes...), nil
}

func failedQuantSMA20Stage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

func EnsureQuantJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("Quant SMA20 parameters contain trailing JSON")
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

var _ application.StageExecutor = quantSMA20StageExecutor{}


type quantFactorStageParameters struct {
	FactorCode string `json:"factor_code"`
	Symbol     string `json:"symbol"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date"`
	Limit      int    `json:"limit"`
}

type FactorStageAdapter interface {
	Execute(context.Context, quantstage.FactorRequest) (quantstage.FactorOutput, quantstage.FactorQualitySummary, error)
}

type quantFactorStageExecutor struct {
	adapter FactorStageAdapter
}

func (executor quantFactorStageExecutor) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.Stage.Code != quantstage.FactorStageCode {
		return application.StageExecutionResult{}, errors.New("Quant Factor Stage Executor is unavailable")
	}
	providers, err := ResolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return failedQuantFactorStage("quant_resource_policy_invalid"), nil
	}
	var parameters quantFactorStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil || EnsureQuantJSONEOF(decoder) != nil {
		return failedQuantFactorStage("quant_factor_invalid_parameters"), nil
	}
	output, quality, err := executor.adapter.Execute(ctx, quantstage.FactorRequest{
		FactorCode: parameters.FactorCode,
		Symbol:     parameters.Symbol, StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf, AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptTimedOut,
				StageStatus:   domain.StageTimedOut,
				ReasonCodes:   []string{"quant_factor_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptCancelled,
				StageStatus:   domain.StageCancelled,
				ReasonCodes:   []string{"quant_factor_cancelled"},
			}, nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationDenied):
			return failedQuantFactorStage("data_authorization_denied"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationUnavailable):
			return failedQuantFactorStage("data_authorization_unavailable"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationInvalid):
			return failedQuantFactorStage("data_authorization_reference_invalid"), nil
		case errors.Is(err, quantstage.ErrInvalidFactorStageRequest):
			return failedQuantFactorStage("quant_factor_invalid_parameters"), nil
		default:
			if reasonCode, ok := QuantInputInapplicableReasonCode("quant_factor_", err); ok {
				return failedQuantFactorStage(reasonCode), nil
			}
			return failedQuantFactorStage("quant_factor_execution_failed"), nil
		}
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return failedQuantFactorStage("quant_factor_output_encoding_failed"), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return failedQuantFactorStage("quant_factor_quality_encoding_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType:     quantstage.FactorOutputType,
		SchemaVersion:  quantstage.FactorSchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	switch output.MetricStatus {
	case "available":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptSucceeded,
			StageStatus:    domain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "insufficient_data":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptDegraded,
			StageStatus:    domain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_factor_insufficient_data"},
		}, nil
	default:
		return failedQuantFactorStage("quant_factor_result_status_invalid"), nil
	}
}

func failedQuantFactorStage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

var _ application.StageExecutor = quantFactorStageExecutor{}


type quantTrendStageParameters struct {
	Symbol    string `json:"symbol"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Limit     int    `json:"limit"`
}

type TrendStageAdapter interface {
	Execute(context.Context, quantstage.TrendRequest) (quantstage.TrendOutput, quantstage.TrendQualitySummary, error)
}

type quantTrendStageExecutor struct {
	adapter TrendStageAdapter
}

func (executor quantTrendStageExecutor) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.Stage.Code != quantstage.TrendStageCode {
		return application.StageExecutionResult{}, errors.New("Quant Trend Stage Executor is unavailable")
	}
	providers, err := ResolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return failedQuantTrendStage("quant_resource_policy_invalid"), nil
	}
	var parameters quantTrendStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil || EnsureQuantJSONEOF(decoder) != nil {
		return failedQuantTrendStage("quant_trend_invalid_parameters"), nil
	}
	output, quality, err := executor.adapter.Execute(ctx, quantstage.TrendRequest{
		Symbol:    parameters.Symbol,
		StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf, AllowedProviderCodes: providers,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptTimedOut,
				StageStatus:   domain.StageTimedOut,
				ReasonCodes:   []string{"quant_trend_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptCancelled,
				StageStatus:   domain.StageCancelled,
				ReasonCodes:   []string{"quant_trend_cancelled"},
			}, nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationDenied):
			return failedQuantTrendStage("data_authorization_denied"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationUnavailable):
			return failedQuantTrendStage("data_authorization_unavailable"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationInvalid):
			return failedQuantTrendStage("data_authorization_reference_invalid"), nil
		case errors.Is(err, quantstage.ErrInvalidTrendStageRequest):
			return failedQuantTrendStage("quant_trend_invalid_parameters"), nil
		default:
			if reasonCode, ok := QuantInputInapplicableReasonCode("quant_trend_", err); ok {
				return failedQuantTrendStage(reasonCode), nil
			}
			return failedQuantTrendStage("quant_trend_execution_failed"), nil
		}
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return failedQuantTrendStage("quant_trend_output_encoding_failed"), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return failedQuantTrendStage("quant_trend_quality_encoding_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType:     quantstage.TrendOutputType,
		SchemaVersion:  quantstage.TrendSchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	switch output.ResultStatus {
	case "completed":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptSucceeded,
			StageStatus:    domain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "insufficient_data":
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptDegraded,
			StageStatus:    domain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_trend_insufficient_data"},
		}, nil
	default:
		return failedQuantTrendStage("quant_trend_result_status_invalid"), nil
	}
}

func failedQuantTrendStage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

var _ application.StageExecutor = quantTrendStageExecutor{}


type quantRiskStageParameters struct {
	Symbol    string `json:"symbol"`
	TradeDate string `json:"trade_date"`
}

type RiskStageAdapter interface {
	Execute(context.Context, quantstage.RiskRequest) (quantstage.RiskOutput, quantstage.RiskQualitySummary, error)
}

type quantRiskStageExecutor struct {
	adapter RiskStageAdapter
}

func (executor quantRiskStageExecutor) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	if executor.adapter == nil || ctx == nil || request.Stage.Code != quantstage.RiskStageCode {
		return application.StageExecutionResult{}, errors.New("Quant Risk Stage Executor is unavailable")
	}
	var parameters quantRiskStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil || EnsureQuantJSONEOF(decoder) != nil {
		return failedQuantRiskStage("quant_risk_invalid_parameters"), nil
	}
	// 参数 Schema 在创建 Run 时已校验过，但执行期仍要自己把关：
	// 空 symbol/trade_date 会让 Data 用空值去查 PIT，属于必须前置拦掉的错配。
	if parameters.Symbol == "" || parameters.TradeDate == "" {
		return failedQuantRiskStage("quant_risk_invalid_parameters"), nil
	}
	output, quality, err := executor.adapter.Execute(ctx, quantstage.RiskRequest{
		Symbol: parameters.Symbol, TradeDate: parameters.TradeDate, SystemAsOf: request.SystemAsOf,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptTimedOut,
				StageStatus:   domain.StageTimedOut,
				ReasonCodes:   []string{"quant_risk_deadline_exceeded"},
			}, nil
		case errors.Is(err, context.Canceled):
			return application.StageExecutionResult{
				AttemptStatus: domain.AttemptCancelled,
				StageStatus:   domain.StageCancelled,
				ReasonCodes:   []string{"quant_risk_cancelled"},
			}, nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationDenied):
			return failedQuantRiskStage("data_authorization_denied"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationUnavailable):
			return failedQuantRiskStage("data_authorization_unavailable"), nil
		case errors.Is(err, marketdataapplication.ErrDataAuthorizationInvalid):
			return failedQuantRiskStage("data_authorization_reference_invalid"), nil
		case errors.Is(err, quantstage.ErrInvalidRiskStageRequest),
			errors.Is(err, quantapplication.ErrInvalidCreateRiskRequest):
			return failedQuantRiskStage("quant_risk_invalid_parameters"), nil
		case errors.Is(err, quantapplication.ErrInvalidRiskSnapshot),
			errors.Is(err, quantapplication.ErrInvalidTradingFactsSnapshot),
			errors.Is(err, quantapplication.ErrInvalidOrderBookFactsSnapshot):
			return failedQuantRiskStage("quant_risk_invalid_facts_snapshot"), nil
		default:
			return failedQuantRiskStage("quant_risk_execution_failed"), nil
		}
	}
	// 规则执行失败（unknown）不是"评估完成"：不产出可读的 Stage Output，
	// 否则下游会把 failed 的决策当成一次正常评估结果。
	if output.Status != risk.DecisionPass && output.Status != risk.DecisionReject {
		return failedQuantRiskStage("quant_risk_decision_unknown"), nil
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return failedQuantRiskStage("quant_risk_output_encoding_failed"), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return failedQuantRiskStage("quant_risk_quality_encoding_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType:     quantstage.RiskOutputType,
		SchemaVersion:  quantstage.RiskSchemaVersion,
		Payload:        payload,
		QualitySummary: qualityJSON,
		DiagnosticRefs: []string{},
	}
	if quality.QualityStatus == "degraded" {
		return application.StageExecutionResult{
			AttemptStatus:  domain.AttemptDegraded,
			StageStatus:    domain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"quant_risk_degraded_facts"},
		}, nil
	}
	return application.StageExecutionResult{
		AttemptStatus:  domain.AttemptSucceeded,
		StageStatus:    domain.StageSucceeded,
		ProviderResult: providerResult,
	}, nil
}

func failedQuantRiskStage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: domain.AttemptFailed,
		StageStatus:   domain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

var _ application.StageExecutor = quantRiskStageExecutor{}


func QuantInputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	var applicability *quantapplication.InputNotApplicableError
	if !errors.As(err, &applicability) {
		return "", false
	}
	switch applicability.ReasonCode {
	case quantapplication.ReasonInputPITUnavailable:
		return stagePrefix + "input_pit_unavailable", true
	case quantapplication.ReasonInputQualityInvalid:
		return stagePrefix + "input_quality_invalid", true
	case quantapplication.ReasonInputCalendarInvalid:
		return stagePrefix + "input_calendar_quality_invalid", true
	case quantapplication.ReasonInputCoverageInsufficient:
		return stagePrefix + "input_coverage_insufficient", true
	case quantapplication.ReasonInputBarsBelowMinimum:
		return stagePrefix + "input_bars_below_minimum", true
	case quantapplication.ReasonInputCoverageBelowPolicy:
		return stagePrefix + "input_coverage_below_policy", true
	case quantapplication.ReasonInputBarQualityInvalid:
		return stagePrefix + "input_bar_quality_invalid", true
	default:
		// 新增原因未在此登记时仍要保留"不可用"的事实，但不得伪造具体原因。
		return stagePrefix + "input_not_applicable", true
	}
}

func NewQuantSMA20StageExecutor(adapter SMA20StageAdapter) (application.StageExecutor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant SMA20 executor requires the Quant Stage adapter")
	}
	return quantSMA20StageExecutor{adapter: adapter}, nil
}

func NewQuantFactorStageExecutor(adapter FactorStageAdapter) (application.StageExecutor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Factor executor requires the Quant Stage adapter")
	}
	return quantFactorStageExecutor{adapter: adapter}, nil
}

func NewQuantTrendStageExecutor(adapter TrendStageAdapter) (application.StageExecutor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Trend executor requires the Quant Stage adapter")
	}
	return quantTrendStageExecutor{adapter: adapter}, nil
}

func NewQuantRiskStageExecutor(adapter RiskStageAdapter) (application.StageExecutor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow Quant Risk executor requires the Quant Stage adapter")
	}
	return quantRiskStageExecutor{adapter: adapter}, nil
}
