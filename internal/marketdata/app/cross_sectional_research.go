package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gowebpki/jcs"
)

const (
	CrossSectionalResearchPayloadSchemaVersion = "1.1.0"
	CrossSectionalResearchPayloadKind          = "cross_sectional_research_panel"
)

// CrossSectionalResearchPayload 是 Data 自己拥有的横截面快照结构。
// 这里不能引用 Quant DTO，Server Adapter 再负责把它映射成 Quant 的研究数据结构。
type CrossSectionalResearchPayload struct {
	SchemaVersion                     string                           `json:"schema_version"`
	PayloadKind                       string                           `json:"payload_kind"`
	DecisionDate                      string                           `json:"decision_date"`
	DecisionAsOf                      string                           `json:"decision_as_of"`
	ResearchSystemAsOf                string                           `json:"research_system_as_of"`
	HistoryStartDate                  string                           `json:"history_start_date"`
	OutcomeEndDate                    string                           `json:"outcome_end_date"`
	FeatureAdjustmentBasis            AdjustmentBasis                  `json:"feature_adjustment_basis"`
	FeatureAdjustmentReferenceDate    string                           `json:"feature_adjustment_reference_date"`
	FeatureAdjustmentAlgorithmVersion string                           `json:"feature_adjustment_algorithm_version"`
	OutcomeAdjustmentBasis            AdjustmentBasis                  `json:"outcome_adjustment_basis"`
	OutcomeAdjustmentReferenceDate    string                           `json:"outcome_adjustment_reference_date"`
	OutcomeAdjustmentAlgorithmVersion string                           `json:"outcome_adjustment_algorithm_version"`
	TradingCalendarRef                string                           `json:"trading_calendar_ref"`
	FeatureTradingDates               []string                         `json:"feature_trading_dates"`
	OutcomeTradingDates               []string                         `json:"outcome_trading_dates"`
	UniverseKind                      string                           `json:"universe_kind"`
	UniverseComplete                  bool                             `json:"universe_complete"`
	ExpectedMemberCount               int                              `json:"expected_member_count"`
	Securities                        []CrossSectionalResearchSecurity `json:"securities"`
	QualityStatus                     QualityStatus                    `json:"quality_status"`
	Warnings                          []string                         `json:"warnings"`
}

// CrossSectionalResearchSecurity 即使缺少行情，也保留显式证券池中的成员记录。
type CrossSectionalResearchSecurity struct {
	Membership                            CrossSectionalResearchMembership       `json:"membership"`
	OutcomeBaseClose                      *string                                `json:"outcome_base_close,omitempty"`
	OutcomeBaseTradeDate                  string                                 `json:"outcome_base_trade_date,omitempty"`
	OutcomeBaseAdjustmentBasis            AdjustmentBasis                        `json:"outcome_base_adjustment_basis,omitempty"`
	OutcomeBaseSourceRef                  string                                 `json:"outcome_base_source_ref,omitempty"`
	OutcomeBaseQualityStatus              QualityStatus                          `json:"outcome_base_quality_status,omitempty"`
	OutcomeBaseEvidence                   *CrossSectionalResearchDecimalEvidence `json:"outcome_base_evidence,omitempty"`
	OutcomeBaseAdjustmentAlgorithmVersion string                                 `json:"outcome_base_adjustment_algorithm_version,omitempty"`
	FeatureBars                           []CrossSectionalResearchBar            `json:"feature_bars"`
	OutcomeBars                           []CrossSectionalResearchBar            `json:"outcome_bars"`
	QualityStatus                         QualityStatus                          `json:"quality_status"`
	MissingReasons                        []string                               `json:"missing_reasons"`
}

// SecurityID 是规范化代码派生键时，必须明确标记其类型，不能伪称 Provider 独立 ID。
type CrossSectionalResearchMembership struct {
	SecurityID        string        `json:"security_id"`
	IdentifierKind    string        `json:"identifier_kind"`
	Symbol            string        `json:"symbol"`
	Name              string        `json:"name"`
	StatusOnDecision  string        `json:"status_on_decision"`
	SourceRef         string        `json:"source_ref"`
	IdentitySourceRef string        `json:"identity_source_ref,omitempty"`
	QualityStatus     QualityStatus `json:"quality_status"`
}

