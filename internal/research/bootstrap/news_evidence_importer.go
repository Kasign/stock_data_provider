// Package bootstrap exposes Research-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"errors"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
)

// ErrInvalidEvidenceImport marks an invalid News→Research importer dependency or request.
var ErrInvalidEvidenceImport = errors.New("invalid Research evidence import")

// NewsEvidenceQuery 是 Research Bootstrap 接收的 News 单条授权读取 Port。
//
// Server 可传入 Run 绑定查询适配器；普通读取则由 Research Bootstrap 从 News Contract 适配。
type NewsEvidenceQuery interface {
	GetEvidence(context.Context, newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error)
}

// EvidenceImportRequest 是 Research Bootstrap 接收的跨模块导入命令。
// 调用方只提供可信 CallerRef、用途、PIT 截止点和 News 版本定位，不接触 Adapter 类型。
type EvidenceImportRequest struct {
	CallerRef             string
	PurposeCode           string
	RequestedContentLevel string
	SystemAsOf            time.Time
	// PublishedAtTo 限制新闻发布时间不晚于本次研究 TradeDate。
	PublishedAtTo *time.Time
	NewsID        string
	// VersionID is optional; empty means the PIT-visible version at the earlier of SystemAsOf and PublishedAtTo.
	VersionID string
	// IdempotencyKey 用于同一 Run/News 身份的导入重试复用 Evidence。
	IdempotencyKey string
}

// EvidenceImportResult is the stable, minimal result of importing News evidence.
type EvidenceImportResult struct {
	EvidenceID         string
	ContentFingerprint string
	PublishedAt        *time.Time
}

// EvidenceImporter 是 Research Bootstrap 对外提供的 News→Research 导入用例。
type EvidenceImporter interface {
	ImportEvidence(context.Context, EvidenceImportRequest) (EvidenceImportResult, error)
}

type newsEvidenceImporter struct {
	importer *researchnews.Importer
}

var _ EvidenceImporter = (*newsEvidenceImporter)(nil)

// NewEvidenceImporter 在 Research Bootstrap 内部组合 News Adapter 与 Research Application。
func NewEvidenceImporter(query NewsEvidenceQuery, research Service) (EvidenceImporter, error) {
	if query == nil || research == nil {
		return nil, ErrInvalidEvidenceImport
	}
	importer, err := researchnews.NewImporter(query, research)
	if err != nil {
		return nil, ErrInvalidEvidenceImport
	}
	return &newsEvidenceImporter{importer: importer}, nil
}

func (i *newsEvidenceImporter) ImportEvidence(ctx context.Context, request EvidenceImportRequest) (EvidenceImportResult, error) {
	if i == nil || i.importer == nil {
		return EvidenceImportResult{}, ErrInvalidEvidenceImport
	}
	record, err := i.importer.ImportEvidence(ctx, researchnews.ImportRequest{
		CallerRef: request.CallerRef, PurposeCode: request.PurposeCode,
		RequestedContentLevel: request.RequestedContentLevel, SystemAsOf: request.SystemAsOf,
		PublishedAtTo: request.PublishedAtTo,
		NewsID:        request.NewsID, VersionID: request.VersionID,
		IdempotencyKey: request.IdempotencyKey,
	})
	if errors.Is(err, researchnews.ErrInvalidRequest) {
		return EvidenceImportResult{}, ErrInvalidEvidenceImport
	}
	if err != nil {
		return EvidenceImportResult{}, err
	}
	return EvidenceImportResult{
		EvidenceID: record.EvidenceID, ContentFingerprint: record.ContentFingerprint,
		PublishedAt: cloneEvidenceImportTime(record.PublishedAt),
	}, nil
}

func cloneEvidenceImportTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
