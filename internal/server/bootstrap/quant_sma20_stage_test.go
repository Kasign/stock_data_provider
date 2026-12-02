package bootstrap

import (
	"testing"

	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestBuildQuantSMA20WorkflowTemplateFreezesParametersResourcePolicyAndOutputRegistry(t *testing.T) {
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.SMA20StageOutputDescriptor())
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := newResearchflowParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	stage := &quantSMA20StageComposition{
		registry: registry, parameterSchemas: schemas,
		applicability: quantSMA20ApplicabilityEvaluator{},
		providerCodes: []string{"eastmoney"},
	}
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := buildQuantSMA20WorkflowTemplate(stage, policies)
	if err != nil {
		t.Fatal(err)
	}
	if workflow.Ref != quantSMA20WorkflowTemplateRef ||
		workflow.Version != quantSMA20WorkflowTemplateVersion ||
		workflow.OutputRegistryVersion != quantbootstrap.SMA20StageOutputRegistryVersion ||
		workflow.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef ||
		len(workflow.Stages) != 1 || workflow.Stages[0].Code != quantstage.SMA20StageCode ||
		workflow.RequiresHardRiskGate {
		t.Fatalf("unexpected Quant SMA20 workflow template: %+v", workflow)
	}
	if err := template.Validate(workflow, nil); err != nil {
		t.Fatalf("frozen Quant SMA20 workflow template is invalid: %v", err)
	}
}
