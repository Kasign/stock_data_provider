package stage

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

const (
	StrategyEvaluationStageCode            = "quant.strategy.evaluate"
	StrategyEvaluationOutputType           = "quant.strategy_evaluation"
	StrategyEvaluationSchemaVersion        = "1.0.0"
	StrategyEvaluationQualitySchemaVersion = "1.0.0"
)

var (
	ErrInvalidStrategyEvaluationOutput = errors.New("invalid Quant strategy evaluation Stage output")
	strategyEvaluationResultIDPattern  = regexp.MustCompile(`^quant_result:sha256:[0-9a-f]{64}$`)
	strategyEvaluationRuleIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	strategyEvaluationDecimalPattern   = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
)

// StrategyEvaluationOutput 是策略评估 Stage 的持久化结果结构。
// 规则结果必须保留真实来源 Result ID；缺失指标则明确记录 not_evaluable 和原因。
type StrategyEvaluationOutput struct {
	RunRef          string                         `json:"run_ref"`
	StrategyRef     string                         `json:"strategy_ref"`
	StrategyVersion uint64                         `json:"strategy_version"`
	SecurityID      string                         `json:"security_id"`
	TradeDate       string                         `json:"trade_date"`
	SystemAsOf      string                         `json:"system_as_of"`
	Status          string                         `json:"status"`
	RuleResults     []StrategyEvaluationRuleOutput `json:"rule_results"`
}

type StrategyEvaluationRuleOutput struct {
	RuleID     string `json:"rule_id"`
	ResultID   string `json:"result_id,omitempty"`
	ResultType string `json:"result_type,omitempty"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	Actual     string `json:"actual,omitempty"`
}

type StrategyEvaluationQualitySummary struct {
	Status string `json:"status"`
	Rules  int    `json:"rules"`
}

// ValidateStrategyEvaluationOutputJSON 校验策略结果的关键字段和规则结果关系。
// 只检查 JSON 可解析是不够的：历史输出会长期保存，结构错误必须在写入前拒绝。
func ValidateStrategyEvaluationOutputJSON(payload []byte) error {
	var output StrategyEvaluationOutput
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil || ensureJSONEOF(decoder) != nil {
		return ErrInvalidStrategyEvaluationOutput
	}
	if !factorStageOpaqueRef(output.RunRef) ||
		strategy.ValidateReference(output.StrategyRef) != nil ||
		output.StrategyVersion == 0 ||
		!factorStageOpaqueRef(output.SecurityID) ||
		!validISODate(output.TradeDate) ||
		!validCanonicalUTC(output.SystemAsOf) ||
		len(output.RuleResults) == 0 {
		return ErrInvalidStrategyEvaluationOutput
	}
	switch output.Status {
	case "matched", "not_matched", "not_evaluable":
	default:
		return ErrInvalidStrategyEvaluationOutput
	}
	seen := make(map[string]struct{}, len(output.RuleResults))
	for _, rule := range output.RuleResults {
		if !strategyEvaluationRuleIDPattern.MatchString(rule.RuleID) {
			return ErrInvalidStrategyEvaluationOutput
		}
		if _, exists := seen[rule.RuleID]; exists {
			return ErrInvalidStrategyEvaluationOutput
		}
		seen[rule.RuleID] = struct{}{}
		switch rule.Status {
		case "matched", "not_matched":
			if !strategyEvaluationResultIDPattern.MatchString(rule.ResultID) ||
				!factorStageOpaqueRef(rule.ResultType) ||
				!strategyEvaluationDecimalPattern.MatchString(rule.Actual) ||
				rule.Reason != "" {
				return ErrInvalidStrategyEvaluationOutput
			}
		case "not_evaluable":
			if rule.Reason == "" || rule.Actual != "" {
				return ErrInvalidStrategyEvaluationOutput
			}
			// 缺失指标没有来源 Result；版本或质量不匹配时仍保留已读取的来源 Result。
			if rule.ResultID == "" && rule.ResultType != "" {
				return ErrInvalidStrategyEvaluationOutput
			}
			if rule.ResultID != "" && (!strategyEvaluationResultIDPattern.MatchString(rule.ResultID) ||
				!factorStageOpaqueRef(rule.ResultType)) {
				return ErrInvalidStrategyEvaluationOutput
			}
		default:
			return ErrInvalidStrategyEvaluationOutput
		}
	}
	return nil
}

// ValidateStrategyEvaluationQualitySummaryJSON 校验摘要的状态和规则数量。
func ValidateStrategyEvaluationQualitySummaryJSON(payload []byte) error {
	var summary StrategyEvaluationQualitySummary
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&summary); err != nil || ensureJSONEOF(decoder) != nil {
		return ErrInvalidStrategyEvaluationOutput
	}
	switch summary.Status {
	case "matched", "not_matched", "not_evaluable":
	default:
		return ErrInvalidStrategyEvaluationOutput
	}
	if summary.Rules <= 0 {
		return ErrInvalidStrategyEvaluationOutput
	}
	return nil
}
