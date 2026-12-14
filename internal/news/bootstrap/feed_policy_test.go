package bootstrap

import (
	"testing"

	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

func TestFeedPolicyPublicationsSortAndDeduplicateIdenticalSourceVersions(t *testing.T) {
	source := newsconfig.FeedSource{
		SourceID: "source-a", SourcePolicyVersionID: "source-v1",
		SourcePolicy: newsdomain.SourcePolicy{},
	}
	publications, err := feedPolicyPublications(
		[]newsconfig.FeedSource{source, source},
		[]newsconfig.ProviderOutputPolicyRegistration{{
			ProviderCode: "provider-a", PolicyRef: "provider-policy-a", PolicyVersion: "provider-v1",
			Policy: newsdomain.ProviderOutputPolicy{},
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(publications) != 2 {
		t.Fatalf("publication count = %d, want 2 after identical source deduplication", len(publications))
	}
	if publications[0].PolicyType != newsdomain.NewsPolicyTypeProviderOutput ||
		publications[1].PolicyType != newsdomain.NewsPolicyTypeSource {
		t.Fatalf("publications are not in deterministic policy type/ref order: %+v", publications)
	}
	if publications[1].ExpectedCurrentVersion != "" {
		t.Fatalf("initial source publication expected-current version = %q, want empty", publications[1].ExpectedCurrentVersion)
	}
}

func TestFeedPolicyPublicationsRejectConflictingVersionsForSamePolicy(t *testing.T) {
	first := newsconfig.FeedSource{
		SourceID: "source-a", SourcePolicyVersionID: "source-v1",
		SourcePolicy: newsdomain.SourcePolicy{},
	}
	second := first
	second.SourcePolicyVersionID = "source-v2"
	if _, err := feedPolicyPublications([]newsconfig.FeedSource{first, second}, nil); err == nil {
		t.Fatal("conflicting source policy versions were accepted")
	}
}

func TestProviderPoliciesCanBePublishedWithoutFeedSources(t *testing.T) {
	provider := newsconfig.ProviderOutputPolicyRegistration{
		ProviderCode: "brave", PolicyRef: "brave-output", PolicyVersion: "brave-output-v1",
		Policy: newsdomain.ProviderOutputPolicy{},
	}
	publications, err := feedPolicyPublications(nil, []newsconfig.ProviderOutputPolicyRegistration{provider})
	if err != nil {
		t.Fatal(err)
	}
	if len(publications) != 1 || publications[0].PolicyType != newsdomain.NewsPolicyTypeProviderOutput ||
		publications[0].PolicyRef != provider.PolicyRef {
		t.Fatalf("Provider policy publication without Feed sources = %+v", publications)
	}
}
