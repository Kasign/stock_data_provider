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
			got.ProviderOutputPolicyVersionID != "cninfo-provider-output-policy-v1" {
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
		newsdomain.NewsPolicyTypeSource + "/cninfo":                                "cninfo-source-policy-v1",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-his-announcement":             "cninfo-endpoint-policy-v1",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-his-announcement-sse":         "cninfo-endpoint-policy-sse-v1",
		newsdomain.NewsPolicyTypeProviderOutput + "/cninfo-provider-output-policy": "cninfo-provider-output-policy-v1",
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

func TestNewsQualificationFieldPathsAreStable(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	got := qualificationFieldPaths(cfg.AvailabilityQualifications())
	want := []string{"announcements.announcementTime"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("field paths=%v want %v", got, want)
	}
}

func TestNewsFeedCompositionAssemblesG4AvailabilityRecorder(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	composition, err := newFeedStage(
		context.Background(), cfg, &platformhttpclient.Client{}, &Repository{ports: &newsstorage.MySQLRepository{}}, func() string { return "test-ingest" },
	)
	if err != nil {
		t.Fatal(err)
	}
	if composition == nil || composition.Adapter == nil || composition.availabilityQualifier == nil || composition.availabilityRecorder == nil {
		t.Fatalf("G3 qualifier/G4 recorder not assembled: %+v", composition)
	}
	if len(composition.SourcePolicies) != 2 {
		t.Fatalf("published Feed source snapshots=%d, want both SSE and SZSE endpoints", len(composition.SourcePolicies))
	}
	endpoints := map[string]bool{}
	for _, source := range composition.SourcePolicies {
		endpoints[source.EndpointID] = true
	}
	if !endpoints["cninfo-his-announcement-sse"] || !endpoints["cninfo-his-announcement"] {
		t.Fatalf("Feed policy snapshots omitted an endpoint: %+v", composition.SourcePolicies)
	}
}

func TestNewsFeedCompositionAssemblesG5AvailabilityReviewer(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	composition, err := newFeedStage(
		context.Background(), cfg, &platformhttpclient.Client{}, &Repository{ports: &newsstorage.MySQLRepository{}}, func() string { return "test-ingest" },
	)
	if err != nil {
		t.Fatal(err)
	}
	if composition == nil || composition.Adapter == nil || composition.availabilityReviewer == nil {
		t.Fatalf("G5 reviewer not assembled: %+v", composition)
	}
}

func TestNewsAvailabilityReviewRuleVersionRequiresSingleTrustedValue(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	qualifications := cfg.AvailabilityQualifications()
	version, err := availabilityReviewRuleVersion(qualifications)
	if err != nil || version != "cninfo-disclosure-review-v1" {
		t.Fatalf("version=%q err=%v", version, err)
	}
	if _, err := availabilityReviewRuleVersion(nil); err == nil {
		t.Fatal("missing qualification must not produce a review rule version")
	}
	second := qualifications[0]
	second.QualificationRef = "availability-qualification-cninfo-disclosure-v2"
	second.ReviewRuleVersion = "cninfo-disclosure-review-v2"
	if _, err := availabilityReviewRuleVersion(append(qualifications, second)); err == nil {
		t.Fatal("multiple review rule versions must fail closed")
	}
	invalid := qualifications[0]
	invalid.ReviewRuleVersion = " untrimmed"
	if _, err := availabilityReviewRuleVersion([]newsapp.AvailabilitySourceQualification{invalid}); err == nil {
		t.Fatal("invalid review rule version must fail closed")
	}
}

func TestValidateNewsG1BindingsRejectsOrphanQualification(t *testing.T) {
	cfg := g1BootstrapConfig(t)
	registrations := feedRegistrations(cfg.FeedSources())
	bindings := providerPolicyBindings(cfg.ProviderOutputPolicies())
	qualifications := cfg.AvailabilityQualifications()
	if err := validateG1Bindings(registrations, bindings, qualifications); err != nil {
		t.Fatal(err)
	}
	qualifications[0].SourceID = "orphan"
	if err := validateG1Bindings(registrations, bindings, qualifications); err == nil {
		t.Fatal("orphan qualification must be rejected by composition binding validation")
	}
}
