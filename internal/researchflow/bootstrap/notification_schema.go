package bootstrap

import (
	_ "embed"

	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

//go:embed schema/researchflow-run-terminal.schema.json
var researchflowTerminalPayloadSchema []byte

// NotificationPayloadSchemas returns Researchflow-owned event payload schemas.
func NotificationPayloadSchemas() []eventcontract.PayloadSchema {
	return []eventcontract.PayloadSchema{{
		EventType:    "researchflow.run.terminal",
		SourceModule: "researchflow",
		Schema:       append([]byte(nil), researchflowTerminalPayloadSchema...),
	}}
}
