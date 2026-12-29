package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// DailyBarsBacktestPayloadKind 与 SMA Close Series 分开，明确这是完整日线输入。
const (
	DailyBarsBacktestPayloadSchemaVersion = "3.0.0"
	DailyBarsBacktestPayloadKind          = "daily_bars_backtest"
)

// DailyBarsBacktestDecimalEvidence 保存精确值对应的原始来源证据。
type DailyBarsBacktestDecimalEvidence struct {
	EvidenceKind         string `json:"evidence_kind"`
	SourceToken          string `json:"source_token"`
	SourceFractionDigits *int   `json:"source_fraction_digits,omitempty"`
	ProtocolScale        *int   `json:"protocol_scale,omitempty"`
	UnitConversionFactor string `json:"unit_conversion_factor,omitempty"`
}

// DailyBarsBacktestCoverage 保存 V2 Reader 同次读取返回的覆盖证据。
type DailyBarsBacktestCoverage struct {
	CalendarQualityStatus QualityStatus `json:"calendar_quality_status"`
	ExpectedTradingDays   int           `json:"expected_trading_days"`
	RequestedLimit        int           `json:"requested_limit"`
	MinimumRequiredBars   int           `json:"minimum_required_bars"`
	CoverageBasis         string        `json:"coverage_basis"`
	CoverageSufficient    bool          `json:"coverage_sufficient"`
	Warnings              []string      `json:"warnings"`
}

// DailyBarsBacktestBar 是单条完整日线。成交量/成交额为可选字段，缺失时保持 nil。
type DailyBarsBacktestBar struct {
	TradeDate string `json:"trade_date"`
	Open      string `json:"open"`
	High      string `json:"high"`
	Low       string `json:"low"`
	Close     string `json:"close"`

	OpenEvidence  DailyBarsBacktestDecimalEvidence `json:"open_evidence"`
	HighEvidence  DailyBarsBacktestDecimalEvidence `json:"high_evidence"`
	LowEvidence   DailyBarsBacktestDecimalEvidence `json:"low_evidence"`
	CloseEvidence DailyBarsBacktestDecimalEvidence `json:"close_evidence"`

	RawVolume         *string                           `json:"raw_volume,omitempty"`
	RawVolumeUnit     string                            `json:"raw_volume_unit,omitempty"`
	RawVolumeEvidence *DailyBarsBacktestDecimalEvidence `json:"raw_volume_evidence,omitempty"`
	RawAmount         *string                           `json:"raw_amount,omitempty"`
	RawAmountUnit     string                            `json:"raw_amount_unit,omitempty"`
	RawAmountField    string                            `json:"raw_amount_field,omitempty"`
	RawAmountEvidence *DailyBarsBacktestDecimalEvidence `json:"raw_amount_evidence,omitempty"`
	AmountCNY         *string                           `json:"amount_cny,omitempty"`
	AmountCNYEvidence *DailyBarsBacktestDecimalEvidence `json:"amount_cny_evidence,omitempty"`
	VolumeUnit        string                            `json:"volume_unit,omitempty"`
	AmountUnit        string                            `json:"amount_unit,omitempty"`

	SourceRef            string        `json:"source_ref"`
	SourceVersion        string        `json:"source_version"`
	NormalizationVersion string        `json:"normalization_version"`
	FetchedAt            *string       `json:"fetched_at,omitempty"`
	NormalizedAt         *string       `json:"normalized_at,omitempty"`
	RecordedAt           *string       `json:"recorded_at,omitempty"`
	SystemObservedAt     *string       `json:"system_observed_at,omitempty"`
	QualityStatus        QualityStatus `json:"quality_status"`
	QualityReasons       []string      `json:"quality_reasons"`
}

// DailyBarsBacktestExcludedBar 记录未进入回测的日线及排除原因。
type DailyBarsBacktestExcludedBar struct {
	TradeDate string `json:"trade_date,omitempty"`
	SourceRef string `json:"source_ref,omitempty"`
	Reason    string `json:"reason"`
}

