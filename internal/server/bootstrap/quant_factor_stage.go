package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"

	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

// Quant Factor Stage 的 Server 组合。
//
// Output Registry 版本在 Registry Set 内必须唯一（Set 以 version 为键），
// 因此这里使用与 News(1.0.0/1.1.0/1.2.0) 和 Quant SMA20(1.1.0) 不同的独立版本。
// 模板身份常量指向 researchflow/bootstrap 的权威定义。
const (
	quantFactorWorkflowTemplateRef     = researchflowbootstrap.QuantFactorWorkflowTemplateRef
	quantFactorWorkflowTemplateVersion = researchflowbootstrap.QuantFactorWorkflowTemplateVersion
	quantFactorRetryPolicyRef          = researchflowbootstrap.QuantFactorRetryPolicyRef
)

type quantFactorStageComposition struct {
	adapter          *quantstagecontract.FactorAdapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowapplication.StageExecutor
	registry         *researchflowbootstrap.StageOutputRegistry
	parameterSchemas *researchflowbootstrap.ParameterSchemaStore
	applicability    researchflowbootstrap.ApplicabilityEvaluator
	providerCodes    []string
}

func newQuantFactorStageComposition(
	dataModule *marketdatabootstrap.Module,
	repository quantbootstrap.ResultRepository,
) (*quantFactorStageComposition, error) {
	if dataModule == nil {
		return nil, errors.New("Quant Factor Stage requires the Data Module")
	}
	allowedProviderCodes := quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)
	if len(allowedProviderCodes) == 0 {
		return nil, nil
	}
	dataAdapter, err := newQuantDataSnapshotAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant Data Snapshot adapter: %w", err)
	}
	adapter, err := quantbootstrap.NewFactorStageAdapter(
		dataAdapter, dataAdapter, repository, func() time.Time { return time.Now().UTC() },
	)
	if err != nil {
		return nil, fmt.Errorf("create Quant Factor Stage through Quant Bootstrap: %w", err)
	}
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.FactorStageOutputDescriptor())
	if err != nil {
		return nil, fmt.Errorf("create Quant Factor Output Registry: %w", err)
	}

	return &quantFactorStageComposition{
		adapter:       adapter,
		repository:    repository,
		executor:      quantFactorStageExecutor{adapter: adapter},
		registry:      registry,
		providerCodes: append([]string(nil), allowedProviderCodes...),
	}, nil
}

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildQuantFactorWorkflowTemplate(
	stage *quantFactorStageComposition,
	policies *researchflowbootstrap.ResourcePolicyStore,
) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildQuantFactorWorkflowTemplate(
		stage.registry, policies, stage.parameterSchemas, stage.applicability,
		researchflowbootstrap.QuantStageTemplateIdentity{
			RegistryVersion:         quantbootstrap.FactorStageOutputRegistryVersion,
			StageCode:               quantbootstrap.QuantFactorStageCode,
			OutputType:              quantbootstrap.FactorOutputType,
			SchemaVersion:           quantbootstrap.FactorSchemaVersion,
			PayloadSchemaRef:        quantbootstrap.FactorPayloadSchemaRef,
			QualitySummarySchemaRef: quantbootstrap.FactorQualitySchemaRef,
			ProviderCode:            quantbootstrap.QuantProviderCode,
		},
	)
}

type quantFactorStageAdapter = quantbootstrap.FactorStageAdapter

type quantFactorStageExecutor struct{ adapter quantFactorStageAdapter }

func (executor quantFactorStageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	next, err := quantbootstrap.NewQuantFactorStageExecutor(executor.adapter)
	if err != nil {
		return researchflowapplication.StageExecutionResult{}, err
	}
	return researchflowapplication.AdaptStagePortExecutor(next).ExecuteStage(ctx, request)
}
