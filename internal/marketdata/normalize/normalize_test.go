package normalize

import (
	"math"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func TestNormalizeSymbol(t *testing.T) {
	tests := map[string]string{"600519": "600519.SH", "000001": "000001.SZ", "830799": "830799.BJ", "600519.SH": "600519.SH"}
	for in, want := range tests {
		got, err := NormalizeSymbol(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeSymbol(%s)=(%s,%v), want %s", in, got, err, want)
		}
	}
	if _, err := NormalizeSymbol("AAPL"); err == nil {
		t.Fatal("expected invalid symbol")
	}
	for _, raw := range []string{"900901", "900901.SH", "200001.SZ", "600519.SZ", "000001.SH", "830799.SZ"} {
		if _, err := NormalizeSymbol(raw); err == nil {
			t.Errorf("NormalizeSymbol(%q) should reject unsupported B-share or mismatched exchange", raw)
		}
	}
}
func TestValidateAndSortBarsKeepsFirstValidInputForDuplicateTradeDate(t *testing.T) {
	newest := validDailyBarForNormalizationTest()
	newest.Close = 10.8
	older := newest
	older.Close = 10.2
	bars := []model.DailyBar{newest, older}

	got, warnings := ValidateAndSortBars("600519.SH", bars, "", "", 0)
	if len(got) != 1 {
		t.Fatalf("same-date duplicates must keep exactly one valid bar, got=%+v warnings=%v", got, warnings)
	}
	if got[0].Close != newest.Close {
		t.Fatalf("first valid input row must win for a duplicate trade date: kept close=%v, want=%v", got[0].Close, newest.Close)
	}
	if !containsWarning(warnings, "duplicate_trade_date_dropped") {
		t.Fatalf("expected duplicate-date warning, got %v", warnings)
	}
}

func TestValidateAndSortBars(t *testing.T) {
	v1 := int64(100)
	v2 := int64(200)
	bars := []model.DailyBar{{Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d", Open: 10, High: 12, Low: 9, Close: 11, Volume: &v1, VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney"}, {Symbol: "600519.SH", TradeDate: "2026-10-19", Period: "1d", Open: 10, High: 12, Low: 9, Close: 11, Volume: &v2, VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney"}, {Symbol: "600519.SH", TradeDate: "2026-10-21", Period: "1d", Open: 10, High: 8, Low: 9, Close: 11, Volume: &v2, VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney"}}
	got, warnings := ValidateAndSortBars("600519.SH", bars, "2026-10-19", "2026-10-20", 10)
	if len(got) != 2 {
		t.Fatalf("wanted 2 valid bars, got %d", len(got))
	}
	if got[0].TradeDate != "2026-10-19" || got[1].TradeDate != "2026-10-20" {
		t.Fatalf("bars not sorted: %#v", got)
	}
	if len(warnings) == 0 {
		t.Fatal("expected invalid bar warning")
	}
}

func TestValidateAndSortBarsRejectsMissingInvalidAndMismatchedSymbols(t *testing.T) {
	volume := int64(1000)
	base := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &volume,
		AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney",
		VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
	}
	mismatched := base
	mismatched.Symbol = "000001.SZ"
	mismatched.TradeDate = "2026-10-21"
	missing := base
	missing.Symbol = ""
	missing.TradeDate = "2026-10-22"
	invalid := base
	invalid.Symbol = "AAPL"
	invalid.TradeDate = "2026-10-23"

	got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{base, mismatched, missing, invalid}, "", "", 10)
	if len(got) != 1 || got[0].TradeDate != base.TradeDate || got[0].Symbol != "600519.SH" {
		t.Fatalf("only the matching security row should survive, got bars=%+v warnings=%v", got, warnings)
	}
	for _, warning := range []string{
		"bar_symbol_mismatch_dropped",
		"bar_with_missing_symbol_dropped",
		"bar_with_invalid_symbol_dropped",
	} {
		if !containsWarning(warnings, warning) {
			t.Errorf("missing warning %q in %v", warning, warnings)
		}
	}
}
func TestInvalidOHLCWarningIncludesDroppedRowContext(t *testing.T) {
	volume := int64(1000)
	bad := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 11, High: 10, Low: 9, Close: 9.5, Volume: &volume,
		AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney",
		VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
	}
	got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{bad}, "", "2026-10-22", 10)
	if len(got) != 0 || !containsWarning(warnings, "invalid_ohlc_bar_dropped") {
		t.Fatalf("invalid OHLC row should be dropped, got bars=%+v warnings=%v", got, warnings)
	}
	wantDetail := "invalid_ohlc_bar_detail:trade_date=2026-10-20,open=11,high=10,low=9,close=9.5"
	if !containsWarning(warnings, wantDetail) {
		t.Fatalf("expected row-level OHLC diagnostic %q, got %v", wantDetail, warnings)
	}
}

