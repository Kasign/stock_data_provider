// Package bootstrap exposes Research-owned startup contracts to the Root Server.
package bootstrap

import (
	"context"
	"errors"
	"time"

	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
)

// ErrInvalidEvidenceImport marks an invalid News→Research importer dependency or request.
var ErrInvalidEvidenceImport = errors.New("invalid Research evidence import")

// EvidenceImportRequest 是 Research Bootstrap 接收的跨模块导入命令。
// 调用方只提供可信 CallerRef、用途、PIT 截止点和 News 版本定位，不接触 Adapter 类型。
type EvidenceImportRequest struct {
	CallerRef             string
	PurposeCode           string
	RequestedContentLevel string
	SystemAsOf            time.Time
	NewsID                string
	// VersionID is optional; empty means the PIT-visible version at SystemAsOf.
	VersionID string
	// AvailabilityMode mirrors the News read mode: empty is strict, "degraded"
	// imports Evidence whose availability time News cannot verify.
	AvailabilityMode string
	// IdempotencyKey 用于同一 Run/News 身份的导入重试复用 Evidence。
	IdempotencyKey string
}

// EvidenceImportResult is the stable, minimal result of importing News evidence.
type EvidenceImportResult struct {
	EvidenceID         string
	ContentFingerprint string
	AvailableAt        *time.Time
	AuthorizationRef   string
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
func NewEvidenceImporter(query researchnews.EvidenceQuery, research Service) (EvidenceImporter, error) {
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
		NewsID: request.NewsID, VersionID: request.VersionID,
		AvailabilityMode: request.AvailabilityMode, IdempotencyKey: request.IdempotencyKey,
	})
	if errors.Is(err, researchnews.ErrInvalidRequest) {
		return EvidenceImportResult{}, ErrInvalidEvidenceImport
	}
	if err != nil {
		return EvidenceImportResult{}, err
	}
	return EvidenceImportResult{
		EvidenceID: record.EvidenceID, ContentFingerprint: record.ContentFingerprint,
		AvailableAt: cloneEvidenceImportTime(record.AvailableAt), AuthorizationRef: record.AuthorizationRef,
	}, nil
}

func cloneEvidenceImportTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
