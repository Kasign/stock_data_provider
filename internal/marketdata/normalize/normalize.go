package normalize

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/symbol"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

const Version = "4"

const (
	quoteChangeToleranceCNY       = 0.02
	quoteChangePercentTolerancePP = 0.15
)

func NormalizeSymbol(raw string) (string, error) {
	return symbol.Normalize(raw)
}

func Adjustment(v string) (model.AdjustmentBasis, error) {
	switch model.AdjustmentBasis(strings.ToLower(strings.TrimSpace(v))) {
	case "", model.AdjustmentForward:
		return model.AdjustmentForward, nil
	case model.AdjustmentNone:
		return model.AdjustmentNone, nil
	case model.AdjustmentBackward:
		return model.AdjustmentBackward, nil
	case model.AdjustmentUnknown:
		return model.AdjustmentUnknown, errors.New("unknown is not a requestable adjustment basis")
	default:
		return "", fmt.Errorf("unsupported adjustment basis %q", v)
	}
}

// HandsToShares converts the commonly used A-share lot unit to shares while
// refusing non-finite, negative, or overflowing values. Conversion is performed
// only in provider adapters whose source contract has been identified as lots.
func HandsToShares(raw float64) (int64, error) {
	if !finite(raw) || raw < 0 {
		return 0, errors.New("raw volume in hands must be finite and non-negative")
	}
	if math.Trunc(raw) != raw {
		return 0, errors.New("raw volume in hands must be an integer; fractional volume is not supported")
	}
	if raw >= float64(math.MaxInt64)/100 {
		return 0, errors.New("raw volume in hands overflows normalized shares")
	}
	return int64(math.Round(raw * 100)), nil
}

// RawSharesToInt64 validates a provider field that is already expressed in
// shares. Some Tencent STAR Market daily K-line responses use shares while
// their other A-share K-line responses use hands; the adapter must choose the
// correct conversion from the provider's documented per-market contract.
func RawSharesToInt64(raw float64) (int64, error) {
	if !finite(raw) || raw < 0 {
		return 0, errors.New("raw volume in shares must be finite and non-negative")
	}
	if math.Trunc(raw) != raw {
		return 0, errors.New("raw volume in shares must be an integer; fractional volume is not supported")
	}
	if raw >= float64(math.MaxInt64) {
		return 0, errors.New("raw volume in shares overflows int64")
	}
	return int64(raw), nil
}

