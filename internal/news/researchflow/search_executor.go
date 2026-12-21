package researchflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// newsSearchStageExecutor 负责把 News 搜索能力接入 Researchflow。
// 它先按 Run 创建时冻结的资源策略筛选 Provider，再把 News 的执行结果转换成 Stage 状态。
// 这里不负责判断新闻是否真实，也不把搜索候选直接升级为 Research Evidence。
type newsSearchStageExecutor struct {
	providers newsapp.ProviderSet
}

func NewSearchStageExecutor(providers newsapp.ProviderSet) (stageport.Executor, error) {
	if providers == nil {
		return nil, errors.New("Researchflow News Search executor dependencies are incomplete")
	}
	return newsSearchStageExecutor{providers: providers}, nil
}

// unavailableNewsProvider 用于处理历史 Run 已授权、但当前进程已不再配置的 Provider。
// 保留原 Provider Code 并返回 skipped，可以让历史执行结果明确显示来源不可用；
// 不能拿当前其他 Provider 顶替，否则同一个 Run 的来源范围就会悄悄发生变化。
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

// resolveNewsExecutionProviders 将冻结的 Provider 白名单映射为本次实际可执行的 Provider 集合。
// 当前配置只负责提供实现；允许哪些 Provider，必须以 Run 保存的 ResourcePolicy Snapshot 为准。
func resolveNewsExecutionProviders(inventory newsapp.ProviderSet, snapshot stageport.ResourcePolicySnapshot) (newsapp.ProviderSet, error) {
	if snapshot.PolicyRef != stageport.NewsSearchConfiguredProvidersRef {
		return nil, fmt.Errorf("News ResourcePolicy snapshot has unexpected policy ref %q", snapshot.PolicyRef)
	}
	if err := stageport.ValidateSnapshot(snapshot); err != nil {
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
	// 按快照中的白名单顺序组装，避免当前配置变化影响历史 Run 的来源身份。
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
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if request.StageCode != newsstage.SearchCandidatesStageCode {
		return stageport.StageExecutionResult{}, fmt.Errorf("News Stage Executor does not support stage code %q", request.StageCode)
	}
	restricted, err := resolveNewsExecutionProviders(e.providers, request.ResourcePolicy)
	if err != nil {
		return failedNewsStage("news_resource_policy_invalid"), nil
	}
	adapter, err := newsstage.NewSearchCandidatesAdapter(newsapp.NewSearchCandidates(restricted))
	if err != nil || adapter == nil {
		return failedNewsStage("news_stage_adapter_unavailable"), nil
	}
	output, err := adapter.ExecuteParameters(ctx, request.Parameters)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return stageport.StageExecutionResult{}, ctxErr
	}
	if err != nil {
		return failedNewsStage("news_search_invalid_parameters"), nil
	}

	var payload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(output.Payload, &payload); err != nil {
		return failedNewsStage("news_search_output_invalid"), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary,
		DiagnosticRefs: []string{},
	}
	// News 搜索状态在这里映射为 Researchflow 的生命周期状态：
	// empty 表示查询成功但没有候选；partial 表示部分 Provider 成功；
	// 可重试的全失败进入 RetryWait，避免把暂时性上游故障当成永久失败。
	// 如果部分 Provider 已经成功，Search 会保留候选并标记 degraded；
	// 如果所有 Provider 都失败，则根据失败原因决定进入 RetryWait 还是 StageFailed。
	switch payload.Status {
	case "success", "empty":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptSucceeded,
			StageStatus:    stageport.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptDegraded,
			StageStatus:    stageport.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"news_provider_partial_failure"},
		}, nil
	case "failed":
		if hasRetryableNewsProviderOutcome(payload.Outcomes) {
			return stageport.StageExecutionResult{
				AttemptStatus:  stageport.AttemptFailed,
				StageStatus:    stageport.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes:    []string{"news_provider_retryable_failure"},
			}, nil
		}
		return failedNewsStageWithProviderResult(newsFailureReasonCode(payload.FailureCode), providerResult), nil
	case "skipped":
		return failedNewsStageWithProviderResult(newsSkippedReasonCode(payload.FailureCode), providerResult), nil
	default:
		return failedNewsStage("news_search_status_invalid"), nil
	}
}