func TestBarWarningsDistinguishInformationalNoticesFromQualityLoss(t *testing.T) {
	for _, warning := range []string{
		"bars_truncated_to_limit",
		"daily_bars_reconstructed_from_recorded_revisions",
		"daily_bar_coverage_calendar_snapshot_time_unverified",
	} {
		if HasQualityDegradingBarWarnings([]string{warning}) {
			t.Fatalf("informational warning %q must not degrade otherwise valid bars", warning)
		}
	}
	if !HasQualityDegradingBarWarnings([]string{"invalid_ohlc_bar_dropped", "bars_truncated_to_limit"}) {
		t.Fatal("invalid OHLC data must still degrade the result")
	}
	if !HasQualityDegradingBarWarnings([]string{"provider_unavailable_served_from_mariadb"}) {
		t.Fatal("stale provider fallback must degrade the result")
	}
	if !HasQualityDegradingBarWarnings([]string{"daily_bar_coverage_uses_degraded_trading_calendar"}) {
		t.Fatal("genuinely degraded trading-calendar coverage must still degrade the result")
	}
}

func TestAdjustedBarsDoNotCompareUnadjustedTurnoverToAdjustedOHLC(t *testing.T) {
	volume := int64(1000)
	amount := 100000.0 // implied raw traded price 100; adjusted candle is around 10.
	bars := []model.DailyBar{{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &volume, Amount: &amount,
		AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney",
		VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
	}}
	got, warnings := ValidateAndSortBars("600519.SH", bars, "", "2026-10-21", 10)
	if len(got) != 1 || got[0].Amount == nil || *got[0].Amount != amount {
		t.Fatalf("valid adjusted candle should not be rejected by raw-price cross-check: bars=%+v warnings=%v", got, warnings)
	}
}

func TestUnadjustedBarsDegradeAmountVolumeScaleMismatchWithoutDroppingOHLC(t *testing.T) {
	volume := int64(1000)
	amount := 100000.0
	bars := []model.DailyBar{{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &volume, Amount: &amount,
		AdjustmentBasis: model.AdjustmentNone, Source: "tencent",
		VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
	}}
	got, warnings := ValidateAndSortBars("600519.SH", bars, "", "2026-10-21", 10)
	if len(got) != 1 || got[0].Close != 10.5 || got[0].Amount != nil ||
		got[0].QualityStatus != model.QualityDegraded ||
		!containsWarning(got[0].QualityReasons, "amount_volume_price_scale_mismatch") ||
		!containsWarning(warnings, "bar_amount_volume_scale_mismatch_degraded") {
		t.Fatalf("impossible optional amount scale must be cleared while preserving OHLC: bars=%+v warnings=%v", got, warnings)
	}
}

func TestQuoteRejectsInconsistentPriceScale(t *testing.T) {
	price, change, pct := 131331.0, -1857.0, -1.394
	open, high, low, prev := 133188.0, 133198.0, 131200.0, 133188.0
	volume := int64(1558000)
	amount := 2054895500.0
	q := &model.Quote{Symbol: "600519.SH", Source: "eastmoney", CurrentPrice: &price, Change: &change, ChangePercent: &pct,
		Open: &open, High: &high, Low: &low, PrevClose: &prev, Volume: &volume, Amount: &amount,
		VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid}
	if err := ValidateQuote(q); err == nil {
		t.Fatal("price/amount scale mismatch must be rejected instead of guessed and rescaled")
	}
}