func ValidateQuote(q *model.Quote) error {
	if q == nil {
		return errors.New("quote is nil")
	}
	if q.Symbol == "" || q.Source == "" {
		return errors.New("quote symbol and source are required")
	}
	canonicalSymbol, err := NormalizeSymbol(q.Symbol)
	if err != nil || canonicalSymbol != q.Symbol {
		return errors.New("quote symbol must be a canonical six-digit code with exchange suffix")
	}
	switch q.QualityStatus {
	case model.QualityValid, model.QualityDegraded, model.QualityStale, model.QualityUnknown:
	case model.QualityInvalid:
		return errors.New("quote quality status is invalid")
	default:
		return fmt.Errorf("quote quality status %q is missing or unsupported", q.QualityStatus)
	}
	switch q.AdjustmentBasis {
	case model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward, model.AdjustmentUnknown:
	default:
		return fmt.Errorf("quote adjustment basis %q is missing or unsupported", q.AdjustmentBasis)
	}
	requiredPrices := []struct {
		name  string
		value *float64
	}{
		{"current_price", q.CurrentPrice},
		{"open", q.Open},
		{"high", q.High},
		{"low", q.Low},
		{"prev_close", q.PrevClose},
	}
	for _, item := range requiredPrices {
		if item.value == nil || !finite(*item.value) || *item.value <= 0 {
			return fmt.Errorf("quote %s must be a positive finite value", item.name)
		}
	}
	if *q.Low > *q.High || *q.Open < *q.Low || *q.Open > *q.High || *q.CurrentPrice < *q.Low || *q.CurrentPrice > *q.High {
		return errors.New("quote OHLC invariant failed")
	}
	optionalNumbers := []struct {
		name        string
		value       *float64
		nonNegative bool
	}{
		{"change", q.Change, false},
		{"change_percent", q.ChangePercent, false},
		{"volume_ratio", q.VolumeRatio, true},
		{"turnover_rate", q.TurnoverRate, true},
	}
	for _, item := range optionalNumbers {
		if item.value == nil {
			continue
		}
		if !finite(*item.value) {
			return fmt.Errorf("quote %s must be finite when present", item.name)
		}
		if item.nonNegative && *item.value < 0 {
			return fmt.Errorf("quote %s must be non-negative when present", item.name)
		}
	}
	expectedChange := *q.CurrentPrice - *q.PrevClose
	if q.Change != nil && math.Abs(*q.Change-expectedChange) > quoteChangeToleranceCNY {
		return errors.New("quote change is inconsistent with current_price minus prev_close")
	}
	if q.ChangePercent != nil {
		expectedChangePercent := expectedChange / *q.PrevClose * 100
		if !finite(expectedChangePercent) || math.Abs(*q.ChangePercent-expectedChangePercent) > quoteChangePercentTolerancePP {
			return errors.New("quote change_percent is inconsistent with current_price and prev_close")
		}
	}
	if q.Volume == nil || *q.Volume < 0 {
		return errors.New("quote volume must be known and non-negative")
	}
	if q.Amount != nil && (!finite(*q.Amount) || *q.Amount < 0) {
		return errors.New("quote amount must be finite and non-negative when present")
	}
	if q.Amount == nil {
		if q.QualityStatus == model.QualityValid {
			return errors.New("quote with unknown amount must be marked degraded or unknown")
		}
		// A missing amount does not invalidate otherwise sound price/volume data,
		// but its unit must not be advertised as CNY when no amount value exists.
		q.AmountUnit = "unknown"
		q.QualityReasons = appendReasonUnique(q.QualityReasons, "amount_missing_from_provider")
		q.QualityReasons = appendReasonUnique(q.QualityReasons, "amount_unit_unknown_because_amount_missing")
	} else if q.AmountUnit != "CNY" {
		return errors.New("quote amount unit must be CNY when amount is present")
	}
	if q.Amount != nil && q.Volume != nil {
		if (*q.Volume == 0 && *q.Amount > 0) || (*q.Volume > 0 && *q.Amount == 0) {
			return errors.New("quote amount and volume are inconsistent: one is zero while the other is non-zero")
		}
		if *q.Amount > 0 && *q.Volume > 0 {
			// Amount (CNY) / volume (shares) approximates the average traded price.
			// It should be in the same order of magnitude as the quote's intraday
			// range. This catches common 100x/10000x source unit and price-scale errors
			// without guessing a correction factor.
			averagePrice := *q.Amount / float64(*q.Volume)
			if averagePrice < *q.Low*0.5 || averagePrice > *q.High*2 {
				return errors.New("amount/volume implied average price is inconsistent with OHLC; provider units or price scale may be wrong")
			}
		}
	}
	if q.VolumeUnit != "shares" {
		return errors.New("quote normalized volume unit must be shares")
	}
	return nil
}

