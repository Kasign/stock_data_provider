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

// Quant Trend 模板的冻结身份常量由本模块拥有。
const (
	QuantTrendWorkflowTemplateRef     = "quant.trend"
	QuantTrendWorkflowTemplateVersion = "1.0.0"
	QuantTrendRetryPolicyRef          = "quant.trend.retry@1.0.0"
)

// buildQuantTrendWorkflowTemplate 构建并校验 Quant Trend 冻结工作流模板。
// identity 携带 Quant 模块的冻结 Stage 身份，由 Server 组合根注入，本模块不复制权威定义。
func buildQuantTrendWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	applicability template.ApplicabilityEvaluator,
	identity QuantStageTemplateIdentity,
) (template.WorkflowTemplate, error) {
	if registry == nil || schemas == nil || applicability == nil || policies == nil {
		return template.WorkflowTemplate{}, errors.New("Quant Trend template prerequisites are incomplete")
	}
	if registry.Version() != identity.RegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("Quant Trend Output Registry version mismatch: %q", registry.Version())
	}
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, []string{identity.ProviderCode}); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":61}`)
	schemaSnapshot, err := schemas.Validate(context.Background(), QuantTrendParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant Trend parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != QuantTrendParameterSchemaRef ||
		schemaSnapshot.Version != QuantTrendParameterSchemaVersion || len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant Trend parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: QuantTrendApplicabilityRuleRef, RuleVersion: QuantTrendApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate Quant Trend applicability rule: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant Trend applicability preflight did not accept the validated parameters")
	}
	entry, ok := registry.Entry(identity.StageCode, identity.OutputType, identity.SchemaVersion)
	if !ok || entry.PayloadSchemaRef != identity.PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != identity.QualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant Trend Output Registry entry does not match its Stage contract")
	}
	propagation := template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept,
		OnSkipped:  domain.PropagateFail,
		OnFailed:   domain.PropagateFail,
		OnTimedOut: domain.PropagateFail,
		OnBlocked:  domain.PropagateFail,
	}
	value := template.WorkflowTemplate{
		Ref:                   QuantTrendWorkflowTemplateRef,
		Version:               QuantTrendWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    QuantTrendParameterSchemaRef,
		OutputRegistryVersion: registry.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code:         identity.StageCode,
			Required:     true,
			Dependencies: []string{},
			Priority:     0,
			Applicability: template.ApplicabilityRule{
				RuleRef:     QuantTrendApplicabilityRuleRef,
				RuleVersion: QuantTrendApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref:                  QuantTrendRetryPolicyRef,
				MaxAttempts:          1,
				RetryableReasonCodes: []string{},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
				AttemptTimeoutMS:     120000,
			},
			Propagation: propagation,
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate frozen Quant Trend workflow template: %w", err)
	}
	return value, nil
}
