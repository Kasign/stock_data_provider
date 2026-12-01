package bootstrap

import (
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildNewsFeedWorkflowTemplate(
	stage *newsFeedStageComposition,
	policies *researchflowbootstrap.ResourcePolicyStore,
	schemas *researchflowbootstrap.ParameterSchemaStore,
	applicability researchflowbootstrap.ApplicabilityEvaluator,
) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildNewsFeedWorkflowTemplate(
		stage.registry, policies, schemas, applicability,
		newsFeedStageOutputRegistryVersion, stage.resourceRefs,
	)
}

// 保留常量别名供 Server 组合根读取（权威定义在 researchflow/bootstrap）。
const (
	newsFeedWorkflowTemplateRef     = researchflowbootstrap.NewsFeedWorkflowTemplateRef
	newsFeedWorkflowTemplateVersion = researchflowbootstrap.NewsFeedWorkflowTemplateVersion
	newsFeedRetryPolicyRef          = researchflowbootstrap.NewsFeedRetryPolicyRef
)
