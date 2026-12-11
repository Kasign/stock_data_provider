package bootstrap

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// quantResearchWorkflowTemplateFingerprint 冻结 quant.research 当前版本的
// 定义摘要（template.Fingerprint 会序列化全部执行语义字段）。
//
// MySQLTemplateRegistry.Publish 是 insert-only：同一 Ref+Version 下 fingerprint
// 不同会返回 ErrWorkflowTemplateConflict，Server 启动装配直接失败。那条约束只在
// 已有发布行的环境（真实 MariaDB）才会触发，干净库的 CI 捕捉不到。
//
// 当前正式版本仍为 quant.research@1.0.0；Risk 单 Stage Output Registry 的版本变化不改变组合模板绑定的合并 Registry 2.0.0。本测试是运行期约束在本地测试中的镜像。修改 quant.research 的任何执行语义
// （Stage 组合、Retry、Propagation、OutputRegistryVersion、输出类型等）时，必须：
//  1. 升 quantResearchWorkflowTemplateVersion（不兼容语义变更升主版本）；
//  2. 把这里冻结的指纹更新为新值。
//
// 只改定义不改版本、或只改版本不更新指纹，都会让本测试失败。
const quantResearchWorkflowTemplateFingerprint = "034ebe24f035b1ac132fc4fceef9d749f5f149156f40795392b73e15e77b5280"

func TestQuantResearchTemplateFingerprintBindsToItsVersion(t *testing.T) {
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
	if value.Version != quantResearchWorkflowTemplateVersion {
		t.Fatalf("quant.research version = %q, want %q",
			value.Version, quantResearchWorkflowTemplateVersion)
	}
	fingerprint, err := template.Fingerprint(*value)
	if err != nil {
		t.Fatalf("fingerprint quant.research: %v", err)
	}
	if fingerprint != quantResearchWorkflowTemplateFingerprint {
		t.Fatalf("quant.research@%s 的冻结指纹已变化：实际 %q，冻结 %q。"+
			"模板定义变更必须同时升 quantResearchWorkflowTemplateVersion 并更新该常量，"+
			"否则已发布该版本的环境会因 fingerprint 不一致拒绝启动",
			value.Version, fingerprint, quantResearchWorkflowTemplateFingerprint)
	}
}

func TestQuantRiskTemplateVersionTracksItsOutputRegistryOnly(t *testing.T) {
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
	if risk.Version != "2.0.1" || risk.OutputRegistryVersion != "2.0.1" {
		t.Fatalf("Risk template identity/registry = %s/%s, want 2.0.1/2.0.1",
			risk.Version, risk.OutputRegistryVersion)
	}
	if len(risk.Stages) != 1 || risk.Stages[0].Retry.Ref != "quant.risk.retry@2.0.0" {
		t.Fatalf("Risk RetryPolicy identity changed without a policy behavior change: %+v", risk.Stages)
	}
	if combined.Version != "1.0.0" || combined.OutputRegistryVersion != "2.0.0" {
		t.Fatalf("combined Quant template was unnecessarily versioned with the single-Stage Registry: %s/%s",
			combined.Version, combined.OutputRegistryVersion)
	}
	for _, stage := range combined.Stages {
		if stage.Code == "quant.risk" && stage.Retry.Ref != "quant.risk.retry@2.0.0" {
			t.Fatalf("combined Quant template Risk RetryPolicy identity = %q, want quant.risk.retry@2.0.0",
				stage.Retry.Ref)
		}
	}
}
