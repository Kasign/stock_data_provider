package result

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/risk"
	"example.com/stock-analysis-flow/internal/quant/trend"
)

const EnvelopeSchemaVersion = "1.0.0"

var (
	ErrInvalidEnvelope    = errors.New("invalid quant result envelope")
	ErrUnsupportedPayload = errors.New("unsupported quant result payload")
)

// Payload 是已注册的强类型 Payload 联合；未注册的 result_type/schema 组合必须拒绝。
type Payload interface {
	resultType() string
	payloadSchemaVersion() string
	validate() error
	marshalPayload() ([]byte, error)
}

// TrendPayload 是 trend/1.0.0 的强类型载荷。
type TrendPayload struct {
	value trend.Result
}

func NewTrendPayload(value trend.Result) (TrendPayload, error) {
	copyValue := cloneTrendResult(value)
	if err := copyValue.Validate(); err != nil {
		return TrendPayload{}, fmt.Errorf("%w: trend payload: %v", ErrInvalidEnvelope, err)
	}
	return TrendPayload{value: copyValue}, nil
}

func (p TrendPayload) Result() trend.Result            { return cloneTrendResult(p.value) }
func (TrendPayload) resultType() string                { return "trend" }
func (TrendPayload) payloadSchemaVersion() string      { return "1.0.0" }
func (p TrendPayload) validate() error                 { return p.value.Validate() }
func (p TrendPayload) marshalPayload() ([]byte, error) { return json.Marshal(p.value) }
func (p TrendPayload) MarshalJSON() ([]byte, error)    { return p.marshalPayload() }

// RiskPayload 是 risk Payload 的强类型载荷。
// 1.0.0 冻结且不含解释字段；2.0.0 将四个解释字段纳入权威 Decision 结构。
type RiskPayload struct {
	value   risk.Decision
	version string
}

func NewRiskPayload(value risk.Decision) (RiskPayload, error) {
	return newRiskPayloadAtVersion(value, "1.0.0")
}

// NewRiskPayloadV2 构造 risk/2.0.0 Payload，允许携带 2.0.0 的解释字段。
func NewRiskPayloadV2(value risk.Decision) (RiskPayload, error) {
	return newRiskPayloadAtVersion(value, "2.0.0")
}

func newRiskPayloadAtVersion(value risk.Decision, version string) (RiskPayload, error) {
	copyValue := cloneRiskDecision(value)
	if err := copyValue.Validate(); err != nil {
		return RiskPayload{}, fmt.Errorf("%w: risk payload: %v", ErrInvalidEnvelope, err)
	}
	if version == "1.0.0" && hasExplanationFields(copyValue) {
		return RiskPayload{}, fmt.Errorf("%w: risk/1.0.0 cannot carry 2.0.0 explanation fields", ErrInvalidEnvelope)
	}
	return RiskPayload{value: copyValue, version: version}, nil
}

func hasExplanationFields(value risk.Decision) bool {
	for _, reason := range value.Reasons {
		if reason.RuleRef != nil || len(reason.ObservedValue) != 0 ||
			reason.ExpectedRange != nil || reason.RemediationCode != nil {
			return true
		}
	}
	return false
}

func (p RiskPayload) Decision() risk.Decision { return cloneRiskDecision(p.value) }
func (RiskPayload) resultType() string        { return "risk" }
func (p RiskPayload) payloadSchemaVersion() string {
	if p.version == "" {
		return "1.0.0"
	}
	return p.version
}
func (p RiskPayload) validate() error { return p.value.Validate() }
func (p RiskPayload) marshalPayload() ([]byte, error) {
	return json.Marshal(p.value)
}
func (p RiskPayload) MarshalJSON() ([]byte, error) { return p.marshalPayload() }

