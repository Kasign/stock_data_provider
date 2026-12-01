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

// Quant Risk Stage 的 Server 组合（执行清单 1.4 / QNT-010）。
//
// Output Registry 版本在 Registry Set 内必须唯一（Set 以 version 为键）。
// 证据引用随事实来源扩展而演进：R2 从 2 项扩为 4 项（2.0.0），
// 本次接入 price_limit 后再扩为 6 项（3.0.0）。旧 1.0.0/2.0.0 保留冻结。
// 本 Set 相应从 1.7.0 演进到 1.9.0（1.8.0 已由 quant.research 合并 Set 占用）。
//
// 本轮刻意**不**声明 hard_risk 门禁类型：组合根的 HardRiskGateRegistry 仍为 nil，
// 且 hard_risk 会进入 Run 终态判定，而当前决策恒 reject，声明它会让所有含此 Stage 的
// Run 必然失败。门禁类型与 Run 生命周期的绑定属独立治理动作。
// 模板身份常量指向 researchflow/bootstrap 的权威定义。
const (
	quantRiskWorkflowTemplateRef     = researchflowbootstrap.QuantRiskWorkflowTemplateRef
	quantRiskWorkflowTemplateVersion = researchflowbootstrap.QuantRiskWorkflowTemplateVersion
	quantRiskRetryPolicyRef          = researchflowbootstrap.QuantRiskRetryPolicyRef

	// quantRiskDecisionPurpose 是决策身份的引用用途前缀。
	quantRiskDecisionPurpose = "risk_decision"
)

type quantRiskStageComposition struct {
	adapter          *quantstagecontract.RiskAdapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowapplication.StageExecutor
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
	// 与其它 Quant Stage 同一门槛：Data 未配置任何行情 Provider 时 Quant 能力整体不装配。
	// 交易事实来自 Data 的 PIT 落库数据，不需要 Provider 白名单，但门槛保持一致可避免
	// 出现"只有风险门禁在线"的半装配状态。
	if len(quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)) == 0 {
		return nil, nil
	}
	factsAdapter, err := newQuantTradingFactsAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant trading-status facts adapter: %w", err)
	}
	orderBookAdapter, err := newQuantOrderBookFactsAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant order-book facts adapter: %w", err)
	}
	limitPoolAdapter, err := newQuantLimitPoolFactsAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant limit-pool facts adapter: %w", err)
	}
	if repository == nil {
		return nil, errors.New("Quant Risk Stage requires the module Result Repository")
	}
	adapter, err := quantbootstrap.NewRiskStageAdapter(
		factsAdapter, factsAdapter,
		orderBookAdapter, orderBookAdapter,
		limitPoolAdapter, limitPoolAdapter,
		quantRiskDecisionIDs{generator: researchflowIDGenerator{}},
		repository, func() time.Time { return time.Now().UTC() },
	)
	if err != nil {
		return nil, fmt.Errorf("create Quant Risk Stage through Quant Bootstrap: %w", err)
	}
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.RiskStageOutputDescriptor())
	if err != nil {
		return nil, fmt.Errorf("create Quant Risk Output Registry: %w", err)
	}

	return &quantRiskStageComposition{
		adapter:    adapter,
		repository: repository,
		executor:   quantRiskStageExecutor{adapter: adapter},
		registry:   registry,
	}, nil
}

// quantRiskDecisionIDs 把 Researchflow 的引用生成器适配为 Quant 的决策身份生成器。
// 决策身份必须外部生成：决策内容含评估时刻，不能与 payload 指纹互相推导。
type quantRiskDecisionIDs struct {
	generator researchflowapplication.IDGenerator
}

func (ids quantRiskDecisionIDs) NewDecisionID(ctx context.Context) (string, error) {
	if ids.generator == nil {
		return "", errors.New("Quant Risk decision identity generator is unavailable")
	}
	return ids.generator.NewRef(ctx, quantRiskDecisionPurpose)
}

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildQuantRiskWorkflowTemplate(
	stage *quantRiskStageComposition,
	policies *researchflowbootstrap.ResourcePolicyStore,
) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildQuantRiskWorkflowTemplate(
		stage.registry, policies, stage.parameterSchemas, stage.applicability,
		researchflowbootstrap.QuantStageTemplateIdentity{
			RegistryVersion:         quantbootstrap.RiskStageOutputRegistryVersion,
			StageCode:               quantbootstrap.QuantRiskStageCode,
			OutputType:              quantbootstrap.RiskOutputType,
			SchemaVersion:           quantbootstrap.RiskSchemaVersion,
			PayloadSchemaRef:        quantbootstrap.RiskPayloadSchemaRef,
			QualitySummarySchemaRef: quantbootstrap.RiskQualitySchemaRef,
			ProviderCode:            quantbootstrap.QuantProviderCode,
		},
	)
}

type quantRiskStageAdapter = quantbootstrap.RiskStageAdapter

type quantRiskStageExecutor struct{ adapter quantRiskStageAdapter }

func (executor quantRiskStageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	next, err := quantbootstrap.NewQuantRiskStageExecutor(executor.adapter)
	if err != nil {
		return researchflowapplication.StageExecutionResult{}, err
	}
	return researchflowapplication.AdaptStagePortExecutor(next).ExecuteStage(ctx, request)
}
