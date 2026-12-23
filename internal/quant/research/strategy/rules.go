package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// RuleCombination 决定多条规则如何汇总；缺失输入不会被当作 false 参与组合。
type RuleCombination string

const (
	// CombineAll 表示所有规则都必须满足。
	CombineAll RuleCombination = "all"
	// CombineAny 表示至少一条规则满足。
	CombineAny RuleCombination = "any"
)

// ComparisonOperator 是当前首版支持的数值比较运算符。
type ComparisonOperator string

const (
	OperatorGT  ComparisonOperator = "gt"
	OperatorGTE ComparisonOperator = "gte"
	OperatorLT  ComparisonOperator = "lt"
	OperatorLTE ComparisonOperator = "lte"
	OperatorEQ  ComparisonOperator = "eq"
	OperatorNEQ ComparisonOperator = "neq"
)

// RuleSet 是策略规则的唯一结构。首版只做单个 Decimal Metric 与常量阈值比较，
// 不支持脚本、表达式嵌套、指标间运算或隐式的买卖方向推导。
type RuleSet struct {
	Combination RuleCombination `json:"combination"`
	Rules       []Rule          `json:"rules"`
}

// Rule 描述一条可重复执行的比较规则。
// Metric 的三个版本字段必须明确填写，避免 Registry 活动版本变化后历史策略含义漂移。
type Rule struct {
	ID               string             `json:"rule_id"`
	MetricCode       string             `json:"metric_code"`
	SchemaVersion    string             `json:"schema_version"`
	AlgorithmVersion string             `json:"algorithm_version"`
	Operator         ComparisonOperator `json:"operator"`
	Threshold        string             `json:"threshold"`
}

var ruleDecimalPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)

// ParseRuleSet 严格解析策略规则，并拒绝未知字段和尾随 JSON。
// 规则结构在保存时和执行前都会校验，防止数据库中的损坏内容绕过写入校验。
func ParseRuleSet(raw json.RawMessage) (RuleSet, error) {
	var result RuleSet
	if len(raw) == 0 || !utf8.Valid(raw) {
		return result, ErrInvalidDefinition
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return RuleSet{}, fmt.Errorf("%w: rules: %v", ErrInvalidDefinition, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return RuleSet{}, fmt.Errorf("%w: rules contain trailing JSON", ErrInvalidDefinition)
	}
	if err := result.Validate(); err != nil {
		return RuleSet{}, err
	}
	return result, nil
}

// Validate 检查规则结构、标识唯一性和阈值格式。
// 阈值先验证为普通十进制字符串；它是否符合对应 Metric 的精度上限由 Evaluator 再按 Registry 检查。
func (set RuleSet) Validate() error {
	if set.Combination != CombineAll && set.Combination != CombineAny {
		return fmt.Errorf("%w: unsupported rule combination", ErrInvalidDefinition)
	}
	if len(set.Rules) == 0 {
		return fmt.Errorf("%w: at least one rule is required", ErrInvalidDefinition)
	}
	seen := make(map[string]struct{}, len(set.Rules))
	for index, rule := range set.Rules {
		if !validRuleText(rule.ID, 64) || !validRuleText(rule.MetricCode, 64) ||
			!validRuleText(rule.SchemaVersion, 64) || !validRuleText(rule.AlgorithmVersion, 128) {
			return fmt.Errorf("%w: rules[%d] identity is invalid", ErrInvalidDefinition, index)
		}
		if _, exists := seen[rule.ID]; exists {
			return fmt.Errorf("%w: duplicate rule_id %q", ErrInvalidDefinition, rule.ID)
		}
		seen[rule.ID] = struct{}{}
		switch rule.Operator {
		case OperatorGT, OperatorGTE, OperatorLT, OperatorLTE, OperatorEQ, OperatorNEQ:
		default:
			return fmt.Errorf("%w: rules[%d] operator is unsupported", ErrInvalidDefinition, index)
		}
		if !validDecimalThreshold(rule.Threshold) {
			return fmt.Errorf("%w: rules[%d] threshold is not a canonical decimal string", ErrInvalidDefinition, index)
		}
	}
	return nil
}

// MetricCodes 返回策略实际引用的指标编码集合，去重并排序。
// Run 准备阶段可直接使用该集合安排指标生产，避免 WebUI 自行猜测策略需要哪些因子。
func (set RuleSet) MetricCodes() []string {
	seen := make(map[string]struct{}, len(set.Rules))
	codes := make([]string, 0, len(set.Rules))
	for _, rule := range set.Rules {
		if _, exists := seen[rule.MetricCode]; exists {
			continue
		}
		seen[rule.MetricCode] = struct{}{}
		codes = append(codes, rule.MetricCode)
	}
	sort.Strings(codes)
	return codes
}

func validRuleText(value string, max int) bool {
	return value != "" && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		len(value) <= max && !strings.ContainsAny(value, "\r\n\t ")
}

func validDecimalThreshold(value string) bool {
	if len(value) == 0 || len(value) > 160 || !ruleDecimalPattern.MatchString(value) {
		return false
	}
	// 只接受十进制普通写法，不接受科学计数法，便于用户直接核对策略阈值。
	_, ok := new(big.Rat).SetString(value)
	return ok
}

// CompareDecimal 使用有理数进行比较，不经过 float64，确保阈值附近不会因二进制浮点舍入而翻转结果。
func CompareDecimal(left, right string, operator ComparisonOperator) (bool, error) {
	if !validDecimalThreshold(left) || !validDecimalThreshold(right) {
		return false, errors.New("invalid decimal value")
	}
	leftValue, ok := new(big.Rat).SetString(left)
	if !ok {
		return false, errors.New("invalid left decimal value")
	}
	rightValue, ok := new(big.Rat).SetString(right)
	if !ok {
		return false, errors.New("invalid right decimal value")
	}
	comparison := leftValue.Cmp(rightValue)
	switch operator {
	case OperatorGT:
		return comparison > 0, nil
	case OperatorGTE:
		return comparison >= 0, nil
	case OperatorLT:
		return comparison < 0, nil
	case OperatorLTE:
		return comparison <= 0, nil
	case OperatorEQ:
		return comparison == 0, nil
	case OperatorNEQ:
		return comparison != 0, nil
	default:
		return false, fmt.Errorf("unsupported comparison operator %q", operator)
	}
}
