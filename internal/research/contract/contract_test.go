package contract

import (
	"testing"

	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
)

func TestAuthorizerConstructorAliasMatchesAuthority(t *testing.T) {
	if NewAuthorizer == nil {
		t.Fatal("authorizer constructor alias must be non-nil")
	}
	var authorizer *Authorizer
	var _ *researchnews.Authorizer = authorizer
}
