package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

const tickflowVolumeFixture = 1234567.0

func TestTickFlowFetchQuoteNormalizesVolumeFromHands(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/quotes" || r.URL.Query().Get("symbols") != "600519.SH" {
			t.Errorf("unexpected quote request: %s %s", r.Method, r.URL.String())
		}
		if r.Header.Get("x-api-key") != "test-api-key" {
			t.Error("TickFlow API key header missing")
		}
		row := map[string]any{
			"symbol": "600519.SH", "name": "贵州茅台",
			"last_price": 101.0, "prev_close": 100.0,
			"open": 100.0, "high": 102.0, "low": 99.0,
			"volume": tickflowVolumeFixture, "amount": 12345678900.0,
			"timestamp": time.Now().UTC().Add(-time.Minute).UnixMilli(),
			"ext":       map[string]any{"change_amount": 1.0, "change_pct": 0.01},
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []map[string]any{row}})
	}))
	defer server.Close()

	provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
	got, err := provider.FetchQuote(context.Background(), "600519.SH")
	if err != nil {
		t.Fatal(err)
	}
	if got.Volume == nil || *got.Volume != int64(tickflowVolumeFixture*100) {
		t.Fatalf("TickFlow quote volume should convert hands to shares: %+v", got.Volume)
	}
	if got.RawVolume == nil || *got.RawVolume != tickflowVolumeFixture ||
		got.RawVolumeUnit != "hands" || got.VolumeUnit != "shares" {
		t.Fatalf("TickFlow quote volume metadata is inconsistent: raw=%v raw_unit=%q unit=%q", got.RawVolume, got.RawVolumeUnit, got.VolumeUnit)
	}
	if got.QualityStatus != model.QualityValid {
		t.Fatalf("complete quote fixture should have valid quality: %+v", got.QualityReasons)
	}
}

func TestTickFlowFetchDailyBarsNormalizesVolumeFromHands(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(location).AddDate(0, 0, -1)
	dateISO := date.Format("2006-01-02")
	timestamp := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, location).UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/klines" || r.URL.Query().Get("symbol") != "600519.SH" {
			t.Errorf("unexpected K-line request: %s %s", r.Method, r.URL.String())
		}
		if r.Header.Get("x-api-key") != "test-api-key" {
			t.Error("TickFlow API key header missing")
		}
		if r.URL.Query().Get("start_time") == "" || r.URL.Query().Get("end_time") == "" {
			t.Error("K-line date interval query is missing")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"timestamp": []int64{timestamp},
			"open":      []float64{100}, "high": []float64{102}, "low": []float64{99}, "close": []float64{101},
			"volume": []float64{tickflowVolumeFixture}, "amount": []float64{12345678900}, "prev_close": []float64{100},
		}})
	}))
	defer server.Close()

	provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
	bars, err := provider.FetchDailyBars(context.Background(), "600519.SH", dateISO, dateISO, 10, model.AdjustmentNone)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 1 {
		t.Fatalf("expected one daily bar, got %+v", bars)
	}
	if bars[0].Volume == nil || *bars[0].Volume != int64(tickflowVolumeFixture*100) {
		t.Fatalf("TickFlow daily volume should convert hands to shares: %+v", bars[0].Volume)
	}
	if bars[0].RawVolume == nil || *bars[0].RawVolume != tickflowVolumeFixture ||
		bars[0].RawVolumeUnit != "hands" || bars[0].VolumeUnit != "shares" {
		t.Fatalf("TickFlow daily volume metadata is inconsistent: raw=%v raw_unit=%q unit=%q", bars[0].RawVolume, bars[0].RawVolumeUnit, bars[0].VolumeUnit)
	}
	if bars[0].QualityStatus != model.QualityValid {
		t.Fatalf("complete daily fixture should have valid quality: %+v", bars[0].QualityReasons)
	}
}

func TestTickFlowDailyBarsDerivesChangeAfterChronologicalSort(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(location)
	previousDay := time.Date(today.Year(), today.Month(), today.Day()-3, 12, 0, 0, 0, location)
	latestDay := previousDay.AddDate(0, 0, 1)
	previousDate := previousDay.Format("2006-01-02")
	latestDate := latestDay.Format("2006-01-02")

	// 故意按时间倒序返回，且整个 prev_close 数组缺失，确保回算使用排序后的前一交易日收盘价。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"timestamp": []int64{latestDay.UnixMilli(), previousDay.UnixMilli()},
			"open":      []float64{108, 99}, "high": []float64{112, 102}, "low": []float64{107, 98}, "close": []float64{110, 100},
			"volume": []float64{1000, 2000}, "amount": []float64{11000000, 20000000},
		}})
	}))
	defer server.Close()

	provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
	bars, err := provider.FetchDailyBars(context.Background(), "600519.SH", previousDate, latestDate, 10, model.AdjustmentNone)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 || bars[0].TradeDate != previousDate || bars[1].TradeDate != latestDate {
		t.Fatalf("bars must be sorted chronologically: %+v", bars)
	}
	if bars[0].ChangePercent != nil {
		t.Fatalf("first bar without provider prev_close must not invent a change: %+v", bars[0])
	}
	if bars[1].ChangePercent == nil || *bars[1].ChangePercent != 10 {
		t.Fatalf("expected 10%% change based on the prior chronological close, got %+v", bars[1].ChangePercent)
	}
	if bars[0].QualityStatus != model.QualityDegraded || bars[1].QualityStatus != model.QualityDegraded {
		t.Fatalf("change derived without provider prev_close must be degraded: first=%s latest=%s", bars[0].QualityStatus, bars[1].QualityStatus)
	}
	if !containsTickFlowReason(bars[1].QualityReasons, "provider_change_percent_derived_from_previous_chronological_close") {
		t.Fatalf("derived change quality reason missing: %+v", bars[1].QualityReasons)
	}
}