func failedNewsStageWithProviderResult(reasonCode string, providerResult *stageport.ProviderResult) stageport.StageExecutionResult {
	result := failedNewsStage(reasonCode)
	result.ProviderResult = providerResult
	return result
}

func failedNewsStage(reasonCode string) stageport.StageExecutionResult {
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptFailed,
		StageStatus:   stageport.StageFailed,
		ReasonCodes:   []string{reasonCode},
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
	adapter *newsstage.FeedCollectionAdapter
}

func NewFeedStageExecutor(adapter *newsstage.FeedCollectionAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow News Feed executor requires the News Feed Stage adapter")
	}
	return newsFeedStageExecutor{adapter: adapter}, nil
}

// resolveNewsFeedSourceEndpoints 从 Run 的资源快照中取出允许采集的具体 Endpoint。
// 普通 Feed 策略只允许 Source/Endpoint；报告组合策略还必须同时携带 Quant Provider 白名单。
func resolveNewsFeedSourceEndpoints(snapshot stageport.ResourcePolicySnapshot) ([]string, error) {
	switch snapshot.PolicyRef {
	case stageport.NewsFeedConfiguredSourcesRef:
		if len(snapshot.AllowedProviderCodes) != 0 {
			return nil, stageport.ErrInvalidResourcePolicy
		}
	case stageport.ReportResearchCompositeRef:
		if len(snapshot.AllowedProviderCodes) == 0 {
			return nil, stageport.ErrInvalidResourcePolicy
		}
	default:
		return nil, fmt.Errorf("unexpected News Feed ResourcePolicy ref %q", snapshot.PolicyRef)
	}
	if err := stageport.ValidateSnapshot(snapshot); err != nil {
		return nil, fmt.Errorf("News Feed ResourcePolicy snapshot is invalid: %w", err)
	}
	if len(snapshot.AllowedSourceEndpointRefs) == 0 {
		return nil, stageport.ErrInvalidResourcePolicy
	}
	return append([]string(nil), snapshot.AllowedSourceEndpointRefs...), nil
}

func (e newsFeedStageExecutor) ExecuteStage(
	ctx context.Context,
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if request.StageCode != newsstage.CollectFeedsStageCode {
		return stageport.StageExecutionResult{}, fmt.Errorf("News Feed Stage Executor does not support stage code %q", request.StageCode)
	}
	sourceEndpointRefs, policyErr := resolveNewsFeedSourceEndpoints(request.ResourcePolicy)
	if e.adapter == nil || policyErr != nil {
		return failedNewsFeedStage("news_feed_resource_policy_invalid"), nil
	}
	output, err := e.adapter.Execute(ctx, request.RunRef, request.StageCode, sourceEndpointRefs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stageport.StageExecutionResult{}, ctxErr
		}
		return failedNewsFeedStage("news_feed_adapter_failed"), nil
	}
	providerResult := &stageport.ProviderResult{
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
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptSucceeded,
			StageStatus:    stageport.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		if output.Retryable {
			return stageport.StageExecutionResult{
				AttemptStatus:  stageport.AttemptFailed,
				StageStatus:    stageport.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes:    []string{"news_feed_retryable_source_failure"},
			}, nil
		}
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptDegraded,
			StageStatus:    stageport.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    output.ReasonCodes,
		}, nil
	case "failed_retryable":
		return stageport.StageExecutionResult{
			AttemptStatus:  stageport.AttemptFailed,
			StageStatus:    stageport.StageRetryWait,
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

func failedNewsFeedStage(reasonCode string) stageport.StageExecutionResult {
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptFailed,
		StageStatus:   stageport.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

func failedNewsFeedStageWithOutput(reasonCode string, output *stageport.ProviderResult) stageport.StageExecutionResult {
	result := failedNewsFeedStage(reasonCode)
	result.ProviderResult = output
	return result
}
