// Package factor 提供因子横截面研究算法；本包不读取数据、不持久化结果，也不装配 Researchflow。
package factor

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidCrossSection = errors.New("invalid factor research cross-section"),
	// ErrUndefinedRankIC 表示输入有效，但因子值或收益为常量，无法定义秩相关系数。
	ErrUndefinedRankIC = errors.New("rank correlation is undefined for a constant series")
	decimalValuePattern    = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
)

// Observation 是同一决策时点下的一只证券的因子值与未来收益。
// FactorAvailableAt 是因子事实的业务可用时间；ForwardReturnAvailableAt 是未来收益标签的业务可用时间。
// 两者都不是采集、入库或观察时间。
type Observation struct {
	Symbol                   string    `json:"symbol"`
	FactorValue              string    `json:"factor_value"`
	FactorAvailableAt        time.Time `json:"factor_available_at"`
	ForwardReturn            string    `json:"forward_return"`
	ForwardReturnAvailableAt time.Time `json:"forward_return_available_at"`
}

// Request 描述一个横截面。DecisionAsOf 是历史决策时点，ResearchSystemAsOf 是本次研究的系统截止时间。
// ForwardReturn 必须是决策日之后区间的真实收益，且标签在 ResearchSystemAsOf 前已经业务可用。
// 本算法不负责生成收益，也不负责证明输入来自权威 PIT Snapshot。
type Request struct {
	DecisionDate           string        `json:"decision_date"`
	DecisionAsOf           time.Time     `json:"decision_as_of"`
	ResearchSystemAsOf     time.Time     `json:"research_system_as_of"`
	ForwardReturnStartDate string        `json:"forward_return_start_date"`
	ForwardReturnEndDate   string        `json:"forward_return_end_date"`
	Observations           []Observation `json:"observations"`
}

// RankICResult 是单个决策时点的 Spearman Rank IC。
type RankICResult struct {
	DecisionDate           string  `json:"decision_date"`
	DecisionAsOf           string  `json:"decision_as_of"`
	ResearchSystemAsOf     string  `json:"research_system_as_of"`
	ForwardReturnStartDate string  `json:"forward_return_start_date"`
	ForwardReturnEndDate   string  `json:"forward_return_end_date"`
	SampleCount            int     `json:"sample_count"`
	RankIC                 float64 `json:"rank_ic"`
}

// AnalyzeRankIC 计算因子值与未来收益的 Spearman 秩相关系数。
// 相同因子值/收益使用平均秩；小数输入先用 big.Rat 精确比较，避免 float64
// 把相邻的高精度因子值错误地合并为并列值。最终相关系数以 float64 表达。
func AnalyzeRankIC(request Request) (RankICResult, error) {
	decisionDate, err := parseDate(request.DecisionDate)
	if err != nil {
		return RankICResult{}, invalid("decision_date")
	}
	startDate, err := parseDate(request.ForwardReturnStartDate)
	if err != nil || !startDate.After(decisionDate) {
		return RankICResult{}, invalid("forward_return_start_date must be after decision_date")
	}
	endDate, err := parseDate(request.ForwardReturnEndDate)
	if err != nil || endDate.Before(startDate) {
		return RankICResult{}, invalid("forward_return_end_date")
	}
	if request.DecisionAsOf.IsZero() || request.DecisionAsOf.Location() != time.UTC ||
		request.ResearchSystemAsOf.IsZero() || request.ResearchSystemAsOf.Location() != time.UTC ||
		request.DecisionAsOf.After(request.ResearchSystemAsOf) {
		return RankICResult{}, invalid("decision_as_of and research_system_as_of must be ordered UTC timestamps")
	}
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	if request.DecisionAsOf.In(shanghai).Format("2006-01-02") != request.DecisionDate {
		return RankICResult{}, invalid("decision_as_of must fall within decision_date in Asia/Shanghai")
	}
	if len(request.Observations) < 3 {
		return RankICResult{}, invalid("at least three observations are required")
	}

	seen := make(map[string]struct{}, len(request.Observations))
	factorValues := make([]*big.Rat, len(request.Observations))
	forwardReturns := make([]*big.Rat, len(request.Observations))
	for index, observation := range request.Observations {
		symbol := strings.TrimSpace(observation.Symbol)
		if symbol == "" || symbol != observation.Symbol {
			return RankICResult{}, invalid("observation symbol")
		}
		if _, exists := seen[symbol]; exists {
			return RankICResult{}, invalid("duplicate observation symbol")
		}
		seen[symbol] = struct{}{}
		if observation.FactorAvailableAt.IsZero() ||
			observation.FactorAvailableAt.Location() != time.UTC ||
			observation.FactorAvailableAt.After(request.DecisionAsOf) {
			return RankICResult{}, invalid("factor value was not available at decision_as_of")
		}
		if observation.ForwardReturnAvailableAt.IsZero() ||
			observation.ForwardReturnAvailableAt.Location() != time.UTC ||
			!observation.ForwardReturnAvailableAt.After(request.DecisionAsOf) ||
			observation.ForwardReturnAvailableAt.After(request.ResearchSystemAsOf) {
			return RankICResult{}, invalid("forward return label availability must be after decision_as_of and not after research_system_as_of")
		}
		factorValues[index], err = parseDecimal(observation.FactorValue)
		if err != nil {
			return RankICResult{}, invalid("factor_value")
		}
		forwardReturns[index], err = parseDecimal(observation.ForwardReturn)
		if err != nil {
			return RankICResult{}, invalid("forward_return")
		}
	}

	factorRanks := averageRanks(factorValues)
	returnRanks := averageRanks(forwardReturns)
	rankIC, err := pearson(factorRanks, returnRanks)
	if err != nil {
		return RankICResult{}, err
	}
	return RankICResult{
		DecisionDate:           request.DecisionDate,
		DecisionAsOf:           request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:     request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		ForwardReturnStartDate: request.ForwardReturnStartDate,
		ForwardReturnEndDate:   request.ForwardReturnEndDate,
		SampleCount:            len(request.Observations),
		RankIC:                 rankIC,
	}, nil
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, ErrInvalidCrossSection
	}
	return parsed, nil
}