func TestValidateQuoteRejectsInconsistentChangeFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*model.Quote)
	}{
		{
			name: "change amount mismatch",
			mutate: func(q *model.Quote) {
				q.Change = ptrFloat(1.5)
			},
		},
		{
			name: "change percentage mismatch",
			mutate: func(q *model.Quote) {
				q.ChangePercent = ptrFloat(10)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := validQuoteForNormalizationTest()
			tc.mutate(q)
			if err := ValidateQuote(q); err == nil {
				t.Fatal("inconsistent change fields must be rejected")
			}
		})
	}
}

func TestValidateQuoteAllowsRoundedChangePercentage(t *testing.T) {
	q := validQuoteForNormalizationTest()
	q.ChangePercent = ptrFloat(11.1) // displayed percentage may be rounded to one decimal
	if err := ValidateQuote(q); err != nil {
		t.Fatalf("provider percentage rounding within tolerance should pass: %v", err)
	}
}

func TestValidateQuoteAllowsMissingAmountAsDegradedWithoutClaimingCNY(t *testing.T) {
	q := validQuoteForNormalizationTest()
	q.Amount = nil
	q.AmountUnit = "CNY" // a provider may have hard-coded this despite returning no amount
	q.QualityStatus = model.QualityDegraded
	if err := ValidateQuote(q); err != nil {
		t.Fatalf("missing amount should not invalidate known price/volume fields: %v", err)
	}
	if q.AmountUnit != "unknown" || !containsWarning(q.QualityReasons, "amount_missing_from_provider") {
		t.Fatalf("missing amount unit must be explicit: %+v", q)
	}
}

func TestValidateQuoteRejectsNonFiniteOptionalValues(t *testing.T) {
	q := validQuoteForNormalizationTest()
	nan := math.NaN()
	q.ChangePercent = &nan
	if err := ValidateQuote(q); err == nil {
		t.Fatal("non-finite change percent must be rejected before JSON encoding")
	}
}

