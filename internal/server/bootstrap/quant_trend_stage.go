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

// Quant Trend Stage 的 Server 组合。
//
// Output Registry 版本在 Registry Set 内必须唯一（Set 以 version 为键），
// 因此这里使用与 News(1.0.0/1.2.0)、SMA20(1.1.0)、Factor(1.3.0) 不同的独立版本。
// 模板身份常量指向 researchflow/bootstrap 的权威定义。
const (
	quantTrendWorkflowTemplateRef     = researchflowbootstrap.QuantTrendWorkflowTemplateRef
	quantTrendWorkflowTemplateVersion = researchflowbootstrap.QuantTrendWorkflowTemplateVersion
	quantTrendRetryPolicyRef          = researchflowbootstrap.QuantTrendRetryPolicyRef
)

type quantTrendStageComposition struct {
	adapter          *quantstagecontract.TrendAdapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowapplication.StageExecutor
	registry         *researchflowbootstrap.StageOutputRegistry
	parameterSchemas *researchflowbootstrap.ParameterSchemaStore
	applicability    researchflowbootstrap.ApplicabilityEvaluator
	providerCodes    []string
}

func newQuantTrendStageComposition(
	dataModule *marketdatabootstrap.Module,
	repository quantbootstrap.ResultRepository,
) (*quantTrendStageComposition, error) {
	if dataModule == nil {
		return nil, errors.New("Quant Trend Stage requires the Data Module")
	}
	allowedProviderCodes := quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)
	if len(allowedProviderCodes) == 0 {
		return nil, nil
	}
	dataAdapter, err := newQuantDataSnapshotAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant Data Snapshot adapter: %w", err)
	}
	adapter, err := quantbootstrap.NewTrendStageAdapter(
		dataAdapter, dataAdapter, repository, func() time.Time { return time.Now().UTC() },
	)
	if err != nil {
		return nil, fmt.Errorf("create Quant Trend Stage through Quant Bootstrap: %w", err)
	}
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.TrendStageOutputDescriptor())
	if err != nil {
		return nil, fmt.Errorf("create Quant Trend Output Registry: %w", err)
	}

	return &quantTrendStageComposition{
		adapter:       adapter,
		repository:    repository,
		executor:      quantTrendStageExecutor{adapter: adapter},
		registry:      registry,
		providerCodes: append([]string(nil), allowedProviderCodes...),
	}, nil
}

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildQuantTrendWorkflowTemplate(
	stage *quantTrendStageComposition,
	policies *researchflowbootstrap.ResourcePolicyStore,
) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildQuantTrendWorkflowTemplate(
		stage.registry, policies, stage.parameterSchemas, stage.applicability,
		researchflowbootstrap.QuantStageTemplateIdentity{
			RegistryVersion:         quantbootstrap.TrendStageOutputRegistryVersion,
			StageCode:               quantbootstrap.QuantTrendStageCode,
			OutputType:              quantbootstrap.TrendOutputType,
			SchemaVersion:           quantbootstrap.TrendSchemaVersion,
			PayloadSchemaRef:        quantbootstrap.TrendPayloadSchemaRef,
			QualitySummarySchemaRef: quantbootstrap.TrendQualitySchemaRef,
			ProviderCode:            quantbootstrap.QuantProviderCode,
		},
	)
}

type quantTrendStageAdapter = quantbootstrap.TrendStageAdapter

type quantTrendStageExecutor struct{ adapter quantTrendStageAdapter }

func (executor quantTrendStageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	next, err := quantbootstrap.NewQuantTrendStageExecutor(executor.adapter)
	if err != nil {
		return researchflowapplication.StageExecutionResult{}, err
	}
	return researchflowapplication.AdaptStagePortExecutor(next).ExecuteStage(ctx, request)
}
