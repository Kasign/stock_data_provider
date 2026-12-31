package storage

import (
	"encoding/json"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	testSourceHash   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testEndpointHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testProviderHash = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

func TestAuthorizationPurposeForCode(t *testing.T) {
	tests := []struct {
		code string
		want domain.Purpose
		ok   bool
	}{
		{code: "research_analysis", want: domain.PurposeInternalPersonalResearch, ok: true},
		{code: "risk_review", want: domain.PurposeInternalBusiness, ok: true},
		{code: "user_display", want: domain.PurposePublicDisplay, ok: true},
		{code: "internal_business"},
		{code: "redistribution"},
		{code: "model_training"},
		{code: "unknown"},
	}
	for _, testCase := range tests {
		t.Run(testCase.code, func(t *testing.T) {
			got, ok := authorizationPurposeForCode(testCase.code)
			if got != testCase.want || ok != testCase.ok {
				t.Fatalf("authorizationPurposeForCode(%q) = (%q, %t), want (%q, %t)",
					testCase.code, got, ok, testCase.want, testCase.ok)
			}
		})
	}
}

func TestRiskReviewRequiresExplicitPurposeCodeAndBusinessPolicy(t *testing.T) {
	purposeCode := "risk_review"
	contentLevel := domain.AuthorizationContentMetadata
	businessPolicy := []domain.Purpose{domain.PurposeInternalBusiness}
	researchPolicy := []domain.Purpose{domain.PurposeInternalPersonalResearch}
	contentKinds := []domain.ContentKind{domain.ContentMetadata}

	if !policyAllowsPurposeAndContent(businessPolicy, contentKinds, purposeCode, contentLevel) {
		t.Fatal("explicit risk_review must be evaluated against internal_business policy")
	}

	purposeCode = "research_analysis"
	if policyAllowsPurposeAndContent(businessPolicy, contentKinds, purposeCode, contentLevel) {
		t.Fatal("research_analysis must not be inferred from an internal_business-only policy")
	}

	purposeCode = "risk_review"
	if policyAllowsPurposeAndContent(researchPolicy, contentKinds, purposeCode, contentLevel) {
		t.Fatal("risk_review must not be inferred from an internal_personal_research-only policy")
	}
}

func TestEndpointRiskReviewUsesExplicitPurposeMapping(t *testing.T) {
	purposeCode := "risk_review"
	contentLevel := domain.AuthorizationContentMetadata
	policy := domain.EndpointPolicy{
		AllowedPurposes:     []domain.Purpose{domain.PurposeInternalBusiness},
		AllowedContentKinds: []domain.ContentKind{domain.ContentMetadata},
	}
	if !endpointAllowsPurposeAndContent(policy, purposeCode, contentLevel) {
		t.Fatal("endpoint internal_business policy must allow an explicitly requested risk_review")
	}

	purposeCode = "research_analysis"
	if endpointAllowsPurposeAndContent(policy, purposeCode, contentLevel) {
		t.Fatal("research_analysis must not inherit endpoint internal_business permission")
	}
}

func TestObservationPoliciesUsesObservationAsSourceOfTruth(t *testing.T) {
	observation := domain.Observation{
		SourceID: "source-a", SourcePolicyHash: testSourceHash,
		EndpointID: "endpoint-a", EndpointPolicyHash: testEndpointHash,
		ProviderOutputPolicyRef: "provider-a", ProviderOutputPolicyHash: testProviderHash,
	}
	got := observationPolicies(observation)
	want := []domain.AuthorizationPolicy{
		{PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: "endpoint-a", PayloadHash: testEndpointHash},
		{PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: "provider-a", PayloadHash: testProviderHash},
		{PolicyType: domain.NewsPolicyTypeSource, PolicyRef: "source-a", PayloadHash: testSourceHash},
	}
	if len(got) != len(want) {
		t.Fatalf("policy count=%d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("policy[%d]=%+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestObservationPoliciesRejectsPartialOptionalPolicyReference(t *testing.T) {
	observation := domain.Observation{
		SourceID: "source-a", SourcePolicyHash: testSourceHash,
		EndpointID: "endpoint-a",
	}
	got := observationPolicies(observation)
	if len(got) != 2 || got[0].PolicyRef != "endpoint-a" || got[0].PayloadHash != "" {
		t.Fatalf("partial endpoint policy reference was silently omitted: %+v", got)
	}
}

func TestObservationPoliciesSupportsProviderOnlySearchObservation(t *testing.T) {
	observation := domain.Observation{
		SourceID: "search-brave", ProviderOutputPolicyRef: "brave-output",
		ProviderOutputPolicyHash: testProviderHash,
	}
	got := observationPolicies(observation)
	want := []domain.AuthorizationPolicy{{
		PolicyType: domain.NewsPolicyTypeProviderOutput,
		PolicyRef:  "brave-output", PayloadHash: testProviderHash,
	}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("provider-only policies=%+v, want %+v", got, want)
	}
}

func TestBuildCurrentNewsAuthorizationPolicySetSupportsProviderOnlySearchObservation(t *testing.T) {
	observation := domain.Observation{
		SourceID: "search-brave", ProviderOutputPolicyRef: "brave-output",
		ProviderOutputPolicyHash: testProviderHash,
	}
	payload, err := json.Marshal(domain.ProviderOutputPolicy{
		Status:                 domain.AuthorizationApproved,
		AllowedPurposes:        []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:    []domain.ContentKind{domain.ContentAbstract},
		AllowRequestProcessing: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	record := domain.NewsPolicyRecord{
		PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: "brave-output",
		Payload: payload, PayloadHash: domain.HashNewsPolicyPayload(payload),
		UpdatedAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
	}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	got, err := buildCurrentNewsAuthorizationPolicySet(
		observation, "research_analysis", domain.AuthorizationContentSummary,
		map[string]domain.NewsPolicyRecord{domain.NewsPolicyTypeProviderOutput + "\x00brave-output": record}, now,
	)
	if err != nil {
		t.Fatalf("buildCurrentNewsAuthorizationPolicySet() error = %v", err)
	}
	if len(got.Policies) != 1 || got.Policies[0].PolicyType != domain.NewsPolicyTypeProviderOutput ||
		!got.Policies[0].Allows || got.Policies[0].PayloadHash != record.PayloadHash {
		t.Fatalf("provider-only current policy set=%+v", got)
	}
}
