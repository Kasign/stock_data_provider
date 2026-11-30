package resultvalidation

import (
	"errors"
	"encoding/json"
	"time"
)

var ErrInvalidRiskDecision = errors.New("invalid Researchflow RiskDecision")

type RiskReason struct {
	Code            string          `json:"code"`
	Severity        string          `json:"severity"`
	Status          string          `json:"status"`
	SafeMessage     string          `json:"safe_message"`
	RuleRef         *string         `json:"rule_ref,omitempty"`
	EvidenceRefs    []string        `json:"evidence_refs"`
	ObservedValue   json.RawMessage `json:"observed_value,omitempty"`
	ExpectedRange   *string         `json:"expected_range,omitempty"`
	RemediationCode *string         `json:"remediation_code,omitempty"`
}

// RiskDecision 是 Quant 权威 Decision 的组合只读投影视图，不提供独立校验或输入入口。
type RiskDecision struct {
	DecisionID     string       `json:"decision_id"`
	Status         string       `json:"status"`
	RuleSetVersion string       `json:"rule_set_version"`
	EvaluatedAt    time.Time    `json:"evaluated_at"`
	SystemAsOf     time.Time    `json:"system_as_of"`
	Reasons        []RiskReason `json:"reasons"`
	InputRefs      []string     `json:"input_refs"`
}
