package bootstrap

import (
	"context"
	"errors"
	"testing"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

func TestSearchCandidateIngestFailureCodePreservesUnderlyingReason(t *testing.T) {
	for _, test := range []struct {
		name        string
		observation newsdomain.Observation
		err         error
		want        string
	}{
		{name: "policy unavailable", err: newsapp.ErrProviderOutputPolicyUnavailable, want: "provider_output_policy_unavailable"},
		{name: "policy denied", err: errors.Join(newsapp.ErrIdentityTransaction, newsapp.ErrProviderOutputPolicyDenied), want: "provider_output_policy_denied"},
		{name: "invalid search URL", err: errors.New("news.search_url.non_public_host"), want: "news.search_url.non_public_host"},
		{name: "transaction failure", err: errors.Join(newsapp.ErrIdentityTransaction, errors.New("database unavailable")), want: "news_identity_transaction_failed"},
		{name: "cancelled", err: context.Canceled, want: "context_cancelled"},
		{name: "identity conflict observation", observation: newsdomain.Observation{ReasonCode: "news.identity.multiple_items"}, want: "news.identity.multiple_items"},
		{name: "unknown failure", err: errors.New("unexpected failure"), want: "candidate_ingest_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := searchCandidateIngestFailureCode(test.observation, test.err); got != test.want {
				t.Fatalf("failure code = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRecordSearchCandidateIngestFailureKeepsFirstReason(t *testing.T) {
	result := SearchCandidateIngestResult{}
	provider := SearchProviderIngestResult{}
	recordSearchCandidateIngestFailure(&result, &provider, "provider_output_policy_denied")
	recordSearchCandidateIngestFailure(&result, &provider, "news_identity_transaction_failed")
	if result.Failed != 2 || provider.Failed != 2 ||
		result.FailureCode != "provider_output_policy_denied" ||
		provider.FailureCode != "provider_output_policy_denied" {
		t.Fatalf("failure aggregation lost the first cause: result=%+v provider=%+v", result, provider)
	}
}
