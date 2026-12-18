package result

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	researchfactor "example.com/stock-analysis-flow/internal/quant/research/factor"
)

const (
	factorResearchSeriesResultType           = "factor_research_series"
	factorResearchSeriesPayloadSchemaVersion = "1.0.0"
)

var ErrInvalidFactorResearchSeriesPayload = errors.New("invalid factor research series payload")

// FactorResearchSeriesDecision 保存一个决策日的因子统计结果。
// 样本不足、数据不足和 Rank IC 不可定义均显式保留，不通过删除日期掩盖缺失。
type FactorResearchSeriesDecision struct {
	DecisionDate           string                      `json:"decision_date"`
	DecisionAsOf           string                      `json:"decision_as_of"`
	ForwardReturnStartDate string                      `json:"forward_return_start_date"`
	ForwardReturnEndDate   string                      `json:"forward_return_end_date"`
	SampleCount            int                         `json:"sample_count"`
	RankICStatus           string                      `json:"rank_ic_status"`
	RankIC                 *float64                    `json:"rank_ic"`
	GroupReturnStatus      string                      `json:"group_return_status"`
	Groups                 []FactorResearchGroupReturn `json:"groups"`
	TopBottomSpread        *string                     `json:"top_bottom_spread"`
	Exclusions             []FactorResearchExclusion   `json:"exclusions"`
}

// FactorResearchSeriesICSummary 是至少两个有效决策日的 Rank IC 序列统计。
// 标准差使用样本标准差；标准差为零时 ICIR 不定义，保留为 null。
type FactorResearchSeriesICSummary struct {
	SampleCount       int      `json:"sample_count"`
	Mean              float64  `json:"mean"`
	SampleStdDev      float64  `json:"sample_std_dev"`
	PositiveRatio     float64  `json:"positive_ratio"`
	ICIR              *float64 `json:"icir"`
	FirstDecisionDate string   `json:"first_decision_date"`
	LastDecisionDate  string   `json:"last_decision_date"`
}

// FactorResearchSeriesGroupSummary 是一个分组跨有效决策日的等权平均收益。
type FactorResearchSeriesGroupSummary struct {
	Group         int     `json:"group"`
	DecisionCount int     `json:"decision_count"`
	MeanReturn    *string `json:"mean_return"`
}

// FactorResearchSeriesGroupReturnSummary 汇总跨日分组收益；日期权重相同，不按证券数加权。
type FactorResearchSeriesGroupReturnSummary struct {
	Groups                       []FactorResearchSeriesGroupSummary `json:"groups"`
	TopBottomSpreadDecisionCount int                                `json:"top_bottom_spread_decision_count"`
	MeanTopBottomSpread          *string                            `json:"mean_top_bottom_spread"`
}

// FactorResearchSeriesPayload 保存一个不可变批次快照上的多决策日因子研究结果。
// 原始行情不复制进结果；BatchSnapshotRef 是唯一输入快照引用。
type FactorResearchSeriesPayload struct {
	FactorCode               string                                 `json:"factor_code"`
	BatchSnapshotRef         string                                 `json:"batch_snapshot_ref"`
	ForwardReturnTradingDays int                                    `json:"forward_return_trading_days"`
	ResearchSystemAsOf       string                                 `json:"research_system_as_of"`
	GroupCount               int                                    `json:"group_count"`
	DecisionCount            int                                    `json:"decision_count"`
	Decisions                []FactorResearchSeriesDecision         `json:"decisions"`
	ICSeries                 *FactorResearchSeriesICSummary         `json:"ic_series"`
	GroupReturnSeries        FactorResearchSeriesGroupReturnSummary `json:"group_return_series"`
}

// NewFactorResearchSeriesPayload 构造并校验多决策日结果，避免调用方持有可变切片或指针。
func NewFactorResearchSeriesPayload(value FactorResearchSeriesPayload) (FactorResearchSeriesPayload, error) {
	value = cloneFactorResearchSeriesPayload(value)
	if err := validateFactorResearchSeriesPayload(value); err != nil {
		return FactorResearchSeriesPayload{}, err
	}
	return value, nil
}

// Summary 返回与内部状态隔离的深拷贝。
func (p FactorResearchSeriesPayload) Summary() FactorResearchSeriesPayload {
	return cloneFactorResearchSeriesPayload(p)
}