// DailyBarsBacktestWarmup 独立保存指标预热行情及其 PIT 来源、日历和覆盖证据。
type DailyBarsBacktestWarmup struct {
	Status                     string                         `json:"status"`
	StartDate                  string                         `json:"start_date,omitempty"`
	EndDate                    string                         `json:"end_date,omitempty"`
	TradingCalendarRef         string                         `json:"trading_calendar_ref,omitempty"`
	CoverageTradingCalendarRef string                         `json:"coverage_trading_calendar_ref,omitempty"`
	CalendarQualityStatus      QualityStatus                  `json:"calendar_quality_status"`
	CalendarQualityReasons     []string                       `json:"calendar_quality_reasons"`
	TradingDates               []string                       `json:"trading_dates"`
	CoverageEvidence           DailyBarsBacktestCoverage      `json:"coverage_evidence"`
	Sources                    []DailyBarsBacktestSource      `json:"sources"`
	Bars                       []DailyBarsBacktestBar         `json:"bars"`
	ExcludedBars               []DailyBarsBacktestExcludedBar `json:"excluded_bars"`
	Warnings                   []string                       `json:"warnings"`
}

// DailyBarsBacktestPayload 是单证券、日频、未复权的回测日线输入。
type DailyBarsBacktestPayload struct {
	SchemaVersion      string                         `json:"schema_version"`
	PayloadKind        string                         `json:"payload_kind"`
	Symbol             string                         `json:"symbol"`
	Interval           string                         `json:"interval"`
	StartDate          string                         `json:"start_date"`
	EndDate            string                         `json:"end_date"`
	AdjustmentBasis    AdjustmentBasis                `json:"adjustment_basis"`
	TradingCalendarRef string                         `json:"trading_calendar_ref"`
	QualityStatus      QualityStatus                  `json:"quality_status"`
	Warnings           []string                       `json:"warnings"`
	CoverageEvidence   DailyBarsBacktestCoverage      `json:"coverage_evidence"`
	Bars               []DailyBarsBacktestBar         `json:"bars"`
	ExcludedBars       []DailyBarsBacktestExcludedBar `json:"excluded_bars"`
	Warmup             DailyBarsBacktestWarmup        `json:"warmup"`
}

// MarshalJSON 保留 2.0.0 历史快照的原始字段集合，避免升级结构体后旧指纹失效。
func (p DailyBarsBacktestPayload) MarshalJSON() ([]byte, error) {
	type payloadAlias DailyBarsBacktestPayload
	var warmup *DailyBarsBacktestWarmup
	if p.SchemaVersion == DailyBarsBacktestPayloadSchemaVersion {
		copy := p.Warmup
		warmup = &copy
	}
	return json.Marshal(struct {
		payloadAlias
		Warmup *DailyBarsBacktestWarmup `json:"warmup,omitempty"`
	}{
		payloadAlias: payloadAlias(p),
		Warmup:       warmup,
	})
}

// DailyBarsBacktestSource 记录 Payload 实际使用的数据来源及协议版本。
type DailyBarsBacktestSource struct {
	SourceRef                string  `json:"source_ref"`
	SourceVersion            *string `json:"source_version"`
	ProviderInterfaceVersion string  `json:"provider_interface_version"`
}

// DailyBarsBacktestInput 是 Snapshot Builder 的输入；SystemAsOf 是 Run 的业务截止时间。
type DailyBarsBacktestInput struct {
	Payload    DailyBarsBacktestPayload
	Sources    []DailyBarsBacktestSource
	SystemAsOf time.Time
}

