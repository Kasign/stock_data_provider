package bootstrap

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestQuantResearchTemplateFingerprintBindsCurrentDefinition(t *testing.T) {
	declaration := workflowTestQuantCapabilities()
	policies, err := BuildModuleResourcePolicies(declaration)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies)
	if err != nil {
		t.Fatal(err)
	}
	var value *template.WorkflowTemplate
	for index := range set.templates {
		if set.templates[index].Ref == quantResearchWorkflowTemplateRef {
			value = &set.templates[index]
			break
		}
	}
	if value == nil {
		t.Fatal("module workflow set is missing quant.research")
	}
	if value.OutputRegistryFingerprint == "" {
		t.Fatal("quant.research has no Output Registry fingerprint")
	}
	first, err := template.Fingerprint(*value)
	if err != nil {
		t.Fatalf("fingerprint quant.research: %v", err)
	}
	second, err := template.Fingerprint(*value)
	if err != nil {
		t.Fatalf("repeat fingerprint quant.research: %v", err)
	}
	if len(first) != 64 || first != second {
		t.Fatalf("quant.research fingerprint is not a stable SHA-256: first=%q second=%q", first, second)
	}
}

func TestQuantRiskTemplateUsesCurrentOutputRegistryFingerprint(t *testing.T) {
	declaration := workflowTestQuantCapabilities()
	policies, err := BuildModuleResourcePolicies(declaration)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet([]stageport.ModuleCapabilities{declaration}, policies)
	if err != nil {
		t.Fatal(err)
	}
	var risk, combined *template.WorkflowTemplate
	for index := range set.templates {
		switch set.templates[index].Ref {
		case quantRiskWorkflowTemplateRef:
			risk = &set.templates[index]
		case quantResearchWorkflowTemplateRef:
			combined = &set.templates[index]
		}
	}
	if risk == nil || combined == nil {
		t.Fatalf("workflow set missing Risk or combined Quant template: %+v", set.TemplateSummaries())
	}
	if risk.OutputRegistryFingerprint == "" || combined.OutputRegistryFingerprint == "" {
		t.Fatal("Risk or combined Quant template is missing its current Output Registry fingerprint")
	}
	if len(risk.Stages) != 1 || risk.Stages[0].Retry.Ref != "quant.risk.retry" {
		t.Fatalf("Risk retry policy identity is not stable: %+v", risk.Stages)
	}
	for _, stage := range combined.Stages {
		if stage.Code == "quant.risk" && stage.Retry.Ref != "quant.risk.retry" {
			t.Fatalf("combined Quant template Risk retry policy identity = %q", stage.Retry.Ref)
		}
	}
}
