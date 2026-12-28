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
	quantFactorResearchWorkflowTemplateRef          = "quant.factor.research"
	quantFactorResearchWorkflowTemplateVersion      = "1.0.0"
	quantFactorResearchSeriesWorkflowTemplateRef     = "quant.factor.research.series"
	quantFactorResearchSeriesWorkflowTemplateVersion = "1.0.0"
)

func buildQuantFactorResearchWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	identity quantStageTemplateIdentity,
) (template.WorkflowTemplate, error) {
	if registry == nil || policies == nil || schemas == nil {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearch template prerequisites are incomplete")
	}
	if registry.Version() != identity.RegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("Quant FactorResearch Output Registry version mismatch: %q", registry.Version())
	}
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, identity.ProviderCodes); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"factor_code":"momentum_5d","group_count":3,"snapshot_request":{"universe":{"kind":"explicit_symbols","symbols":["000001.SZ","600000.SH","600519.SH"]},"decision_date":"2026-10-30","decision_as_of":"2026-10-30T07:00:00Z","research_system_as_of":"2026-12-01T00:00:00Z","history_start_date":"2026-09-01","forward_return_trading_days":5,"feature_adjustment_basis":"backward_adjusted","outcome_adjustment_basis":"backward_adjusted","required_fields":["close"]}}`)
	snapshot, err := schemas.Validate(context.Background(), quantFactorResearchParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant FactorResearch parameter Schema: %w", err)
	}
	if snapshot.Ref != quantFactorResearchParameterSchemaRef ||
		snapshot.Version != quantFactorResearchParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearch parameter Schema snapshot is inconsistent")
	}
	applicable, reason, err := (quantFactorResearchApplicabilityEvaluator{}).Evaluate(
		context.Background(),
		template.ApplicabilityRule{
			RuleRef: quantFactorResearchApplicabilityRuleRef, RuleVersion: quantFactorResearchApplicabilityVersion,
		},
		parameters,
	)
	if err != nil {
		return template.WorkflowTemplate{}, err
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearch applicability preflight rejected parameters")
	}
	entry, ok := registry.Entry(identity.StageCode, identity.OutputType, identity.SchemaVersion)
	if !ok || entry.PayloadSchemaRef != identity.PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != identity.QualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearch Output Registry entry does not match Stage contract")
	}
	value := template.WorkflowTemplate{
		Ref: quantFactorResearchWorkflowTemplateRef, Version: quantFactorResearchWorkflowTemplateVersion,
		RequiresHardRiskGate: false, AllowEmptyInputs: true,
		ParameterSchemaRef: quantFactorResearchParameterSchemaRef,
		OutputRegistryVersion: registry.Version(), ResourcePolicyRef: resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code: identity.StageCode, Required: true, Dependencies: []string{}, Priority: 0,
			Applicability: template.ApplicabilityRule{
				RuleRef: quantFactorResearchApplicabilityRuleRef, RuleVersion: quantFactorResearchApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref: "quant.factor.research.retry@1.0.0", MaxAttempts: 2, RetryableReasonCodes: []string{},
				Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
			},
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagateFail,
				OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail,
			},
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant FactorResearch template: %w", err)
	}
	return value, nil
}

func buildQuantFactorResearchSeriesWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	identity quantStageTemplateIdentity,
) (template.WorkflowTemplate, error) {
	if registry == nil || policies == nil || schemas == nil {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearchSeries template prerequisites are incomplete")
	}
	if registry.Version() != identity.RegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("Quant FactorResearchSeries Output Registry version mismatch: %q", registry.Version())
	}
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, identity.ProviderCodes); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"factor_code":"momentum_5d","group_count":3,"snapshot_batch_request":{"requests":[{"universe":{"kind":"explicit_symbols","symbols":["000001.SZ","600000.SH","600519.SH"]},"decision_date":"2026-10-29","decision_as_of":"2026-10-29T07:00:00Z","research_system_as_of":"2026-12-01T00:00:00Z","history_start_date":"2026-09-01","forward_return_trading_days":5,"feature_adjustment_basis":"backward_adjusted","outcome_adjustment_basis":"backward_adjusted","required_fields":["close"]},{"universe":{"kind":"explicit_symbols","symbols":["000001.SZ","600000.SH","600519.SH"]},"decision_date":"2026-10-30","decision_as_of":"2026-10-30T07:00:00Z","research_system_as_of":"2026-12-01T00:00:00Z","history_start_date":"2026-09-01","forward_return_trading_days":5,"feature_adjustment_basis":"backward_adjusted","outcome_adjustment_basis":"backward_adjusted","required_fields":["close"]}]}}`)
	snapshot, err := schemas.Validate(context.Background(), quantFactorResearchSeriesParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant FactorResearchSeries parameter Schema: %w", err)
	}
	if snapshot.Ref != quantFactorResearchSeriesParameterSchemaRef ||
		snapshot.Version != quantFactorResearchSeriesParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearchSeries parameter Schema snapshot is inconsistent")
	}
	applicable, reason, err := (quantFactorResearchSeriesApplicabilityEvaluator{}).Evaluate(
		context.Background(),
		template.ApplicabilityRule{
			RuleRef: quantFactorResearchSeriesApplicabilityRuleRef, RuleVersion: quantFactorResearchSeriesApplicabilityVersion,
		},
		parameters,
	)
	if err != nil {
		return template.WorkflowTemplate{}, err
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearchSeries applicability preflight rejected parameters")
	}
	entry, ok := registry.Entry(identity.StageCode, identity.OutputType, identity.SchemaVersion)
	if !ok || entry.PayloadSchemaRef != identity.PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != identity.QualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant FactorResearchSeries Output Registry entry does not match Stage contract")
	}
	value := template.WorkflowTemplate{
		Ref: quantFactorResearchSeriesWorkflowTemplateRef, Version: quantFactorResearchSeriesWorkflowTemplateVersion,
		RequiresHardRiskGate: false, AllowEmptyInputs: true,
		ParameterSchemaRef: quantFactorResearchSeriesParameterSchemaRef,
		OutputRegistryVersion: registry.Version(), ResourcePolicyRef: resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code: identity.StageCode, Required: true, Dependencies: []string{}, Priority: 0,
			Applicability: template.ApplicabilityRule{
				RuleRef: quantFactorResearchSeriesApplicabilityRuleRef, RuleVersion: quantFactorResearchSeriesApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref: "quant.factor.research.series.retry@1.0.0", MaxAttempts: 2, RetryableReasonCodes: []string{},
				Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
			},
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagateFail,
				OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail,
			},
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant FactorResearchSeries template: %w", err)
	}
	return value, nil
}