func TestValidateAndSortBarsKeepsOHLCWhenOptionalFieldsAreMissing(t *testing.T) {
	volume := int64(1000)
	nan := math.NaN()
	bars := []model.DailyBar{
		{Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d", Open: 10, High: 11, Low: 9, Close: 10.5, Volume: nil, Amount: nil, AdjustmentBasis: model.AdjustmentForward, Source: "tencent", VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2026-10-19", Period: "1d", Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &volume, Amount: ptrFloat(10000), ChangePercent: &nan, AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney", VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid},
	}
	got, warnings := ValidateAndSortBars("600519.SH", bars, "", "", 10)
	if len(got) != 2 || got[0].TradeDate != "2026-10-19" || got[1].TradeDate != "2026-10-20" {
		t.Fatalf("optional field gaps must not drop valid OHLC bars: %+v", got)
	}
	if got[0].QualityStatus != model.QualityDegraded || got[0].ChangePercent != nil ||
		!containsWarning(got[0].QualityReasons, "change_percent_invalid") {
		t.Fatalf("invalid optional change percent must be cleared and reported: %+v", got[0])
	}
	if got[1].QualityStatus != model.QualityDegraded || got[1].Volume != nil || got[1].Amount != nil ||
		got[1].VolumeUnit != "unknown" || got[1].AmountUnit != "unknown" ||
		!containsWarning(got[1].QualityReasons, "volume_missing_from_provider") ||
		!containsWarning(got[1].QualityReasons, "amount_missing_from_provider") {
		t.Fatalf("missing optional volume/amount must remain explicit without losing OHLC: %+v", got[1])
	}
	if got[0].Close != 10.5 || got[1].Close != 10.5 ||
		!containsWarning(warnings, "bar_change_percent_invalid_degraded") ||
		!containsWarning(warnings, "bar_volume_missing_degraded") {
		t.Fatalf("core close or degradation diagnostics were lost: bars=%+v warnings=%v", got, warnings)
	}
}

func TestValidateAndSortBarsDegradesInvalidOptionalVolumeAndAmount(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(*model.DailyBar)
		wantReason  string
		wantWarning string
	}{
		{name: "negative volume", mutate: func(bar *model.DailyBar) { bar.Volume = ptrInt64(-1) }, wantReason: "volume_invalid_or_negative", wantWarning: "bar_volume_invalid_degraded"},
		{name: "non share volume unit", mutate: func(bar *model.DailyBar) { bar.VolumeUnit = "hands" }, wantReason: "volume_unit_not_shares", wantWarning: "bar_volume_unit_unusable_degraded"},
		{name: "negative amount", mutate: func(bar *model.DailyBar) { bar.Amount = ptrFloat(-1) }, wantReason: "amount_invalid_or_negative", wantWarning: "bar_amount_invalid_degraded"},
		{name: "zero amount with nonzero volume", mutate: func(bar *model.DailyBar) { bar.Amount = ptrFloat(0) }, wantReason: "amount_volume_zero_mismatch", wantWarning: "bar_amount_volume_mismatch_degraded"},
		{name: "nonzero amount with zero volume", mutate: func(bar *model.DailyBar) { bar.Volume = ptrInt64(0) }, wantReason: "volume_amount_zero_mismatch", wantWarning: "bar_volume_amount_mismatch_degraded"},
		{name: "non CNY amount unit", mutate: func(bar *model.DailyBar) { bar.AmountUnit = "USD" }, wantReason: "amount_unit_not_cny", wantWarning: "bar_amount_unit_unusable_degraded"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bar := validDailyBarForNormalizationTest()
			tc.mutate(&bar)
			got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{bar}, "2026-10-20", "2026-10-20", 10)
			if len(got) != 1 || got[0].Close != bar.Close || got[0].QualityStatus != model.QualityDegraded ||
				!containsWarning(got[0].QualityReasons, tc.wantReason) || !containsWarning(warnings, tc.wantWarning) {
				t.Fatalf("optional field issue must degrade but preserve OHLC: bars=%+v warnings=%v", got, warnings)
			}
		})
	}
}

func TestValidateAndSortBarsStillDropsInvalidCoreContracts(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(*model.DailyBar)
		wantWarning string
	}{
		{name: "unknown adjustment basis", mutate: func(bar *model.DailyBar) { bar.AdjustmentBasis = model.AdjustmentUnknown }, wantWarning: "bar_with_unknown_or_unsupported_adjustment_dropped"},
		{name: "unsupported period", mutate: func(bar *model.DailyBar) { bar.Period = "1m" }, wantWarning: "bar_with_unsupported_period_dropped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bar := validDailyBarForNormalizationTest()
			tc.mutate(&bar)
			got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{bar}, "2026-10-20", "2026-10-20", 10)
			if len(got) != 0 || !containsWarning(warnings, tc.wantWarning) {
				t.Fatalf("invalid core bar must be rejected with %q: bars=%+v warnings=%v", tc.wantWarning, got, warnings)
			}
		})
	}
}

func TestValidateAndSortBarsDoesNotOverrideInvalidQualityWhenSourceIsMissing(t *testing.T) {
	bar := validDailyBarForNormalizationTest()
	bar.Source = ""
	bar.QualityStatus = model.QualityInvalid
	got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{bar}, "2026-10-20", "2026-10-20", 10)
	if len(got) != 0 || !containsWarning(warnings, "invalid_quality_status_bar_dropped") {
		t.Fatalf("missing source must not downgrade invalid quality into an accepted unknown bar: bars=%+v warnings=%v", got, warnings)
	}
}

