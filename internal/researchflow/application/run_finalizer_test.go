package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

type runFinalizerStoreFake struct {
	snapshot  DeadlineFinalizationSnapshot
	record    RunFinalizationRecord
	finalized bool
	err       error
}

func (f *runFinalizerStoreFake) LoadRunFinalizationSnapshot(context.Context, string) (DeadlineFinalizationSnapshot, error) {
	return f.snapshot, nil
}

func (f *runFinalizerStoreFake) FinalizeRunResult(_ context.Context, r RunFinalizationRecord) (bool, error) {
	f.record = r
	return f.finalized, f.err
}

type runFinalizerClockFake struct {
	now time.Time
	err error
}

func (f runFinalizerClockFake) NowUTC(context.Context) (time.Time, error) {
	return f.now, f.err
}

type runFinalizerSequenceClockFake struct {
	values []time.Time
	calls  int
}

func (f *runFinalizerSequenceClockFake) NowUTC(context.Context) (time.Time, error) {
	if len(f.values) == 0 {
		return time.Time{}, errors.New("no database clock values configured")
	}
	index := f.calls
	if index >= len(f.values) {
		index = len(f.values) - 1
	}
	f.calls++
	return f.values[index], nil
}

type runFinalizerIDsFake struct{ n int }

func (f *runFinalizerIDsFake) NewRef(_ context.Context, kind string) (string, error) {
	f.n++
	return kind + "-" + string(rune('0'+f.n)), nil
}

type runFinalizerProjectorFake struct {
	projection         *RunResultProjection
	err                error
	request            RunResultProjectionRequest
	contextDeadline    time.Time
	hasContextDeadline bool
}

func (f *runFinalizerProjectorFake) ProjectRunResult(ctx context.Context, request RunResultProjectionRequest) (*RunResultProjection, error) {
	f.request = request
	f.contextDeadline, f.hasContextDeadline = ctx.Deadline()
	return f.projection, f.err
}

func validRunFinalizationSnapshot() DeadlineFinalizationSnapshot {
	return DeadlineFinalizationSnapshot{
		Run:                 domain.Run{Ref: "run-normal", Status: domain.RunRunning, Version: 4, SystemAsOf: time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC), DeadlineAt: time.Now().UTC().Add(time.Hour)},
		Stages:              []domain.Stage{{Ref: "stage-1", RunRef: "run-normal", Code: "required", Required: true, Status: domain.StageSucceeded}},
		Attempts:            []domain.Attempt{{Ref: "attempt-1", StageRef: "stage-1", Number: 1, Status: domain.AttemptSucceeded}},
		PropagationPolicies: map[string]template.PropagationPolicy{"required": {}},
	}
}

func assertFinalizerDiagnosticReport(t *testing.T, record RunFinalizationRecord, expectedStatus domain.RunStatus) {
	t.Helper()
	if record.ResultRef == "" || record.ResultSchemaVersion != "2.5.0" || len(record.ResultPayload) == 0 {
		t.Fatalf("terminal finalization must persist RunResult identity and payload: %+v", record)
	}
	var payload struct {
		SchemaVersion    string           `json:"schema_version"`
		RunRef           string           `json:"run_ref"`
		ReportStatus     string           `json:"report_status"`
		RunStatus        domain.RunStatus `json:"run_status"`
		ReportDiagnostic struct {
			ReasonCode string `json:"reason_code"`
			Message    string `json:"message"`
		} `json:"report_diagnostic"`
		ResultSummary json.RawMessage `json:"result_summary"`
	}
	if err := json.Unmarshal(record.ResultPayload, &payload); err != nil {
		t.Fatalf("decode diagnostic RunResult: %v", err)
	}
	if payload.SchemaVersion != "2.5.0" || payload.RunRef != record.RunRef ||
		payload.ReportStatus != "diagnostic" || payload.RunStatus != expectedStatus ||
		payload.ReportDiagnostic.ReasonCode == "" || payload.ReportDiagnostic.Message == "" ||
		len(payload.ResultSummary) == 0 {
		t.Fatalf("diagnostic RunResult identity or content is invalid: %+v", payload)
	}
}


