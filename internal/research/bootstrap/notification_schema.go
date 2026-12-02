package bootstrap

import (
	_ "embed"

	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

//go:embed schema/research-event-lifecycle-changed-1.0.0.schema.json
var researchEventLifecyclePayloadSchema []byte

// NotificationPayloadSchemas returns Research-owned event payload schemas.
func NotificationPayloadSchemas() []eventcontract.PayloadSchema {
	return []eventcontract.PayloadSchema{{
		EventType:    "research.event.lifecycle_changed",
		Version:      "1.0.0",
		SourceModule: "research",
		Schema:       append([]byte(nil), researchEventLifecyclePayloadSchema...),
	}}
}
