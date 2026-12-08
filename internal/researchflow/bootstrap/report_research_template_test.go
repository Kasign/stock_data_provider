package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func buildReportResearchSet(t *testing.T) *ModuleWorkflowSet {
	t.Helper()
	declarations := []stageport.ModuleCapabilities{
		workflowTestNewsCapabilities(true),
		workflowTestQuantCapabilities(),
	}
	policies, err := BuildModuleResourcePolicies(declarations...)
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildModuleWorkflowSet(declarations, policies)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func reportResearchTemplate(t *testing.T, set *ModuleWorkflowSet) template.WorkflowTemplate {
	t.Helper()
	for _, value := range set.templates {
		if value.Ref == reportResearchWorkflowTemplateRef {
			return value
		}
	}
	t.Fatalf("report.research template is missing")
	return template.WorkflowTemplate{}
}

func TestReportResearchWorkflowTemplateShapeAndParallelism(t *testing.T) {
	value := reportResearchTemplate(t, buildReportResearchSet(t))

	if value.Version != reportResearchWorkflowTemplateVersion || value.OutputRegistryVersion != "2.0.0" {
		t.Fatalf("unexpected identity: %+v", value)
	}
	if value.ParameterScope != template.ParameterScopePerStage ||
		value.ParameterSchemaRef != reportResearchParameterSchemaRef {
		t.Fatalf("unexpected parameter binding: %+v", value)
	}
	if value.ResourcePolicyRef != resourcepolicy.ReportResearchCompositeRef {
		t.Fatalf("report.research must use the composite resource policy, got %q", value.ResourcePolicyRef)
	}
	if len(value.Stages) != 5 {
		t.Fatalf("stage count = %d, want 5", len(value.Stages))
	}
	seen := make(map[string]bool, len(value.Stages))
	for _, stage := range value.Stages {
		if len(stage.Dependencies) != 0 {
			t.Fatalf("stage %q must be independent (parallel), got %v", stage.Code, stage.Dependencies)
		}
        expectedRequired := stage.Code == "quant.risk"
        if stage.Required != expectedRequired { t.Fatalf("stage %q Required = %v, want %v", stage.Code, stage.Required, expectedRequired) }
        if stage.Propagation.OnDegraded != domain.PropagatePartial || stage.Propagation.OnFailed != domain.PropagatePartial || stage.Propagation.OnTimedOut != domain.PropagatePartial || stage.Propagation.OnBlocked != domain.PropagatePartial { t.Fatalf("stage %q must propagate independently as partial, got %+v", stage.Code, stage.Propagation) }
        if expectedRequired && stage.Propagation.OnSkipped != domain.PropagateFail { t.Fatalf("mandatory Risk cannot silently skip: %+v", stage.Propagation) }
        if !expectedRequired && stage.Propagation.OnSkipped != domain.PropagatePartial { t.Fatalf("optional stage skip must produce partial Run: %+v", stage.Propagation) }
        seen[stage.Code] = true
	}
	if !seen[newsstagecontract.CollectFeedsStageCode] {
		t.Fatalf("report.research must include News Feed, got %v", seen)
	}
	// News、SMA、Factor、Trend 相互独立；任一缺失只降级 Run，不阻止其他 Stage。
	// Risk 必须执行并产出权威决策；reject 是成功的业务结论，不是 Stage 失败。

	for _, stage := range value.Stages {
		if stage.Code != newsstagecontract.CollectFeedsStageCode {
			continue
		}
		if stage.Retry.MaxAttempts != 3 || len(stage.Retry.RetryableReasonCodes) != 1 {
			t.Fatalf("News Feed retry contract changed: %+v", stage.Retry)
		}
	}
}

func TestReportResearchParameterSchemaEnforcesBothDomains(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile(filepath.Join("../../../doc/researchflow/golden", "quant-research-parameters-1.0.0.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(golden, &document); err != nil {
		t.Fatal(err)
	}
	stages, ok := document["stages"].(map[string]any)
	if !ok {
		t.Fatal("golden has no stages envelope")
	}
	stages[newsstagecontract.CollectFeedsStageCode] = map[string]any{}
	valid, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), reportResearchParameterSchemaRef, valid); err != nil {
		t.Fatalf("News + Quant parameters must validate: %v", err)
	}

	delete(stages, newsstagecontract.CollectFeedsStageCode)
	missingNews, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), reportResearchParameterSchemaRef, missingNews); !errors.Is(err, parameterschema.ErrInvalidParameters) {
		t.Fatalf("missing News parameters must fail, got %v", err)
	}
}

func TestReportResearchParameterSchemaDocumentMatchesFile(t *testing.T) {
	documented, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", "report-research-parameters-1.0.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != reportResearchParameterSchemaDocument+"\n" {
		t.Fatal("report.research parameter Schema document and the embedded constant must match byte for byte")
	}
}
