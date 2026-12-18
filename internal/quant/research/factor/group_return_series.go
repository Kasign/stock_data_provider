package factor

import (
	"fmt"
	"math/big"
	"sort"
)

// DatedGroupReturnObservation 保存一个决策日的分组收益结果。
// 样本不足的决策日仍需提供固定长度的空 Groups，不能从序列中静默删除。
type DatedGroupReturnObservation struct {
	DecisionDate    string
	Groups          []GroupReturn
	TopBottomSpread *string
}

// GroupReturnSeriesValue 是某个分组跨决策日的等权平均收益。
// DecisionCount 统计该组具备有效日收益的决策日数量，不是证券数量。
type GroupReturnSeriesValue struct {
	Group         int     `json:"group"`
	DecisionCount int     `json:"decision_count"`
	MeanReturn    *string `json:"mean_return"`
}

// GroupReturnSeriesResult 汇总多个决策日的分组收益。
// 先计算每个决策日组内等权收益，再对有效决策日等权平均，避免证券数量较多的日期获得更高权重。
type GroupReturnSeriesResult struct {
	GroupCount                  int                      `json:"group_count"`
	DecisionCount               int                      `json:"decision_count"`
	Groups                      []GroupReturnSeriesValue `json:"groups"`
	TopBottomSpreadDecisionCount int                     `json:"top_bottom_spread_decision_count"`
	MeanTopBottomSpread         *string                  `json:"mean_top_bottom_spread"`
}

// AnalyzeGroupReturnSeries 计算各分组收益和头尾组收益差的跨日等权平均。
// 空组/样本不足日期保留在 DecisionCount 中，但不参与对应组的均值计算。
func AnalyzeGroupReturnSeries(observations []DatedGroupReturnObservation) (GroupReturnSeriesResult, error) {
	if len(observations) < 2 {
		return GroupReturnSeriesResult{}, invalid("group return series requires at least two decision dates")
	}
	points := append([]DatedGroupReturnObservation(nil), observations...)
	sort.Slice(points, func(i, j int) bool { return points[i].DecisionDate < points[j].DecisionDate })
	groupCount := len(points[0].Groups)
	if groupCount < 2 || groupCount > 20 {
		return GroupReturnSeriesResult{}, invalid("group return series group count must be 2..20")
	}
	groupSums := make([]*big.Rat, groupCount)
	groupDateCounts := make([]int, groupCount)
	spreadSum := new(big.Rat)
	spreadDateCount := 0
	for pointIndex, point := range points {
		date, err := parseDate(point.DecisionDate)
		if err != nil || date.Format("2006-01-02") != point.DecisionDate ||
			(pointIndex > 0 && points[pointIndex-1].DecisionDate == point.DecisionDate) ||
			len(point.Groups) != groupCount {
			return GroupReturnSeriesResult{}, invalid("group return series contains invalid or duplicate date or inconsistent groups")
		}
		for groupIndex, group := range point.Groups {
			if group.Group != groupIndex+1 || group.SampleCount < 0 {
				return GroupReturnSeriesResult{}, invalid("group return series contains invalid group metadata")
			}
			if group.SampleCount == 0 {
				if group.Return != nil {
					return GroupReturnSeriesResult{}, invalid("empty group must not contain a return")
				}
				continue
			}
			if group.Return == nil {
				return GroupReturnSeriesResult{}, invalid("non-empty group must contain a return")
			}
			value, parseErr := parseDecimal(*group.Return)
			if parseErr != nil || value.Cmp(big.NewRat(-1, 1)) <= 0 {
				return GroupReturnSeriesResult{}, invalid("group return series contains an invalid return")
			}
			if groupSums[groupIndex] == nil {
				groupSums[groupIndex] = new(big.Rat)
			}
			groupSums[groupIndex].Add(groupSums[groupIndex], value)
			groupDateCounts[groupIndex]++
		}
		if point.TopBottomSpread != nil {
			spread, parseErr := parseDecimal(*point.TopBottomSpread)
			if parseErr != nil {
				return GroupReturnSeriesResult{}, invalid("group return series contains an invalid top-bottom spread")
			}
			if point.Groups[0].SampleCount == 0 || point.Groups[groupCount-1].SampleCount == 0 {
				return GroupReturnSeriesResult{}, invalid("top-bottom spread requires both endpoint groups")
			}
			spreadSum.Add(spreadSum, spread)
			spreadDateCount++
		} else if point.Groups[0].SampleCount > 0 && point.Groups[groupCount-1].SampleCount > 0 {
			return GroupReturnSeriesResult{}, invalid("top-bottom spread is required when both endpoint groups are populated")
		}
	}
	result := GroupReturnSeriesResult{
		GroupCount: groupCount, DecisionCount: len(points),
		Groups: make([]GroupReturnSeriesValue, groupCount),
		TopBottomSpreadDecisionCount: spreadDateCount,
	}
	for index := range result.Groups {
		result.Groups[index].Group = index + 1
		result.Groups[index].DecisionCount = groupDateCounts[index]
		if groupDateCounts[index] > 0 {
			mean := new(big.Rat).Quo(groupSums[index], big.NewRat(int64(groupDateCounts[index]), 1))
			value := formatRatHalfEven(mean, groupReturnScale)
			result.Groups[index].MeanReturn = &value
		}
	}
	if spreadDateCount > 0 {
		mean := new(big.Rat).Quo(spreadSum, big.NewRat(int64(spreadDateCount), 1))
		value := formatRatHalfEven(mean, groupReturnScale)
		result.MeanTopBottomSpread = &value
	}
	return result, nil
}

// ValidateGroupReturnSeriesResult provides a small diagnostic helper for callers persisting the aggregate.
func ValidateGroupReturnSeriesResult(value GroupReturnSeriesResult) error {
	if value.DecisionCount < 2 || value.GroupCount < 2 || value.GroupCount > 20 || len(value.Groups) != value.GroupCount ||
		value.TopBottomSpreadDecisionCount < 0 || value.TopBottomSpreadDecisionCount > value.DecisionCount ||
		((value.TopBottomSpreadDecisionCount == 0) != (value.MeanTopBottomSpread == nil)) {
		return fmt.Errorf("%w: invalid group return series result", ErrInvalidCrossSection)
	}
	for index, group := range value.Groups {
		if group.Group != index+1 || group.DecisionCount < 0 || group.DecisionCount > value.DecisionCount ||
			((group.DecisionCount == 0) != (group.MeanReturn == nil)) {
			return fmt.Errorf("%w: invalid group return series group", ErrInvalidCrossSection)
		}
		if group.MeanReturn != nil {
			parsed, err := parseDecimal(*group.MeanReturn)
			if err != nil || parsed.Cmp(big.NewRat(-1, 1)) <= 0 {
				return fmt.Errorf("%w: invalid group return series mean", ErrInvalidCrossSection)
			}
		}
	}
	if value.MeanTopBottomSpread != nil {
		if _, err := parseDecimal(*value.MeanTopBottomSpread); err != nil {
			return fmt.Errorf("%w: invalid group return series spread", ErrInvalidCrossSection)
		}
	}
	return nil
}
