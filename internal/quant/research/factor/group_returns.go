package factor

import (
	"math"
	"math/big"
	"sort"
	"strings"
)

const groupReturnScale = 12

// GroupObservation 是单个决策日已通过 PIT 输入校验的因子值与未来收益。
// 本类型不验证 Snapshot 来源；生产调用必须先经过 BuildRankICInput。
type GroupObservation struct {
	Symbol        string
	FactorValue   string
	ForwardReturn string
}

// GroupReturn 描述一个因子分组的等权未来收益。空组的 Return 为 nil。
type GroupReturn struct {
	Group       int     `json:"group"`
	SampleCount int     `json:"sample_count"`
	Return      *string `json:"return"`
}

// GroupReturnResult 是单个决策日的分组收益与头尾组收益差。
type GroupReturnResult struct {
	GroupCount      int           `json:"group_count"`
	SampleCount     int           `json:"sample_count"`
	Groups          []GroupReturn `json:"groups"`
	TopBottomSpread *string       `json:"top_bottom_spread"`
}

// AnalyzeGroupReturns 按因子值升序分组，计算各组等权未来收益。
// 相同因子值不会被拆到不同组；组样本数允许不均匀，空组显式返回 nil。
// TopBottomSpread 固定表示高因子值组收益减低因子值组收益，不做因子方向调整。
func AnalyzeGroupReturns(observations []GroupObservation, groupCount int) (GroupReturnResult, error) {
	if groupCount < 2 || groupCount > 20 || len(observations) < groupCount {
		return GroupReturnResult{}, invalid("group_count must be 2..20 and sample count must cover groups")
	}
	type item struct {
		symbol string
		factor *big.Rat
		ret    *big.Rat
	}
	items := make([]item, len(observations))
	seen := make(map[string]struct{}, len(observations))
	for i, observation := range observations {
		if observation.Symbol == "" || strings.TrimSpace(observation.Symbol) != observation.Symbol {
			return GroupReturnResult{}, invalid("group observation symbol")
		}
		if _, ok := seen[observation.Symbol]; ok {
			return GroupReturnResult{}, invalid("duplicate group observation symbol")
		}
		seen[observation.Symbol] = struct{}{}
		factor, err := parseDecimal(observation.FactorValue)
		if err != nil {
			return GroupReturnResult{}, invalid("group factor value")
		}
		ret, err := parseDecimal(observation.ForwardReturn)
		if err != nil || ret.Cmp(big.NewRat(-1, 1)) <= 0 {
			return GroupReturnResult{}, invalid("group forward return must be greater than -1")
		}
		items[i] = item{symbol: observation.Symbol, factor: factor, ret: ret}
	}
	sort.Slice(items, func(i, j int) bool {
		cmp := items[i].factor.Cmp(items[j].factor)
		if cmp == 0 {
			return items[i].symbol < items[j].symbol
		}
		return cmp < 0
	})

	sums := make([]*big.Rat, groupCount)
	counts := make([]int, groupCount)
	for i := 0; i < len(items); {
		end := i + 1
		for end < len(items) && items[i].factor.Cmp(items[end].factor) == 0 {
			end++
		}
		// 使用并列组的平均排名定位分组，保证同因子值不会跨组。
		group := (i + end - 1) * groupCount / (2 * len(items))
		if group >= groupCount {
			group = groupCount - 1
		}
		for j := i; j < end; j++ {
			if sums[group] == nil {
				sums[group] = new(big.Rat)
			}
			sums[group].Add(sums[group], items[j].ret)
			counts[group]++
		}
		i = end
	}

	result := GroupReturnResult{
		GroupCount: groupCount, SampleCount: len(items),
		Groups: make([]GroupReturn, groupCount),
	}
	for i := range result.Groups {
		result.Groups[i].Group = i + 1
		result.Groups[i].SampleCount = counts[i]
		if counts[i] > 0 {
			mean := new(big.Rat).Quo(sums[i], big.NewRat(int64(counts[i]), 1))
			value := formatRatHalfEven(mean, groupReturnScale)
			result.Groups[i].Return = &value
		}
	}
	if counts[0] > 0 && counts[groupCount-1] > 0 {
		low, _ := new(big.Rat).SetString(*result.Groups[0].Return)
		high, _ := new(big.Rat).SetString(*result.Groups[groupCount-1].Return)
		spread := formatRatHalfEven(new(big.Rat).Sub(high, low), groupReturnScale)
		result.TopBottomSpread = &spread
	}
	return result, nil
}

