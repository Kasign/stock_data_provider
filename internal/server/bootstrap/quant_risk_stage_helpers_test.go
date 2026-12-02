package bootstrap

import (
	"context"
	"errors"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"

	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

const quantRiskDecisionPurpose = quantbootstrap.QuantRiskDecisionPurpose

type quantRiskStageComposition struct {
	adapter          *quantstagecontract.RiskAdapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowbootstrap.StageExecutor
	registry         *researchflowbootstrap.StageOutputRegistry
	parameterSchemas *researchflowbootstrap.ParameterSchemaStore
	applicability    researchflowbootstrap.ApplicabilityEvaluator
}

func newQuantRiskStageComposition(
	dataModule *marketdatabootstrap.Module,
	repository quantbootstrap.ResultRepository,
) (*quantRiskStageComposition, error) {
	if dataModule == nil {
		return nil, errors.New("Quant Risk Stage requires the Data Module")
	}
	if repository == nil {
		return nil, errors.New("Quant Risk Stage requires the module Result Repository")
	}
	if len(quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)) == 0 {
		return nil, nil
	}
	return &quantRiskStageComposition{repository: repository}, nil
}

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。

type quantRiskStageAdapter = quantbootstrap.RiskStageAdapter

type quantRiskStageExecutor struct{ adapter quantRiskStageAdapter }

func (executor quantRiskStageExecutor) ExecuteStage(ctx context.Context, request researchflowbootstrap.StageExecutionRequest) (researchflowbootstrap.StageExecutionResult, error) {
	next, err := quantbootstrap.NewQuantRiskStageExecutor(executor.adapter)
	if err != nil {
		return researchflowbootstrap.StageExecutionResult{}, err
	}
	return researchflowbootstrap.AdaptStagePortExecutor(next).ExecuteStage(ctx, request)
}
