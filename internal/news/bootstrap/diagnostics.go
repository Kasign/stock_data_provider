package bootstrap

import (
	"errors"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdiagnostics "example.com/stock-analysis-flow/internal/news/diagnostics"
	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
)

// FeedSourceDiagnostics builds News-owned endpoint and collection-policy checks.
// SourceCatalog and its Application registrations remain private to News Bootstrap.
func FeedSourceDiagnostics(
	feedSources []newscontract.FeedSource,
	repository *Repository,
) ([]platformdiagnostics.Check, error) {
	if len(feedSources) == 0 {
		return nil, nil
	}
	if repository == nil || repository.ports == nil {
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
			newsdiagnostics.SourceCollectionPolicyCheck(catalog, repository.ports, registration.SourceID, registration.EndpointID, true),
		)
	}
	return checks, nil
}


// StorageChecks keeps News storage diagnostics behind the News Bootstrap boundary.
// Unsupported probes fail closed using the same diagnostics as an unavailable probe.
func StorageChecks(repository *Repository) []platformdiagnostics.Check {
	var probe newsdiagnostics.StorageProbe
	if repository != nil && repository.ports != nil {
		probe, _ = repository.ports.(newsdiagnostics.StorageProbe)
	}
	return newsdiagnostics.StorageChecks(probe)
}

// ObservationRetentionCheck exposes the News-owned retention backlog check without
// exporting its diagnostics probe interface through the cross-module Contract.
func ObservationRetentionCheck(repository *Repository) platformdiagnostics.Check {
	var probe newsdiagnostics.ObservationRetentionProbe
	if repository != nil && repository.ports != nil {
		probe, _ = repository.ports.(newsdiagnostics.ObservationRetentionProbe)
	}
	return newsdiagnostics.ObservationRetentionCheck(probe)
}

// ParserChecks returns deterministic News parser self-checks.
func ParserChecks() []platformdiagnostics.Check {
	return newsdiagnostics.ParserChecks()
}

// ProviderConfigChecks returns safe News Provider configuration checks.
func ProviderConfigChecks(config newsconfig.Config) []platformdiagnostics.Check {
	return newsdiagnostics.ProviderConfigChecks(config)
}
