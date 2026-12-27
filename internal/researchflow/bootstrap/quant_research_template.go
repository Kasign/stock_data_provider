package bootstrap

import (
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// quant.research 模板的冻结身份常量由本模块拥有。
//
// 版本号与模板定义严格绑定：MySQLTemplateRegistry.Publish 是 insert-only，
// 同一 Ref+Version 下 fingerprint 不同会返回 ErrWorkflowTemplateConflict，启动
// 装配直接失败。因此任何执行语义变更都必须升版本，不能原地改同一版本。
//
// 当前模板包含四个独立 Quant Stage 和一个可选策略 Stage；策略 Stage 等待 SMA20/Factor 结束，
// 但这两个输入是可选的，失败时仍允许策略读取 Run 中已经成功发布的其他指标。
// 开发阶段的中间版本不作为生产兼容版本；后续只对正式发布后的契约变化升级。
const (
	quantResearchWorkflowTemplateRef     = "quant.research"
	quantResearchWorkflowTemplateVersion = "1.4.1"
)

// quantResearchTemplateContract 聚合 quant.research 模板从 Quant 模块注入的
// 冻结 Stage 身份与 output descriptor。字段值由 Server 组合根从 quantbootstrap
// 的权威常量填充，本模块只消费、不复制定义。
type quantResearchTemplateContract struct {
	SMAOutputRegistryVersion      string
	FactorOutputRegistryVersion   string
	TrendOutputRegistryVersion    string
	RiskOutputRegistryVersion     string
	StrategyOutputRegistryVersion string
	CombinedRegistryVersion       string
	SMAStageCode                  string
	FactorStageCode               string
	TrendStageCode                string
	RiskStageCode                 string
	StrategyStageCode             string
	StageDescriptors              []stageport.OutputRegistryDescriptor
	StageDiscriminators           [][3]string
}

// buildQuantResearchOutputRegistry 构建 quant.research 模板的合并 Output Registry。
// Entry 直接来自四个单 Stage 的 descriptor，保证每个判别项与校验器只有单一权威；
// 若在此手抄 Entry，单 Stage 契约发生漂移时将无法被发现。
func buildQuantResearchOutputRegistry(
	descriptors []stageport.OutputRegistryDescriptor,
	discriminators [][3]string,
	registryVersion string,
) (*stageoutput.Registry, error) {
	entries := make([]stageport.OutputEntry, 0, len(descriptors))
	for i, descriptor := range descriptors {
		if len(descriptor.Entries) != 1 {
			return nil, fmt.Errorf("combined Quant Output Registry: descriptor %d has %d entries, want 1", i, len(descriptor.Entries))
		}
		entry := descriptor.Entries[0]
		d := discriminators[i]
		if entry.StageCode != d[0] || entry.OutputType != d[1] || entry.SchemaVersion != d[2] {
			return nil, fmt.Errorf("combined Quant Output Registry: entry mismatch %s/%s@%s", d[0], d[1], d[2])
		}
		entries = append(entries, entry)
	}
	registry, err := application.BuildStageOutputRegistry(stageport.OutputRegistryDescriptor{
		Version: registryVersion,
		Entries: entries,
	})
	if err != nil {
		return nil, fmt.Errorf("build combined Quant Output Registry: %w", err)
	}
	return registry, nil
}

// quantResearchPartialPropagation 用于 SMA20、Trend 和 Risk 等可选分析 Stage：
// 这些分析缺失时 Run 记为 partial，其余 Stage 继续产出结果。
// degraded 结果仍是可用输出，按现有规则接受；全部 Stage 都没有可用输出时 Run failed。
// risk 的 reject 是携带 decision_status=reject 的成功 Stage，不会改变执行传播状态。
func quantResearchPartialPropagation() template.PropagationPolicy {
	return template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept,
		OnSkipped:  domain.PropagatePartial,
		OnFailed:   domain.PropagatePartial,
		OnTimedOut: domain.PropagatePartial,
		OnBlocked:  domain.PropagatePartial,
	}
}

