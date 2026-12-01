package bootstrap

import (
	"context"
	"fmt"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowexecution "example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const newsFeedStageOutputRegistryVersion = researchflowexecution.NewsFeedStageOutputRegistryVersion

type newsFeedStageComposition struct {
	adapter          *newsstage.FeedCollectionAdapter
	executor         newsFeedStageExecutor
	resourceRefs     []string
	sourcePolicies   []newsconfig.FeedSource
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration
	registry          *stageoutput.Registry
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
	executor, err := newNewsFeedStageExecutor(feed.Adapter)
	if err != nil {
		return nil, fmt.Errorf("创建 Researchflow News Feed Executor 失败: %w", err)
	}
	return &newsFeedStageComposition{
		adapter: feed.Adapter, executor: executor,
		resourceRefs: feed.ResourceRefs,
		sourcePolicies: feed.SourcePolicies, providerPolicies: feed.ProviderPolicies,
	}, nil
}

func newsFeedIngestID() string {
	value, err := (researchflowIDGenerator{}).NewRef(context.Background(), "news")
	if err != nil {
		return ""
	}
	return value
}

func newNewsFeedStageExecutor(adapter *newsstage.FeedCollectionAdapter) (newsFeedStageExecutor, error) {
	next, err := researchflowexecution.NewNewsFeedStageExecutor(adapter)
	if err != nil {
		return newsFeedStageExecutor{}, err
	}
	return newsFeedStageExecutor{adapter: adapter, next: next}, nil
}

// This Root wrapper only retains the module adapter for composition diagnostics/tests.
// Feed Stage execution and ResourcePolicy semantics are owned by Researchflow.
type newsFeedStageExecutor struct {
	adapter *newsstage.FeedCollectionAdapter
	next    researchflowapplication.StageExecutor
}

func (e newsFeedStageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowapplication.StageExecutionResult{}, fmt.Errorf("Researchflow News Feed executor is unavailable")
	}
	return e.next.ExecuteStage(ctx, request)
}