func (FactorResearchSeriesPayload) resultType() string { return factorResearchSeriesResultType }
func (FactorResearchSeriesPayload) payloadSchemaVersion() string {
	return factorResearchSeriesPayloadSchemaVersion
}
func (p FactorResearchSeriesPayload) validate() error { return validateFactorResearchSeriesPayload(p) }
func (p FactorResearchSeriesPayload) marshalPayload() ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	type payloadJSON FactorResearchSeriesPayload
	return json.Marshal(payloadJSON(p))
}
func (p FactorResearchSeriesPayload) MarshalJSON() ([]byte, error) { return p.marshalPayload() }

// DecodeFactorResearchSeriesPayload 严格解码已注册的多决策日结果。
func DecodeFactorResearchSeriesPayload(raw json.RawMessage) (FactorResearchSeriesPayload, error) {
	if _, err := manifest.FingerprintPayload(raw); err != nil {
		return FactorResearchSeriesPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchSeriesPayload, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return FactorResearchSeriesPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchSeriesPayload, err)
	}
	for _, field := range []string{"factor_code", "batch_snapshot_ref", "forward_return_trading_days", "research_system_as_of", "group_count", "decision_count", "decisions", "ic_series", "group_return_series"} {
		if _, exists := fields[field]; !exists {
			return FactorResearchSeriesPayload{}, fmt.Errorf("%w: missing field %q", ErrInvalidFactorResearchSeriesPayload, field)
		}
	}
	var value FactorResearchSeriesPayload
	if err := decodeStrictPayload(raw, &value); err != nil {
		return FactorResearchSeriesPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchSeriesPayload, err)
	}
	return NewFactorResearchSeriesPayload(value)
}

