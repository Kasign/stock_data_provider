package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/metric"
)

type ValueType string

const (
	ValueTypeDecimalString ValueType = "decimal_string"
	ValueTypeInteger       ValueType = "integer"
	ValueTypeNumber        ValueType = "number"
)

type Precision struct {
	MaxIntegerDigits  int             `json:"max_integer_digits"`
	MaxFractionDigits int             `json:"max_fraction_digits"`
	RoundingMode      string          `json:"rounding_mode"`
	Tolerance         json.RawMessage `json:"tolerance"`
}

type NumericRange struct {
	Minimum   json.RawMessage `json:"minimum,omitempty"`
	Maximum   json.RawMessage `json:"maximum,omitempty"`
	Unbounded bool            `json:"unbounded"`
}

type InputRequirement struct {
	Fields           []string `json:"fields"`
	Interval         string   `json:"interval"`
	Adjustment       string   `json:"adjustment"`
	PIT              bool     `json:"pit"`
	Quality          []string `json:"quality"`
	RequiresSnapshot bool     `json:"requires_snapshot"`
}

type QualityPolicy struct {
	MinimumCoverage       float64  `json:"minimum_coverage"`
	MissingHandling       string   `json:"missing_handling"`
	QualityStates         []string `json:"quality_states"`
	UnavailableConditions []string `json:"unavailable_conditions"`
}

// SampleCountPolicy 定义 QuantMetric.sample_count 的必需性和计数语义。
type SampleCountPolicy struct {
	RequiredInMetric bool   `json:"required_in_metric"`
	Unit             string `json:"unit"`
	CountingRule     string `json:"counting_rule"`
}

// Entry 是 Quant 指标、Indicator 或 Factor 的不可变语义元数据。
// ParametersSchema 保留 JSON Schema 原文，避免把参数定义降级为无约束 map。
type Entry struct {
	Code              string             `json:"code"`
	ValueType         ValueType          `json:"value_type"`
	Unit              string             `json:"unit"`
	Precision         Precision          `json:"precision"`
	Range             NumericRange       `json:"range"`
	InputRequirements []InputRequirement `json:"input_requirements"`
	ParametersSchema  json.RawMessage    `json:"parameters_schema"`
	QualityPolicy     QualityPolicy      `json:"quality_policy"`
	SampleCount       SampleCountPolicy  `json:"sample_count"`
	SupportsInterval  bool               `json:"supports_interval"`
}

var (
	ErrInvalidEntry      = errors.New("invalid registry entry")
	ErrDuplicateEntry    = errors.New("registry entry already registered")
	ErrUnknownEntry      = errors.New("registry entry not found")
	ErrRegistryFrozen    = errors.New("registry is frozen")
	ErrInvalidParameters = errors.New("invalid quant metric parameters")
)

var (
	codePattern       = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	jsonNumberPattern = regexp.MustCompile(`^(-?)(0|[1-9][0-9]*)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$`)
	decimalPattern    = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
)

func (e Entry) Validate() error {
	if !codePattern.MatchString(e.Code) {
		return invalid("code")
	}
	if !validText(e.Unit) {
		return invalid("unit")
	}
	switch e.ValueType {
	case ValueTypeDecimalString, ValueTypeInteger, ValueTypeNumber:
	default:
		return invalid("value_type")
	}
	if e.Precision.MaxIntegerDigits < 1 || e.Precision.MaxFractionDigits < 0 || !validText(e.Precision.RoundingMode) {
		return invalid("precision")
	}
	if e.ValueType == ValueTypeInteger && e.Precision.MaxFractionDigits != 0 {
		return invalid("integer precision.max_fraction_digits must be zero")
	}
	tolerance, err := parseNumeric(e.Precision.Tolerance, e.ValueType, e.Precision)
	if err != nil || tolerance.Sign() < 0 {
		return invalid("precision.tolerance")
	}
	if err := e.Range.validate(e.ValueType, e.Precision); err != nil {
		return err
	}
	if len(e.InputRequirements) == 0 {
		return invalid("input_requirements")
	}
	for i, requirement := range e.InputRequirements {
		if len(requirement.Fields) == 0 || !validText(requirement.Interval) || !validText(requirement.Adjustment) || len(requirement.Quality) == 0 {
			return invalid(fmt.Sprintf("input_requirements[%d]", i))
		}
		if hasBlankOrDuplicate(requirement.Fields) || hasBlankOrDuplicate(requirement.Quality) {
			return invalid(fmt.Sprintf("input_requirements[%d] contains blank or duplicate values", i))
		}
	}
	if !isJSONObject(e.ParametersSchema) {
		return invalid("parameters_schema must be a JSON object")
	}
	if _, err := compileJSONSchema(e.ParametersSchema); err != nil {
		return invalid("parameters_schema: " + err.Error())
	}
	if math.IsNaN(e.QualityPolicy.MinimumCoverage) || math.IsInf(e.QualityPolicy.MinimumCoverage, 0) || e.QualityPolicy.MinimumCoverage < 0 || e.QualityPolicy.MinimumCoverage > 1 {
		return invalid("quality_policy.minimum_coverage")
	}
	if !validText(e.QualityPolicy.MissingHandling) || len(e.QualityPolicy.QualityStates) == 0 || len(e.QualityPolicy.UnavailableConditions) == 0 {
		return invalid("quality_policy")
	}
	if hasBlankOrDuplicate(e.QualityPolicy.QualityStates) || hasBlankOrDuplicate(e.QualityPolicy.UnavailableConditions) {
		return invalid("quality_policy contains blank or duplicate values")
	}
	if !validText(e.SampleCount.Unit) || !validText(e.SampleCount.CountingRule) {
		return invalid("sample_count.unit or sample_count.counting_rule")
	}
	return nil
}

