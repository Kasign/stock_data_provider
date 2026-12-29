package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	quantregistry "example.com/stock-analysis-flow/internal/quant/registry"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
)

// strategyVersionReader 在创建 Run 时读取策略定义；定义随后写入 Run 输入快照。
// 后续 Stage 不应再依赖可变的策略管理记录。
type StrategyVersionReader interface {
	GetVersion(context.Context, string, uint64) (quantstrategy.Version, error)
}

// StrategyRunInputPreparer 将当前策略定义冻结到 Run 输入，并自动派生本次需要生产的指标。
type StrategyRunInputPreparer struct {
	versions StrategyVersionReader
}

const (
	quantResearchTemplateRefForStrategyInputs = "quant.research"
	quantBacktestTemplateRefForStrategyInputs = "quant.backtest"
)

// NewStrategyRunInputPreparer 创建策略输入准备器。
func NewStrategyRunInputPreparer(versions StrategyVersionReader) (*StrategyRunInputPreparer, error) {
	if versions == nil {
		return nil, errors.New("Quant strategy version reader is required")
	}
	return &StrategyRunInputPreparer{versions: versions}, nil
}

type strategyRunInputEnvelope struct {
	Stages map[string]json.RawMessage `json:"stages"`
}

type strategyRunStageParameters struct {
	StrategyRef     string `json:"strategy_ref"`
	StrategyVersion uint64 `json:"strategy_version"`
}

