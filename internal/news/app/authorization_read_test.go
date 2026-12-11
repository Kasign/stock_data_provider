package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

func authorizationObservation() domain.Observation {
	return domain.Observation{
		ID: "observation-1", NewsID: "news-1", SourceID: "source-1", SourcePolicyVersionID: "source-v1",
		EndpointID: "endpoint-1", EndpointPolicyVersionID: "endpoint-v1",
		ProviderOutputPolicyRef: "provider-1", ProviderOutputPolicyVersionID: "provider-v1",
	}
}

func allowedCurrentPolicySet(observation domain.Observation, now time.Time) domain.CurrentAuthorizationPolicySet {
	return domain.CurrentAuthorizationPolicySet{EvaluatedAt: now, Policies: []domain.CurrentAuthorizationPolicy{
		{PolicyType: domain.NewsPolicyTypeSource, PolicyRef: observation.SourceID, PolicyVersion: observation.SourcePolicyVersionID, Status: domain.AuthorizationApproved, Allows: true},
		{PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID, PolicyVersion: observation.EndpointPolicyVersionID, Status: domain.AuthorizationApproved, Allows: true},
		{PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef, PolicyVersion: observation.ProviderOutputPolicyVersionID, Status: domain.AuthorizationApproved, Allows: true},
	}}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesTransactionBoundCurrentPolicies(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization()
	if err != nil { t.Fatal(err) }
	usecase.now = func() time.Time { return now }
	current := allowedCurrentPolicySet(observation, now)
	if err := usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current); err != nil {
		t.Fatalf("matching current policies rejected: %v", err)
	}
	current.Policies[0].Allows = false
	err = usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) { t.Fatalf("denied current policy was accepted: %v", err) }
}

func TestEvaluateNewsEvidenceReadAuthorizationChecksObservationPolicyVersions(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	current := allowedCurrentPolicySet(observation, now)
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization()
	if err != nil { t.Fatal(err) }
	usecase.now = func() time.Time { return now }
	observation.EndpointPolicyVersionID = "endpoint-v2"
	err = usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) { t.Fatalf("changed Observation policy version was not rejected: %v", err) }
}

func TestEvaluateNewsEvidenceReadAuthorizationStopsAfterContextCancellation(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization()
	if err != nil { t.Fatal(err) }
	usecase.now = func() time.Time { return now }
	err = usecase.ExecuteWithCurrentPolicies(ctx, observation, "research_analysis", domain.AuthorizationContentSummary, allowedCurrentPolicySet(observation, now))
	if !errors.Is(err, context.Canceled) { t.Fatalf("expected canceled context, got %v", err) }
}
