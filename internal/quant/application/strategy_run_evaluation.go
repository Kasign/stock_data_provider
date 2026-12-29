package application

import (
	"context"
	"fmt"
	"time"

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
// StrategyEvaluationStageCode 是 Quant 内部策略评估 Stage 的固定身份。
// 它只用于 Worker 执行期间确认当前 Stage，不作为浏览器可直接调用的 API。
const StrategyEvaluationStageCode = "quant.strategy.evaluate"

// Execute 按指定策略历史版本评估一个已经结束的 Researchflow Run。
// Owner 读取权限仍由 Server 的 GetRun 负责；本用例只处理 Quant 内部计算。
func (usecase *EvaluateStrategyForRun) Execute(
	ctx context.Context,
	runRef, strategyRef string,
	strategyVersion uint64,
) (StrategyEvaluationResult, error) {
	if err := usecase.validateRequest(ctx, runRef, strategyRef, strategyVersion); err != nil {
		return StrategyEvaluationResult{}, err
	}

	// Run 已结束后才允许通过普通入口重新评估，避免读取到尚未完成的 Stage 集合。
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
	if !validStrategyRunSystemAsOf(run.SystemAsOf) {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run has no valid frozen SystemAsOf", ErrStrategyEvaluationInput)
	}
	return usecase.evaluate(ctx, runRef, strategyRef, strategyVersion, run.SystemAsOf)
}

// ExecuteForStage 是 Quant Strategy Stage 专用入口。
// Worker 调用时 Run 仍处于 running，因此不能复用要求终态的 Execute；
// 这里必须确认当前 StageRef 确实属于该 Run，且当前正在执行策略评估 Stage。
// Stage 前置依赖由冻结的 Researchflow Workflow Template 保证，ResultReader 仍负责
// 校验此前已完成 Stage 的 Output 关联和 Worker 身份。
func (usecase *EvaluateStrategyForRun) ExecuteForStage(
	ctx context.Context,
	runRef, stageRef, strategyRef string,
	strategyVersion uint64,
) (StrategyEvaluationResult, error) {
	if err := usecase.validateRequest(ctx, runRef, strategyRef, strategyVersion); err != nil {
		return StrategyEvaluationResult{}, err
	}
	if !validText(stageRef) {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}

	run, err := usecase.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read Researchflow Run state for strategy Stage: %w", err)
	}
	if run.RunRef != runRef || run.RunStatus != "running" {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy Stage requires its own running Run", ErrStrategyEvaluationInput)
	}
	if !validStrategyRunSystemAsOf(run.SystemAsOf) {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run has no valid frozen SystemAsOf", ErrStrategyEvaluationInput)
	}

	// 不能只凭调用方传来的 StageRef 就信任执行上下文，必须回查数据库中的当前 Stage。
	matchedStage := false
	for _, stage := range run.Stages {
		if stage.Ref != stageRef {
			continue
		}
		if matchedStage || stage.RunRef != runRef ||
			stage.Code != StrategyEvaluationStageCode || stage.Status != "running" ||
			stage.OutputRef != nil || stage.QualitySummaryRef != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: current Stage is not the running Quant strategy evaluation Stage", ErrStrategyEvaluationInput)
		}
		matchedStage = true
	}
	if !matchedStage {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy Stage does not belong to Run", ErrStrategyEvaluationInput)
	}

	return usecase.evaluate(ctx, runRef, strategyRef, strategyVersion, run.SystemAsOf)
}


// ExecuteForStageWithDefinition 使用创建 Run 时冻结的策略定义执行，不再读取可变策略仓库。
func (usecase *EvaluateStrategyForRun) ExecuteForStageWithDefinition(
	ctx context.Context, runRef, stageRef, strategyRef string,
	strategyVersion uint64, definition strategy.Definition,
) (StrategyEvaluationResult, error) {
	if err := usecase.validateRequest(ctx, runRef, strategyRef, strategyVersion); err != nil {
		return StrategyEvaluationResult{}, err
	}
	if !validText(stageRef) || definition.Validate() != nil {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}
	run, err := usecase.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read Researchflow Run state for strategy Stage: %w", err)
	}
	if run.RunRef != runRef || run.RunStatus != "running" || !validStrategyRunSystemAsOf(run.SystemAsOf) {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy Stage requires its own running Run with frozen SystemAsOf", ErrStrategyEvaluationInput)
	}
	matchedStage := false
	for _, stage := range run.Stages {
		if stage.Ref != stageRef {
			continue
		}
		if matchedStage || stage.RunRef != runRef || stage.Code != StrategyEvaluationStageCode ||
			stage.Status != "running" || stage.OutputRef != nil || stage.QualitySummaryRef != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: current Stage is not the running Quant strategy evaluation Stage", ErrStrategyEvaluationInput)
		}
		matchedStage = true
	}
	if !matchedStage {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy Stage does not belong to Run", ErrStrategyEvaluationInput)
	}
	return usecase.evaluateWithDefinition(ctx, runRef, strategyRef, strategyVersion, run.SystemAsOf, definition)
}

func validStrategyRunSystemAsOf(value time.Time) bool {
	// Run Read Model 必须是有效 UTC 时刻；只判断实际偏移，不依赖 Go Location 对象身份。
	if value.IsZero() {
		return false
	}
	_, offset := value.Zone()
	return offset == 0
}

