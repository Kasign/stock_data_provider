package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/gowebpki/jcs"
)

const (
	DailyBarsBacktestManifestSchemaVersion = "2.0.0"
	dailyBarsBacktestSnapshotRefPrefix     = "data_snapshot:sha256:"
)

// DailyBarsBacktestManifest 将输入内容、调用身份、用途和 PIT 时点绑定。
type DailyBarsBacktestManifest struct {
	SchemaVersion       string                    `json:"schema_version"`
	SnapshotRef         string                    `json:"snapshot_ref"`
	ManifestFingerprint string                    `json:"manifest_fingerprint"`
	CallerRef           string                    `json:"caller_ref"`
	PurposeCode         string                    `json:"purpose_code"`
	Symbol              string                    `json:"symbol"`
	StartDate           string                    `json:"start_date"`
	EndDate             string                    `json:"end_date"`
	AdjustmentBasis     AdjustmentBasis           `json:"adjustment_basis"`
	SystemAsOf          string                    `json:"system_as_of"`
	Sources             []DailyBarsBacktestSource `json:"sources"`
}

// DailyBarsBacktestSnapshot 是完整 OHLC 日线不可变快照。
type DailyBarsBacktestSnapshot struct {
	Manifest           DailyBarsBacktestManifest
	PayloadFingerprint string
	Payload            DailyBarsBacktestPayload
}
type backtestManifestFingerprintInput struct {
	SchemaVersion   string                    `json:"schema_version"`
	CallerRef       string                    `json:"caller_ref"`
	PurposeCode     string                    `json:"purpose_code"`
	Symbol          string                    `json:"symbol"`
	StartDate       string                    `json:"start_date"`
	EndDate         string                    `json:"end_date"`
	AdjustmentBasis AdjustmentBasis           `json:"adjustment_basis"`
	SystemAsOf      string                    `json:"system_as_of"`
	Sources         []DailyBarsBacktestSource `json:"sources"`
}
type backtestSnapshotRefInput struct {
	ManifestFingerprint string `json:"manifest_fingerprint"`
	PayloadFingerprint  string `json:"payload_fingerprint"`
}

// BuildDailyBarsBacktestSnapshot 使用可信调用方生成独立指纹和内容寻址引用。
func BuildDailyBarsBacktestSnapshot(input DailyBarsBacktestInput, callerRef, purpose string) (DailyBarsBacktestSnapshot, error) {
	if !validDailyBarsCloseSeriesNonBlank(callerRef) || !validDailyBarsCloseSeriesPurpose(purpose) || input.SystemAsOf.IsZero() {
		return DailyBarsBacktestSnapshot{}, errors.New("daily-bars backtest caller, purpose or system_as_of is invalid")
	}
	payload, err := cloneDailyBarsBacktestPayload(input.Payload)
	if err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	sources, err := canonicalBacktestSources(input.Sources)
	if err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	if err = validateBacktestPayload(payload); err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	if err = validateBacktestSourceBinding(payload, sources); err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	m := DailyBarsBacktestManifest{SchemaVersion: DailyBarsBacktestManifestSchemaVersion, CallerRef: callerRef, PurposeCode: purpose,
		Symbol: payload.Symbol, StartDate: payload.StartDate, EndDate: payload.EndDate, AdjustmentBasis: payload.AdjustmentBasis,
		SystemAsOf: input.SystemAsOf.UTC().Format(time.RFC3339Nano), Sources: sources}
	pf, err := backtestPayloadFingerprint(payload)
	if err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	mf, err := backtestManifestFingerprint(m)
	if err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	ref, err := backtestSnapshotRef(mf, pf)
	if err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	m.ManifestFingerprint, m.SnapshotRef = mf, ref
	result := DailyBarsBacktestSnapshot{Manifest: m, PayloadFingerprint: pf, Payload: payload}
	if err := result.Verify(); err != nil {
		return DailyBarsBacktestSnapshot{}, err
	}
	return result, nil
}