// indicatorPayloadValue 是 IndicatorResultPayload 1.0.0 的 JSON 结构。
// 此结构校验只负责容器、映射和跨字段一致性；metric_code 的单位、精度、值域、
// sample_count 计数语义仍必须由正式 Registry Entry 校验。
type indicatorPayloadValue struct {
	IndicatorCode string          `json:"indicator_code"`
	Metrics       []metric.Metric `json:"metrics"`
}

// IndicatorPayload 是已纳入 Envelope 强类型 Payload 联合的 Indicator 结果容器。
// Metric 的单位、精度、值域和 sample_count 语义仍需由正式 Registry Entry 校验。
type IndicatorPayload struct {
	value indicatorPayloadValue
}

// NewIndicatorPayload 构造并校验 IndicatorResultPayload 1.0.0。
func NewIndicatorPayload(indicatorCode string, metrics []metric.Metric) (IndicatorPayload, error) {
	value := indicatorPayloadValue{
		IndicatorCode: indicatorCode,
		Metrics:       cloneIndicatorMetrics(metrics),
	}
	if err := validateIndicatorPayload(value); err != nil {
		return IndicatorPayload{}, err
	}
	return IndicatorPayload{value: value}, nil
}

func (p IndicatorPayload) IndicatorCode() string {
	return p.value.IndicatorCode
}

func (p IndicatorPayload) Metrics() []metric.Metric {
	return cloneIndicatorMetrics(p.value.Metrics)
}

func (IndicatorPayload) resultType() string {
	return "indicator"
}

func (IndicatorPayload) payloadSchemaVersion() string {
	return "1.0.0"
}

func (p IndicatorPayload) validate() error {
	return validateIndicatorPayload(p.value)
}

func (p IndicatorPayload) marshalPayload() ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	return json.Marshal(p.value)
}

func (p IndicatorPayload) MarshalJSON() ([]byte, error) {
	return p.marshalPayload()
}

// DecodeIndicatorPayload 解码并校验 Indicator Payload；不替代正式 Registry Entry 对 Metric 业务语义的校验。
func DecodeIndicatorPayload(raw json.RawMessage) (IndicatorPayload, error) {
	if _, err := manifest.FingerprintPayload(raw); err != nil {
		return IndicatorPayload{}, fmt.Errorf("%w: indicator payload JSON is invalid: %v", ErrInvalidEnvelope, err)
	}
	var value indicatorPayloadValue
	if err := decodeStrictPayload(raw, &value); err != nil {
		return IndicatorPayload{}, fmt.Errorf("%w: indicator payload: %v", ErrInvalidEnvelope, err)
	}
	return NewIndicatorPayload(value.IndicatorCode, value.Metrics)
}

func validateIndicatorPayload(value indicatorPayloadValue) error {
	var expected []string
	switch value.IndicatorCode {
	case "sma", "ema", "return", "volatility", "rsi", "atr":
		expected = []string{value.IndicatorCode}
	case "macd":
		expected = []string{"macd_dif", "macd_dea", "macd_histogram"}
	case "bollinger":
		expected = []string{"bollinger_middle", "bollinger_upper", "bollinger_lower"}
	default:
		return fmt.Errorf("%w: unknown indicator_code %q", ErrInvalidEnvelope, value.IndicatorCode)
	}
	if len(value.Metrics) != len(expected) {
		return fmt.Errorf("%w: indicator %s requires %d metrics", ErrInvalidEnvelope, value.IndicatorCode, len(expected))
	}
	for index, item := range value.Metrics {
		if item.MetricCode != expected[index] || item.Validate() != nil {
			return fmt.Errorf("%w: indicator %s metric[%d]", ErrInvalidEnvelope, value.IndicatorCode, index)
		}
		if index == 0 {
			continue
		}
		first := value.Metrics[0]
		if item.Period != first.Period ||
			item.SystemAsOf != first.SystemAsOf ||
			item.QualityStatus != first.QualityStatus ||
			item.MetricStatus != first.MetricStatus ||
			item.CalculationVersion != first.CalculationVersion ||
			!sameMetricSampleCount(item.SampleCount, first.SampleCount) {
			return fmt.Errorf("%w: indicator metrics have inconsistent calculation context", ErrInvalidEnvelope)
		}
	}
	return nil
}