// CrossSectionalResearchBar 保存研究所需的精确值；可选字段缺失时保持 nil。
type CrossSectionalResearchBar struct {
	TradeDate                  string                                 `json:"trade_date"`
	Open                       *string                                `json:"open,omitempty"`
	High                       *string                                `json:"high,omitempty"`
	Low                        *string                                `json:"low,omitempty"`
	Close                      *string                                `json:"close,omitempty"`
	Volume                     *string                                `json:"volume,omitempty"`
	Amount                     *string                                `json:"amount,omitempty"`
	AdjustmentBasis            AdjustmentBasis                        `json:"adjustment_basis"`
	AdjustmentAlgorithmVersion string                                 `json:"adjustment_algorithm_version,omitempty"`
	TradingStatus              string                                 `json:"trading_status"`
	SourceRef                  string                                 `json:"source_ref"`
	ProviderCode               string                                 `json:"provider_code"`
	QualityStatus              QualityStatus                          `json:"quality_status"`
	QualityReasons             []string                               `json:"quality_reasons"`
	OpenEvidence               *CrossSectionalResearchDecimalEvidence `json:"open_evidence,omitempty"`
	HighEvidence               *CrossSectionalResearchDecimalEvidence `json:"high_evidence,omitempty"`
	LowEvidence                *CrossSectionalResearchDecimalEvidence `json:"low_evidence,omitempty"`
	CloseEvidence              *CrossSectionalResearchDecimalEvidence `json:"close_evidence,omitempty"`
	VolumeEvidence             *CrossSectionalResearchDecimalEvidence `json:"volume_evidence,omitempty"`
	AmountEvidence             *CrossSectionalResearchDecimalEvidence `json:"amount_evidence,omitempty"`
}

// CrossSectionalResearchDecimalEvidence 保留 Provider 原始数值 token 与精度证据。
type CrossSectionalResearchDecimalEvidence struct {
	EvidenceKind         string `json:"evidence_kind"`
	SourceToken          string `json:"source_token"`
	SourceFractionDigits *int   `json:"source_fraction_digits,omitempty"`
	ProtocolScale        *int   `json:"protocol_scale,omitempty"`
	UnitConversionFactor string `json:"unit_conversion_factor,omitempty"`
}

