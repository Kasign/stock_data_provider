package domain

import (
	"testing"
	"time"
)

const (
	testSourceHash   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testEndpointHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testProviderHash = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	testChangedHash  = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

func TestEvaluateNewsObservationCurrentPoliciesUsesCurrentPolicy(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	observation := Observation{
		SourceID: "source-a", SourcePolicyHash: testSourceHash,
		EndpointID: "endpoint-a", EndpointPolicyHash: testEndpointHash,
		ProviderOutputPolicyRef: "provider-a", ProviderOutputPolicyHash: testProviderHash,
	}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{
			{PolicyType: NewsPolicyTypeSource, PolicyRef: "source-a", PayloadHash: testSourceHash, Status: AuthorizationApproved, Allows: true},
			{PolicyType: NewsPolicyTypeEndpoint, PolicyRef: "endpoint-a", PayloadHash: testEndpointHash, Status: AuthorizationRestricted, Allows: true},
			{PolicyType: NewsPolicyTypeProviderOutput, PolicyRef: "provider-a", PayloadHash: testProviderHash, Status: AuthorizationApproved, Allows: true},
		},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("matching Observation policies rejected: %+v", decision)
	}
	current.Policies[1].PayloadHash = testChangedHash
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("current policy hash change should still be evaluated by current policy: %+v", decision)
	}
	current.Policies[1].Status = AuthorizationRevoked
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.policy_revoked" {
		t.Fatalf("revoked current endpoint policy was not rejected: %+v", decision)
	}
}

func TestEvaluateNewsObservationCurrentPoliciesAllowsOnlyConfiguredPolicies(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	observation := Observation{SourceID: "source-a", SourcePolicyHash: testSourceHash}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{{
			PolicyType: NewsPolicyTypeSource, PolicyRef: "source-a", PayloadHash: testSourceHash,
			Status: AuthorizationApproved, Allows: true,
		}},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("source-only policy set rejected: %+v", decision)
	}
	current.Policies = append(current.Policies, CurrentAuthorizationPolicy{
		PolicyType: NewsPolicyTypeEndpoint, PolicyRef: "unexpected", PayloadHash: testEndpointHash,
		Status: AuthorizationApproved, Allows: true,
	})
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.current_policy_unavailable" {
		t.Fatalf("unexpected policy was not rejected: %+v", decision)
	}
}

func TestEvaluateNewsObservationCurrentPoliciesAllowsProviderOnlyObservation(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	observation := Observation{
		SourceID: "search-brave", ProviderOutputPolicyRef: "brave-output",
		ProviderOutputPolicyHash: testProviderHash,
	}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{{
			PolicyType: NewsPolicyTypeProviderOutput, PolicyRef: "brave-output",
			PayloadHash: testProviderHash, Status: AuthorizationApproved, Allows: true,
		}},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("Provider-only observation was rejected: %+v", decision)
	}
	current.Policies[0].PayloadHash = testChangedHash
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("Provider-only current hash change should still be evaluated by current policy: %+v", decision)
	}
	current.Policies[0].Allows = false
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.current_policy_denied" {
		t.Fatalf("Provider-only current denial was not rejected: %+v", decision)
	}
}
