package publicdto

import (
	"bytes"
	"encoding/json"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

func TestCreateRunRequestBuildsIndependentApplicationCommand(t *testing.T) {
	request := CreateRunRequest{
		SchemaVersion:     "1.0.0",
		IdempotencyKey:    "idem_1",
		TemplateRef:       "daily",
		TemplateVersion:   "1.0.0",
		InputSnapshotRefs: []string{"snapshot_1"},
		Parameters:        json.RawMessage(`{"symbol":"600000"}`),
	}
	command := request.ToApplicationCommand()
	if command.SchemaVersion != request.SchemaVersion ||
		command.IdempotencyKey != request.IdempotencyKey ||
		command.TemplateRef != request.TemplateRef ||
		command.TemplateVersion != request.TemplateVersion ||
		len(command.InputSnapshotRefs) != 1 ||
		!bytes.Equal(command.Parameters, request.Parameters) {
		t.Fatalf("Application command does not preserve request values: %#v", command)
	}
	command.InputSnapshotRefs[0] = "changed"
	command.Parameters[0] = '['
	if request.InputSnapshotRefs[0] != "snapshot_1" || request.Parameters[0] != '{' {
		t.Fatal("Application command must not share mutable request buffers")
	}
	var _ application.CreateRunCommand = command
}

func TestCreateRunRequestPreservesNilAndEmptyInputCollections(t *testing.T) {
	for _, input := range []struct {
		name    string
		refs    []string
		wantNil bool
	}{
		{name: "nil", refs: nil, wantNil: true},
		{name: "empty", refs: []string{}, wantNil: false},
	} {
		t.Run(input.name, func(t *testing.T) {
			got := (CreateRunRequest{InputSnapshotRefs: input.refs}).ToApplicationCommand()
			if (got.InputSnapshotRefs == nil) != input.wantNil {
				t.Fatalf("nil preservation mismatch: %#v", got.InputSnapshotRefs)
			}
		})
	}
}