// Validate 先验证快照最重要的身份与成员完整性，单证券行情缺失通过 MissingReasons 降级。
func (p CrossSectionalResearchPayload) Validate() error {
	if p.SchemaVersion != CrossSectionalResearchPayloadSchemaVersion || p.PayloadKind != CrossSectionalResearchPayloadKind ||
		!validCloseSeriesDate(p.DecisionDate) || !validCloseSeriesDate(p.HistoryStartDate) ||
		p.HistoryStartDate > p.DecisionDate || !validCloseSeriesDate(p.OutcomeEndDate) ||
		p.OutcomeEndDate <= p.DecisionDate || !validDailyBarsCloseSeriesNonBlank(p.TradingCalendarRef) ||
		p.UniverseKind != "explicit_symbols" || !p.UniverseComplete ||
		p.ExpectedMemberCount <= 0 || p.ExpectedMemberCount != len(p.Securities) ||
		(p.QualityStatus != QualityValid && p.QualityStatus != QualityDegraded) {
		return errors.New("cross-sectional research payload identity or universe is invalid")
	}
	decisionAsOf, err := time.Parse(time.RFC3339Nano, p.DecisionAsOf)
	if err != nil || decisionAsOf.IsZero() || decisionAsOf.Location() != time.UTC {
		return errors.New("cross-sectional research decision_as_of must be UTC")
	}
	systemAsOf, err := time.Parse(time.RFC3339Nano, p.ResearchSystemAsOf)
	if err != nil || systemAsOf.IsZero() || systemAsOf.Location() != time.UTC || systemAsOf.Before(decisionAsOf) {
		return errors.New("cross-sectional research system_as_of must be UTC and not before decision_as_of")
	}
	if p.FeatureAdjustmentReferenceDate != p.DecisionDate || p.OutcomeAdjustmentReferenceDate != p.OutcomeEndDate ||
		!validCrossSectionalAdjustmentAlgorithm(p.FeatureAdjustmentBasis, p.FeatureAdjustmentAlgorithmVersion, hasCrossSectionalFeatureBars(p.Securities)) ||
		!validCrossSectionalAdjustmentAlgorithm(p.OutcomeAdjustmentBasis, p.OutcomeAdjustmentAlgorithmVersion, hasCrossSectionalOutcomeBars(p.Securities)) ||
		!validCrossSectionalTradingDates(p.FeatureTradingDates, p.HistoryStartDate, p.DecisionDate, true) ||
		!validCrossSectionalTradingDates(p.OutcomeTradingDates, p.DecisionDate, p.OutcomeEndDate, false) {
		return errors.New("cross-sectional research trading dates or adjustment basis are invalid")
	}
	hasDegradedSecurity := false
	seenSymbols := make(map[string]struct{}, len(p.Securities))
	seenIDs := make(map[string]struct{}, len(p.Securities))
	previous := ""
	for i, security := range p.Securities {
		m := security.Membership
		if !validDailyBarsCloseSeriesNonBlank(m.Symbol) || !validDailyBarsCloseSeriesNonBlank(m.SecurityID) ||
			!validDailyBarsCloseSeriesNonBlank(m.IdentifierKind) || !validDailyBarsCloseSeriesNonBlank(m.SourceRef) ||
			!validDailyBarsCloseSeriesNonBlank(m.StatusOnDecision) || previous != "" && m.Symbol <= previous {
			return fmt.Errorf("cross-sectional research member %d identity is invalid or unordered", i)
		}
		if _, ok := seenSymbols[m.Symbol]; ok {
			return fmt.Errorf("duplicate cross-sectional symbol %q", m.Symbol)
		}
		if _, ok := seenIDs[m.SecurityID]; ok {
			return fmt.Errorf("duplicate cross-sectional security id %q", m.SecurityID)
		}
		seenSymbols[m.Symbol], seenIDs[m.SecurityID], previous = struct{}{}, struct{}{}, m.Symbol
		if security.QualityStatus == QualityDegraded {
			hasDegradedSecurity = true
		}
		if security.QualityStatus != QualityValid && security.QualityStatus != QualityDegraded {
			return fmt.Errorf("cross-sectional member %q has an invalid quality status", m.Symbol)
		}
		if _, err := canonicalDailyBarsCloseSeriesStringSet(security.MissingReasons); err != nil {
			return fmt.Errorf("cross-sectional member %q has invalid missing reasons: %w", m.Symbol, err)
		}
		if len(security.MissingReasons) > 0 && security.QualityStatus != QualityDegraded {
			return fmt.Errorf("cross-sectional member %q has missing reasons but is marked valid", m.Symbol)
		}
		if (len(security.FeatureBars) != len(p.FeatureTradingDates) ||
			len(security.OutcomeBars) != len(p.OutcomeTradingDates) ||
			security.OutcomeBaseClose == nil) && len(security.MissingReasons) == 0 {
			return fmt.Errorf("cross-sectional member %q has incomplete feature or outcome evidence without a missing reason", m.Symbol)
		}
		if err := validateCrossSectionalResearchBars(security.FeatureBars, p.HistoryStartDate, p.DecisionDate, p.FeatureAdjustmentBasis, p.FeatureAdjustmentAlgorithmVersion, p.FeatureTradingDates); err != nil {
			return fmt.Errorf("feature bars for %s: %w", m.Symbol, err)
		}
		if err := validateCrossSectionalResearchBars(security.OutcomeBars, p.DecisionDate, p.OutcomeEndDate, p.OutcomeAdjustmentBasis, p.OutcomeAdjustmentAlgorithmVersion, p.OutcomeTradingDates); err != nil {
			return fmt.Errorf("outcome bars for %s: %w", m.Symbol, err)
		}
		if security.OutcomeBaseClose != nil {
			if strings.TrimSpace(*security.OutcomeBaseClose) == "" || security.OutcomeBaseTradeDate != p.DecisionDate || security.OutcomeBaseEvidence == nil || !validDailyBarsCloseSeriesNonBlank(security.OutcomeBaseEvidence.EvidenceKind) || !validDailyBarsCloseSeriesNonBlank(security.OutcomeBaseEvidence.SourceToken) || security.OutcomeBaseAdjustmentBasis != p.OutcomeAdjustmentBasis || (p.OutcomeAdjustmentAlgorithmVersion != "" && security.OutcomeBaseAdjustmentAlgorithmVersion != p.OutcomeAdjustmentAlgorithmVersion) || !validDailyBarsCloseSeriesNonBlank(security.OutcomeBaseSourceRef) || security.OutcomeBaseQualityStatus == "" || !validDailyBarsCloseSeriesNonBlank(security.OutcomeBaseAdjustmentAlgorithmVersion) || (p.OutcomeAdjustmentBasis == AdjustmentNone && security.OutcomeBaseAdjustmentAlgorithmVersion != "none") {
				return fmt.Errorf("outcome base close for %s lacks matching adjustment or exact source evidence", m.Symbol)
			}
			for _, bar := range security.OutcomeBars {
				if bar.AdjustmentAlgorithmVersion != security.OutcomeBaseAdjustmentAlgorithmVersion {
					return fmt.Errorf("outcome base close for %s uses a different adjustment algorithm", m.Symbol)
				}
			}
		} else if security.OutcomeBaseTradeDate != "" || security.OutcomeBaseEvidence != nil || security.OutcomeBaseSourceRef != "" || security.OutcomeBaseQualityStatus != "" || security.OutcomeBaseAdjustmentAlgorithmVersion != "" {
			return fmt.Errorf("outcome base close metadata for %s is incomplete", m.Symbol)
		}
	}
	if hasDegradedSecurity && p.QualityStatus != QualityDegraded {
		return errors.New("cross-sectional payload quality must be degraded when any member is degraded")
	}
	if _, err := canonicalDailyBarsCloseSeriesStringSet(p.Warnings); err != nil {
		return err
	}
	return nil
}

