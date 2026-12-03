package bootstrap

import (
	"errors"

	newsplatform "example.com/stock-analysis-flow/internal/news/adapters/platform"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
)

func newResearchEvidenceReader(repository newscontract.Repository) (*newsapp.GetEvidence, error) {
	if repository == nil {
		return nil, errors.New("News Evidence reader requires the News Repository")
	}
	authorizer, err := newsapp.NewEvaluateNewsEvidenceReadAuthorization(
		newsplatform.NewAuthorizationFingerprintVerifier(), repository,
	)
	if err != nil {
		return nil, err
	}
	return newsapp.NewGetEvidence(repository, repository, authorizer)
}