func TestRunFinalizerPersistsDiagnosticWhenRunAggregationFailed(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	snapshot.Stages[0].Status = domain.StageFailed
	snapshot.Attempts[0].Status = domain.AttemptFailed
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{err: errors.New("failed Run must not be projected as complete")}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{
		now: time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC),
	}, &runFinalizerIDsFake{}, projector, runFinalizerOutputKindsFake{kind: "complete_report"},
		RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized || got.Run.Status != domain.RunFailed {
		t.Fatalf("failed Run must be finalized with its real status and diagnostic report: result=%+v err=%v", got, err)
	}
	if projector.request.RunRef != "" {
		t.Fatalf("complete-report projector must not run for a failed Run: %+v", projector.request)
	}
	assertFinalizerDiagnosticReport(t, store.record, domain.RunFailed)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("failed Run did not expose its diagnostic report: %+v", got.Run)
	}
}

func TestRunFinalizerAggregatesAndPersists(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: now}, &runFinalizerIDsFake{}, nil, runFinalizerOutputKindsFake{kind: "summary_only"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Finalized || got.Run.Status != domain.RunSucceeded || got.Run.ResultSummary == nil || got.Run.ResultSummaryRef == nil {
		t.Fatalf("unexpected result: %+v", got)
	}
	if store.record.ExpectedVersion != 4 || store.record.TerminalStatus != domain.RunSucceeded || store.record.TerminationReason != "" {
		t.Fatalf("unexpected record: %+v", store.record)
	}
}

func TestRunFinalizerDoesNotProjectCompleteReportAfterDeadline(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	now := snapshot.Run.DeadlineAt.Add(time.Minute)
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef:     "resolver-ref",
		SchemaVersion: "2.5.0",
		Payload:       json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-normal","system_as_of":"2026-11-09T10:00:00Z"}`),
	}}
	f, err := NewRunFinalizer(
		store, runFinalizerClockFake{now: now}, &runFinalizerIDsFake{},
		projector, runFinalizerOutputKindsFake{kind: "complete_report"},
		RunFinalizerConfig{SummarySchemaVersion: "1.0.0"},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatalf("completed Stage work should retain its summary after Deadline: %v", err)
	}
	if !got.Finalized || got.Run.Status != domain.RunPartial || got.Run.ResultSummary == nil {
		t.Fatalf("post-Deadline report projection must preserve a partial summary: %+v", got)
	}
	if projector.request.RunRef != "" {
		t.Fatalf("report projector must not run after Deadline: request=%+v", projector.request)
	}
	assertFinalizerDiagnosticReport(t, store.record, domain.RunPartial)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("deadline fallback did not expose its diagnostic report: %+v", got.Run)
	}
	foundDeadlineReason := false
	for _, reason := range store.record.Summary.ReasonCodes {
		if reason == "complete_report_deadline_exceeded" {
			foundDeadlineReason = true
		}
	}
	if !foundDeadlineReason {
		t.Fatalf("deadline projection reason is missing from persisted summary: %+v", store.record.Summary.ReasonCodes)
	}
}

func TestRunFinalizerRejectsProjectionThatReturnsAfterDeadline(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	deadline := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	snapshot.Run.DeadlineAt = deadline
	clock := &runFinalizerSequenceClockFake{values: []time.Time{deadline.Add(-time.Minute), deadline.Add(time.Second)}}
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef: "late-result", SchemaVersion: "2.5.0",
		Payload: json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-normal","system_as_of":"2026-11-09T10:00:00Z"}`),
	}}
	f, err := NewRunFinalizer(store, clock, &runFinalizerIDsFake{}, projector,
		runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatalf("late projection should fall back to the completed Stage summary: %v", err)
	}
	if !got.Finalized || got.Run.Status != domain.RunPartial {
		t.Fatalf("late projection was not downgraded to a partial Run: result=%+v record=%+v", got, store.record)
	}
	assertFinalizerDiagnosticReport(t, store.record, domain.RunPartial)
	found := false
	for _, reason := range store.record.Summary.ReasonCodes {
		if reason == "complete_report_deadline_exceeded" {
			found = true
		}
	}
	if !found || clock.calls != 2 {
		t.Fatalf("projection completion time was not enforced: reasons=%v clock_calls=%d", store.record.Summary.ReasonCodes, clock.calls)
	}
}

