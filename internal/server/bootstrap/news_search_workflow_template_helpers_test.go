package bootstrap

import (
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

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

const (
	newsSearchWorkflowTemplateRef             = researchflowbootstrap.NewsSearchWorkflowTemplateRef
	newsSearchWorkflowTemplateVersion         = researchflowbootstrap.NewsSearchWorkflowTemplateVersion
	newsSearchWorkflowTemplateWithFeedVersion = researchflowbootstrap.NewsSearchWorkflowTemplateWithFeedVersion
	newsSearchRetryPolicyRef                  = researchflowbootstrap.NewsSearchRetryPolicyRef
)
