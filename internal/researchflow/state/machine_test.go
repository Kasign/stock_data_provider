package state

import (
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestTransitionRejectsIllegalAndTerminalMutation(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	if _, err := TransitionStage(domain.Stage{Status: domain.StagePending}, domain.StageSucceeded, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition, got %v", err)
	}
	if _, err := TransitionRun(domain.Run{Status: domain.RunSucceeded}, domain.RunCancelled, now); !errors.Is(err, ErrAlreadyTerminal) {
		t.Fatalf("expected terminal guard, got %v", err)
	}
}

func TestRetryPreservesAttemptAndEnforcesBudget(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	p := template.RetryPolicy{MaxAttempts: 2, RetryableReasonCodes: []string{"provider_unavailable"}, Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000}}
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageRunning, AttemptNo: 1}
	first := domain.Attempt{Ref: "attempt-1", StageRef: stage.Ref, Number: 1, Status: domain.AttemptRunning}
	waiting, finished, err := ScheduleRetry(stage, first, p, "provider_unavailable", domain.AttemptFailed, now, now.Add(time.Minute), 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if waiting.Status != domain.StageRetryWait || finished.Status != domain.AttemptFailed || waiting.RetryAt == nil {
		t.Fatal("retry transition did not preserve failed attempt")
	}
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	claimed, next, err := ClaimRetryStage(run, waiting, p, *waiting.RetryAt, "attempt-2", 2)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Status != domain.StageRunning || claimed.AttemptNo != 2 || claimed.RetryAt != nil || next.Number != 2 || next.Ref == finished.Ref {
		t.Fatal("retry promotion and next Attempt claim must complete as one operation")
	}
	if claimed.Version != waiting.Version+1 {
		t.Fatalf("atomic RetryStage must increment Stage.version exactly once: before=%d after=%d", waiting.Version, claimed.Version)
	}
	if _, _, err := ScheduleRetry(claimed, next, p, "provider_unavailable", domain.AttemptFailed, *waiting.RetryAt, run.DeadlineAt, 0.5); !errors.Is(err, ErrRetryBudgetExhausted) {
		t.Fatalf("expected exhausted budget, got %v", err)
	}
}

func TestScheduleRetryRejectsDurationOverflowPolicy(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageRunning, AttemptNo: 1}
	attempt := domain.Attempt{Ref: "attempt-1", StageRef: stage.Ref, Number: 1, Status: domain.AttemptRunning}
	policy := template.RetryPolicy{MaxAttempts: 2, RetryableReasonCodes: []string{"provider_unavailable"}, Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 1, MaxDelayMS: int64(^uint64(0)>>1)/int64(time.Millisecond) + 1}}
	if _, _, err := ScheduleRetry(stage, attempt, policy, "provider_unavailable", domain.AttemptFailed, now, now.Add(time.Hour), 0.5); err == nil {
		t.Fatal("retry policy exceeding time.Duration range was accepted")
	}
}

