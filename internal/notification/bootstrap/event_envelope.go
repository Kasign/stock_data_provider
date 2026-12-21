// Package bootstrap exposes Notification-owned transport contracts without exposing Domain types.
package bootstrap

import (
	"encoding/json"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

// EventEnvelope is the stable cross-module Notification transport DTO.
// Fingerprint calculation and verification are delegated to Notification Domain.
type EventEnvelope struct {
	EventID            string          `json:"event_id"`
	EventType          string          `json:"event_type"`
	SchemaVersion      string          `json:"schema_version"`
	SourceModule       string          `json:"source_module"`
	OccurredAt         string          `json:"occurred_at"`
	PublishedAt        string          `json:"published_at"`
	SubjectRef         string          `json:"subject_ref"`
	IdempotencyKey     string          `json:"idempotency_key"`
	CorrelationID      string          `json:"correlation_id"`
	PayloadFingerprint string          `json:"payload_fingerprint"`
	Payload            json.RawMessage `json:"payload"`
}

func (e EventEnvelope) domainEnvelope() domain.EventEnvelope {
	return domain.EventEnvelope{
		EventID: e.EventID, EventType: e.EventType, SchemaVersion: e.SchemaVersion,
		SourceModule: e.SourceModule, OccurredAt: e.OccurredAt, PublishedAt: e.PublishedAt,
		SubjectRef: e.SubjectRef, IdempotencyKey: e.IdempotencyKey,
		CorrelationID: e.CorrelationID, PayloadFingerprint: e.PayloadFingerprint,
		Payload: e.Payload,
	}
}

// CalculatePayloadFingerprint applies Notification's canonical fingerprint contract.
func (e EventEnvelope) CalculatePayloadFingerprint() (string, error) {
	return e.domainEnvelope().CalculatePayloadFingerprint()
}

// VerifyPayloadFingerprint verifies the fingerprint using Notification's canonical contract.
func (e EventEnvelope) VerifyPayloadFingerprint() error {
	return e.domainEnvelope().VerifyPayloadFingerprint()
}
