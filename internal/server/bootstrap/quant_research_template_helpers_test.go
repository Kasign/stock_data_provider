package bootstrap

import (
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	// quant.research 模板的身份常量指向 researchflow/bootstrap 的权威定义。
	quantResearchWorkflowTemplateRef     = researchflowbootstrap.QuantResearchWorkflowTemplateRef
	quantResearchWorkflowTemplateVersion = researchflowbootstrap.QuantResearchWorkflowTemplateVersion
	// 1.8.0 is the next free Output Registry version after news 1.0.0/1.2.0,
	// sma20/factor/trend 1.1.0/1.3.0/1.4.0 and R2 risk 1.7.0. The previous
	// combined Set 1.6.0 remains frozen and is never replaced in place.
	quantResearchStageOutputRegistryVersion = researchflowbootstrap.QuantResearchCombinedOutputRegistryVersion
)

// quantResearchStageDescriptors 从 Quant 模块读取四个单 Stage 的权威 output descriptor。
func quantResearchStageDescriptors() []stageport.OutputRegistryDescriptor {
	return []stageport.OutputRegistryDescriptor{
		quantbootstrap.SMA20StageOutputDescriptor(),
		quantbootstrap.FactorStageOutputDescriptor(),
		quantbootstrap.TrendStageOutputDescriptor(),
		quantbootstrap.RiskStageOutputDescriptor(),
	}
}

// quantResearchStageDiscriminators 从 Quant 模块读取四个 Stage 的冻结判别项。
func quantResearchStageDiscriminators() [][3]string {
	return [][3]string{
		{quantbootstrap.QuantSMA20StageCode, quantbootstrap.SMA20OutputType, quantbootstrap.SMA20SchemaVersion},
		{quantbootstrap.QuantFactorStageCode, quantbootstrap.FactorOutputType, quantbootstrap.FactorSchemaVersion},
		{quantbootstrap.QuantTrendStageCode, quantbootstrap.TrendOutputType, quantbootstrap.TrendSchemaVersion},
		{quantbootstrap.QuantRiskStageCode, quantbootstrap.RiskOutputType, quantbootstrap.RiskSchemaVersion},
	}
}

// newQuantResearchOutputRegistry 保留 Server 侧入口，薄转发到 researchflow/bootstrap。
func newQuantResearchOutputRegistry() (*researchflowbootstrap.StageOutputRegistry, error) {
	return researchflowbootstrap.BuildQuantResearchOutputRegistry(
		quantResearchStageDescriptors(), quantResearchStageDiscriminators(),
		quantResearchStageOutputRegistryVersion,
	)
}

// 保留 Server 侧入口供组合根与测试读取；权威定义在 researchflow/bootstrap。
var quantResearchPropagation = researchflowbootstrap.QuantResearchPropagation

// buildQuantResearchWorkflowTemplate 保留原名原签名，薄转发到 researchflow/bootstrap。
func buildQuantResearchWorkflowTemplate(
	sma, factor, trend, risk *researchflowbootstrap.StageOutputRegistry,
	policies *researchflowbootstrap.ResourcePolicyStore,
) (researchflowbootstrap.WorkflowTemplate, *researchflowbootstrap.StageOutputRegistry, error) {
	return researchflowbootstrap.BuildQuantResearchWorkflowTemplate(
		sma, factor, trend, risk, policies,
		researchflowbootstrap.QuantResearchTemplateContract{
			SMAOutputRegistryVersion:    quantbootstrap.SMA20StageOutputRegistryVersion,
			FactorOutputRegistryVersion: quantbootstrap.FactorStageOutputRegistryVersion,
			TrendOutputRegistryVersion:  quantbootstrap.TrendStageOutputRegistryVersion,
			RiskOutputRegistryVersion:   quantbootstrap.RiskStageOutputRegistryVersion,
			CombinedRegistryVersion:     quantResearchStageOutputRegistryVersion,
			SMAStageCode:                quantbootstrap.QuantSMA20StageCode,
			FactorStageCode:             quantbootstrap.QuantFactorStageCode,
			TrendStageCode:              quantbootstrap.QuantTrendStageCode,
			RiskStageCode:               quantbootstrap.QuantRiskStageCode,
			StageDescriptors:            quantResearchStageDescriptors(),
			StageDiscriminators:         quantResearchStageDiscriminators(),
		},
	)
}