func TestCancelAndDeadlineDoNotPretendInflightWorkStopped(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	stages := []domain.Stage{{Status: domain.StageRunning}, {Status: domain.StageReady}}
	cancelled, updated, err := CancelRun(run, stages, nil, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != domain.RunCancelling || updated[0].Status != domain.StageRunning || updated[1].Status != domain.StageCancelled {
		t.Fatal("cancel must await inflight stop confirmation")
	}
	deadlineRun := domain.Run{Status: domain.RunRunning, DeadlineAt: now}
	deadlineStages := []domain.Stage{{Status: domain.StageRunning}, {Status: domain.StageReady}}
	deadlineRun, updated, err = ApplyDeadline(deadlineRun, deadlineStages, now)
	if err != nil {
		t.Fatal(err)
	}
	if deadlineRun.Status != domain.RunCancelling || updated[0].Status != domain.StageRunning || updated[1].Status != domain.StageTimedOut {
		t.Fatal("deadline must await inflight stop/fencing")
	}
}

func TestTerminalSummariesKeepEmptyExcludedStagesNonNil(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	excluded := []domain.ExcludedStage{}
	stage := []domain.Stage{{Code: "done", Status: domain.StageSucceeded}}
	policies := map[string]template.PropagationPolicy{"done": {OnFailed: domain.PropagateFail}}

	aggregated, err := AggregateRun(domain.Run{
		Status: domain.RunRunning, ExcludedStages: excluded,
	}, stage, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if aggregated.ResultSummary == nil || aggregated.ResultSummary.ExcludedStages == nil {
		t.Fatal("normal aggregation must preserve an empty ExcludedStages array")
	}

	cancelled, err := FinalizeCancellation(domain.Run{
		Status: domain.RunCancelling, TerminationReason: "user_cancelled", ExcludedStages: excluded,
	}, stage, nil, policies, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.ResultSummary == nil || cancelled.ResultSummary.ExcludedStages == nil {
		t.Fatal("cancellation aggregation must preserve an empty ExcludedStages array")
	}
}

func TestAggregateKeepsQualitySeparateFromActionability(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning}
	stages := []domain.Stage{{Code: "quant", Status: domain.StageDegraded}, {Code: "risk", Status: domain.StageSucceeded, RiskDecision: "reject"}}
	policies := map[string]template.PropagationPolicy{"quant": {OnDegraded: domain.PropagateAccept}, "risk": {OnDegraded: domain.PropagateFail}}
	result, err := AggregateRun(run, stages, nil, policies, map[string]bool{"risk": true}, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != domain.RunSucceeded || result.ResultSummary.QualityStatus != "degraded" || result.ResultSummary.ActionabilityStatus != "blocked" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestDeadlineAndUserCancellationRemainDistinct(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now}
	updated, _, err := ApplyDeadline(run, []domain.Stage{{Status: domain.StageReady}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if updated.TerminationReason != "run_deadline_exceeded" {
		t.Fatalf("unexpected reason: %s", updated.TerminationReason)
	}
}

func TestQueuedRunCannotCancelAnInFlightStage(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunQueued}
	stages := []domain.Stage{{Status: domain.StageRunning}}
	if _, _, err := CancelRun(run, stages, nil, nil, now); err == nil {
		t.Fatal("queued run with a running stage must fail closed")
	}
}

func TestAggregateHardRiskActionabilityDistinguishesExecutionFailureFromDecision(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policy := template.PropagationPolicy{
		OnDegraded: domain.PropagateFail, OnSkipped: domain.PropagateFail,
		OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail,
	}
	policies := map[string]template.PropagationPolicy{"risk": policy}
	gates := map[string]bool{"risk": true}
	tests := []struct {
		name              string
		stage             domain.Stage
		wantRun           domain.RunStatus
		wantActionability string
	}{
		{name: "execution failed is not evaluated", stage: domain.Stage{Code: "risk", Status: domain.StageFailed, ReasonCodes: []string{"provider_error"}}, wantRun: domain.RunFailed, wantActionability: "not_evaluated"},
		{name: "business reject is evaluated but blocked", stage: domain.Stage{Code: "risk", Status: domain.StageSucceeded, RiskDecision: "reject"}, wantRun: domain.RunSucceeded, wantActionability: "blocked"},
		{name: "business unknown is evaluated but blocked", stage: domain.Stage{Code: "risk", Status: domain.StageSucceeded, RiskDecision: "unknown"}, wantRun: domain.RunSucceeded, wantActionability: "blocked"},
		{name: "explicit pass is actionable", stage: domain.Stage{Code: "risk", Status: domain.StageSucceeded, RiskDecision: "pass"}, wantRun: domain.RunSucceeded, wantActionability: "actionable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, []domain.Stage{tt.stage}, nil, policies, gates, true, now)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tt.wantRun {
				t.Fatalf("run status = %s, want %s", got.Status, tt.wantRun)
			}
			if got.ResultSummary.ActionabilityStatus != tt.wantActionability {
				t.Fatalf("actionability = %s, want %s", got.ResultSummary.ActionabilityStatus, tt.wantActionability)
			}
		})
	}
}

func TestAggregateMarksExcludedRequiredStageAsPartial(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, ExcludedStages: []domain.ExcludedStage{{
		StageCode: "quant.risk", RuleVersion: "v1", ReasonCode: "risk_not_applicable",
	}}}
	stages := []domain.Stage{{Code: "quant.sma20", Required: false, Status: domain.StageSucceeded}}
	policies := map[string]template.PropagationPolicy{"quant.sma20": {OnFailed: domain.PropagatePartial}}
	got, err := AggregateRun(run, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunPartial {
		t.Fatalf("Run status = %s, want partial when a required Stage is excluded", got.Status)
	}
	if len(got.ResultSummary.ExcludedStages) != 1 {
		t.Fatalf("excluded Stage evidence was lost: %+v", got.ResultSummary)
	}
}

func TestAggregateFailsWhenNoStageProducesUsableOutput(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning}
	stages := []domain.Stage{
		{Code: "news.feed", Status: domain.StageFailed},
		{Code: "quant.sma20", Status: domain.StageBlocked},
		{Code: "quant.risk", Status: domain.StageTimedOut, Required: true},
	}
	policies := map[string]template.PropagationPolicy{
		"news.feed":   {OnFailed: domain.PropagatePartial},
		"quant.sma20": {OnBlocked: domain.PropagatePartial},
		"quant.risk":  {OnTimedOut: domain.PropagatePartial},
	}
	got, err := AggregateRun(run, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunFailed {
		t.Fatalf("Run status = %s, want failed when no Stage produced usable output", got.Status)
	}
	if got.ResultSummary.Coverage != 0 {
		t.Fatalf("coverage = %v, want 0", got.ResultSummary.Coverage)
	}
}

func TestAggregateNoImpactSkipDoesNotCountAsUsableAnalysis(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{{Code: "optional_news", Status: domain.StageSkipped, Required: false}}
	policies := map[string]template.PropagationPolicy{"optional_news": {OnSkipped: domain.PropagateNoImpact}}
	got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunFailed {
		t.Fatalf("Run status = %s, want failed with no usable analysis output", got.Status)
	}
}

func TestAggregateSkippedRiskPreservesIndependentOutputsAsPartial(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{
		{Code: "quant.sma20", Status: domain.StageSucceeded},
		{Code: "quant.factor", Status: domain.StageFailed},
		{Code: "quant.trend", Status: domain.StageSucceeded},
		{Code: "quant.risk", Status: domain.StageSkipped},
	}
	policies := map[string]template.PropagationPolicy{
		"quant.sma20":  {},
		"quant.factor": {OnFailed: domain.PropagatePartial},
		"quant.trend":  {},
		"quant.risk":   {OnSkipped: domain.PropagatePartial},
	}
	got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunPartial {
		t.Fatalf("missing Risk must not fail other independent outputs; Run status=%s", got.Status)
	}
	if got.ResultSummary.StageOutcomes["quant.sma20"] != domain.StageSucceeded ||
		got.ResultSummary.StageOutcomes["quant.trend"] != domain.StageSucceeded ||
		got.ResultSummary.StageOutcomes["quant.risk"] != domain.StageSkipped {
		t.Fatalf("independent Stage outcomes were not preserved: %+v", got.ResultSummary.StageOutcomes)
	}
}

func TestAggregateOptionalSkippedAndRequiredSkipped(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policy := template.PropagationPolicy{OnSkipped: domain.PropagateNoImpact}
	optional, err := AggregateRun(domain.Run{Status: domain.RunRunning}, []domain.Stage{
		{Code: "optional", Status: domain.StageSkipped},
		{Code: "analysis", Status: domain.StageSucceeded},
	}, nil, map[string]template.PropagationPolicy{"optional": policy, "analysis": {}}, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if optional.Status != domain.RunSucceeded {
		t.Fatalf("optional no-impact skip must not degrade an otherwise successful Run, got %s", optional.Status)
	}
	required, err := AggregateRun(domain.Run{Status: domain.RunRunning}, []domain.Stage{
		{Code: "required", Required: true, Status: domain.StageSkipped},
		{Code: "analysis", Status: domain.StageSucceeded},
	}, nil, map[string]template.PropagationPolicy{"required": policy, "analysis": {}}, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if required.Status != domain.RunFailed {
		t.Fatalf("required skipped stage must fail closed, got %s", required.Status)
	}
}

func TestAggregateProjectsAndDeduplicatesReasonCodes(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stage := domain.Stage{Code: "market", Status: domain.StageFailed, ReasonCodes: []string{"provider_unavailable", "provider_unavailable", "invalid_payload"}}
	policy := template.PropagationPolicy{OnFailed: domain.PropagateFail}
	got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, []domain.Stage{stage}, nil, map[string]template.PropagationPolicy{"market": policy}, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"invalid_payload", "provider_unavailable"}
	if len(got.ResultSummary.ReasonCodes) != len(want) {
		t.Fatalf("reason codes = %#v", got.ResultSummary.ReasonCodes)
	}
	for i := range want {
		if got.ResultSummary.ReasonCodes[i] != want[i] {
			t.Fatalf("reason codes = %#v, want %#v", got.ResultSummary.ReasonCodes, want)
		}
	}
}

func TestAggregateBlockedStagesKeepOwnOutcomeAndAllowPartial(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	stages := []domain.Stage{
		{Code: "quant.sma20", Required: true, Status: domain.StageBlocked, ReasonCodes: []string{"quant_sma20_input_pit_unavailable"}},
		{Code: "quant.factor", Required: true, Status: domain.StageBlocked, ReasonCodes: []string{"quant_factor_input_pit_unavailable"}},
		{Code: "quant.trend", Required: true, Status: domain.StageBlocked, ReasonCodes: []string{"quant_trend_input_pit_unavailable"}},
		{Code: "quant.risk", Required: true, Status: domain.StageSucceeded},
	}
	partialPolicy := template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagateFail,
		OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagatePartial,
	}
	policies := map[string]template.PropagationPolicy{
		"quant.sma20": partialPolicy, "quant.factor": partialPolicy,
		"quant.trend": partialPolicy, "quant.risk": partialPolicy,
	}
	partial, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if partial.Status != domain.RunPartial {
		t.Fatalf("blocked inputs under partial propagation must yield partial Run, got %s", partial.Status)
	}
	// 每个 Stage 保留自己的状态：blocked 不会被改写成 failed 或互相传染。
	if got := partial.ResultSummary.StageOutcomes["quant.sma20"]; got != domain.StageBlocked {
		t.Fatalf("quant.sma20 outcome = %s, want blocked", got)
	}
	if got := partial.ResultSummary.StageOutcomes["quant.risk"]; got != domain.StageSucceeded {
		t.Fatalf("quant.risk outcome = %s, want succeeded", got)
	}
	if len(partial.ResultSummary.BlockedStageCodes) != 3 || len(partial.ResultSummary.MissingStageCodes) != 3 {
		t.Fatalf("blocked=%v missing=%v", partial.ResultSummary.BlockedStageCodes, partial.ResultSummary.MissingStageCodes)
	}
	if partial.ResultSummary.Coverage != 0.25 {
		t.Fatalf("coverage = %v, want 0.25", partial.ResultSummary.Coverage)
	}

	failPolicy := partialPolicy
	failPolicy.OnBlocked = domain.PropagateFail
	failing := map[string]template.PropagationPolicy{
		"quant.sma20": failPolicy, "quant.factor": failPolicy,
		"quant.trend": failPolicy, "quant.risk": failPolicy,
	}
	failed, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, failing, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domain.RunFailed {
		t.Fatalf("blocked inputs under fail propagation must fail the Run, got %s", failed.Status)
	}
	// fail-closed 只影响 Run 终态，不影响每步自己的记录。
	if got := failed.ResultSummary.StageOutcomes["quant.risk"]; got != domain.StageSucceeded {
		t.Fatalf("quant.risk outcome = %s, want succeeded even when Run fails", got)
	}
}

func TestAggregateHardRiskPassDoesNotEvaluateFailedRun(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{
		{Code: "risk", Status: domain.StageSucceeded, RiskDecision: "pass"},
		{Code: "research", Status: domain.StageFailed, ReasonCodes: []string{"research_failed"}},
	}
	policies := map[string]template.PropagationPolicy{
		"risk":     {OnDegraded: domain.PropagateFail, OnSkipped: domain.PropagateFail, OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail},
		"research": {OnFailed: domain.PropagateFail},
	}
	got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, policies, map[string]bool{"risk": true}, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunFailed {
		t.Fatalf("run status = %s, want failed", got.Status)
	}
	if got.ResultSummary.ActionabilityStatus != "not_evaluated" {
		t.Fatalf("actionability = %s, want not_evaluated", got.ResultSummary.ActionabilityStatus)
	}
}

func TestCancelRunDoesNotMutateInputWhenValidationFails(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{{Status: domain.StageReady}, {Status: domain.StageRunning}}
	original := append([]domain.Stage(nil), stages...)
	if _, _, err := CancelRun(domain.Run{Status: domain.RunQueued}, stages, nil, nil, now); err == nil {
		t.Fatal("expected queued run with running stage to be rejected")
	}
	for i := range stages {
		if stages[i].Status != original[i].Status {
			t.Fatalf("input stage %d mutated on error", i)
		}
	}
}

func TestApplyDeadlineDoesNotMutateInputAndKeepsUserCancellation(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{{Status: domain.StageReady}}
	updated, got, err := ApplyDeadline(domain.Run{Status: domain.RunRunning, DeadlineAt: now}, stages, now)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != domain.RunCancelling || got[0].Status != domain.StageTimedOut {
		t.Fatal("deadline must time out not-yet-started stages")
	}
	if stages[0].Status != domain.StageReady {
		t.Fatal("deadline mutated caller-owned input slice")
	}
	cancelRun := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled", DeadlineAt: now}
	unchanged, unchangedStages, err := ApplyDeadline(cancelRun, stages, now)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.TerminationReason != "user_cancelled" || unchanged.Status != domain.RunCancelling || unchangedStages[0].Status != domain.StageReady {
		t.Fatal("deadline overwrote accepted user cancellation")
	}
}

func TestOptionalNoImpactSkipDoesNotReduceCoverage(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	stages := []domain.Stage{{Code: "required", Required: true, Status: domain.StageSucceeded}, {Code: "optional", Required: false, Status: domain.StageSkipped}}
	policies := map[string]template.PropagationPolicy{
		"required": {OnSkipped: domain.PropagateFail},
		"optional": {OnSkipped: domain.PropagateNoImpact},
	}
	got, err := AggregateRun(domain.Run{Status: domain.RunRunning}, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunSucceeded || got.ResultSummary.Coverage != 1 {
		t.Fatalf("no-impact skip reduced coverage: %#v", got.ResultSummary)
	}
}

func TestAggregateRejectsInvalidHardRiskDecision(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policy := template.PropagationPolicy{OnDegraded: domain.PropagateFail, OnSkipped: domain.PropagateFail, OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail}
	_, err := AggregateRun(domain.Run{Status: domain.RunRunning}, []domain.Stage{{Code: "risk", Status: domain.StageSucceeded, RiskDecision: ""}}, nil, map[string]template.PropagationPolicy{"risk": policy}, map[string]bool{"risk": true}, true, now)
	if err == nil {
		t.Fatal("empty hard risk decision was accepted")
	}
}

func TestTerminalFinalizersRejectEmptyOrDuplicateStageSets(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policies := map[string]template.PropagationPolicy{"done": {OnFailed: domain.PropagateFail}}
	for _, tc := range []struct {
		name   string
		stages []domain.Stage
	}{
		{name: "empty", stages: nil},
		{name: "duplicate", stages: []domain.Stage{{Code: "done", Status: domain.StageSucceeded}, {Code: "done", Status: domain.StageSucceeded}}},
	} {
		t.Run("aggregate_"+tc.name, func(t *testing.T) {
			_, err := AggregateRun(domain.Run{Status: domain.RunRunning}, tc.stages, nil, policies, nil, false, now)
			if err == nil {
				t.Fatalf("aggregate accepted %s stage set", tc.name)
			}
		})
		t.Run("cancel_"+tc.name, func(t *testing.T) {
			_, err := FinalizeCancellation(domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}, tc.stages, nil, nil, nil, now)
			if err == nil {
				t.Fatalf("cancellation finalizer accepted %s stage set", tc.name)
			}
		})
	}
}

func TestTerminalFinalizersRejectUnknownAttemptStates(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	terminalStages := []domain.Stage{{Code: "done", Status: domain.StageSucceeded}}
	policies := map[string]template.PropagationPolicy{"done": {OnFailed: domain.PropagateFail}}
	unknownStatuses := []domain.AttemptStatus{"", "queued", "unknown"}
	for _, status := range unknownStatuses {
		t.Run("aggregate_"+string(status), func(t *testing.T) {
			_, err := AggregateRun(domain.Run{Status: domain.RunRunning}, terminalStages, []domain.Attempt{{Ref: "attempt-1", Status: status}}, policies, nil, false, now)
			if err == nil {
				t.Fatalf("aggregate accepted non-terminal Attempt status %q", status)
			}
		})
		t.Run("cancel_"+string(status), func(t *testing.T) {
			_, err := FinalizeCancellation(domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}, terminalStages, []domain.Attempt{{Ref: "attempt-1", Status: status}}, nil, nil, now)
			if err == nil {
				t.Fatalf("cancellation finalizer accepted non-terminal Attempt status %q", status)
			}
		})
	}
}

func TestFinalizeCancellationPersistsTerminalSummary(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}
	stages := []domain.Stage{
		{Code: "done", Status: domain.StageSucceeded},
		{Code: "pending", Status: domain.StageCancelled, ReasonCodes: []string{"user_cancelled"}},
	}
	got, err := FinalizeCancellation(run, stages, nil, nil, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunCancelled || got.ResultSummary == nil {
		t.Fatal("cancelled terminal Run must have a fixed result summary")
	}
	if got.ResultSummary.StageOutcomes["done"] != domain.StageSucceeded || got.ResultSummary.StageOutcomes["pending"] != domain.StageCancelled {
		t.Fatal("terminal summary omitted stage outcomes")
	}
	if got.ResultSummary.ActionabilityStatus != "not_evaluated" {
		t.Fatal("cancelled Run must not be actionable")
	}
}

func TestQueuedCancellationCreatesTerminalSummary(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunQueued}
	stages := []domain.Stage{{Code: "market", Status: domain.StageReady}}
	got, updated, err := CancelRun(run, stages, nil, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunCancelled || got.ResultSummary == nil {
		t.Fatal("queued cancellation must persist terminal summary")
	}
	if got.ResultSummary.StageOutcomes["market"] != domain.StageCancelled || updated[0].Status != domain.StageCancelled {
		t.Fatal("cancelled stage missing from terminal summary")
	}
	if stages[0].Status != domain.StageReady {
		t.Fatal("CancelRun mutated caller-owned input slice")
	}
}

func TestCancellationNoImpactSkippedDoesNotReduceCoverage(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policies := map[string]template.PropagationPolicy{
		"done":     {OnSkipped: domain.PropagateFail},
		"optional": {OnSkipped: domain.PropagateNoImpact},
	}
	stages := []domain.Stage{
		{Code: "done", Required: true, Status: domain.StageSucceeded},
		{Code: "optional", Required: false, Status: domain.StageSkipped, ReasonCodes: []string{"not_applicable"}},
	}
	run := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}
	finalized, err := FinalizeCancellation(run, stages, nil, policies, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if finalized.ResultSummary == nil || finalized.ResultSummary.Coverage != 1 {
		t.Fatalf("no-impact skipped Stage reduced cancellation coverage: %#v", finalized.ResultSummary)
	}
	if len(finalized.ResultSummary.MissingStageCodes) != 1 || finalized.ResultSummary.MissingStageCodes[0] != "optional" {
		t.Fatalf("skipped Stage evidence must remain visible in missing stage projection: %#v", finalized.ResultSummary.MissingStageCodes)
	}

	queued := domain.Run{Status: domain.RunQueued}
	cancelled, _, err := CancelRun(queued, stages, policies, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.ResultSummary == nil || cancelled.ResultSummary.Coverage != 1 {
		t.Fatalf("queued cancellation did not preserve no-impact coverage: %#v", cancelled.ResultSummary)
	}
}

func TestCancellationSummaryRequiresSkippedStagePolicy(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}
	stages := []domain.Stage{{Code: "optional", Required: false, Status: domain.StageSkipped}}
	if _, err := FinalizeCancellation(run, stages, nil, nil, nil, now); err == nil {
		t.Fatal("cancellation summary accepted skipped Stage without its immutable propagation policy")
	}
}

func TestCancellationPreservesHardRiskDecisionsWithoutActionability(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policies := map[string]template.PropagationPolicy{
		"risk":    {OnSkipped: domain.PropagateFail},
		"pending": {OnSkipped: domain.PropagateFail},
	}
	stages := []domain.Stage{
		{Code: "risk", Required: true, Status: domain.StageSucceeded, RiskDecision: "reject"},
		{Code: "pending", Required: true, Status: domain.StageCancelled},
	}
	run := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}
	got, err := FinalizeCancellation(run, stages, nil, policies, map[string]bool{"risk": true}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.ResultSummary == nil || got.ResultSummary.RiskGateDecisions["risk"] != "reject" {
		t.Fatalf("cancellation summary lost completed hard-risk decision: %#v", got.ResultSummary)
	}
	if got.ResultSummary.ActionabilityStatus != "not_evaluated" {
		t.Fatalf("cancelled Run must remain not_evaluated, got %q", got.ResultSummary.ActionabilityStatus)
	}
}

func TestCancellationRejectsInvalidHardRiskDecision(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunCancelling, TerminationReason: "user_cancelled"}
	stages := []domain.Stage{{Code: "risk", Required: true, Status: domain.StageSucceeded, RiskDecision: "maybe"}}
	_, err := FinalizeCancellation(run, stages, nil, nil, map[string]bool{"risk": true}, now)
	if err == nil {
		t.Fatal("cancellation summary accepted an invalid hard-risk decision")
	}
}

