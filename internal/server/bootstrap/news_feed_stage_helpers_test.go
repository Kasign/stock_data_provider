package bootstrap

import (
	"context"
	"fmt"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

const newsFeedStageOutputRegistryVersion = newsmodulebootstrap.NewsFeedStageOutputRegistryVersion

type newsFeedStageComposition struct {
	adapter          *newstagecontract.FeedCollectionAdapter
	executor         newsFeedStageExecutor
	resourceRefs     []string
	sourcePolicies   []newscontract.FeedSource
	providerPolicies []newscontract.ProviderOutputPolicyRegistration
	registry         *researchflowbootstrap.StageOutputRegistry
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

func newNewsFeedStageExecutor(adapter *newstagecontract.FeedCollectionAdapter) (newsFeedStageExecutor, error) {
	portExecutor, err := newsmodulebootstrap.NewNewsFeedStageExecutor(adapter)
	if err != nil {
		return newsFeedStageExecutor{}, err
	}
	return newsFeedStageExecutor{adapter: adapter, next: researchflowbootstrap.AdaptStagePortExecutor(portExecutor)}, nil
}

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