func (usecase *EvaluateStrategyForRun) validateRequest(
	ctx context.Context,
	runRef, strategyRef string,
	strategyVersion uint64,
) error {
	if usecase == nil || usecase.strategies == nil || usecase.runs == nil || usecase.results == nil ||
		usecase.evaluator == nil || ctx == nil || !validText(runRef) || strategyVersion == 0 {
		return ErrStrategyEvaluationInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := strategy.ValidateReference(strategyRef); err != nil {
		return err
	}
	return nil
}

// evaluate 只负责读取固定策略版本、可信 Run Results 并执行确定性规则比较。
// Execute 与 ExecuteForStage 共用这一段，确保历史重评和 Stage 内评估使用相同算法。
func (usecase *EvaluateStrategyForRun) evaluate(
	ctx context.Context,
	runRef, strategyRef string,
	strategyVersion uint64,
	runSystemAsOf time.Time,
) (StrategyEvaluationResult, error) {
	return usecase.evaluateWithDefinition(ctx, runRef, strategyRef, strategyVersion, runSystemAsOf, strategy.Definition{})
}

func (usecase *EvaluateStrategyForRun) evaluateWithDefinition(
	ctx context.Context, runRef, strategyRef string, strategyVersion uint64,
	runSystemAsOf time.Time, frozenDefinition strategy.Definition,
) (StrategyEvaluationResult, error) {
	if !validStrategyRunSystemAsOf(runSystemAsOf) {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}
	// Result 的 PIT 时点必须与 Run 创建时冻结的时点完全相同，不能仅检查多份 Result 彼此相同。
	expectedSystemAsOf := runSystemAsOf.UTC().Format(time.RFC3339Nano)
	// Stage 执行优先使用创建 Run 时冻结的定义；普通历史评估入口暂时保留仓库读取。
	version := strategy.Version{StrategyRef: strategyRef, Number: strategyVersion, Definition: frozenDefinition}
	if len(frozenDefinition.Rules) == 0 {
		var err error
		version, err = usecase.strategies.GetVersion(ctx, strategyRef, strategyVersion)
		if err != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("read Quant strategy version: %w", err)
		}
		if version.StrategyRef != strategyRef || version.Number != strategyVersion {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: strategy repository returned another version", ErrStrategyEvaluationInput)
		}
	}

	// 结果读取器只返回这个 Run 的持久化 Stage 已关联的 Quant Result。
	// 不在这里读取 Stage JSON，也不接受调用方提交的 ResultID 或 Metric。
	envelopes, err := usecase.results.Execute(ctx, runRef)
	if err != nil {
		return StrategyEvaluationResult{}, fmt.Errorf("read associated Quant results for Run: %w", err)
	}

	var inputs []StrategyMetricInput
	var securityID, metricTradeDate, fallbackTradeDate string
	identityResultCount := 0
	metricResultCount := 0
	fallbackTradeDateMismatch := false
	for _, envelope := range envelopes {
		// 每种 Quant 结果都必须属于同一证券和同一个 Run 的 PIT 时点。
		// Trend/Risk 的业务交易日可能与指标数据最新日期不同，因此不能覆盖指标日期。
		if err := envelope.Validate(); err != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: invalid associated Quant Result %s", ErrStrategyEvaluationInput, envelope.ResultID)
		}
		if envelope.SystemAsOf != expectedSystemAsOf {
			return StrategyEvaluationResult{}, fmt.Errorf(
				"%w: Quant Result %s SystemAsOf differs from the Run's frozen PIT time",
				ErrStrategyEvaluationInput, envelope.ResultID,
			)
		}
		if envelope.Scope != "stock" || envelope.SecurityID == "" || envelope.TradeDate == "" {
			return StrategyEvaluationResult{}, fmt.Errorf(
				"%w: Run contains a Quant Result without single-stock identity", ErrStrategyEvaluationInput,
			)
		}

		// 同一个 Run 不允许混入不同证券；这条约束对所有结果类型都成立。
		if identityResultCount == 0 {
			securityID = envelope.SecurityID
			fallbackTradeDate = envelope.TradeDate
		} else if envelope.SecurityID != securityID {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: Run contains mixed securities", ErrStrategyEvaluationInput)
		}
		identityResultCount++

		switch envelope.Payload.(type) {
		case result.IndicatorPayload, result.FactorPayload:
			// 策略交易日由真正参与比较的指标结果决定。Risk/Trend 是独立业务判断，
			// 其交易日不一定等于指标序列最后一根 K 线日期，不能拿来误拒绝有效指标。
			if metricResultCount == 0 {
				metricTradeDate = envelope.TradeDate
			} else if envelope.TradeDate != metricTradeDate {
				return StrategyEvaluationResult{}, fmt.Errorf("%w: Run contains metric results from mixed trade dates", ErrStrategyEvaluationInput)
			}
			metricResultCount++
			converted, convertErr := strategyMetricInputsFromResult(envelope)
			if convertErr != nil {
				return StrategyEvaluationResult{}, fmt.Errorf("convert Quant Result %s to strategy metrics: %w", envelope.ResultID, convertErr)
			}
			inputs = append(inputs, converted...)
		default:
			// Risk/Trend 只用于确认证券身份和无指标时的兜底交易日，不推导可比较数值。
			// 先记录兜底日期是否冲突；如果后面找到了指标，最终日期应以指标为准。
			if fallbackTradeDate != envelope.TradeDate {
				fallbackTradeDateMismatch = true
			}
		}
	}
	if identityResultCount == 0 {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run has no associated stock Quant Result to identify the strategy evaluation", ErrStrategyEvaluationInput)
	}
	tradeDate := fallbackTradeDate
	if metricResultCount > 0 {
		tradeDate = metricTradeDate
	} else if fallbackTradeDateMismatch {
		// 没有任何指标时，只能依赖 Risk/Trend 确认交易日；多个日期无法确定唯一研究对象。
		return StrategyEvaluationResult{}, fmt.Errorf("%w: Run contains identity results from mixed trade dates", ErrStrategyEvaluationInput)
	}
	systemAsOf := expectedSystemAsOf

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
