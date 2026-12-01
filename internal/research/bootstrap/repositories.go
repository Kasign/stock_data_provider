// Package bootstrap exposes Research-owned persistence and Application assembly to the Root Server.
package bootstrap

import (
	"database/sql"
	"errors"
	"strings"

	"example.com/stock-analysis-flow/internal/research/application"
	"example.com/stock-analysis-flow/internal/research/storage"
)

// Repositories groups Research-owned persistence behind public Application ports.
type Repositories struct {
	Contexts application.ContextRepository
	Evidence application.EvidenceRepository
	Claims   application.ClaimRepository
}

// NewRepositories creates the Research-owned repositories over the Root-owned database.
func NewRepositories(db *sql.DB) (*Repositories, error) {
	if db == nil {
		return nil, errors.New("Research repositories require the shared SQL database")
	}
	contexts, err := storage.NewContextRepository(db, nil)
	if err != nil {
		return nil, err
	}
	evidence, err := storage.NewEvidenceRepository(db, nil)
	if err != nil {
		return nil, err
	}
	claims, err := storage.NewClaimRepository(db, nil)
	if err != nil {
		return nil, err
	}
	return &Repositories{Contexts: contexts, Evidence: evidence, Claims: claims}, nil
}

// NewServiceWithClaims assembles Research-owned repositories, Evidence authorization,
// and the Research Context authorization policy. callerRef must come from a trusted
// Principal supplied by the Root; the policy implementation remains inside Research.
func NewServiceWithClaims(
	repositories *Repositories,
	authorizer application.EvidenceAuthorizer,
	callerRef string,
) (*application.Service, error) {
	if repositories == nil || repositories.Contexts == nil || repositories.Evidence == nil ||
		repositories.Claims == nil || authorizer == nil ||
		callerRef == "" || callerRef != strings.TrimSpace(callerRef) {
		return nil, errors.New("Research Application dependencies are incomplete")
	}
	contextAuthorizer, err := application.NewEvidenceContextAuthorizer(callerRef, repositories.Evidence, authorizer)
	if err != nil {
		return nil, err
	}
	return application.NewServiceWithClaims(
		repositories.Contexts, repositories.Evidence, repositories.Claims,
		authorizer, nil, nil, contextAuthorizer,
	)
}

// NewOutboxService assembles the Research-owned Outbox Application service and SQL repository.
func NewOutboxService(db *sql.DB) (*application.OutboxService, error) {
	if db == nil {
		return nil, errors.New("Research Outbox requires the shared SQL database")
	}
	repository, err := storage.NewOutboxRepository(db)
	if err != nil {
		return nil, err
	}
	return application.NewOutboxService(repository)
}
