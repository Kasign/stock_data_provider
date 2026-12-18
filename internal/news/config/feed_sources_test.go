package config

import (
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/news/domain"
)

func TestCNINFOFeedIsOptionalAndUsesDynamicMarketAndDateParameters(t *testing.T) {
	if got := mustLoad(t, nil).FeedSources(); len(got) != 0 {
		t.Fatalf("FeedSources() = %d, want 0 when disabled", len(got))
	}
	cfg := mustLoad(t, map[string]string{
		CNINFOEnabledEnv:      "true",
		CNINFOPageSizeEnv:     "45",
		CNINFOLookbackDaysEnv: "21",
		CNINFOMarketsEnv:      "sse,szse",
	})
	sources := cfg.FeedSources()
	if len(sources) != 2 {
		t.Fatalf("FeedSources() = %d, want two market endpoints", len(sources))
	}
	markets := map[string]bool{}
	for _, source := range sources {
		market := source.RequestParams["column"]
		markets[market] = true
		if source.RequestParams["pageSize"] != "45" ||
			source.RequestParams["seDate"] != "{{date_range:21}}" {
			t.Fatalf("CNINFO request parameters are not dynamic: %+v", source.RequestParams)
		}
		if _, exists := source.RequestParams["stock"]; exists {
			t.Fatal("Feed must not pin one stock code; target-specific retrieval belongs to Run Search")
		}
		if source.AccessMethod != domain.AccessOfficialAPI || source.EndpointPolicy == nil {
			t.Fatalf("invalid CNINFO registration: %+v", source)
		}
	}
	if !markets["sse"] || !markets["szse"] {
		t.Fatalf("CNINFO markets = %v, want sse and szse", markets)
	}
	qualifications := cfg.AvailabilityQualifications()
	if len(qualifications) != 2 {
		t.Fatalf("CNINFO qualifications = %d, want one per endpoint", len(qualifications))
	}
	for _, qualification := range qualifications {
		if qualification.VersionBindingVerified {
			t.Fatalf("CNINFO qualification must not claim content-version binding without source proof: %+v", qualification)
		}
	}
}

func TestCNINFOFeedRejectsInvalidSimpleSettings(t *testing.T) {
	tests := []struct{ name, key, value string }{
		{"page size too large", CNINFOPageSizeEnv, "101"},
		{"lookback too large", CNINFOLookbackDaysEnv, "366"},
		{"unsupported market", CNINFOMarketsEnv, "sse,bj"},
		{"invalid enabled flag", CNINFOEnabledEnv, "sometimes"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Load(env(map[string]string{CNINFOEnabledEnv: "true", test.key: test.value}))
			if err == nil {
				t.Fatal("Load() error = nil, want configuration error")
			}
			if strings.Contains(err.Error(), test.value) {
				t.Fatalf("configuration error leaked value: %v", err)
			}
		})
	}
}

func TestCNINFOFeedSettingsAreIgnoredWhenDisabled(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		CNINFOEnabledEnv:  "false",
		CNINFOPageSizeEnv: "not-a-number",
	}))
	if err != nil {
		t.Fatalf("disabled Feed should not validate inactive settings: %v", err)
	}
	if len(cfg.FeedSources()) != 0 {
		t.Fatal("disabled CNINFO Feed was assembled")
	}
}
