package publicdto

import (
	"encoding/json"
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
