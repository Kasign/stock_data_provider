package bootstrap

import (
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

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

const (
	newsFeedWorkflowTemplateRef     = researchflowbootstrap.NewsFeedWorkflowTemplateRef
	newsFeedWorkflowTemplateVersion = researchflowbootstrap.NewsFeedWorkflowTemplateVersion
	newsFeedRetryPolicyRef          = researchflowbootstrap.NewsFeedRetryPolicyRef
)
