package bootstrap

import (
	"testing"

	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

func TestNewSearchProviderSetAllowsUnconfiguredSearchWithoutHTTPClient(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	providers, err := NewSearchProviderSet(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if providers == nil || len(providers.All()) != 0 {
		t.Fatalf("unconfigured provider inventory = %#v, want empty inventory", providers)
	}
}

func TestNewSearchCandidatesAdapterRejectsMissingProviderSet(t *testing.T) {
	if _, err := NewSearchCandidatesAdapter(nil); err == nil {
		t.Fatal("nil ProviderSet must be rejected")
	}
}
