package bootstrap

import (
	"context"
	"testing"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

func g1BootstrapValues() map[string]string {
	return map[string]string{
		newsconfig.CNINFOEnabledEnv:      "true",
		newsconfig.CNINFOPageSizeEnv:     "30",
		newsconfig.CNINFOLookbackDaysEnv: "30",
		newsconfig.CNINFOMarketsEnv:      "sse,szse",
	}
}
func g1BootstrapConfig(t *testing.T) newsconfig.Config {
	t.Helper()
	values := g1BootstrapValues()
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestNewsFeedRegistrationsPropagateG1PolicyBindings(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	registrations := feedRegistrations(cfg.FeedSources())
	if len(registrations) != 2 {
		t.Fatalf("registrations=%d want 2", len(registrations))
	}
	for _, got := range registrations {
		if got.EndpointPolicy == nil || got.EndpointPolicyVersionID == "" {
			t.Fatalf("endpoint policy not propagated: %+v", got)
		}
		if got.ProviderCode != "cninfo" ||
			got.ProviderOutputPolicyRef != "cninfo-provider-output-policy" ||
			got.ProviderOutputPolicyVersionID != "cninfo-provider-output-policy-v2" {
			t.Fatalf("provider policy binding not propagated: %+v", got)
		}
	}
}

func TestNewsFeedPolicyPublicationsCoverSourceEndpointAndProvider(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	publications, err := feedPolicyPublications(cfg.FeedSources(), cfg.ProviderOutputPolicies())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		newsdomain.NewsPolicyTypeSource + "/cninfo":                                "cninfo-source-policy-v2",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-his-announcement":             "cninfo-endpoint-policy-v2",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-his-announcement-sse":         "cninfo-endpoint-policy-sse-v2",
		newsdomain.NewsPolicyTypeProviderOutput + "/cninfo-provider-output-policy": "cninfo-provider-output-policy-v2",
	}
	got := make(map[string]string, len(publications))
	for _, publication := range publications {
		got[publication.PolicyType+"/"+publication.PolicyRef] = publication.PolicyVersion
	}
	for key, version := range want {
		if got[key] != version {
			t.Fatalf("publications=%v, want %s=%s", got, key, version)
		}
	}
}

func TestNewsFeedCompositionUsesUnifiedPublishedAtFlow(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	composition, err := newFeedStage(
		context.Background(), cfg, &platformhttpclient.Client{}, &Repository{ports: &newsstorage.MySQLRepository{}}, func() string { return "test-ingest" },
	)
	if err != nil {
		t.Fatal(err)
	}
	if composition == nil || composition.Adapter == nil {
		t.Fatalf("Feed collection adapter not assembled: %+v", composition)
	}
	if len(composition.SourcePolicies) != 2 {
		t.Fatalf("published Feed source snapshots=%d, want both SSE and SZSE endpoints", len(composition.SourcePolicies))
	}
}

func TestValidateNewsG1BindingsRejectsInvalidProviderBinding(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	registrations := feedRegistrations(cfg.FeedSources())
	bindings := providerPolicyBindings(cfg.ProviderOutputPolicies())
	if err := validateG1Bindings(registrations, bindings); err != nil {
		t.Fatal(err)
	}
	invalid := append([]newsapp.ProviderOutputPolicyBinding(nil), bindings...)
	invalid[0].ProviderCode = ""
	if err := validateG1Bindings(registrations, invalid); err == nil {
		t.Fatal("invalid Provider binding must be rejected")
	}
}
