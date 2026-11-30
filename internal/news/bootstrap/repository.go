package bootstrap

import (
	"database/sql"
	"errors"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdiagnostics "example.com/stock-analysis-flow/internal/news/diagnostics"
)

// Repository is the set of News Application and operational ports consumed by Root composition.
// The concrete SQL adapter remains owned by News Bootstrap and is never exposed to Server.
type Repository interface {
	newsapp.IdentityRepository
	newsapp.EvidencePITRepository
	newsapp.AuthorizationSnapshotRepository
	newsapp.EvidenceAtomicContentRepository
	newsapp.CurrentNewsAuthorizationPolicyResolver
	newsapp.CurrentSourceCollectionPolicyResolver
	newsapp.AvailabilityEvidenceWriteTransaction
	newsapp.AvailabilityDecisionStore
	newsapp.AvailabilityEvidenceBindingResolver
	newsapp.ObservationRetentionRepository
	newsapp.EvidenceSnapshotRepository
	newsapp.EvidenceSnapshotRetentionRepository
	newsapp.NewsPolicyVersionWriter
	newsapp.ConditionalNewsPolicyVersionWriter
	newsdiagnostics.StorageProbe
	newsdiagnostics.ObservationRetentionProbe
}

var _ Repository = (*newsstorage.MySQLRepository)(nil)

// NewRepository creates the News-owned SQL adapter over the borrowed Root database pool.
func NewRepository(db *sql.DB) (Repository, error) {
	if db == nil {
		return nil, errors.New("News Repository requires a SQL database")
	}
	return newsstorage.NewMySQLRepository(db)
}
