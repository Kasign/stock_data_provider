package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func TestTushareDailyBarsNormalizesHandsAndThousandCNY(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("request method = %s, want POST", r.Method)
		}
		rawBody, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if !strings.Contains(string(rawBody), "\"api_name\":\"daily\"") {
			t.Errorf("unexpected Tushare request body: %s", string(rawBody))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"msg":"","data":{"fields":["ts_code","trade_date","open","high","low","close","pct_chg","vol","amount"],"items":[["600519.SH","20261028",10.123456789,11.234567891,9.012345678,10.987654321,1.0,100,100.123456789]]}}`)
	}))
	defer server.Close()

	client := NewTushareConfigured(0, server.URL, "test-token")
	bars, err := client.FetchDailyBars(context.Background(), "600519.SH", "2026-10-28", "2026-10-28", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("FetchDailyBars() error = %v", err)
	}
	if len(bars) != 1 {
		t.Fatalf("bars count = %d, want 1", len(bars))
	}
	bar := bars[0]
	if bar.Volume == nil || *bar.Volume != 10000 || bar.VolumeUnit != "shares" {
		t.Fatalf("Tushare vol is in hands and must normalize to shares: %+v", bar)
	}
	if bar.RawVolume == nil || *bar.RawVolume != 100 || bar.RawVolumeUnit != "hands" {
		t.Fatalf("raw volume provenance must be retained: %+v", bar)
	}
	if bar.Amount == nil || *bar.Amount != 100123.456789 || bar.AmountUnit != "CNY" {
		t.Fatalf("Tushare amount is in thousand CNY and must normalize to CNY: %+v", bar)
	}
	if bar.RawAmount == nil || *bar.RawAmount != 100.123456789 || bar.RawAmountUnit != "thousand_CNY" || bar.RawAmountField != "amount" {
		t.Fatalf("raw amount provenance must be retained: %+v", bar)
	}
	if bar.QualityStatus != model.QualityValid {
		t.Fatalf("quality status = %s, want valid", bar.QualityStatus)
	}
	wantProviderTime := time.Date(2026, 10, 28, 17, 0, 0, 0, providerMarketLocation()).UTC()
	if bar.ProviderTime == nil || !bar.ProviderTime.Equal(wantProviderTime) {
		t.Fatalf("Tushare daily bar should carry the documented 17:00 availability upper bound: got=%v want=%s", bar.ProviderTime, wantProviderTime)
	}
	if bar.ExactValues == nil || bar.ExactValues.Open != "10.123456789" || bar.ExactValues.High != "11.234567891" ||
		bar.ExactValues.Low != "9.012345678" || bar.ExactValues.Close != "10.987654321" ||
		bar.ExactValues.RawVolume != "100" || bar.ExactValues.RawAmount == nil || *bar.ExactValues.RawAmount != "100.123456789" ||
		bar.ExactValues.AmountCNY == nil || *bar.ExactValues.AmountCNY != "100123.456789" ||
		bar.ExactValues.AmountCNYEvidence == nil ||
		bar.ExactValues.AmountCNYEvidence.SourceToken != "100.123456789" ||
		bar.ExactValues.AmountCNYEvidence.UnitConversionFactor != "1000" ||
		bar.ExactValues.ChangePercent == nil || *bar.ExactValues.ChangePercent != "1" ||
		bar.ExactValues.ChangePercentSourceField != "pct_chg" ||
		bar.ExactValues.ChangePercentEvidence == nil ||
		bar.ExactValues.ChangePercentEvidence.SourceToken != "1.0" ||
		bar.ExactValues.ChangePercentEvidence.SourceFractionDigits == nil ||
		*bar.ExactValues.ChangePercentEvidence.SourceFractionDigits != 1 {
		t.Fatalf("Tushare exact source decimals or thousand-CNY conversion were not retained: %+v", bar.ExactValues)
	}
}


func TestTushareDailyAvailabilityUpperBoundWaitsForDocumentedUpdateWindow(t *testing.T) {
	beforeReady := time.Date(2026, 10, 28, 16, 59, 59, 0, providerMarketLocation())
	if got := tushareDailyAvailabilityUpperBound("2026-10-28", beforeReady); got != nil {
		t.Fatalf("daily bar must not claim availability before the documented update window ends: %s", got)
	}

	afterReady := time.Date(2026, 10, 28, 17, 0, 1, 0, providerMarketLocation())
	got := tushareDailyAvailabilityUpperBound("2026-10-28", afterReady)
	want := time.Date(2026, 10, 28, 17, 0, 0, 0, providerMarketLocation()).UTC()
	if got == nil || !got.Equal(want) {
		t.Fatalf("availability upper bound = %v, want %s", got, want)
	}
	if got := tushareDailyAvailabilityUpperBound("invalid-date", afterReady); got != nil {
		t.Fatalf("invalid trade date must not produce a source availability time: %s", got)
	}
	if got := tushareDailyAvailabilityUpperBound("2026-10-28", time.Time{}); got != nil {
		t.Fatalf("missing collection audit time must not produce an availability upper bound: %s", got)
	}
}

func TestTushareDailyBarsMissingAmountStaysNullAndUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"msg":"","data":{"fields":["ts_code","trade_date","open","high","low","close","pct_chg","vol","amount"],"items":[["600519.SH","20261028",10,11,9,10,1.0,100,null]]}}`)
	}))
	defer server.Close()

	client := NewTushareConfigured(0, server.URL, "test-token")
	bars, err := client.FetchDailyBars(context.Background(), "600519.SH", "2026-10-28", "2026-10-28", 10, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("FetchDailyBars() error = %v", err)
	}
	if len(bars) != 1 {
		t.Fatalf("bars count = %d, want 1", len(bars))
	}
	bar := bars[0]
	if bar.Amount != nil || bar.AmountUnit != "unknown" {
		t.Fatalf("missing amount must remain null with unknown unit: %+v", bar)
	}
	if bar.QualityStatus != model.QualityDegraded {
		t.Fatalf("missing amount must degrade quality, got %s", bar.QualityStatus)
	}
	if !containsProviderReason(bar.QualityReasons, "amount_missing_from_provider") {
		t.Fatalf("missing amount reason not recorded: %v", bar.QualityReasons)
	}
}

