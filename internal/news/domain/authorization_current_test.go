package domain

import (
	"testing"
	"time"
)

func TestEvaluateNewsAuthorizationAgainstCurrentPolicies(t *testing.T) {
	binding := loadNewsAuthorizationGolden(t)
	binding.AuthorizationRef.Decision = AuthorizationDecisionAllowed
	binding.AuthorizationRef.Conditions = []string{}
	decidedAt, ok := parseUTCDateTime(binding.AuthorizationRef.DecidedAt)
	if !ok {
		t.Fatal("golden decided_at is invalid")
	}
	now := decidedAt.Add(time.Minute)
	current := CurrentAuthorizationPolicySet{
		EvaluatedAt: now,
		Policies: []CurrentAuthorizationPolicy{
			{PolicyType: "endpoint", PolicyRef: "sec-edgar-filings", PolicyVersion: "1.0.0", Status: AuthorizationApproved, Allows: true},
			{PolicyType: "provider_output", PolicyRef: "tavily-output", PolicyVersion: "3.0.0", Status: AuthorizationApproved, Allows: true},
			{PolicyType: "source", PolicyRef: "sec-edgar", PolicyVersion: "2.1.0", Status: AuthorizationApproved, Allows: true},
		},
	}
	if decision := EvaluateNewsAuthorizationAgainstCurrentPolicies(binding, current, now); !decision.Allowed {
		t.Fatalf("matching current policies rejected: %+v", decision)
	}

	changed := current
	changed.Policies = append([]CurrentAuthorizationPolicy(nil), current.Policies...)
	changed.Policies[0].PolicyVersion = "1.1.0"
	if decision := EvaluateNewsAuthorizationAgainstCurrentPolicies(binding, changed, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.policy_version_changed" {
		t.Fatalf("changed policy version was not rejected: %+v", decision)
	}

	revoked := current
	revoked.Policies = append([]CurrentAuthorizationPolicy(nil), current.Policies...)
	revoked.Policies[0].Status = AuthorizationRevoked
	if decision := EvaluateNewsAuthorizationAgainstCurrentPolicies(binding, revoked, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.policy_revoked" {
		t.Fatalf("revoked policy was not rejected: %+v", decision)
	}

	denied := current
	denied.Policies = append([]CurrentAuthorizationPolicy(nil), current.Policies...)
	denied.Policies[0].Allows = false
	if decision := EvaluateNewsAuthorizationAgainstCurrentPolicies(binding, denied, now); decision.Allowed ||
		decision.ReasonCode != "news.authorization.current_policy_denied" {
		t.Fatalf("current scope denial was not rejected: %+v", decision)
	}
}

func TestEvaluateNewsAuthorizationAgainstCurrentPoliciesRejectsIncompleteSnapshot(t *testing.T) {
	binding := loadNewsAuthorizationGolden(t)
	binding.AuthorizationRef.Decision = AuthorizationDecisionAllowed
	binding.AuthorizationRef.Conditions = []string{}
	decidedAt, _ := parseUTCDateTime(binding.AuthorizationRef.DecidedAt)
	now := decidedAt.Add(time.Minute)
	current := CurrentAuthorizationPolicySet{EvaluatedAt: now}
	decision := EvaluateNewsAuthorizationAgainstCurrentPolicies(binding, current, now)
	if decision.Allowed || decision.ReasonCode != "news.authorization.current_policy_unavailable" {
		t.Fatalf("incomplete current policy snapshot was not rejected: %+v", decision)
	}
}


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
