package bootstrap

import (
	"database/sql"
	"errors"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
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

// Repository 是 News Bootstrap 内部持久化 Port 组合的不透明句柄。
// 跨模块调用方只能传递该句柄，不能访问底层 Application Port。
type Repository struct {
	ports repositoryPorts
}

var _ repositoryPorts = (*newsstorage.MySQLRepository)(nil)

// NewRepository 创建由 News Bootstrap 持有的持久化句柄。
func NewRepository(db *sql.DB) (*Repository, error) {
	if db == nil {
		return nil, errors.New("News Repository requires a SQL database")
	}
	adapter, err := newsstorage.NewMySQLRepository(db)
	if err != nil {
		return nil, err
	}
	return &Repository{ports: adapter}, nil
}

// newRepositoryForTest 仅供 News Bootstrap 包内测试注入替身。
func newRepositoryForTest(ports repositoryPorts) *Repository {
	if ports == nil {
		return nil
	}
	return &Repository{ports: ports}
}