func TestTransitionRunCannotBypassTerminalFinalization(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning}
	if _, err := TransitionRun(run, domain.RunSucceeded, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("terminal transition must require a finalizer, got %v", err)
	}
}

func TestWorkerClaimIsSeparateFromRetryPromotion(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageReady, AttemptNo: 1}
	claimed, attempt, err := ClaimReadyStage(run, stage, now, "attempt-2", 2)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Status != domain.StageRunning || claimed.AttemptNo != 2 || attempt.Number != 2 {
		t.Fatalf("unexpected claim result: stage=%#v attempt=%#v", claimed, attempt)
	}
	if _, _, err := ClaimReadyStage(domain.Run{Status: domain.RunCancelling, DeadlineAt: now.Add(time.Minute)}, stage, now, "attempt-3", 3); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("claim during cancellation must be rejected, got %v", err)
	}
	if _, _, err := ClaimReadyStage(domain.Run{Status: domain.RunRunning, DeadlineAt: now}, stage, now, "attempt-3", 3); !errors.Is(err, ErrDeadlineExceeded) {
		t.Fatalf("claim at deadline must be rejected, got %v", err)
	}
}

func TestScheduleRetryDoesNotMutateCallerReasonCodeBackingArray(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	reasons := make([]string, 1, 3)
	reasons[0] = "previous_reason"
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageRunning, AttemptNo: 1, ReasonCodes: reasons}
	attempt := domain.Attempt{Ref: "attempt-1", StageRef: stage.Ref, Number: 1, Status: domain.AttemptRunning}
	updated, _, err := ScheduleRetry(stage, attempt, template.RetryPolicy{
		MaxAttempts: 2, RetryableReasonCodes: []string{"provider_unavailable"},
		Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
	}, "provider_unavailable", domain.AttemptFailed, now, now.Add(time.Minute), 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if got := reasons[:2]; got[1] != "" {
		t.Fatalf("ScheduleRetry mutated caller-owned backing array: %#v", got)
	}
	if len(updated.ReasonCodes) != 2 || updated.ReasonCodes[1] != "provider_unavailable" {
		t.Fatalf("updated reason codes missing retry reason: %#v", updated.ReasonCodes)
	}
}

