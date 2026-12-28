package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/registry"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

// ErrStrategyEvaluationInput 表示策略求值上下文或传入的指标结构不可信。
var ErrStrategyEvaluationInput = errors.New("invalid Quant strategy evaluation input")

// StrategyEvaluatorAlgorithmVersion 固定当前规则解释器语义；升级时必须显式提升版本。
const StrategyEvaluatorAlgorithmVersion = strategy.AlgorithmVersionV2

// StrategyMetricInput 是调用方从已授权 Quant Result 中提取的一项指标及其证券、交易日身份。
// Evaluator 不负责签发授权，也不接受没有明确 PIT 上下文的裸数值。
type StrategyMetricInput struct {
	ResultID      string        // 来源 Quant Result 的稳定 ID；由 Result Payload 转换器原样保留。
	ResultType    string        // 来源 Result 类型，便于定位指标来自 Indicator 还是 Factor。
	SecurityID    string        // 证券身份；必须与本次评估的证券一致。
	TradeDate     string        // 指标所属交易日；不能拿其他日期的结果代替。
	SchemaVersion string        // Metric DTO 的 Schema 版本；不能从 Registry 活动版本猜测。
	Metric        metric.Metric // 已完成 Quant 领域计算的指标，不在 Evaluator 中重新计算。
}

// newStrategyMetricInputFromFactor 把正式 Factor Decimal Payload 转成 Evaluator 使用的统一 Metric DTO。
// 转换只搬运字段和精确十进制字符串，不经过 float64；调用方仍须保证源结果已通过授权读取。
func newStrategyMetricInputFromFactor(
	securityID, tradeDate, schemaVersion string, source factor.DecimalQuantMetric,
) (StrategyMetricInput, error) {
	if err := source.Validate(); err != nil {
		return StrategyMetricInput{}, fmt.Errorf("%w: invalid factor metric: %v", ErrStrategyEvaluationInput, err)
	}

	// Factor DTO 用 *string 表达显式 null；通用 Metric DTO 用 RawMessage。
	// 通过 json.Marshal 生成带引号的 JSON 字符串，不能直接把原始数值写成 JSON number。
	value, err := marshalOptionalDecimalString(source.Value)
	if err != nil {
		return StrategyMetricInput{}, fmt.Errorf("%w: encode factor value: %v", ErrStrategyEvaluationInput, err)
	}
	lower, err := marshalOptionalDecimalString(source.LowerBound)
	if err != nil {
		return StrategyMetricInput{}, fmt.Errorf("%w: encode factor lower bound: %v", ErrStrategyEvaluationInput, err)
	}
	upper, err := marshalOptionalDecimalString(source.UpperBound)
	if err != nil {
		return StrategyMetricInput{}, fmt.Errorf("%w: encode factor upper bound: %v", ErrStrategyEvaluationInput, err)
	}
	sampleCount := source.SampleCount
	return StrategyMetricInput{
		SecurityID:    securityID,
		TradeDate:     tradeDate,
		SchemaVersion: schemaVersion,
		Metric: metric.Metric{
			MetricCode:         source.MetricCode,
			Value:              value,
			Unit:               source.Unit,
			Period:             source.Period,
			SystemAsOf:         source.SystemAsOf,
			QualityStatus:      metric.QualityStatus(source.QualityStatus),
			MetricStatus:       metric.Status(source.MetricStatus),
			CalculationVersion: source.CalculationVersion,
			SampleCount:        &sampleCount,
			LowerBound:         lower,
			UpperBound:         upper,
		},
	}, nil
}

