package bootstrap

import (
	_ "embed"

	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

//go:embed schema/quant-risk-decision-changed-1.0.0.schema.json
var quantRiskDecisionPayloadSchema []byte

// NotificationPayloadSchemas returns Quant-owned event payload schemas.
func NotificationPayloadSchemas() []eventcontract.PayloadSchema {
	return []eventcontract.PayloadSchema{{
		EventType:    "quant.risk_decision.changed",
		Version:      "1.0.0",
		SourceModule: "quant",
		Schema:       append([]byte(nil), quantRiskDecisionPayloadSchema...),
	}}
}