func TestRunFinalizerRejectsDeadlineAndIncompleteStages(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot()}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, nil, runFinalizerOutputKindsFake{kind: "summary_only"}, RunFinalizerConfig{SummarySchemaVersion: "1"})
	if err != nil {
		t.Fatal(err)
	}
	store.snapshot.Run.TerminationReason = "deadline_exceeded"
	if _, err := f.Finalize(context.Background(), "run-normal"); err == nil {
		t.Fatal("expected deadline path rejection")
	}
	store.snapshot = validRunFinalizationSnapshot()
	store.snapshot.Stages[0].Status = domain.StageRunning
	if _, err := f.Finalize(context.Background(), "run-normal"); err == nil {
		t.Fatal("expected non-terminal Stage rejection")
	}
}

func TestRunFinalizerPropagatesStorageError(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), err: errors.New("db down")}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, nil, runFinalizerOutputKindsFake{kind: "summary_only"}, RunFinalizerConfig{SummarySchemaVersion: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Finalize(context.Background(), "run-normal"); err == nil {
		t.Fatal("expected storage error")
	}
}

func TestRunFinalizerPersistsValidatedRunResultProjection(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	snapshot.Run.ExcludedStages = []domain.ExcludedStage{{StageCode: "optional", RuleVersion: "v1", ReasonCode: "not_applicable"}}
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef:     "resolver-ref",
		SchemaVersion: "2.5.0",
		Payload:       json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-normal","system_as_of":"2026-11-09T10:00:00Z"}`),
	}}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, projector, runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatal(err)
	}
	if store.record.ResultRef != "run_result-3" || store.record.ResultSchemaVersion != "2.5.0" || len(store.record.ResultPayload) == 0 {
		t.Fatalf("RunResult projection was not persisted: %+v", store.record)
	}
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("finalized Run did not expose result_ref: %+v", got.Run)
	}
	if projector.request.RunRef != "run-normal" {
		t.Fatalf("projector request identity = %+v", projector.request)
	}
	if !projector.request.DeadlineAt.Equal(snapshot.Run.DeadlineAt) {
		t.Fatalf("projector did not receive the Run-wide Deadline: got %s want %s", projector.request.DeadlineAt, snapshot.Run.DeadlineAt)
	}
	if !projector.hasContextDeadline || !projector.contextDeadline.Equal(snapshot.Run.DeadlineAt) {
		t.Fatalf("report projection must share the remaining Run Deadline: got %s present=%v want %s", projector.contextDeadline, projector.hasContextDeadline, snapshot.Run.DeadlineAt)
	}
	if projector.request.StageOutcomes["required"] != string(domain.StageSucceeded) {
		t.Fatalf("projector did not receive terminal Stage outcomes: %+v", projector.request.StageOutcomes)
	}
	if len(projector.request.ExcludedStageCodes) != 1 || projector.request.ExcludedStageCodes[0] != "optional" {
		t.Fatalf("projector did not receive excluded Stage evidence: %+v", projector.request.ExcludedStageCodes)
	}
}

func TestRunFinalizerFallsBackWhenRunResultProjectionIsUnbound(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef:     "resolver-ref",
		SchemaVersion: "2.5.0",
		Payload:       json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"another-run","system_as_of":"2026-11-09T10:00:00Z"}`),
	}}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, projector, runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized {
		t.Fatalf("unbound projection should fall back to a diagnostic report: result=%+v err=%v", got, err)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("diagnostic fallback was not attached to Run: %+v", got.Run)
	}
}

func TestRunFinalizerFallsBackWhenRunResultProjectionHasDifferentSystemAsOf(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef:     "resolver-ref",
		SchemaVersion: "2.5.0",
		Payload:       json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-normal","system_as_of":"2026-11-09T10:00:01Z"}`),
	}}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, projector, runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized {
		t.Fatalf("PIT-mismatched projection should fall back to a diagnostic report: result=%+v err=%v", got, err)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
}