// BuildDailyBarsBacktestInput 将 Data V2 的同次读取结果转换为完整未复权日线输入。
// 精确值只从 ExactValues 读取；绝不使用 float64 回填缺失的十进制字段。
func BuildDailyBarsBacktestInput(query DailyBarsQuery, snapshot DailyBarsV2Snapshot) (DailyBarsBacktestInput, error) {
	if strings.TrimSpace(query.Symbol) == "" || query.Symbol != strings.TrimSpace(query.Symbol) {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest symbol must be canonical")
	}
	if !validCloseSeriesDate(query.StartDate) || !validCloseSeriesDate(query.EndDate) || query.StartDate > query.EndDate {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest requires a valid explicit date range")
	}
	if query.Limit <= 0 || query.Limit > 1000 || query.AdjustmentBasis != AdjustmentNone {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest requires a positive limit and unadjusted data")
	}
	if query.SystemObservedAtCutoff == nil || query.SystemObservedAtCutoff.IsZero() {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest requires an explicit PIT cutoff")
	}
	cutoff := query.SystemObservedAtCutoff.UTC()
	if snapshot.SystemObservedAtCutoff == nil || !snapshot.SystemObservedAtCutoff.Equal(cutoff) {
		return DailyBarsBacktestInput{}, errors.New("daily-bars V2 cutoff does not match the requested PIT cutoff")
	}
	if snapshot.Symbol != query.Symbol || snapshot.Interval != "1d" || snapshot.AdjustmentBasis != AdjustmentNone {
		return DailyBarsBacktestInput{}, errors.New("daily-bars V2 identity or adjustment basis does not match the request")
	}
	if snapshot.TradingCalendarRef == nil || strings.TrimSpace(*snapshot.TradingCalendarRef) == "" {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest requires the same-read trading calendar reference")
	}
	coverage := snapshot.CoverageEvidence
	if !isBacktestQualityReported(coverage.CalendarQualityStatus) ||
		strings.TrimSpace(coverage.CoverageBasis) == "" || coverage.ExpectedTradingDays <= 0 ||
		coverage.MinimumRequiredBars <= 0 || coverage.MinimumRequiredBars > query.Limit ||
		len(snapshot.Bars) == 0 || len(snapshot.Bars) > query.Limit {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest coverage evidence is insufficient or degraded")
	}
	if !isBacktestQualityReported(snapshot.QualityStatus) {
		return DailyBarsBacktestInput{}, fmt.Errorf("daily-bars backtest snapshot quality %q is not valid", snapshot.QualityStatus)
	}
	warnings, err := canonicalDailyBarsCloseSeriesStringSet(snapshot.Warnings)
	if err != nil {
		return DailyBarsBacktestInput{}, fmt.Errorf("daily-bars warnings: %w", err)
	}
	coverageWarnings, err := canonicalDailyBarsCloseSeriesStringSet(coverage.Warnings)
	if err != nil {
		return DailyBarsBacktestInput{}, fmt.Errorf("daily-bars coverage warnings: %w", err)
	}
	payload := DailyBarsBacktestPayload{
		SchemaVersion: DailyBarsBacktestPayloadSchemaVersion,
		PayloadKind:   DailyBarsBacktestPayloadKind,
		Symbol:        snapshot.Symbol, Interval: "1d",
		StartDate: query.StartDate, EndDate: query.EndDate,
		AdjustmentBasis: AdjustmentNone, TradingCalendarRef: strings.TrimSpace(*snapshot.TradingCalendarRef),
		QualityStatus: QualityValid, Warnings: warnings,
		CoverageEvidence: DailyBarsBacktestCoverage{
			CalendarQualityStatus: coverage.CalendarQualityStatus,
			ExpectedTradingDays:   coverage.ExpectedTradingDays, RequestedLimit: query.Limit,
			MinimumRequiredBars: coverage.MinimumRequiredBars, CoverageBasis: coverage.CoverageBasis,
			CoverageSufficient: coverage.CoverageSufficient, Warnings: coverageWarnings,
		},
		Bars:         make([]DailyBarsBacktestBar, 0, len(snapshot.Bars)),
		ExcludedBars: make([]DailyBarsBacktestExcludedBar, 0),
		Warmup: DailyBarsBacktestWarmup{
			Status: "unavailable", CalendarQualityStatus: QualityUnknown,
			CalendarQualityReasons: []string{}, TradingDates: []string{},
			CoverageEvidence: DailyBarsBacktestCoverage{CalendarQualityStatus: QualityUnknown, Warnings: []string{}},
			Sources:          []DailyBarsBacktestSource{}, Bars: []DailyBarsBacktestBar{},
			ExcludedBars: []DailyBarsBacktestExcludedBar{}, Warnings: []string{"warmup_not_requested"},
		},
	}
	if coverage.CalendarQualityStatus != QualityValid || !coverage.CoverageSufficient ||
		snapshot.QualityStatus != QualityValid {
		payload.QualityStatus = QualityDegraded
	}
	previousDate := ""
	providerInterfaceVersions := make(map[string]string)
	excludeBar := func(bar DailyBar, reason string) {
		// 单条日线不满足回测条件时保留排除记录，其他日期仍可用于分析。
		excluded := DailyBarsBacktestExcludedBar{Reason: reason}
		if validCloseSeriesDate(bar.TradeDate) {
			excluded.TradeDate = bar.TradeDate
		}
		if strings.TrimSpace(bar.Source) == bar.Source {
			excluded.SourceRef = bar.Source
		}
		payload.ExcludedBars = append(payload.ExcludedBars, excluded)
		payload.QualityStatus = QualityDegraded
	}
	for _, bar := range snapshot.Bars {
		if bar.IsPartial || !validCloseSeriesDate(bar.TradeDate) ||
			bar.TradeDate < query.StartDate || bar.TradeDate > query.EndDate ||
			(previousDate != "" && bar.TradeDate <= previousDate) {
			excludeBar(bar, "partial_invalid_out_of_range_or_unordered_trade_date")
			continue
		}
		previousDate = bar.TradeDate
		if bar.Symbol != snapshot.Symbol || bar.Period != "1d" || bar.AdjustmentBasis != AdjustmentNone {
			excludeBar(bar, "security_interval_or_adjustment_identity_mismatch")
			continue
		}
		if !isBacktestQualityUsable(bar.QualityStatus) {
			excludeBar(bar, "bar_quality_invalid")
			continue
		}
		if strings.TrimSpace(bar.Source) == "" || bar.Source != strings.TrimSpace(bar.Source) ||
			strings.TrimSpace(bar.SourceVersion) == "" || bar.SourceVersion != strings.TrimSpace(bar.SourceVersion) ||
			strings.TrimSpace(bar.NormalizationVersion) == "" {
			excludeBar(bar, "source_or_normalization_version_missing")
			continue
		}
		if len(query.AllowedProviderCodes) > 0 && !containsCloseSeriesProvider(query.AllowedProviderCodes, bar.Source) {
			excludeBar(bar, "source_outside_pit_provider_allowlist")
			continue
		}
		if prior, ok := providerInterfaceVersions[bar.Source]; ok && prior != bar.SourceVersion {
			excludeBar(bar, "provider_interface_version_inconsistent")
			continue
		}
		if bar.ExactValues == nil {
			excludeBar(bar, "exact_price_evidence_missing")
			continue
		}
		exact := bar.ExactValues
		openEvidence, err := validateBacktestDecimalEvidence(bar.Source, exact.Open, exact.OpenEvidence, true)
		if err != nil {
			excludeBar(bar, "open_price_evidence_invalid")
			continue
		}
		highEvidence, err := validateBacktestDecimalEvidence(bar.Source, exact.High, exact.HighEvidence, true)
		if err != nil {
			excludeBar(bar, "high_price_evidence_invalid")
			continue
		}
		lowEvidence, err := validateBacktestDecimalEvidence(bar.Source, exact.Low, exact.LowEvidence, true)
		if err != nil {
			excludeBar(bar, "low_price_evidence_invalid")
			continue
		}
		closeEvidence, err := validateBacktestDecimalEvidence(bar.Source, exact.Close, exact.CloseEvidence, true)
		if err != nil {
			excludeBar(bar, "close_price_evidence_invalid")
			continue
		}
		if err := validateBacktestOHLC(exact.Open, exact.High, exact.Low, exact.Close); err != nil {
			excludeBar(bar, "ohlc_values_inconsistent")
			continue
		}
		result := DailyBarsBacktestBar{
			TradeDate: bar.TradeDate, Open: exact.Open, High: exact.High, Low: exact.Low, Close: exact.Close,
			OpenEvidence: openEvidence, HighEvidence: highEvidence, LowEvidence: lowEvidence, CloseEvidence: closeEvidence,
			VolumeUnit: bar.VolumeUnit, AmountUnit: bar.AmountUnit,
			SourceRef: bar.Source, SourceVersion: bar.SourceVersion, NormalizationVersion: bar.NormalizationVersion,
			FetchedAt: optionalCloseSeriesTimeValue(bar.FetchedAt), NormalizedAt: optionalCloseSeriesTimeValue(bar.NormalizedAt),
			RecordedAt: optionalCloseSeriesTime(bar.RecordedAt), SystemObservedAt: optionalCloseSeriesTime(bar.SystemObservedAt),
			QualityStatus: bar.QualityStatus,
		}
		// 成交量和成交额不是价格回测的必需输入；证据不完整时只丢弃该可选字段。
		// 同时把原因和降级状态写入日线，避免下游误以为这些字段可用于流动性分析。
		qualityReasons := append([]string(nil), bar.QualityReasons...)
		markOptionalEvidenceUnavailable := func(reason string) {
			qualityReasons = append(qualityReasons, reason)
			result.QualityStatus = QualityDegraded
			payload.QualityStatus = QualityDegraded
		}
		if exact.RawVolume != "" {
			evidence, evidenceErr := validateBacktestDecimalEvidence(bar.Source, exact.RawVolume, exact.RawVolumeEvidence, false)
			if evidenceErr != nil || strings.TrimSpace(bar.RawVolumeUnit) == "" {
				markOptionalEvidenceUnavailable("optional_raw_volume_unusable")
			} else {
				value := exact.RawVolume
				result.RawVolume, result.RawVolumeEvidence = &value, &evidence
				result.RawVolumeUnit = bar.RawVolumeUnit
			}
		}
		if exact.RawAmount != nil {
			evidence, evidenceErr := validateBacktestDecimalEvidence(bar.Source, *exact.RawAmount, exact.RawAmountEvidence, false)
			if evidenceErr != nil || strings.TrimSpace(bar.RawAmountUnit) == "" {
				markOptionalEvidenceUnavailable("optional_raw_amount_unusable")
			} else {
				value := *exact.RawAmount
				result.RawAmount, result.RawAmountEvidence = &value, &evidence
				result.RawAmountUnit, result.RawAmountField = bar.RawAmountUnit, bar.RawAmountField
			}
		}
		if exact.AmountCNY != nil {
			evidence, evidenceErr := validateBacktestDecimalEvidence(bar.Source, *exact.AmountCNY, exact.AmountCNYEvidence, false)
			if evidenceErr != nil {
				markOptionalEvidenceUnavailable("optional_amount_cny_unusable")
			} else {
				value := *exact.AmountCNY
				result.AmountCNY, result.AmountCNYEvidence = &value, &evidence
			}
		}
		reasons, err := canonicalDailyBarsCloseSeriesStringSet(qualityReasons)
		if err != nil {
			excludeBar(bar, "quality_reasons_invalid")
			continue
		}
		result.QualityReasons = reasons
		providerInterfaceVersions[bar.Source] = bar.SourceVersion
		payload.Bars = append(payload.Bars, result)
		// 降级日线仍保留真实价格；将质量状态传递给回测结果，不把它伪装成完整数据。
		if bar.QualityStatus != QualityValid {
			payload.QualityStatus = QualityDegraded
		}
	}
	if len(payload.Bars) == 0 {
		return DailyBarsBacktestInput{}, errors.New("daily-bars backtest has no usable OHLC bars")
	}
	sources := make([]DailyBarsBacktestSource, 0, len(providerInterfaceVersions))
	for source, version := range providerInterfaceVersions {
		// DailyBar.SourceVersion 表示 Provider 接口/数据协议版本，写入 ProviderInterfaceVersion。
		// SourceVersion 是独立数据版本；当前 Data V2 未提供该字段，因此保持 nil。
		providerInterfaceVersion := version
		sources = append(sources, DailyBarsBacktestSource{
			SourceRef: source, ProviderInterfaceVersion: providerInterfaceVersion,
		})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].SourceRef < sources[j].SourceRef })
	return DailyBarsBacktestInput{Payload: payload, Sources: sources, SystemAsOf: cutoff}, nil
}

