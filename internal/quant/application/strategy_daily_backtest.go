package application

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	quantbacktest "example.com/stock-analysis-flow/internal/quant/backtest"
	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/indicator"
	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/registry"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

// StrategyDailyBar 是策略回测计算所需的最小日线事实，不依赖 Data/Contract 层 DTO。
type StrategyDailyBar struct {
	TradeDate     string
	Open          string
	Close         string
	QualityStatus string
}

// EvaluateDailyBars 使用指定交易日及其之前的日线收盘价评估固定策略版本。
// 调用方必须只传入截至 tradeDate 的有效日线；历史回测不能把未来 K 线传入本方法。
func (evaluator *StrategyEvaluator) EvaluateDailyBars(
	version strategy.Version,
	securityID, tradeDate, systemAsOf string,
	bars []StrategyDailyBar,
) (StrategyEvaluationResult, error) {
	if evaluator == nil || len(bars) == 0 || securityID == "" || tradeDate == "" || systemAsOf == "" {
		return StrategyEvaluationResult{}, ErrStrategyEvaluationInput
	}
	closes := make([]string, 0, len(bars))
	previousDate := ""
	for _, bar := range bars {
		if bar.TradeDate == "" || bar.TradeDate > tradeDate ||
			(previousDate != "" && previousDate >= bar.TradeDate) ||
			(bar.QualityStatus != "valid" && bar.QualityStatus != "degraded") {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: daily backtest bars are not valid ascending PIT input", ErrStrategyEvaluationInput)
		}
		closes = append(closes, bar.Close)
		previousDate = bar.TradeDate
	}
	if previousDate != tradeDate {
		return StrategyEvaluationResult{}, fmt.Errorf("%w: daily backtest input does not end on trade date", ErrStrategyEvaluationInput)
	}

	inputs := make([]StrategyMetricInput, 0, 4)
	// 所有指标都使用当前日期及之前的收盘价；不足窗口时保留显式 null，不补零。
	if _, err := evaluator.registry.LookupVersion(registry.ProductionSMA20Code, registry.ProductionSMA20SchemaVersion, registry.ProductionSMA20AlgorithmVersion); err == nil {
		value, status, count, err := dailySMAMetric(closes)
		if err != nil {
			return StrategyEvaluationResult{}, err
		}
		inputs = append(inputs, newDailyMetricInput(securityID, tradeDate, systemAsOf,
			registry.ProductionSMA20Code, registry.ProductionSMA20SchemaVersion,
			registry.ProductionSMA20Unit, "20d", registry.ProductionSMA20AlgorithmVersion,
			value, status, count, dailyBacktestMetricQuality(bars, count)))
	}
	factorDefinitions := []struct {
		code, period string
		calculate    func([]string) (factor.DecimalResult, error)
	}{
		{registry.ProductionMADistanceCode, "20d", factor.DecimalMADistance20},
		{registry.ProductionMomentum5Code, "5d", factor.DecimalMomentum5},
		{registry.ProductionMomentum20Code, "20d", factor.DecimalMomentum20},
	}
	for _, definition := range factorDefinitions {
		if _, err := evaluator.registry.LookupVersion(definition.code, registry.ProductionFactorSchemaVersion, registry.ProductionFactorAlgorithmVersion); err != nil {
			continue
		}
		result, err := definition.calculate(closes)
		if err != nil {
			return StrategyEvaluationResult{}, fmt.Errorf("%w: calculate %s: %v", ErrStrategyEvaluationInput, definition.code, err)
		}
		var value *string
		status := metric.StatusInsufficientData
		if result.Status == factor.StatusAvailable {
			current := result.Value
			value = &current
			status = metric.StatusAvailable
		}
		inputs = append(inputs, newDailyMetricInput(securityID, tradeDate, systemAsOf,
			definition.code, registry.ProductionFactorSchemaVersion, registry.ProductionFactorUnit,
			definition.period, registry.ProductionFactorAlgorithmVersion, value, status, result.SampleCount,
			dailyBacktestMetricQuality(bars, result.SampleCount)))
	}
	return evaluator.Evaluate(version, StrategyEvaluationInput{
		SecurityID: securityID, TradeDate: tradeDate, SystemAsOf: systemAsOf, Metrics: inputs,
	})
}