func cloneIndicatorMetrics(values []metric.Metric) []metric.Metric {
	if values == nil {
		return nil
	}
	cloned := append([]metric.Metric{}, values...)
	for index := range cloned {
		cloned[index].Value = append(json.RawMessage{}, values[index].Value...)
		cloned[index].LowerBound = append(json.RawMessage{}, values[index].LowerBound...)
		cloned[index].UpperBound = append(json.RawMessage{}, values[index].UpperBound...)
		if values[index].SampleCount != nil {
			count := *values[index].SampleCount
			cloned[index].SampleCount = &count
		}
	}
	return cloned
}

func sameMetricSampleCount(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func DecodePayload(resultType, schemaVersion string, raw json.RawMessage) (Payload, error) {
	if _, err := manifest.FingerprintPayload(raw); err != nil {
		return nil, fmt.Errorf("%w: payload JSON is invalid: %v", ErrInvalidEnvelope, err)
	}
	switch {
	case resultType == "indicator" && schemaVersion == "1.0.0":
		return DecodeIndicatorPayload(raw)
	case resultType == factorResultType && schemaVersion == factorPayloadSchemaVersion:
		return DecodeFactorPayload(raw)
	case resultType == "trend" && schemaVersion == "1.0.0":
		var value trend.Result
		if err := decodeStrictPayload(raw, &value); err != nil {
			return nil, fmt.Errorf("%w: trend payload: %v", ErrInvalidEnvelope, err)
		}
		return NewTrendPayload(value)
	case resultType == "risk" && schemaVersion == "1.0.0":
		var value risk.Decision
		if err := decodeStrictPayload(raw, &value); err != nil {
			return nil, fmt.Errorf("%w: risk payload: %v", ErrInvalidEnvelope, err)
		}
		return NewRiskPayload(value)
	case resultType == factorResearchResultType && schemaVersion == factorResearchPayloadSchemaVersion:
		return DecodeFactorResearchPayload(raw)
	case resultType == factorResearchSeriesResultType && schemaVersion == factorResearchSeriesPayloadSchemaVersion:
		return DecodeFactorResearchSeriesPayload(raw)
	case resultType == "risk" && schemaVersion == "2.0.0":
		var value risk.Decision
		if err := decodeStrictPayload(raw, &value); err != nil {
			return nil, fmt.Errorf("%w: risk payload: %v", ErrInvalidEnvelope, err)
		}
		return NewRiskPayloadV2(value)
	default:
		return nil, fmt.Errorf("%w: %s/%s", ErrUnsupportedPayload, resultType, schemaVersion)
	}
}

func decodeStrictPayload(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("payload contains trailing JSON")
	}
	return nil
}

// Envelope 是 Quant Application 返回给 Researchflow 的完整结果。
// 业务元数据投影自不可变 Manifest；AuthorizationRef 是本次请求的授权结果引用。
type Envelope struct {
	SchemaVersion        string   `json:"schema_version"`
	ResultID             string   `json:"result_id"`
	ResultType           string   `json:"result_type"`
	Scope                string   `json:"scope"`
	SecurityID           string   `json:"security_id,omitempty"`
	SystemAsOf           string   `json:"system_as_of"`
	TradeDate            string   `json:"trade_date,omitempty"`
	Period               string   `json:"period"`
	AlgorithmVersion     string   `json:"algorithm_version"`
	ParameterFingerprint string   `json:"parameter_fingerprint"`
	InputSnapshotRefs    []string `json:"input_snapshot_refs"`
	QualityStatus        string   `json:"quality_status"`
	ResultStatus         string   `json:"result_status"`
	AuthorizationRef     string   `json:"authorization_ref"`
	PayloadSchemaVersion string   `json:"payload_schema_version"`
	Payload              Payload  `json:"payload"`
}

