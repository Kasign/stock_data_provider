package bootstrap

import (
	"testing"

	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

func TestFeedPolicySavesSortAndDeduplicateIdenticalSourcePayloads(t *testing.T) {
	source := newsconfig.FeedSource{
		SourceID:     "source-a",
		SourcePolicy: newsdomain.SourcePolicy{},
	}
	publications, err := feedPolicySaves(
		[]newsconfig.FeedSource{source, source},
		[]newsconfig.ProviderOutputPolicyRegistration{{
			ProviderCode: "provider-a", PolicyRef: "provider-policy-a",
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
}

func TestFeedPolicySavesRejectConflictingPayloadsForSamePolicy(t *testing.T) {
	first := newsconfig.FeedSource{
		SourceID:     "source-a",
		SourcePolicy: newsdomain.SourcePolicy{EvidenceRef: "first"},
	}
	second := first
	second.SourcePolicy.EvidenceRef = "second"
	if _, err := feedPolicySaves([]newsconfig.FeedSource{first, second}, nil); err == nil {
		t.Fatal("conflicting source policy payloads were accepted")
	}
}

func TestProviderPoliciesCanBeSavedWithoutFeedSources(t *testing.T) {
	provider := newsconfig.ProviderOutputPolicyRegistration{
		ProviderCode: "brave", PolicyRef: "brave-output",
		Policy: newsdomain.ProviderOutputPolicy{},
	}
	publications, err := feedPolicySaves(nil, []newsconfig.ProviderOutputPolicyRegistration{provider})
	if err != nil {
		t.Fatal(err)
	}
	if len(publications) != 1 || publications[0].PolicyType != newsdomain.NewsPolicyTypeProviderOutput ||
		publications[0].PolicyRef != provider.PolicyRef {
		t.Fatalf("Provider policy save without Feed sources = %+v", publications)
	}
}

func TestFeedPolicySavesKeepDistinctEndpointsForOneSource(t *testing.T) {
	source := newsconfig.FeedSource{
		SourceID:       "cninfo",
		SourcePolicy:   newsdomain.SourcePolicy{},
		EndpointID:     "cninfo-sse",
		EndpointPolicy: &newsdomain.EndpointPolicy{},
	}
	anotherEndpoint := source
	anotherEndpoint.EndpointID = "cninfo-szse"

	publications, err := feedPolicySaves(
		[]newsconfig.FeedSource{source, anotherEndpoint},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[string]struct{}, len(publications))
	for _, publication := range publications {
		got[publication.PolicyType+"/"+publication.PolicyRef] = struct{}{}
	}
	want := []string{
		newsdomain.NewsPolicyTypeSource + "/cninfo",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-sse",
		newsdomain.NewsPolicyTypeEndpoint + "/cninfo-szse",
	}
	if len(got) != len(want) {
		t.Fatalf("saved policy count = %d, want %d: %+v", len(got), len(want), publications)
	}
	for _, key := range want {
		if _, ok := got[key]; !ok {
			t.Fatalf("saved policies = %+v, missing %s", got, key)
		}
	}
}
