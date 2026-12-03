package bootstrap

import (
	"errors"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsdiagnostics "example.com/stock-analysis-flow/internal/news/diagnostics"
	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
)

// FeedSourceDiagnostics builds News-owned endpoint and collection-policy checks.
// SourceCatalog and its Application registrations remain private to News Bootstrap.
func FeedSourceDiagnostics(
	feedSources []newscontract.FeedSource,
	repository newscontract.DiagnosticsRepository,
) ([]platformdiagnostics.Check, error) {
	if len(feedSources) == 0 {
		return nil, nil
	}
	if repository == nil {
		return nil, errors.New("News Feed diagnostics require the News Repository")
	}
	catalog, registrations, err := newFeedSourceCatalog(feedSources)
	if err != nil {
		return nil, err
	}
	checks := make([]platformdiagnostics.Check, 0, len(registrations)*2)
	for _, registration := range registrations {
		checks = append(checks,
			newsdiagnostics.SourceEndpointCheck(catalog, registration.SourceID, registration.EndpointID, true),
			newsdiagnostics.SourceCollectionPolicyCheck(catalog, repository, registration.SourceID, registration.EndpointID, true),
		)
	}
	return checks, nil
}