func validateFactorResearchSeriesPayload(value FactorResearchSeriesPayload) error {
	validFactor := value.FactorCode == "ma20_distance" || value.FactorCode == "momentum_5d" || value.FactorCode == "momentum_20d"
	researchAsOf, asOfErr := time.Parse(time.RFC3339Nano, value.ResearchSystemAsOf)
	if !validFactor || !validResultText(value.BatchSnapshotRef) || value.ForwardReturnTradingDays <= 0 ||
		asOfErr != nil || researchAsOf.UTC().Format(time.RFC3339Nano) != value.ResearchSystemAsOf ||
		value.GroupCount < 2 || value.GroupCount > 20 || value.DecisionCount < 2 ||
		value.Decisions == nil || len(value.Decisions) != value.DecisionCount ||
		value.GroupReturnSeries.Groups == nil || len(value.GroupReturnSeries.Groups) != value.GroupCount {
		return ErrInvalidFactorResearchSeriesPayload
	}

	icObservations := make([]researchfactor.ICObservation, 0, len(value.Decisions))
	groupObservations := make([]researchfactor.DatedGroupReturnObservation, 0, len(value.Decisions))
	previousDate := ""
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	for _, decision := range value.Decisions {
		decisionDate, dateErr := time.Parse("2006-01-02", decision.DecisionDate)
		startDate, startErr := time.Parse("2006-01-02", decision.ForwardReturnStartDate)
		endDate, endErr := time.Parse("2006-01-02", decision.ForwardReturnEndDate)
		decisionAsOf, decisionTimeErr := time.Parse(time.RFC3339Nano, decision.DecisionAsOf)
		if dateErr != nil || decisionDate.Format("2006-01-02") != decision.DecisionDate ||
			startErr != nil || startDate.Format("2006-01-02") != decision.ForwardReturnStartDate ||
			endErr != nil || endDate.Format("2006-01-02") != decision.ForwardReturnEndDate ||
			!startDate.After(decisionDate) || endDate.Before(startDate) ||
			decisionTimeErr != nil || decisionAsOf.UTC().Format(time.RFC3339Nano) != decision.DecisionAsOf ||
			decisionAsOf.After(researchAsOf) || decisionAsOf.In(shanghai).Format("2006-01-02") != decision.DecisionDate ||
			researchAsOf.In(shanghai).Format("2006-01-02") < decision.ForwardReturnEndDate ||
			(previousDate != "" && decision.DecisionDate <= previousDate) ||
			decision.SampleCount < 0 || decision.Exclusions == nil ||
			decision.Groups == nil || len(decision.Groups) != value.GroupCount {
			return ErrInvalidFactorResearchSeriesPayload
		}
		previousDate = decision.DecisionDate

		switch decision.RankICStatus {
		case "completed":
			if decision.SampleCount < 3 || decision.RankIC == nil || math.IsNaN(*decision.RankIC) ||
				math.IsInf(*decision.RankIC, 0) || *decision.RankIC < -1 || *decision.RankIC > 1 {
				return ErrInvalidFactorResearchSeriesPayload
			}
			icObservations = append(icObservations, researchfactor.ICObservation{DecisionDate: decision.DecisionDate, RankIC: *decision.RankIC})
		case "undefined":
			if decision.SampleCount < 3 || decision.RankIC != nil {
				return ErrInvalidFactorResearchSeriesPayload
			}
		case "insufficient_sample":
			if decision.SampleCount < 1 || decision.SampleCount >= 3 || decision.RankIC != nil {
				return ErrInvalidFactorResearchSeriesPayload
			}
		case "insufficient_data":
			if decision.SampleCount != 0 || decision.RankIC != nil {
				return ErrInvalidFactorResearchSeriesPayload
			}
		default:
			return ErrInvalidFactorResearchSeriesPayload
		}

		groupSamples := 0
		for index, group := range decision.Groups {
			if group.Group != index+1 || group.SampleCount < 0 {
				return ErrInvalidFactorResearchSeriesPayload
			}
			groupSamples += group.SampleCount
			if group.SampleCount == 0 {
				if group.Return != nil {
					return ErrInvalidFactorResearchSeriesPayload
				}
			} else if group.Return == nil || !validGroupReturn(*group.Return) {
				return ErrInvalidFactorResearchSeriesPayload
			}
		}
		switch decision.GroupReturnStatus {
		case "completed":
			if decision.SampleCount < value.GroupCount || groupSamples != decision.SampleCount {
				return ErrInvalidFactorResearchSeriesPayload
			}
			spreadExpected := decision.Groups[0].SampleCount > 0 && decision.Groups[len(decision.Groups)-1].SampleCount > 0
			if spreadExpected != (decision.TopBottomSpread != nil) ||
				(decision.TopBottomSpread != nil && !validGroupSpread(*decision.TopBottomSpread)) {
				return ErrInvalidFactorResearchSeriesPayload
			}
			groupObservations = append(groupObservations, researchfactor.DatedGroupReturnObservation{
				DecisionDate: decision.DecisionDate, Groups: toResearchGroupReturns(decision.Groups),
				TopBottomSpread: cloneStringPointer(decision.TopBottomSpread),
			})
		case "insufficient_sample":
			if decision.SampleCount < 1 || decision.SampleCount >= value.GroupCount || groupSamples != 0 || decision.TopBottomSpread != nil {
				return ErrInvalidFactorResearchSeriesPayload
			}
			for _, group := range decision.Groups {
				if group.SampleCount != 0 || group.Return != nil {
					return ErrInvalidFactorResearchSeriesPayload
				}
			}
			groupObservations = append(groupObservations, researchfactor.DatedGroupReturnObservation{DecisionDate: decision.DecisionDate, Groups: toResearchGroupReturns(decision.Groups)})
		case "insufficient_data":
			if decision.SampleCount != 0 || groupSamples != 0 || decision.TopBottomSpread != nil {
				return ErrInvalidFactorResearchSeriesPayload
			}
			for _, group := range decision.Groups {
				if group.SampleCount != 0 || group.Return != nil {
					return ErrInvalidFactorResearchSeriesPayload
				}
			}
			groupObservations = append(groupObservations, researchfactor.DatedGroupReturnObservation{DecisionDate: decision.DecisionDate, Groups: toResearchGroupReturns(decision.Groups)})
		default:
			return ErrInvalidFactorResearchSeriesPayload
		}
		if err := validateSeriesExclusions(decision.Exclusions); err != nil {
			return err
		}
	}

	// IC 只有至少两个有效决策日才生成序列统计；不足两个时必须显式为 null。
	if len(icObservations) < 2 {
		if value.ICSeries != nil {
			return ErrInvalidFactorResearchSeriesPayload
		}
	} else {
		expected, err := researchfactor.AnalyzeICSeries(icObservations)
		if err != nil || value.ICSeries == nil || value.ICSeries.SampleCount != expected.SampleCount ||
			!sameSeriesFloat(value.ICSeries.Mean, expected.Mean) ||
			!sameSeriesFloat(value.ICSeries.SampleStdDev, expected.SampleStdDev) ||
			!sameSeriesFloat(value.ICSeries.PositiveRatio, expected.PositiveRatio) ||
			value.ICSeries.FirstDecisionDate != expected.FirstDecisionDate ||
			value.ICSeries.LastDecisionDate != expected.LastDecisionDate ||
			!sameOptionalSeriesFloat(value.ICSeries.ICIR, expected.ICIR) {
			return ErrInvalidFactorResearchSeriesPayload
		}
	}

	// 分组收益统计必须能从逐日记录重新计算，禁止写入与逐日证据不一致的汇总值。
	expectedGroups, err := researchfactor.AnalyzeGroupReturnSeries(groupObservations)
	if err != nil || !sameGroupReturnSeries(value.GroupReturnSeries, expectedGroups) {
		return ErrInvalidFactorResearchSeriesPayload
	}
	return nil
}

