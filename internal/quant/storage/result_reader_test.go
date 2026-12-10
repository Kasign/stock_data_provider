package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type resultRecordReaderStub struct {
	record result.Record
	err    error
	calls  int
}

func (stub *resultRecordReaderStub) GetRecord(_ context.Context, _ string) (result.Record, error) {
	stub.calls++
	return stub.record, stub.err
}

type resultAssociationVerifierStub struct {
	err      error
	calls    int
	runRef   string
	resultID string
}

func (stub *resultAssociationVerifierStub) VerifyResultAssociation(_ context.Context, runRef, resultID string) error {
	stub.calls++
	stub.runRef, stub.resultID = runRef, resultID
	return stub.err
}

func resultReaderFixture(t *testing.T) result.Record {
	t.Helper()
	now := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	payload := json.RawMessage(`{"direction":"up","strength":0.7}`)
	stored, err := manifest.BuildWithPayload(manifest.Input{
		ResultType: "trend", Scope: "stock", SecurityID: "600000.SH", Period: "1d",
		QualityStatus: "valid", ResultStatus: "available", SchemaVersion: "1.0.0",
		PayloadSchemaVersion: "1.0.0", AlgorithmVersion: "1.0.0",
		ParameterFingerprint: "sha256:parameters", SystemAsOf: now.Add(-time.Minute),
		InputSnapshotRefs: []string{"snapshot:001"},
	}, payload)
	if err != nil {
		t.Fatal(err)
	}
	return result.Record{Manifest: stored, Payload: payload}
}

func TestMySQLResultReaderReadsOnlyTheRequestedRunAssociation(t *testing.T) {
	record := resultReaderFixture(t)
	records := &resultRecordReaderStub{record: record}
	association := &resultAssociationVerifierStub{}
	reader, err := NewMySQLResultReader(records, association)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reader.ReadForRun(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if err != nil {
		t.Fatalf("ReadForRun() error = %v", err)
	}
	if got.Manifest.ResultID != record.Manifest.ResultID || association.calls != 1 ||
		association.runRef != "run:researchflow:001" || association.resultID != record.Manifest.ResultID ||
		records.calls != 1 {
		t.Fatalf("result read was not bound to its Run association: %+v", got)
	}
}

func TestMySQLResultReaderRejectsMissingAssociationBeforeReadingRecord(t *testing.T) {
	record := resultReaderFixture(t)
	records := &resultRecordReaderStub{record: record}
	association := &resultAssociationVerifierStub{err: quantapplication.ErrResultAssociationNotFound}
	reader, err := NewMySQLResultReader(records, association)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.ReadForRun(context.Background(), "run:researchflow:other", record.Manifest.ResultID); !errors.Is(err, quantapplication.ErrResultAssociationNotFound) {
		t.Fatalf("unassociated result error = %v", err)
	}
	if records.calls != 0 {
		t.Fatalf("Quant result was read before Run association passed: %d", records.calls)
	}
}

func TestMySQLResultReaderPreservesAssociationAndRecordFailures(t *testing.T) {
	record := resultReaderFixture(t)
	for _, tc := range []struct {
		name           string
		associationErr error
		recordErr      error
		mutateRecord   bool
		want            error
	}{
		{name: "association storage unavailable", associationErr: errors.New("Researchflow storage unavailable"), want: quantapplication.ErrAuthorizationUnavailable},
		{name: "result storage unavailable", recordErr: errors.New("MariaDB unavailable"), want: quantapplication.ErrAuthorizationUnavailable},
		{name: "corrupt result payload", mutateRecord: true, want: quantapplication.ErrInvalidStoredRecord},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := record
			if tc.mutateRecord {
				value.Payload = json.RawMessage(`{"tampered":true}`)
			}
			records := &resultRecordReaderStub{record: value, err: tc.recordErr}
			reader, err := NewMySQLResultReader(records, &resultAssociationVerifierStub{err: tc.associationErr})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := reader.ReadForRun(context.Background(), "run:researchflow:001", record.Manifest.ResultID); !errors.Is(err, tc.want) {
				t.Fatalf("ReadForRun() error = %v, want %v", err, tc.want)
			}
		})
	}
}
