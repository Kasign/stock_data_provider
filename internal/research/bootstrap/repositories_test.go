package bootstrap

import (
	"context"
	"database/sql"
	"testing"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
)


type researchBootstrapNewsReaderFake struct {
	request newscontract.GetEvidenceRequest
	record  newscontract.ResearchEvidenceRecord
}

func (reader *researchBootstrapNewsReaderFake) Execute(
	_ context.Context,
	request newscontract.GetEvidenceRequest,
) (newscontract.ResearchEvidenceRecord, error) {
	reader.request = request
	return reader.record, nil
}

func TestNewsEvidenceQueryAdapterUsesNewsContractReader(t *testing.T) {
	record := newscontract.ResearchEvidenceRecord{NewsID: "news-1", VersionID: "version-1"}
	reader := &researchBootstrapNewsReaderFake{record: record}
	adapter := newsEvidenceQueryAdapter{reader: reader}
	request := newscontract.GetEvidenceRequest{NewsID: "news-1", VersionID: "version-1"}

	got, err := adapter.GetEvidence(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if got.NewsID != record.NewsID || got.VersionID != record.VersionID ||
		reader.request.NewsID != request.NewsID || reader.request.VersionID != request.VersionID {
		t.Fatalf("adapter did not preserve the News contract request/response: got=%+v request=%+v", got, reader.request)
	}

	var unavailable newsEvidenceQueryAdapter
	if _, err := unavailable.GetEvidence(context.Background(), request); err != newscontract.ErrEvidenceAuthorizationUnavailable {
		t.Fatalf("nil reader error = %v, want ErrEvidenceAuthorizationUnavailable", err)
	}
}

func TestNewRepositoriesRequiresDatabase(t *testing.T) {
	if _, err := NewRepositories(nil); err == nil {
		t.Fatal("Research repositories accepted a nil database")
	}
}

func TestNewServiceWithClaimsRequiresCompleteDependencies(t *testing.T) {
	if _, err := NewServiceWithClaims(nil, nil, ""); err == nil {
		t.Fatal("Research service accepted incomplete dependencies")
	}
}

func TestNewOutboxServiceRequiresDatabase(t *testing.T) {
	if _, err := NewOutboxService((*sql.DB)(nil)); err == nil {
		t.Fatal("Research Outbox accepted a typed nil database")
	}
}
