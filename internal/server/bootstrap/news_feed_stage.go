package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const newsFeedStageOutputRegistryVersion = "1.2.0"

type newsFeedStageComposition struct {
	executor         researchflowapplication.StageExecutor
	resourceRefs     []string
	sourcePolicies   []newsconfig.FeedSource
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration
	registry         *stageoutput.Registry
}

func newNewsFeedStageComposition(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository newsmodulebootstrap.Repository,
) (*newsFeedStageComposition, error) {
	feed, err := newsmodulebootstrap.NewFeedStage(ctx, cfg, client, repository, newsFeedIngestID)
	if err != nil {
		return nil, err
	}
	if feed == nil {
		return nil, nil
	}
	return &newsFeedStageComposition{
		executor:         newsFeedStageExecutor{adapter: feed.Adapter},
		resourceRefs:     feed.ResourceRefs,
		sourcePolicies:   feed.SourcePolicies,
		providerPolicies: feed.ProviderPolicies,
	}, nil
}
func newsFeedIngestID() string {
	value, err := (researchflowIDGenerator{}).NewRef(context.Background(), "news")
	if err != nil {
		return ""
	}
	return value
}

type newsFeedStageExecutor struct {
	adapter *newsstage.FeedCollectionAdapter
}

func (e newsFeedStageExecutor) ExecuteStage(
	ctx context.Context,
	request researchflowapplication.StageExecutionRequest,
) (researchflowapplication.StageExecutionResult, error) {
	if request.Stage.Code != newsstage.CollectFeedsStageCode {
		return researchflowapplication.StageExecutionResult{}, fmt.Errorf("News Feed Stage Executor does not support stage code %q", request.Stage.Code)
	}
	policyRegistry, policyErr := resourcepolicy.NewRegistry()
	if policyErr != nil || e.adapter == nil ||
		request.ResourcePolicy.PolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		len(request.ResourcePolicy.AllowedProviderCodes) != 0 ||
		len(request.ResourcePolicy.AllowedSourceEndpointRefs) == 0 ||
		policyRegistry.ValidateSnapshot(request.ResourcePolicy) != nil {
		return failedNewsFeedStage("news_feed_resource_policy_invalid"), nil
	}
	output, err := e.adapter.Execute(ctx, request.Run.Ref, request.Stage.Code, request.ResourcePolicy.AllowedSourceEndpointRefs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return researchflowapplication.StageExecutionResult{}, ctxErr
		}
		return failedNewsFeedStage("news_feed_adapter_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary,
		DiagnosticRefs: []string{},
	}
	var payload newsstage.FeedCollectionOutput
	if err := json.Unmarshal(output.Payload, &payload); err != nil {
		return failedNewsFeedStage("news_feed_output_invalid"), nil
	}
	switch payload.Status {
	case "success", "empty":
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptSucceeded,
			StageStatus:    researchflowdomain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		if output.Retryable {
			return researchflowapplication.StageExecutionResult{
				AttemptStatus:  researchflowdomain.AttemptFailed,
				StageStatus:    researchflowdomain.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes:    []string{"news_feed_retryable_source_failure"},
			}, nil
		}
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptDegraded,
			StageStatus:    researchflowdomain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    output.ReasonCodes,
		}, nil
	case "failed_retryable":
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptFailed,
			StageStatus:    researchflowdomain.StageRetryWait,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"news_feed_retryable_source_failure"},
		}, nil
	case "failed":
		reason := payload.FailureCode
		if reason == "" {
			reason = "news_feed_collection_failed"
		}
		return failedNewsFeedStageWithOutput(reason, providerResult), nil
	default:
		return failedNewsFeedStage("news_feed_status_invalid"), nil
	}
}

func failedNewsFeedStage(reasonCode string) researchflowapplication.StageExecutionResult {
	return researchflowapplication.StageExecutionResult{
		AttemptStatus: researchflowdomain.AttemptFailed,
		StageStatus:   researchflowdomain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

func failedNewsFeedStageWithOutput(reasonCode string, output *stageoutput.ProviderResult) researchflowapplication.StageExecutionResult {
	result := failedNewsFeedStage(reasonCode)
	result.ProviderResult = output
	return result
}