// StrategyDailyBacktestInput 是单证券日频回测的应用输入；Bars 必须来自调用方已授权读取的 Data Snapshot。
type StrategyDailyBacktestInput struct {
	Version    strategy.Version
	SecurityID string
	StartDate  string
	EndDate    string
	SystemAsOf string
	// WarmupBars 只参与指标历史计算，不进入模拟引擎、决策日期或权益账本。
	WarmupBars    []StrategyDailyBar
	Bars          []StrategyDailyBar
	ExcludedDates []string
	Config        quantbacktest.Config
}

// StrategyBacktester 组合策略求值器与日线模拟引擎；不负责读取数据或持久化结果。
type StrategyBacktester struct {
	evaluator *StrategyEvaluator
}

// NewStrategyBacktester 创建复用既有 StrategyEvaluator 的日线回测应用服务。
func NewStrategyBacktester(evaluator *StrategyEvaluator) (*StrategyBacktester, error) {
	if evaluator == nil || evaluator.registry == nil {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	return &StrategyBacktester{evaluator: evaluator}, nil
}

// RunDailyBacktest 统一执行逐日策略求值和日线模拟，供 Researchflow Stage 与其他内部调用方复用。
// 它不读取 Provider/数据库，也不创建 Snapshot；输入行情必须先由调用方完成授权读取。
func (backtester *StrategyBacktester) RunDailyBacktest(
	ctx context.Context, input StrategyDailyBacktestInput,
) (quantbacktest.Result, error) {
	if backtester == nil || backtester.evaluator == nil || ctx == nil ||
		strings.TrimSpace(input.SecurityID) == "" || input.SystemAsOf == "" ||
		!validDailyBacktestDate(input.StartDate) || !validDailyBacktestDate(input.EndDate) ||
		input.StartDate > input.EndDate || len(input.Bars) == 0 {
		return quantbacktest.Result{}, ErrStrategyEvaluationInput
	}

	bars := make([]quantbacktest.Bar, 0, len(input.Bars))
	evaluations := make([]quantbacktest.RuleGroupEvaluation, 0, len(input.Bars))
	firstBacktestDate := input.Bars[0].TradeDate
	if !validDailyBacktestDate(firstBacktestDate) || firstBacktestDate < input.StartDate ||
		firstBacktestDate > input.EndDate {
		return quantbacktest.Result{}, fmt.Errorf("%w: first formal backtest bar is outside the requested range", ErrStrategyEvaluationInput)
	}
	metricHistory := make([]StrategyDailyBar, 0, len(input.WarmupBars)+len(input.Bars))
	excludedDates := append([]string(nil), input.ExcludedDates...)
	sort.Strings(excludedDates)
	excludedIndex := 0
	historyStart := 0
	previousDate := ""
	for index, bar := range input.WarmupBars {
		if !validDailyBacktestDate(bar.TradeDate) || bar.TradeDate >= firstBacktestDate ||
			(index > 0 && input.WarmupBars[index-1].TradeDate >= bar.TradeDate) ||
			(bar.QualityStatus != "valid" && bar.QualityStatus != "degraded") {
			return quantbacktest.Result{}, fmt.Errorf("%w: warm-up bars must be valid, ascending and before the requested range", ErrStrategyEvaluationInput)
		}
		for excludedIndex < len(excludedDates) && excludedDates[excludedIndex] < bar.TradeDate {
			if excludedDates[excludedIndex] > previousDate {
				historyStart = index
			}
			excludedIndex++
		}
		metricHistory = append(metricHistory, bar)
		previousDate = bar.TradeDate
	}
	for index, bar := range input.Bars {
		if err := ctx.Err(); err != nil {
			return quantbacktest.Result{}, err
		}
		if !validDailyBacktestDate(bar.TradeDate) ||
			bar.TradeDate < input.StartDate || bar.TradeDate > input.EndDate ||
			(index > 0 && input.Bars[index-1].TradeDate >= bar.TradeDate) ||
			(previousDate != "" && previousDate >= bar.TradeDate) {
			return quantbacktest.Result{}, fmt.Errorf("%w: daily backtest bars are outside the requested range or not ascending", ErrStrategyEvaluationInput)
		}
		if bar.QualityStatus != "valid" && bar.QualityStatus != "degraded" {
			return quantbacktest.Result{}, fmt.Errorf("%w: daily backtest bar %s has unsupported quality", ErrStrategyEvaluationInput, bar.TradeDate)
		}

		// 被排除的交易日会切断指标预热窗口；不跨越缺失日拼接历史样本。
		historyIndex := len(input.WarmupBars) + index
		for excludedIndex < len(excludedDates) && excludedDates[excludedIndex] < bar.TradeDate {
			if excludedDates[excludedIndex] > previousDate {
				historyStart = historyIndex
			}
			excludedIndex++
		}
		metricHistory = append(metricHistory, bar)
		bars = append(bars, quantbacktest.Bar{
			TradeDate: bar.TradeDate, Open: bar.Open, Close: bar.Close,
		})
		evaluation, err := backtester.evaluator.EvaluateDailyBars(
			input.Version, input.SecurityID, bar.TradeDate, input.SystemAsOf,
			metricHistory[historyStart:historyIndex+1],
		)
		if err != nil {
			return quantbacktest.Result{}, err
		}
		evaluations = append(evaluations, quantbacktest.RuleGroupEvaluation{
			TradeDate:   bar.TradeDate,
			EntryStatus: quantbacktest.EvaluationStatus(evaluation.EntryStatus),
			ExitStatus:  quantbacktest.EvaluationStatus(evaluation.ExitStatus),
			EntryReason: dailyBacktestGroupReason(evaluation.RuleResults, "entry"),
			ExitReason:  dailyBacktestGroupReason(evaluation.RuleResults, "exit"),
		})
		previousDate = bar.TradeDate
	}
	return quantbacktest.RunWithRuleGroups(bars, evaluations, input.Config)
}

func validDailyBacktestDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func dailyBacktestGroupReason(results []StrategyRuleResult, group string) string {
	reasons := make([]string, 0, len(results))
	for _, result := range results {
		if result.Group != group || result.Reason == "" {
			continue
		}
		reasons = append(reasons, result.RuleID+":"+result.Reason)
	}
	return strings.Join(reasons, ",")
}

// dailySMAMetric 保留 SMA 的 exact 精度策略；无法有限十进制表示时标记 unknown，绝不暗中舍入。
func dailySMAMetric(closes []string) (*string, metric.Status, int, error) {
	result, err := indicator.DecimalSMA(closes, indicator.SMAParams{Window: 20})
	if err != nil {
		if err == indicator.ErrNonTerminatingDecimal {
			count := len(closes)
			if count > 20 {
				count = 20
			}
			return nil, metric.StatusUnknown, count, nil
		}
		return nil, "", 0, fmt.Errorf("%w: calculate SMA20: %v", ErrStrategyEvaluationInput, err)
	}
	if result.Status != indicator.StatusAvailable {
		return nil, metric.StatusInsufficientData, result.SampleCount, nil
	}
	value := result.Value
	return &value, metric.StatusAvailable, result.SampleCount, nil
}

// dailyBacktestMetricQuality 只检查指标实际使用的尾部样本，避免窗口外的降级日线污染当前指标质量。
func dailyBacktestMetricQuality(bars []StrategyDailyBar, sampleCount int) metric.QualityStatus {
	quality := metric.QualityValid
	if sampleCount > len(bars) {
		sampleCount = len(bars)
	}
	for _, bar := range bars[len(bars)-sampleCount:] {
		if bar.QualityStatus == "degraded" {
			quality = metric.QualityDegraded
			break
		}
	}
	return quality
}

// newDailyMetricInput 以 JSON 字符串保存精确十进制值；缺失值为 null，不转换成 0。
func newDailyMetricInput(
	securityID, tradeDate, systemAsOf, code, schemaVersion, unit, period, algorithmVersion string,
	value *string, status metric.Status, sampleCount int, qualityStatus metric.QualityStatus,
) StrategyMetricInput {
	rawValue := json.RawMessage("null")
	if value != nil {
		encoded, _ := json.Marshal(*value)
		rawValue = encoded
	}
	count := sampleCount
	return StrategyMetricInput{
		SecurityID: securityID, TradeDate: tradeDate, SchemaVersion: schemaVersion,
		Metric: metric.Metric{
			MetricCode: code, Value: rawValue, Unit: unit, Period: period,
			SystemAsOf: systemAsOf, QualityStatus: qualityStatus,
			MetricStatus: status, CalculationVersion: algorithmVersion,
			SampleCount: &count, LowerBound: json.RawMessage("null"), UpperBound: json.RawMessage("null"),
		},
	}
}
