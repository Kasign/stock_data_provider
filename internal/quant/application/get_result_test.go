package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type fixedPrincipal struct {
	principal Principal
	err       error
}

func (p fixedPrincipal) Resolve(context.Context) (Principal, error) { return p.principal, p.err }

type fixedAuditor struct {
	events []AccessAuditEvent
	err    error
}

func (a *fixedAuditor) RecordResultAccess(_ context.Context, event AccessAuditEvent) error {
	a.events = append(a.events, event)
	return a.err
}

type fixedReader struct {
	record result.Record
	err    error
	runRef string
	id     string
	calls  int
}

func (r *fixedReader) ReadForRun(_ context.Context, runRef, resultID string) (result.Record, error) {
	r.calls++
	r.runRef, r.id = runRef, resultID
	return r.record, r.err
}

func getResultFixture(t *testing.T, now time.Time) result.Record {
	t.Helper()
	payload := json.RawMessage(`{"decision_id":"risk-decision-001","status":"unknown","rule_set_version":"1.0.0","evaluated_at":"2026-11-09T01:00:00Z","system_as_of":"2026-11-09T01:00:00Z","reasons":[{"code":"INPUT_QUALITY_UNKNOWN","severity":"block","status":"unknown","safe_message":"输入质量无法确认","evidence_refs":["evidence:quality:001"]}],"input_refs":["quant_result:001"]}`)
	stored, err := manifest.BuildWithPayload(manifest.Input{
		ResultType: "risk", Scope: "stock", SecurityID: "600000.SH", Period: "1d",
		QualityStatus: "unknown", ResultStatus: "insufficient_data", SchemaVersion: "1.0.0",
		PayloadSchemaVersion: "1.0.0", AlgorithmVersion: "1.0.0",
		ParameterFingerprint: "sha256:parameters", SystemAsOf: now.Add(-time.Hour),
		InputSnapshotRefs: []string{"snapshot:001"},
	}, payload)
	if err != nil {
		t.Fatal(err)
	}
	return result.Record{Manifest: stored, Payload: payload}
}

func newGetResult(t *testing.T, reader *fixedReader, principal string, auditor *fixedAuditor, now time.Time) *GetResult {
	t.Helper()
	usecase, err := NewGetResult(reader, fixedPrincipal{principal: Principal{SubjectRef: principal}}, auditor, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return usecase
}

func TestGetResultReturnsValidatedRunAssociatedEnvelope(t *testing.T) {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	record := getResultFixture(t, now)
	reader, auditor := &fixedReader{record: record}, &fixedAuditor{}
	usecase := newGetResult(t, reader, quantResearchflowPrincipal, auditor, now)
	got, err := usecase.Execute(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got.ResultID != record.Manifest.ResultID || got.AuthorizationRef != "researchflow:run:researchflow:001" || got.ResultType != "risk" {
		t.Fatalf("unexpected result envelope: %+v", got)
	}
	if reader.calls != 1 || reader.runRef != "run:researchflow:001" || reader.id != record.Manifest.ResultID {
		t.Fatalf("Run/result association was not passed to reader: %+v", reader)
	}
	if len(auditor.events) != 1 || auditor.events[0].Decision != "allowed" ||
		auditor.events[0].ReasonCode != "result_read" || auditor.events[0].RunRef != reader.runRef {
		t.Fatalf("successful read diagnostic mismatch: %+v", auditor.events)
	}
}

func TestGetResultRejectsUnexpectedInternalCaller(t *testing.T) {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	record := getResultFixture(t, now)
	reader, auditor := &fixedReader{record: record}, &fixedAuditor{}
	usecase := newGetResult(t, reader, "service:other", auditor, now)
	got, err := usecase.Execute(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if !errors.Is(err, ErrResultUnavailable) || got.ResultID != "" || reader.calls != 0 {
		t.Fatalf("unexpected caller read result: envelope=%+v err=%v calls=%d", got, err, reader.calls)
	}
	if len(auditor.events) != 1 || auditor.events[0].ReasonCode != "unexpected_internal_caller" {
		t.Fatalf("unexpected caller diagnostic missing: %+v", auditor.events)
	}
}

func TestGetResultRejectsUnassociatedResultAndPreservesReason(t *testing.T) {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	record := getResultFixture(t, now)
	reader, auditor := &fixedReader{err: ErrResultAssociationNotFound}, &fixedAuditor{}
	usecase := newGetResult(t, reader, quantResearchflowPrincipal, auditor, now)
	got, err := usecase.Execute(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if !errors.Is(err, ErrResultUnavailable) || !errors.Is(err, ErrResultAssociationNotFound) || got.ResultID != "" {
		t.Fatalf("unassociated result was not rejected with its cause: envelope=%+v err=%v", got, err)
	}
	if len(auditor.events) != 1 || auditor.events[0].Decision != "denied" ||
		auditor.events[0].ReasonCode != "result_not_associated_with_run" {
		t.Fatalf("association failure diagnostic mismatch: %+v", auditor.events)
	}
}

func TestGetResultRejectsTamperedRecordAndDoesNotBlockOnAuditFailure(t *testing.T) {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	record := getResultFixture(t, now)
	record.Payload = json.RawMessage(`{"tampered":true}`)
	reader, auditor := &fixedReader{record: record}, &fixedAuditor{}
	usecase := newGetResult(t, reader, quantResearchflowPrincipal, auditor, now)
	got, err := usecase.Execute(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if !errors.Is(err, ErrInvalidStoredRecord) || got.ResultID != "" {
		t.Fatalf("tampered result escaped: envelope=%+v err=%v", got, err)
	}
	auditor.err = errors.New("audit unavailable")
	record = getResultFixture(t, now)
	reader.record = record
	got, err = usecase.Execute(context.Background(), "run:researchflow:001", record.Manifest.ResultID)
	if err != nil || got.ResultID != record.Manifest.ResultID {
		t.Fatalf("diagnostic write failure blocked result read: envelope=%+v err=%v", got, err)
	}
}

func TestGetResultRejectsInvalidRunOrResultID(t *testing.T) {
	now := time.Date(2026, 11, 9, 2, 0, 0, 0, time.UTC)
	record := getResultFixture(t, now)
	reader, auditor := &fixedReader{record: record}, &fixedAuditor{}
	usecase := newGetResult(t, reader, quantResearchflowPrincipal, auditor, now)
	for _, input := range [][2]string{
		{"", record.Manifest.ResultID},
		{" run:researchflow:001", record.Manifest.ResultID},
		{"run:researchflow:001", "not-a-result"},
	} {
		if got, err := usecase.Execute(context.Background(), input[0], input[1]); !errors.Is(err, ErrInvalidGetResultRequest) || got.ResultID != "" {
			t.Fatalf("invalid request accepted: %+v %v", got, err)
		}
	}
	if reader.calls != 0 || len(auditor.events) != 0 {
		t.Fatalf("invalid request reached dependencies: reads=%d audits=%d", reader.calls, len(auditor.events))
	}
}
