package bootstrap

import (
	"errors"
	"fmt"

	newsprovider "example.com/stock-analysis-flow/internal/news/adapters/provider"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

// NewSearchProviderSet creates the configured News search provider inventory.
// Provider-specific configuration and endpoint binding remain inside News;
// the shared Platform client lifecycle remains owned by the Root Server.
func NewSearchProviderSet(cfg newsconfig.Config, client *platformhttpclient.Client) (newsapp.ProviderSet, error) {
	configured := cfg.Bocha().Configured() || cfg.Tavily().Configured() ||
		cfg.Brave().Configured() || cfg.SearXNG().Configured()
	if !configured {
		return newsapp.StaticProviderSet{}, nil
	}
	if client == nil {
		return nil, errors.New("News Search providers are configured but the shared Platform HTTP Client is unavailable")
	}
	providers, err := newsprovider.NewPlatformProviderSet(cfg, client)
	if err != nil {
		return nil, fmt.Errorf("create News Platform ProviderSet: %w", err)
	}
	return providers, nil
}

// NewSearchCandidatesAdapter composes the News Application use case and its
// versioned Stage adapter for the provider set authorized by the caller.
func NewSearchCandidatesAdapter(providers newsapp.ProviderSet) (*newsstage.SearchCandidatesAdapter, error) {
	if providers == nil {
		return nil, errors.New("News ProviderSet is unavailable")
	}
	return newsstage.NewSearchCandidatesAdapter(newsapp.NewSearchCandidates(providers))
}
