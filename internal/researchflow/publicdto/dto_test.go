package publicdto

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

func TestRunDTOUsesPublicNamesAndExplicitNulls(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	got := RunFromApplication(application.RunSnapshot{RunRef: "run_1", Status: string(domain.RunCreated), SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily", CreatedAt: now})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"run_ref", "result_summary_ref", "originating_request_id", "termination_reason", "started_at", "finished_at"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("public field %q missing", key)
		}
	}
	if fields["result_summary_ref"] != nil || fields["started_at"] != nil {
		t.Fatalf("nullable fields must be explicit nulls: %s", raw)
	}
	if _, ok := fields["ref"]; ok {
		t.Fatal("domain field name leaked into public DTO")
	}
}

func TestStageAndAttemptDTOUseStablePublicFieldNames(t *testing.T) {
	stage := StageFromApplication(application.StageSnapshot{StageRef: "stage_1", RunRef: "run_1", StageCode: "quote", Status: string(domain.StageReady)})
	attempt := AttemptFromDomain(domain.Attempt{Ref: "attempt_1", StageRef: "stage_1", Number: 1, Status: domain.AttemptRunning})
	sraw, _ := json.Marshal(stage)
	araw, _ := json.Marshal(attempt)
	var s, a map[string]any
	_ = json.Unmarshal(sraw, &s)
	_ = json.Unmarshal(araw, &a)
	if s["stage_ref"] != "stage_1" || s["dependency_stage_refs"] == nil || s["attempt_no"] != nil || s["diagnostic_refs"] == nil {
		t.Fatalf("unexpected Stage DTO: %s", sraw)
	}
	if a["attempt_ref"] != "attempt_1" || a["attempt_no"] != float64(1) || a["lease_owner"] != nil {
		t.Fatalf("unexpected Attempt DTO: %s", araw)
	}
}

func TestRunDTOClonesNestedResultSummaryAndNormalizesCollections(t *testing.T) {
	summary := applicationRunSummaryForTest()
	got := ResultSummaryFromApplication(summary)
	if got == nil || got.StageOutcomes["quote"] != "degraded" || got.RiskGateDecisions["risk"] != "unknown" {
		t.Fatalf("result summary mapping lost values: %#v", got)
	}
	if got.ExcludedStages == nil || got.MissingStageCodes == nil || got.ReasonCodes == nil {
		t.Fatalf("public collections must be arrays, not null: %#v", got)
	}
	got.StageOutcomes["quote"] = "failed"
	if summary.StageOutcomes["quote"] != "degraded" {
		t.Fatal("DTO mapping must not share mutable map with Application read model")
	}
}

func TestPublicDTOTimeFieldsAreCanonicalUTC(t *testing.T) {
	local := time.Date(2026, 11, 18, 18, 0, 0, 123456789, time.FixedZone("UTC+8", 8*60*60))
	utc := local.UTC()
	started := local.Add(time.Minute)
	finished := local.Add(2 * time.Minute)
	retryAt := local.Add(3 * time.Minute)
	leaseUntil := local.Add(4 * time.Minute)

	run := RunFromApplication(application.RunSnapshot{
		SystemAsOf: local, DeadlineAt: local.Add(time.Hour), CreatedAt: local,
		StartedAt: &started, FinishedAt: &finished,
	})
	stage := StageFromApplication(application.StageSnapshot{
		RetryAt: &retryAt, CreatedAt: local, StartedAt: &started, FinishedAt: &finished,
	})
	attempt := AttemptFromDomain(domain.Attempt{
		LeaseExpiresAt: &leaseUntil, StartedAt: local, FinishedAt: &finished,
	})

	assertUTC := func(name string, value any, fields ...string) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s marshal: %v", name, err)
		}
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatalf("%s unmarshal: %v", name, err)
		}
		for _, field := range fields {
			got, ok := object[field].(string)
			if !ok || !strings.HasSuffix(got, "Z") {
				t.Errorf("%s.%s must be serialized with UTC Z, got %#v (json=%s)", name, field, object[field], raw)
			}
		}
	}
	assertUTC("Run", run, "system_as_of", "deadline_at", "created_at", "started_at", "finished_at")
	assertUTC("Stage", stage, "retry_at", "created_at", "started_at", "finished_at")
	assertUTC("Attempt", attempt, "lease_expires_at", "started_at", "finished_at")
	if !run.SystemAsOf.Equal(utc) || run.SystemAsOf.Location() != time.UTC {
		t.Fatalf("Run DTO time must be normalized to UTC: %#v", run.SystemAsOf)
	}
}

func TestAttemptDTOClonesNullableTimePointers(t *testing.T) {
	finished := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	got := AttemptFromDomain(domain.Attempt{FinishedAt: &finished})
	*got.FinishedAt = got.FinishedAt.Add(time.Hour)
	if !finished.Equal(time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)) {
		t.Fatal("DTO must not share nullable time pointer with domain")
	}
}

func timePointer(v time.Time) *time.Time { return &v }

