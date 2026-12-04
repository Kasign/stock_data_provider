package bootstrap

import (
	"context"
	"database/sql"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/storage"
)

// resultRepository is Quant-owned persistence. Neither the Repository interface nor
// its concrete MySQL adapter crosses the Bootstrap boundary.
type resultRepository interface {
	result.Repository
	GetRecord(context.Context, string) (result.Record, error)
}

var _ resultRepository = (*storage.MySQLRepository)(nil)

// NewResultAccessPolicyManager assembles Quant's Owner policy use case with its
// Quant-owned MySQL store. Server owns authentication and passes only the trusted Owner identity.
func NewResultAccessPolicyManager(db *sql.DB) (contract.ResultAccessPolicyManager, error) {
	store, err := storage.NewMySQLResultAccessPolicyStore(db)
	if err != nil {
		return nil, err
	}
	return application.NewResultAccessPolicyManager(store)
}

// NewAuthorizedResultReader creates the authorized result read use case from the
// repository privately owned by this Quant Researchflow capability set.
func (c *ResearchflowCapabilities) NewAuthorizedResultReader(
	associations contract.ResultAssociationVerifier,
	principals contract.PrincipalResolver,
	now func() time.Time,
) (contract.GetResult, error) {
	if c == nil || c.db == nil || c.repository == nil ||
		associations == nil || principals == nil || now == nil {
		return nil, application.ErrInvalidGetResultRequest
	}
	policyGuard, err := storage.NewMySQLResultAccessPolicyStore(c.db)
	if err != nil {
		return nil, err
	}
	auditor, err := storage.NewMySQLAccessAuditor(c.db)
	if err != nil {
		return nil, err
	}
	authorizedReader, err := storage.NewMySQLAuthorizedResultReader(policyGuard, c.repository, associations)
	if err != nil {
		return nil, err
	}
	return application.NewGetResult(authorizedReader, principals, auditor, now)
}
