package bootstrap

import (
	"testing"
)

func TestNewEvidenceImporterRequiresDependencies(t *testing.T) {
	if _, err := NewEvidenceImporter(nil, nil); err == nil {
		t.Fatal("Research Evidence Importer accepted incomplete dependencies")
	}
}
