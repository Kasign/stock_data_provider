package config

import (
	"testing"
	"time"
)

func TestLoadG1RegistrationsAreBuiltInAndBound(t *testing.T) {
	cfg := mustLoad(t, map[string]string{CNINFOEnabledEnv: "true"})
	sources := cfg.FeedSources()
	if len(sources) != 2 {
		t.Fatalf("feed sources=%d want 2", len(sources))
	}
	policies := cfg.ProviderOutputPolicies()
	if len(policies) != 1 || policies[0].ProviderCode != "cninfo" ||
		policies[0].PolicyRef != "cninfo-provider-output-policy" ||
		policies[0].PolicyVersion != "cninfo-provider-output-policy-v2" ||
		policies[0].Policy.MaxPersistenceRetention != 10*365*24*time.Hour {
		t.Fatalf("built-in provider policies=%+v", policies)
	}
	for _, source := range sources {
		if source.SourcePolicyVersionID != "cninfo-source-policy-v2" ||
			source.SourcePolicy.MaxRetention != 10*365*24*time.Hour {
			t.Fatalf("CNINFO source retention policy = %+v", source.SourcePolicy)
		}
	}
	qualifications := cfg.AvailabilityQualifications()
	if len(qualifications) != 2 {
		t.Fatalf("qualifications=%d want 2", len(qualifications))
	}
	for _, qualification := range qualifications {
		if err := qualification.Validate(); err != nil {
			t.Fatalf("qualification invalid: %v", err)
		}
	}
}

func TestCNINFOPolicyBindingsAreNotDeploymentJSON(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		CNINFOEnabledEnv:                        "true",
		"NEWS_FEED_SOURCES_JSON":                "not-json",
		"NEWS_PROVIDER_OUTPUT_POLICIES_JSON":    "not-json",
		"NEWS_AVAILABILITY_QUALIFICATIONS_JSON": "not-json",
	}))
	if err != nil {
		t.Fatalf("obsolete News JSON settings must no longer be read: %v", err)
	}
	if len(cfg.FeedSources()) != 2 || len(cfg.ProviderOutputPolicies()) != 1 || len(cfg.AvailabilityQualifications()) != 2 {
		t.Fatal("built-in CNINFO registrations were not assembled")
	}
}

func TestCNINFOFeedDoesNotEnableWhenFlagIsMissing(t *testing.T) {
	cfg := mustLoad(t, nil)
	if len(cfg.FeedSources()) != 0 || len(cfg.AvailabilityQualifications()) != 0 {
		t.Fatal("CNINFO Feed should remain disabled unless explicitly enabled")
	}
}
