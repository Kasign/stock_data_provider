package result

import (
	"encoding/json"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/risk"
)

func decisionWithExplanation() risk.Decision {
	ruleRef := "rule:hard_gate"
	observed := json.RawMessage(`12.5`)
	expected := "0-10"
	remediation := "REDUCE_POSITION"
	return risk.Decision{
		DecisionID: "risk-decision-explanation-test",
		Status:     risk.DecisionReject, RuleSetVersion: "risk-rules",
		EvaluatedAt: "2026-11-09T01:00:00Z", SystemAsOf: "2026-11-09T00:59:00Z",
		Reasons: []risk.Reason{{
			Code: "HARD_GATE", Severity: risk.SeverityBlock, Status: risk.ReasonTriggered,
			SafeMessage: "硬门禁已触发", EvidenceRefs: []string{},
			RuleRef: &ruleRef, ObservedValue: observed, ExpectedRange: &expected, RemediationCode: &remediation,
		}},
		InputRefs: []string{},
	}
}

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

	decision := got.Decision()
	if len(decision.Reasons) != 1 || decision.Reasons[0].RuleRef == nil || *decision.Reasons[0].RuleRef != "rule:hard_gate" {
		t.Fatalf("decoded risk explanation fields = %+v", decision.Reasons)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if _, exists := roundTrip["schema_version"]; exists {
		t.Fatal("current risk payload still exposes an internal schema version")
	}
}
