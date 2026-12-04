// Package bootstrap exposes Research-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
	"example.com/stock-analysis-flow/internal/research/application"
)

// EvidenceImportRequest 是 Research Bootstrap 接收的跨模块导入命令。
// 调用方只提供可信 CallerRef、用途、PIT 截止点和 News 版本定位，不接触 Adapter 类型。
type EvidenceImportRequest struct {
	CallerRef             string
	PurposeCode           string
	RequestedContentLevel string
	SystemAsOf            time.Time
	NewsID                string
	VersionID             string
}

// EvidenceImporter 是 Research Bootstrap 对外提供的 News→Research 导入用例。
type EvidenceImporter interface {
	ImportEvidence(context.Context, EvidenceImportRequest) (application.EvidenceRecord, error)
}

type newsEvidenceImporter struct {
	importer *researchnews.Importer
}

var _ EvidenceImporter = (*newsEvidenceImporter)(nil)

// NewEvidenceImporter 在 Research Bootstrap 内部组合 News Adapter 与 Research Application。
func NewEvidenceImporter(query newscontract.ResearchEvidenceQuery, research Service) (EvidenceImporter, error) {
	if research == nil {
		return nil, researchnews.ErrInvalidRequest
	}
	importer, err := researchnews.NewImporter(query, research)
	if err != nil {
		return nil, err
	}
	return &newsEvidenceImporter{importer: importer}, nil
}

func (i *newsEvidenceImporter) ImportEvidence(ctx context.Context, request EvidenceImportRequest) (application.EvidenceRecord, error) {
	if i == nil || i.importer == nil {
		return application.EvidenceRecord{}, researchnews.ErrInvalidRequest
	}
	return i.importer.ImportEvidence(ctx, researchnews.ImportRequest{
		CallerRef: request.CallerRef, PurposeCode: request.PurposeCode,
		RequestedContentLevel: request.RequestedContentLevel, SystemAsOf: request.SystemAsOf,
		NewsID: request.NewsID, VersionID: request.VersionID,
	})
}