// Verify 在持久化读取后重算三层指纹，防止内容或身份被修改。
func (s DailyBarsBacktestSnapshot) Verify() error {
	m := s.Manifest
	if m.SchemaVersion != DailyBarsBacktestManifestSchemaVersion || !validDailyBarsCloseSeriesNonBlank(m.CallerRef) ||
		!validDailyBarsCloseSeriesPurpose(m.PurposeCode) || !validCanonicalCloseSeriesUTC(m.SystemAsOf) ||
		m.Symbol != s.Payload.Symbol || m.StartDate != s.Payload.StartDate || m.EndDate != s.Payload.EndDate ||
		m.AdjustmentBasis != s.Payload.AdjustmentBasis {
		return errors.New("daily-bars backtest manifest identity is invalid")
	}
	if err := validateBacktestPayload(s.Payload); err != nil {
		return err
	}
	sources, err := canonicalBacktestSources(m.Sources)
	if err != nil {
		return err
	}
	if !equalBacktestSources(sources, m.Sources) {
		return errors.New("daily-bars backtest sources are not canonically sorted")
	}
	if err := validateBacktestSourceBinding(s.Payload, m.Sources); err != nil {
		return err
	}
	pf, err := backtestPayloadFingerprint(s.Payload)
	if err != nil {
		return err
	}
	if !isDailyBarsCloseSeriesFingerprint(s.PayloadFingerprint) || pf != s.PayloadFingerprint {
		return errors.New("daily-bars backtest payload fingerprint mismatch")
	}
	mf, err := backtestManifestFingerprint(m)
	if err != nil {
		return err
	}
	if !isDailyBarsCloseSeriesFingerprint(m.ManifestFingerprint) || mf != m.ManifestFingerprint {
		return errors.New("daily-bars backtest manifest fingerprint mismatch")
	}
	ref, err := backtestSnapshotRef(mf, pf)
	if err != nil {
		return err
	}
	if ref != m.SnapshotRef {
		return errors.New("daily-bars backtest snapshot reference mismatch")
	}
	return nil
}

