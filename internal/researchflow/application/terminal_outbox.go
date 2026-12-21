package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

var ErrInvalidTerminalOutboxMessage = errors.New("Researchflow terminal Outbox message is invalid")

const terminalTimestampLayout = "2006-01-02T15:04:05.000000000Z"

// TerminalOutboxPayload is the Researchflow Application contract for terminal Run events.
type TerminalOutboxPayload struct {
	SourceEventRef    string  `json:"source_event_ref"`
	RunRef            string  `json:"run_ref"`
	Status            string  `json:"status"`
	TerminationReason *string `json:"termination_reason"`
	SystemAsOf        string  `json:"system_as_of"`
	FinishedAt        string  `json:"finished_at"`
	ResultSummaryRef  *string `json:"result_summary_ref"`
	TemplateRef       string  `json:"template_ref"`
	TemplateVersion   string  `json:"template_version"`
}

// ValidateTerminalOutboxMessage validates Researchflow terminal-event semantics
// and binds the immutable payload to its persisted Outbox row.
func ValidateTerminalOutboxMessage(message OutboxMessage) (TerminalOutboxPayload, error) {
	var payload TerminalOutboxPayload
	if message.Ref == "" || strings.TrimSpace(message.Ref) != message.Ref ||
		message.RunRef == "" || strings.TrimSpace(message.RunRef) != message.RunRef ||
		message.EventType != "researchflow.run.terminal" || message.SchemaVersion != "1.0.0" ||
		message.IdempotencyKey == "" || strings.TrimSpace(message.IdempotencyKey) != message.IdempotencyKey ||
		message.CorrelationID == "" || strings.TrimSpace(message.CorrelationID) != message.CorrelationID ||
		message.CreatedAt.IsZero() || message.Payload == "" {
		return payload, fmt.Errorf("%w: Outbox metadata is incomplete", ErrInvalidTerminalOutboxMessage)
	}
	sourcePayload := []byte(message.Payload)
	if !json.Valid(sourcePayload) {
		return payload, fmt.Errorf("%w: payload is not valid JSON", ErrInvalidTerminalOutboxMessage)
	}
	sourceDigest := sha256.Sum256(sourcePayload)
	if hex.EncodeToString(sourceDigest[:]) != message.PayloadFingerprint {
		return payload, fmt.Errorf("%w: payload fingerprint does not match immutable payload", ErrInvalidTerminalOutboxMessage)
	}
	decoder := json.NewDecoder(strings.NewReader(message.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: decode payload: %v", ErrInvalidTerminalOutboxMessage, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: payload contains trailing JSON data", ErrInvalidTerminalOutboxMessage)
	}
	if payload.SourceEventRef == "" || payload.SourceEventRef != message.RunRef ||
		payload.RunRef != message.RunRef || payload.TemplateRef == "" || payload.TemplateVersion == "" {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: payload identity differs from Outbox row", ErrInvalidTerminalOutboxMessage)
	}
	switch payload.Status {
	case "succeeded", "partial", "failed", "cancelled":
	default:
		return TerminalOutboxPayload{}, fmt.Errorf("%w: Run status is not terminal", ErrInvalidTerminalOutboxMessage)
	}
	if payload.Status == "cancelled" {
		if payload.TerminationReason == nil || *payload.TerminationReason != "user_cancelled" || payload.ResultSummaryRef != nil {
			return TerminalOutboxPayload{}, fmt.Errorf("%w: cancelled Run does not match its terminal contract", ErrInvalidTerminalOutboxMessage)
		}
	} else {
		if payload.ResultSummaryRef == nil || strings.TrimSpace(*payload.ResultSummaryRef) == "" {
			return TerminalOutboxPayload{}, fmt.Errorf("%w: terminal Run is missing ResultSummary reference", ErrInvalidTerminalOutboxMessage)
		}
		if payload.TerminationReason != nil && *payload.TerminationReason != "deadline_exceeded" {
			return TerminalOutboxPayload{}, fmt.Errorf("%w: unsupported termination reason", ErrInvalidTerminalOutboxMessage)
		}
	}
	systemAsOf, err := parseTerminalUTC(payload.SystemAsOf)
	if err != nil {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: invalid system_as_of: %v", ErrInvalidTerminalOutboxMessage, err)
	}
	finishedAt, err := parseTerminalUTC(payload.FinishedAt)
	if err != nil {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: invalid finished_at: %v", ErrInvalidTerminalOutboxMessage, err)
	}
	if systemAsOf.After(finishedAt) || !finishedAt.Equal(message.CreatedAt.UTC()) {
		return TerminalOutboxPayload{}, fmt.Errorf("%w: payload timestamps do not match Outbox row", ErrInvalidTerminalOutboxMessage)
	}
	return payload, nil
}

func parseTerminalUTC(raw string) (time.Time, error) {
	parsed, err := time.Parse(terminalTimestampLayout, raw)
	if err != nil {
		return time.Time{}, err
	}
	if parsed.Location() != time.UTC || parsed.Format(terminalTimestampLayout) != raw {
		return time.Time{}, errors.New("timestamp must use the canonical fixed-width UTC nanosecond format")
	}
	return parsed, nil
}