func TestTickFlowDailyBarsDegradesMismatchedOptionalArrays(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(location)
	day1 := time.Date(today.Year(), today.Month(), today.Day()-3, 12, 0, 0, 0, location)
	day2 := day1.AddDate(0, 0, 1)
	for _, field := range []string{"volume", "amount", "prev_close"} {
		t.Run(field, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data := map[string]any{
					"timestamp": []int64{day1.UnixMilli(), day2.UnixMilli()},
					"open":      []float64{100, 101}, "high": []float64{102, 103}, "low": []float64{99, 100}, "close": []float64{101, 102},
					"volume": []float64{1000, 2000}, "amount": []float64{10000, 20000},
					"prev_close": []float64{100, 101},
				}
				data[field] = []float64{100}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
			}))
			defer server.Close()

			provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
			reporter := validation.NewReporter(validation.DefaultMaxIssues)
			ctx := validation.WithReporter(context.Background(), reporter)
			bars, err := provider.FetchDailyBars(ctx, "600519.SH", day1.Format("2006-01-02"), day2.Format("2006-01-02"), 10, model.AdjustmentNone)
			if err != nil {
				t.Fatalf("mismatched optional %s array must not reject OHLC: %v", field, err)
			}
			if len(bars) != 2 || bars[0].Open != 100 || bars[1].Close != 102 {
				t.Fatalf("valid OHLC rows were not retained: %+v", bars)
			}
			if reporter.Snapshot().ErrorCount != 0 || reporter.Snapshot().WarningCount == 0 {
				t.Fatalf("optional %s array mismatch must only produce warnings: %+v", field, reporter.Snapshot())
			}
		})
	}
}

func TestTickFlowMissingOptionalArraysRetainsOHLC(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(location).AddDate(0, 0, -1)
	dateISO := date.Format("2006-01-02")
	timestamp := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, location).UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"timestamp": []int64{timestamp},
			"open":      []float64{100}, "high": []float64{102}, "low": []float64{99}, "close": []float64{101},
		}})
	}))
	defer server.Close()

	provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
	reporter := validation.NewReporter(validation.DefaultMaxIssues)
	ctx := validation.WithReporter(context.Background(), reporter)
	bars, err := provider.FetchDailyBars(ctx, "600519.SH", dateISO, dateISO, 8, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("missing optional arrays must not reject OHLC: %v", err)
	}
	if len(bars) != 1 || bars[0].Volume != nil || bars[0].Amount != nil || bars[0].QualityStatus != model.QualityDegraded {
		t.Fatalf("expected retained OHLC with missing optional fields: %+v", bars)
	}
	if reporter.Snapshot().ErrorCount != 0 {
		t.Fatalf("missing optional arrays must only produce warnings: %+v", reporter.Snapshot())
	}
}

func TestTickFlowFetchDailyBarsDegradesInconsistentOptionalAmount(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(location).AddDate(0, 0, -1)
	dateISO := date.Format("2006-01-02")
	timestamp := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, location).UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"timestamp": []int64{timestamp},
			"open":      []float64{100}, "high": []float64{102}, "low": []float64{99}, "close": []float64{101},
			"volume": []float64{tickflowVolumeFixture}, "amount": []float64{123456789},
			"prev_close": []float64{100},
		}})
	}))
	defer server.Close()

	provider := NewTickFlowConfigured(2*time.Second, server.URL, "", "test-api-key")
	reporter := validation.NewReporter(validation.DefaultMaxIssues)
	ctx := validation.WithReporter(context.Background(), reporter)
	bars, err := provider.FetchDailyBars(ctx, "600519.SH", dateISO, dateISO, 8, model.AdjustmentNone)
	if err != nil {
		t.Fatalf("invalid optional amount must not reject OHLC: %v", err)
	}
	if len(bars) != 1 || bars[0].Amount != nil || bars[0].Volume == nil || bars[0].QualityStatus != model.QualityDegraded {
		t.Fatalf("expected OHLC and usable volume with omitted inconsistent amount: %+v", bars)
	}
	report := reporter.Snapshot()
	if report.ErrorCount != 0 || report.WarningCount == 0 {
		t.Fatalf("optional amount mismatch must be a warning, got %+v", report)
	}
}
