package provider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

type fakeBaostockClient struct {
	rows      []baostock.DailyKLine
	err       error
	gotCode   string
	gotStart  string
	gotEnd    string
	gotAdjust string
}

func (f *fakeBaostockClient) QueryDailyKLines(_ context.Context, code, startDate, endDate, adjustFlag string) ([]baostock.DailyKLine, error) {
	f.gotCode, f.gotStart, f.gotEnd, f.gotAdjust = code, startDate, endDate, adjustFlag
	return f.rows, f.err
}

func TestBaostockDailyBarsNormalizesAmountsAndAdjustmentMetadata(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sh.600519", Open: "1331.8800", High: "1331.9800",
		Low: "1302.3600", Close: "1309.6900", PreClose: "1331.8800",
		Volume: "3351400.000", Amount: "4403823070.0000", AdjustFlag: "2",
		Turn: "0.18", TradeStatus: "1", PctChg: "-1.66", IsST: "0",
	}}}
	p := NewBaostock(client)
	bars, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-09-02", "2026-10-21", 31, model.AdjustmentForward)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 1 {
		t.Fatalf("bars=%+v", bars)
	}
	bar := bars[0]
	if client.gotCode != "sh.600519" || client.gotAdjust != "2" {
		t.Fatalf("query code/adjust flag=%q/%q", client.gotCode, client.gotAdjust)
	}
	if client.gotStart != "2026-09-02" || client.gotEnd != "2026-10-21" {
		t.Fatalf("query date range=%s..%s", client.gotStart, client.gotEnd)
	}
	if *bar.Volume != 3351400 || bar.RawVolumeUnit != "shares" || bar.VolumeUnit != "shares" {
		t.Fatalf("volume unit/normalization mismatch: %+v", bar)
	}
	if bar.Amount == nil || *bar.Amount != 4403823070 || bar.AmountUnit != "CNY" || bar.RawAmountUnit != "CNY" {
		t.Fatalf("amount unit/normalization mismatch: %+v", bar)
	}
	if bar.AdjustmentBasis != model.AdjustmentForward || bar.AdjustmentMethod != "baostock_pct_change" {
		t.Fatalf("adjustment metadata=%s/%s", bar.AdjustmentBasis, bar.AdjustmentMethod)
	}
	if bar.ChangePercent == nil || *bar.ChangePercent != -1.66 || bar.QualityStatus != model.QualityDegraded {
		t.Fatalf("forward-adjusted BaoStock bars without a reference date must be degraded: %+v", bar)
	}
	if bar.ExactValues == nil || bar.ExactValues.ChangePercent == nil ||
		*bar.ExactValues.ChangePercent != "-1.66" ||
		bar.ExactValues.ChangePercentSourceField != "pctChg" ||
		bar.ExactValues.ChangePercentEvidence == nil ||
		bar.ExactValues.ChangePercentEvidence.SourceToken != "-1.66" {
		t.Fatalf("BaoStock source change-percent evidence was not retained: %+v", bar.ExactValues)
	}
	if !containsReason(bar.QualityReasons, "daily_bar_adjustment_reference_date_unverified") {
		t.Fatalf("missing adjustment reference reason: %+v", bar.QualityReasons)
	}
}

func TestBaostockMissingAmountIsDegradedAndNeverEstimated(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sz.000001", Open: "10", High: "10.2",
		Low: "9.8", Close: "10.1", Volume: "100000", Amount: "",
		AdjustFlag: "3", TradeStatus: "1",
	}}}
	p := NewBaostock(client)
	bars, err := p.FetchDailyBars(context.Background(), "000001.SZ", "2026-10-21", "2026-10-21", 20, model.AdjustmentNone)
	if err != nil {
		t.Fatal(err)
	}
	bar := bars[0]
	if bar.Amount != nil || bar.RawAmount != nil || bar.AmountUnit != "unknown" || bar.RawAmountUnit != "" {
		t.Fatalf("missing amount must remain explicit: %+v", bar)
	}
	if bar.QualityStatus != model.QualityDegraded {
		t.Fatalf("missing amount must degrade quality, got %s", bar.QualityStatus)
	}
	if client.gotAdjust != "3" {
		t.Fatalf("unadjusted query must use flag 3, got %q", client.gotAdjust)
	}
}