func TestWorkerClaimRequiresPositiveFencingToken(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageReady}
	if _, _, err := ClaimReadyStage(run, stage, now, "attempt-1", 0); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("zero fencing token must be rejected, got %v", err)
	}
	_, attempt, err := ClaimReadyStage(run, stage, now, "attempt-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if attempt.FencingToken != 1 {
		t.Fatalf("fencing token = %d, want 1", attempt.FencingToken)
	}
}

func TestRunAggregationAndCancellationPreserveExcludedStageEvidence(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	excluded := []domain.ExcludedStage{{StageCode: "optional_news", RuleVersion: "v2", ReasonCode: "market_closed"}}
	policy := template.PropagationPolicy{OnFailed: domain.PropagateFail}
	run := domain.Run{Status: domain.RunRunning, ExcludedStages: excluded}
	aggregated, err := AggregateRun(run, []domain.Stage{{Code: "quote", Status: domain.StageSucceeded}}, nil, map[string]template.PropagationPolicy{"quote": policy}, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(aggregated.ResultSummary.ExcludedStages) != 1 || aggregated.ResultSummary.ExcludedStages[0].ReasonCode != "market_closed" {
		t.Fatalf("Run aggregation lost applicability exclusions: %#v", aggregated.ResultSummary.ExcludedStages)
	}
	queued := domain.Run{Status: domain.RunQueued, ExcludedStages: excluded}
	cancelled, _, err := CancelRun(queued, []domain.Stage{{Code: "quote", Status: domain.StageReady}}, nil, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.ResultSummary == nil || len(cancelled.ResultSummary.ExcludedStages) != 1 {
		t.Fatalf("cancellation summary lost applicability exclusions: %#v", cancelled.ResultSummary)
	}
}

func TestRunAndStageTransitionTables(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	runCases := []struct {
		name       string
		from, next domain.RunStatus
		wantErr    bool
	}{
		{"created_to_queued", domain.RunCreated, domain.RunQueued, false},
		{"queued_to_running", domain.RunQueued, domain.RunRunning, false},
		{"queued_to_cancelling", domain.RunQueued, domain.RunCancelling, false},
		{"running_to_cancelling", domain.RunRunning, domain.RunCancelling, false},
		{"created_to_running", domain.RunCreated, domain.RunRunning, false},
		{"running_to_succeeded_requires_finalizer", domain.RunRunning, domain.RunSucceeded, true},
		{"cancelling_to_running", domain.RunCancelling, domain.RunRunning, true},
		{"terminal_run_is_immutable", domain.RunSucceeded, domain.RunCancelling, true},
	}
	for _, tc := range runCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := TransitionRun(domain.Run{Status: tc.from}, tc.next, now)
			if (err != nil) != tc.wantErr {
				t.Fatalf("TransitionRun(%s -> %s) error=%v wantErr=%v", tc.from, tc.next, err, tc.wantErr)
			}
		})
	}
	stageCases := []struct {
		name       string
		from, next domain.StageStatus
		wantErr    bool
	}{
		{"pending_to_ready", domain.StagePending, domain.StageReady, false},
		{"pending_to_blocked", domain.StagePending, domain.StageBlocked, false},
		{"ready_to_running", domain.StageReady, domain.StageRunning, false},
		{"running_to_retry_wait", domain.StageRunning, domain.StageRetryWait, false},
		{"running_to_blocked", domain.StageRunning, domain.StageBlocked, false},
		{"running_to_degraded", domain.StageRunning, domain.StageDegraded, false},
		{"retry_wait_to_ready", domain.StageRetryWait, domain.StageReady, false},
		{"pending_to_succeeded", domain.StagePending, domain.StageSucceeded, true},
		{"running_to_skipped", domain.StageRunning, domain.StageSkipped, true},
		{"terminal_stage_is_immutable", domain.StageFailed, domain.StageReady, true},
		{"blocked_stage_is_immutable", domain.StageBlocked, domain.StageReady, true},
	}
	for _, tc := range stageCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := TransitionStage(domain.Stage{Status: tc.from}, tc.next, now)
			if (err != nil) != tc.wantErr {
				t.Fatalf("TransitionStage(%s -> %s) error=%v wantErr=%v", tc.from, tc.next, err, tc.wantErr)
			}
		})
	}
}

