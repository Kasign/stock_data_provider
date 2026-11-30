package bootstrap

import (
	"errors"
	"fmt"
	"sort"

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

// SearchProviderCodes returns a validated, deterministic Provider inventory for ResourcePolicy composition.
func SearchProviderCodes(providers newsapp.ProviderSet) ([]string, error) {
	if providers == nil {
		return nil, errors.New("News ProviderSet is unavailable")
	}
	all := providers.All()
	codes := make([]string, 0, len(all))
	seen := make(map[string]struct{}, len(all))
	for _, provider := range all {
		if provider == nil {
			return nil, errors.New("News Provider inventory contains an invalid Provider")
		}
		code := provider.Code()
		if code == "" {
			return nil, errors.New("News Provider inventory contains an empty Provider Code")
		}
		if _, exists := seen[code]; exists {
			return nil, fmt.Errorf("News Provider inventory contains duplicate Provider Code %q", code)
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}
