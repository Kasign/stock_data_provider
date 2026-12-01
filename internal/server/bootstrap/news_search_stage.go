package bootstrap

import (
	"context"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowexecution "example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const newsSearchStageOutputRegistryVersion = researchflowexecution.NewsSearchStageOutputRegistryVersion

type newsSearchStageComposition struct {
	providers newsapp.ProviderSet
	executor  newsSearchStageExecutor
	registry  *stageoutput.Registry
}

func newNewsSearchStageComposition(cfg newsconfig.Config, client *platformhttpclient.Client) (*newsSearchStageComposition, error) {
	providers, err := newsmodulebootstrap.NewSearchProviderSet(cfg, client)
	if err != nil {
		return nil, err
	}
	return newNewsSearchStageCompositionWithProviders(providers)
}

func newNewsSearchStageCompositionWithProviders(providers newsapp.ProviderSet) (*newsSearchStageComposition, error) {
	if providers == nil {
		return nil, fmt.Errorf("News ProviderSet 不可用")
	}
	executor, err := newNewsSearchStageExecutor(providers)
	if err != nil {
		return nil, fmt.Errorf("创建 Researchflow News Search Executor 失败: %w", err)
	}
	registry, err := newNewsStageOutputRegistry(newsSearchStageOutputRegistryVersion, false)
	if err != nil {
		return nil, fmt.Errorf("创建 News Stage Output Registry 失败: %w", err)
	}
	return &newsSearchStageComposition{providers: providers, executor: executor, registry: registry}, nil
}

func newNewsSearchStageExecutor(providers newsapp.ProviderSet) (newsSearchStageExecutor, error) {
	next, err := researchflowexecution.NewNewsSearchStageExecutor(providers, newsmodulebootstrap.NewSearchCandidatesAdapter)
	if err != nil {
		return newsSearchStageExecutor{}, err
	}
	return newsSearchStageExecutor{providers: providers, next: next}, nil
}

// This Root wrapper only retains the Provider inventory for composition diagnostics/tests.
// Stage Code, ResourcePolicy and execution-result mapping are owned by Researchflow.
type newsSearchStageExecutor struct {
	providers newsapp.ProviderSet
	next      researchflowapplication.StageExecutor
}

func (e newsSearchStageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowapplication.StageExecutionResult{}, fmt.Errorf("Researchflow News Search executor is unavailable")
	}
	return e.next.ExecuteStage(ctx, request)
}

func (c *newsSearchStageComposition) providerCodes() ([]string, error) {
	if c == nil {
		return nil, fmt.Errorf("News Search composition is not configured")
	}
	return newsmodulebootstrap.SearchProviderCodes(c.providers)
}

func newNewsStageOutputRegistry(version string, includeFeed bool) (*stageoutput.Registry, error) {
	return researchflowexecution.NewNewsStageOutputRegistry(version, includeFeed)
}
