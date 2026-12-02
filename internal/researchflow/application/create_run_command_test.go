package application

import (
	"encoding/json"
	"testing"
)

func TestCreateRunCommandDomainConversionPreservesNilAndEmptyCollections(t *testing.T) {
	for _, test := range []struct {
		name    string
		refs    []string
		wantNil bool
	}{
		{name: "nil", refs: nil, wantNil: true},
		{name: "empty", refs: []string{}, wantNil: false},
		{name: "populated", refs: []string{"snapshot_1"}, wantNil: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			command := CreateRunCommand{
				SchemaVersion: "1.0.0", IdempotencyKey: "idem_1",
				TemplateRef: "daily", TemplateVersion: "1.0.0",
				InputSnapshotRefs: test.refs, Parameters: json.RawMessage(`{}`),
			}
			got := command.domainCommand()
			if (got.InputSnapshotRefs == nil) != test.wantNil {
				t.Fatalf("nil/empty distinction lost: %#v", got.InputSnapshotRefs)
			}
			if len(test.refs) > 0 {
				got.InputSnapshotRefs[0] = "changed"
				if command.InputSnapshotRefs[0] != "snapshot_1" {
					t.Fatal("Domain command must not share mutable input slice")
				}
			}
		})
	}
}