func validCrossSectionalTradingDates(dates []string, start, end string, includeStart bool) bool {
	if len(dates) == 0 {
		return false
	}
	last := ""
	for _, date := range dates {
		if !validCloseSeriesDate(date) || date < start || date > end || last != "" && date <= last || !includeStart && date <= start {
			return false
		}
		last = date
	}
	return last == end
}

func validateCrossSectionalResearchBars(bars []CrossSectionalResearchBar, start, end string, basis AdjustmentBasis, algorithmVersion string, tradingDates []string) error {
	previous := ""
	seriesAlgorithmVersion := ""
	for i, bar := range bars {
		if !validCloseSeriesDate(bar.TradeDate) || bar.TradeDate < start || bar.TradeDate > end ||
			previous != "" && bar.TradeDate <= previous || !containsCrossSectionalTradingDate(tradingDates, bar.TradeDate) || bar.AdjustmentBasis != basis ||
			!validDailyBarsCloseSeriesNonBlank(bar.AdjustmentAlgorithmVersion) ||
			(algorithmVersion != "" && bar.AdjustmentAlgorithmVersion != algorithmVersion) ||
			(basis == AdjustmentNone && bar.AdjustmentAlgorithmVersion != "none") ||
			!validDailyBarsCloseSeriesNonBlank(bar.SourceRef) || !validDailyBarsCloseSeriesNonBlank(bar.ProviderCode) ||
			bar.QualityStatus == "" {
			return fmt.Errorf("bar %d identity, date, source, or quality is invalid", i)
		}
		previous = bar.TradeDate
		if seriesAlgorithmVersion == "" {
			seriesAlgorithmVersion = bar.AdjustmentAlgorithmVersion
		} else if seriesAlgorithmVersion != bar.AdjustmentAlgorithmVersion {
			return fmt.Errorf("bar %d mixes adjustment algorithms within one security series", i)
		}
		if bar.TradingStatus != "traded" {
			return fmt.Errorf("bar %d has an unsupported trading status", i)
		}
		if !validCrossSectionalValueEvidence(bar.Close, bar.CloseEvidence) {
			return fmt.Errorf("bar %d close lacks exact evidence", i)
		}
		// 可选行情字段可以缺失，但只要保存了数值，就必须同时保存对应的原始精度证据。
		for _, field := range []struct {
			name     string
			value    *string
			evidence *CrossSectionalResearchDecimalEvidence
		}{
			{name: "open", value: bar.Open, evidence: bar.OpenEvidence},
			{name: "high", value: bar.High, evidence: bar.HighEvidence},
			{name: "low", value: bar.Low, evidence: bar.LowEvidence},
			{name: "volume", value: bar.Volume, evidence: bar.VolumeEvidence},
			{name: "amount", value: bar.Amount, evidence: bar.AmountEvidence},
		} {
			if !validCrossSectionalOptionalValueEvidence(field.value, field.evidence) {
				return fmt.Errorf("bar %d %s value and exact evidence do not match", i, field.name)
			}
		}
	}
	return nil
}