func ValidateAndSortBars(symbol string, bars []model.DailyBar, start, end string, limit int) ([]model.DailyBar, []string) {
	warnings := make([]string, 0)
	if start != "" {
		parsed, err := time.Parse("2006-01-02", start)
		if err != nil || parsed.Format("2006-01-02") != start {
			return nil, []string{"invalid_start_date"}
		}
	}
	if end != "" {
		parsed, err := time.Parse("2006-01-02", end)
		if err != nil || parsed.Format("2006-01-02") != end {
			return nil, []string{"invalid_end_date"}
		}
	}
	if start != "" && end != "" && start > end {
		return nil, []string{"invalid_date_range"}
	}
	canonicalRequestedSymbol, symbolErr := NormalizeSymbol(symbol)
	if symbolErr != nil || canonicalRequestedSymbol != symbol {
		return nil, []string{"invalid_requested_symbol"}
	}

	seen := map[string]bool{}
	valid := make([]model.DailyBar, 0, len(bars))
	ohlcDiagnosticCount := 0
	for _, b := range bars {
		if strings.TrimSpace(b.Symbol) == "" {
			warnings = append(warnings, "bar_with_missing_symbol_dropped")
			continue
		}
		canonicalBarSymbol, barSymbolErr := NormalizeSymbol(b.Symbol)
		if barSymbolErr != nil || canonicalBarSymbol != b.Symbol {
			warnings = append(warnings, "bar_with_invalid_symbol_dropped")
			continue
		}
		if canonicalBarSymbol != canonicalRequestedSymbol {
			warnings = append(warnings, "bar_symbol_mismatch_dropped")
			continue
		}
		parsedTradeDate, err := time.Parse("2006-01-02", b.TradeDate)
		if err != nil || parsedTradeDate.Format("2006-01-02") != b.TradeDate {
			warnings = append(warnings, "invalid_trade_date_dropped")
			continue
		}
		if start != "" && b.TradeDate < start {
			warnings = append(warnings, "bar_before_start_date_dropped")
			continue
		}
		if end != "" && b.TradeDate > end {
			warnings = append(warnings, "bar_after_end_date_dropped")
			continue
		}
		if !finite(b.Open) || !finite(b.High) || !finite(b.Low) || !finite(b.Close) || b.Open <= 0 || b.High <= 0 || b.Low <= 0 || b.Close <= 0 || b.Low > b.High || b.Open < b.Low || b.Open > b.High || b.Close < b.Low || b.Close > b.High {
			warnings = append(warnings, "invalid_ohlc_bar_dropped")
			// Keep the stable warning code and add bounded context so operators can
			// identify the source row without logging or returning the raw response.
			if ohlcDiagnosticCount < 5 {
				warnings = append(warnings, fmt.Sprintf("invalid_ohlc_bar_detail:trade_date=%s,open=%v,high=%v,low=%v,close=%v", b.TradeDate, b.Open, b.High, b.Low, b.Close))
			} else if ohlcDiagnosticCount == 5 {
				warnings = append(warnings, "invalid_ohlc_bar_details_truncated")
			}
			ohlcDiagnosticCount++
			continue
		}
		// OHLC 是 Close-based 因子和价格回测的核心事实；成交量、成交额和涨跌幅是可选字段。
		// 可选字段缺失或单位不可信时只清空该字段并降级，不应把整根有效价格日线丢掉。
		degradeOptionalField := func(reason, warning string) {
			if b.QualityStatus == "" || b.QualityStatus == model.QualityValid {
				b.QualityStatus = model.QualityDegraded
			}
			b.QualityReasons = appendReasonUnique(b.QualityReasons, reason)
			warnings = append(warnings, warning)
		}
		if b.Volume == nil {
			b.VolumeUnit = "unknown"
			degradeOptionalField("volume_missing_from_provider", "bar_volume_missing_degraded")
		} else if *b.Volume < 0 {
			b.Volume = nil
			b.VolumeUnit = "unknown"
			degradeOptionalField("volume_invalid_or_negative", "bar_volume_invalid_degraded")
		} else if b.VolumeUnit != "shares" {
			b.Volume = nil
			b.VolumeUnit = "unknown"
			degradeOptionalField("volume_unit_not_shares", "bar_volume_unit_unusable_degraded")
		}
		if b.Amount != nil && (!finite(*b.Amount) || *b.Amount < 0) {
			b.Amount = nil
			b.AmountUnit = "unknown"
			degradeOptionalField("amount_invalid_or_negative", "bar_amount_invalid_degraded")
		}
		if b.Amount != nil && b.AmountUnit != "CNY" {
			b.Amount = nil
			b.AmountUnit = "unknown"
			degradeOptionalField("amount_unit_not_cny", "bar_amount_unit_unusable_degraded")
		}
		if b.Amount != nil && b.Volume != nil && ((*b.Volume == 0 && *b.Amount > 0) || (*b.Volume > 0 && *b.Amount == 0)) {
			if *b.Volume == 0 && *b.Amount > 0 {
				b.Volume = nil
				b.VolumeUnit = "unknown"
				degradeOptionalField("volume_amount_zero_mismatch", "bar_volume_amount_mismatch_degraded")
			}
			b.Amount = nil
			b.AmountUnit = "unknown"
			degradeOptionalField("amount_volume_zero_mismatch", "bar_amount_volume_mismatch_degraded")
		}
		// Amount/volume 是辅助价格尺度交叉检查，只在未复权且两个可选字段均可用时执行。
		// 不匹配时只丢弃成交额证据，保留可信 OHLC 和成交量。
		if b.AdjustmentBasis == model.AdjustmentNone && b.Amount != nil && *b.Amount > 0 && b.Volume != nil && *b.Volume > 0 {
			averagePrice := *b.Amount / float64(*b.Volume)
			if averagePrice < b.Low*0.5 || averagePrice > b.High*2 {
				b.Amount = nil
				b.AmountUnit = "unknown"
				degradeOptionalField("amount_volume_price_scale_mismatch", "bar_amount_volume_scale_mismatch_degraded")
			}
		}
		if b.ChangePercent != nil && !finite(*b.ChangePercent) {
			b.ChangePercent = nil
			degradeOptionalField("change_percent_invalid", "bar_change_percent_invalid_degraded")
		}
		switch b.AdjustmentBasis {
		case model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward:
		default:
			warnings = append(warnings, "bar_with_unknown_or_unsupported_adjustment_dropped")
			continue
		}
		if b.Period != "1d" {
			warnings = append(warnings, "bar_with_unsupported_period_dropped")
			continue
		}
		if b.Source == "" {
			b.Source = "unknown"
			if b.QualityStatus == "" || b.QualityStatus == model.QualityValid {
				b.QualityStatus = model.QualityUnknown
			}
			b.QualityReasons = appendReasonUnique(b.QualityReasons, "source_missing")
		}
		b.Symbol = symbol
		if b.Amount == nil {
			b.AmountUnit = "unknown"
			if b.QualityStatus == model.QualityValid || b.QualityStatus == "" {
				b.QualityStatus = model.QualityDegraded
			}
			b.QualityReasons = appendReasonUnique(b.QualityReasons, "amount_missing_from_provider")
			b.QualityReasons = appendReasonUnique(b.QualityReasons, "amount_unit_unknown_because_amount_missing")
		}
		if b.QualityStatus == "" {
			b.QualityStatus = model.QualityUnknown
			b.QualityReasons = appendReasonUnique(b.QualityReasons, "quality_status_missing")
		}
		switch b.QualityStatus {
		case model.QualityValid, model.QualityDegraded, model.QualityStale, model.QualityUnknown:
		case model.QualityInvalid:
			warnings = append(warnings, "invalid_quality_status_bar_dropped")
			continue
		default:
			warnings = append(warnings, "unsupported_quality_status_bar_dropped")
			continue
		}
		if seen[b.TradeDate] {
			warnings = append(warnings, "duplicate_trade_date_dropped")
			continue
		}
		seen[b.TradeDate] = true
		valid = append(valid, b)
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].TradeDate < valid[j].TradeDate })
	if limit > 0 && len(valid) > limit {
		valid = valid[len(valid)-limit:]
		warnings = append(warnings, "bars_truncated_to_limit")
	}
	return valid, unique(warnings)
}

