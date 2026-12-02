package bootstrap

import (
	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// TerminalOutboxPayload is the stable Researchflow Bootstrap DTO used by the Server adapter.
type TerminalOutboxPayload struct {
	SourceEventRef    string
	RunRef            string
	Status            string
	TerminationReason *string
	SystemAsOf        string
	FinishedAt        string
	ResultSummaryRef  *string
	TemplateRef       string
	TemplateVersion   string
}

// ValidateTerminalOutboxMessage delegates all business validation to Researchflow Application
// and maps its validated event data into the stable Bootstrap DTO.
func ValidateTerminalOutboxMessage(message OutboxMessage) (TerminalOutboxPayload, error) {
	applicationMessage := application.OutboxMessage{
		Ref: message.Ref, RunRef: message.RunRef, EventType: message.EventType,
		SchemaVersion: message.SchemaVersion, IdempotencyKey: message.IdempotencyKey,
		CorrelationID: message.CorrelationID, PayloadFingerprint: message.PayloadFingerprint,
		Payload: message.Payload, CreatedAt: message.CreatedAt,
		AttemptCount: message.AttemptCount, LeaseGeneration: message.LeaseGeneration,
	}
	payload, err := application.ValidateTerminalOutboxMessage(applicationMessage)
	if err != nil {
		return TerminalOutboxPayload{}, err
	}
	return TerminalOutboxPayload{
		SourceEventRef: payload.SourceEventRef, RunRef: payload.RunRef, Status: payload.Status,
		TerminationReason: payload.TerminationReason, SystemAsOf: payload.SystemAsOf,
		FinishedAt: payload.FinishedAt, ResultSummaryRef: payload.ResultSummaryRef,
		TemplateRef: payload.TemplateRef, TemplateVersion: payload.TemplateVersion,
	}, nil
}
