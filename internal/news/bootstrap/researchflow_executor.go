package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const (
	NewsSearchStageOutputRegistryVersion = "1.0.0"
	NewsFeedStageOutputRegistryVersion   = "1.2.0"
	NewsSearchStageCode = newsstage.SearchCandidatesStageCode
	NewsFeedStageCode = newsstage.CollectFeedsStageCode
)

// SearchCandidatesAdapterFactory is supplied by the News module Bootstrap.
// This adapter applies the Run's resource snapshot and maps News outcomes to the Researchflow StageExecutor Port.
type SearchCandidatesAdapterFactory func(newsapp.ProviderSet) (*newsstage.SearchCandidatesAdapter, error)

type newsSearchStageExecutor struct {
	providers newsapp.ProviderSet
	factory   SearchCandidatesAdapterFactory
}

func NewNewsSearchStageExecutor(
	providers newsapp.ProviderSet,
	factory SearchCandidatesAdapterFactory,
) (application.StageExecutor, error) {
	if providers == nil || factory == nil {
		return nil, errors.New("Researchflow News Search executor dependencies are incomplete")
	}
	return newsSearchStageExecutor{providers: providers, factory: factory}, nil
}

type unavailableNewsProvider struct {
	code string
}

func (p unavailableNewsProvider) Code() string { return p.code }
func (p unavailableNewsProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate, error) {
	return nil, &newsapp.ProviderError{Code: newsapp.ProviderErrorNotConfigured, Skipped: true}
}

type restrictedNewsProviderSet struct {
	providers []newsapp.Provider
}

func (s restrictedNewsProviderSet) All() []newsapp.Provider {
	return append([]newsapp.Provider(nil), s.providers...)
}

func resolveNewsExecutionProviders(inventory newsapp.ProviderSet, snapshot resourcepolicy.Snapshot) (newsapp.ProviderSet, error) {
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		return nil, err
	}
	if snapshot.PolicyRef != resourcepolicy.NewsSearchConfiguredProvidersRef {
		return nil, fmt.Errorf("News ResourcePolicy snapshot has unexpected policy ref %q", snapshot.PolicyRef)
	}
	if err := registry.ValidateSnapshot(snapshot); err != nil {
		return nil, fmt.Errorf("News ResourcePolicy snapshot is invalid: %w", err)
	}
	available := make(map[string]newsapp.Provider)
	if inventory != nil {
		for _, provider := range inventory.All() {
			if provider == nil || provider.Code() == "" {
				return nil, errors.New("News Provider inventory contains an invalid Provider")
			}
			if _, exists := available[provider.Code()]; exists {
				return nil, fmt.Errorf("News Provider inventory contains duplicate Provider Code %q", provider.Code())
			}
			available[provider.Code()] = provider
		}
	}
	allowed := make([]newsapp.Provider, 0, len(snapshot.AllowedProviderCodes))
	for _, code := range snapshot.AllowedProviderCodes {
		provider, exists := available[code]
		if !exists {
			// Historical Run authorization is not narrowed by current configuration.
			// A removed Provider produces an explicit skipped Outcome, never substitution.
			provider = unavailableNewsProvider{code: code}
		}
		allowed = append(allowed, provider)
	}
	return restrictedNewsProviderSet{providers: allowed}, nil
}

func (e newsSearchStageExecutor) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	if request.Stage.Code != newsstage.SearchCandidatesStageCode {
		return application.StageExecutionResult{}, fmt.Errorf("News Stage Executor does not support stage code %q", request.Stage.Code)
	}
	restricted, err := resolveNewsExecutionProviders(e.providers, request.ResourcePolicy)
	if err != nil {
		return failedNewsStage("news_resource_policy_invalid"), nil
	}
	adapter, err := e.factory(restricted)
	if err != nil || adapter == nil {
		return failedNewsStage("news_stage_adapter_unavailable"), nil
	}
	output, err := adapter.ExecuteParameters(ctx, request.Parameters)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return application.StageExecutionResult{}, ctxErr
	}
	if err != nil {
		return failedNewsStage("news_search_invalid_parameters"), nil
	}

	var payload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(output.Payload, &payload); err != nil {
		return failedNewsStage("news_search_output_invalid"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary,
		DiagnosticRefs: []string{},
	}
	switch payload.Status {
	case "success", "empty":
		return application.StageExecutionResult{
			AttemptStatus: researchflowdomain.AttemptSucceeded,
			StageStatus: researchflowdomain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		return application.StageExecutionResult{
			AttemptStatus: researchflowdomain.AttemptDegraded,
			StageStatus: researchflowdomain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes: []string{"news_provider_partial_failure"},
		}, nil
	case "failed":
		if hasRetryableNewsProviderOutcome(payload.Outcomes) {
			return application.StageExecutionResult{
				AttemptStatus: researchflowdomain.AttemptFailed,
				StageStatus: researchflowdomain.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes: []string{"news_provider_retryable_failure"},
			}, nil
		}
		return failedNewsStageWithProviderResult(newsFailureReasonCode(payload.FailureCode), providerResult), nil
	case "skipped":
		return failedNewsStageWithProviderResult(newsSkippedReasonCode(payload.FailureCode), providerResult), nil
	default:
		return failedNewsStage("news_search_status_invalid"), nil
	}
}

func failedNewsStageWithProviderResult(reasonCode string, providerResult *stageoutput.ProviderResult) application.StageExecutionResult {
	result := failedNewsStage(reasonCode)
	result.ProviderResult = providerResult
	return result
}

func failedNewsStage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: researchflowdomain.AttemptFailed,
		StageStatus: researchflowdomain.StageFailed,
		ReasonCodes: []string{reasonCode},
	}
}

