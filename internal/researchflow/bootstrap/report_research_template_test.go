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

	if value.Version != reportResearchWorkflowTemplateVersion || value.OutputRegistryVersion != "3.1.0" {
		t.Fatalf("unexpected identity: %+v", value)
	}
	if value.ParameterScope != template.ParameterScopePerStage ||
		value.ParameterSchemaRef != reportResearchParameterSchemaRef {
		t.Fatalf("unexpected parameter binding: %+v", value)
	}
	if value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef {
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
		if stage.Required {
			t.Fatalf("stage %q must not fail the independent Run when unavailable", stage.Code)
		}
		if stage.Propagation.OnDegraded != domain.PropagatePartial ||
			stage.Propagation.OnFailed != domain.PropagatePartial ||
			stage.Propagation.OnTimedOut != domain.PropagatePartial ||
			stage.Propagation.OnBlocked != domain.PropagatePartial {
			t.Fatalf("stage %q must propagate independently as partial, got %+v", stage.Code, stage.Propagation)
		}
		if stage.Propagation.OnSkipped != domain.PropagatePartial {
			t.Fatalf("an unavailable independent Stage must produce a partial Run, got %+v", stage.Propagation)
		}
		seen[stage.Code] = true
	}
	if !seen[newsstagecontract.PrepareEvidenceStageCode] {
		t.Fatalf("report.research must include prepared News Evidence, got %v", seen)
	}
	// News、SMA、Factor、Trend 相互独立；任一缺失只降级 Run，不阻止其他 Stage。
	// Risk 只对完整报告必需：Projector 强制校验 Risk Stage 与 Risk Envelope；reject 是成功的业务结论，不是 Stage 失败。

	for _, stage := range value.Stages {
		if stage.Code != newsstagecontract.PrepareEvidenceStageCode {
			continue
		}
		if stage.Retry.MaxAttempts != 1 || len(stage.Retry.RetryableReasonCodes) != 0 {
			t.Fatalf("News Prepare Evidence must not retry provider collection: %+v", stage.Retry)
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
	stages[newsstagecontract.PrepareEvidenceStageCode] = map[string]any{
		"status": "empty", "news_ids": []any{}, "feed_news_count": 0, "search_status": "empty",
		"search_failure_code": "", "search_outcomes": []any{}, "search_candidate_count": 0,
		"search_ingested_count": 0, "search_ingest_failed_count": 0, "diagnostics": []any{},
	}
	valid, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), reportResearchParameterSchemaRef, valid); err != nil {
		t.Fatalf("News + Quant parameters must validate: %v", err)
	}

	delete(stages, newsstagecontract.PrepareEvidenceStageCode)
	missingNews, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), reportResearchParameterSchemaRef, missingNews); !errors.Is(err, parameterschema.ErrInvalidParameters) {
		t.Fatalf("missing News parameters must fail, got %v", err)
	}
}

func TestReportResearchParameterSchemaDocumentMatchesFile(t *testing.T) {
	documented, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", "report-research-parameters-1.1.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != reportResearchParameterSchemaDocument+"\n" {
		t.Fatal("report.research parameter Schema document and the embedded constant must match byte for byte")
	}
}


func TestNewsPrepareEvidenceParameterSchemaMatchesDocumentAndAcceptsFailureReasons(t *testing.T) {
	documented, err := os.ReadFile("../../../doc/researchflow/schema/news-prepare-evidence-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != newsPrepareEvidenceParameterSchemaDocument+"\\n" {
		t.Fatal("documented News Prepare Evidence parameter Schema drifted from the Researchflow registry")
	}

	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	parameters := json.RawMessage(`{
		"status":"partial",
		"news_ids":["news-1"],
		"feed_news_count":1,
		"search_status":"partial",
		"search_failure_code":"provider_partial_failure",
		"search_outcomes":[{
			"provider_code":"eastmoney",
			"status":"success",
			"candidate_count":2,
			"error_code":"",
			"retryable":false,
			"duration_ns":100,
			"observed_at":"2026-12-15T05:00:00Z",
			"ingest_status":"partial",
			"ingested_count":1,
			"ingest_failed_count":1,
			"ingest_failure_code":"candidate_ingest_failed",
			"ingest_failure_reasons":{"candidate_ingest_failed":1}
		}],
		"search_candidate_count":2,
		"search_ingested_count":1,
		"search_ingest_failed_count":1,
		"search_ingest_failure_reasons":{"candidate_ingest_failed":1},
		"diagnostics":[]
	}`)
	if _, err := validator.Validate(context.Background(), newsPrepareEvidenceParameterSchemaRef, parameters); err != nil {
		t.Fatalf("News Prepare Evidence parameters with per-provider failure reasons must validate: %v", err)
	}
}
