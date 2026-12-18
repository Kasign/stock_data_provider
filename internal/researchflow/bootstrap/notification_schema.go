package bootstrap

import (
	_ "embed"

	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

//go:embed schema/researchflow-run-terminal-1.0.0.schema.json
var researchflowTerminalPayloadSchema []byte

// NotificationPayloadSchemas returns Researchflow-owned event payload schemas.
func NotificationPayloadSchemas() []eventcontract.PayloadSchema {
	return []eventcontract.PayloadSchema{{
		EventType:    "researchflow.run.terminal",
		Version:      "1.0.0",
		SourceModule: "researchflow",
		Schema:       append([]byte(nil), researchflowTerminalPayloadSchema...),
	}}
}
