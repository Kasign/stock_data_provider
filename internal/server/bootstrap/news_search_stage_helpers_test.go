package bootstrap

import (
	"context"
	"fmt"
	"testing"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const newsSearchStageOutputRegistryVersion = newsmodulebootstrap.NewsSearchStageOutputRegistryVersion

type newsSearchStageComposition struct {
	providers newsapp.ProviderSet
	executor  newsSearchStageExecutor
	registry  *researchflowbootstrap.StageOutputRegistry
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

func newNewsStageOutputRegistry(version string, includeFeed bool) (*researchflowbootstrap.StageOutputRegistry, error) {
	descriptor := newsmodulebootstrap.NewsStageOutputDescriptor(version, includeFeed)
	return researchflowbootstrap.BuildStageOutputRegistry(descriptor)
}

func newsSearchProviderCodesFromCapabilities(capabilities *newsmodulebootstrap.ResearchflowCapabilities) ([]string, error) {
	if capabilities == nil {
		return nil, fmt.Errorf("News Researchflow capabilities are not configured")
	}
	declaration := capabilities.Declaration()
	for _, inventory := range declaration.ResourceInventories {
		if inventory.PolicyRef == stageport.NewsSearchConfiguredProvidersRef &&
			inventory.Kind == stageport.ResourceInventoryProviderCodes {
			return append([]string(nil), inventory.Values...), nil
		}
	}
	return nil, fmt.Errorf("News Search Provider inventory is not declared")
}

func testNewsResourcePolicy(t *testing.T, codes []string) resourcepolicy.Snapshot {
	t.Helper()
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := registry.Resolve(resourcepolicy.NewsSearchConfiguredProvidersRef, codes)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}