func applicationRunSummaryForTest() *application.ResultSummarySnapshot {
	return &application.ResultSummarySnapshot{
		StageOutcomes:     map[string]string{"quote": "degraded"},
		ExcludedStages:    []application.ExcludedStageSnapshot{{StageCode: "optional_news", RuleVersion: "v2", ReasonCode: "market_closed"}},
		MissingStageCodes: []string{"risk"}, DegradedStageCodes: []string{"quote"},
		BlockedStageCodes: []string{}, ReasonCodes: []string{"source_partial"},
		Coverage: 0.5, QualityStatus: "incomplete", RiskGateDecisions: map[string]string{"risk": "unknown"},
		ActionabilityStatus: "blocked",
	}
}

func TestCreateRunRequestPreservesMissingSnapshotListAsNil(t *testing.T) {
	request := CreateRunRequest{
		IdempotencyKey: "idem_missing_refs",
		TemplateRef:    "daily",
		Parameters:     json.RawMessage(`{}`),
	}
	command := request.ToApplicationCommand()
	if command.InputSnapshotRefs != nil {
		t.Fatalf("missing input_snapshot_refs must remain nil, got %#v", command.InputSnapshotRefs)
	}
}

func TestRunAggregateFromApplicationUsesPublicProjectionForEveryNestedObject(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	readModel := application.RunReadModel{
		Run: application.RunSnapshot{
			RunRef: "run_aggregate", Status: string(domain.RunPartial),
			SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily",
			TemplateVersion: "1.0.0", CreatedAt: now,
		},
		Stages: []application.StageSnapshot{{
			StageRef: "stage_aggregate", RunRef: "run_aggregate", StageCode: "quant.sma20",
			Status: string(domain.StageDegraded), CreatedAt: now, DependencyStageRefs: []string{},
			DiagnosticRefs: []string{"diagnostic_1"},
		}},
		ResultSummary: &application.ResultSummarySnapshot{
			StageOutcomes: map[string]string{"quant.sma20": string(domain.StageDegraded)},
			ReasonCodes:   []string{"source_partial"}, QualityStatus: "incomplete",
		},
	}
	aggregate := RunAggregateFromApplication(readModel)
	if aggregate.Run.RunRef != readModel.Run.RunRef ||
		len(aggregate.Stages) != 1 || aggregate.Stages[0].StageRef != readModel.Stages[0].StageRef ||
		aggregate.ResultSummary == nil || aggregate.ResultSummary.StageOutcomes["quant.sma20"] != "degraded" {
		t.Fatalf("RunAggregateFromApplication returned an incomplete public projection: %+v", aggregate)
	}
	aggregate.Stages[0].DiagnosticRefs[0] = "mutated"
	aggregate.ResultSummary.StageOutcomes["quant.sma20"] = "failed"
	if readModel.Stages[0].DiagnosticRefs[0] != "diagnostic_1" ||
		readModel.ResultSummary.StageOutcomes["quant.sma20"] != string(domain.StageDegraded) {
		t.Fatal("RunAggregate DTO shares mutable collections with Application values")
	}
	raw, err := json.Marshal(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	if object["run"] == nil ||
		object["stages"] == nil || object["result_summary"] == nil {
		t.Fatalf("RunAggregate JSON shape is incomplete: %s", raw)
	}
}

func TestCreateRunRequestMapsToIsolatedApplicationCommand(t *testing.T) {
	request := CreateRunRequest{
		IdempotencyKey:    "idem_1",
		TemplateRef:       "daily",
		InputSnapshotRefs: []string{"snapshot_1"},
		Parameters:        json.RawMessage(`{"symbol":"600036.SH"}`),
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var decoded CreateRunRequest
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	command := decoded.ToApplicationCommand()
	decoded.InputSnapshotRefs[0] = "mutated"
	decoded.Parameters[0] = ' '
	if command.InputSnapshotRefs[0] != "snapshot_1" ||
		string(command.Parameters) != `{"symbol":"600036.SH"}` {
		t.Fatalf("CreateRunRequest conversion shares mutable data: %+v", command)
	}
}

func TestRunDTOExposesResultRefOnlyOnReportBearingTerminals(t *testing.T) {
	now := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	resultRef := "run_result_01"
	summaryRef := "summary_01"
	reporting := RunFromApplication(application.RunSnapshot{
		RunRef: "run_report", Status: string(domain.RunSucceeded), Version: 3,
		SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "report.research",
		TemplateFingerprint: strings.Repeat("a", 64), InputSnapshotRefs: []string{"snapshot_1"},
		CorrelationID: "corr_1", CreatedAt: now, ResultSummaryRef: &summaryRef, ResultRef: &resultRef,
	})
	if reporting.ResultRef == nil || *reporting.ResultRef != resultRef {
		t.Fatalf("report-bearing Run must expose result_ref: %+v", reporting)
	}

	plain := RunFromApplication(application.RunSnapshot{
		RunRef: "run_plain", Status: string(domain.RunRunning), Version: 2,
		SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "quant.research",
		TemplateFingerprint: strings.Repeat("a", 64), InputSnapshotRefs: []string{},
		CorrelationID: "corr_2", CreatedAt: now,
	})
	if plain.ResultRef != nil {
		t.Fatalf("Run without a report must not expose result_ref: %+v", plain)
	}
	raw, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("result_ref")) {
		t.Fatalf("Run without a report must not emit result_ref: %s", raw)
	}
}
