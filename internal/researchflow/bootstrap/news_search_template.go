package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	newstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// News Search 模板的冻结身份常量由本模块拥有。
const (
	NewsSearchWorkflowTemplateRef             = "news.search_candidates"
	NewsSearchWorkflowTemplateVersion         = "1.0.0"
	NewsSearchWorkflowTemplateWithFeedVersion = "1.2.0"
	NewsSearchRetryPolicyRef                  = "news.search_candidates.retry@1.0.0"
)

// buildNewsSearchWorkflowTemplate 构建并校验 News Search 冻结工作流模板。
// 从 Server 迁入以保持模板规则与 fail-closed preflight 属于 Researchflow 模块所有权。
func buildNewsSearchWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	applicability template.ApplicabilityEvaluator,
	searchRegistryVersion string,
	feedRegistryVersion string,
) (template.WorkflowTemplate, error) {
	if registry == nil || policies == nil || schemas == nil || applicability == nil {
		return template.WorkflowTemplate{}, errors.New("News Search template prerequisites are incomplete")
	}
	if registry.Version() != searchRegistryVersion && registry.Version() != feedRegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("News Search Output Registry version mismatch: %q", registry.Version())
	}
	if NewsSearchParameterSchemaRef == "" || NewsSearchParameterSchemaVersion != "1.0.0" {
		return template.WorkflowTemplate{}, errors.New("News Search parameter Schema identity is invalid")
	}
	if resourcepolicy.NewsSearchConfiguredProvidersRef != "news.search.configured-providers@1.0.0" {
		return template.WorkflowTemplate{}, errors.New("News Search ResourcePolicy identity is invalid")
	}
	if _, err := policies.Resolve(resourcepolicy.NewsSearchConfiguredProvidersRef, nil); !errors.Is(err, resourcepolicy.ErrNoProviders) {
		if err != nil {
			return template.WorkflowTemplate{}, fmt.Errorf("resolve registered News Search ResourcePolicy: %w", err)
		}
		return template.WorkflowTemplate{}, errors.New("News Search ResourcePolicy unexpectedly accepted an empty Provider inventory")
	}

	parameters := json.RawMessage(`{"query":"template publication preflight","limit":10}`)
	schemaSnapshot, err := schemas.Validate(context.Background(), NewsSearchParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate registered News Search parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != NewsSearchParameterSchemaRef || schemaSnapshot.Version != NewsSearchParameterSchemaVersion || len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("News Search parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: NewsSearchApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate registered News Search applicability rule: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("News Search applicability rule did not include the required Stage")
	}
	entry, ok := registry.Entry(newstagecontract.SearchCandidatesStageCode, newstagecontract.SearchCandidatesOutputType, newstagecontract.SearchCandidatesSchemaVersion)
	if !ok || entry.PayloadSchemaRef != newstagecontract.SearchCandidatesPayloadSchemaRef ||
		entry.QualitySummarySchemaRef != newstagecontract.SearchCandidatesQualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("News Search Output Registry entry does not match the frozen Stage output contract")
	}

	propagation := template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept,
		OnSkipped:  domain.PropagateFail,
		OnFailed:   domain.PropagateFail,
		OnTimedOut: domain.PropagateFail,
		OnBlocked:  domain.PropagateFail,
	}
	templateVersion := NewsSearchWorkflowTemplateVersion
	if registry.Version() == feedRegistryVersion {
		templateVersion = NewsSearchWorkflowTemplateWithFeedVersion
	}
	value := template.WorkflowTemplate{
		Ref:                   NewsSearchWorkflowTemplateRef,
		Version:               templateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    NewsSearchParameterSchemaRef,
		OutputRegistryVersion: registry.Version(),
		ResourcePolicyRef:     resourcepolicy.NewsSearchConfiguredProvidersRef,
		Stages: []template.StageDefinition{{
			Code:          newstagecontract.SearchCandidatesStageCode,
			Required:      true,
			Dependencies:  []string{},
			Priority:      0,
			Applicability: template.ApplicabilityRule{RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: NewsSearchApplicabilityVersion},
			Retry: template.RetryPolicy{
				Ref:                  NewsSearchRetryPolicyRef,
				MaxAttempts:          2,
				RetryableReasonCodes: []string{"news_provider_retryable_failure"},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
				AttemptTimeoutMS:     30000,
			},
			Propagation: propagation,
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate frozen News Search workflow template: %w", err)
	}
	return value, nil
}
