package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
)

func TestMySQLResultReaderReadsRunAssociatedRecordWithoutPolicySetup(t *testing.T) {
	db := openQuantIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	record := quantStorageRecord(t, `{"direction":"up","strength":0.7}`)
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM quant_results WHERE result_id = ?", record.Manifest.ResultID)
	})

	association := &resultAssociationVerifierStub{}
	reader, err := NewMySQLResultReader(repository, association)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	got, err := reader.ReadForRun(ctx, "run:researchflow:quant-result-reader-test", record.Manifest.ResultID)
	if err != nil {
		t.Fatalf("ReadForRun() error = %v", err)
	}
	if got.Manifest.ResultID != record.Manifest.ResultID || association.calls != 1 ||
		association.runRef != "run:researchflow:quant-result-reader-test" ||
		association.resultID != record.Manifest.ResultID {
		t.Fatalf("Run association was not checked before returning the result: %+v", got)
	}

	association.err = errors.New("Researchflow association storage unavailable")
	if _, err := reader.ReadForRun(ctx, "run:researchflow:quant-result-reader-test", record.Manifest.ResultID); !errors.Is(err, quantapplication.ErrAuthorizationUnavailable) {
		t.Fatalf("association storage failure = %v", err)
	}
}
