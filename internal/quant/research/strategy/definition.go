// Package strategy 定义 Quant 策略配置及其不可变版本。
package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrInvalidDefinition 表示策略规则或参数文档不符合当前基础结构。
// ErrInvalidReference 表示策略引用不符合数据库主键格式。
// ErrNotFound 表示指定策略或版本不存在。
// ErrVersionConflict 表示编辑所依据的版本已不是当前版本。
var (
	ErrInvalidDefinition       = errors.New("invalid Quant strategy definition")
	ErrCorruptStoredDefinition = errors.New("stored Quant strategy definition is corrupt")
	ErrInvalidReference        = errors.New("invalid Quant strategy reference")
	ErrNotFound                = errors.New("Quant strategy not found")
	ErrVersionConflict         = errors.New("Quant strategy version conflict")
)

const (
	// RuleSetVersionV2 是当前唯一可执行的策略规则结构版本；未知版本不能按旧规则解释。
	RuleSetVersionV2 = "rules.v2"
	// AlgorithmVersionV2 是当前策略规则解释器的唯一可执行版本。
	AlgorithmVersionV2 = "strategy-evaluator.v2"

	maxNameBytes        = 120
	maxDescriptionBytes = 2000
	maxRulesBytes       = 64 * 1024
	maxSchemaBytes      = 32 * 1024
	maxDefaultsBytes    = 16 * 1024
)

// Definition 是某个策略版本的完整定义。规则和参数结构以 JSON 保存，
// 规则结构版本与解释器版本必须是当前明确支持的版本，避免保存无法执行的策略。
type Definition struct {
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	RuleSetVersion    string          `json:"rule_set_version"`
	AlgorithmVersion  string          `json:"algorithm_version"`
	Rules             json.RawMessage `json:"rules"`
	ParameterSchema   json.RawMessage `json:"parameter_schema"`
	DefaultParameters json.RawMessage `json:"default_parameters"`
}

// Validate 在写入前检查版本、规则结构和参数对象，避免把无法执行的定义存入仓库。
// 指标是否已注册、指标版本和精度是否匹配真实 Result，仍由 Evaluator 在运行时检查。
func (definition Definition) Validate() error {
	if definition.Name == "" || !utf8.ValidString(definition.Name) ||
		strings.TrimSpace(definition.Name) != definition.Name || len(definition.Name) > maxNameBytes ||
		definition.RuleSetVersion != RuleSetVersionV2 || definition.AlgorithmVersion != AlgorithmVersionV2 ||
		!validJSONObject(definition.ParameterSchema, maxSchemaBytes) ||
		!validJSONObject(definition.DefaultParameters, maxDefaultsBytes) ||
		!validRulesObject(definition.Rules) {
		return ErrInvalidDefinition
	}
	if !utf8.ValidString(definition.Description) || len(definition.Description) > maxDescriptionBytes {
		return ErrInvalidDefinition
	}
	return nil
}

func validVersion(value string, max int) bool {
	return value != "" && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		len(value) <= max && !strings.ContainsAny(value, "\r\n\t ")
}

// validJSONObject 确认 JSON 根节点是对象且只包含一个完整 JSON 值。
func validJSONObject(raw json.RawMessage, max int) bool {
	if len(raw) == 0 || len(raw) > max || !json.Valid(raw) {
		return false
	}
	var value map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&value); err != nil || value == nil {
		return false
	}
	return decoder.Decode(new(any)) == io.EOF
}

// validRulesObject 使用唯一 RuleSet 解析器检查 all/any、规则编号、比较符和十进制阈值。
// 指标是否有正式 Registry/Result 支持不在定义保存时猜测，由 Evaluator 按真实输入判断。
func validRulesObject(raw json.RawMessage) bool {
	if len(raw) > maxRulesBytes {
		return false
	}
	// 策略定义写入和读取时使用同一套规则结构校验，避免“能保存但执行不了”的配置进入数据库。
	_, err := ParseRuleSet(raw)
	return err == nil
}

// Strategy 是当前策略定义的查询摘要；Definition 对应 CurrentVersion 的不可变内容。
type Strategy struct {
	Ref            string
	CurrentVersion uint64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Definition
}

// Version 是一个不可变策略版本。创建后只能读取，不能更新或删除。
type Version struct {
	StrategyRef string
	Number      uint64
	CreatedAt   time.Time
	Definition
}

// Cursor 使用创建时间和策略引用组成稳定排序键，避免翻页时仅按时间造成重复或遗漏。
type Cursor struct {
	CreatedAt   time.Time
	StrategyRef string
}

// ValidateReference 校验由服务端生成并在各处传递的稳定策略引用。
func ValidateReference(ref string) error {
	if ref == "" || len(ref) > 128 || !utf8.ValidString(ref) ||
		strings.TrimSpace(ref) != ref || strings.ContainsAny(ref, "\r\n\t ") {
		return fmt.Errorf("%w: malformed strategy reference", ErrInvalidReference)
	}
	// 策略引用会写入 MariaDB ASCII 主键，只接受稳定、可打印的 ID 字符。
	for _, char := range ref {
		if char > 127 || !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' || char == '_' || char == '-' || char == ':' || char == '.') {
			return fmt.Errorf("%w: reference contains unsupported characters", ErrInvalidReference)
		}
	}
	return nil
}
