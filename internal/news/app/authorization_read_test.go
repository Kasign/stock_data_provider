package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

type currentAuthorizationPolicyResolverStub struct {
	set          domain.CurrentAuthorizationPolicySet
	err          error
	calls        int
	afterResolve func()
	observation  domain.Observation
	purposeCode  string
	contentLevel domain.AuthorizationContentLevel
}

func (s *currentAuthorizationPolicyResolverStub) ResolveCurrentNewsAuthorizationPolicies(_ context.Context, observation domain.Observation, purposeCode string, contentLevel domain.AuthorizationContentLevel) (domain.CurrentAuthorizationPolicySet, error) {
	s.calls++
	s.observation = observation
	s.purposeCode = purposeCode
	s.contentLevel = contentLevel
	if s.afterResolve != nil {
		s.afterResolve()
	}
	return s.set, s.err
}

func allowedAuthorizationBinding(t *testing.T) domain.NewsAuthorizationBinding {
	t.Helper()
	binding := loadAppAuthorizationBinding(t)
	binding.AuthorizationRef.Decision = domain.AuthorizationDecisionAllowed
	binding.AuthorizationRef.Conditions = []string{}
	expires := "2026-12-01T00:00:00Z"
	binding.AuthorizationRef.ExpiresAt.Value = &expires
	return binding
}

func currentAuthorizationPolicySet(binding domain.NewsAuthorizationBinding, evaluatedAt time.Time) domain.CurrentAuthorizationPolicySet {
	policies := make([]domain.CurrentAuthorizationPolicy, 0, len(binding.PolicySnapshot.Policies))
	for _, item := range binding.PolicySnapshot.Policies {
		policies = append(policies, domain.CurrentAuthorizationPolicy{
			PolicyType: item.PolicyType, PolicyRef: item.PolicyRef, PolicyVersion: item.PolicyVersion,
			Status: domain.AuthorizationApproved, Allows: true,
		})
	}
	return domain.CurrentAuthorizationPolicySet{EvaluatedAt: evaluatedAt, Policies: policies}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesTransactionBoundCurrentPolicies(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	resolver := &currentAuthorizationPolicyResolverStub{}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	current := currentAuthorizationPolicySet(binding, now)
	if err := usecase.ExecuteWithCurrentPolicies(context.Background(), binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel, current); err != nil {
		t.Fatalf("allowed current policies rejected: %v", err)
	}
	if resolver.calls != 0 {
		t.Fatalf("transaction-bound check unexpectedly queried policies again: %d", resolver.calls)
	}

	denied := current
	denied.Policies = append([]domain.CurrentAuthorizationPolicy(nil), current.Policies...)
	denied.Policies[0].Allows = false
	err = usecase.ExecuteWithCurrentPolicies(context.Background(), binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel, denied)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) {
		t.Fatalf("denied current policy was accepted: %v", err)
	}

	deniedBinding := binding
	deniedBinding.AuthorizationRef.Decision = domain.AuthorizationDecisionDenied
	err = usecase.ExecuteWithCurrentPolicies(context.Background(), deniedBinding, observation, version,
		deniedBinding.CallerRef, deniedBinding.PurposeCode, deniedBinding.RequestedContentLevel, current)
	if !errors.Is(err, ErrNewsCurrentPolicyDenied) {
		t.Fatalf("denied snapshot decision was accepted during transition: %v", err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationChecksObservationPolicyVersions(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	current := currentAuthorizationPolicySet(binding, now)
	resolver := &currentAuthorizationPolicyResolverStub{}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	observation.EndpointPolicyVersionID = "changed-endpoint-version"
	err = usecase.ExecuteWithCurrentPolicies(context.Background(), binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel, current)
	if !errors.Is(err, ErrInvalidAuthorizationSnapshot) {
		t.Fatalf("mismatched Observation binding was not rejected: %v", err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationResolvesCurrentPoliciesForPreflight(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	resolver := &currentAuthorizationPolicyResolverStub{set: currentAuthorizationPolicySet(binding, now)}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	if err := usecase.Execute(context.Background(), binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if resolver.calls != 1 {
		t.Fatalf("current policy resolver calls=%d, want 1", resolver.calls)
	}
	if resolver.observation.ID != observation.ID || resolver.purposeCode != binding.PurposeCode ||
		resolver.contentLevel != binding.RequestedContentLevel {
		t.Fatalf("resolver inputs were not derived from the Evidence request: observation=%+v purpose=%q level=%q",
			resolver.observation, resolver.purposeCode, resolver.contentLevel)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationFailsWhenCurrentPoliciesUnavailable(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	resolver := &currentAuthorizationPolicyResolverStub{err: errors.New("policy storage unavailable")}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	err = usecase.Execute(context.Background(), binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel)
	if !errors.Is(err, ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("unavailable current policy returned %v", err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationRejectsRequestBindingMismatch(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	resolver := &currentAuthorizationPolicyResolverStub{set: currentAuthorizationPolicySet(binding, now)}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	err = usecase.Execute(context.Background(), binding, observation, version,
		"service:other", binding.PurposeCode, binding.RequestedContentLevel)
	if !errors.Is(err, ErrInvalidAuthorizationSnapshot) || resolver.calls != 0 {
		t.Fatalf("err=%v resolver calls=%d", err, resolver.calls)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationStopsAfterContextCancellation(t *testing.T) {
	binding := allowedAuthorizationBinding(t)
	observation, version := appAuthorizationEvidence()
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resolver := &currentAuthorizationPolicyResolverStub{
		set:          currentAuthorizationPolicySet(binding, now),
		afterResolve: cancel,
	}
	usecase, err := NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err != nil {
		t.Fatal(err)
	}
	usecase.now = func() time.Time { return now }

	err = usecase.Execute(ctx, binding, observation, version,
		binding.CallerRef, binding.PurposeCode, binding.RequestedContentLevel)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
}