func validateBacktestPayload(p DailyBarsBacktestPayload) error {
	if p.SchemaVersion != DailyBarsBacktestPayloadSchemaVersion || p.PayloadKind != DailyBarsBacktestPayloadKind ||
		!validDailyBarsCloseSeriesNonBlank(p.Symbol) || p.Interval != "1d" || !validCloseSeriesDate(p.StartDate) ||
		!validCloseSeriesDate(p.EndDate) || p.StartDate > p.EndDate || p.AdjustmentBasis != AdjustmentNone ||
		!validDailyBarsCloseSeriesNonBlank(p.TradingCalendarRef) || (p.QualityStatus != QualityValid && p.QualityStatus != QualityDegraded) {
		return errors.New("daily-bars backtest payload identity or quality is invalid")
	}
	c := p.CoverageEvidence
	if (c.CalendarQualityStatus != QualityValid && c.CalendarQualityStatus != QualityDegraded) || c.CoverageBasis == "" ||
		c.ExpectedTradingDays <= 0 || c.RequestedLimit <= 0 || c.RequestedLimit > 1000 || c.MinimumRequiredBars <= 0 || c.MinimumRequiredBars > c.RequestedLimit ||
		len(p.Bars) == 0 || len(p.Bars)+len(p.ExcludedBars) > c.RequestedLimit {
		return errors.New("daily-bars backtest coverage is insufficient")
	}
	if _, err := canonicalDailyBarsCloseSeriesStringSet(p.Warnings); err != nil {
		return err
	}
	if _, err := canonicalDailyBarsCloseSeriesStringSet(c.Warnings); err != nil {
		return err
	}
	if len(p.ExcludedBars) > 0 && p.QualityStatus != QualityDegraded {
		return errors.New("backtest payload with excluded bars must be degraded")
	}
	for i, excluded := range p.ExcludedBars {
		if excluded.Reason == "" || (excluded.TradeDate != "" && !validCloseSeriesDate(excluded.TradeDate)) {
			return fmt.Errorf("excluded backtest bar %d has invalid date or reason", i)
		}
	}
	needsDegraded := !c.CoverageSufficient || c.CalendarQualityStatus == QualityDegraded || len(p.ExcludedBars) > 0
	for _, b := range p.Bars {
		if b.QualityStatus == QualityDegraded {
			needsDegraded = true
		}
	}
	if needsDegraded && p.QualityStatus != QualityDegraded {
		return errors.New("backtest payload quality must reflect degraded input evidence")
	}
	previous := ""
	for i, b := range p.Bars {
		if !validCloseSeriesDate(b.TradeDate) || b.TradeDate < p.StartDate || b.TradeDate > p.EndDate || (previous != "" && b.TradeDate <= previous) {
			return fmt.Errorf("backtest bar %d trade date is invalid or unordered", i)
		}
		previous = b.TradeDate
		if (b.QualityStatus != QualityValid && b.QualityStatus != QualityDegraded) || !validDailyBarsCloseSeriesNonBlank(b.SourceRef) ||
			!validDailyBarsCloseSeriesNonBlank(b.SourceVersion) || !validDailyBarsCloseSeriesNonBlank(b.NormalizationVersion) {
			return fmt.Errorf("backtest bar %d source or quality metadata is invalid", i)
		}
		for _, ts := range []*string{b.FetchedAt, b.NormalizedAt, b.RecordedAt, b.SystemObservedAt} {
			if ts != nil && !validCanonicalCloseSeriesUTC(*ts) {
				return fmt.Errorf("backtest bar %d timestamp is invalid", i)
			}
		}
		if _, err := canonicalDailyBarsCloseSeriesStringSet(b.QualityReasons); err != nil {
			return err
		}
		values := []struct {
			name, value string
			evidence    DailyBarsBacktestDecimalEvidence
		}{
			{"open", b.Open, b.OpenEvidence}, {"high", b.High, b.HighEvidence}, {"low", b.Low, b.LowEvidence}, {"close", b.Close, b.CloseEvidence},
		}
		for _, v := range values {
			e := v.evidence
			_, err := validateBacktestDecimalEvidence(b.SourceRef, v.value, &DailyBarDecimalEvidence{EvidenceKind: e.EvidenceKind,
				SourceToken: e.SourceToken, SourceFractionDigits: e.SourceFractionDigits, ProtocolScale: e.ProtocolScale,
				UnitConversionFactor: e.UnitConversionFactor}, true)
			if err != nil {
				return fmt.Errorf("backtest bar %d %s evidence: %w", i, v.name, err)
			}
		}
		if err := validateBacktestOHLC(b.Open, b.High, b.Low, b.Close); err != nil {
			return fmt.Errorf("backtest bar %d: %w", i, err)
		}
		optional := []struct {
			name     string
			value    *string
			evidence *DailyBarsBacktestDecimalEvidence
		}{
			{"volume", b.RawVolume, b.RawVolumeEvidence}, {"amount", b.RawAmount, b.RawAmountEvidence}, {"amount_cny", b.AmountCNY, b.AmountCNYEvidence},
		}
		for _, v := range optional {
			if v.value == nil {
				if v.evidence != nil {
					return fmt.Errorf("backtest bar %d %s evidence has no value", i, v.name)
				}
				continue
			}
			if v.evidence == nil {
				return fmt.Errorf("backtest bar %d %s value has no evidence", i, v.name)
			}
			e := v.evidence
			_, err := validateBacktestDecimalEvidence(b.SourceRef, *v.value, &DailyBarDecimalEvidence{EvidenceKind: e.EvidenceKind,
				SourceToken: e.SourceToken, SourceFractionDigits: e.SourceFractionDigits, ProtocolScale: e.ProtocolScale,
				UnitConversionFactor: e.UnitConversionFactor}, false)
			if err != nil {
				return fmt.Errorf("backtest bar %d %s evidence: %w", i, v.name, err)
			}
		}
		if b.RawVolume == nil && b.RawVolumeUnit != "" {
			return fmt.Errorf("backtest bar %d volume unit has no value", i)
		}
		if b.RawAmount == nil && (b.RawAmountUnit != "" || b.RawAmountField != "") {
			return fmt.Errorf("backtest bar %d amount metadata has no value", i)
		}
	}
	return nil
}
func canonicalBacktestSources(in []DailyBarsBacktestSource) ([]DailyBarsBacktestSource, error) {
	if len(in) == 0 {
		return nil, errors.New("backtest manifest requires source versions")
	}
	out := append([]DailyBarsBacktestSource(nil), in...)
	for i, s := range out {
		if !validDailyBarsCloseSeriesNonBlank(s.SourceRef) ||
			(s.SourceVersion != nil && !validDailyBarsCloseSeriesNonBlank(*s.SourceVersion)) ||
			!validDailyBarsCloseSeriesNonBlank(s.ProviderInterfaceVersion) {
			return nil, fmt.Errorf("backtest source %d is invalid", i)
		}
		out[i].SourceVersion = cloneDailyBarsCloseSeriesString(s.SourceVersion)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SourceRef < out[j].SourceRef })
	for i := 1; i < len(out); i++ {
		if out[i-1].SourceRef == out[i].SourceRef {
			return nil, errors.New("backtest sources must be unique")
		}
	}
	return out, nil
}
func validateBacktestSourceBinding(p DailyBarsBacktestPayload, sources []DailyBarsBacktestSource) error {
	declared := make(map[string]string, len(sources))
	used := make(map[string]bool, len(sources))
	for _, s := range sources {
		declared[s.SourceRef] = s.ProviderInterfaceVersion
	}
	for i, b := range p.Bars {
		v, ok := declared[b.SourceRef]
		if !ok || v != b.SourceVersion {
			return fmt.Errorf("backtest bar %d source version is not bound by manifest", i)
		}
		used[b.SourceRef] = true
	}
	for _, s := range sources {
		if !used[s.SourceRef] {
			return fmt.Errorf("backtest manifest source %q is unused", s.SourceRef)
		}
	}
	return nil
}
func equalBacktestSources(a, b []DailyBarsBacktestSource) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].SourceRef != b[i].SourceRef || a[i].ProviderInterfaceVersion != b[i].ProviderInterfaceVersion {
			return false
		}
		if a[i].SourceVersion == nil || b[i].SourceVersion == nil {
			if a[i].SourceVersion != nil || b[i].SourceVersion != nil {
				return false
			}
		} else if *a[i].SourceVersion != *b[i].SourceVersion {
			return false
		}
	}
	return true
}
func cloneDailyBarsBacktestPayload(p DailyBarsBacktestPayload) (DailyBarsBacktestPayload, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return DailyBarsBacktestPayload{}, err
	}
	var out DailyBarsBacktestPayload
	if err = json.Unmarshal(raw, &out); err != nil {
		return DailyBarsBacktestPayload{}, err
	}
	return out, nil
}
func backtestPayloadFingerprint(p DailyBarsBacktestPayload) (string, error) {
	raw, err := json.Marshal(p)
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
func backtestManifestFingerprint(m DailyBarsBacktestManifest) (string, error) {
	raw, err := json.Marshal(backtestManifestFingerprintInput{m.SchemaVersion, m.CallerRef, m.PurposeCode, m.Symbol, m.StartDate, m.EndDate, m.AdjustmentBasis, m.SystemAsOf, m.Sources})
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
func backtestSnapshotRef(manifest, payload string) (string, error) {
	if !isDailyBarsCloseSeriesFingerprint(manifest) || !isDailyBarsCloseSeriesFingerprint(payload) {
		return "", errors.New("backtest fingerprints must be SHA-256 hex")
	}
	raw, err := json.Marshal(backtestSnapshotRefInput{manifest, payload})
	if err != nil {
		return "", err
	}
	canonical, err := jcs.Transform(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return dailyBarsBacktestSnapshotRefPrefix + hex.EncodeToString(sum[:]), nil
}