// ICObservation 是一个决策日的 Rank IC。
type ICObservation struct {
	DecisionDate string
	RankIC       float64
}

// ICSeriesSummary 汇总多个决策日的 Rank IC 序列。
// ICIR 使用样本标准差；标准差为零时 ICIR 不定义，返回 nil。
type ICSeriesSummary struct {
	SampleCount       int      `json:"sample_count"`
	Mean              float64  `json:"mean"`
	SampleStdDev      float64  `json:"sample_std_dev"`
	PositiveRatio     float64  `json:"positive_ratio"`
	ICIR              *float64 `json:"icir"`
	FirstDecisionDate string   `json:"first_decision_date"`
	LastDecisionDate  string   `json:"last_decision_date"`
}

// AnalyzeICSeries 计算 IC 均值、IC 样本标准差、正值比例和 ICIR。
func AnalyzeICSeries(observations []ICObservation) (ICSeriesSummary, error) {
	if len(observations) < 2 {
		return ICSeriesSummary{}, invalid("IC series requires at least two decision dates")
	}
	points := append([]ICObservation(nil), observations...)
	sort.Slice(points, func(i, j int) bool { return points[i].DecisionDate < points[j].DecisionDate })
	var sum float64
	positive := 0
	for i, point := range points {
		date, err := parseDate(point.DecisionDate)
		if err != nil || date.Format("2006-01-02") != point.DecisionDate ||
			math.IsNaN(point.RankIC) || math.IsInf(point.RankIC, 0) || point.RankIC < -1 || point.RankIC > 1 {
			return ICSeriesSummary{}, invalid("IC series contains invalid date or value")
		}
		if i > 0 && points[i-1].DecisionDate == point.DecisionDate {
			return ICSeriesSummary{}, invalid("duplicate IC decision date")
		}
		sum += point.RankIC
		if point.RankIC > 0 {
			positive++
		}
	}
	mean := sum / float64(len(points))
	var squared float64
	for _, point := range points {
		delta := point.RankIC - mean
		squared += delta * delta
	}
	stdDev := math.Sqrt(squared / float64(len(points)-1))
	summary := ICSeriesSummary{
		SampleCount:       len(points),
		Mean:              mean,
		SampleStdDev:      stdDev,
		PositiveRatio:     float64(positive) / float64(len(points)),
		FirstDecisionDate: points[0].DecisionDate,
		LastDecisionDate:  points[len(points)-1].DecisionDate,
	}
	if stdDev > 0 {
		icir := mean / stdDev
		summary.ICIR = &icir
	}
	return summary, nil
}

// formatRatHalfEven 将有理数按指定小数位四舍六入五成双。
func formatRatHalfEven(value *big.Rat, scale int) string {
	factor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	numerator := new(big.Int).Mul(value.Num(), factor)
	denominator := value.Denom()
	negative := numerator.Sign() < 0
	numerator.Abs(numerator)
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(numerator, denominator, remainder)
	twiceRemainder := new(big.Int).Lsh(remainder, 1)
	cmp := twiceRemainder.Cmp(denominator)
	if cmp > 0 || (cmp == 0 && quotient.Bit(0) == 1) {
		quotient.Add(quotient, big.NewInt(1))
	}
	digits := quotient.String()
	for len(digits) <= scale {
		digits = "0" + digits
	}
	if scale > 0 {
		digits = digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
	}
	if negative && quotient.Sign() != 0 {
		digits = "-" + digits
	}
	return digits
}