// HasQualityDegradingBarWarnings distinguishes data-quality warnings from
// informational notices. A PIT response is reconstructed from recorded
// revisions by design; that notice must not make every PIT snapshot degraded,
// otherwise DATA-CTR-007 snapshots (which require an explicit PIT cutoff) can
// never be created.
func HasQualityDegradingBarWarnings(warnings []string) bool {
	for _, warning := range warnings {
		switch warning {
		case "", "bars_truncated_to_limit", "daily_bars_reconstructed_from_recorded_revisions",
			// 历史交易日历仅缺上游发布时间戳时，日期覆盖仍是稳定事实；该缺口保留为
			// 上下文提示，不应把整段 PIT 序列判为 degraded（否则 DATA-CTR-007 快照永远无法创建）。
			"daily_bar_coverage_calendar_snapshot_time_unverified":
			continue
		}
		return true
	}
	return false
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func appendReasonUnique(in []string, value string) []string {
	for _, existing := range in {
		if existing == value {
			return in
		}
	}
	return append(in, value)
}
func unique(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// ValidateQuoteWithReport collects structured issues before invoking the legacy
// validator. The legacy validator remains authoritative for historical errors
// and amount-missing mutations.
func ValidateQuoteWithReport(q *model.Quote) (validation.Report, error) {
	report := validation.ValidateQuote(q)
	err := ValidateQuote(q)
	return report, err
}

// ValidateAndSortBarsWithReport combines field validation and normalization diagnostics.
// Count is the number of affected rows for aggregate issues; Issues remains bounded.
func ValidateAndSortBarsWithReport(symbolValue string, bars []model.DailyBar, start, end string, limit int) ([]model.DailyBar, []string, validation.Report) {
	report := validation.NewReport(validation.DefaultMaxIssues)
	if start != "" && !validISOTradeDate(start) {
		report.Add(validation.FieldIssue{
			Stage: validation.StageValidate, Field: "start_date", Code: "invalid_date",
			Expected: "YYYY-MM-DD", Severity: validation.SeverityError,
			Message: "requested start date is invalid",
		})
		return nil, []string{"invalid_start_date"}, report
	}
	if end != "" && !validISOTradeDate(end) {
		report.Add(validation.FieldIssue{
			Stage: validation.StageValidate, Field: "end_date", Code: "invalid_date",
			Expected: "YYYY-MM-DD", Severity: validation.SeverityError,
			Message: "requested end date is invalid",
		})
		return nil, []string{"invalid_end_date"}, report
	}
	if start != "" && end != "" && start > end {
		report.Add(validation.FieldIssue{
			Stage: validation.StageValidate, Field: "date_range", Code: "invalid_date_range",
			Expected: "start_date must be on or before end_date", Severity: validation.SeverityError,
			Message: "requested daily-bar date range is reversed",
		})
		return nil, []string{"invalid_date_range"}, report
	}
	canonicalRequestedSymbol, symbolErr := NormalizeSymbol(symbolValue)
	if symbolErr != nil || canonicalRequestedSymbol != symbolValue {
		report.Add(validation.FieldIssue{
			Stage: validation.StageValidate, Field: "requested_symbol", Code: "invalid_symbol",
			Expected: "canonical six-digit code with exchange suffix", Severity: validation.SeverityError,
			Message: "requested symbol is not canonical",
		})
		return nil, []string{"invalid_requested_symbol"}, report
	}
	ctx := validation.DailyBarContext{RequestedSymbol: symbolValue, StartDate: start, EndDate: end, Period: "1d"}
	rowHasErrors := make([]bool, len(bars))
	for index, bar := range bars {
		rowReport := validation.ValidateDailyBar(bar, ctx)
		rowHasErrors[index] = rowReport.HasErrors()
		for _, item := range rowReport.Issues {
			rowIndex := index
			item.RowIndex = &rowIndex
			report.Add(item)
		}
		report.TotalCount += rowReport.TotalCount - len(rowReport.Issues)
		report.ErrorCount += rowReport.ErrorCount - countSeverity(rowReport.Issues, validation.SeverityError)
		report.WarningCount += rowReport.WarningCount - countSeverity(rowReport.Issues, validation.SeverityWarning)
		report.InfoCount += rowReport.InfoCount - countSeverity(rowReport.Issues, validation.SeverityInfo)
		report.Truncated = report.Truncated || rowReport.Truncated
	}

	// Duplicate-date rejection is a normalization-stage event, not a second
	// field-validation error. Only rows that passed field validation participate.
	seenDates := make(map[string]bool, len(bars))
	for index, bar := range bars {
		if rowHasErrors[index] || !validISOTradeDate(bar.TradeDate) {
			continue
		}
		if start != "" && bar.TradeDate < start || end != "" && bar.TradeDate > end {
			continue // range violations are already reported by ValidateDailyBar.
		}
		if seenDates[bar.TradeDate] {
			rowIndex := index
			report.Add(validation.FieldIssue{
				Stage: validation.StageNormalize, Field: "trade_date",
				Code: "duplicate_trade_date_dropped", Expected: "one daily bar per trade date",
				Severity: validation.SeverityWarning, Message: "duplicate daily bar was dropped during normalization",
				RowIndex: &rowIndex, Symbol: bar.Symbol, TradeDate: bar.TradeDate,
			})
			continue
		}
		seenDates[bar.TradeDate] = true
	}

	normalized, warnings := ValidateAndSortBars(symbolValue, bars, start, end, limit)
	if limit > 0 {
		unlimited, _ := ValidateAndSortBars(symbolValue, bars, start, end, 0)
		truncatedCount := len(unlimited) - len(normalized)
		if truncatedCount > 0 {
			report.Add(validation.FieldIssue{
				Stage: validation.StageNormalize, Field: "rows",
				Code: "bars_truncated_to_limit", Expected: "all valid rows within requested limit",
				Severity: validation.SeverityInfo, Message: "valid daily bars were truncated to the requested limit",
				Count: truncatedCount,
			})
		}
	}
	return normalized, warnings, report
}

func validISOTradeDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func countSeverity(issues []validation.FieldIssue, severity validation.Severity) int {
	count := 0
	for _, item := range issues {
		if item.Severity == severity {
			count++
		}
	}
	return count
}
