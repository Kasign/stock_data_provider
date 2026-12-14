package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

const (
	reportResearchWorkflowTemplateRef           = "report.research"
	reportResearchWorkflowTemplateVersion       = "1.2.0"
	reportResearchCombinedOutputRegistryVersion = "3.0.0"
	reportResearchPrepareEvidenceRetryPolicyRef = "report.research.news_prepare_evidence.retry@1.0.0"
)

// reportResearchPropagation 将独立 Stage 的非成功状态限定为 Run partial；完整报告的 Risk 必要性由 Projector 单独校验。
func reportResearchPropagation() template.PropagationPolicy {
	return template.PropagationPolicy{
		OnDegraded: domain.PropagatePartial,
		OnSkipped:  domain.PropagatePartial,
		OnFailed:   domain.PropagatePartial,
		OnTimedOut: domain.PropagatePartial,
		OnBlocked:  domain.PropagatePartial,
	}
}

// buildReportResearchWorkflowTemplate builds the report workflow from frozen News Evidence inputs plus four independent Quant stages.
func buildReportResearchWorkflowTemplate(
	newsPrepare *stageoutput.Registry,
	quantRegistries [4]*stageoutput.Registry,
	policies *resourcepolicy.Registry,
	contract quantResearchTemplateContract,
) (template.WorkflowTemplate, *stageoutput.Registry, error) {
	if newsPrepare == nil || policies == nil {
		return template.WorkflowTemplate{}, nil, errors.New("report.research template prerequisites are incomplete")
	}
	for _, registry := range quantRegistries {
		if registry == nil {
			return template.WorkflowTemplate{}, nil, errors.New("report.research Quant Output Registry is missing")
		}
	}
	combined, err := buildReportResearchOutputRegistry(newsPrepare, quantRegistries, contract)
	if err != nil {
		return template.WorkflowTemplate{}, nil, err
	}

	value := template.WorkflowTemplate{
		Ref:                   reportResearchWorkflowTemplateRef,
		Version:               reportResearchWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    reportResearchParameterSchemaRef,
		ParameterScope:        template.ParameterScopePerStage,
		OutputKind:            template.OutputKindCompleteReport,
		OutputRegistryVersion: combined.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{
			{
				Code:         newsstagecontract.PrepareEvidenceStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: newsSearchApplicabilityRuleRef, RuleVersion: newsSearchApplicabilityVersion,
				},
				Retry: template.RetryPolicy{
					Ref:                  reportResearchPrepareEvidenceRetryPolicyRef,
					MaxAttempts:          1,
					RetryableReasonCodes: []string{},
					Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
				},
				Propagation: reportResearchPropagation(),
			},
			{
				Code:         contract.SMAStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantSMA20ApplicabilityRuleRef, RuleVersion: quantSMA20ApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantSMA20RetryPolicyRef),
				Propagation: reportResearchPropagation(),
			},
			{
				Code:         contract.FactorStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantFactorApplicabilityRuleRef, RuleVersion: quantFactorApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantFactorRetryPolicyRef),
				Propagation: reportResearchPropagation(),
			},
			{
				Code:         contract.TrendStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantTrendApplicabilityRuleRef, RuleVersion: quantTrendApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantTrendRetryPolicyRef),
				Propagation: reportResearchPropagation(),
			},
			{
				Code:         contract.RiskStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantRiskRetryPolicyRef),
				Propagation: reportResearchPropagation(),
			},
		},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, nil, fmt.Errorf("validate report.research workflow template: %w", err)
	}
	return value, combined, nil
}

// buildReportResearchOutputRegistry combines the prepared News Evidence entry with four Quant entries.
func buildReportResearchOutputRegistry(
	newsPrepare *stageoutput.Registry,
	quantRegistries [4]*stageoutput.Registry,
	contract quantResearchTemplateContract,
) (*stageoutput.Registry, error) {
	prepareEntry, ok := newsPrepare.Entry(
		newsstagecontract.PrepareEvidenceStageCode,
		newsstagecontract.PrepareEvidenceOutputType,
		newsstagecontract.PrepareEvidenceSchemaVersion,
	)
	if !ok {
		return nil, errors.New("report.research News Prepare Evidence Output Registry entry is missing")
	}
	if len(contract.StageDescriptors) != 4 {
		return nil, fmt.Errorf("report.research needs four Quant descriptors, got %d", len(contract.StageDescriptors))
	}
	entries := make([]stageport.OutputEntry, 0, 5)
	entries = append(entries, stageport.OutputEntry{
		StageCode: prepareEntry.StageCode, OutputType: prepareEntry.OutputType,
		SchemaVersion: prepareEntry.SchemaVersion, PayloadSchemaRef: prepareEntry.PayloadSchemaRef,
		QualitySummarySchemaRef: prepareEntry.QualitySummarySchemaRef,
		PayloadValidator:        func(raw json.RawMessage) error { return prepareEntry.PayloadValidator.ValidateJSON(raw) },
		QualitySummaryValidator: func(raw json.RawMessage) error { return prepareEntry.QualitySummaryValidator.ValidateJSON(raw) },
	})
	for _, descriptor := range contract.StageDescriptors {
		if len(descriptor.Entries) != 1 {
			return nil, errors.New("report.research Quant descriptor must carry exactly one entry")
		}
		entries = append(entries, descriptor.Entries[0])
	}
	registry, err := application.BuildStageOutputRegistry(stageport.OutputRegistryDescriptor{
		Version: reportResearchCombinedOutputRegistryVersion,
		Entries: entries,
	})
	if err != nil {
		return nil, fmt.Errorf("build report.research combined Output Registry: %w", err)
	}
	return registry, nil
}
