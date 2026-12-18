package publicdto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

func TestApplicationReadModelProjectionPreservesPublicJSONShape(t *testing.T) {
	local := time.Date(2026, 12, 2, 15, 0, 0, 123, time.FixedZone("UTC+8", 8*60*60))
	got := RunAggregateFromApplication(application.RunReadModel{
		Run: application.RunSnapshot{
			SchemaVersion: "1.0.0", RunRef: "run_1", Status: "created", Version: 1,
			SystemAsOf: local, DeadlineAt: local.Add(time.Hour), TemplateRef: "daily",
			TemplateVersion: "1.0.0", TemplateFingerprint: "fingerprint",
			InputSnapshotRefs: []string{}, CorrelationID: "corr_1", CreatedAt: local,
		},
		Stages: []application.StageSnapshot{{
			SchemaVersion: "1.0.0", StageRef: "stage_1", RunRef: "run_1",
			StageCode: "quote", Status: "pending", Version: 1, Required: true,
			DependencyStageRefs: []string{}, RetryPolicyRef: "retry_v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{}, CreatedAt: local,
		}},
	})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	run := payload["run"].(map[string]any)
	stage := payload["stages"].([]any)[0].(map[string]any)
	for _, field := range []string{"result_summary_ref", "originating_request_id", "termination_reason", "started_at", "finished_at"} {
		if value, exists := run[field]; !exists || value != nil {
			t.Fatalf("nullable Run field %q must remain explicit null: %s", field, raw)
		}
	}
	if run["input_snapshot_refs"] == nil || stage["dependency_stage_refs"] == nil ||
		stage["diagnostic_refs"] == nil || stage["reason_codes"] == nil {
		t.Fatalf("empty collections must remain arrays: %s", raw)
	}
	if run["system_as_of"].(string)[len(run["system_as_of"].(string))-1:] != "Z" ||
		stage["created_at"].(string)[len(stage["created_at"].(string))-1:] != "Z" {
		t.Fatalf("Application projection timestamps must serialize as UTC: %s", raw)
	}
	if payload["result_summary"] != nil {
		t.Fatalf("absent ResultSummary must remain explicit null: %s", raw)
	}
}

func TestApplicationProjectionMatchesFrozenPublicGoldens(t *testing.T) {
	parseTime := func(value string) time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatalf("parse golden time %q: %v", value, err)
		}
		return parsed
	}
	now := parseTime("2026-11-06T01:00:00Z")
	readModel := application.RunReadModel{
		Run: application.RunSnapshot{
			SchemaVersion: "1.0.0", RunRef: "run_01JBY000000000000000000001",
			Status: application.RunStatusCreated, Version: 1, SystemAsOf: now,
			DeadlineAt: parseTime("2026-11-06T02:00:00Z"), TemplateRef: "daily_stock_research",
			TemplateVersion:     "1.0.0",
			TemplateFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			InputSnapshotRefs:   []string{"snapshot_1"}, CorrelationID: "corr_01", CreatedAt: now,
		},
		Stages: []application.StageSnapshot{{
			SchemaVersion: "1.0.0", StageRef: "stage_01", RunRef: "run_01",
			StageCode: "quote_snapshot", Status: application.StageStatusReady, Version: 1,
			Required: true, DependencyStageRefs: []string{}, RetryPolicyRef: "retry_default_v1",
			DiagnosticRefs: []string{}, ReasonCodes: []string{}, CreatedAt: now,
		}},
		ResultSummary: &application.ResultSummarySnapshot{
			StageOutcomes:     map[string]string{"quote_snapshot": "failed"},
			ExcludedStages:    []application.ExcludedStageSnapshot{},
			MissingStageCodes: []string{"quote_snapshot"}, DegradedStageCodes: []string{},
			BlockedStageCodes: []string{}, ReasonCodes: []string{"required_stage_failed"},
			Coverage: 0, QualityStatus: "incomplete", RiskGateDecisions: map[string]string{},
			ActionabilityStatus: "blocked",
		},
	}
	aggregate := RunAggregateFromApplication(readModel)
	if aggregate.SchemaVersion != RunAggregateSchemaVersion || len(aggregate.Stages) != 1 {
		t.Fatalf("unexpected aggregate shape: %+v", aggregate)
	}
	assertGolden := func(name string, value any) {
		t.Helper()
		actualBytes, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s projection: %v", name, err)
		}
		goldenBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/golden", name))
		if err != nil {
			t.Fatal(err)
		}
		var actual, expected any
		if err := json.Unmarshal(actualBytes, &actual); err != nil {
			t.Fatalf("decode %s projection: %v", name, err)
		}
		if err := json.Unmarshal(goldenBytes, &expected); err != nil {
			t.Fatalf("decode %s golden: %v", name, err)
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf(`%s Application projection differs from frozen golden:
actual:   %s
expected: %s`, name, actualBytes, goldenBytes)
		}
	}
	assertGolden("run-created-1.0.0.golden.json", aggregate.Run)
	assertGolden("stage-ready-1.0.0.golden.json", aggregate.Stages[0])
	assertGolden("result-summary-partial-1.0.0.golden.json", aggregate.ResultSummary)
}
