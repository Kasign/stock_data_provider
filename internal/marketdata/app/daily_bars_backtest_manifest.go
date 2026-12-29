package app

import (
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
	if p.SchemaVersion != DailyBarsBacktestPayloadSchemaVersion ||
		p.PayloadKind != DailyBarsBacktestPayloadKind ||
		!validDailyBarsCloseSeriesNonBlank(p.Symbol) || p.Interval != "1d" || !validCloseSeriesDate(p.StartDate) ||
		!validCloseSeriesDate(p.EndDate) || p.StartDate > p.EndDate || p.AdjustmentBasis != AdjustmentNone ||
		!validDailyBarsCloseSeriesNonBlank(p.TradingCalendarRef) || (p.QualityStatus != QualityValid && p.QualityStatus != QualityDegraded) {
		return errors.New("daily-bars backtest payload identity or quality is invalid")
	}
	c := p.CoverageEvidence
	missingTradingDayCount := 0
	for _, excluded := range p.ExcludedBars {
		if excluded.Reason == "missing_trading_day_bar_absent" {
			missingTradingDayCount++
		}
	}
	if !isBacktestQualityReported(c.CalendarQualityStatus) || c.CoverageBasis == "" ||
		c.ExpectedTradingDays <= 0 || c.RequestedLimit <= 0 || c.RequestedLimit > 1000 || c.MinimumRequiredBars <= 0 || c.MinimumRequiredBars > c.RequestedLimit ||
		len(p.Bars) == 0 || len(p.Bars)+len(p.ExcludedBars)-missingTradingDayCount > c.RequestedLimit {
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
	if err := validateBacktestWarmup(p); err != nil {
		return err
	}
	for i, excluded := range p.ExcludedBars {
		if excluded.Reason == "" || (excluded.TradeDate != "" && !validCloseSeriesDate(excluded.TradeDate)) ||
			(excluded.Reason == "missing_trading_day_bar_absent" && (excluded.TradeDate == "" || excluded.SourceRef != "")) {
			return fmt.Errorf("excluded backtest bar %d has invalid date or reason", i)
		}
	}
	needsDegraded := !c.CoverageSufficient || c.CalendarQualityStatus != QualityValid || len(p.ExcludedBars) > 0
	for _, b := range p.Bars {
		if b.QualityStatus != QualityValid {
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
		if !isBacktestQualityUsable(b.QualityStatus) || !validDailyBarsCloseSeriesNonBlank(b.SourceRef) ||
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

func allBacktestWarmupBarsMatchDates(bars []DailyBarsBacktestBar, tradingDates map[string]bool) bool {
	for _, bar := range bars {
		if !tradingDates[bar.TradeDate] {
			return false
		}
	}
	return true
}

func allBacktestWarmupBarsValid(bars []DailyBarsBacktestBar) bool {
	for _, bar := range bars {
		if bar.QualityStatus != QualityValid {
			return false
		}
	}
	return true
}

func validateBacktestWarmup(p DailyBarsBacktestPayload) error {
	w := p.Warmup
	if w.Status != "unavailable" && w.Status != "insufficient" && w.Status != "degraded" && w.Status != "available" {
		return errors.New("backtest warm-up status is invalid")
	}
	if w.TradingDates == nil || w.CalendarQualityReasons == nil || w.Sources == nil ||
		w.Bars == nil || w.ExcludedBars == nil || w.Warnings == nil || w.CoverageEvidence.Warnings == nil {
		return errors.New("backtest warm-up evidence collections must be present")
	}
	if w.Status == "unavailable" {
		if len(w.Bars) != 0 || len(w.TradingDates) != 0 || len(w.Sources) != 0 ||
			w.StartDate != "" || w.EndDate != "" || w.TradingCalendarRef != "" || w.CoverageTradingCalendarRef != "" {
			return errors.New("unavailable backtest warm-up must not contain partial data")
		}
		return nil
	}
	if !validCloseSeriesDate(w.StartDate) || !validCloseSeriesDate(w.EndDate) ||
		w.StartDate > w.EndDate || len(p.Bars) == 0 || w.EndDate >= p.Bars[0].TradeDate ||
		!validDailyBarsCloseSeriesNonBlank(w.TradingCalendarRef) ||
		(len(w.Bars) > 0 && !validDailyBarsCloseSeriesNonBlank(w.CoverageTradingCalendarRef)) ||
		!isBacktestQualityReported(w.CalendarQualityStatus) ||
		len(w.TradingDates) == 0 || len(w.TradingDates) > 20 ||
		len(w.Bars)+len(w.ExcludedBars) > 20 ||
		w.CoverageEvidence.RequestedLimit != len(w.TradingDates) ||
		w.CoverageEvidence.ExpectedTradingDays < 0 ||
		w.CoverageEvidence.MinimumRequiredBars < 0 ||
		(w.Status != "insufficient" && (w.CoverageEvidence.ExpectedTradingDays == 0 ||
			w.CoverageEvidence.MinimumRequiredBars == 0)) ||
		strings.TrimSpace(w.CoverageEvidence.CoverageBasis) == "" {
		return errors.New("backtest warm-up range or coverage evidence is invalid")
	}
	previous := ""
	for _, date := range w.TradingDates {
		if !validCloseSeriesDate(date) || date < w.StartDate || date > w.EndDate ||
			date >= p.Bars[0].TradeDate || (previous != "" && date <= previous) {
			return errors.New("backtest warm-up trading dates are invalid or unordered")
		}
		previous = date
	}
	if w.StartDate != w.TradingDates[0] || w.EndDate != w.TradingDates[len(w.TradingDates)-1] {
		return errors.New("backtest warm-up range does not match its selected trading dates")
	}
	if len(w.Bars) == 0 && w.Status != "insufficient" && w.Status != "degraded" {
		return errors.New("backtest warm-up without usable bars must be marked insufficient")
	}
	declared := make(map[string]string, len(w.Sources))
	previousSource := ""
	for _, source := range w.Sources {
		if !validDailyBarsCloseSeriesNonBlank(source.SourceRef) ||
			!validDailyBarsCloseSeriesNonBlank(source.ProviderInterfaceVersion) ||
			(previousSource != "" && source.SourceRef <= previousSource) {
			return errors.New("backtest warm-up sources must be valid, unique and sorted")
		}
		declared[source.SourceRef] = source.ProviderInterfaceVersion
		previousSource = source.SourceRef
	}
	tradingDateSet := make(map[string]bool, len(w.TradingDates))
	for _, date := range w.TradingDates {
		tradingDateSet[date] = true
	}
	used := make(map[string]bool, len(w.Sources))
	previous = ""
	for index, bar := range w.Bars {
		if !validCloseSeriesDate(bar.TradeDate) || bar.TradeDate < w.StartDate || bar.TradeDate > w.EndDate ||
			bar.TradeDate >= p.Bars[0].TradeDate ||
			(previous != "" && bar.TradeDate <= previous) {
			return fmt.Errorf("backtest warm-up bar %d date is invalid or unordered", index)
		}
		version, ok := declared[bar.SourceRef]
		if !ok || version != bar.SourceVersion ||
			!isBacktestQualityUsable(bar.QualityStatus) ||
			!validDailyBarsCloseSeriesNonBlank(bar.NormalizationVersion) {
			return fmt.Errorf("backtest warm-up bar %d source or quality metadata is invalid", index)
		}
		for _, value := range []struct {
			value    string
			evidence DailyBarsBacktestDecimalEvidence
		}{{bar.Open, bar.OpenEvidence}, {bar.High, bar.HighEvidence}, {bar.Low, bar.LowEvidence}, {bar.Close, bar.CloseEvidence}} {
			e := value.evidence
			if _, err := validateBacktestDecimalEvidence(bar.SourceRef, value.value, &DailyBarDecimalEvidence{
				EvidenceKind: e.EvidenceKind, SourceToken: e.SourceToken, SourceFractionDigits: e.SourceFractionDigits,
				ProtocolScale: e.ProtocolScale, UnitConversionFactor: e.UnitConversionFactor,
			}, true); err != nil {
				return fmt.Errorf("backtest warm-up bar %d price evidence: %w", index, err)
			}
		}
		if err := validateBacktestOHLC(bar.Open, bar.High, bar.Low, bar.Close); err != nil {
			return fmt.Errorf("backtest warm-up bar %d: %w", index, err)
		}
		used[bar.SourceRef] = true
		previous = bar.TradeDate
	}
	for _, excluded := range w.ExcludedBars {
		if excluded.Reason == "" || (excluded.TradeDate != "" &&
			(!validCloseSeriesDate(excluded.TradeDate) || !tradingDateSet[excluded.TradeDate])) {
			return errors.New("backtest warm-up excluded-bar evidence is invalid")
		}
	}
	for _, source := range w.Sources {
		if !used[source.SourceRef] {
			return fmt.Errorf("backtest warm-up source %q is unused", source.SourceRef)
		}
	}
	if w.Status == "available" && (len(w.Bars) != len(w.TradingDates) ||
		len(w.ExcludedBars) != 0 || w.CoverageEvidence.ExpectedTradingDays != len(w.TradingDates) ||
		len(w.Bars) == 0 || !allBacktestWarmupBarsValid(w.Bars) ||
		!allBacktestWarmupBarsMatchDates(w.Bars, tradingDateSet) ||
		!w.CoverageEvidence.CoverageSufficient || w.CalendarQualityStatus != QualityValid ||
		w.CoverageEvidence.CalendarQualityStatus != QualityValid ||
		!validDailyBarsCloseSeriesNonBlank(w.CoverageTradingCalendarRef)) {
		return errors.New("available backtest warm-up must have complete valid coverage")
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
