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

// Quant Risk 模板的冻结身份常量由本模块拥有。
const (
	QuantRiskWorkflowTemplateRef     = "quant.risk"
	QuantRiskWorkflowTemplateVersion = "1.0.0"
	QuantRiskRetryPolicyRef          = "quant.risk.retry@1.0.0"
)

// BuildQuantRiskWorkflowTemplate 构建并校验 Quant Risk 冻结工作流模板。
// identity 携带 Quant 模块的冻结 Stage 身份，由 Server 组合根注入，本模块不复制权威定义。
func BuildQuantRiskWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	applicability template.ApplicabilityEvaluator,
	identity QuantStageTemplateIdentity,
) (template.WorkflowTemplate, error) {
	if registry == nil || schemas == nil || applicability == nil || policies == nil {
		return template.WorkflowTemplate{}, errors.New("Quant Risk template prerequisites are incomplete")
	}
	if registry.Version() != identity.RegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("Quant Risk Output Registry version mismatch: %q", registry.Version())
	}
	// 交易事实来自 Data PIT，不消费 Provider；这里仍解析同一份资源策略，
	// 只是为了让模板的 ResourcePolicyRef 可解析，执行期不再校验 Provider 清单。
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, []string{identity.ProviderCode}); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-11-25"}`)
	schemaSnapshot, err := schemas.Validate(context.Background(), QuantRiskParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant Risk parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != QuantRiskParameterSchemaRef ||
		schemaSnapshot.Version != QuantRiskParameterSchemaVersion || len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant Risk parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: QuantRiskApplicabilityRuleRef, RuleVersion: QuantRiskApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate Quant Risk applicability rule: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant Risk applicability preflight did not accept the validated parameters")
	}
	entry, ok := registry.Entry(identity.StageCode, identity.OutputType, identity.SchemaVersion)
	if !ok || entry.PayloadSchemaRef != identity.PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != identity.QualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant Risk Output Registry entry does not match its Stage contract")
	}
	value := template.WorkflowTemplate{
		Ref:                   QuantRiskWorkflowTemplateRef,
		Version:               QuantRiskWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    QuantRiskParameterSchemaRef,
		OutputRegistryVersion: registry.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code:         identity.StageCode,
			Required:     true,
			Dependencies: []string{},
			Priority:     0,
			Applicability: template.ApplicabilityRule{
				RuleRef:     QuantRiskApplicabilityRuleRef,
				RuleVersion: QuantRiskApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref:                  QuantRiskRetryPolicyRef,
				MaxAttempts:          1,
				RetryableReasonCodes: []string{},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
				AttemptTimeoutMS:     60000,
			},
			// 拒绝不是 Stage 失败：评估完成即成功，结论由 payload 的 status 承载。
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagateAccept,
				OnSkipped:  domain.PropagateFail,
				OnFailed:   domain.PropagateFail,
				OnTimedOut: domain.PropagateFail,
				OnBlocked:  domain.PropagateFail,
			},
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate frozen Quant Risk workflow template: %w", err)
	}
	return value, nil
}