func TestRunFinalizerPersistsDiagnosticWhenConfiguredProjectorReturnsNil(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	projector := &runFinalizerProjectorFake{projection: nil}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{}, projector, runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized {
		t.Fatalf("nil projector result should fall back to a diagnostic report: result=%+v err=%v", got, err)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
}

type runFinalizerOutputKindSpy struct {
	kind string
	err  error
}

func (f *runFinalizerOutputKindSpy) OutputKind(_ context.Context, _, _ string) (string, error) {
	return f.kind, f.err
}

func TestRunFinalizerSummaryOnlyTemplatePersistsDiagnosticWithoutProjecting(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	projector := &runFinalizerProjectorFake{projection: &RunResultProjection{
		ResultRef:     "resolver-ref",
		SchemaVersion: "2.5.0",
		Payload:       json.RawMessage(`{"schema_version":"2.5.0","report_status":"complete","run_ref":"run-normal","system_as_of":"2026-11-09T10:00:00Z"}`),
	}}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
		projector, &runFinalizerOutputKindSpy{kind: "summary_only"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatal(err)
	}
	if projector.request.RunRef != "" {
		t.Fatalf("summary-only template must not invoke the complete-report projector: %+v", projector.request)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("summary-only terminal Run did not expose its diagnostic report: %+v", got.Run)
	}
}

func TestRunFinalizerCompleteReportTemplateFallsBackWhenProjectorMissing(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
		nil, runFinalizerOutputKindsFake{kind: "complete_report"}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized {
		t.Fatalf("missing projector should still persist a diagnostic report: result=%+v err=%v", got, err)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
}

func TestRunFinalizerPersistsDiagnosticForUnknownOrUnreadableOutputKind(t *testing.T) {
	tests := []struct {
		name string
		kind string
		err  error
	}{
		{name: "unknown kind", kind: "report"},
		{name: "unreadable template", err: errors.New("template not found")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
			f, err := NewRunFinalizer(store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
				nil, &runFinalizerOutputKindSpy{kind: test.kind, err: test.err}, RunFinalizerConfig{SummarySchemaVersion: "1.0.0"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.Finalize(context.Background(), "run-normal")
			if err != nil || !got.Finalized {
				t.Fatalf("unreadable or unknown output kind must still persist a diagnostic report: result=%+v err=%v", got, err)
			}
			assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
		})
	}
}

func TestNewRunFinalizerRequiresOutputKindReader(t *testing.T) {
	if _, err := NewRunFinalizer(&runFinalizerStoreFake{}, runFinalizerClockFake{}, &runFinalizerIDsFake{},
		nil, nil, RunFinalizerConfig{SummarySchemaVersion: "1"}); err == nil {
		t.Fatal("finalizer without a template output kind reader must be rejected")
	}
}

type runFinalizerOutputKindsFake struct {
	kind      string
	err       error
	template  string
	version   string
	callCount int
}

func (f runFinalizerOutputKindsFake) OutputKind(_ context.Context, templateRef, templateVersion string) (string, error) {
	return f.kind, f.err
}

func TestRunFinalizerDowngradesSuccessfulRunWhenCompleteReportIsUnavailable(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	snapshot.Stages[0].Code = "risk"
	snapshot.Stages[0].RiskDecision = "pass"
	snapshot.PropagationPolicies = map[string]template.PropagationPolicy{"risk": {}}
	snapshot.HardRiskStageCodes = map[string]bool{"risk": true}
	snapshot.RequiresHardRiskGate = true
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{err: ErrRunResultNotAvailable}
	f, err := NewRunFinalizer(
		store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
		projector, runFinalizerOutputKindsFake{kind: "complete_report"},
		RunFinalizerConfig{SummarySchemaVersion: "1.0.0"},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatalf("unavailable complete report must not prevent summary finalization: %v", err)
	}
	if !got.Finalized || got.Run.Status != domain.RunPartial {
		t.Fatalf("Run without its declared complete report must not remain succeeded: %+v", got.Run)
	}
	assertFinalizerDiagnosticReport(t, store.record, domain.RunPartial)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("Run did not expose its diagnostic fallback: %+v", got.Run)
	}
	if got.Run.ResultSummary.QualityStatus != "degraded" || got.Run.ResultSummary.ActionabilityStatus != "blocked" || store.record.TerminalStatus != domain.RunPartial {
		t.Fatalf("unavailable report was not reflected in the persisted Run summary: run=%+v record=%+v", got.Run, store.record)
	}
	found := false
	for _, reason := range got.Run.ResultSummary.ReasonCodes {
		if reason == "complete_report_unavailable" {
			found = true
		}
	}
	if !found || !reflect.DeepEqual(store.record.Summary.ReasonCodes, got.Run.ResultSummary.ReasonCodes) {
		t.Fatalf("stable report-unavailable reason was not persisted: run=%v record=%v", got.Run.ResultSummary.ReasonCodes, store.record.Summary.ReasonCodes)
	}
}

func TestRunFinalizerPersistsDiagnosticReportWhenProjectorReturnsInfrastructureError(t *testing.T) {
	store := &runFinalizerStoreFake{snapshot: validRunFinalizationSnapshot(), finalized: true}
	projectorErr := errors.New("quant result storage unavailable")
	projector := &runFinalizerProjectorFake{err: projectorErr}
	f, err := NewRunFinalizer(
		store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
		projector, runFinalizerOutputKindsFake{kind: "complete_report"},
		RunFinalizerConfig{SummarySchemaVersion: "1.0.0"},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil || !got.Finalized {
		t.Fatalf("projector error must not prevent a truthful diagnostic report: result=%+v err=%v", got, err)
	}
	assertFinalizerDiagnosticReport(t, store.record, got.Run.Status)
}

func TestRunFinalizerPersistsPartialSummaryWhenRiskIsUnavailable(t *testing.T) {
	snapshot := validRunFinalizationSnapshot()
	snapshot.Stages = []domain.Stage{
		{Ref: "stage-news", RunRef: "run-normal", Code: "news.collect_feeds", Status: domain.StageSucceeded},
		{Ref: "stage-sma", RunRef: "run-normal", Code: "quant.sma20", Status: domain.StageSucceeded},
		{Ref: "stage-factor", RunRef: "run-normal", Code: "quant.factor", Status: domain.StageFailed},
		{Ref: "stage-trend", RunRef: "run-normal", Code: "quant.trend", Status: domain.StageSucceeded},
		{Ref: "stage-risk", RunRef: "run-normal", Code: "quant.risk", Required: false, Status: domain.StageFailed},
	}
	snapshot.Attempts = []domain.Attempt{
		{Ref: "attempt-news", StageRef: "stage-news", Number: 1, Status: domain.AttemptSucceeded},
		{Ref: "attempt-sma", StageRef: "stage-sma", Number: 1, Status: domain.AttemptSucceeded},
		{Ref: "attempt-factor", StageRef: "stage-factor", Number: 1, Status: domain.AttemptFailed},
		{Ref: "attempt-trend", StageRef: "stage-trend", Number: 1, Status: domain.AttemptSucceeded},
		{Ref: "attempt-risk", StageRef: "stage-risk", Number: 1, Status: domain.AttemptFailed},
	}
	snapshot.PropagationPolicies = map[string]template.PropagationPolicy{
		"news.collect_feeds": {OnFailed: domain.PropagatePartial},
		"quant.sma20":        {OnFailed: domain.PropagatePartial},
		"quant.factor":       {OnFailed: domain.PropagatePartial},
		"quant.trend":        {OnFailed: domain.PropagatePartial},
		"quant.risk":         {OnFailed: domain.PropagatePartial, OnSkipped: domain.PropagatePartial},
	}
	store := &runFinalizerStoreFake{snapshot: snapshot, finalized: true}
	projector := &runFinalizerProjectorFake{err: ErrRunResultNotAvailable}
	f, err := NewRunFinalizer(
		store, runFinalizerClockFake{now: time.Now().UTC()}, &runFinalizerIDsFake{},
		projector, runFinalizerOutputKindsFake{kind: "complete_report"},
		RunFinalizerConfig{SummarySchemaVersion: "1.0.0"},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Finalize(context.Background(), "run-normal")
	if err != nil {
		t.Fatalf("unavailable report must not block Run finalization: %v", err)
	}
	if !got.Finalized || got.Run.Status != domain.RunPartial || got.Run.ResultSummaryRef == nil {
		t.Fatalf("Run should retain a partial summary without a complete report: %+v", got.Run)
	}
	assertFinalizerDiagnosticReport(t, store.record, domain.RunPartial)
	if got.Run.ResultRef == nil || *got.Run.ResultRef != store.record.ResultRef {
		t.Fatalf("partial Run did not expose diagnostic report: %+v", got.Run)
	}
	if got.Run.ResultSummary.StageOutcomes["quant.trend"] != domain.StageSucceeded ||
		got.Run.ResultSummary.StageOutcomes["quant.risk"] != domain.StageFailed {
		t.Fatalf("independent successful Stage and unavailable Risk outcome were not preserved: %+v", got.Run.ResultSummary.StageOutcomes)
	}
	if store.record.RunRef != "run-normal" {
		t.Fatalf("terminal Run must persist a diagnostic RunResult with its summary: %+v", store.record)
	}
}
