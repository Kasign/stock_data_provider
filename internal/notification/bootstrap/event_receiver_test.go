package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"

	"example.com/stock-analysis-flow/internal/notification/schema"
)

type testClock struct{}

func (testClock) Now() time.Time { return time.Now().UTC() }

func TestEventEnvelopeFingerprintUsesNotificationDomainContract(t *testing.T) {
	envelope := EventEnvelope{
		EventID: "event_001", EventType: "researchflow.run.terminal", SchemaVersion: "1.0.0",
		SourceModule: "researchflow", OccurredAt: "2026-11-06T04:10:00Z",
		PublishedAt: "2026-11-06T04:10:01Z", SubjectRef: "run_001",
		IdempotencyKey: "run-terminal:run_001", CorrelationID: "corr_001",
		Payload: json.RawMessage(`{"status":"succeeded"}`),
	}
	digest, err := envelope.CalculatePayloadFingerprint()
	if err != nil {
		t.Fatalf("CalculatePayloadFingerprint() error = %v", err)
	}
	envelope.PayloadFingerprint = digest
	if err := envelope.VerifyPayloadFingerprint(); err != nil {
		t.Fatalf("VerifyPayloadFingerprint() error = %v", err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"event_id":"event_001"`) || !strings.Contains(string(raw), `"payload_fingerprint"`) {
		t.Fatalf("Bootstrap EventEnvelope JSON shape is incomplete: %s", raw)
	}
}

func TestNewEventReceiverRequiresDatabase(t *testing.T) {
	if _, err := NewEventReceiver(nil, nil, schema.ResourceLimits{}, nil, nil); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil database")
	}
}

func TestNewEventReceiverRequiresSchemaFilesystem(t *testing.T) {
	if _, err := NewEventReceiver(&sql.DB{}, nil, schema.ResourceLimits{}, nil, testClock{}); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil schema filesystem")
	}
}

func TestNewEventReceiverRequiresClock(t *testing.T) {
	if _, err := NewEventReceiver(&sql.DB{}, fstest.MapFS{}, schema.ResourceLimits{}, nil, nil); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil clock")
	}
}

type fakeApplicationEventReceiver struct{}

func (fakeApplicationEventReceiver) Receive(context.Context, []byte) (application.ReceiveEventResult, error) {
	return application.ReceiveEventResult{EventID: "event_001", AcceptedAt: time.Date(2026, 12, 3, 1, 2, 3, 0, time.UTC), Duplicate: true}, nil
}

func TestEventReceiverReturnsBootstrapOwnedResult(t *testing.T) {
	var receiver EventReceiver = eventReceiver{next: fakeApplicationEventReceiver{}}
	result, err := receiver.Receive(context.Background(), []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if result.EventID != "event_001" || !result.Duplicate || result.AcceptedAt.IsZero() {
		t.Fatalf("unexpected Bootstrap receive result: %+v", result)
	}
}
