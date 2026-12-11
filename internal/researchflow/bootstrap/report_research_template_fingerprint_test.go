package bootstrap

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// reportResearchWorkflowTemplateFingerprint 冻结 report.research@1.0.0 当前正式版本的定义摘要。
// 同一 Ref+Version 不允许发布不同 Fingerprint；修改报告模板执行语义时必须升级正式版本并更新本常量。
const reportResearchWorkflowTemplateFingerprint = "9bbc4b075d7d1fa54810fd2c58f85a316fc0067564de9224e5b51034982cbf34"

func TestReportResearchTemplateFingerprintBindsToItsVersion(t *testing.T) {
	value := reportResearchTemplate(t, buildReportResearchSet(t))
	if value.Version != reportResearchWorkflowTemplateVersion {
		t.Fatalf("report.research version = %q, want %q", value.Version, reportResearchWorkflowTemplateVersion)
	}
	fingerprint, err := template.Fingerprint(value)
	if err != nil {
		t.Fatalf("fingerprint report.research: %v", err)
	}
	if fingerprint != reportResearchWorkflowTemplateFingerprint {
		t.Fatalf("report.research@%s 的冻结指纹已变化：实际 %q，冻结 %q。"+
			"模板定义变更必须同时升级 reportResearchWorkflowTemplateVersion 并更新该常量，"+
			"否则已发布该版本的环境会因 fingerprint 不一致拒绝启动",
			value.Version, fingerprint, reportResearchWorkflowTemplateFingerprint)
	}
}
