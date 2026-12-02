package bootstrap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

func TestValidateTerminalOutboxMessageMapsValidatedApplicationPayload(t *testing.T) {
	finishedAt := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	payload := TerminalOutboxPayload{
		SourceEventRef: "run_001", RunRef: "run_001", Status: "succeeded",
		SystemAsOf: "2026-12-02T09:29:00.000000000Z", FinishedAt: "2026-12-02T09:30:00.000000000Z",
		TemplateRef: "template.test", TemplateVersion: "1.0.0",
	}
	summaryRef := "summary_001"
	payload.ResultSummaryRef = &summaryRef
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	message := OutboxMessage{
		Ref: "outbox_001", RunRef: "run_001", EventType: "researchflow.run.terminal",
		SchemaVersion: "1.0.0", IdempotencyKey: "idem_001", CorrelationID: "corr_001",
		PayloadFingerprint: hex.EncodeToString(digest[:]), Payload: string(raw), CreatedAt: finishedAt,
	}
	got, err := ValidateTerminalOutboxMessage(message)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunRef != "run_001" || got.FinishedAt != "2026-12-02T09:30:00.000000000Z" ||
		got.ResultSummaryRef == nil || *got.ResultSummaryRef != summaryRef {
		t.Fatalf("unexpected Bootstrap terminal event DTO: %+v", got)
	}
}