// validateBacktestDecimalEvidence 确认精确值能由 Provider 原始 token/协议精度还原。
func validateBacktestDecimalEvidence(source, value string, evidence *DailyBarDecimalEvidence, strictlyPositive bool) (DailyBarsBacktestDecimalEvidence, error) {
	if evidence == nil || !dailyBarsCloseSeriesDecimalRE.MatchString(value) ||
		!dailyBarsCloseSeriesSourceTokenRE.MatchString(evidence.SourceToken) {
		return DailyBarsBacktestDecimalEvidence{}, errors.New("decimal value and source token must be valid strings")
	}
	ratio, ok := new(big.Rat).SetString(value)
	if !ok || (strictlyPositive && ratio.Sign() <= 0) || (!strictlyPositive && ratio.Sign() < 0) {
		return DailyBarsBacktestDecimalEvidence{}, errors.New("decimal value is outside the permitted range")
	}
	if strings.TrimSpace(evidence.UnitConversionFactor) != "" && evidence.UnitConversionFactor != "1" {
		return DailyBarsBacktestDecimalEvidence{}, fmt.Errorf("source %q has an unsupported unit conversion factor", source)
	}
	result := DailyBarsBacktestDecimalEvidence{
		EvidenceKind: evidence.EvidenceKind, SourceToken: evidence.SourceToken,
		UnitConversionFactor: evidence.UnitConversionFactor,
	}
	switch evidence.EvidenceKind {
	case "observed_token":
		if evidence.SourceFractionDigits == nil || *evidence.SourceFractionDigits < 0 || evidence.ProtocolScale != nil {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("observed token requires fraction digits only")
		}
		digits := 0
		if dot := strings.IndexByte(evidence.SourceToken, '.'); dot >= 0 {
			digits = len(evidence.SourceToken) - dot - 1
		}
		if digits != *evidence.SourceFractionDigits {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("source token precision does not match its evidence")
		}
		token, ok := new(big.Rat).SetString(evidence.SourceToken)
		if !ok || token.Cmp(ratio) != 0 {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("exact value differs from its observed source token")
		}
		copy := *evidence.SourceFractionDigits
		result.SourceFractionDigits = &copy
	case "protocol_fixed_scale":
		if evidence.ProtocolScale == nil || *evidence.ProtocolScale < 0 || evidence.SourceFractionDigits != nil {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("fixed-scale token requires protocol scale only")
		}
		raw, err := new(big.Int).SetString(evidence.SourceToken, 10)
		if !err {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("fixed-scale source token must be an integer")
		}
		scale := *evidence.ProtocolScale
		denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
		token := new(big.Rat).SetFrac(raw, denominator)
		if token.Cmp(ratio) != 0 {
			return DailyBarsBacktestDecimalEvidence{}, errors.New("exact value differs from its fixed-scale source token")
		}
		copy := scale
		result.ProtocolScale = &copy
	default:
		return DailyBarsBacktestDecimalEvidence{}, fmt.Errorf("unsupported decimal evidence kind %q", evidence.EvidenceKind)
	}
	return result, nil
}

func isBacktestQualityReported(status QualityStatus) bool {
	return status == QualityValid || status == QualityDegraded || status == QualityStale || status == QualityInvalid || status == QualityUnknown
}

func isBacktestQualityUsable(status QualityStatus) bool {
	return status == QualityValid || status == QualityDegraded || status == QualityStale || status == QualityUnknown
}

func validateBacktestOHLC(open, high, low, close string) error {
	o, _ := new(big.Rat).SetString(open)
	h, _ := new(big.Rat).SetString(high)
	l, _ := new(big.Rat).SetString(low)
	c, _ := new(big.Rat).SetString(close)
	if l.Cmp(h) > 0 || o.Cmp(l) < 0 || o.Cmp(h) > 0 || c.Cmp(l) < 0 || c.Cmp(h) > 0 {
		return errors.New("OHLC values are not internally consistent")
	}
	return nil
}
