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

// News Feed 模板的冻结身份常量由本模块拥有。
const (
	NewsFeedWorkflowTemplateRef     = "news.feed_collection"
	NewsFeedWorkflowTemplateVersion = "1.0.0"
	NewsFeedRetryPolicyRef          = "news.feed_collection.retry@1.0.0"
)

// buildNewsFeedWorkflowTemplate 构建并校验 News Feed 冻结工作流模板。
// 从 Server 迁入以保持模板规则与 fail-closed preflight 属于 Researchflow 模块所有权。
func buildNewsFeedWorkflowTemplate(
	registry *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	schemas *parameterschema.Validator,
	applicability template.ApplicabilityEvaluator,
	registryVersion string,
	resourceRefs []string,
) (template.WorkflowTemplate, error) {
	if registry == nil || policies == nil || schemas == nil || applicability == nil || len(resourceRefs) == 0 {
		return template.WorkflowTemplate{}, errors.New("News Feed template prerequisites are incomplete")
	}
	if registry.Version() != registryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("News Feed Output Registry version mismatch: %q", registry.Version())
	}
	if NewsFeedParameterSchemaRef == "" || NewsFeedParameterSchemaVersion != "1.0.0" {
		return template.WorkflowTemplate{}, errors.New("News Feed parameter Schema identity is invalid")
	}
	if resourcepolicy.NewsFeedConfiguredSourcesRef != "news.feed.configured-sources@1.0.0" {
		return template.WorkflowTemplate{}, errors.New("News Feed ResourcePolicy identity is invalid")
	}
	if _, err := policies.ResolveSourceEndpoints(resourcepolicy.NewsFeedConfiguredSourcesRef, resourceRefs); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve registered News Feed ResourcePolicy: %w", err)
	}

	parameters := json.RawMessage(`{}`)
	schemaSnapshot, err := schemas.Validate(context.Background(), NewsFeedParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate registered News Feed parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != NewsFeedParameterSchemaRef || schemaSnapshot.Version != NewsFeedParameterSchemaVersion || len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("News Feed parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsFeedApplicabilityRuleRef, RuleVersion: NewsFeedApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate registered News Feed applicability rule: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("News Feed applicability rule did not include the configured-source Stage")
	}
	entry, ok := registry.Entry(newstagecontract.CollectFeedsStageCode, newstagecontract.CollectFeedsOutputType, newstagecontract.CollectFeedsSchemaVersion)
	if !ok || entry.PayloadSchemaRef != newstagecontract.CollectFeedsPayloadSchemaRef ||
		entry.QualitySummarySchemaRef != newstagecontract.CollectFeedsQualitySummarySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("News Feed Output Registry entry does not match the frozen Stage output contract")
	}

	value := template.WorkflowTemplate{
		Ref:                   NewsFeedWorkflowTemplateRef,
		Version:               NewsFeedWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    NewsFeedParameterSchemaRef,
		OutputRegistryVersion: registry.Version(),
		ResourcePolicyRef:     resourcepolicy.NewsFeedConfiguredSourcesRef,
		Stages: []template.StageDefinition{{
			Code:          newstagecontract.CollectFeedsStageCode,
			Required:      true,
			Dependencies:  []string{},
			Priority:      0,
			Applicability: template.ApplicabilityRule{RuleRef: NewsFeedApplicabilityRuleRef, RuleVersion: NewsFeedApplicabilityVersion},
			Retry: template.RetryPolicy{
				Ref:                  NewsFeedRetryPolicyRef,
				MaxAttempts:          3,
				RetryableReasonCodes: []string{"news_feed_retryable_source_failure"},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1000, MaxDelayMS: 30000},
				AttemptTimeoutMS:     60000,
			},
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagatePartial,
				OnSkipped:  domain.PropagateFail,
				OnFailed:   domain.PropagateFail,
				OnTimedOut: domain.PropagateFail,
				OnBlocked:  domain.PropagateFail,
			},
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate frozen News Feed workflow template: %w", err)
	}
	return value, nil
}
