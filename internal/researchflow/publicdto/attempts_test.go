package publicdto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

func TestRunAttemptsProjectionExcludesWorkerLeaseInternals(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	payload, err := json.Marshal(RunAttemptsFromApplication("run-1", []application.AttemptSnapshot{{
		AttemptRef: "attempt-1", RunRef: "run-1", StageRef: "stage-1", AttemptNo: 1,
		Status: "running", StartedAt: now,
	}}))
	if err != nil {
		t.Fatal(err)
	}
	body := string(payload)
	for _, field := range []string{"lease_owner", "lease_expires_at", "fencing_token"} {
		if strings.Contains(body, field) {
			t.Fatalf("public Attempt response leaked %q: %s", field, body)
		}
	}
	for _, field := range []string{"attempt_ref", "run_ref", "stage_ref", "attempt_no", "status", "started_at"} {
		if !strings.Contains(body, field) {
			t.Fatalf("public Attempt response is missing %q: %s", field, body)
		}
	}
}
