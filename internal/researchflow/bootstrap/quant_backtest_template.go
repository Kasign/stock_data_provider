package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

const (
	quantBacktestWorkflowTemplateRef     = "quant.backtest"
	quantBacktestWorkflowTemplateVersion = "1.0.1"
	quantBacktestRetryPolicyRef          = "quant.backtest.retry@1.0.1"
)

// buildQuantBacktestWorkflowTemplate 为单证券日线模拟创建独立模板，不强迫普通策略研究同时执行回测。
// MaxAttempts=2 只为进程崩溃后的过期 Lease 恢复留一次机会；RetryableReasonCodes 为空，
// 普通业务错误仍不会自动重试，避免把 Provider/参数错误重复执行。
func buildQuantBacktestWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	applicability template.ApplicabilityEvaluator,
	identity quantStageTemplateIdentity,
) (template.WorkflowTemplate, error) {
	if registry == nil || policies == nil || schemas == nil || applicability == nil {
		return template.WorkflowTemplate{}, errors.New("Quant backtest template prerequisites are incomplete")
	}
	if registry.Version() != identity.RegistryVersion {
		return template.WorkflowTemplate{}, errors.New("Quant backtest Output Registry version mismatch")
	}
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, identity.ProviderCodes); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant backtest Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"}}`)
	schemaSnapshot, err := schemas.Validate(context.Background(), quantBacktestParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant backtest parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != quantBacktestParameterSchemaRef ||
		schemaSnapshot.Version != quantBacktestParameterSchemaVersion ||
		len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant backtest parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: quantBacktestApplicabilityRuleRef, RuleVersion: quantBacktestApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate Quant backtest applicability: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant backtest applicability preflight did not accept valid parameters")
	}
	entry, ok := registry.Entry(identity.StageCode, identity.OutputType, identity.SchemaVersion)
	if !ok || entry.PayloadSchemaRef != identity.PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != identity.QualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant backtest Output Registry entry does not match its Stage contract")
	}
	value := template.WorkflowTemplate{
		Ref: quantBacktestWorkflowTemplateRef, Version: quantBacktestWorkflowTemplateVersion,
		RequiresHardRiskGate: false, AllowEmptyInputs: true,
		ParameterSchemaRef:    quantBacktestParameterSchemaRef,
		OutputRegistryVersion: registry.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code: identity.StageCode, Required: true, Dependencies: []string{},
			Applicability: template.ApplicabilityRule{
				RuleRef: quantBacktestApplicabilityRuleRef, RuleVersion: quantBacktestApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref: quantBacktestRetryPolicyRef, MaxAttempts: 2,
				RetryableReasonCodes: []string{},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
			},
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagateFail,
				OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail,
				OnBlocked: domain.PropagateFail,
			},
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant backtest workflow template: %w", err)
	}
	return value, nil
}
