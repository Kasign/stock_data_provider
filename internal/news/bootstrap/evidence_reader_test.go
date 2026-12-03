package bootstrap

import "testing"

func TestNewResearchEvidenceReaderRequiresRepository(t *testing.T) {
	if _, err := newResearchEvidenceReader(nil); err == nil {
		t.Fatal("internal News Evidence reader accepted a nil Repository")
	}
}