func containsProviderReason(reasons []string, expected string) bool {
	for _, reason := range reasons {
		if reason == expected {
			return true
		}
	}
	return false
}

func TestTushareDailyBarsReportsFieldAndRowForParseFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"msg":"","data":{"fields":["ts_code","trade_date","open","high","low","close","pct_chg","vol","amount"],"items":[["600519.SH","20261028",10,11,9,"bad",1.0,100,100]]}}`)
	}))
	defer server.Close()

	ctx := validation.WithReporter(context.Background(), validation.NewReporter(20))
	client := NewTushareConfigured(0, server.URL, "test-token")
	if _, err := client.FetchDailyBars(ctx, "600519.SH", "2026-10-28", "2026-10-28", 10, model.AdjustmentNone); err == nil {
		t.Fatal("expected invalid close field to fail parsing")
	}
	report := validation.ReporterFromContext(ctx).Snapshot()
	for _, issue := range report.Issues {
		if issue.Field == "close" && issue.ProviderField == "close" &&
			issue.Stage == validation.StageParse && issue.Code == "invalid_number" &&
			issue.RowIndex != nil && *issue.RowIndex == 0 {
			return
		}
	}
	t.Fatalf("expected close field diagnostic with original row index, got %+v", report.Issues)
}

func TestTushareDailyBarsReportsDateAndNormalizationRejections(t *testing.T) {
	tests := []struct {
		name       string
		items      string
		wantCode   string
		wantRow    int
		start, end string
	}{
		{
			name:     "date outside requested range",
			items:    `[["600519.SH","20261027",10,11,9,10,1.0,100,100]]`,
			wantCode: "date_out_of_requested_range", wantRow: 0,
			start: "2026-10-28", end: "2026-10-28",
		},
		{
			name:     "duplicate trade date",
			items:    `[["600519.SH","20261028",10,11,9,10,1.0,100,100],["600519.SH","20261028",10,11,9,10,1.0,100,100]]`,
			wantCode: "duplicate_trade_date", wantRow: 1,
			start: "2026-10-28", end: "2026-10-28",
		},
		{
			name:     "fractional hand volume cannot normalize",
			items:    `[["600519.SH","20261028",10,11,9,10,1.0,0.1,100]]`,
			wantCode: "normalization_error", wantRow: 0,
			start: "2026-10-28", end: "2026-10-28",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"code":0,"msg":"","data":{"fields":["ts_code","trade_date","open","high","low","close","pct_chg","vol","amount"],"items":%s}}`, tc.items)
			}))
			defer server.Close()

			ctx := validation.WithReporter(context.Background(), validation.NewReporter(20))
			client := NewTushareConfigured(0, server.URL, "test-token")
			if _, err := client.FetchDailyBars(ctx, "600519.SH", tc.start, tc.end, 10, model.AdjustmentNone); err == nil {
				t.Fatal("expected rejected Tushare daily response")
			}
			report := validation.ReporterFromContext(ctx).Snapshot()
			for _, issue := range report.Issues {
				if issue.Stage == validation.StageParse && issue.Field == "trade_date" && issue.Code == tc.wantCode &&
					issue.RowIndex != nil && *issue.RowIndex == tc.wantRow {
					return
				}
				if tc.wantCode == "normalization_error" && issue.Stage == validation.StageParse &&
					issue.Field == "volume" && issue.Code == tc.wantCode &&
					issue.RowIndex != nil && *issue.RowIndex == tc.wantRow {
					return
				}
			}
			t.Fatalf("expected %s at original row %d, got %+v", tc.wantCode, tc.wantRow, report.Issues)
		})
	}
}