func TestValidateAndSortBarsUsesInclusiveDateBoundsDeduplicatesAndKeepsNewestLimit(t *testing.T) {
	before := validDailyBarForNormalizationTest()
	before.TradeDate = "2026-10-19"
	first := validDailyBarForNormalizationTest()
	first.TradeDate = "2026-10-20"
	duplicate := first
	next := validDailyBarForNormalizationTest()
	next.TradeDate = "2026-10-21"
	last := validDailyBarForNormalizationTest()
	last.TradeDate = "2026-10-22"

	got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{before, first, duplicate, next, last}, "2026-10-20", "2026-10-22", 2)
	if len(got) != 2 || got[0].TradeDate != "2026-10-21" || got[1].TradeDate != "2026-10-22" {
		t.Fatalf("date bounds must be inclusive and limit must retain newest bars: %+v", got)
	}
	if !containsWarning(warnings, "duplicate_trade_date_dropped") || !containsWarning(warnings, "bars_truncated_to_limit") {
		t.Fatalf("expected duplicate and truncation evidence, got %v", warnings)
	}
}

func TestValidateAndSortBarsReportsBothDateRangeBoundaries(t *testing.T) {
	before := validDailyBarForNormalizationTest()
	before.TradeDate = "2026-10-19"
	inside := validDailyBarForNormalizationTest()
	inside.TradeDate = "2026-10-20"
	after := validDailyBarForNormalizationTest()
	after.TradeDate = "2026-10-21"
	bars := []model.DailyBar{before, inside, after}

	legacyBars, legacyWarnings := ValidateAndSortBars("600519.SH", bars, "2026-10-20", "2026-10-20", 0)
	if len(legacyBars) != 1 || legacyBars[0].TradeDate != "2026-10-20" {
		t.Fatalf("date range must retain only the inclusive in-range bar: %+v", legacyBars)
	}
	if !containsWarning(legacyWarnings, "bar_before_start_date_dropped") ||
		!containsWarning(legacyWarnings, "bar_after_end_date_dropped") {
		t.Fatalf("both date-bound violations must be visible in legacy warnings: %v", legacyWarnings)
	}

	reportedBars, reportedWarnings, report := ValidateAndSortBarsWithReport("600519.SH", bars, "2026-10-20", "2026-10-20", 0)
	if len(reportedBars) != len(legacyBars) || reportedBars[0].TradeDate != legacyBars[0].TradeDate {
		t.Fatalf("structured reporting changed normalized rows: legacy=%+v reported=%+v", legacyBars, reportedBars)
	}
	if len(reportedWarnings) != len(legacyWarnings) {
		t.Fatalf("structured reporting changed warning shape: legacy=%v reported=%v", legacyWarnings, reportedWarnings)
	}
	if report.WarningCount != 2 || report.TotalCount != 2 {
		t.Fatalf("out-of-range rows must be counted once each: %+v", report)
	}
	for _, issue := range report.Issues {
		if issue.Code != "out_of_range" || issue.Field != "trade_date" || issue.Severity != validation.SeverityWarning {
			t.Fatalf("unexpected date-boundary issue: %+v", issue)
		}
	}
}

func TestValidateAndSortBarsRejectsReversedDateRangeConsistently(t *testing.T) {
	bar := validDailyBarForNormalizationTest()
	got, warnings := ValidateAndSortBars("600519.SH", []model.DailyBar{bar}, "2026-10-21", "2026-10-20", 10)
	if len(got) != 0 || !containsWarning(warnings, "invalid_date_range") {
		t.Fatalf("legacy normalization must reject a reversed range: bars=%+v warnings=%v", got, warnings)
	}
	reportedBars, reportedWarnings, report := ValidateAndSortBarsWithReport("600519.SH", []model.DailyBar{bar}, "2026-10-21", "2026-10-20", 10)
	if len(reportedBars) != 0 || !containsWarning(reportedWarnings, "invalid_date_range") {
		t.Fatalf("structured normalization must reject a reversed range: bars=%+v warnings=%v", reportedBars, reportedWarnings)
	}
	if report.ErrorCount != 1 || report.TotalCount != 1 || len(report.Issues) != 1 ||
		report.Issues[0].Code != "invalid_date_range" || report.Issues[0].Field != "date_range" {
		t.Fatalf("reversed range must produce one structured request-level error: %+v", report)
	}
}