// BuildEnvelope 从已验证 Manifest 投影 Envelope 元数据。
func BuildEnvelope(source manifest.Manifest, authorizationRef string, payload Payload) (Envelope, error) {
	if !supportedPayloadValue(payload) {
		return Envelope{}, ErrUnsupportedPayload
	}
	var snapshotRefs []string
	if source.InputSnapshotRefs != nil {
		snapshotRefs = append([]string{}, source.InputSnapshotRefs...)
	}
	envelope := Envelope{
		SchemaVersion:        EnvelopeSchemaVersion,
		ResultID:             source.ResultID,
		ResultType:           source.ResultType,
		Scope:                source.Scope,
		SecurityID:           source.SecurityID,
		SystemAsOf:           source.SystemAsOf,
		TradeDate:            source.TradeDate,
		Period:               source.Period,
		AlgorithmVersion:     source.AlgorithmVersion,
		ParameterFingerprint: source.ParameterFingerprint,
		InputSnapshotRefs:    snapshotRefs,
		QualityStatus:        source.QualityStatus,
		ResultStatus:         source.ResultStatus,
		AuthorizationRef:     authorizationRef,
		PayloadSchemaVersion: source.PayloadSchemaVersion,
		Payload:              payload,
	}
	if err := envelope.ValidateAgainstManifest(source); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

// Validate 检查 Envelope 自身结构及 Payload/Envelope 的跨字段约束。
// 资源身份和内容指纹还必须通过 ValidateAgainstManifest 验证。
func (envelope Envelope) Validate() error {
	if envelope.SchemaVersion != EnvelopeSchemaVersion ||
		!validEnvelopeResultID(envelope.ResultID) ||
		!validEnvelopeScope(envelope.Scope) ||
		(envelope.Scope == "stock" && !validEnvelopeText(envelope.SecurityID)) ||
		(envelope.SecurityID != "" && !validEnvelopeText(envelope.SecurityID)) ||
		!canonicalEnvelopeTime(envelope.SystemAsOf) ||
		!validEnvelopeDate(envelope.TradeDate) ||
		!validEnvelopeText(envelope.Period) ||
		!validEnvelopeText(envelope.AlgorithmVersion) ||
		!validEnvelopeText(envelope.ParameterFingerprint) ||
		!validEnvelopeSnapshots(envelope.InputSnapshotRefs) ||
		!validEnvelopeQuality(envelope.QualityStatus) ||
		!validEnvelopeResultStatus(envelope.ResultStatus) ||
		!validEnvelopeText(envelope.AuthorizationRef) ||
		!supportedPayloadValue(envelope.Payload) ||
		envelope.Payload.resultType() != envelope.ResultType ||
		envelope.Payload.payloadSchemaVersion() != envelope.PayloadSchemaVersion ||
		envelope.Payload.validate() != nil {
		return ErrInvalidEnvelope
	}

	switch payload := envelope.Payload.(type) {
	case TrendPayload:
		value := payload.value
		if value.Period != envelope.Period ||
			value.SystemAsOf != envelope.SystemAsOf ||
			value.AlgorithmVersion != envelope.AlgorithmVersion ||
			string(value.QualityStatus) != envelope.QualityStatus {
			return ErrInvalidEnvelope
		}
	case RiskPayload:
		if payload.value.SystemAsOf != envelope.SystemAsOf {
			return ErrInvalidEnvelope
		}
	case IndicatorPayload:
		if err := validateIndicatorManifestMetadata(payload.value, envelope.Period, envelope.SystemAsOf, envelope.AlgorithmVersion, envelope.QualityStatus, envelope.ResultStatus); err != nil {
			return err
		}
	case FactorResearchPayload:
		if err := validateFactorResearchManifestMetadata(payload, envelope.Period, envelope.SystemAsOf, envelope.InputSnapshotRefs, envelope.ResultStatus); err != nil {
			return err
		}
	case FactorResearchSeriesPayload:
		if err := validateFactorResearchSeriesManifestMetadata(payload, envelope.Period, envelope.SystemAsOf, envelope.InputSnapshotRefs); err != nil {
			return err
		}
	case FactorPayload:
		if err := validateFactorManifestMetadata(payload.value, envelope.Period, envelope.SystemAsOf, envelope.AlgorithmVersion, envelope.QualityStatus, envelope.ResultStatus); err != nil {
			return err
		}
	default:
		return ErrUnsupportedPayload
	}
	return nil
}

// ValidateAgainstManifest 检查 Envelope 与不可变 Manifest 逐字段一致，并验证 Payload 指纹。
func (envelope Envelope) ValidateAgainstManifest(source manifest.Manifest) error {
	if err := source.Verify(); err != nil {
		return fmt.Errorf("%w: source manifest: %v", ErrInvalidEnvelope, err)
	}
	if err := envelope.Validate(); err != nil {
		return err
	}
	if envelope.ResultID != source.ResultID ||
		envelope.ResultType != source.ResultType ||
		envelope.Scope != source.Scope ||
		envelope.SecurityID != source.SecurityID ||
		envelope.SystemAsOf != source.SystemAsOf ||
		envelope.TradeDate != source.TradeDate ||
		envelope.Period != source.Period ||
		envelope.AlgorithmVersion != source.AlgorithmVersion ||
		envelope.ParameterFingerprint != source.ParameterFingerprint ||
		envelope.QualityStatus != source.QualityStatus ||
		envelope.ResultStatus != source.ResultStatus ||
		envelope.PayloadSchemaVersion != source.PayloadSchemaVersion ||
		!sameSnapshotRefs(envelope.InputSnapshotRefs, source.InputSnapshotRefs) {
		return ErrInvalidEnvelope
	}
	payloadJSON, err := envelope.Payload.marshalPayload()
	if err != nil {
		return fmt.Errorf("%w: marshal payload: %v", ErrInvalidEnvelope, err)
	}
	if err := source.VerifyPayload(payloadJSON); err != nil {
		return fmt.Errorf("%w: manifest payload binding: %v", ErrInvalidEnvelope, err)
	}
	return nil
}

func (envelope Envelope) MarshalJSON() ([]byte, error) {
	if err := envelope.Validate(); err != nil {
		return nil, err
	}
	type envelopeAlias Envelope
	return json.Marshal(envelopeAlias(envelope))
}

func (envelope *Envelope) UnmarshalJSON(data []byte) error {
	if envelope == nil {
		return ErrInvalidEnvelope
	}
	// Envelope 元数据同样参与跨模块解释；在结构解码前拒绝重复键、非法 UTF-8 和歧义 JSON。
	if _, err := manifest.FingerprintPayload(data); err != nil {
		return fmt.Errorf("%w: envelope JSON is invalid: %v", ErrInvalidEnvelope, err)
	}
	var wire struct {
		SchemaVersion        string          `json:"schema_version"`
		ResultID             string          `json:"result_id"`
		ResultType           string          `json:"result_type"`
		Scope                string          `json:"scope"`
		SecurityID           string          `json:"security_id"`
		SystemAsOf           string          `json:"system_as_of"`
		TradeDate            string          `json:"trade_date"`
		Period               string          `json:"period"`
		AlgorithmVersion     string          `json:"algorithm_version"`
		ParameterFingerprint string          `json:"parameter_fingerprint"`
		InputSnapshotRefs    []string        `json:"input_snapshot_refs"`
		QualityStatus        string          `json:"quality_status"`
		ResultStatus         string          `json:"result_status"`
		AuthorizationRef     string          `json:"authorization_ref"`
		PayloadSchemaVersion string          `json:"payload_schema_version"`
		Payload              json.RawMessage `json:"payload"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return fmt.Errorf("%w: decode envelope: %v", ErrInvalidEnvelope, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrInvalidEnvelope
	}
	payload, err := DecodePayload(wire.ResultType, wire.PayloadSchemaVersion, wire.Payload)
	if err != nil {
		return err
	}
	var snapshotRefs []string
	if wire.InputSnapshotRefs != nil {
		snapshotRefs = append([]string{}, wire.InputSnapshotRefs...)
	}
	decoded := Envelope{
		SchemaVersion:        wire.SchemaVersion,
		ResultID:             wire.ResultID,
		ResultType:           wire.ResultType,
		Scope:                wire.Scope,
		SecurityID:           wire.SecurityID,
		SystemAsOf:           wire.SystemAsOf,
		TradeDate:            wire.TradeDate,
		Period:               wire.Period,
		AlgorithmVersion:     wire.AlgorithmVersion,
		ParameterFingerprint: wire.ParameterFingerprint,
		InputSnapshotRefs:    snapshotRefs,
		QualityStatus:        wire.QualityStatus,
		ResultStatus:         wire.ResultStatus,
		AuthorizationRef:     wire.AuthorizationRef,
		PayloadSchemaVersion: wire.PayloadSchemaVersion,
		Payload:              payload,
	}
	if err := decoded.Validate(); err != nil {
		return err
	}
	*envelope = decoded
	return nil
}

func supportedPayloadValue(payload Payload) bool {
	switch payload.(type) {
	case TrendPayload, RiskPayload, IndicatorPayload, FactorPayload, FactorResearchPayload, FactorResearchSeriesPayload:
		return true
	default:
		return false
	}
}

func cloneTrendResult(value trend.Result) trend.Result {
	copyValue := value
	if value.Strength != nil {
		strength := *value.Strength
		copyValue.Strength = &strength
	}
	copyValue.EvidenceMetrics = append([]metric.Metric{}, value.EvidenceMetrics...)
	for index := range copyValue.EvidenceMetrics {
		copyValue.EvidenceMetrics[index].Value = append(json.RawMessage{}, value.EvidenceMetrics[index].Value...)
		copyValue.EvidenceMetrics[index].LowerBound = append(json.RawMessage{}, value.EvidenceMetrics[index].LowerBound...)
		copyValue.EvidenceMetrics[index].UpperBound = append(json.RawMessage{}, value.EvidenceMetrics[index].UpperBound...)
		if value.EvidenceMetrics[index].SampleCount != nil {
			count := *value.EvidenceMetrics[index].SampleCount
			copyValue.EvidenceMetrics[index].SampleCount = &count
		}
	}
	copyValue.ConflictRefs = append([]string{}, value.ConflictRefs...)
	return copyValue
}

func cloneRiskDecision(value risk.Decision) risk.Decision {
	copyValue := value
	copyValue.Reasons = append([]risk.Reason{}, value.Reasons...)
	for index := range copyValue.Reasons {
		reason := &copyValue.Reasons[index]
		reason.EvidenceRefs = append([]string{}, value.Reasons[index].EvidenceRefs...)
		if value.Reasons[index].RuleRef != nil {
			ref := *value.Reasons[index].RuleRef
			reason.RuleRef = &ref
		}
		if value.Reasons[index].ExpectedRange != nil {
			ref := *value.Reasons[index].ExpectedRange
			reason.ExpectedRange = &ref
		}
		if value.Reasons[index].RemediationCode != nil {
			ref := *value.Reasons[index].RemediationCode
			reason.RemediationCode = &ref
		}
		if value.Reasons[index].ObservedValue != nil {
			reason.ObservedValue = append(json.RawMessage{}, value.Reasons[index].ObservedValue...)
		}
	}
	copyValue.InputRefs = append([]string{}, value.InputRefs...)
	return copyValue
}

func sameSnapshotRefs(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func validEnvelopeResultID(value string) bool {
	const prefix = "quant_result:sha256:"
	digest := strings.TrimPrefix(value, prefix)
	if digest == value || len(digest) != 64 {
		return false
	}
	for _, character := range digest {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func validEnvelopeSnapshots(refs []string) bool {
	if refs == nil {
		return false
	}
	for index, ref := range refs {
		if !validEnvelopeText(ref) {
			return false
		}
		if index > 0 && refs[index-1] >= ref {
			return false
		}
	}
	return true
}

func validEnvelopeScope(value string) bool {
	switch value {
	case "stock", "market", "industry", "portfolio":
		return true
	default:
		return false
	}
}

func validEnvelopeQuality(value string) bool {
	switch value {
	case "valid", "degraded", "invalid", "unknown":
		return true
	default:
		return false
	}
}

func validEnvelopeResultStatus(value string) bool {
	switch value {
	case "completed", "insufficient_data", "insufficient_sample", "rejected", "failed":
		return true
	default:
		return false
	}
}

func validEnvelopeText(value string) bool {
	return utf8.ValidString(value) && value != "" && strings.TrimSpace(value) == value
}

func validEnvelopeDate(value string) bool {
	if value == "" {
		return true
	}
	if len(value) != len("2006-01-02") {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func canonicalEnvelopeTime(value string) bool {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && parsed.Location() == time.UTC &&
		strings.HasSuffix(value, "Z") && parsed.UTC().Format(time.RFC3339Nano) == value
}

// validateIndicatorManifestMetadata binds every Indicator Metric to the immutable Manifest.
// Result lifecycle status is derived from the common metric status; it is not inferred from
// the numeric value or from the algorithm's domain-specific meaning.
func validateIndicatorManifestMetadata(value indicatorPayloadValue, period, systemAsOf, algorithmVersion, qualityStatus, resultStatus string) error {
	if len(value.Metrics) == 0 {
		return ErrInvalidEnvelope
	}
	first := value.Metrics[0]
	expectedResultStatus, ok := indicatorResultStatus(first.MetricStatus)
	if !ok || expectedResultStatus != resultStatus {
		return ErrInvalidEnvelope
	}
	for _, item := range value.Metrics {
		if item.Period != period ||
			item.SystemAsOf != systemAsOf ||
			item.CalculationVersion != algorithmVersion ||
			string(item.QualityStatus) != qualityStatus ||
			item.MetricStatus != first.MetricStatus {
			return ErrInvalidEnvelope
		}
	}
	return nil
}

func indicatorResultStatus(status metric.Status) (string, bool) {
	switch status {
	case metric.StatusAvailable:
		return "completed", true
	case metric.StatusInsufficientData:
		return "insufficient_data", true
	case metric.StatusInsufficientSample:
		return "insufficient_sample", true
	default:
		return "", false
	}
}

// validateFactorManifestMetadata 把 DecimalQuantMetric 的计算上下文绑定到不可变 Manifest。
// 生命周期状态从领域 MetricStatus 派生，不从数值或算法含义推断。
func validateFactorManifestMetadata(value factor.DecimalQuantMetric, period, systemAsOf, algorithmVersion, qualityStatus, resultStatus string) error {
	expectedResultStatus, ok := factorResultStatus(value.MetricStatus)
	if !ok || expectedResultStatus != resultStatus {
		return ErrInvalidEnvelope
	}
	if value.Period != period ||
		value.SystemAsOf != systemAsOf ||
		value.CalculationVersion != algorithmVersion ||
		string(value.QualityStatus) != qualityStatus {
		return ErrInvalidEnvelope
	}
	return nil
}

func factorResultStatus(status factor.Status) (string, bool) {
	switch status {
	case factor.StatusAvailable:
		return "completed", true
	case factor.StatusInsufficientData:
		return "insufficient_data", true
	default:
		return "", false
	}
}
