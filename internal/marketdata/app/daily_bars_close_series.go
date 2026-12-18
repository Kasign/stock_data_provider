package app

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	DailyBarsCloseSeriesPayloadSchemaVersion = "1.4.0"
	DailyBarsCloseSeriesPayloadKind          = "daily_bars_close_series"
)

var (
	dailyBarsCloseSeriesDecimalRE     = regexp.MustCompile("^-?(?:0|[1-9][0-9]*)(?:\\.[0-9]+)?$")
	dailyBarsCloseSeriesSourceTokenRE = regexp.MustCompile("^-?[0-9]+(?:\\.[0-9]+)?$")
)

// DailyBarsCloseSeriesPayload 是首批 SMA 使用的窄化、可内容寻址输入。
// 只接收未复权日线的精确 Close，不从 float64 反向生成 Decimal。
type DailyBarsCloseSeriesPayload struct {
	SchemaVersion      string                               `json:"schema_version"`
	PayloadKind        string                               `json:"payload_kind"`
	Symbol             string                               `json:"symbol"`
	Interval           string                               `json:"interval"`
	StartDate          string                               `json:"start_date"`
	EndDate            string                               `json:"end_date"`
	AdjustmentBasis    AdjustmentBasis                      `json:"adjustment_basis"`
	TradingCalendarRef string                               `json:"trading_calendar_ref"`
	QualityStatus      QualityStatus                        `json:"quality_status"`
	Warnings           []string                             `json:"warnings"`
	CoverageEvidence   DailyBarsCloseSeriesCoverageEvidence `json:"coverage_evidence"`
	Bars               []DailyBarsCloseSeriesBar            `json:"bars"`
}

// DailyBarsCloseSeriesDecimalEvidence 是 Snapshot Payload 的稳定 JSON Decimal Evidence 结构。
type DailyBarsCloseSeriesDecimalEvidence struct {
	EvidenceKind         string `json:"evidence_kind"`
	SourceToken          string `json:"source_token,omitempty"`
	SourceFractionDigits *int   `json:"source_fraction_digits,omitempty"`
	ProtocolScale        *int   `json:"protocol_scale,omitempty"`
	UnitConversionFactor string `json:"unit_conversion_factor,omitempty"`
}

// DailyBarsCloseSeriesCoverageEvidence 是 Snapshot Payload 的稳定 JSON 覆盖证据结构。
type DailyBarsCloseSeriesCoverageEvidence struct {
	CalendarQualityStatus QualityStatus `json:"calendar_quality_status"`
	ExpectedTradingDays   int           `json:"expected_trading_days"`
	RequestedLimit        int           `json:"requested_limit"`
	MinimumRequiredBars   int           `json:"minimum_required_bars"`
	CoverageBasis         string        `json:"coverage_basis"`
	CoverageSufficient    bool          `json:"coverage_sufficient"`
	Warnings              []string      `json:"warnings"`
}

// DailyBarsCloseSeriesBar 保留计算所需的精确收盘价及逐条来源/时点证据。
type DailyBarsCloseSeriesBar struct {
	TradeDate            string                              `json:"trade_date"`
	Close                string                              `json:"close"`
	CloseEvidence        DailyBarsCloseSeriesDecimalEvidence `json:"close_evidence"`
	SourceRef            string                              `json:"source_ref"`
	NormalizationVersion string                              `json:"normalization_version"`
	FetchedAt            *string                             `json:"fetched_at,omitempty"`
	NormalizedAt         *string                             `json:"normalized_at,omitempty"`
	RecordedAt           *string                             `json:"recorded_at,omitempty"`
	ProviderTime         *string                             `json:"provider_time"`
	SystemObservedAt     *string                             `json:"system_observed_at,omitempty"`
	QualityStatus        QualityStatus                       `json:"quality_status"`
	QualityReasons       []string                            `json:"quality_reasons"`
}

