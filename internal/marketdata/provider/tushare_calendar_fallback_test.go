package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

type fixedTradingCalendarProvider struct {
	name     string
	snapshot *model.TradingCalendarSnapshot
	err      error
}

func (p fixedTradingCalendarProvider) Name() string { return p.name }
func (p fixedTradingCalendarProvider) FetchTradingCalendar(context.Context, string, string) (*model.TradingCalendarSnapshot, error) {
	return p.snapshot, p.err
}

func TestTushareTradingCalendarFallsBackToConfiguredProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":40203,"msg":"permission denied","data":null}`))
	}))
	defer server.Close()

	calendar := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: "2026-12-04", EndDate: "2026-12-05",
		TotalDays: 2, TradingDays: 1,
		Items: []model.TradingCalendarDay{
			{Date: "2026-12-04", IsTradingDay: true},
			{Date: "2026-12-05", IsTradingDay: false},
		},
		Source: "baostock", SourceVersion: "baostock-calendar-test-v1",
		FetchedAt:     time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		QualityStatus: model.QualityDegraded,
	}
	client := NewTushareConfigured(2*time.Second, server.URL, "fixture-token")
	client.SetTradingCalendarFallbackProviders([]TradingCalendarProvider{
		fixedTradingCalendarProvider{name: "baostock", snapshot: calendar},
	})
	flags, source, err := client.fetchTradingCalendarFlags(context.Background(), "SSE", "20261204", "20261205")
	if err != nil {
		t.Fatalf("fetchTradingCalendarFlags: %v", err)
	}
	if source != "baostock" || len(flags) != 2 || !flags["20261204"] || flags["20261205"] {
		t.Fatalf("unexpected fallback result: source=%q flags=%v", source, flags)
	}
}

func TestTushareTradingCalendarRejectsIncompleteFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":40203,"msg":"permission denied","data":null}`))
	}))
	defer server.Close()

	calendar := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: "2026-12-04", EndDate: "2026-12-05",
		TotalDays: 2, TradingDays: 1,
		Items:  []model.TradingCalendarDay{{Date: "2026-12-04", IsTradingDay: true}},
		Source: "baostock", SourceVersion: "baostock-calendar-test-v1",
		FetchedAt:     time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		QualityStatus: model.QualityDegraded,
	}
	client := NewTushareConfigured(2*time.Second, server.URL, "fixture-token")
	client.SetTradingCalendarFallbackProviders([]TradingCalendarProvider{
		fixedTradingCalendarProvider{name: "baostock", snapshot: calendar},
	})
	if _, _, err := client.fetchTradingCalendarFlags(context.Background(), "SSE", "20261204", "20261205"); err == nil {
		t.Fatal("incomplete fallback calendar must be rejected")
	}
}
