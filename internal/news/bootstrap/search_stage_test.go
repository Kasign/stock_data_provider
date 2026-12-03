package bootstrap

import (
	"context"
	"testing"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

func TestNewSearchProviderSetAllowsUnconfiguredSearchWithoutHTTPClient(t *testing.T) {
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	providers, err := newSearchProviderSet(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if providers == nil || len(providers.All()) != 0 {
		t.Fatalf("unconfigured provider inventory = %#v, want empty inventory", providers)
	}
}

func TestNewSearchCandidatesAdapterRejectsMissingProviderSet(t *testing.T) {
	if _, err := newSearchCandidatesAdapter(nil); err == nil {
		t.Fatal("nil ProviderSet must be rejected")
	}
}

type searchCodeTestProvider string

func (p searchCodeTestProvider) Code() string { return string(p) }
func (p searchCodeTestProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate, error) {
	return nil, nil
}

func TestSearchProviderCodesAreSortedAndRejectDuplicates(t *testing.T) {
	providers := newsapp.StaticProviderSet{Providers: []newsapp.Provider{searchCodeTestProvider("tavily"), searchCodeTestProvider("bocha")}}
	codes, err := searchProviderCodes(providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 2 || codes[0] != "bocha" || codes[1] != "tavily" {
		t.Fatalf("codes=%v, want [bocha tavily]", codes)
	}
	duplicate := newsapp.StaticProviderSet{Providers: []newsapp.Provider{searchCodeTestProvider("bocha"), searchCodeTestProvider("bocha")}}
	if _, err := searchProviderCodes(duplicate); err == nil {
		t.Fatal("duplicate provider code was accepted")
	}
}