func TestBaostockDailyBarsSortsAndRespectsLimitWithExplicitRange(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{
		{
			Date: "2026-10-21", Code: "sh.600519", Open: "11", High: "12", Low: "10", Close: "11.5",
			Volume: "1100", Amount: "12650", AdjustFlag: "2",
		},
		{
			Date: "2026-10-19", Code: "sh.600519", Open: "10", High: "11", Low: "9", Close: "10.5",
			Volume: "1000", Amount: "10500", AdjustFlag: "2",
		},
		{
			Date: "2026-10-20", Code: "sh.600519", Open: "10.5", High: "11.5", Low: "10", Close: "11",
			Volume: "1000", Amount: "11000", AdjustFlag: "2",
		},
	}}
	p := NewBaostock(client)
	bars, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-10-19", "2026-10-21", 2, model.AdjustmentForward)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 {
		t.Fatalf("explicit date range must still respect limit=2, got %d rows: %+v", len(bars), bars)
	}
	if bars[0].TradeDate != "2026-10-20" || bars[1].TradeDate != "2026-10-21" {
		t.Fatalf("expected newest two bars sorted ascending, got %s, %s", bars[0].TradeDate, bars[1].TradeDate)
	}
	for _, bar := range bars {
		if bar.QualityStatus != model.QualityDegraded || !containsReason(bar.QualityReasons, "daily_bar_adjustment_reference_date_unverified") {
			t.Fatalf("forward-adjusted BaoStock bars without a reference date must be degraded: %+v", bar)
		}
		if containsReason(bar.QualityReasons, "bars_truncated_to_limit") {
			t.Fatalf("intentional limit truncation must not add a quality reason: %+v", bar.QualityReasons)
		}
	}
}

func TestBaostockRejectsAdjustmentMismatch(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sh.600519", Open: "10", High: "10.2",
		Low: "9.8", Close: "10.1", Volume: "1000", Amount: "10000", AdjustFlag: "3",
	}}}
	p := NewBaostock(client)
	_, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-10-21", "2026-10-21", 20, model.AdjustmentForward)
	if err == nil {
		t.Fatal("BaoStock must not relabel unadjusted results as forward adjusted")
	}
}

func TestBaostockRejectsBeijingExchangeUntilVerified(t *testing.T) {
	p := NewBaostock(&fakeBaostockClient{})
	if _, err := p.FetchDailyBars(context.Background(), "430047.BJ", "2026-10-01", "2026-10-21", 20, model.AdjustmentForward); err == nil {
		t.Fatal("BaoStock BJ support must not be assumed")
	}
}

func TestBaostockReturnsUpstreamFailure(t *testing.T) {
	client := &fakeBaostockClient{err: errors.New("fake upstream unavailable")}
	p := NewBaostock(client)
	_, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-10-01", "2026-10-21", 20, model.AdjustmentForward)
	if err == nil || err.Error() != "fake upstream unavailable" {
		t.Fatalf("expected upstream error, got %v", err)
	}
}

func TestBaostockPreservesExplicitDateRange(t *testing.T) {
	now := time.Date(2026, 10, 22, 15, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	start, end, err := baostockDateRange("2026-09-02", "2026-10-21", 31, now)
	if err != nil {
		t.Fatal(err)
	}
	if start != "2026-09-02" || end != "2026-10-21" {
		t.Fatalf("date range=%s..%s", start, end)
	}
	start, end, err = baostockDateRange("", "2026-10-21", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	if start != "2026-05-24" || end != "2026-10-21" {
		t.Fatalf("implicit bounded date range=%s..%s", start, end)
	}
}

func TestBaostockRejectsInvalidOHLC(t *testing.T) {
	tests := []struct {
		name  string
		open  string
		high  string
		low   string
		close string
	}{
		{name: "open above high", open: "10.3", high: "10.2", low: "9.8", close: "10.1"},
		{name: "low above high", open: "10.0", high: "9.9", low: "10.1", close: "10.0"},
		{name: "close below low", open: "10.0", high: "10.2", low: "9.8", close: "9.7"},
		{name: "close above high", open: "10.0", high: "10.2", low: "9.8", close: "10.3"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
				Date: "2026-10-21", Code: "sh.600519",
				Open: tc.open, High: tc.high, Low: tc.low, Close: tc.close,
				Volume: "1000", Amount: "10000", AdjustFlag: "2",
			}}}
			p := NewBaostock(client)
			_, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-10-01", "2026-10-21", 20, model.AdjustmentForward)
			if err == nil || !strings.Contains(err.Error(), "OHLC invariant") {
				t.Fatalf("异常 OHLC 必须被拒绝，实际错误：%v", err)
			}
		})
	}
}

func TestBaostockRejectsDuplicateTradeDates(t *testing.T) {
	row := baostock.DailyKLine{
		Date: "2026-10-21", Code: "sh.600519",
		Open: "10.0", High: "10.2", Low: "9.8", Close: "10.1",
		Volume: "1000", Amount: "10000", AdjustFlag: "2",
	}
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{row, row}}
	p := NewBaostock(client)
	_, err := p.FetchDailyBars(context.Background(), "600519.SH", "2026-10-01", "2026-10-21", 20, model.AdjustmentForward)
	if err == nil || !strings.Contains(err.Error(), "duplicate trade date") {
		t.Fatalf("重复交易日必须被拒绝，实际错误：%v", err)
	}
}