// PrepareCreateRunParameters 将策略定义复制到 Run 输入快照，并用快照规则覆盖前端传入的 factor_codes。
// 指标集合只由服务端读取的策略定义决定，前端提交的列表不作为生产依据。
func (p *StrategyRunInputPreparer) PrepareCreateRunParameters(
	ctx context.Context, _ time.Time, _ string, templateRef, _ string, parameters json.RawMessage,
) (json.RawMessage, error) {
	if p == nil {
		return append(json.RawMessage(nil), parameters...), nil
	}
	if ctx == nil {
		return nil, errors.New("Quant strategy Run input preparation context is required")
	}
	if templateRef == quantBacktestTemplateRefForStrategyInputs {
		return p.prepareBacktestParameters(ctx, parameters)
	}
	if templateRef != quantResearchTemplateRefForStrategyInputs {
		return append(json.RawMessage(nil), parameters...), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var envelope strategyRunInputEnvelope
	if err := json.Unmarshal(parameters, &envelope); err != nil || envelope.Stages == nil {
		return append(json.RawMessage(nil), parameters...), nil
	}
	rawStrategy := envelope.Stages["quant.strategy.evaluate"]
	if len(rawStrategy) == 0 {
		return append(json.RawMessage(nil), parameters...), nil
	}
	var stage strategyRunStageParameters
	if err := json.Unmarshal(rawStrategy, &stage); err != nil ||
		stage.StrategyRef == "" || stage.StrategyVersion == 0 {
		return nil, errors.New("quant.research strategy_ref and strategy_version are required")
	}

	// 创建 Run 时读取所选策略定义，并将其复制到 Run 输入，后续执行不再依赖策略仓库。
	version, err := p.versions.GetVersion(ctx, stage.StrategyRef, stage.StrategyVersion)
	if err != nil {
		return nil, fmt.Errorf("load Quant strategy version %s/%d: %w", stage.StrategyRef, stage.StrategyVersion, err)
	}
	if version.StrategyRef != stage.StrategyRef || version.Number != stage.StrategyVersion {
		return nil, fmt.Errorf("Quant strategy version reader returned %s/%d for requested %s/%d",
			version.StrategyRef, version.Number, stage.StrategyRef, stage.StrategyVersion)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Run 必须携带创建时的完整定义快照。策略后续覆盖编辑时，不会改变已创建 Run 的执行规则。
	definitionSnapshot, err := json.Marshal(version.Definition)
	if err != nil {
		return nil, fmt.Errorf("encode Quant strategy definition snapshot: %w", err)
	}
	var strategyParameters map[string]json.RawMessage
	if err := json.Unmarshal(rawStrategy, &strategyParameters); err != nil || strategyParameters == nil {
		return nil, errors.New("quant.research strategy evaluation parameters must be an object")
	}
	strategyParameters["strategy_definition"] = definitionSnapshot
	envelope.Stages["quant.strategy.evaluate"], err = json.Marshal(strategyParameters)
	if err != nil {
		return nil, fmt.Errorf("encode Quant strategy Run snapshot: %w", err)
	}

	rules, err := quantstrategy.ParseRuleSet(version.Rules)
	if err != nil {
		return nil, fmt.Errorf("parse Quant strategy version rules: %w", err)
	}

	// 两组规则需要的指标合并后统一安排生产，避免退出条件依赖的指标未被计算。
	metricCodes := rules.MetricCodes()
	factorCodes := make([]string, 0, len(metricCodes))
	minimumFactorBars := 0
	for _, metricCode := range metricCodes {
		switch metricCode {
		case quantregistry.ProductionSMA20Code:
			// SMA20 由独立的 quant.sma20 Stage 生产，不放进 Factor Stage。
		case quantregistry.ProductionMADistanceCode,
			quantregistry.ProductionMomentum5Code,
			quantregistry.ProductionMomentum20Code:
			factorCodes = append(factorCodes, metricCode)
			if requiredBars := minimumFactorBarsForMetric(metricCode); requiredBars > minimumFactorBars {
				minimumFactorBars = requiredBars
			}
		default:
			return nil, fmt.Errorf("Quant strategy metric %q has no Researchflow producer", metricCode)
		}
	}

	rawFactor := envelope.Stages["quant.factor"]
	if len(rawFactor) == 0 {
		return nil, errors.New("quant.research quant.factor parameters are required")
	}
	var factorParameters map[string]json.RawMessage
	if err := json.Unmarshal(rawFactor, &factorParameters); err != nil || factorParameters == nil {
		return nil, errors.New("quant.research quant.factor parameters must be an object")
	}
	encodedCodes, err := json.Marshal(factorCodes)
	if err != nil {
		return nil, fmt.Errorf("encode derived Factor codes: %w", err)
	}
	factorParameters["factor_codes"] = encodedCodes

	// 不同因子需要的历史根数不同。用户窗口太短时至少把 limit 提升到指标要求，
	// 但不缩小用户已经指定的更大值；日期窗口仍由用户输入，窗口本身不足时结果会如实降级。
	if minimumFactorBars > 0 {
		rawLimit, exists := factorParameters["limit"]
		var currentLimit int
		if !exists || json.Unmarshal(rawLimit, &currentLimit) != nil || currentLimit < 1 {
			return nil, errors.New("quant.research quant.factor limit must be a positive integer")
		}
		if currentLimit < minimumFactorBars {
			encodedLimit, encodeErr := json.Marshal(minimumFactorBars)
			if encodeErr != nil {
				return nil, fmt.Errorf("encode minimum Factor limit: %w", encodeErr)
			}
			factorParameters["limit"] = encodedLimit
		}
	}
	envelope.Stages["quant.factor"], err = json.Marshal(factorParameters)
	if err != nil {
		return nil, fmt.Errorf("encode prepared Factor parameters: %w", err)
	}
	prepared, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("encode prepared Quant Run parameters: %w", err)
	}
	return prepared, nil
}


func (p *StrategyRunInputPreparer) prepareBacktestParameters(
	ctx context.Context, parameters json.RawMessage,
) (json.RawMessage, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &values); err != nil || values == nil {
		return nil, errors.New("quant.backtest parameters must be an object")
	}
	var selection strategyRunStageParameters
	if err := json.Unmarshal(parameters, &selection); err != nil ||
		selection.StrategyRef == "" || selection.StrategyVersion == 0 {
		return nil, errors.New("quant.backtest strategy_ref and strategy_version are required")
	}
	version, err := p.versions.GetVersion(ctx, selection.StrategyRef, selection.StrategyVersion)
	if err != nil {
		return nil, fmt.Errorf("load Quant backtest strategy %s/%d: %w", selection.StrategyRef, selection.StrategyVersion, err)
	}
	if version.StrategyRef != selection.StrategyRef || version.Number != selection.StrategyVersion {
		return nil, errors.New("Quant backtest strategy reader returned a mismatched strategy version")
	}
	definition, err := json.Marshal(version.Definition)
	if err != nil {
		return nil, fmt.Errorf("encode Quant backtest strategy definition: %w", err)
	}
	values["strategy_definition"] = definition
	prepared, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode Quant backtest Run snapshot: %w", err)
	}
	return prepared, nil
}

// minimumFactorBarsForMetric 返回计算一个 Factor 指标所需的最少日线根数。
// 这些数量与生产 Registry 中的 CountingRule 一致：MA20 距离使用 20 根，
// 5 日动量需要基准加最近 5 根共 6 根，20 日动量需要 21 根。
func minimumFactorBarsForMetric(metricCode string) int {
	switch metricCode {
	case quantregistry.ProductionMADistanceCode:
		return 20
	case quantregistry.ProductionMomentum5Code:
		return 6
	case quantregistry.ProductionMomentum20Code:
		return 21
	default:
		return 0
	}
}

var _ interface {
	PrepareCreateRunParameters(context.Context, time.Time, string, string, string, json.RawMessage) (json.RawMessage, error)
} = (*StrategyRunInputPreparer)(nil)
