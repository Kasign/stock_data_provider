package result

import (
	"encoding/json"
	"testing"
)

func TestRiskPayloadAcceptsCurrentExplanationFields(t *testing.T) {
	payload, err := NewRiskPayload(decisionWithExplanation())
	if err != nil {
		t.Fatalf("NewRiskPayload() rejected current explanation fields: %v", err)
	}
	if !supportedPayloadValue(payload) || payload.resultType() != "risk" {
		t.Fatalf("risk payload is not registered: %T", payload)
	}
	raw, err := payload.marshalPayload()
	if err != nil {
		t.Fatalf("marshal current risk payload: %v", err)
	}
	decoded, err := DecodePayload("risk", raw)
	if err != nil {
		t.Fatalf("DecodePayload() rejected current risk payload: %v", err)
	}
	got, ok := decoded.(RiskPayload)
	if !ok {
		t.Fatalf("decoded payload type = %T, want RiskPayload", decoded)
	}
	if len(got.Decision().Reasons) != len(payload.Decision().Reasons) {
		t.Fatalf("decoded risk reasons = %+v, want %+v", got.Decision().Reasons, payload.Decision().Reasons)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if _, exists := roundTrip["schema_version"]; exists {
		t.Fatal("current risk payload still exposes an internal schema version")
	}
}