func hasRetryableNewsProviderOutcome(outcomes []newsstage.ProviderOutcome) bool {
	for _, outcome := range outcomes {
		if outcome.Retryable {
			return true
		}
	}
	return false
}

func newsFailureReasonCode(failureCode string) string {
	switch failureCode {
	case "invalid_request":
		return "news_search_invalid_request"
	case "provider_registry_invalid":
		return "news_provider_registry_invalid"
	case "all_provider_requests_failed":
		return "news_all_provider_requests_failed"
	default:
		return "news_search_failed"
	}
}

func newsSkippedReasonCode(failureCode string) string {
	switch failureCode {
	case "no_provider_configured", "provider_set_not_configured":
		return "news_provider_not_configured"
	case "all_providers_skipped":
		return "news_all_providers_skipped"
	default:
		return "news_search_skipped"
	}
}

type newsFeedStageExecutor struct {
	adapter        *newsstage.FeedCollectionAdapter
	policyRegistry *resourcepolicy.Registry
}

func NewNewsFeedStageExecutor(adapter *newsstage.FeedCollectionAdapter) (application.StageExecutor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow News Feed executor requires the News Feed Stage adapter")
	}
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		return nil, err
	}
	return newsFeedStageExecutor{adapter: adapter, policyRegistry: registry}, nil
}

func (e newsFeedStageExecutor) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	if request.Stage.Code != newsstage.CollectFeedsStageCode {
		return application.StageExecutionResult{}, fmt.Errorf("News Feed Stage Executor does not support stage code %q", request.Stage.Code)
	}
	if e.adapter == nil || e.policyRegistry == nil ||
		request.ResourcePolicy.PolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		len(request.ResourcePolicy.AllowedProviderCodes) != 0 ||
		len(request.ResourcePolicy.AllowedSourceEndpointRefs) == 0 ||
		e.policyRegistry.ValidateSnapshot(request.ResourcePolicy) != nil {
		return failedNewsFeedStage("news_feed_resource_policy_invalid"), nil
	}
	output, err := e.adapter.Execute(ctx, request.Run.Ref, request.Stage.Code, request.ResourcePolicy.AllowedSourceEndpointRefs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return application.StageExecutionResult{}, ctxErr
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
		return application.StageExecutionResult{
			AttemptStatus: researchflowdomain.AttemptSucceeded,
			StageStatus: researchflowdomain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		if output.Retryable {
			return application.StageExecutionResult{
				AttemptStatus: researchflowdomain.AttemptFailed,
				StageStatus: researchflowdomain.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes: []string{"news_feed_retryable_source_failure"},
			}, nil
		}
		return application.StageExecutionResult{
			AttemptStatus: researchflowdomain.AttemptDegraded,
			StageStatus: researchflowdomain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes: output.ReasonCodes,
		}, nil
	case "failed_retryable":
		return application.StageExecutionResult{
			AttemptStatus: researchflowdomain.AttemptFailed,
			StageStatus: researchflowdomain.StageRetryWait,
			ProviderResult: providerResult,
			ReasonCodes: []string{"news_feed_retryable_source_failure"},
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

func failedNewsFeedStage(reasonCode string) application.StageExecutionResult {
	return application.StageExecutionResult{
		AttemptStatus: researchflowdomain.AttemptFailed,
		StageStatus: researchflowdomain.StageFailed,
		ReasonCodes: []string{reasonCode},
	}
}

func failedNewsFeedStageWithOutput(reasonCode string, output *stageoutput.ProviderResult) application.StageExecutionResult {
	result := failedNewsFeedStage(reasonCode)
	result.ProviderResult = output
	return result
}

// NewNewsStageOutputRegistry builds the Researchflow-owned registry for News Stage outputs.
func NewNewsStageOutputRegistry(version string, includeFeed bool) (*stageoutput.Registry, error) {
	entries := []stageoutput.Entry{{
		StageCode: newsstage.SearchCandidatesStageCode, OutputType: newsstage.SearchCandidatesOutputType,
		SchemaVersion: newsstage.SearchCandidatesSchemaVersion,
		PayloadSchemaRef: newsstage.SearchCandidatesPayloadSchemaRef,
		QualitySummarySchemaRef: newsstage.SearchCandidatesQualitySummarySchemaRef,
		PayloadValidator: stageoutput.ValidatorFunc(newsstage.ValidatePayloadJSON),
		QualitySummaryValidator: stageoutput.ValidatorFunc(newsstage.ValidateQualitySummaryJSON),
	}}
	if includeFeed {
		entries = append(entries, stageoutput.Entry{
			StageCode: newsstage.CollectFeedsStageCode, OutputType: newsstage.CollectFeedsOutputType,
			SchemaVersion: newsstage.CollectFeedsSchemaVersion,
			PayloadSchemaRef: newsstage.CollectFeedsPayloadSchemaRef,
			QualitySummarySchemaRef: newsstage.CollectFeedsQualitySummarySchemaRef,
			PayloadValidator: stageoutput.ValidatorFunc(newsstage.ValidateFeedCollectionPayload),
			QualitySummaryValidator: stageoutput.ValidatorFunc(newsstage.ValidateFeedCollectionQualitySummary),
		})
	}
	return stageoutput.NewRegistry(version, entries)
}
