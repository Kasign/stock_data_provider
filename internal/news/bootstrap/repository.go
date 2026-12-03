package bootstrap

import (
 "database/sql"
 "errors"
 newsapp "example.com/stock-analysis-flow/internal/news/app"
 newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
)

type repositoryPorts interface {
 newsapp.IdentityRepository
 newsapp.EvidencePITRepository
 newsapp.AuthorizationSnapshotRepository
 newsapp.EvidenceAtomicContentRepository
 newsapp.CurrentNewsAuthorizationPolicyResolver
 newsapp.CurrentSourceCollectionPolicyResolver
 newsapp.AvailabilityDecisionStore
 newsapp.AvailabilityEvidenceBindingResolver
 newsapp.ObservationRetentionRepository
 newsapp.EvidenceSnapshotRetentionRepository
 newsapp.EvidenceSnapshotRepository
 newsapp.NewsPolicyVersionWriter
 newsapp.ConditionalNewsPolicyVersionWriter
}

type Repository struct { ports repositoryPorts }

var _ repositoryPorts = (*newsstorage.MySQLRepository)(nil)

func NewRepository(db *sql.DB) (*Repository, error) {
 if db == nil { return nil, errors.New("News Repository requires a SQL database") }
 adapter, err := newsstorage.NewMySQLRepository(db)
 if err != nil { return nil, err }
 return &Repository{ports: adapter}, nil
}

func newRepositoryForTest(ports repositoryPorts) *Repository {
 if ports == nil { return nil }
 return &Repository{ports: ports}
}
