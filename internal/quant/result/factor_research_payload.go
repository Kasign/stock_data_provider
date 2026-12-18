package result

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/manifest"
)

const (
	factorResearchResultType           = "factor_research"
	factorResearchPayloadSchemaVersion = "1.0.0"
)

var ErrInvalidFactorResearchPayload = errors.New("invalid factor research payload")

// FactorResearchExclusion 记录未进入横截面统计的证券及原因。
type FactorResearchExclusion struct {
	Symbol     string `json:"symbol"`
	ReasonCode string `json:"reason_code"`
}

// FactorResearchPayload 保存单因子、单决策日、单未来收益窗口的 Rank IC 研究摘要。
// 原始行情不复制进结果；通过 SnapshotRef 追溯 Data 的不可变输入快照。
type FactorResearchPayload struct {
	FactorCode               string                    `json:"factor_code"`
	SnapshotRef              string                    `json:"snapshot_ref"`
	ForwardReturnTradingDays int                       `json:"forward_return_trading_days"`
	DecisionDate             string                    `json:"decision_date"`
	DecisionAsOf             string                    `json:"decision_as_of"`
	ResearchSystemAsOf       string                    `json:"research_system_as_of"`
	ForwardReturnStartDate   string                    `json:"forward_return_start_date"`
	ForwardReturnEndDate     string                    `json:"forward_return_end_date"`
	SampleCount              int                       `json:"sample_count"`
	RankIC                   *float64                  `json:"rank_ic"`
	Exclusions               []FactorResearchExclusion `json:"exclusions"`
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
		"forward_return_end_date", "sample_count", "rank_ic", "exclusions",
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
		value.SampleCount < 0 || value.Exclusions == nil {
		return ErrInvalidFactorResearchPayload
	}
	if value.SampleCount >= 3 {
		if value.RankIC == nil || math.IsNaN(*value.RankIC) ||
			math.IsInf(*value.RankIC, 0) || *value.RankIC < -1 || *value.RankIC > 1 {
			return ErrInvalidFactorResearchPayload
		}
	} else if value.RankIC != nil {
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

func validResultText(value string) bool {
	return utf8.ValidString(value) && value != "" && strings.TrimSpace(value) == value
}

func cloneFactorResearchPayload(value FactorResearchPayload) FactorResearchPayload {
	copyValue := value
	if value.RankIC != nil {
		rankIC := *value.RankIC
		copyValue.RankIC = &rankIC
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
	if value.SampleCount >= 3 && resultStatus != "completed" {
		return ErrInvalidFactorResearchPayload
	}
	if value.SampleCount < 3 && resultStatus != "insufficient_sample" {
		return ErrInvalidFactorResearchPayload
	}
	return nil
}