func parseDecimal(value string) (*big.Rat, error) {
	if !decimalValuePattern.MatchString(value) {
		return nil, ErrInvalidCrossSection
	}
	parsed, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, ErrInvalidCrossSection
	}
	return parsed, nil
}

type rankedValue struct {
	index int
	value *big.Rat
}

// averageRanks 对精确数值排序，并列值共享平均秩，秩从 1 开始。
func averageRanks(values []*big.Rat) []float64 {
	ordered := make([]rankedValue, len(values))
	for index, value := range values {
		ordered[index] = rankedValue{index: index, value: value}
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].value.Cmp(ordered[j].value) < 0
	})
	ranks := make([]float64, len(values))
	for start := 0; start < len(ordered); {
		end := start + 1
		for end < len(ordered) && ordered[start].value.Cmp(ordered[end].value) == 0 {
			end++
		}
		// end 为排他下标；对应的名次是 start+1 到 end。
		average := (float64(start+1) + float64(end)) / 2
		for index := start; index < end; index++ {
			ranks[ordered[index].index] = average
		}
		start = end
	}
	return ranks
}

func pearson(left, right []float64) (float64, error) {
	if len(left) != len(right) || len(left) < 2 {
		return 0, invalid("rank vectors")
	}
	var leftMean, rightMean float64
	for index := range left {
		leftMean += left[index] / float64(len(left))
		rightMean += right[index] / float64(len(right))
	}
	var covariance, leftVariance, rightVariance float64
	for index := range left {
		x := left[index] - leftMean
		y := right[index] - rightMean
		covariance += x * y
		leftVariance += x * x
		rightVariance += y * y
	}
	if leftVariance == 0 || rightVariance == 0 {
		return 0, fmt.Errorf("%w: %w", ErrInvalidCrossSection, ErrUndefinedRankIC)
	}
	value := covariance / math.Sqrt(leftVariance*rightVariance)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, invalid("rank correlation is not finite")
	}
	// 浮点舍入可能产生极小的越界，限制在相关系数的数学定义域内。
	if value > 1 && value < 1+1e-12 {
		value = 1
	}
	if value < -1 && value > -1-1e-12 {
		value = -1
	}
	if value < -1 || value > 1 {
		return 0, invalid("rank correlation is outside [-1, 1]")
	}
	return value, nil
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidCrossSection, reason)
}
