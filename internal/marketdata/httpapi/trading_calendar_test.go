package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/service"
)

type httpTradingCalendarFake struct{}

func (httpTradingCalendarFake) Name() string { return "calendar-http-test" }

func (httpTradingCalendarFake) FetchTradingCalendar(_ context.Context, start, end string) (*model.TradingCalendarSnapshot, error) {
	return &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: start, EndDate: end, TotalDays: 3, TradingDays: 2,
		Items: []model.TradingCalendarDay{
			{Date: "2026-10-22", IsTradingDay: true},
			{Date: "2026-10-23", IsTradingDay: true},
			{Date: "2026-10-24", IsTradingDay: false},
		},
		Source: "calendar-http-test", SourceVersion: "fixture-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityDegraded, QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
	}, nil
}

func TestTradingCalendarRouteAndValidation(t *testing.T) {
	p := httpTradingCalendarFake{}
	svc := service.NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, service.ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})
	h := NewWithCapabilityInterfaces("forward_adjusted", svc, []provider.NamedProvider{p}, nil, nil, 2000, time.Second, nil).InProcessHandler()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/market/trading-calendar?start=2026-10-22&end=2026-10-24", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"trading_days":2`) || !strings.Contains(w.Body.String(), `"is_trading_day":false`) {
		t.Fatalf("calendar route status=%d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/market/trading-calendar?start=2026-10-24&end=2026-10-22", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"VALIDATION_ERROR"`) {
		t.Fatalf("invalid range status=%d body=%s", w.Code, w.Body.String())
	}
}

// httpRangeTradingCalendarProvider 动态生成覆盖请求范围的日历，周末为非交易日。
type httpRangeTradingCalendarProvider struct{}

func (httpRangeTradingCalendarProvider) Name() string { return "http-range-calendar" }

func (httpRangeTradingCalendarProvider) FetchTradingCalendar(_ context.Context, startDate, endDate string) (*model.TradingCalendarSnapshot, error) {
	start, _ := time.Parse("2006-01-02", startDate)
	end, _ := time.Parse("2006-01-02", endDate)
	items := make([]model.TradingCalendarDay, 0)
	tradingDays := 0
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		isTrading := day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
		if isTrading {
			tradingDays++
		}
		items = append(items, model.TradingCalendarDay{Date: day.Format("2006-01-02"), IsTradingDay: isTrading})
	}
	return &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: startDate, EndDate: endDate,
		TotalDays: len(items), TradingDays: tradingDays, Items: items,
		Source: "http-range-calendar", SourceVersion: "fixture-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityValid,
	}, nil
}

func TestLatestTradingDayRoute(t *testing.T) {
	p := httpRangeTradingCalendarProvider{}
	svc := service.NewWithCapabilities([]provider.NamedProvider{p}, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, service.ResilienceConfig{}, nil)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{p})
	h := NewWithCapabilityInterfaces("forward_adjusted", svc, []provider.NamedProvider{p}, nil, nil, 2000, time.Second, nil).InProcessHandler()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/market/latest-trading-day", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"trading_day"`) {
		t.Fatalf("latest-trading-day route status=%d body=%s", w.Code, w.Body.String())
	}
}
