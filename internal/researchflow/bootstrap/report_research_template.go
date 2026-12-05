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
	reportResearchWorkflowTemplateVersion       = "1.0.0"
	reportResearchCombinedOutputRegistryVersion = "2.0.0"
	reportResearchNewsFeedRetryPolicyRef        = "report.research.news_feed.retry@1.0.0"
	// News collection is minutes-scale. Its attempt timeout is deliberately much
	// larger than the Quant stages so a slow source cannot starve the Run.
	reportResearchNewsFeedAttemptTimeoutMS = 900000
)

// buildReportResearchWorkflowTemplate builds the only report-bearing workflow:
// News Feed collection plus the four Quant stages, all independent (parallel).
func buildReportResearchWorkflowTemplate(
	newsFeed *stageoutput.Registry,
	quantRegistries [4]*stageoutput.Registry,
	policies *resourcepolicy.Registry,
	contract quantResearchTemplateContract,
) (template.WorkflowTemplate, *stageoutput.Registry, error) {
	if newsFeed == nil || policies == nil {
		return template.WorkflowTemplate{}, nil, errors.New("report.research template prerequisites are incomplete")
	}
	for _, registry := range quantRegistries {
		if registry == nil {
			return template.WorkflowTemplate{}, nil, errors.New("report.research Quant Output Registry is missing")
		}
	}
	combined, err := buildReportResearchOutputRegistry(newsFeed, quantRegistries, contract)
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
		ResourcePolicyRef:     resourcepolicy.ReportResearchCompositeRef,
		Stages: []template.StageDefinition{
			{
				Code:         newsstagecontract.CollectFeedsStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: newsFeedApplicabilityRuleRef, RuleVersion: newsFeedApplicabilityVersion,
				},
				Retry: template.RetryPolicy{
					Ref:                  reportResearchNewsFeedRetryPolicyRef,
					MaxAttempts:          3,
					RetryableReasonCodes: []string{"news_feed_retryable_source_failure"},
					Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1000, MaxDelayMS: 30000},
					AttemptTimeoutMS:     reportResearchNewsFeedAttemptTimeoutMS,
				},
				Propagation: template.PropagationPolicy{
					OnDegraded: domain.PropagatePartial,
					OnSkipped:  domain.PropagateFail,
					OnFailed:   domain.PropagateFail,
					OnTimedOut: domain.PropagateFail,
					OnBlocked:  domain.PropagateFail,
				},
			},
			{
				Code:         contract.SMAStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantSMA20ApplicabilityRuleRef, RuleVersion: quantSMA20ApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantSMA20RetryPolicyRef, 120000),
				Propagation: quantResearchPropagation(),
			},
			{
				Code:         contract.FactorStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantFactorApplicabilityRuleRef, RuleVersion: quantFactorApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantFactorRetryPolicyRef, 120000),
				Propagation: quantResearchPropagation(),
			},
			{
				Code:         contract.TrendStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantTrendApplicabilityRuleRef, RuleVersion: quantTrendApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantTrendRetryPolicyRef, 120000),
				Propagation: quantResearchPropagation(),
			},
			{
				Code:         contract.RiskStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantRiskRetryPolicyRef, 60000),
				Propagation: quantResearchPropagation(),
			},
		},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, nil, fmt.Errorf("validate report.research workflow template: %w", err)
	}
	return value, combined, nil
}

// buildReportResearchOutputRegistry combines the News Feed entry with the four
// Quant entries. Every entry comes from its owning Registry; none is retyped.
func buildReportResearchOutputRegistry(
	newsFeed *stageoutput.Registry,
	quantRegistries [4]*stageoutput.Registry,
	contract quantResearchTemplateContract,
) (*stageoutput.Registry, error) {
	feedEntry, ok := newsFeed.Entry(
		newsstagecontract.CollectFeedsStageCode,
		newsstagecontract.CollectFeedsOutputType,
		newsstagecontract.CollectFeedsSchemaVersion,
	)
	if !ok {
		return nil, errors.New("report.research News Feed Output Registry entry is missing")
	}
	if len(contract.StageDescriptors) != 4 {
		return nil, fmt.Errorf("report.research needs four Quant descriptors, got %d", len(contract.StageDescriptors))
	}
	entries := make([]stageport.OutputEntry, 0, 5)
	entries = append(entries, stageport.OutputEntry{
		StageCode:               feedEntry.StageCode,
		OutputType:              feedEntry.OutputType,
		SchemaVersion:           feedEntry.SchemaVersion,
		PayloadSchemaRef:        feedEntry.PayloadSchemaRef,
		QualitySummarySchemaRef: feedEntry.QualitySummarySchemaRef,
		PayloadValidator:        func(raw json.RawMessage) error { return feedEntry.PayloadValidator.ValidateJSON(raw) },
		QualitySummaryValidator: func(raw json.RawMessage) error { return feedEntry.QualitySummaryValidator.ValidateJSON(raw) },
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