func TestBaostockParseIssueIncludesRowAndField(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sh.600519", Open: "1331.88", High: "1331.98",
		Low: "1302.36", Close: "bad", Volume: "3351400", Amount: "4403823070", AdjustFlag: "2",
	}}}
	reporter := validation.NewReporter(20)
	ctx := validation.WithReporter(context.Background(), reporter)
	provider := NewBaostock(client)
	if _, err := provider.FetchDailyBars(ctx, "600519.SH", "2026-10-21", "2026-10-21", 10, model.AdjustmentForward); err == nil {
		t.Fatal("expected invalid close to reject the BaoStock response")
	}
	found := false
	for _, issue := range reporter.Snapshot().Issues {
		if issue.Field == "close" && issue.Code == "invalid_number" && issue.RowIndex != nil && *issue.RowIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected close parse issue at row 0, got %+v", reporter.Snapshot().Issues)
	}
}

func containsReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func TestBaostockDailyBarsReportsUnsupportedRawCellType(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sh.600519",
		FieldIssues: []baostock.DailyKLineFieldIssue{{
			SourceField: "close", Code: "invalid_field", ActualType: "object", Preview: "object",
		}},
	}}}
	reporter := validation.NewReporter(20)
	ctx := validation.WithReporter(context.Background(), reporter)
	_, err := NewBaostock(client).FetchDailyBars(ctx, "600519.SH", "2026-10-21", "2026-10-21", 10, model.AdjustmentForward)
	if err == nil {
		t.Fatal("unsupported raw close cell type must reject the BaoStock response")
	}
	found := false
	for _, issue := range reporter.Snapshot().Issues {
		if issue.Field == "close" && issue.ProviderField == "close" && issue.Code == "invalid_field" &&
			issue.ActualType == "object" && issue.RowIndex != nil && *issue.RowIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected raw close cell type issue at row 0, got %+v", reporter.Snapshot().Issues)
	}
}

func TestBaostockDailyBarsReportsOutOfRangeDate(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-22", Code: "sh.600519", Open: "10", High: "10.2",
		Low: "9.8", Close: "10.1", Volume: "1000", Amount: "10000", AdjustFlag: "2",
	}}}
	reporter := validation.NewReporter(20)
	ctx := validation.WithReporter(context.Background(), reporter)
	_, err := NewBaostock(client).FetchDailyBars(ctx, "600519.SH", "2026-10-01", "2026-10-21", 20, model.AdjustmentForward)
	if err == nil {
		t.Fatal("out-of-range date must reject the BaoStock response")
	}
	found := false
	for _, issue := range reporter.Snapshot().Issues {
		if issue.Field == "trade_date" && issue.Code == "date_out_of_requested_range" &&
			issue.RowIndex != nil && *issue.RowIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected out-of-range date issue at row 0, got %+v", reporter.Snapshot().Issues)
	}
}

func TestBaostockDailyBarsReportsMissingOptionalAmount(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-10-21", Code: "sz.000001", Open: "10", High: "10.2",
		Low: "9.8", Close: "10.1", Volume: "1000", Amount: "", AdjustFlag: "3",
	}}}
	reporter := validation.NewReporter(20)
	ctx := validation.WithReporter(context.Background(), reporter)
	bars, err := NewBaostock(client).FetchDailyBars(ctx, "000001.SZ", "2026-10-21", "2026-10-21", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 1 || bars[0].Amount != nil || bars[0].QualityStatus != model.QualityDegraded {
		t.Fatalf("missing amount must remain absent and degraded: %+v", bars)
	}
	found := false
	for _, issue := range reporter.Snapshot().Issues {
		if issue.Field == "amount" && issue.ProviderField == "amount" &&
			issue.Code == "missing_optional_value" && issue.RowIndex != nil && *issue.RowIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected optional amount issue at row 0, got %+v", reporter.Snapshot().Issues)
	}
}

func TestBaostockHistoricalSuspensionOnlyConfirmsFullDaySuspension(t *testing.T) {
	for _, tc := range []struct {
		name        string
		tradeStatus string
		want        model.SuspensionStatus
		wantErr     bool
	}{
		{name: "full-day suspension", tradeStatus: "0", want: model.SuspensionStatusSuspended},
		{name: "trading occurred but intraday status unknown", tradeStatus: "1", want: model.SuspensionStatusUnknown, wantErr: true},
		{name: "missing status", tradeStatus: "", want: model.SuspensionStatusUnknown, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
				Date: "2026-10-21", Code: "sh.600519", TradeStatus: tc.tradeStatus,
			}}}
			got, err := NewBaostock(client).FetchHistoricalSuspension(context.Background(), "600519.SH", "2026-10-21")
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("status=%q err=%v want=%q wantErr=%v", got, err, tc.want, tc.wantErr)
			}
			if client.gotAdjust != "3" || client.gotCode != "sh.600519" {
				t.Fatalf("unexpected BaoStock query: %+v", client)
			}
		})
	}
}
