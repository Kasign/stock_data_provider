package bootstrap

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestReportResearchTemplateFingerprintBindsCurrentDefinition(t *testing.T) {
	value := reportResearchTemplate(t, buildReportResearchSet(t))
	if value.OutputRegistryFingerprint == "" {
		t.Fatal("report.research has no Output Registry fingerprint")
	}
	first, err := template.Fingerprint(value)
	if err != nil {
		t.Fatalf("fingerprint report.research: %v", err)
	}
	second, err := template.Fingerprint(value)
	if err != nil {
		t.Fatalf("repeat fingerprint report.research: %v", err)
	}
	if len(first) != 64 || first != second {
		t.Fatalf("report.research fingerprint is not a stable SHA-256: first=%q second=%q", first, second)
	}
}
