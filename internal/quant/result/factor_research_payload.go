package result

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/manifest"
)

const (
	factorResearchResultType           = "factor_research"
	factorResearchPayloadSchemaVersion = "3.0.0"
)

var ErrInvalidFactorResearchPayload = errors.New("invalid factor research payload")

// FactorResearchExclusion 记录未进入横截面统计的证券及原因。
type FactorResearchExclusion struct {
	Symbol     string `json:"symbol"`
	ReasonCode string `json:"reason_code"`
}

// FactorResearchGroupReturn 保存单个因子分组的等权未来收益。
type FactorResearchGroupReturn struct {
	Group       int     `json:"group"`
	SampleCount int     `json:"sample_count"`
	Return      *string `json:"return"`
}

// FactorResearchPayload 保存单因子、单决策日、单未来收益窗口的 Rank IC 与分组收益摘要。
// 原始行情不复制进结果；通过 SnapshotRef 追溯 Data 的不可变输入快照。
type FactorResearchPayload struct {
	FactorCode               string                      `json:"factor_code"`
	SnapshotRef              string                      `json:"snapshot_ref"`
	ForwardReturnTradingDays int                         `json:"forward_return_trading_days"`
	DecisionDate             string                      `json:"decision_date"`
	DecisionAsOf             string                      `json:"decision_as_of"`
	ResearchSystemAsOf       string                      `json:"research_system_as_of"`
	ForwardReturnStartDate   string                      `json:"forward_return_start_date"`
	ForwardReturnEndDate     string                      `json:"forward_return_end_date"`
	SampleCount              int                         `json:"sample_count"`
	RankICStatus             string                      `json:"rank_ic_status"`
	RankIC                   *float64                    `json:"rank_ic"`
	GroupCount               int                         `json:"group_count"`
	GroupReturnStatus        string                      `json:"group_return_status"`
	Groups                   []FactorResearchGroupReturn `json:"groups"`
	TopBottomSpread          *string                     `json:"top_bottom_spread"`
	Exclusions               []FactorResearchExclusion   `json:"exclusions"`
}

// NewFactorResearchPayload 构造独立于单证券 FactorPayload 的横截面研究结果。
func NewFactorResearchPayload(value FactorResearchPayload) (FactorResearchPayload, error) {
	value = cloneFactorResearchPayload(value)
	if err := validateFactorResearchPayload(value); err != nil {
		return FactorResearchPayload{}, err
	}
	return value, nil
}

// Summary 返回与内部状态隔离的深拷贝。
func (p FactorResearchPayload) Summary() FactorResearchPayload {
	return cloneFactorResearchPayload(p)
}

func (FactorResearchPayload) resultType() string {
	return factorResearchResultType
}

func (FactorResearchPayload) payloadSchemaVersion() string {
	return factorResearchPayloadSchemaVersion
}

func (p FactorResearchPayload) validate() error {
	return validateFactorResearchPayload(p)
}

func (p FactorResearchPayload) marshalPayload() ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	type payloadJSON FactorResearchPayload
	return json.Marshal(payloadJSON(p))
}

func (p FactorResearchPayload) MarshalJSON() ([]byte, error) {
	return p.marshalPayload()
}

// DecodeFactorResearchPayload 严格解码已注册的因子研究结果。
func DecodeFactorResearchPayload(raw json.RawMessage) (FactorResearchPayload, error) {
	if _, err := manifest.FingerprintPayload(raw); err != nil {
		return FactorResearchPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchPayload, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return FactorResearchPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchPayload, err)
	}
	for _, field := range []string{
		"factor_code", "snapshot_ref", "forward_return_trading_days", "decision_date",
		"decision_as_of", "research_system_as_of", "forward_return_start_date",
		"forward_return_end_date", "sample_count", "rank_ic_status", "rank_ic", "group_count", "group_return_status", "groups", "top_bottom_spread", "exclusions",
	} {
		if _, exists := fields[field]; !exists {
			return FactorResearchPayload{}, fmt.Errorf("%w: missing field %q", ErrInvalidFactorResearchPayload, field)
		}
	}
	var value FactorResearchPayload
	if err := decodeStrictPayload(raw, &value); err != nil {
		return FactorResearchPayload{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchPayload, err)
	}
	return NewFactorResearchPayload(value)
}

