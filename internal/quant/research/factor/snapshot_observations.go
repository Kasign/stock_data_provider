package factor

import (
	"errors"
	"fmt"
	"sort"
	"time"

	quantfactor "example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
)

var ErrUnsupportedResearchFactor = errors.New("unsupported factor for cross-sectional research")

// ObservationExclusion 记录未进入 Rank IC 样本的证券及原因，不能静默丢弃。
type ObservationExclusion struct {
	Symbol     string
	ReasonCode string
}

// RankICInputBuildResult 包含可计算 Rank IC 的样本和所有被排除证券。
type RankICInputBuildResult struct {
	FactorCode               string
	ForwardReturnTradingDays int
	Request                  Request
	Exclusions               []ObservationExclusion
}

// BuildRankICInput 从经过校验的 Data Snapshot 构建一个因子/未来收益窗口的 Rank IC 输入。
// 本函数只使用 FeatureBars 计算因子，只使用 OutcomeBars 生成标签；两类数据绝不混用。
// ValidateResearchFactorCode 在请求 Data Snapshot 前校验因子是否属于当前支持集合。
func ValidateResearchFactorCode(code string) error {
	_, _, err := researchFactorCalculator(code)
	return err
}

func BuildRankICInput(
	snapshot researchdata.ResearchDataSnapshot,
	snapshotRequest researchdata.ResearchDataSnapshotRequest,
	factorCode string,
) (RankICInputBuildResult, error) {
	if err := snapshot.Validate(snapshotRequest); err != nil {
		return RankICInputBuildResult{}, fmt.Errorf("validate research data snapshot: %w", err)
	}
	requiredBars, calculate, err := researchFactorCalculator(factorCode)
	if err != nil {
		return RankICInputBuildResult{}, err
	}
	if len(snapshot.FeatureTradingDates) < requiredBars {
		return RankICInputBuildResult{}, fmt.Errorf("%w: factor %s requires %d feature bars", ErrInvalidCrossSection, factorCode, requiredBars)
	}

	decisionAsOf, _ := time.Parse(time.RFC3339Nano, snapshot.DecisionAsOf)
	researchSystemAsOf, _ := time.Parse(time.RFC3339Nano, snapshot.ResearchSystemAsOf)
	outcomeEndDate := snapshot.OutcomeTradingDates[len(snapshot.OutcomeTradingDates)-1]
	result := RankICInputBuildResult{
		FactorCode:               factorCode,
		ForwardReturnTradingDays: snapshotRequest.ForwardReturnTradingDays,
		Request: Request{
			DecisionDate:           snapshot.DecisionDate,
			DecisionAsOf:           decisionAsOf,
			ResearchSystemAsOf:     researchSystemAsOf,
			ForwardReturnStartDate: snapshot.OutcomeTradingDates[0],
			ForwardReturnEndDate:   outcomeEndDate,
		},
		Exclusions: make([]ObservationExclusion, 0),
	}

	// 因子只使用决策日及之前最近 requiredBars 个交易日，避免把未来行情带入特征。
	featureDates := snapshot.FeatureTradingDates[len(snapshot.FeatureTradingDates)-requiredBars:]
	for _, security := range snapshot.Securities {
		member := security.Membership
		if member.QualityStatus != "valid" {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "membership_quality_not_valid"})
			continue
		}

		featureBars := indexResearchBars(security.FeatureBars)
		closes := make([]string, 0, requiredBars)
		// 因子依赖窗口内的全部行情，因此其业务可用时间取所有输入行情中最晚的时间。
		factorAvailableAt := time.Time{}
		featureUnavailable := false
		for _, date := range featureDates {
			bar, exists := featureBars[date]
			if !exists || bar.QualityStatus != "valid" || bar.TradingStatus != "traded" || bar.Close == nil {
				featureUnavailable = true
				break
			}
			closes = append(closes, *bar.Close)
			availableAt, parseErr := time.Parse(time.RFC3339Nano, bar.BusinessAvailableAt)
			if parseErr != nil {
				return RankICInputBuildResult{}, fmt.Errorf("invalid feature BusinessAvailableAt for %s on %s", member.Symbol, date)
			}
			if availableAt.After(factorAvailableAt) {
				factorAvailableAt = availableAt
			}
		}
		if featureUnavailable {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "feature_window_unavailable"})
			continue
		}

		factorResult, err := calculate(closes)
		if err != nil {
			return RankICInputBuildResult{}, fmt.Errorf("calculate factor %s for %s: %w", factorCode, member.Symbol, err)
		}
		if factorResult.Status != quantfactor.StatusAvailable {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "factor_insufficient_data"})
			continue
		}

		if security.OutcomeBaseClose == nil {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "outcome_base_close_unavailable"})
			continue
		}
		if security.OutcomeBaseQualityStatus != "valid" {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "outcome_base_quality_not_valid"})
			continue
		}
		outcomeBars := indexResearchBars(security.OutcomeBars)
		// 只用完整未来窗口的终点行情计算标签；中间日数据不代替终点，也不补齐缺失收益。
		outcomeBar, exists := outcomeBars[outcomeEndDate]
		if !exists {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "forward_return_bar_missing"})
			continue
		}
		if outcomeBar.QualityStatus != "valid" || outcomeBar.TradingStatus != "traded" || outcomeBar.Close == nil {
			result.Exclusions = append(result.Exclusions, ObservationExclusion{Symbol: member.Symbol, ReasonCode: "forward_return_close_unavailable"})
			continue
		}
		forwardReturn, err := quantfactor.DecimalReturn(*outcomeBar.Close, *security.OutcomeBaseClose)
		if err != nil {
			return RankICInputBuildResult{}, fmt.Errorf("calculate forward return for %s: %w", member.Symbol, err)
		}
		// 标签只有在基准价和终点价都已业务可用后才算可用，取两者中较晚的时间。
		forwardReturnAvailableAt, _ := time.Parse(time.RFC3339Nano, outcomeBar.BusinessAvailableAt)
		outcomeBaseAvailableAt, _ := time.Parse(time.RFC3339Nano, security.OutcomeBaseBusinessAvailableAt)
		if outcomeBaseAvailableAt.After(forwardReturnAvailableAt) {
			forwardReturnAvailableAt = outcomeBaseAvailableAt
		}
		if !forwardReturnAvailableAt.After(decisionAsOf) || forwardReturnAvailableAt.After(researchSystemAsOf) {
			return RankICInputBuildResult{}, fmt.Errorf("forward return for %s violates the research availability window", member.Symbol)
		}

		result.Request.Observations = append(result.Request.Observations, Observation{
			Symbol:                   member.Symbol,
			FactorValue:              factorResult.Value,
			FactorAvailableAt:        factorAvailableAt,
			ForwardReturn:            forwardReturn,
			ForwardReturnAvailableAt: forwardReturnAvailableAt,
		})
	}
	sort.Slice(result.Exclusions, func(i, j int) bool {
		return result.Exclusions[i].Symbol < result.Exclusions[j].Symbol
	})
	return result, nil
}

func researchFactorCalculator(code string) (int, func([]string) (quantfactor.DecimalResult, error), error) {
	switch code {
	case "ma20_distance":
		return 20, quantfactor.DecimalMADistance20, nil
	case "momentum_5d":
		return 6, quantfactor.DecimalMomentum5, nil
	case "momentum_20d":
		return 21, quantfactor.DecimalMomentum20, nil
	default:
		return 0, nil, ErrUnsupportedResearchFactor
	}
}

// indexResearchBars 将已通过 Snapshot.Validate 的唯一交易日行情转成按日期索引，便于精确取数。
func indexResearchBars(bars []researchdata.ResearchDailyBar) map[string]researchdata.ResearchDailyBar {
	indexed := make(map[string]researchdata.ResearchDailyBar, len(bars))
	for _, bar := range bars {
		indexed[bar.TradeDate] = bar
	}
	return indexed
}
