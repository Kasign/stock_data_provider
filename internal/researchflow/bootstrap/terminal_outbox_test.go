package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

type terminalOutboxPublisherStub struct {
	event TerminalOutboxEvent
	err   error
}

func (p *terminalOutboxPublisherStub) Publish(_ context.Context, event TerminalOutboxEvent) error {
	p.event = event
	return p.err
}

func validApplicationTerminalOutboxMessage(t *testing.T) application.OutboxMessage {
	t.Helper()
	finishedAt := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	payload := TerminalOutboxPayload{
		SourceEventRef: "run_001", RunRef: "run_001", Status: "succeeded",
		SystemAsOf:  "2026-12-02T09:29:00.000000000Z",
		FinishedAt:  "2026-12-02T09:30:00.000000000Z",
		TemplateRef: "template.test", TemplateVersion: "1.0.0",
	}
	summaryRef := "summary_001"
	payload.ResultSummaryRef = &summaryRef
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return application.OutboxMessage{
		Ref: "outbox_001", RunRef: "run_001", EventType: "researchflow.run.terminal",
		SchemaVersion: "1.0.0", IdempotencyKey: "idem_001", CorrelationID: "corr_001",
		PayloadFingerprint: hex.EncodeToString(digest[:]), Payload: string(raw), CreatedAt: finishedAt,
	}
}

func TestOutboxPublisherAdapterPublishesOnlyValidatedEventDTO(t *testing.T) {
	publisher := &terminalOutboxPublisherStub{}
	message := validApplicationTerminalOutboxMessage(t)
	if err := (outboxPublisherAdapter{next: publisher}).Publish(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if publisher.event.Ref != message.Ref || publisher.event.RunRef != message.RunRef ||
		publisher.event.Payload.Status != "succeeded" ||
		publisher.event.Payload.ResultSummaryRef == nil ||
		*publisher.event.Payload.ResultSummaryRef != "summary_001" {
		t.Fatalf("unexpected validated event DTO: %+v", publisher.event)
	}
}

func TestOutboxPublisherAdapterRejectsFingerprintMismatchBeforeCrossModuleCall(t *testing.T) {
	publisher := &terminalOutboxPublisherStub{}
	message := validApplicationTerminalOutboxMessage(t)
	message.PayloadFingerprint = "0000000000000000000000000000000000000000000000000000000000000000"
	err := (outboxPublisherAdapter{next: publisher}).Publish(context.Background(), message)
	if err == nil {
		t.Fatal("fingerprint mismatch must be rejected")
	}
	if publisher.event.Ref != "" {
		t.Fatal("invalid event must not cross the Bootstrap boundary")
	}
}