// DailyBarsCloseSeriesSource 是 Manifest 中的来源条目。
// SourceVersion 只表示 Provider 数据版本；当前各 Provider 均不提供逐条数据版本，因此保持 nil。
type DailyBarsCloseSeriesSource struct {
	SourceRef                string  `json:"source_ref"`
	SourceVersion            *string `json:"source_version"`
	ProviderInterfaceVersion string  `json:"provider_interface_version,omitempty"`
}

// DailyBarsCloseSeriesInput 是后续 Manifest Builder 的唯一输入，SystemAsOf 是研究业务截止时间。
type DailyBarsCloseSeriesInput struct {
	Payload    DailyBarsCloseSeriesPayload
	Sources    []DailyBarsCloseSeriesSource
	SystemAsOf time.Time
}

// BuildDailyBarsCloseSeriesInput 将 Data V2 Reader 的同次读取结果转换为 DATA-CTR-007 首批 Payload。
// 来源不固定到某个 Provider：每个 bar 只要带来源与可验证的精确 Close 证据即可入样；
// 调用方给了 allowlist 时还要求 bar 来源在其内。同一序列允许混合来源，Manifest 按实际
// 使用的来源逐条记录，避免把不同 Provider 的接口版本混标成同一种。
func BuildDailyBarsCloseSeriesInput(query DailyBarsQuery, snapshot DailyBarsV2Snapshot) (DailyBarsCloseSeriesInput, error) {
	if strings.TrimSpace(query.Symbol) == "" || query.Symbol != strings.TrimSpace(query.Symbol) {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot symbol is required and must be canonical")
	}
	if !validCloseSeriesDate(query.StartDate) || !validCloseSeriesDate(query.EndDate) || query.StartDate > query.EndDate {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot requires a valid explicit date range")
	}
	if query.Limit <= 0 {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot requires an explicit positive limit")
	}
	if query.AdjustmentBasis != AdjustmentNone {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot only supports unadjusted bars")
	}
	if query.SystemObservedAtCutoff == nil || query.SystemObservedAtCutoff.IsZero() {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot requires an explicit PIT cutoff")
	}
	cutoff := query.SystemObservedAtCutoff.UTC()
	if snapshot.SystemObservedAtCutoff == nil || !snapshot.SystemObservedAtCutoff.Equal(cutoff) {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars snapshot cutoff does not match the query cutoff")
	}
	if snapshot.Symbol != query.Symbol || snapshot.Interval != "1d" || snapshot.AdjustmentBasis != AdjustmentNone {
		return DailyBarsCloseSeriesInput{}, errors.New("daily-bars snapshot identity does not match the requested close series")
	}
	if snapshot.TradingCalendarRef == nil || strings.TrimSpace(*snapshot.TradingCalendarRef) == "" {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputCalendarInvalid,
			"daily-bars close snapshot requires the same-evaluation trading calendar reference",
		)
	}
	coverage := snapshot.CoverageEvidence
	if coverage.CalendarQualityStatus != QualityValid || coverage.CoverageBasis != "exchange_calendar" {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputCalendarInvalid,
			fmt.Sprintf("calendar quality %q / basis %q is not a valid exchange calendar", coverage.CalendarQualityStatus, coverage.CoverageBasis),
		)
	}
	if coverage.ExpectedTradingDays <= 0 {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputCalendarInvalid,
			fmt.Sprintf("calendar reports %d expected trading days", coverage.ExpectedTradingDays),
		)
	}
	if !coverage.CoverageSufficient || coverage.MinimumRequiredBars <= 0 {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputCoverageInsufficient,
			fmt.Sprintf("expected trading days %d / minimum required bars %d / sufficient %t", coverage.ExpectedTradingDays, coverage.MinimumRequiredBars, coverage.CoverageSufficient),
		)
	}
	if len(snapshot.Bars) < coverage.MinimumRequiredBars {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputBarsBelowMinimum,
			fmt.Sprintf("daily-bars close snapshot has %d bars; coverage requires at least %d", len(snapshot.Bars), coverage.MinimumRequiredBars),
		)
	}
	if snapshot.QualityStatus != QualityValid {
		return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
			CloseSeriesInputQualityInvalid,
			fmt.Sprintf("daily-bars snapshot quality %q is not admissible for the first SMA input; valid is required", snapshot.QualityStatus),
		)
	}
	payloadWarnings, err := canonicalDailyBarsCloseSeriesStringSet(snapshot.Warnings)
	if err != nil {
		return DailyBarsCloseSeriesInput{}, fmt.Errorf("snapshot warnings: %w", err)
	}
	coverageWarnings, err := canonicalDailyBarsCloseSeriesStringSet(coverage.Warnings)
	if err != nil {
		return DailyBarsCloseSeriesInput{}, fmt.Errorf("coverage warnings: %w", err)
	}

	payload := DailyBarsCloseSeriesPayload{
		SchemaVersion:      DailyBarsCloseSeriesPayloadSchemaVersion,
		PayloadKind:        DailyBarsCloseSeriesPayloadKind,
		Symbol:             snapshot.Symbol,
		Interval:           snapshot.Interval,
		StartDate:          query.StartDate,
		EndDate:            query.EndDate,
		AdjustmentBasis:    AdjustmentNone,
		TradingCalendarRef: strings.TrimSpace(*snapshot.TradingCalendarRef),
		QualityStatus:      snapshot.QualityStatus,
		Warnings:           payloadWarnings,
		CoverageEvidence: DailyBarsCloseSeriesCoverageEvidence{
			CalendarQualityStatus: coverage.CalendarQualityStatus,
			ExpectedTradingDays:   coverage.ExpectedTradingDays,
			RequestedLimit:        query.Limit,
			MinimumRequiredBars:   coverage.MinimumRequiredBars,
			CoverageBasis:         coverage.CoverageBasis,
			CoverageSufficient:    coverage.CoverageSufficient,
			Warnings:              coverageWarnings,
		},
		Bars: make([]DailyBarsCloseSeriesBar, 0, len(snapshot.Bars)),
	}
	previousDate := ""
	for index, bar := range snapshot.Bars {
		if !validCloseSeriesDate(bar.TradeDate) || bar.TradeDate < query.StartDate || bar.TradeDate > query.EndDate {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf("daily-bars close snapshot bar %d has an invalid/out-of-range trade date", index)
		}
		if previousDate != "" && bar.TradeDate <= previousDate {
			return DailyBarsCloseSeriesInput{}, errors.New("daily-bars close snapshot bars must be sorted by unique ascending trade date")
		}
		previousDate = bar.TradeDate
		if bar.Symbol != snapshot.Symbol || bar.Period != "1d" || bar.AdjustmentBasis != AdjustmentNone {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf("daily-bars close snapshot bar %d identity or adjustment basis mismatch", index)
		}
		if strings.TrimSpace(bar.Source) == "" || bar.Source != strings.TrimSpace(bar.Source) {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf("daily-bars close snapshot bar %d has no canonical source", index)
		}
		if strings.TrimSpace(bar.SourceVersion) == "" || bar.SourceVersion != strings.TrimSpace(bar.SourceVersion) {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf(
				"daily-bars close snapshot bar %d source %q has no provider interface version", index, bar.Source,
			)
		}
		if len(query.AllowedProviderCodes) > 0 && !containsCloseSeriesProvider(query.AllowedProviderCodes, bar.Source) {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputPITUnavailable,
				fmt.Sprintf("daily-bars close snapshot bar %d source %q is outside the requested provider allowlist", index, bar.Source),
			)
		}
		if bar.QualityStatus != QualityValid {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputQualityInvalid,
				fmt.Sprintf("daily-bars close snapshot bar %d quality %q is not admissible for the first SMA input; valid is required", index, bar.QualityStatus),
			)
		}
		if strings.TrimSpace(bar.NormalizationVersion) == "" {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputQualityInvalid,
				fmt.Sprintf("daily-bars close snapshot bar %d has no normalization version", index),
			)
		}
		// ProviderTime 是唯一用于 PIT 准入的来源业务时间；本地采集、归一化和观察时间只作审计。
		if bar.ProviderTime == nil || bar.ProviderTime.IsZero() {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputPITUnavailable,
				fmt.Sprintf("daily-bars close snapshot bar %d source business available time is unknown", index),
			)
		}
		if bar.ProviderTime.After(cutoff) {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputPITUnavailable,
				fmt.Sprintf("daily-bars close snapshot bar %d source data-ready time is after the requested PIT cutoff", index),
			)
		}
		// FetchedAt/NormalizedAt/RecordedAt/SystemObservedAt are retained below as audit evidence; they may be after cutoff.
		if bar.ExactValues == nil || strings.TrimSpace(bar.ExactValues.Close) == "" || bar.ExactValues.CloseEvidence == nil {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputPITUnavailable,
				fmt.Sprintf("daily-bars close snapshot bar %d has no exact Close value/evidence", index),
			)
		}
		evidence, err := validateCloseSeriesCloseEvidence(bar.Source, bar.ExactValues.Close, bar.ExactValues.CloseEvidence)
		if err != nil {
			return DailyBarsCloseSeriesInput{}, newCloseSeriesInputError(
				CloseSeriesInputPITUnavailable,
				fmt.Sprintf("daily-bars close snapshot bar %d: %v", index, err),
			)
		}
		qualityReasons, err := canonicalDailyBarsCloseSeriesStringSet(bar.QualityReasons)
		if err != nil {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf("daily-bars close snapshot bar %d quality reasons: %w", index, err)
		}
		payload.Bars = append(payload.Bars, DailyBarsCloseSeriesBar{
			TradeDate:            bar.TradeDate,
			Close:                bar.ExactValues.Close,
			CloseEvidence:        evidence,
			SourceRef:            bar.Source,
			NormalizationVersion: bar.NormalizationVersion,
			FetchedAt:            optionalCloseSeriesTimeValue(bar.FetchedAt),
			NormalizedAt:         optionalCloseSeriesTimeValue(bar.NormalizedAt),
			RecordedAt:           optionalCloseSeriesTime(bar.RecordedAt),
			ProviderTime:         optionalCloseSeriesTime(bar.ProviderTime),
			SystemObservedAt:     optionalCloseSeriesTime(bar.SystemObservedAt),
			QualityStatus:        bar.QualityStatus,
			QualityReasons:       qualityReasons,
		})
	}
	// Manifest 按 bar 的实际来源逐条记录；同一 source_ref 必须只有一个接口版本，
	// 否则说明两个不同协议的数据被混进同一序列，无法用单一来源条目表达。
	sources := make([]DailyBarsCloseSeriesSource, 0, len(snapshot.Bars))
	interfaceVersionBySource := make(map[string]string, len(snapshot.Bars))
	for _, bar := range snapshot.Bars {
		version, recorded := interfaceVersionBySource[bar.Source]
		if !recorded {
			interfaceVersionBySource[bar.Source] = bar.SourceVersion
			sources = append(sources, DailyBarsCloseSeriesSource{
				SourceRef:                bar.Source,
				SourceVersion:            nil,
				ProviderInterfaceVersion: bar.SourceVersion,
			})
			continue
		}
		if version != bar.SourceVersion {
			return DailyBarsCloseSeriesInput{}, fmt.Errorf(
				"daily-bars close snapshot source %q appears with interface versions %q and %q",
				bar.Source, version, bar.SourceVersion,
			)
		}
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].SourceRef < sources[j].SourceRef })
	return DailyBarsCloseSeriesInput{
		Payload:    payload,
		Sources:    sources,
		SystemAsOf: cutoff,
	}, nil
}

