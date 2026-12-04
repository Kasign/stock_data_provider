// Package bootstrap exposes the stable News-to-Research Evidence import capability.
package bootstrap

import (
	"context"
	"errors"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
)

// EvidenceImportRequest is the minimal input required to import one News version.
var ErrEvidenceImporterUnavailable = errors.New("Research Evidence Importer is not configured")

// EvidenceImportRequest is the minimal input required to import one News version.
type EvidenceImportRequest struct {
	CallerRef             string
	PurposeCode           string
	RequestedContentLevel string
	SystemAsOf            time.Time
	NewsID                string
	VersionID             string
}

// EvidenceImportResult exposes only the import receipt fields required by consumers.
type EvidenceImportResult struct {
	EvidenceID         string
	ContentFingerprint string
	AvailableAt        *time.Time
	AuthorizationRef   string
}

// EvidenceImporter is the Research-owned cross-module capability for importing News evidence.
type EvidenceImporter interface {
	ImportEvidence(context.Context, EvidenceImportRequest) (EvidenceImportResult, error)
}

type newsEvidenceImporter struct {
	adapter *researchnews.Importer
}

// NewEvidenceImporter assembles the News adapter inside Research and returns only its Bootstrap contract.
func NewEvidenceImporter(query newscontract.ResearchEvidenceQuery, service Service) (EvidenceImporter, error) {
	if query == nil || service == nil {
		return nil, ErrEvidenceImporterUnavailable
	}
	adapter, err := researchnews.NewImporter(query, service)
	if err != nil {
		return nil, err
	}
	return &newsEvidenceImporter{adapter: adapter}, nil
}

func (i *newsEvidenceImporter) ImportEvidence(ctx context.Context, request EvidenceImportRequest) (EvidenceImportResult, error) {
	if i == nil || i.adapter == nil {
		return EvidenceImportResult{}, ErrEvidenceImporterUnavailable
	}
	record, err := i.adapter.ImportEvidence(ctx, researchnews.ImportRequest{
		CallerRef: request.CallerRef, PurposeCode: request.PurposeCode,
		RequestedContentLevel: request.RequestedContentLevel, SystemAsOf: request.SystemAsOf,
		NewsID: request.NewsID, VersionID: request.VersionID,
	})
	if err != nil {
		return EvidenceImportResult{}, err
	}
	var availableAt *time.Time
	if record.AvailableAt != nil {
		value := record.AvailableAt.UTC()
		availableAt = &value
	}
	return EvidenceImportResult{
		EvidenceID: record.EvidenceID, ContentFingerprint: record.ContentFingerprint,
		AvailableAt: availableAt, AuthorizationRef: record.AuthorizationRef,
	}, nil
}

var _ EvidenceImporter = (*newsEvidenceImporter)(nil)