func TestFinalizeDeadlineRequiresAllWorkStoppedAndUsesPropagation(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, TerminationReason: "deadline_exceeded"}
	policies := map[string]template.PropagationPolicy{
		"required": {OnTimedOut: domain.PropagateFail},
		"optional": {OnTimedOut: domain.PropagatePartial},
	}
	stages := []domain.Stage{
		{Code: "required", Required: true, Status: domain.StageTimedOut, ReasonCodes: []string{"run_deadline_exceeded"}},
		{Code: "optional", Required: false, Status: domain.StageTimedOut, ReasonCodes: []string{"run_deadline_exceeded"}},
	}
	got, err := FinalizeDeadline(run, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunFailed || got.ResultSummary == nil || got.ResultSummary.ActionabilityStatus != "not_evaluated" {
		t.Fatalf("deadline propagation/finalization mismatch: %#v", got)
	}
	runningAttempt := domain.Attempt{Status: domain.AttemptRunning}
	if _, err := FinalizeDeadline(run, stages, []domain.Attempt{runningAttempt}, policies, nil, false, now); err == nil {
		t.Fatal("deadline finalizer accepted a still-running Attempt")
	}
	wrongPath := run
	wrongPath.Status = domain.RunCancelling
	wrongPath.TerminationReason = "run_deadline_exceeded"
	if _, err := FinalizeDeadline(wrongPath, stages, nil, policies, nil, false, now); err == nil {
		t.Fatal("deadline finalizer accepted the obsolete cancelling/run_deadline_exceeded combination")
	}
	userCancelled := run
	userCancelled.TerminationReason = "user_cancelled"
	if _, err := FinalizeDeadline(userCancelled, stages, nil, policies, nil, false, now); err == nil {
		t.Fatal("deadline finalizer accepted a user-cancelled Run")
	}
}

