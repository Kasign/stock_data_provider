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
// 1.0.0 -> 2.0.0：四个 Stage 的 on_blocked 由 fail 改为 partial（输入不可用只
// 阻断该 Stage，Run 可终态 partial）。Run 终态集合扩大属消费方可见的不兼容
// 变更，故升主版本；report.research 仍 fail-closed，不跟随。
const (
	quantResearchWorkflowTemplateRef     = "quant.research"
	quantResearchWorkflowTemplateVersion = "2.0.0"
)

// quantResearchTemplateContract 聚合 quant.research 模板从 Quant 模块注入的
// 冻结 Stage 身份与 output descriptor。字段值由 Server 组合根从 quantbootstrap
// 的权威常量填充，本模块只消费、不复制定义。
type quantResearchTemplateContract struct {
	SMAOutputRegistryVersion    string
	FactorOutputRegistryVersion string
	TrendOutputRegistryVersion  string
	RiskOutputRegistryVersion   string
	CombinedRegistryVersion     string
	SMAStageCode                string
	FactorStageCode             string
	TrendStageCode              string
	RiskStageCode               string
	StageDescriptors            []stageport.OutputRegistryDescriptor
	StageDiscriminators         [][3]string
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

// quantResearchPropagation 与四个单 Stage Quant 模板及决策 D5 保持一致：
// degraded 被接受，其余非成功态一律 Fail。risk 的 reject 是携带
// decision_status=reject 的成功 Stage，不会走 degraded 路径。
func quantResearchPropagation() template.PropagationPolicy {
	return template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept,
		OnSkipped:  domain.PropagateFail,
		OnFailed:   domain.PropagateFail,
		OnTimedOut: domain.PropagateFail,
		OnBlocked:  domain.PropagateFail,
	}
}

// quantResearchPartialPropagation 用于单标的四 Stage 聚合：某个 Stage 的输入
// 不可用只阻断它自己，Run 记为 partial，其余 Stage 仍按自己的输入独立判定。
// 四 Stage 的输入窗口互不相同（sma/factor 约 60 天、trend 约 120 天、risk 读
// 交易状态），共享同一份数据缺口时才会同时 blocked；执行失败仍按 Fail 传播。
//
// report.research 继续使用 fail-closed 的 quantResearchPropagation：完整报告
// 要求四个量化输入齐备，不能用 partial 报告冒充完整报告。
func quantResearchPartialPropagation() template.PropagationPolicy {
	propagation := quantResearchPropagation()
	propagation.OnBlocked = domain.PropagatePartial
	return propagation
}

// quantResearchRetry 为合并模板中的单个 Stage 构造一致的有界 retry 策略。
// MaxAttempts=1 与空 retry codes 与单 Stage 模板相同；每个 Stage 的超时
// 沿用对应单 Stage 模板的冻结值。
func quantResearchRetry(ref string, attemptTimeoutMS int64) template.RetryPolicy {
	return template.RetryPolicy{
		Ref:                  ref,
		MaxAttempts:          1,
		RetryableReasonCodes: []string{},
		Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
		AttemptTimeoutMS:     attemptTimeoutMS,
	}
}

// buildQuantResearchWorkflowTemplate 构建四 Stage 并行模板。
// preflight 的 stage 携带已构造好的单 Stage Registry；合并 Registry 在此构造，
// 模板引用其版本。只有四个 Quant Stage 全部配置时才装配该模板。
func buildQuantResearchWorkflowTemplate(
	sma, factor, trend, risk *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	contract quantResearchTemplateContract,
) (template.WorkflowTemplate, *stageoutput.Registry, error) {
	if sma == nil || factor == nil || trend == nil || risk == nil || policies == nil {
		return template.WorkflowTemplate{}, nil, errors.New("quant.research template prerequisites are incomplete")
	}
	if sma.Version() != contract.SMAOutputRegistryVersion ||
		factor.Version() != contract.FactorOutputRegistryVersion ||
		trend.Version() != contract.TrendOutputRegistryVersion ||
		risk.Version() != contract.RiskOutputRegistryVersion {
		return template.WorkflowTemplate{}, nil, errors.New("quant.research Stage Output Registries do not match their frozen versions")
	}
	combined, err := buildQuantResearchOutputRegistry(
		contract.StageDescriptors, contract.StageDiscriminators, contract.CombinedRegistryVersion,
	)
	if err != nil {
		return template.WorkflowTemplate{}, nil, err
	}
	propagation := quantResearchPartialPropagation()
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
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantSMA20ApplicabilityRuleRef, RuleVersion: quantSMA20ApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantSMA20RetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.FactorStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantFactorApplicabilityRuleRef, RuleVersion: quantFactorApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantFactorRetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.TrendStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantTrendApplicabilityRuleRef, RuleVersion: quantTrendApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantTrendRetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.RiskStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion,
				},
				Retry:       quantResearchRetry(quantRiskRetryPolicyRef, 60000),
				Propagation: propagation,
			},
		},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, nil, fmt.Errorf("validate quant.research workflow template: %w", err)
	}
	return value, combined, nil
}