func (r NumericRange) validate(valueType ValueType, precision Precision) error {
	if r.Unbounded {
		if len(r.Minimum) != 0 || len(r.Maximum) != 0 {
			return invalid("range: unbounded cannot include minimum/maximum")
		}
		return nil
	}
	if len(r.Minimum) == 0 || len(r.Maximum) == 0 {
		return invalid("range: bounded range requires minimum and maximum")
	}
	minimum, err := parseNumeric(r.Minimum, valueType, precision)
	if err != nil {
		return invalid("range.minimum")
	}
	maximum, err := parseNumeric(r.Maximum, valueType, precision)
	if err != nil {
		return invalid("range.maximum")
	}
	if minimum.Cmp(maximum) > 0 {
		return invalid("range.minimum must not exceed range.maximum")
	}
	return nil
}

func parseNumeric(raw json.RawMessage, valueType ValueType, precision Precision) (*big.Rat, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, errors.New("missing numeric value")
	}

	var text string
	switch valueType {
	case ValueTypeDecimalString:
		if err := json.Unmarshal(raw, &text); err != nil || !decimalPattern.MatchString(text) {
			return nil, errors.New("invalid decimal string")
		}
	case ValueTypeInteger, ValueTypeNumber:
		number, err := decodeJSONNumber(raw)
		if err != nil {
			return nil, err
		}
		text, err = normalizeJSONNumber(number.String())
		if err != nil {
			return nil, err
		}
		if valueType == ValueTypeInteger {
			integer, ok := new(big.Rat).SetString(text)
			if !ok || !integer.IsInt() {
				return nil, errors.New("invalid integer")
			}
			text = integer.Num().String()
		}
	default:
		return nil, errors.New("unsupported value type")
	}

	unsigned := strings.TrimPrefix(text, "-")
	parts := strings.SplitN(unsigned, ".", 2)
	if len(parts[0]) > precision.MaxIntegerDigits {
		return nil, errors.New("integer digits exceed declared precision")
	}
	if len(parts) == 2 && len(parts[1]) > precision.MaxFractionDigits {
		return nil, errors.New("fraction digits exceed declared precision")
	}

	rat := new(big.Rat)
	if _, ok := rat.SetString(text); !ok {
		return nil, errors.New("invalid numeric value")
	}
	return rat, nil
}

func normalizeJSONNumber(text string) (string, error) {
	parts := jsonNumberPattern.FindStringSubmatch(text)
	if parts == nil {
		return "", errors.New("invalid JSON number")
	}

	exponent := 0
	if parts[4] != "" {
		value, err := strconv.Atoi(parts[4])
		if err != nil || value > 10000 || value < -10000 {
			return "", errors.New("JSON number exponent exceeds safety limit")
		}
		exponent = value
	}

	digits := parts[2] + parts[3]
	if strings.Trim(digits, "0") == "" {
		return "0", nil
	}
	decimalPosition := len(parts[2]) + exponent
	var normalized string
	switch {
	case decimalPosition <= 0:
		normalized = "0." + strings.Repeat("0", -decimalPosition) + digits
	case decimalPosition >= len(digits):
		normalized = digits + strings.Repeat("0", decimalPosition-len(digits))
	default:
		normalized = digits[:decimalPosition] + "." + digits[decimalPosition:]
	}
	decimalParts := strings.SplitN(normalized, ".", 2)
	integerPart := strings.TrimLeft(decimalParts[0], "0")
	if integerPart == "" {
		integerPart = "0"
	}
	normalized = integerPart
	if len(decimalParts) == 2 {
		normalized += "." + decimalParts[1]
	}
	if parts[1] == "-" {
		normalized = "-" + normalized
	}
	return normalized, nil
}