// marshalOptionalDecimalString 保留 Factor Payload 中 nil 与真实十进制字符串的区别。
// nil 序列化为 JSON null，不能转换成字符串 "0"，否则会把缺失数据伪装成正常数值。
func marshalOptionalDecimalString(value *string) (json.RawMessage, error) {
	if value == nil {
		return json.RawMessage("null"), nil
	}
	raw, err := json.Marshal(*value)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// StrategyEvaluationInput 固定本次评估的证券和 PIT 时点。
// Metrics 只能来自调用方已完成授权的 Quant Result 读取；该结构本身不签发或验证 AuthorizationRef。
type StrategyEvaluationInput struct {
	SecurityID string                // 本次研究的证券代码。
	TradeDate  string                // 本次研究的交易日。
	SystemAsOf string                // 本次研究的系统观察截止时点，要求规范 UTC Z 时间。
	Metrics    []StrategyMetricInput // 本次明确提供的指标集合；缺少规则所需指标会返回 not_evaluable。
}

// StrategyRuleStatus 表示单条比较规则的执行结果。
type StrategyRuleStatus string

const (
	StrategyRuleMatched      StrategyRuleStatus = "matched"       // 当前指标满足比较条件。
	StrategyRuleNotMatched   StrategyRuleStatus = "not_matched"   // 指标有效，但比较条件不成立。
	StrategyRuleNotEvaluable StrategyRuleStatus = "not_evaluable" // 缺少有效输入，不能判断条件是否成立。
)

// StrategyEvaluationStatus 表示多条规则汇总后的整体结果。
type StrategyEvaluationStatus string

const (
	StrategyEvaluationMatched      StrategyEvaluationStatus = "matched"       // 按 all/any 组合规则，整体条件成立。
	StrategyEvaluationNotMatched   StrategyEvaluationStatus = "not_matched"   // 输入完整，但整体条件不成立。
	StrategyEvaluationNotEvaluable StrategyEvaluationStatus = "not_evaluable" // 至少一条规则缺少可用证据。
)

// StrategyRuleResult 保存每条规则的实际比较结果；不可评估时只给出原因，不伪造 Actual。
type StrategyRuleResult struct {
	Group      string             `json:"group"`   // entry 或 exit，说明规则属于哪一组。
	RuleID     string             `json:"rule_id"` // 对应策略定义中的稳定规则 ID。
	ResultID   string             `json:"result_id,omitempty"`
	ResultType string             `json:"result_type,omitempty"`
	Status     StrategyRuleStatus `json:"status"`
	Reason     string             `json:"reason,omitempty"`
	Actual     string             `json:"actual,omitempty"`
}

// StrategyEvaluationResult 分别保存入场与退出组状态；Status 仅作整体质量摘要。
type StrategyEvaluationResult struct {
	RunRef          string                   `json:"run_ref,omitempty"`
	StrategyRef     string                   `json:"strategy_ref"`
	StrategyVersion uint64                   `json:"strategy_version"`
	SecurityID      string                   `json:"security_id"`
	TradeDate       string                   `json:"trade_date"`
	SystemAsOf      string                   `json:"system_as_of"`
	Status          StrategyEvaluationStatus `json:"status"`
	EntryStatus     StrategyEvaluationStatus `json:"entry_status"`
	ExitStatus      StrategyEvaluationStatus `json:"exit_status"`
	RuleResults     []StrategyRuleResult     `json:"rule_results"`
}

// StrategyEvaluator 只负责把已保存的策略规则与本次明确提供的 Quant Metric 做确定性比较。
// 它不读取行情、不选择 Registry 活动版本、不生成 Signal，也不写入 Quant Result。
type StrategyEvaluator struct {
	registry *registry.Registry
}

// NewStrategyEvaluator 注入已冻结的生产 Registry；没有 Registry 就不能证明指标的单位和算法语义。
func NewStrategyEvaluator(metricRegistry *registry.Registry) (*StrategyEvaluator, error) {
	if metricRegistry == nil || !metricRegistry.IsFrozen() {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	return &StrategyEvaluator{registry: metricRegistry}, nil
}

// Evaluate 对指定策略版本执行纯内存求值。调用方必须先通过授权流程取得本次 Run 的 Metric。
// 缺失或质量不可用会产生 not_evaluable，不会被当成“不满足规则”，也不会用零值补齐。
func (evaluator *StrategyEvaluator) Evaluate(
	version strategy.Version, input StrategyEvaluationInput,
) (StrategyEvaluationResult, error) {
	if evaluator == nil || evaluator.registry == nil {
		return StrategyEvaluationResult{}, ErrStrategyDefinitionsUnavailable
	}
	if err := validateStrategyEvaluationInput(input); err != nil {
		return StrategyEvaluationResult{}, err
	}
	if err := strategy.ValidateReference(version.StrategyRef); err != nil || version.Number == 0 {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}
	if version.Definition.AlgorithmVersion != StrategyEvaluatorAlgorithmVersion {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: unsupported strategy evaluator version %q", ErrStrategyEvaluationInput, version.Definition.AlgorithmVersion)
	}
	if err := version.Definition.Validate(); err != nil {
		return StrategyEvaluationResult{}, err
	}
	ruleSet, err := strategy.ParseRuleSet(version.Definition.Rules)
	if err != nil {
		return StrategyEvaluationResult{}, err
	}

	// 同一个 MetricCode 在一次评估中只能对应一份输入，防止调用方通过重复数据让规则读取到不确定结果。
	metrics := make(map[string]StrategyMetricInput, len(input.Metrics))
	for _, item := range input.Metrics {
		if item.SecurityID != input.SecurityID || item.TradeDate != input.TradeDate ||
			item.Metric.SystemAsOf != input.SystemAsOf {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: metric identity or PIT context mismatch", ErrStrategyEvaluationInput)
		}
		// 即使某条规则最终不会使用这份输入，也先检查 Metric 的基本结构，拒绝损坏数据混入求值上下文。
		if err := item.Metric.Validate(); err != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: malformed metric: %v", ErrStrategyEvaluationInput, err)
		}
		if _, exists := metrics[item.Metric.MetricCode]; exists {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: duplicate metric_code %q", ErrStrategyEvaluationInput, item.Metric.MetricCode)
		}
		metrics[item.Metric.MetricCode] = item
	}

	result := StrategyEvaluationResult{
		StrategyRef: version.StrategyRef, StrategyVersion: version.Number,
		SecurityID: input.SecurityID, TradeDate: input.TradeDate, SystemAsOf: input.SystemAsOf,
		RuleResults: make([]StrategyRuleResult, 0, len(ruleSet.Entry.Rules)+len(ruleSet.Exit.Rules)),
	}
	result.EntryStatus, result.RuleResults, err = evaluator.evaluateRuleGroup("entry", ruleSet.Entry, metrics, result.RuleResults)
	if err != nil {
		return StrategyEvaluationResult{}, err
	}
	result.ExitStatus, result.RuleResults, err = evaluator.evaluateRuleGroup("exit", ruleSet.Exit, metrics, result.RuleResults)
	if err != nil {
		return StrategyEvaluationResult{}, err
	}
	result.Status = aggregateStrategyEvaluationStatus(result.EntryStatus, result.ExitStatus)
	return result, nil
}

func (evaluator *StrategyEvaluator) evaluateRuleGroup(
	name string, group strategy.RuleGroup, metrics map[string]StrategyMetricInput,
	results []StrategyRuleResult,
) (StrategyEvaluationStatus, []StrategyRuleResult, error) {
	matchedCount, notMatchedCount, unavailableCount := 0, 0, 0
	for _, rule := range group.Rules {
		ruleResult, err := evaluator.evaluateRule(rule, metrics)
		if err != nil {
			return "", results, err
		}
		ruleResult.Group = name
		results = append(results, ruleResult)
		switch ruleResult.Status {
		case StrategyRuleMatched:
			matchedCount++
		case StrategyRuleNotMatched:
			notMatchedCount++
		case StrategyRuleNotEvaluable:
			unavailableCount++
		}
	}
	// all 中已明确失败就不是命中；any 中已有一条命中即可确定命中。
	if group.Combination == strategy.CombineAll {
		if notMatchedCount > 0 {
			return StrategyEvaluationNotMatched, results, nil
		}
		if unavailableCount > 0 {
			return StrategyEvaluationNotEvaluable, results, nil
		}
		return StrategyEvaluationMatched, results, nil
	}
	if matchedCount > 0 {
		return StrategyEvaluationMatched, results, nil
	}
	if unavailableCount > 0 {
		return StrategyEvaluationNotEvaluable, results, nil
	}
	return StrategyEvaluationNotMatched, results, nil
}

// aggregateStrategyEvaluationStatus 是 Stage 的总体质量摘要，不用于推导交易动作。
func aggregateStrategyEvaluationStatus(entry, exit StrategyEvaluationStatus) StrategyEvaluationStatus {
	// 任一规则组缺少判断依据时，总体状态必须保留 not_evaluable，不能被另一组的未命中掩盖。
	if entry == StrategyEvaluationNotEvaluable || exit == StrategyEvaluationNotEvaluable {
		return StrategyEvaluationNotEvaluable
	}
	if entry == StrategyEvaluationNotMatched || exit == StrategyEvaluationNotMatched {
		return StrategyEvaluationNotMatched
	}
	return StrategyEvaluationMatched
}

func (evaluator *StrategyEvaluator) evaluateRule(
	rule strategy.Rule, metrics map[string]StrategyMetricInput,
) (StrategyRuleResult, error) {
	result := StrategyRuleResult{RuleID: rule.ID}
	input, exists := metrics[rule.MetricCode]
	if !exists {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_missing"
		return result, nil
	}
	// 规则结果保留实际使用的 Result ID，后续诊断时可以回查原始证据。
	// ResultID 本身不是授权凭证；授权仍由上游 Researchflow Run/Stage 读取链路保证。
	result.ResultID = input.ResultID
	result.ResultType = input.ResultType
	if input.SchemaVersion != rule.SchemaVersion ||
		input.Metric.CalculationVersion != rule.AlgorithmVersion {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_version_mismatch"
		return result, nil
	}

	if !isPublishedStrategyMetric(rule.MetricCode) {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_not_strategy_supported"
		return result, nil
	}
	entry, err := evaluator.registry.LookupVersion(rule.MetricCode, rule.SchemaVersion, rule.AlgorithmVersion)
	if err != nil || entry.ValueType != registry.ValueTypeDecimalString {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_version_not_registered"
		return result, nil
	}

	// 指标没有可用数值时不能参与比较；degraded 但数值有效的指标可以参与，质量状态会在结果原因中保留。
	if input.Metric.MetricStatus != metric.StatusAvailable {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_not_available"
		return result, nil
	}
	if input.Metric.QualityStatus != metric.QualityValid && input.Metric.QualityStatus != metric.QualityDegraded {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "metric_quality_not_usable"
		return result, nil
	}
	if !thresholdFitsPrecision(rule.Threshold, entry.Precision.MaxIntegerDigits, entry.Precision.MaxFractionDigits) {
		result.Status = StrategyRuleNotEvaluable
		result.Reason = "threshold_precision_exceeded"
		return result, nil
	}

	// 先按 Registry 校验完整 Metric，再读取 Decimal 字符串；不能只凭字段名相信调用方传入的数值。
	raw, err := json.Marshal(input.Metric)
	if err != nil {
		return StrategyRuleResult{}, fmt.Errorf("%w: encode metric: %v", ErrStrategyEvaluationInput, err)
	}
	if err := evaluator.registry.ValidateMetric(rule.MetricCode, rule.SchemaVersion, rule.AlgorithmVersion, raw); err != nil {
		return StrategyRuleResult{}, fmt.Errorf("%w: metric validation failed: %v", ErrStrategyEvaluationInput, err)
	}
	var actual string
	if err := json.Unmarshal(input.Metric.Value, &actual); err != nil {
		return StrategyRuleResult{}, fmt.Errorf("%w: decimal metric value is not a string", ErrStrategyEvaluationInput)
	}
	matched, err := strategy.CompareDecimal(actual, rule.Threshold, rule.Operator)
	if err != nil {
		return StrategyRuleResult{}, fmt.Errorf("%w: decimal comparison failed: %v", ErrStrategyEvaluationInput, err)
	}
	result.Actual = actual
	if input.Metric.QualityStatus == metric.QualityDegraded {
		// 保留降级提示，但不把有真实数值且通过 Registry 校验的指标误判为不可评估。
		result.Reason = "metric_quality_degraded"
	}
	if matched {
		result.Status = StrategyRuleMatched
	} else {
		result.Status = StrategyRuleNotMatched
	}
	return result, nil
}

func validateStrategyEvaluationInput(input StrategyEvaluationInput) error {
	if strings.TrimSpace(input.SecurityID) == "" || strings.TrimSpace(input.SecurityID) != input.SecurityID ||
		len(input.SecurityID) > 128 {
		return ErrStrategyEvaluationInput
	}
	tradeDate, err := time.Parse("2006-01-02", input.TradeDate)
	if err != nil || tradeDate.Format("2006-01-02") != input.TradeDate {
		return ErrStrategyEvaluationInput
	}
	systemAsOf, err := time.Parse(time.RFC3339Nano, input.SystemAsOf)
	if err != nil || !strings.HasSuffix(input.SystemAsOf, "Z") ||
		systemAsOf.UTC().Format(time.RFC3339Nano) != input.SystemAsOf {
		return ErrStrategyEvaluationInput
	}
	return nil
}

// thresholdFitsPrecision 使用 Registry 声明的位数限制策略阈值，避免阈值精度超过指标定义。
// 比较仍由 big.Rat 完成；这里不做舍入，也不改变用户填写的阈值。
func thresholdFitsPrecision(value string, maxIntegerDigits, maxFractionDigits int) bool {
	unsigned := strings.TrimPrefix(value, "-")
	parts := strings.SplitN(unsigned, ".", 2)
	if len(parts[0]) > maxIntegerDigits {
		return false
	}
	return len(parts) == 1 || len(parts[1]) <= maxFractionDigits
}

// isPublishedStrategyMetric 只允许策略读取已有正式结果 Payload 的指标。
// momentum_60d 虽然存在内部 Registry Entry，但目前只供 Trend 内部计算，尚无独立发布的 Factor Result。
func isPublishedStrategyMetric(code string) bool {
	switch code {
	case registry.ProductionSMA20Code,
		registry.ProductionMADistanceCode,
		registry.ProductionMomentum5Code,
		registry.ProductionMomentum20Code:
		return true
	default:
		return false
	}
}