// validCrossSectionalValueEvidence 检查必需数值及其来源证据是否同时存在。
func validCrossSectionalValueEvidence(value *string, evidence *CrossSectionalResearchDecimalEvidence) bool {
	return value != nil && strings.TrimSpace(*value) != "" &&
		evidence != nil && validDailyBarsCloseSeriesNonBlank(evidence.EvidenceKind) &&
		validDailyBarsCloseSeriesNonBlank(evidence.SourceToken)
}

// validCrossSectionalOptionalValueEvidence 允许可选字段缺失，但不允许只有数值或只有证据。
func validCrossSectionalOptionalValueEvidence(value *string, evidence *CrossSectionalResearchDecimalEvidence) bool {
	if value == nil {
		return evidence == nil
	}
	return validCrossSectionalValueEvidence(value, evidence)
}

func validCrossSectionalAdjustmentAlgorithm(basis AdjustmentBasis, version string, hasEvidence bool) bool {
	if basis == AdjustmentNone {
		return version == "none"
	}
	if !hasEvidence {
		return version == ""
	}
	return version == "" || validDailyBarsCloseSeriesNonBlank(version)
}

func hasCrossSectionalFeatureBars(securities []CrossSectionalResearchSecurity) bool {
	for _, security := range securities {
		if len(security.FeatureBars) > 0 {
			return true
		}
	}
	return false
}

func hasCrossSectionalOutcomeBars(securities []CrossSectionalResearchSecurity) bool {
	for _, security := range securities {
		if len(security.OutcomeBars) > 0 || security.OutcomeBaseClose != nil {
			return true
		}
	}
	return false
}

func containsCrossSectionalTradingDate(dates []string, target string) bool {
	index := sort.SearchStrings(dates, target)
	return index < len(dates) && dates[index] == target
}

// CrossSectionalResearchSnapshot 绑定 Payload 与内容指纹，供 Manifest 和仓储使用。
type CrossSectionalResearchSnapshot struct {
	Manifest           CrossSectionalResearchManifest
	Payload            CrossSectionalResearchPayload
	PayloadFingerprint string
}