func decodeJSONNumber(raw json.RawMessage) (json.Number, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return "", err
	}
	number, ok := decoded.(json.Number)
	if !ok {
		return "", errors.New("numeric value must be a JSON number")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", errors.New("numeric value contains trailing JSON")
	}
	return number, nil
}

func isJSONObject(raw json.RawMessage) bool {
	var value map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil || value == nil {
		return false
	}
	return true
}

func validText(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && strings.TrimSpace(value) == value
}

func hasBlankOrDuplicate(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !validText(value) {
			return true
		}
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func invalid(field string) error {
	return fmt.Errorf("%w: %s", ErrInvalidEntry, field)
}

// Registry 按指标 Code 保存唯一当前定义，不维护历史版本或活动版本切换。
type Registry struct {
	mu      sync.RWMutex
	frozen  bool
	entries map[string]Entry
}

func New() *Registry {
	return &Registry{entries: make(map[string]Entry)}
}

// Register 注册唯一的当前指标定义；同一 Code 不允许重复注册。
func (r *Registry) Register(entry Entry) error {
	if err := entry.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return ErrRegistryFrozen
	}
	if _, exists := r.entries[entry.Code]; exists {
		return ErrDuplicateEntry
	}
	r.entries[entry.Code] = cloneEntry(entry)
	return nil
}

// Lookup 按指标 Code 读取唯一当前定义；调用方不选择或传递算法版本。
func (r *Registry) Lookup(code string) (Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, exists := r.entries[code]
	if !exists {
		return Entry{}, ErrUnknownEntry
	}
	return cloneEntry(entry), nil
}

// ValidateParameters 使用当前指标定义校验参数，不再选择历史算法版本。
func (r *Registry) ValidateParameters(code string, parameters json.RawMessage) error {
	entry, err := r.Lookup(code)
	if err != nil {
		return err
	}
	schema, err := compileJSONSchema(entry.ParametersSchema)
	if err != nil {
		return fmt.Errorf("%w: registered parameters schema is invalid: %v", ErrInvalidEntry, err)
	}
	if err := validateJSONSchemaInstance(schema, parameters); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidParameters, err)
	}
	if err := validateSafeIntegerParameters(code, parameters); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidParameters, err)
	}
	return nil
}

func validateSafeIntegerParameters(code string, parameters json.RawMessage) error {
	if code != "volatility" {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &fields); err != nil {
		return err
	}
	raw, exists := fields["annualization_factor"]
	if !exists {
		return nil
	}
	number, err := decodeJSONNumber(raw)
	if err != nil {
		return err
	}
	value, ok := new(big.Rat).SetString(number.String())
	if !ok || !value.IsInt() {
		return nil
	}
	if new(big.Int).Abs(value.Num()).Cmp(big.NewInt(metric.MaxSafeJSONInteger)) > 0 {
		return errors.New("annualization_factor exceeds GOV-CTR-001 safe integer limit")
	}
	return nil
}

// Freeze 冻结当前定义集合，避免运行期间被意外修改。
func (r *Registry) Freeze() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frozen = true
	return nil
}

func (r *Registry) IsFrozen() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.frozen
}

// Entries 返回按 Code 稳定排序的深拷贝快照。
func (r *Registry) Entries() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	codes := make([]string, 0, len(r.entries))
	for code := range r.entries {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	entries := make([]Entry, 0, len(codes))
	for _, code := range codes {
		entries = append(entries, cloneEntry(r.entries[code]))
	}
	return entries
}

func cloneEntry(entry Entry) Entry {
	entry.Precision.Tolerance = bytes.Clone(entry.Precision.Tolerance)
	entry.Range.Minimum = bytes.Clone(entry.Range.Minimum)
	entry.Range.Maximum = bytes.Clone(entry.Range.Maximum)
	entry.ParametersSchema = bytes.Clone(entry.ParametersSchema)
	entry.InputRequirements = append([]InputRequirement(nil), entry.InputRequirements...)
	for i := range entry.InputRequirements {
		entry.InputRequirements[i].Fields = append([]string(nil), entry.InputRequirements[i].Fields...)
		entry.InputRequirements[i].Quality = append([]string(nil), entry.InputRequirements[i].Quality...)
	}
	entry.QualityPolicy.QualityStates = append([]string(nil), entry.QualityPolicy.QualityStates...)
	entry.QualityPolicy.UnavailableConditions = append([]string(nil), entry.QualityPolicy.UnavailableConditions...)
	return entry
}