// validateCloseSeriesCloseEvidence 校验 Close 的精确证据，并按证据类型重建来源 token。
// 它不绑定具体 Provider：observed_token 用于直接给出十进制 token 的接口，
// protocol_fixed_scale 用于只给整数与固定小数的协议；两者都要求能从 token 精确还原 Close。
func validateCloseSeriesCloseEvidence(source, closeValue string, evidence *DailyBarDecimalEvidence) (DailyBarsCloseSeriesDecimalEvidence, error) {
	if evidence == nil || !dailyBarsCloseSeriesDecimalRE.MatchString(closeValue) ||
		!dailyBarsCloseSeriesSourceTokenRE.MatchString(evidence.SourceToken) {
		return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("exact Close and source token must be decimal strings")
	}
	closeRat, ok := new(big.Rat).SetString(closeValue)
	if !ok || closeRat.Sign() <= 0 {
		return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("exact Close must be a positive decimal")
	}
	if strings.TrimSpace(evidence.UnitConversionFactor) != "" && evidence.UnitConversionFactor != "1" {
		return DailyBarsCloseSeriesDecimalEvidence{}, fmt.Errorf("source %q applies an unsupported unit conversion factor", source)
	}
	result := DailyBarsCloseSeriesDecimalEvidence{
		EvidenceKind:         evidence.EvidenceKind,
		SourceToken:          evidence.SourceToken,
		UnitConversionFactor: evidence.UnitConversionFactor,
	}
	switch evidence.EvidenceKind {
	case "observed_token":
		if evidence.SourceFractionDigits == nil || *evidence.SourceFractionDigits < 0 || evidence.ProtocolScale != nil {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("observed-token Close requires token precision evidence and no protocol scale")
		}
		fractionDigits := 0
		if dot := strings.IndexByte(evidence.SourceToken, '.'); dot >= 0 {
			fractionDigits = len(evidence.SourceToken) - dot - 1
		}
		if fractionDigits != *evidence.SourceFractionDigits {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("Close source fraction digits do not match the observed token")
		}
		tokenRat, ok := new(big.Rat).SetString(evidence.SourceToken)
		if !ok || tokenRat.Cmp(closeRat) != 0 {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("exact Close does not equal its original source token")
		}
		digits := *evidence.SourceFractionDigits
		result.SourceFractionDigits = &digits
		return result, nil
	case "protocol_fixed_scale":
		if evidence.ProtocolScale == nil || *evidence.ProtocolScale < 0 || evidence.SourceFractionDigits != nil {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("protocol fixed scale Close requires a scale and no observed token precision")
		}
		raw, err := strconv.ParseInt(evidence.SourceToken, 10, 64)
		if err != nil {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("protocol fixed scale Close requires an integer source token")
		}
		scale := *evidence.ProtocolScale
		scaled := new(big.Rat).SetFrac(big.NewInt(raw), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil))
		if scaled.Cmp(closeRat) != 0 {
			return DailyBarsCloseSeriesDecimalEvidence{}, errors.New("exact Close does not equal its protocol fixed scale token")
		}
		result.ProtocolScale = &scale
		return result, nil
	default:
		return DailyBarsCloseSeriesDecimalEvidence{}, fmt.Errorf("Close evidence kind %q is not supported", evidence.EvidenceKind)
	}
}

// containsCloseSeriesProvider 判断来源是否在调用方给定的 allowlist 内。
func containsCloseSeriesProvider(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func validCloseSeriesDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func canonicalCloseSeriesTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func optionalCloseSeriesTime(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := canonicalCloseSeriesTime(*value)
	return &formatted
}

func optionalCloseSeriesTimeValue(value time.Time) *string {
	if value.IsZero() {
		return nil
	}
	formatted := canonicalCloseSeriesTime(value)
	return &formatted
}

func canonicalDailyBarsCloseSeriesStringSet(values []string) ([]string, error) {
	result := append([]string(nil), values...)
	for _, value := range result {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("string set contains an empty value")
		}
	}
	sort.Strings(result)
	unique := result[:0]
	for _, value := range result {
		if len(unique) == 0 || unique[len(unique)-1] != value {
			unique = append(unique, value)
		}
	}
	if unique == nil {
		return []string{}, nil
	}
	return unique, nil
}

func cloneDailyBarsCloseSeriesInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
