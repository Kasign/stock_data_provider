package stage

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

const (
	StrategyEvaluationStageCode            = "quant.strategy.evaluate"
	StrategyEvaluationOutputType           = "quant.strategy_evaluation"
	StrategyEvaluationSchemaVersion        = "2.0.0"
	StrategyEvaluationQualitySchemaVersion = "2.0.0"
)

var (
	ErrInvalidStrategyEvaluationOutput = errors.New("invalid Quant strategy evaluation Stage output")
	strategyEvaluationResultIDPattern  = regexp.MustCompile(`^quant_result:sha256:[0-9a-f]{64}$`)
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
	EntryStatus     string                         `json:"entry_status"`
	ExitStatus      string                         `json:"exit_status"`
	RuleResults     []StrategyEvaluationRuleOutput `json:"rule_results"`
}

type StrategyEvaluationRuleOutput struct {
	Group      string `json:"group"`
	RuleID     string `json:"rule_id"`
	ResultID   string `json:"result_id,omitempty"`
	ResultType string `json:"result_type,omitempty"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	Actual     string `json:"actual,omitempty"`
}

type StrategyEvaluationQualitySummary struct {
	Status      string `json:"status"`
	EntryStatus string `json:"entry_status"`
	ExitStatus  string `json:"exit_status"`
	Rules       int    `json:"rules"`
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
	if !validStrategyEvaluationStatus(output.Status) ||
		!validStrategyEvaluationStatus(output.EntryStatus) || !validStrategyEvaluationStatus(output.ExitStatus) ||
		output.Status != aggregateStrategyEvaluationOutputStatus(output.EntryStatus, output.ExitStatus) {
		return ErrInvalidStrategyEvaluationOutput
	}
	seen := make(map[string]struct{}, len(output.RuleResults))
	groupCounts := map[string]map[string]int{
		"entry": {"matched": 0, "not_matched": 0, "not_evaluable": 0},
		"exit":  {"matched": 0, "not_matched": 0, "not_evaluable": 0},
	}
	for _, rule := range output.RuleResults {
		if (rule.Group != "entry" && rule.Group != "exit") || !validStrategyEvaluationRuleID(rule.RuleID) {
			return ErrInvalidStrategyEvaluationOutput
		}
		if _, exists := seen[rule.RuleID]; exists {
			return ErrInvalidStrategyEvaluationOutput
		}
		seen[rule.RuleID] = struct{}{}
		switch rule.Status {
		case "matched", "not_matched":
			groupCounts[rule.Group][rule.Status]++
			// degraded 指标的数值仍可参与比较；该原因只提示质量，不改变规则判断状态。
			if !strategyEvaluationResultIDPattern.MatchString(rule.ResultID) ||
				!validStrategyEvaluationResultType(rule.ResultType) ||
				!strategyEvaluationDecimalPattern.MatchString(rule.Actual) ||
				(rule.Reason != "" && rule.Reason != "metric_quality_degraded") {
				return ErrInvalidStrategyEvaluationOutput
			}
		case "not_evaluable":
			groupCounts[rule.Group][rule.Status]++
			if rule.Reason == "" || rule.Actual != "" {
				return ErrInvalidStrategyEvaluationOutput
			}
			// 缺失指标没有来源 Result；版本或质量不匹配时仍保留已读取的来源 Result。
			if rule.ResultID == "" && rule.ResultType != "" {
				return ErrInvalidStrategyEvaluationOutput
			}
			if rule.ResultID != "" && (!strategyEvaluationResultIDPattern.MatchString(rule.ResultID) ||
				!validStrategyEvaluationResultType(rule.ResultType)) {
				return ErrInvalidStrategyEvaluationOutput
			}
		default:
			return ErrInvalidStrategyEvaluationOutput
		}
	}
	// 两个规则组都必须有实际结果，组状态由该组规则结果支持。
	for group, status := range map[string]string{"entry": output.EntryStatus, "exit": output.ExitStatus} {
		counts := groupCounts[group]
		switch status {
		case "matched":
			if counts["matched"] == 0 {
				return ErrInvalidStrategyEvaluationOutput
			}
		case "not_matched":
			if counts["not_matched"] == 0 {
				return ErrInvalidStrategyEvaluationOutput
			}
		case "not_evaluable":
			if counts["not_evaluable"] == 0 {
				return ErrInvalidStrategyEvaluationOutput
			}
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
	if !validStrategyEvaluationStatus(summary.Status) ||
		!validStrategyEvaluationStatus(summary.EntryStatus) ||
		!validStrategyEvaluationStatus(summary.ExitStatus) ||
		summary.Status != aggregateStrategyEvaluationOutputStatus(summary.EntryStatus, summary.ExitStatus) ||
		summary.Rules <= 0 {
		return ErrInvalidStrategyEvaluationOutput
	}
	return nil
}

// validStrategyEvaluationRuleID 与策略定义的 validRuleText 保持相同边界，
// 避免 Stage 输出校验比策略保存规则更严格，导致合法的用户规则无法持久化。
func validStrategyEvaluationRuleID(value string) bool {
	return value != "" && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		len(value) <= 64 && !strings.ContainsAny(value, "\r\n\t ")
}

// 策略指标只允许来自当前已接入的 Indicator 或 Factor Result Payload。
func validStrategyEvaluationResultType(value string) bool {
	return value == "indicator" || value == "factor"
}

func validStrategyEvaluationStatus(value string) bool {
	return value == "matched" || value == "not_matched" || value == "not_evaluable"
}

// 总体状态仅用于描述两个规则组的综合质量，不作为入场或退出动作。
func aggregateStrategyEvaluationOutputStatus(entry, exit string) string {
	// 与 Application Evaluator 保持相同优先级，避免未知数据被另一组的未命中掩盖。
	if entry == "not_evaluable" || exit == "not_evaluable" {
		return "not_evaluable"
	}
	if entry == "not_matched" || exit == "not_matched" {
		return "not_matched"
	}
	return "matched"
}
