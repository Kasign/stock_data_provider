package bootstrap

import (
	"context"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/storage"
)

type resultRepository interface {
	result.Repository
	GetRecord(context.Context, string) (result.Record, error)
}

var _ resultRepository = (*storage.MySQLRepository)(nil)

// NewGetResult 组装 Researchflow 使用的 Quant 结果读取用例。
func (c *ResearchflowCapabilities) NewGetResult(
	associations contract.ResultAssociationVerifier,
	principals contract.PrincipalResolver,
	now func() time.Time,
) (contract.GetResult, error) {
	if c == nil || c.db == nil || c.repository == nil || associations == nil || principals == nil || now == nil {
		return nil, application.ErrInvalidGetResultRequest
	}
	reader, err := storage.NewMySQLResultReader(c.repository, associations)
	if err != nil {
		return nil, err
	}
	auditor, err := storage.NewMySQLAccessAuditor(c.db)
	if err != nil {
		return nil, err
	}
	return application.NewGetResult(reader, principals, auditor, now)
}
