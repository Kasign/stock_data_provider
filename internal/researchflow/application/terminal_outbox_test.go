package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func terminalOutboxMessageForTest(t *testing.T, status string) OutboxMessage {
	t.Helper()
	finishedAt := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	payload := TerminalOutboxPayload{
		SourceEventRef: "run_001", RunRef: "run_001", Status: status,
		SystemAsOf: "2026-12-02T09:29:00.000000000Z", FinishedAt: "2026-12-02T09:30:00.000000000Z",
		TemplateRef: "template.test", TemplateVersion: "1.0.0",
	}
	if status == "cancelled" {
		reason := "user_cancelled"
		payload.TerminationReason = &reason
	} else {
		summary := "summary_001"
		payload.ResultSummaryRef = &summary
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return OutboxMessage{
		Ref: "outbox_001", RunRef: "run_001",
		EventType: "researchflow.run.terminal", SchemaVersion: "1.0.0",
		IdempotencyKey: "idem_001", CorrelationID: "corr_001",
		PayloadFingerprint: hex.EncodeToString(digest[:]),
		Payload:            string(raw), CreatedAt: finishedAt,
	}
}

func TestValidateTerminalOutboxMessageAcceptsTerminalContracts(t *testing.T) {
	for _, status := range []string{"succeeded", "partial", "failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			message := terminalOutboxMessageForTest(t, status)
			payload, err := ValidateTerminalOutboxMessage(message)
			if err != nil {
				t.Fatal(err)
			}
			if payload.RunRef != message.RunRef || payload.Status != status {
				t.Fatalf("validated payload does not match Outbox row: %+v", payload)
			}
		})
	}
}

func TestValidateTerminalOutboxMessageRejectsInvalidIdentityAndState(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*OutboxMessage, *TerminalOutboxPayload)
	}{
		{name: "run reference mismatch", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.RunRef = "run_other" }},
		{name: "source event mismatch", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.SourceEventRef = "event_other" }},
		{name: "nonterminal status", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.Status = "running" }},
		{name: "missing summary", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.ResultSummaryRef = nil }},
		{name: "unsupported termination reason", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) {
			value := "user_cancelled"
			p.TerminationReason = &value
		}},
		{name: "system time after finish", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.SystemAsOf = "2026-12-02T09:31:00.000000000Z" }},
		{name: "finished time differs from outbox", mutate: func(m *OutboxMessage, p *TerminalOutboxPayload) { p.FinishedAt = "2026-12-02T09:31:00.000000000Z" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			message := terminalOutboxMessageForTest(t, "succeeded")
			var payload TerminalOutboxPayload
			if err := json.Unmarshal([]byte(message.Payload), &payload); err != nil {
				t.Fatal(err)
			}
			test.mutate(&message, &payload)
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(raw)
			message.Payload = string(raw)
			message.PayloadFingerprint = hex.EncodeToString(digest[:])
			if _, err := ValidateTerminalOutboxMessage(message); !errors.Is(err, ErrInvalidTerminalOutboxMessage) {
				t.Fatalf("expected invalid terminal Outbox message, got %v", err)
			}
		})
	}
}

func TestValidateTerminalOutboxMessageRejectsPayloadTamperingAndUnknownFields(t *testing.T) {
	message := terminalOutboxMessageForTest(t, "succeeded")
	message.Payload += " "
	if _, err := ValidateTerminalOutboxMessage(message); !errors.Is(err, ErrInvalidTerminalOutboxMessage) {
		t.Fatalf("expected fingerprint mismatch, got %v", err)
	}

	message = terminalOutboxMessageForTest(t, "succeeded")
	message.Payload = message.Payload[:len(message.Payload)-1] + `,"unknown":true}`
	digest := sha256.Sum256([]byte(message.Payload))
	message.PayloadFingerprint = hex.EncodeToString(digest[:])
	if _, err := ValidateTerminalOutboxMessage(message); !errors.Is(err, ErrInvalidTerminalOutboxMessage) {
		t.Fatalf("expected unknown-field rejection, got %v", err)
	}
}
