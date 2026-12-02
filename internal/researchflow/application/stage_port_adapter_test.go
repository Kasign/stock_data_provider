package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type recordingPortExecutor struct {
	request stageport.StageExecutionRequest
	result  stageport.StageExecutionResult
	err     error
	calls   int
}

func (e *recordingPortExecutor) ExecuteStage(_ context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	e.calls++
	e.request = request
	return e.result, e.err
}

func TestStagePortAdapterPreservesRequestFields(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	recorder := &recordingPortExecutor{result: stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptSucceeded,
		StageStatus:   stageport.StageSucceeded,
	}}
	adapter := AdaptStagePortExecutor(recorder)

	request := StageExecutionRequest{
		Run:                    domain.Run{Ref: "run-1", SystemAsOf: now},
		Stage:                  domain.Stage{Ref: "stage-1", Code: "news.search_candidates"},
		Attempt:                domain.Attempt{Ref: "attempt-1"},
		AuthenticatedCallerRef: "caller-1",
		Parameters:             json.RawMessage(`{"query":"x"}`),
		InputSnapshotRefs:      []string{"snap-1", "snap-2"},
		SystemAsOf:             now,
		DeadlineAt:             now.Add(time.Minute),
		AttemptDeadlineAt:      now.Add(30 * time.Second),
		CorrelationID:          "corr-1",
		ResourcePolicy: resourcepolicy.Snapshot{
			PolicyRef:            "news.search.configured-providers@1.0.0",
			PolicyFingerprint:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			AllowedProviderCodes: []string{"rss", "tavily"},
		},
	}
	if _, err := adapter.ExecuteStage(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if recorder.calls != 1 {
		t.Fatalf("executor calls = %d, want 1", recorder.calls)
	}
	got := recorder.request
	if got.RunRef != "run-1" || got.StageRef != "stage-1" || got.StageCode != "news.search_candidates" ||
		got.AttemptRef != "attempt-1" || got.AuthenticatedCallerRef != "caller-1" ||
		got.CorrelationID != "corr-1" || !got.SystemAsOf.Equal(now) {
		t.Fatalf("request identity fields not preserved: %+v", got)
	}
	if string(got.Parameters) != string(request.Parameters) || len(got.InputSnapshotRefs) != 2 {
		t.Fatalf("request payload fields not preserved: %+v", got)
	}
	if got.ResourcePolicy.PolicyRef != request.ResourcePolicy.PolicyRef ||
		got.ResourcePolicy.PolicyFingerprint != request.ResourcePolicy.PolicyFingerprint ||
		len(got.ResourcePolicy.AllowedProviderCodes) != 2 {
		t.Fatalf("resource policy not preserved: %+v", got.ResourcePolicy)
	}
}

func TestStagePortAdapterPreservesResultFields(t *testing.T) {
	faultRef := "fault-1"
	retryAt := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	recorder := &recordingPortExecutor{result: stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptDegraded,
		StageStatus:   stageport.StageDegraded,
		ProviderResult: &stageport.ProviderResult{
			OutputType:     "news.search_candidates",
			SchemaVersion:  "1.0.0",
			Payload:        json.RawMessage(`{"status":"partial"}`),
			QualitySummary: json.RawMessage(`{"quality_status":"degraded"}`),
			DiagnosticRefs: []string{"diag-1"},
		},
		DiagnosticRefs: []string{"root-diag"},
		ReasonCodes:    []string{"news_provider_partial_failure"},
		QualityStatus:  "degraded",
		RiskDecision:   "",
		FaultRef:       &faultRef,
		RetryAt:        &retryAt,
	}}
	adapter := AdaptStagePortExecutor(recorder)

	got, err := adapter.ExecuteStage(context.Background(), StageExecutionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.AttemptStatus != domain.AttemptDegraded || got.StageStatus != domain.StageDegraded ||
		got.QualityStatus != "degraded" || len(got.ReasonCodes) != 1 || len(got.DiagnosticRefs) != 1 {
		t.Fatalf("result status fields not preserved: %+v", got)
	}
	if got.ProviderResult == nil || got.ProviderResult.OutputType != "news.search_candidates" ||
		got.ProviderResult.SchemaVersion != "1.0.0" ||
		string(got.ProviderResult.Payload) != `{"status":"partial"}` ||
		string(got.ProviderResult.QualitySummary) != `{"quality_status":"degraded"}` ||
		len(got.ProviderResult.DiagnosticRefs) != 1 {
		t.Fatalf("provider result not preserved: %+v", got.ProviderResult)
	}
	if got.FaultRef == nil || *got.FaultRef != faultRef || got.RetryAt == nil || !got.RetryAt.Equal(retryAt) {
		t.Fatalf("fault/retry fields not preserved: fault=%v retry=%v", got.FaultRef, got.RetryAt)
	}
}

func TestStagePortAdapterPropagatesExecutorError(t *testing.T) {
	wantErr := errors.New("executor failed")
	adapter := AdaptStagePortExecutor(&recordingPortExecutor{err: wantErr})
	_, err := adapter.ExecuteStage(context.Background(), StageExecutionRequest{})
	if !errors.Is(err, wantErr) {
		t.Fatalf("executor error not propagated: %v", err)
	}
}

func TestBuildStageOutputRegistryPreservesDescriptor(t *testing.T) {
	validator := stageport.PayloadValidator(func(json.RawMessage) error { return nil })
	registry, err := BuildStageOutputRegistry(stageport.OutputRegistryDescriptor{
		Version: "1.0.0",
		Entries: []stageport.OutputEntry{{
			StageCode:               "news.search_candidates",
			OutputType:              "news.search_candidates",
			SchemaVersion:           "1.0.0",
			PayloadSchemaRef:        "doc/schema.json",
			QualitySummarySchemaRef: "doc/quality.json",
			PayloadValidator:        validator,
			QualitySummaryValidator: validator,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := registry.Entry("news.search_candidates", "news.search_candidates", "1.0.0")
	if !ok || entry.PayloadSchemaRef != "doc/schema.json" || entry.QualitySummarySchemaRef != "doc/quality.json" ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		t.Fatalf("descriptor not preserved: ok=%v entry=%+v", ok, entry)
	}
}