func TestValidateAndSortBarsDuplicateDateDoesNotHideInvalidRow(t *testing.T) {
	valid := validDailyBarForNormalizationTest()
	invalidDuplicate := valid
	invalidDuplicate.High = 8

	for _, rows := range [][]model.DailyBar{
		{valid, invalidDuplicate},
		{invalidDuplicate, valid},
	} {
		legacyBars, legacyWarnings := ValidateAndSortBars("600519.SH", rows, "", "", 0)
		reportedBars, reportedWarnings, report := ValidateAndSortBarsWithReport("600519.SH", rows, "", "", 0)
		if len(legacyBars) != 1 || len(reportedBars) != 1 || legacyBars[0].TradeDate != reportedBars[0].TradeDate {
			t.Fatalf("duplicate handling changed valid-row retention: legacy=%+v reported=%+v", legacyBars, reportedBars)
		}
		if !containsWarning(legacyWarnings, "invalid_ohlc_bar_dropped") ||
			!containsWarning(reportedWarnings, "invalid_ohlc_bar_dropped") {
			t.Fatalf("invalid duplicate row must retain its OHLC warning: legacy=%v reported=%v", legacyWarnings, reportedWarnings)
		}
		if containsWarning(legacyWarnings, "duplicate_trade_date_dropped") ||
			containsWarning(reportedWarnings, "duplicate_trade_date_dropped") {
			t.Fatalf("invalid duplicate row must not be double-classified as a valid duplicate: legacy=%v reported=%v", legacyWarnings, reportedWarnings)
		}
		if report.ErrorCount != 1 || report.WarningCount != 0 || report.TotalCount != 1 ||
			!containsValidationIssue(report.Issues, "open,high,low,close", "ohlc_relationship") {
			t.Fatalf("structured diagnostics must count the invalid OHLC row once: %+v", report)
		}
	}
}

func TestValidateAndSortBarsWithReportCountsInvalidRequestParametersOnce(t *testing.T) {
	bars := []model.DailyBar{validDailyBarForNormalizationTest(), validDailyBarForNormalizationTest()}
	cases := []struct {
		name, symbol, start, end, warning, field, code string
	}{
		{name: "invalid start date", symbol: "600519.SH", start: "2026-10-2", end: "2026-10-20", warning: "invalid_start_date", field: "start_date", code: "invalid_date"},
		{name: "invalid end date", symbol: "600519.SH", start: "2026-10-19", end: "2026-10-2", warning: "invalid_end_date", field: "end_date", code: "invalid_date"},
		{name: "invalid requested symbol", symbol: "AAPL", start: "2026-10-19", end: "2026-10-20", warning: "invalid_requested_symbol", field: "requested_symbol", code: "invalid_symbol"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legacyBars, legacyWarnings := ValidateAndSortBars(tc.symbol, bars, tc.start, tc.end, 0)
			reportedBars, reportedWarnings, report := ValidateAndSortBarsWithReport(tc.symbol, bars, tc.start, tc.end, 0)
			if len(legacyBars) != 0 || len(reportedBars) != 0 ||
				!containsWarning(legacyWarnings, tc.warning) || !containsWarning(reportedWarnings, tc.warning) {
				t.Fatalf("invalid request must be rejected consistently: legacy=%+v/%v reported=%+v/%v", legacyBars, legacyWarnings, reportedBars, reportedWarnings)
			}
			if report.TotalCount != 1 || report.ErrorCount != 1 || report.WarningCount != 0 || len(report.Issues) != 1 || report.Issues[0].Field != tc.field || report.Issues[0].Code != tc.code || report.Issues[0].RowIndex != nil {
				t.Fatalf("request-level validation must be counted once without a row index: %+v", report)
			}
		})
	}
}

