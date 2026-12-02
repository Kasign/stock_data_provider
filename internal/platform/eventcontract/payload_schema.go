// Package eventcontract defines transport-neutral descriptors for producer-owned event payload schemas.
package eventcontract

// PayloadSchema is an immutable producer-owned event payload schema supplied
// to Notification during root composition. Schema contains the exact JSON
// Schema document bytes; consumers must not reinterpret producer business rules.
type PayloadSchema struct {
	EventType    string
	Version      string
	SourceModule string
	Schema       []byte
}