func FingerprintCrossSectionalResearchPayload(payload CrossSectionalResearchPayload) (string, error) {
	if err := payload.Validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	canonical, err := jcs.Transform(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func validCrossSectionalSourceSet(sources []CrossSectionalResearchSource) ([]CrossSectionalResearchSource, error) {
	if len(sources) == 0 {
		return nil, errors.New("cross-sectional snapshot requires source evidence")
	}
	out := append([]CrossSectionalResearchSource(nil), sources...)
	sort.Slice(out, func(i, j int) bool { return out[i].SourceRef < out[j].SourceRef })
	for i, source := range out {
		if !validDailyBarsCloseSeriesNonBlank(source.SourceRef) ||
			i > 0 && out[i-1].SourceRef == source.SourceRef ||
			(source.SourceKind == "provider" && (!validDailyBarsCloseSeriesNonBlank(source.ProviderInterfaceVersion) || source.SourceVersion != "")) ||
			(source.SourceKind == "user_input" && (!validDailyBarsCloseSeriesNonBlank(source.SourceVersion) || source.ProviderInterfaceVersion != "")) ||
			(source.SourceKind != "provider" && source.SourceKind != "user_input") {
			return nil, errors.New("cross-sectional source references must be non-empty and unique")
		}
	}
	return out, nil
}

// CrossSectionalResearchSource 明确区分 Provider 来源与调用方显式输入来源。
type CrossSectionalResearchSource struct {
	SourceRef                string `json:"source_ref"`
	SourceKind               string `json:"source_kind"`
	SourceVersion            string `json:"source_version,omitempty"`
	ProviderInterfaceVersion string `json:"provider_interface_version,omitempty"`
}

// CrossSectionalResearchManifest 固定快照调用方、用途、决策时间与实际来源。
type CrossSectionalResearchManifest struct {
	SchemaVersion       string                         `json:"schema_version"`
	SnapshotRef         string                         `json:"snapshot_ref"`
	ManifestFingerprint string                         `json:"manifest_fingerprint"`
	CallerRef           string                         `json:"caller_ref"`
	PurposeCode         string                         `json:"purpose_code"`
	DecisionDate        string                         `json:"decision_date"`
	DecisionAsOf        string                         `json:"decision_as_of"`
	ResearchSystemAsOf  string                         `json:"research_system_as_of"`
	Sources             []CrossSectionalResearchSource `json:"sources"`
}

type crossSectionalManifestFingerprintInput struct {
	SchemaVersion      string                         `json:"schema_version"`
	CallerRef          string                         `json:"caller_ref"`
	PurposeCode        string                         `json:"purpose_code"`
	DecisionDate       string                         `json:"decision_date"`
	DecisionAsOf       string                         `json:"decision_as_of"`
	ResearchSystemAsOf string                         `json:"research_system_as_of"`
	Sources            []CrossSectionalResearchSource `json:"sources"`
}

// BuildCrossSectionalResearchSnapshot 为 Data Payload 生成内容指纹和不可变引用。
func BuildCrossSectionalResearchSnapshot(payload CrossSectionalResearchPayload, sources []CrossSectionalResearchSource, callerRef, purpose string) (CrossSectionalResearchSnapshot, error) {
	if err := payload.Validate(); err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	if !validDailyBarsCloseSeriesNonBlank(callerRef) || !validDailyBarsCloseSeriesPurpose(purpose) {
		return CrossSectionalResearchSnapshot{}, errors.New("cross-sectional snapshot caller or purpose is invalid")
	}
	canonicalSources, err := validCrossSectionalSourceSet(sources)
	if err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	payloadFingerprint, err := FingerprintCrossSectionalResearchPayload(payload)
	if err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	manifest := CrossSectionalResearchManifest{
		SchemaVersion:      "1.0.0",
		CallerRef:          callerRef,
		PurposeCode:        purpose,
		DecisionDate:       payload.DecisionDate,
		DecisionAsOf:       payload.DecisionAsOf,
		ResearchSystemAsOf: payload.ResearchSystemAsOf,
		Sources:            canonicalSources,
	}
	manifestFingerprint, err := fingerprintCrossSectionalManifest(manifest)
	if err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	refInput, err := json.Marshal(struct {
		ManifestFingerprint string `json:"manifest_fingerprint"`
		PayloadFingerprint  string `json:"payload_fingerprint"`
	}{manifestFingerprint, payloadFingerprint})
	if err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	canonicalRef, err := jcs.Transform(refInput)
	if err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	refSum := sha256.Sum256(canonicalRef)
	manifest.ManifestFingerprint = manifestFingerprint
	manifest.SnapshotRef = dailyBarsCloseSeriesSnapshotRefPrefix + hex.EncodeToString(refSum[:])
	snapshot := CrossSectionalResearchSnapshot{Manifest: manifest, Payload: payload, PayloadFingerprint: payloadFingerprint}
	if err := snapshot.Verify(); err != nil {
		return CrossSectionalResearchSnapshot{}, err
	}
	return snapshot, nil
}

// Verify 重新计算 Payload、Manifest 和 SnapshotRef 指纹，防止快照内容被替换。
func (s CrossSectionalResearchSnapshot) Verify() error {
	if err := s.Payload.Validate(); err != nil {
		return err
	}
	m := s.Manifest
	if m.SchemaVersion != "1.0.0" || !validDailyBarsCloseSeriesNonBlank(m.CallerRef) ||
		!validDailyBarsCloseSeriesPurpose(m.PurposeCode) || m.DecisionDate != s.Payload.DecisionDate ||
		m.DecisionAsOf != s.Payload.DecisionAsOf || m.ResearchSystemAsOf != s.Payload.ResearchSystemAsOf {
		return errors.New("cross-sectional snapshot manifest binding is invalid")
	}
	sources, err := validCrossSectionalSourceSet(m.Sources)
	if err != nil || len(sources) != len(m.Sources) {
		return errors.New("cross-sectional snapshot manifest sources are invalid")
	}
	left, marshalLeftErr := json.Marshal(sources)
	right, marshalRightErr := json.Marshal(m.Sources)
	if marshalLeftErr != nil || marshalRightErr != nil || !bytes.Equal(left, right) {
		return errors.New("cross-sectional snapshot manifest sources are not canonically ordered")
	}
	if err := validateCrossSectionalSourceBinding(s.Payload, m.Sources); err != nil {
		return err
	}
	payloadFingerprint, err := FingerprintCrossSectionalResearchPayload(s.Payload)
	if err != nil || payloadFingerprint != s.PayloadFingerprint {
		return errors.New("cross-sectional snapshot payload fingerprint mismatch")
	}
	manifestFingerprint, err := fingerprintCrossSectionalManifest(m)
	if err != nil || manifestFingerprint != m.ManifestFingerprint {
		return errors.New("cross-sectional snapshot manifest fingerprint mismatch")
	}
	refInput, err := json.Marshal(struct {
		ManifestFingerprint string `json:"manifest_fingerprint"`
		PayloadFingerprint  string `json:"payload_fingerprint"`
	}{manifestFingerprint, payloadFingerprint})
	if err != nil {
		return err
	}
	canonicalRef, err := jcs.Transform(refInput)
	if err != nil {
		return err
	}
	refSum := sha256.Sum256(canonicalRef)
	if m.SnapshotRef != dailyBarsCloseSeriesSnapshotRefPrefix+hex.EncodeToString(refSum[:]) {
		return errors.New("cross-sectional snapshot reference mismatch")
	}
	return nil
}

func validateCrossSectionalSourceBinding(payload CrossSectionalResearchPayload, sources []CrossSectionalResearchSource) error {
	declared := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		declared[source.SourceRef] = struct{}{}
	}
	used := make(map[string]struct{}, len(declared))
	add := func(sourceRef string) error {
		if _, ok := declared[sourceRef]; !ok {
			return fmt.Errorf("cross-sectional source %q is not declared by the manifest", sourceRef)
		}
		used[sourceRef] = struct{}{}
		return nil
	}
	for _, security := range payload.Securities {
		if err := add(security.Membership.SourceRef); err != nil {
			return err
		}
		if security.Membership.IdentitySourceRef != "" {
			if err := add(security.Membership.IdentitySourceRef); err != nil {
				return err
			}
		}
		if security.OutcomeBaseClose != nil {
			if err := add(security.OutcomeBaseSourceRef); err != nil {
				return err
			}
		}
		for _, bar := range security.FeatureBars {
			if err := add(bar.SourceRef); err != nil {
				return err
			}
		}
		for _, bar := range security.OutcomeBars {
			if err := add(bar.SourceRef); err != nil {
				return err
			}
		}
	}
	if len(used) != len(declared) {
		return errors.New("cross-sectional manifest declares a source unused by the payload")
	}
	return nil
}

func fingerprintCrossSectionalManifest(m CrossSectionalResearchManifest) (string, error) {
	input := crossSectionalManifestFingerprintInput{
		SchemaVersion:      m.SchemaVersion,
		CallerRef:          m.CallerRef,
		PurposeCode:        m.PurposeCode,
		DecisionDate:       m.DecisionDate,
		DecisionAsOf:       m.DecisionAsOf,
		ResearchSystemAsOf: m.ResearchSystemAsOf,
		Sources:            m.Sources,
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	canonical, err := jcs.Transform(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
