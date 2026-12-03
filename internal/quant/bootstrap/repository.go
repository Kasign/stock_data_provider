package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/storage"
)

var _ contract.ResultRepository = (*storage.MySQLRepository)(nil)

func NewResultRepository(db *sql.DB) (contract.ResultRepository, error) {
	return storage.NewMySQLRepository(db)
}

// NewResultAccessPolicyManager assembles Quant's Owner policy use case with its
// Quant-owned MySQL store. Server owns authentication and passes only the trusted Owner identity.
func NewResultAccessPolicyManager(db *sql.DB) (contract.ResultAccessPolicyManager, error) {
	store, err := storage.NewMySQLResultAccessPolicyStore(db)
	if err != nil {
		return nil, err
	}
	return application.NewResultAccessPolicyManager(store)
}

// NewAuthorizedResultReader assembles the Quant-owned current-policy guard, immutable record reader,
// access auditor and Application use case. Run association and trusted principal resolution are
// supplied by the Root composition because they belong to Researchflow and Server respectively.
func NewAuthorizedResultReader(
	db *sql.DB,
	repository contract.ResultRepository,
	associations contract.ResultAssociationVerifier,
	principals contract.PrincipalResolver,
	now func() time.Time,
) (*contract.GetResult, error) {
	if db == nil || repository == nil || associations == nil || principals == nil || now == nil {
		return nil, application.ErrInvalidGetResultRequest
	}
	records, ok := repository.(interface {
		GetRecord(context.Context, string) (result.Record, error)
	})
	if !ok {
		return nil, errors.New("Quant Result Repository does not provide immutable record reads")
	}
	policyGuard, err := storage.NewMySQLResultAccessPolicyStore(db)
	if err != nil {
		return nil, err
	}
	auditor, err := storage.NewMySQLAccessAuditor(db)
	if err != nil {
		return nil, err
	}
	authorizedReader, err := storage.NewMySQLAuthorizedResultReader(policyGuard, records, associations)
	if err != nil {
		return nil, err
	}
	return application.NewGetResult(authorizedReader, principals, auditor, now)
}