func TestValidateAndSortBarsWithReportCountsAllRowsWhenIssueDetailsAreTruncated(t *testing.T) {
	const rowCount = 120
	bars := make([]model.DailyBar, 0, rowCount)
	baseDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < rowCount; i++ {
		bar := validDailyBarForNormalizationTest()
		bar.TradeDate = baseDate.AddDate(0, 0, i).Format("2006-01-02")
		bar.High = 8
		bars = append(bars, bar)
	}
	_, _, report := ValidateAndSortBarsWithReport("600519.SH", bars, "", "", 0)
	if report.TotalCount != rowCount || report.ErrorCount != rowCount || report.WarningCount != 0 ||
		len(report.Issues) != validation.DefaultMaxIssues || !report.Truncated {
		t.Fatalf("issue detail truncation must not lose aggregate row counts: %+v", report)
	}
}

func validDailyBarForNormalizationTest() model.DailyBar {
	volume := int64(1000)
	amount := 10000.0
	return model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, VolumeUnit: "shares", Amount: &amount, AmountUnit: "CNY",
		AdjustmentBasis: model.AdjustmentNone, Source: "eastmoney", QualityStatus: model.QualityValid,
	}
}

func ptrInt64(value int64) *int64 { return &value }

func validQuoteForNormalizationTest() *model.Quote {
	now := time.Now().UTC()
	price, change, pct, open, high, low, prev, amount := 10.0, 1.0, 100.0/9.0, 9.0, 11.0, 8.0, 9.0, 100000.0
	volume := int64(10000)
	return &model.Quote{Symbol: "600519.SH", Source: "eastmoney", CurrentPrice: &price, Change: &change, ChangePercent: &pct, Open: &open, High: &high, Low: &low, PrevClose: &prev, Volume: &volume, Amount: &amount, QuoteTime: &now, VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid}
}

func ptrFloat(value float64) *float64 { return &value }
func containsWarning(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestHandsToSharesRejectsInvalidAndOverflowValues(t *testing.T) {
	got, err := HandsToShares(34136)
	if err != nil || got != 3413600 {
		t.Fatalf("HandsToShares(34136)=(%d,%v), want 3413600", got, err)
	}
	for _, value := range []float64{-1, 1.5, math.NaN(), math.Inf(1), math.MaxFloat64} {
		if _, err := HandsToShares(value); err == nil {
			t.Errorf("HandsToShares(%v) should fail", value)
		}
	}
}

func TestRawSharesToInt64RejectsInvalidAndOverflowValues(t *testing.T) {
	got, err := RawSharesToInt64(4421640)
	if err != nil || got != 4421640 {
		t.Fatalf("RawSharesToInt64=(%d,%v), want 4421640", got, err)
	}
	for _, value := range []float64{-1, 1.5, math.NaN(), math.Inf(1), math.MaxFloat64, float64(math.MaxInt64)} {
		if _, err := RawSharesToInt64(value); err == nil {
			t.Errorf("RawSharesToInt64(%v) should fail", value)
		}
	}
}

func TestValidateAndSortBarsRejectsNonCanonicalDates(t *testing.T) {
	volume := int64(1000)
	bars := []model.DailyBar{{
		Symbol: "600519.SH", TradeDate: "2026-10-2", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, AdjustmentBasis: model.AdjustmentForward,
		Source: "eastmoney", VolumeUnit: "shares", QualityStatus: model.QualityValid,
	}}
	got, warnings := ValidateAndSortBars("600519.SH", bars, "", "2026-10-31", 10)
	if len(got) != 0 || !containsWarning(warnings, "invalid_trade_date_dropped") {
		t.Fatalf("non-canonical trade date must be dropped: bars=%+v warnings=%v", got, warnings)
	}

	if got, warnings := ValidateAndSortBars("600519.SH", bars, "2026-1-01", "2026-10-31", 10); len(got) != 0 || !containsWarning(warnings, "invalid_start_date") {
		t.Fatalf("non-canonical start date must be rejected: bars=%+v warnings=%v", got, warnings)
	}
	if got, warnings := ValidateAndSortBars("600519.SH", bars, "", "2026-10-2", 10); len(got) != 0 || !containsWarning(warnings, "invalid_end_date") {
		t.Fatalf("non-canonical end date must be rejected: bars=%+v warnings=%v", got, warnings)
	}
}

func TestValidateQuoteWithReportPreservesLegacyAmountMutation(t *testing.T) {
	quote := validQuoteForNormalizationTest()
	quote.Amount = nil
	quote.AmountUnit = "CNY"
	quote.QualityStatus = model.QualityDegraded
	report, err := ValidateQuoteWithReport(quote)
	if err != nil {
		t.Fatalf("legacy validation should accept degraded quote with missing amount: %v", err)
	}
	if !containsValidationIssue(report.Issues, "amount", "missing_optional") {
		t.Fatalf("expected structured missing amount warning, got %+v", report)
	}
	if quote.AmountUnit != "unknown" || len(quote.QualityReasons) == 0 {
		t.Fatalf("legacy amount-missing mutation was not preserved: %+v", quote)
	}
}

func TestValidateAndSortBarsWithReportPreservesLegacyOutputAndAddsRowIndex(t *testing.T) {
	volume := int64(100)
	valid := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-20", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10, Volume: &volume,
		VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentForward,
		Source: "eastmoney", QualityStatus: model.QualityValid,
	}
	invalid := valid
	invalid.TradeDate = "2026-10-21"
	invalid.High = 8
	legacyBars, legacyWarnings := ValidateAndSortBars("600519.SH", []model.DailyBar{valid, invalid}, "", "2026-10-22", 10)
	reportedBars, reportedWarnings, report := ValidateAndSortBarsWithReport("600519.SH", []model.DailyBar{valid, invalid}, "", "2026-10-22", 10)
	if len(legacyBars) != len(reportedBars) || len(legacyWarnings) != len(reportedWarnings) {
		t.Fatalf("reporting changed legacy result shape: legacy=%+v/%v reported=%+v/%v", legacyBars, legacyWarnings, reportedBars, reportedWarnings)
	}
	if len(reportedBars) != 1 || reportedBars[0].TradeDate != "2026-10-20" {
		t.Fatalf("legacy filtering behavior changed: %+v", reportedBars)
	}
	found := false
	for _, item := range report.Issues {
		if item.Field == "open,high,low,close" && item.RowIndex != nil && *item.RowIndex == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected row-indexed OHLC issue, got %+v", report.Issues)
	}
}

