package domain

import (
	"testing"
	"time"
)

func TestEvaluateNewsObservationCurrentPoliciesUsesObservationVersions(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	observation := Observation{
		SourceID: "source-a", SourcePolicyVersionID: "source-v2",
		EndpointID: "endpoint-a", EndpointPolicyVersionID: "endpoint-v3",
		ProviderOutputPolicyRef: "provider-a", ProviderOutputPolicyVersionID: "provider-v4",
	}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{
			{PolicyType: NewsPolicyTypeSource, PolicyRef: "source-a", PolicyVersion: "source-v2", Status: AuthorizationApproved, Allows: true},
			{PolicyType: NewsPolicyTypeEndpoint, PolicyRef: "endpoint-a", PolicyVersion: "endpoint-v3", Status: AuthorizationRestricted, Allows: true},
			{PolicyType: NewsPolicyTypeProviderOutput, PolicyRef: "provider-a", PolicyVersion: "provider-v4", Status: AuthorizationApproved, Allows: true},
		},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("matching Observation policy versions rejected: %+v", decision)
	}
	current.Policies[1].PolicyVersion = "endpoint-v4"
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.policy_version_changed" {
		t.Fatalf("changed endpoint policy version was not rejected: %+v", decision)
	}
}

func TestEvaluateNewsObservationCurrentPoliciesAllowsOnlyConfiguredPolicies(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	observation := Observation{SourceID: "source-a", SourcePolicyVersionID: "source-v1"}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{{
			PolicyType: NewsPolicyTypeSource, PolicyRef: "source-a", PolicyVersion: "source-v1",
			Status: AuthorizationApproved, Allows: true,
		}},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("source-only policy set rejected: %+v", decision)
	}
	current.Policies = append(current.Policies, CurrentAuthorizationPolicy{
		PolicyType: NewsPolicyTypeEndpoint, PolicyRef: "unexpected", PolicyVersion: "endpoint-v1",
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
		ProviderOutputPolicyVersionID: "provider-v1",
	}
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{{
			PolicyType: NewsPolicyTypeProviderOutput, PolicyRef: "brave-output",
			PolicyVersion: "provider-v1", Status: AuthorizationApproved, Allows: true,
		}},
	}
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); !decision.Allowed {
		t.Fatalf("Provider-only observation was rejected: %+v", decision)
	}
	current.Policies[0].PolicyVersion = "provider-v2"
	if decision := EvaluateNewsObservationCurrentPolicies(observation, current, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.policy_version_changed" {
		t.Fatalf("Provider-only version change was not rejected: %+v", decision)
	}
}