func TestFinalizeDeadlineAcceptsRunsExpiredBeforeExecutionStarts(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	policies := map[string]template.PropagationPolicy{
		"required": {OnTimedOut: domain.PropagateFail},
	}
	stages := []domain.Stage{
		{Code: "required", Required: true, Status: domain.StageTimedOut, ReasonCodes: []string{"run_deadline_exceeded"}},
	}
	for _, status := range []domain.RunStatus{domain.RunCreated, domain.RunQueued} {
		t.Run(string(status), func(t *testing.T) {
			run := domain.Run{Status: status, TerminationReason: "deadline_exceeded"}
			got, err := FinalizeDeadline(run, stages, nil, policies, nil, false, now)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != domain.RunFailed || got.ResultSummary == nil {
				t.Fatalf("unexpected pre-start deadline result: %+v", got)
			}
		})
	}
}

func TestApplyDeadlinePreservesCompletedRunForNormalAggregation(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now}
	stages := []domain.Stage{
		{Code: "market", Status: domain.StageSucceeded},
		{Code: "research", Status: domain.StageSucceeded},
	}
	updatedRun, updatedStages, err := ApplyDeadline(run, stages, now)
	if err != nil {
		t.Fatal(err)
	}
	if updatedRun.Status != domain.RunRunning || updatedRun.TerminationReason != "" {
		t.Fatalf("deadline changed an already-complete Run: %#v", updatedRun)
	}
	for i := range stages {
		if updatedStages[i].Status != stages[i].Status {
			t.Fatalf("deadline changed completed Stage %q from %s to %s", stages[i].Code, stages[i].Status, updatedStages[i].Status)
		}
	}
	policies := map[string]template.PropagationPolicy{
		"market":   {OnFailed: domain.PropagateFail},
		"research": {OnFailed: domain.PropagateFail},
	}
	finalized, err := AggregateRun(updatedRun, updatedStages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if finalized.Status != domain.RunSucceeded || finalized.ResultSummary == nil {
		t.Fatalf("completed Run did not retain normal successful finalization: %#v", finalized)
	}
}

