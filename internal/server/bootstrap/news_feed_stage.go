package bootstrap

import (
	"context"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"fmt"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

const newsFeedStageOutputRegistryVersion = newsmodulebootstrap.NewsFeedStageOutputRegistryVersion

type newsFeedStageComposition struct {
	adapter          *newstagecontract.FeedCollectionAdapter
	executor         newsFeedStageExecutor
	resourceRefs     []string
	sourcePolicies   []newscontract.FeedSource
	providerPolicies []newscontract.ProviderOutputPolicyRegistration
	registry         *researchflowbootstrap.Registry
}

func newNewsFeedStageComposition(
	ctx context.Context,
	cfg newscontract.Config,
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
		resourceRefs:   feed.ResourceRefs,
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

func newNewsFeedStageExecutor(adapter *newstagecontract.FeedCollectionAdapter) (newsFeedStageExecutor, error) {
	portExecutor, err := newsmodulebootstrap.NewNewsFeedStageExecutor(adapter)
	if err != nil {
		return newsFeedStageExecutor{}, err
	}
	return newsFeedStageExecutor{adapter: adapter, next: researchflowbootstrap.AdaptStagePortExecutor(portExecutor)}, nil
}

// This Root wrapper retains the module adapter for composition diagnostics/tests.
// The News-owned Bootstrap adapter implements the Researchflow StageExecutor Port.
type newsFeedStageExecutor struct {
	adapter *newstagecontract.FeedCollectionAdapter
	next    researchflowbootstrap.StageExecutor
}

func (e newsFeedStageExecutor) ExecuteStage(ctx context.Context, request researchflowbootstrap.StageExecutionRequest) (researchflowbootstrap.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowbootstrap.StageExecutionResult{}, fmt.Errorf("Researchflow News Feed executor is unavailable")
	}
	return e.next.ExecuteStage(ctx, request)
}
