package config

import (
	"testing"

	"example.com/stock-analysis-flow/internal/news/domain"
)

func TestBuiltInCNINFORegistrationKeepsOfficialEndpointAllowlist(t *testing.T) {
	cfg := mustLoad(t, map[string]string{CNINFOEnabledEnv: "true"})
	sources := cfg.FeedSources()
	if len(sources) != 2 {
		t.Fatalf("sources=%d want 2", len(sources))
	}
	for _, source := range sources {
		if source.URL != "http://www.cninfo.com.cn/new/hisAnnouncement/query" ||
			source.AccessMethod != domain.AccessOfficialAPI {
			t.Fatalf("unexpected CNINFO endpoint: %+v", source)
		}
		hasStaticHost := false
		for _, host := range source.URLPolicy.AllowedHosts {
			if host == "static.cninfo.com.cn" {
				hasStaticHost = true
			}
		}
		if !hasStaticHost {
			t.Fatalf("CNINFO PDF host missing: %v", source.URLPolicy.AllowedHosts)
		}
		if decision := domain.EvaluateSourceURL("https://static.cninfo.com.cn/finalpage/sample.pdf", source.URLPolicy); !decision.Allowed {
			t.Fatalf("CNINFO PDF URL rejected: %+v", decision)
		}
	}
}