func TestClaimRetryStageRejectsEarlyOrExhaustedRetry(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	policy := template.RetryPolicy{MaxAttempts: 2}
	retryAt := now.Add(time.Second)
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageRetryWait, Version: 3, AttemptNo: 1, RetryAt: &retryAt}
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	if _, _, err := ClaimRetryStage(run, stage, policy, now, "attempt-2", 2); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("retry must not be claimed before retry_at: %v", err)
	}
	if _, _, err := ClaimRetryStage(run, stage, policy, now.Add(time.Second), "attempt-2", 2); err != nil {
		t.Fatalf("eligible retry should be claimable: %v", err)
	}
	stage.AttemptNo = 2
	if _, _, err := ClaimRetryStage(run, stage, policy, now.Add(time.Second), "attempt-3", 3); !errors.Is(err, ErrRetryBudgetExhausted) {
		t.Fatalf("expected exhausted retry budget, got %v", err)
	}
}

func TestClaimRetryStageFailureDoesNotReturnIntermediateReadyState(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	retryAt := now.Add(-time.Second)
	stage := domain.Stage{Ref: "stage-1", Status: domain.StageRetryWait, Version: 4, AttemptNo: 1, RetryAt: &retryAt}
	run := domain.Run{Status: domain.RunRunning, DeadlineAt: now.Add(time.Minute)}
	policy := template.RetryPolicy{MaxAttempts: 2}
	got, attempt, err := ClaimRetryStage(run, stage, policy, now, "", 2)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid claim to fail, got %v", err)
	}
	if got.Status != stage.Status || got.Version != stage.Version || got.RetryAt == nil || attempt.Ref != "" {
		t.Fatalf("failed atomic retry claim leaked intermediate state: stage=%#v attempt=%#v", got, attempt)
	}
}

