package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

type currentAuthorizationPolicyResolverStub struct {
	set domain.CurrentAuthorizationPolicySet
	err error
	calls int
	afterResolve func()
	observation domain.Observation
	purposeCode string
	contentLevel domain.AuthorizationContentLevel
}
func (s *currentAuthorizationPolicyResolverStub) ResolveCurrentNewsAuthorizationPolicies(_ context.Context, observation domain.Observation, purpose string, level domain.AuthorizationContentLevel) (domain.CurrentAuthorizationPolicySet, error) {
	s.calls++
	s.observation, s.purposeCode, s.contentLevel = observation, purpose, level
	if s.afterResolve != nil { s.afterResolve() }
	return s.set, s.err
}
func authorizationObservation() domain.Observation {
	return domain.Observation{
		ID:"observation-1", NewsID:"news-1", SourceID:"source-1", SourcePolicyVersionID:"source-v1",
		EndpointID:"endpoint-1", EndpointPolicyVersionID:"endpoint-v1",
		ProviderOutputPolicyRef:"provider-1", ProviderOutputPolicyVersionID:"provider-v1",
	}
}
func allowedCurrentPolicySet(observation domain.Observation, now time.Time) domain.CurrentAuthorizationPolicySet {
	policies:=[]domain.CurrentAuthorizationPolicy{
		{PolicyType:domain.NewsPolicyTypeSource,PolicyRef:observation.SourceID,PolicyVersion:observation.SourcePolicyVersionID,Status:domain.AuthorizationApproved,Allows:true},
		{PolicyType:domain.NewsPolicyTypeEndpoint,PolicyRef:observation.EndpointID,PolicyVersion:observation.EndpointPolicyVersionID,Status:domain.AuthorizationApproved,Allows:true},
		{PolicyType:domain.NewsPolicyTypeProviderOutput,PolicyRef:observation.ProviderOutputPolicyRef,PolicyVersion:observation.ProviderOutputPolicyVersionID,Status:domain.AuthorizationApproved,Allows:true},
	}
	return domain.CurrentAuthorizationPolicySet{EvaluatedAt:now,Policies:policies}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesTransactionBoundCurrentPolicies(t *testing.T) {
	observation:=authorizationObservation()
	now:=time.Date(2026,11,9,10,0,0,0,time.UTC)
	usecase,err:=NewEvaluateNewsEvidenceReadAuthorization(&currentAuthorizationPolicyResolverStub{})
	if err!=nil { t.Fatal(err) }
	usecase.now=func()time.Time{return now}
	current:=allowedCurrentPolicySet(observation,now)
	if err:=usecase.ExecuteWithCurrentPolicies(context.Background(),observation,"research_analysis",domain.AuthorizationContentSummary,current);err!=nil {
		t.Fatalf("matching current policies rejected: %v",err)
	}
	current.Policies[0].Allows=false
	if err:=usecase.ExecuteWithCurrentPolicies(context.Background(),observation,"research_analysis",domain.AuthorizationContentSummary,current);!errors.Is(err,ErrNewsCurrentPolicyDenied) {
		t.Fatalf("denied current policy was accepted: %v",err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationUsesObservationPolicyVersions(t *testing.T) {
	observation:=authorizationObservation()
	now:=time.Date(2026,11,9,10,0,0,0,time.UTC)
	current:=allowedCurrentPolicySet(observation,now)
	usecase,err:=NewEvaluateNewsEvidenceReadAuthorization(&currentAuthorizationPolicyResolverStub{})
	if err!=nil { t.Fatal(err) }
	usecase.now=func()time.Time{return now}
	observation.EndpointPolicyVersionID="endpoint-v2"
	err=usecase.ExecuteWithCurrentPolicies(context.Background(),observation,"research_analysis",domain.AuthorizationContentSummary,current)
	if !errors.Is(err,ErrNewsCurrentPolicyDenied) {
		t.Fatalf("changed Observation policy version was not rejected: %v",err)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationResolvesCurrentPoliciesForPreflight(t *testing.T) {
	observation:=authorizationObservation()
	now:=time.Date(2026,11,9,10,0,0,0,time.UTC)
	resolver:=&currentAuthorizationPolicyResolverStub{set:allowedCurrentPolicySet(observation,now)}
	usecase,err:=NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err!=nil { t.Fatal(err) }
	usecase.now=func()time.Time{return now}
	if err:=usecase.Execute(context.Background(),observation,"research_analysis",domain.AuthorizationContentSummary);err!=nil {
		t.Fatalf("Execute() error: %v",err)
	}
	if resolver.calls!=1 || resolver.observation.ID!=observation.ID || resolver.purposeCode!="research_analysis" ||
		resolver.contentLevel!=domain.AuthorizationContentSummary {
		t.Fatalf("resolver received wrong request scope: %+v",resolver)
	}
}

func TestEvaluateNewsEvidenceReadAuthorizationFailsWhenCurrentPoliciesUnavailable(t *testing.T) {
	observation:=authorizationObservation()
	resolver:=&currentAuthorizationPolicyResolverStub{err:errors.New("policy storage unavailable")}
	usecase,err:=NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err!=nil { t.Fatal(err) }
	err=usecase.Execute(context.Background(),observation,"research_analysis",domain.AuthorizationContentSummary)
	if !errors.Is(err,ErrNewsCurrentPolicyUnavailable) { t.Fatalf("unexpected error: %v",err) }
}

func TestEvaluateNewsEvidenceReadAuthorizationStopsAfterContextCancellation(t *testing.T) {
	observation:=authorizationObservation()
	now:=time.Date(2026,11,9,10,0,0,0,time.UTC)
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	resolver:=&currentAuthorizationPolicyResolverStub{set:allowedCurrentPolicySet(observation,now),afterResolve:cancel}
	usecase,err:=NewEvaluateNewsEvidenceReadAuthorization(resolver)
	if err!=nil { t.Fatal(err) }
	usecase.now=func()time.Time{return now}
	if err:=usecase.Execute(ctx,observation,"research_analysis",domain.AuthorizationContentSummary);!errors.Is(err,context.Canceled) {
		t.Fatalf("expected canceled context, got %v",err)
	}
}
