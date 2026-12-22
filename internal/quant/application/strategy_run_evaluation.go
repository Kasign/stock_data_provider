package application

import (
	"context"
	"fmt"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
	"example.com/stock-analysis-flow/internal/quant/result"
)

// StrategyVersionReader 只读取策略的一个不可变版本。
// 这里不暴露 Create、AppendVersion 等编辑能力，评估过程只需要读定义。
type StrategyVersionReader interface {
	GetVersion(context.Context, string, uint64) (strategy.Version, error)
}

// RunQuantResultReader 返回指定 Run 已正式关联、并通过 Quant 读取校验的结果。
type RunQuantResultReader interface {
	Execute(context.Context, string) ([]result.Envelope, error)
}

// EvaluateStrategyForRun 把策略版本、Run 结果和纯规则 Evaluator 组合成一次实际评估。
// 它不自己读取数据库，也不接受浏览器传来的指标数值；结果只能来自可信 Run 结果读取入口。
type EvaluateStrategyForRun struct {
	strategies StrategyVersionReader
	runs       RunStageReader
	results    RunQuantResultReader
	evaluator  *StrategyEvaluator
}

// NewEvaluateStrategyForRun 创建策略评估用例。
// 个人研究场景只需要三个现有能力：读取策略版本、读取 Run 结果、执行规则比较。
func NewEvaluateStrategyForRun(
	strategies StrategyVersionReader,
	runs RunStageReader,
	results RunQuantResultReader,
	evaluator *StrategyEvaluator,
) (*EvaluateStrategyForRun, error) {
	if strategies == nil || runs == nil || results == nil || evaluator == nil {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	return &EvaluateStrategyForRun{
		strategies: strategies,
		runs:       runs,
		results:    results,
		evaluator:  evaluator,
	}, nil
}

// Execute 按指定策略历史版本评估一个已完成的 Researchflow Run。
// 证券、交易日和 PIT 时点从正式 Result 中读取，调用方不能自行拼造这些身份字段。
func (usecase *EvaluateStrategyForRun) Execute(
	ctx context.Context,
	runRef, strategyRef string,
	strategyVersion uint64,
) (StrategyEvaluationResult, error) {
	if usecase == nil || usecase.strategies == nil || usecase.runs == nil || usecase.results == nil || usecase.evaluator == nil ||
		ctx == nil || !validText(runRef) || strategyVersion == 0 {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}
	if err := ctx.Err(); err != nil {
		return StrategyEvaluationResult{}, err
	}
	if err := strategy.ValidateReference(strategyRef); err != nil {
		return StrategyEvaluationResult{}, err
	}

	// 策略评估只能使用已经结束的 Run，不能把执行中的部分结果当成完整研究结论。
	// succeeded 和 partial 都是终态；partial 允许进入求值，但缺失指标仍会由 Evaluator 标记 not_evaluable。
	run, err := usecase.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read Researchflow Run state: %w", err)
	}
	if run.RunRef != runRef {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Researchflow Run reader returned another Run", ErrStrategyEvaluationInput)
	}
	if run.RunStatus != "succeeded" && run.RunStatus != "partial" {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run status %q is not eligible for strategy evaluation", ErrStrategyEvaluationInput, run.RunStatus)
	}

	// 先固定策略版本，再读取 Run 的结果。即使策略后来被编辑，本次评估也不会悄悄换用新规则。
	version, err := usecase.strategies.GetVersion(ctx, strategyRef, strategyVersion)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read Quant strategy version: %w", err)
	}
	if version.StrategyRef != strategyRef || version.Number != strategyVersion {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy repository returned another version", ErrStrategyEvaluationInput)
	}

	// 结果读取器只返回这个 Run 的持久化 Stage 已关联的 Quant Result。
	// 不在这里读取 Stage JSON，也不接受调用方提交的 ResultID 或 Metric。
	envelopes, err := usecase.results.Execute(ctx, runRef)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read associated Quant results for Run: %w", err)
	}

	var inputs []StrategyMetricInput
	var securityID, tradeDate, systemAsOf string
	usedResultCount := 0
	for _, envelope := range envelopes {
		// Run 可能同时包含 Trend、Risk 等其他研究结果；它们不是策略规则的指标来源。
		// 只跳过已知的非指标类型，不尝试从摘要字段推导数值。
		switch envelope.Payload.(type) {
		case result.IndicatorPayload, result.FactorPayload:
		default:
			continue
		}

		converted, convertErr := strategyMetricInputsFromResult(envelope)
		if convertErr != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("convert Quant Result %s to strategy metrics: %w", envelope.ResultID, convertErr)
		}
		if len(converted) == 0 {
			continue
		}

		// 一次策略评估只针对一个证券、一个交易日和一个 PIT 截止时点。
		// 混入其他证券或不同观察时点会让规则组合失去可比性，因此必须停止，而不是挑一份继续算。
		if usedResultCount == 0 {
			securityID = envelope.SecurityID
			tradeDate = envelope.TradeDate
			systemAsOf = envelope.SystemAsOf
		} else if envelope.SecurityID != securityID ||
			envelope.TradeDate != tradeDate ||
			envelope.SystemAsOf != systemAsOf {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: Run contains mixed security, trade date or PIT time", ErrStrategyEvaluationInput)
		}
		usedResultCount++
		inputs = append(inputs, converted...)
	}
	if usedResultCount == 0 {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run has no associated Indicator or Factor Result for strategy evaluation", ErrStrategyEvaluationInput)
	}

	// Evaluator 负责 Registry、指标版本、质量和精确 Decimal 比较；
	// 本用例只提供从正式 Result 得到的统一输入，并补上来源 RunRef。
	evaluation, err := usecase.evaluator.Evaluate(version, StrategyEvaluationInput{
		SecurityID: securityID,
		TradeDate:  tradeDate,
		SystemAsOf: systemAsOf,
		Metrics:    inputs,
	})
	if err != nil {
		return StrategyEvaluationResult{}, err
	}
	evaluation.RunRef = runRef
	return evaluation, nil
}
