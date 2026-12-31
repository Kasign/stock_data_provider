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
		ID: "observation-1", NewsID: "news-1", SourceID: "source-1",
		SourcePolicyHash: "3df8498f77036bcf9e01315742446ce47a1129d2640ab6380492dd08bc89ffe0",
		EndpointID:       "endpoint-1", EndpointPolicyHash: "cbc1c80b719b859c0804fddd011983fa712b47a484bf95d01cef4330ba9d517a",
		ProviderOutputPolicyRef: "provider-1", ProviderOutputPolicyHash: "40e624903c8dcae11cdbe7c81fe81968c7eacf7653b952e0b1e238aab0c80f09",
	}
}

func allowedCurrentPolicySet(observation domain.Observation, now time.Time) domain.CurrentAuthorizationPolicySet {
	return domain.CurrentAuthorizationPolicySet{EvaluatedAt: now, Policies: []domain.CurrentAuthorizationPolicy{
		{PolicyType: domain.NewsPolicyTypeSource, PolicyRef: observation.SourceID, PayloadHash: observation.SourcePolicyHash, Status: domain.AuthorizationApproved, Allows: true},
		{PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID, PayloadHash: observation.EndpointPolicyHash, Status: domain.AuthorizationApproved, Allows: true},
		{PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef, PayloadHash: observation.ProviderOutputPolicyHash, Status: domain.AuthorizationApproved, Allows: true},
	}}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesTransactionBoundCurrentPolicies(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	usecase := NewEvaluateNewsEvidenceReadAuthorization()
	usecase.now = func() time.Time { return now }
	current := allowedCurrentPolicySet(observation, now)
	if err := usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current); err != nil {
		t.Fatalf("matching current policies rejected: %v", err)
	}
	current.Policies[0].Allows = false
	err := usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) {
		t.Fatalf("denied current policy was accepted: %v", err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesCurrentPolicyDecision(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	current := allowedCurrentPolicySet(observation, now)
	usecase := NewEvaluateNewsEvidenceReadAuthorization()
	usecase.now = func() time.Time { return now }
	// 采集时哈希只标识当时内容；读取按当前策略 Allows 判定。
	observation.EndpointPolicyHash = "b8d88b4acf5c141a7f369bce14bca6757466698f4acfe161a8860abe7e50f9d8"
	if err := usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current); err != nil {
		t.Fatalf("current allowed policy rejected after ingest hash change: %v", err)
	}
	current.Policies[1].Allows = false
	err := usecase.ExecuteWithCurrentPolicies(context.Background(), observation, "research_analysis", domain.AuthorizationContentSummary, current)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) {
		t.Fatalf("denied current endpoint policy was not rejected: %v", err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationStopsAfterContextCancellation(t *testing.T) {
	observation := authorizationObservation()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	usecase := NewEvaluateNewsEvidenceReadAuthorization()
	usecase.now = func() time.Time { return now }
	err := usecase.ExecuteWithCurrentPolicies(ctx, observation, "research_analysis", domain.AuthorizationContentSummary, allowedCurrentPolicySet(observation, now))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context, got %v", err)
	}
}