func toResearchGroupReturns(groups []FactorResearchGroupReturn) []researchfactor.GroupReturn {
	result := make([]researchfactor.GroupReturn, len(groups))
	for index, group := range groups {
		result[index] = researchfactor.GroupReturn{Group: group.Group, SampleCount: group.SampleCount, Return: cloneStringPointer(group.Return)}
	}
	return result
}
func validateSeriesExclusions(values []FactorResearchExclusion) error {
	seen := make(map[string]struct{}, len(values))
	previous := ""
	for _, value := range values {
		if !validResultText(value.Symbol) || !validResultText(value.ReasonCode) || (previous != "" && value.Symbol <= previous) {
			return ErrInvalidFactorResearchSeriesPayload
		}
		if _, exists := seen[value.Symbol]; exists {
			return ErrInvalidFactorResearchSeriesPayload
		}
		seen[value.Symbol] = struct{}{}
		previous = value.Symbol
	}
	return nil
}
func sameSeriesFloat(left, right float64) bool {
	return !math.IsNaN(left) && !math.IsInf(left, 0) && math.Abs(left-right) <= 1e-12
}
func sameOptionalSeriesFloat(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return sameSeriesFloat(*left, *right)
}
func sameOptionalSeriesString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
func sameGroupReturnSeries(left FactorResearchSeriesGroupReturnSummary, right researchfactor.GroupReturnSeriesResult) bool {
	if len(left.Groups) != len(right.Groups) || left.TopBottomSpreadDecisionCount != right.TopBottomSpreadDecisionCount ||
		!sameOptionalSeriesString(left.MeanTopBottomSpread, right.MeanTopBottomSpread) {
		return false
	}
	for index, group := range left.Groups {
		expected := right.Groups[index]
		if group.Group != expected.Group || group.DecisionCount != expected.DecisionCount ||
			!sameOptionalSeriesString(group.MeanReturn, expected.MeanReturn) {
			return false
		}
	}
	return true
}
func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}
func cloneFloatPointer(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}
func cloneFactorResearchSeriesPayload(value FactorResearchSeriesPayload) FactorResearchSeriesPayload {
	copyValue := value
	if value.Decisions != nil {
		copyValue.Decisions = append([]FactorResearchSeriesDecision{}, value.Decisions...)
		for index := range copyValue.Decisions {
			decision := &copyValue.Decisions[index]
			decision.RankIC = cloneFloatPointer(decision.RankIC)
			decision.Groups = append([]FactorResearchGroupReturn{}, decision.Groups...)
			for groupIndex := range decision.Groups {
				decision.Groups[groupIndex].Return = cloneStringPointer(value.Decisions[index].Groups[groupIndex].Return)
			}
			decision.TopBottomSpread = cloneStringPointer(decision.TopBottomSpread)
			decision.Exclusions = append([]FactorResearchExclusion{}, decision.Exclusions...)
		}
	}
	if value.ICSeries != nil {
		summary := *value.ICSeries
		summary.ICIR = cloneFloatPointer(value.ICSeries.ICIR)
		copyValue.ICSeries = &summary
	}
	copyValue.GroupReturnSeries.Groups = append([]FactorResearchSeriesGroupSummary{}, value.GroupReturnSeries.Groups...)
	for index := range copyValue.GroupReturnSeries.Groups {
		copyValue.GroupReturnSeries.Groups[index].MeanReturn = cloneStringPointer(value.GroupReturnSeries.Groups[index].MeanReturn)
	}
	copyValue.GroupReturnSeries.MeanTopBottomSpread = cloneStringPointer(value.GroupReturnSeries.MeanTopBottomSpread)
	return copyValue
}

// validateFactorResearchSeriesManifestMetadata 确保批次结果只绑定唯一父级快照，不接受子快照列表。
func validateFactorResearchSeriesManifestMetadata(value FactorResearchSeriesPayload, period, systemAsOf string, snapshotRefs []string) error {
	if period != fmt.Sprintf("%dd", value.ForwardReturnTradingDays) || value.ResearchSystemAsOf != systemAsOf ||
		len(snapshotRefs) != 1 || snapshotRefs[0] != value.BatchSnapshotRef {
		return ErrInvalidFactorResearchSeriesPayload
	}
	return nil
}
