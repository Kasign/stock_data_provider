package bootstrap

import "testing"

func TestNewResearchEvidenceQueryRequiresRepository(t *testing.T) {
	if _, err := NewResearchEvidenceQuery(nil, "active", nil); err == nil {
		t.Fatal("News Evidence query accepted a nil Repository")
	}
}
