package bootstrap

import (
	"context"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

const newsSearchStageOutputRegistryVersion = newsmodulebootstrap.NewsSearchStageOutputRegistryVersion

type newsSearchStageComposition struct {
	providers newsapp.ProviderSet
	executor  newsSearchStageExecutor
	registry  *researchflowbootstrap.Registry
}

func newNewsSearchStageComposition(cfg newscontract.Config, client *platformhttpclient.Client) (*newsSearchStageComposition, error) {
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
	portExecutor, err := newsmodulebootstrap.NewNewsSearchStageExecutor(providers, newsmodulebootstrap.NewSearchCandidatesAdapter)
	if err != nil {
		return newsSearchStageExecutor{}, err
	}
	return newsSearchStageExecutor{providers: providers, next: researchflowbootstrap.AdaptStagePortExecutor(portExecutor)}, nil
}

// This Root wrapper retains the Provider inventory for composition diagnostics/tests.
// The News-owned Bootstrap adapter implements the Researchflow StageExecutor Port.
type newsSearchStageExecutor struct {
	providers newsapp.ProviderSet
	next      researchflowbootstrap.StageExecutor
}

func (e newsSearchStageExecutor) ExecuteStage(ctx context.Context, request researchflowbootstrap.StageExecutionRequest) (researchflowbootstrap.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowbootstrap.StageExecutionResult{}, fmt.Errorf("Researchflow News Search executor is unavailable")
	}
	return e.next.ExecuteStage(ctx, request)
}

func (c *newsSearchStageComposition) providerCodes() ([]string, error) {
	if c == nil {
		return nil, fmt.Errorf("News Search composition is not configured")
	}
	return newsmodulebootstrap.SearchProviderCodes(c.providers)
}

func newNewsStageOutputRegistry(version string, includeFeed bool) (*researchflowbootstrap.Registry, error) {
	descriptor := newsmodulebootstrap.NewsStageOutputDescriptor(version, includeFeed)
	return researchflowbootstrap.BuildStageOutputRegistry(descriptor)
}
