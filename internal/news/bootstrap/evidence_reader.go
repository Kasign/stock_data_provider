package bootstrap

import (
	"errors"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
)

// NewResearchEvidenceReader assembles News's PIT Evidence reader.
// The returned Port hides the concrete Application service from Server consumers.
func NewResearchEvidenceReader(repository *Repository) (newscontract.EvidenceReader, error) {
	if repository == nil || repository.ports == nil {
		return nil, errors.New("News Evidence reader requires the News Repository")
	}
	authorizer, err := newsapp.NewEvaluateNewsEvidenceReadAuthorization(repository.ports)
	if err != nil {
		return nil, err
	}
	return newsapp.NewGetEvidence(repository.ports, repository.ports, authorizer)
}
