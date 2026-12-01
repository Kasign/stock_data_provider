package bootstrap

import (
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildNewsSearchWorkflowTemplate(
	stage *newsSearchStageComposition,
	policies *researchflowbootstrap.ResourcePolicyStore,
	schemas *researchflowbootstrap.ParameterSchemaStore,
	applicability researchflowbootstrap.ApplicabilityEvaluator,
) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildNewsSearchWorkflowTemplate(
		stage.registry, policies, schemas, applicability,
		newsSearchStageOutputRegistryVersion, newsFeedStageOutputRegistryVersion,
	)
}

// 保留常量别名供 Server 组合根读取（权威定义在 researchflow/bootstrap）。
const (
	newsSearchWorkflowTemplateRef             = researchflowbootstrap.NewsSearchWorkflowTemplateRef
	newsSearchWorkflowTemplateVersion         = researchflowbootstrap.NewsSearchWorkflowTemplateVersion
	newsSearchWorkflowTemplateWithFeedVersion = researchflowbootstrap.NewsSearchWorkflowTemplateWithFeedVersion
	newsSearchRetryPolicyRef                  = researchflowbootstrap.NewsSearchRetryPolicyRef
)