func containsValidationIssue(issues []validation.FieldIssue, field, code string) bool {
	for _, item := range issues {
		if item.Field == field && item.Code == code {
			return true
		}
	}
	return false
}

func TestValidateAndSortBarsWithReportCountsDuplicateAndLimitRows(t *testing.T) {
	volume := int64(1000)
	amount := 10000.0
	makeBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600519.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &volume, Amount: &amount,
			AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney",
			VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
		}
	}
	bars := []model.DailyBar{
		makeBar("2026-10-19"),
		makeBar("2026-10-19"),
		makeBar("2026-10-20"),
		makeBar("2026-10-21"),
	}
	got, _, report := ValidateAndSortBarsWithReport("600519.SH", bars, "2026-10-19", "2026-10-21", 1)
	if len(got) != 1 || got[0].TradeDate != "2026-10-21" {
		t.Fatalf("unexpected normalized bars: %+v", got)
	}
	if report.WarningCount != 1 {
		t.Fatalf("warning_count=%d, want 1 (duplicate row only)", report.WarningCount)
	}
	if report.InfoCount != 2 || report.TotalCount != 3 {
		t.Fatalf("report counts total=%d warning=%d info=%d, want 3/1/2", report.TotalCount, report.WarningCount, report.InfoCount)
	}
	foundDuplicate, foundLimit := false, false
	for _, issue := range report.Issues {
		switch issue.Code {
		case "duplicate_trade_date_dropped":
			foundDuplicate = issue.Stage == validation.StageNormalize && issue.RowIndex != nil && *issue.RowIndex == 1
		case "bars_truncated_to_limit":
			foundLimit = issue.Stage == validation.StageNormalize && issue.Count == 2 && issue.Severity == validation.SeverityInfo
		}
	}
	if !foundDuplicate || !foundLimit {
		t.Fatalf("missing structured duplicate/limit diagnostics: %+v", report.Issues)
	}
}