func TestSkippedIsNotA_RuntimeStageTransition(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	for _, status := range []domain.StageStatus{domain.StagePending, domain.StageReady, domain.StageRunning} {
		if _, err := TransitionStage(domain.Stage{Status: status}, domain.StageSkipped, now); !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("runtime transition %s -> skipped must be rejected, got %v", status, err)
		}
	}
}

func TestCreatedRunCanStartImmediatelyWhenCapacityIsAvailable(t *testing.T) {
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	created := domain.Run{Ref: "run-immediate", Status: domain.RunCreated, Version: 1}
	started, err := TransitionRun(created, domain.RunRunning, now)
	if err != nil {
		t.Fatalf("created -> running should be valid when capacity is available: %v", err)
	}
	if started.Status != domain.RunRunning || started.Version != created.Version+1 ||
		started.StartedAt == nil || !started.StartedAt.Equal(now) {
		t.Fatalf("immediate start did not update state/version/start time: %#v", started)
	}
	if created.Status != domain.RunCreated || created.StartedAt != nil {
		t.Fatalf("transition mutated input Run: %#v", created)
	}
}

func TestCreatedRunCanStillEnterQueuedBeforeStarting(t *testing.T) {
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	created := domain.Run{Ref: "run-queued", Status: domain.RunCreated, Version: 1}
	queued, err := TransitionRun(created, domain.RunQueued, now)
	if err != nil {
		t.Fatal(err)
	}
	started, err := TransitionRun(queued, domain.RunRunning, now.Add(time.Second))
	if err != nil {
		t.Fatalf("queued -> running should remain valid: %v", err)
	}
	if started.Version != created.Version+2 || started.StartedAt == nil ||
		!started.StartedAt.Equal(now.Add(time.Second)) {
		t.Fatalf("queued start has incorrect version or start time: %#v", started)
	}
}

func TestResultSummaryCoverageExcludesApplicabilityExcludedStages(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	run := domain.Run{
		Status: domain.RunRunning,
		ExcludedStages: []domain.ExcludedStage{{
			StageCode: "optional_news", RuleVersion: "v1", ReasonCode: "market_closed",
		}},
	}
	stages := []domain.Stage{
		{Code: "quote", Required: true, Status: domain.StageSucceeded},
		{Code: "news", Required: true, Status: domain.StageFailed},
	}
	policies := map[string]template.PropagationPolicy{
		"quote": {OnFailed: domain.PropagateFail},
		"news":  {OnFailed: domain.PropagateFail},
	}
	got, err := AggregateRun(run, stages, nil, policies, nil, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunFailed {
		t.Fatalf("Run status = %s, want failed", got.Status)
	}
	if got.ResultSummary.Coverage != 0.5 {
		t.Fatalf("coverage = %v, want 0.5 over the two instantiated stages only", got.ResultSummary.Coverage)
	}
	if got.ResultSummary.QualityStatus != "valid" {
		t.Fatalf("quality_status = %q, want valid; execution failure is represented by Run status/missing stages", got.ResultSummary.QualityStatus)
	}
	if len(got.ResultSummary.ExcludedStages) != 1 || len(got.ResultSummary.MissingStageCodes) != 1 {
		t.Fatalf("summary lost excluded/missing stage evidence: %#v", got.ResultSummary)
	}
}