// quantResearchRetry 为合并模板中的单个 Stage 构造一致的有界 retry 策略。
// MaxAttempts=2 为 Worker 进程异常退出后的过期 Lease 留一次恢复机会；空 retry codes 不会重试普通业务错误。
func quantResearchRetry(ref string) template.RetryPolicy {
	return template.RetryPolicy{
		Ref:                  ref,
		MaxAttempts:          2,
		RetryableReasonCodes: []string{},
		Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
	}
}

// buildQuantResearchWorkflowTemplate 构建 Quant 研究模板；策略 Stage 等待 SMA20 和 Factor 结束，
// 但它们是可选指标来源，不要求两个 Stage 都成功。
// preflight 的 stage 携带已构造好的单 Stage Registry；合并 Registry 在此构造，
// 模板引用其版本。四个基础 Quant Stage 与策略 Stage 都已装配时才生成该模板。
func buildQuantResearchWorkflowTemplate(
	sma, factor, trend, risk, strategy *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	contract quantResearchTemplateContract,
) (template.WorkflowTemplate, *stageoutput.Registry, error) {
	if sma == nil || factor == nil || trend == nil || risk == nil || strategy == nil || policies == nil {
		return template.WorkflowTemplate{}, nil, errors.New("quant.research template prerequisites are incomplete")
	}
	if sma.Version() != contract.SMAOutputRegistryVersion ||
		factor.Version() != contract.FactorOutputRegistryVersion ||
		trend.Version() != contract.TrendOutputRegistryVersion ||
		risk.Version() != contract.RiskOutputRegistryVersion ||
		strategy.Version() != contract.StrategyOutputRegistryVersion {
		return template.WorkflowTemplate{}, nil, errors.New("quant.research Stage Output Registries do not match their frozen versions")
	}
	combined, err := buildQuantResearchOutputRegistry(
		contract.StageDescriptors, contract.StageDiscriminators, contract.CombinedRegistryVersion,
	)
	if err != nil {
		return template.WorkflowTemplate{}, nil, err
	}
	propagation := quantResearchPartialPropagation()
	// Factor 指标集合由策略规则决定；空集合表示本次 Run 不需要 Factor，不应降低 Run 状态。
	factorPropagation := propagation
	factorPropagation.OnSkipped = domain.PropagateNoImpact
	value := template.WorkflowTemplate{
		Ref:                   quantResearchWorkflowTemplateRef,
		Version:               quantResearchWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    quantResearchParameterSchemaRef,
		ParameterScope:        template.ParameterScopePerStage,
		OutputRegistryVersion: combined.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{
			{
				Code:         contract.SMAStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantSMA20ApplicabilityRuleRef, RuleVersion: quantSMA20ApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantSMA20RetryPolicyRef),
				Propagation: propagation,
			},
			{
				Code:         contract.FactorStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantFactorApplicabilityRuleRef, RuleVersion: quantFactorApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantFactorRetryPolicyRef),
				Propagation: factorPropagation,
			},
			{
				Code:         contract.TrendStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantTrendApplicabilityRuleRef, RuleVersion: quantTrendApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantTrendRetryPolicyRef),
				Propagation: propagation,
			},
			{
				Code:         contract.RiskStageCode,
				Required:     false,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantRiskRetryPolicyRef),
				Propagation: propagation,
			},
			{
				Code:                    contract.StrategyStageCode,
				Required:                false,
				Dependencies:            []string{contract.SMAStageCode, contract.FactorStageCode},
				DependencyFailurePolicy: domain.DependencyFailureContinue,
				Applicability: template.ApplicabilityRule{
					RuleRef: quantStrategyApplicabilityRuleRef, RuleVersion: quantStrategyApplicabilityVersion,
				},
				Retry: quantResearchRetry("quant.strategy.evaluate.retry@1.0.1"),
				Propagation: template.PropagationPolicy{
					OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagateNoImpact,
					OnFailed: domain.PropagatePartial, OnTimedOut: domain.PropagatePartial,
					OnBlocked: domain.PropagatePartial,
				},
			},
		},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, nil, fmt.Errorf("validate quant.research workflow template: %w", err)
	}
	return value, combined, nil
}