func validateFactorResearchPayload(value FactorResearchPayload) error {
	validFactor := value.FactorCode == "ma20_distance" ||
		value.FactorCode == "momentum_5d" ||
		value.FactorCode == "momentum_20d"
	decisionDate, dateErr := time.Parse("2006-01-02", value.DecisionDate)
	startDate, startErr := time.Parse("2006-01-02", value.ForwardReturnStartDate)
	endDate, endErr := time.Parse("2006-01-02", value.ForwardReturnEndDate)
	decisionAsOf, decisionTimeErr := time.Parse(time.RFC3339Nano, value.DecisionAsOf)
	researchAsOf, researchTimeErr := time.Parse(time.RFC3339Nano, value.ResearchSystemAsOf)
	if !validFactor || !validResultText(value.SnapshotRef) || value.ForwardReturnTradingDays <= 0 ||
		dateErr != nil || decisionDate.Format("2006-01-02") != value.DecisionDate ||
		startErr != nil || startDate.Format("2006-01-02") != value.ForwardReturnStartDate ||
		endErr != nil || endDate.Format("2006-01-02") != value.ForwardReturnEndDate ||
		!startDate.After(decisionDate) || endDate.Before(startDate) ||
		decisionTimeErr != nil || researchTimeErr != nil ||
		decisionAsOf.UTC().Format(time.RFC3339Nano) != value.DecisionAsOf ||
		researchAsOf.UTC().Format(time.RFC3339Nano) != value.ResearchSystemAsOf ||
		decisionAsOf.After(researchAsOf) ||
		decisionAsOf.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02") != value.DecisionDate ||
		researchAsOf.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02") < value.ForwardReturnEndDate ||
		value.SampleCount < 0 || value.Exclusions == nil || value.GroupCount < 2 || value.GroupCount > 20 || value.Groups == nil || len(value.Groups) != value.GroupCount {
		return ErrInvalidFactorResearchPayload
	}
	switch value.RankICStatus {
	case "completed":
		if value.SampleCount < 3 || value.RankIC == nil || math.IsNaN(*value.RankIC) ||
			math.IsInf(*value.RankIC, 0) || *value.RankIC < -1 || *value.RankIC > 1 {
			return ErrInvalidFactorResearchPayload
		}
	case "undefined":
		// 样本数满足计算门槛，但因子值或收益为常量；保留样本，不伪造 Rank IC。
		if value.SampleCount < 3 || value.RankIC != nil {
			return ErrInvalidFactorResearchPayload
		}
	case "insufficient_sample":
		if value.SampleCount >= 3 || value.RankIC != nil {
			return ErrInvalidFactorResearchPayload
		}
	default:
		return ErrInvalidFactorResearchPayload
	}

	groupSamples := 0
	for index, group := range value.Groups {
		if group.Group != index+1 || group.SampleCount < 0 {
			return ErrInvalidFactorResearchPayload
		}
		groupSamples += group.SampleCount
		if group.SampleCount == 0 {
			if group.Return != nil {
				return ErrInvalidFactorResearchPayload
			}
		} else if group.Return == nil || !validGroupReturn(*group.Return) {
			return ErrInvalidFactorResearchPayload
		}
	}
	switch value.GroupReturnStatus {
	case "completed":
		if value.SampleCount < value.GroupCount || groupSamples != value.SampleCount {
			return ErrInvalidFactorResearchPayload
		}
		spreadExpected := value.Groups[0].SampleCount > 0 && value.Groups[len(value.Groups)-1].SampleCount > 0
		if spreadExpected != (value.TopBottomSpread != nil) {
			return ErrInvalidFactorResearchPayload
		}
		if value.TopBottomSpread != nil {
			if !validGroupSpread(*value.TopBottomSpread) {
				return ErrInvalidFactorResearchPayload
			}
			// 头尾收益差是可复算的统计值，必须与两端分组收益完全一致。
			low, _ := new(big.Rat).SetString(*value.Groups[0].Return)
			high, _ := new(big.Rat).SetString(*value.Groups[len(value.Groups)-1].Return)
			expectedSpread := new(big.Rat).Sub(high, low).FloatString(12)
			if expectedSpread != *value.TopBottomSpread {
				return ErrInvalidFactorResearchPayload
			}
		}
	case "insufficient_sample":
		if value.SampleCount >= value.GroupCount || groupSamples != 0 || value.TopBottomSpread != nil {
			return ErrInvalidFactorResearchPayload
		}
		for _, group := range value.Groups {
			if group.SampleCount != 0 || group.Return != nil {
				return ErrInvalidFactorResearchPayload
			}
		}
	default:
		return ErrInvalidFactorResearchPayload
	}

	seen := make(map[string]struct{}, len(value.Exclusions))
	previousExclusionSymbol := ""
	for _, exclusion := range value.Exclusions {
		if !validResultText(exclusion.Symbol) || !validResultText(exclusion.ReasonCode) {
			return ErrInvalidFactorResearchPayload
		}
		if _, exists := seen[exclusion.Symbol]; exists {
			return ErrInvalidFactorResearchPayload
		}
		if previousExclusionSymbol != "" && exclusion.Symbol <= previousExclusionSymbol {
			return ErrInvalidFactorResearchPayload
		}
		previousExclusionSymbol = exclusion.Symbol
		seen[exclusion.Symbol] = struct{}{}
	}
	return nil
}

var groupReturnPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)\.[0-9]{12}$`)

func validGroupReturn(value string) bool {
	if !groupReturnPattern.MatchString(value) {
		return false
	}
	rational, ok := new(big.Rat).SetString(value)
	return ok && rational.Cmp(big.NewRat(-1, 1)) > 0
}

func validGroupSpread(value string) bool {
	if !groupReturnPattern.MatchString(value) {
		return false
	}
	_, ok := new(big.Rat).SetString(value)
	return ok
}

func validResultText(value string) bool {
	return utf8.ValidString(value) && value != "" && strings.TrimSpace(value) == value
}

func cloneFactorResearchPayload(value FactorResearchPayload) FactorResearchPayload {
	copyValue := value
	if value.RankIC != nil {
		rankIC := *value.RankIC
		copyValue.RankIC = &rankIC
	}
	if value.Groups != nil {
		copyValue.Groups = append([]FactorResearchGroupReturn{}, value.Groups...)
		for index := range copyValue.Groups {
			if value.Groups[index].Return != nil {
				v := *value.Groups[index].Return
				copyValue.Groups[index].Return = &v
			}
		}
	}
	if value.TopBottomSpread != nil {
		v := *value.TopBottomSpread
		copyValue.TopBottomSpread = &v
	}
	if value.Exclusions != nil {
		copyValue.Exclusions = append([]FactorResearchExclusion{}, value.Exclusions...)
	}
	return copyValue
}

// validateFactorResearchManifestMetadata 防止结果摘要与 Manifest 的窗口、时间、快照或状态脱节。
func validateFactorResearchManifestMetadata(
	value FactorResearchPayload,
	period string,
	systemAsOf string,
	snapshotRefs []string,
	resultStatus string,
) error {
	if period != fmt.Sprintf("%dd", value.ForwardReturnTradingDays) ||
		value.ResearchSystemAsOf != systemAsOf {
		return ErrInvalidFactorResearchPayload
	}
	found := false
	for _, ref := range snapshotRefs {
		if ref == value.SnapshotRef {
			found = true
			break
		}
	}
	if !found {
		return ErrInvalidFactorResearchPayload
	}
	wantResultStatus := "insufficient_data"
	if value.RankICStatus == "completed" && value.GroupReturnStatus == "completed" {
		wantResultStatus = "completed"
	} else if value.RankICStatus == "insufficient_sample" && value.GroupReturnStatus == "insufficient_sample" {
		wantResultStatus = "insufficient_sample"
	}
	if resultStatus != wantResultStatus {
		return ErrInvalidFactorResearchPayload
	}
	return nil
}
