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
const (
	QuantResearchWorkflowTemplateRef     = "quant.research"
	QuantResearchWorkflowTemplateVersion = "1.0.0"
)

// QuantResearchTemplateContract 聚合 quant.research 模板从 Quant 模块注入的
// 冻结 Stage 身份与 output descriptor。字段值由 Server 组合根从 quantbootstrap
// 的权威常量填充，本模块只消费、不复制定义。
type QuantResearchTemplateContract struct {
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

// BuildQuantResearchOutputRegistry 构建 quant.research 模板的合并 Output Registry。
// Entry 直接来自四个单 Stage 的 descriptor，保证每个判别项与校验器只有单一权威；
// 若在此手抄 Entry，单 Stage 契约发生漂移时将无法被发现。
func BuildQuantResearchOutputRegistry(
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

// QuantResearchPropagation 与四个单 Stage Quant 模板及决策 D5 保持一致：
// degraded 被接受，其余非成功态一律 Fail。risk 的 reject 是携带
// decision_status=reject 的成功 Stage，不会走 degraded 路径。
func QuantResearchPropagation() template.PropagationPolicy {
	return template.PropagationPolicy{
		OnDegraded: domain.PropagateAccept,
		OnSkipped:  domain.PropagateFail,
		OnFailed:   domain.PropagateFail,
		OnTimedOut: domain.PropagateFail,
		OnBlocked:  domain.PropagateFail,
	}
}

// QuantResearchRetry 为合并模板中的单个 Stage 构造一致的有界 retry 策略。
// MaxAttempts=1 与空 retry codes 与单 Stage 模板相同；每个 Stage 的超时
// 沿用对应单 Stage 模板的冻结值。
func QuantResearchRetry(ref string, attemptTimeoutMS int64) template.RetryPolicy {
	return template.RetryPolicy{
		Ref:                  ref,
		MaxAttempts:          1,
		RetryableReasonCodes: []string{},
		Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
		AttemptTimeoutMS:     attemptTimeoutMS,
	}
}

// BuildQuantResearchWorkflowTemplate 构建四 Stage 并行模板。
// preflight 的 stage 携带已构造好的单 Stage Registry；合并 Registry 在此构造，
// 模板引用其版本。只有四个 Quant Stage 全部配置时才装配该模板。
func BuildQuantResearchWorkflowTemplate(
	sma, factor, trend, risk *stageoutput.Registry,
	policies *resourcepolicy.Registry,
	contract QuantResearchTemplateContract,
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
	combined, err := BuildQuantResearchOutputRegistry(
		contract.StageDescriptors, contract.StageDiscriminators, contract.CombinedRegistryVersion,
	)
	if err != nil {
		return template.WorkflowTemplate{}, nil, err
	}
	propagation := QuantResearchPropagation()
	value := template.WorkflowTemplate{
		Ref:                   QuantResearchWorkflowTemplateRef,
		Version:               QuantResearchWorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    QuantResearchParameterSchemaRef,
		ParameterScope:        template.ParameterScopePerStage,
		OutputRegistryVersion: combined.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{
			{
				Code:         contract.SMAStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: QuantSMA20ApplicabilityRuleRef, RuleVersion: QuantSMA20ApplicabilityVersion,
				},
				Retry:       QuantResearchRetry(QuantSMA20RetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.FactorStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: QuantFactorApplicabilityRuleRef, RuleVersion: QuantFactorApplicabilityVersion,
				},
				Retry:       QuantResearchRetry(QuantFactorRetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.TrendStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: QuantTrendApplicabilityRuleRef, RuleVersion: QuantTrendApplicabilityVersion,
				},
				Retry:       QuantResearchRetry(QuantTrendRetryPolicyRef, 120000),
				Propagation: propagation,
			},
			{
				Code:         contract.RiskStageCode,
				Required:     true,
				Dependencies: []string{},
				Applicability: template.ApplicabilityRule{
					RuleRef: QuantRiskApplicabilityRuleRef, RuleVersion: QuantRiskApplicabilityVersion,
				},
				Retry:       QuantResearchRetry(QuantRiskRetryPolicyRef, 60000),
				Propagation: propagation,
			},
		},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, nil, fmt.Errorf("validate quant.research workflow template: %w", err)
	}
	return value, combined, nil
}
