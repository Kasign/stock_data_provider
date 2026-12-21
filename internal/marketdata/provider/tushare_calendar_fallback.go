package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// fetchTradingCalendarFlags 优先读取 Tushare 指定交易所日历；接口失败或数据不完整时，
// 按 Data 装配顺序尝试其他 TradingCalendarProvider。后备接口提供的是 A 股统一日历，
// 只在完整覆盖请求区间且来源元数据有效时才接受。
func (p *Tushare) fetchTradingCalendarFlags(ctx context.Context, exchange, startDate, endDate string) (map[string]bool, string, error) {
	startCompact, err := tushareCompactDate(startDate)
	if err != nil {
		return nil, "", err
	}
	endCompact, err := tushareCompactDate(endDate)
	if err != nil {
		return nil, "", err
	}
	start, _ := time.Parse("20060102", startCompact)
	end, _ := time.Parse("20060102", endCompact)
	if start.After(end) {
		return nil, "", errors.New("trading-calendar start date must not be after end date")
	}
	totalDays := int(end.Sub(start)/(24*time.Hour)) + 1
	if totalDays > 3660 {
		return nil, "", errors.New("trading-calendar range must not exceed 3660 calendar days")
	}
	isoStart, isoEnd := start.Format("2006-01-02"), end.Format("2006-01-02")

	primary, primaryErr := p.fetchExchangeTradingCalendar(ctx, exchange, startCompact, endCompact, start, totalDays)
	if primaryErr == nil {
		return primary, p.Name(), nil
	}
	failures := []string{p.Name() + ": " + primaryErr.Error()}
	for _, fallback := range p.tradingCalendarFallbacks {
		if fallback == nil || fallback.Name() == p.Name() {
			continue
		}
		snapshot, fetchErr := fallback.FetchTradingCalendar(ctx, isoStart, isoEnd)
		if fetchErr != nil {
			failures = append(failures, fallback.Name()+": "+fetchErr.Error())
			continue
		}
		if err := validateFallbackTradingCalendar(snapshot, fallback.Name(), isoStart, isoEnd, totalDays); err != nil {
			failures = append(failures, fallback.Name()+": "+err.Error())
			continue
		}
		flags := make(map[string]bool, totalDays)
		for _, item := range snapshot.Items {
			compact, _ := tushareCompactDate(item.Date)
			flags[compact] = item.IsTradingDay
		}
		return flags, fallback.Name(), nil
	}
	return nil, "", fmt.Errorf("all trading-calendar providers failed: %s", strings.Join(failures, "; "))
}

func (p *Tushare) fetchExchangeTradingCalendar(ctx context.Context, exchange, startCompact, endCompact string, start time.Time, totalDays int) (map[string]bool, error) {
	table, err := p.fetchCapabilityTable(ctx, "trade_cal", map[string]string{
		"exchange": exchange, "start_date": startCompact, "end_date": endCompact,
	}, "exchange,cal_date,is_open")
	if err != nil {
		return nil, err
	}
	flags := make(map[string]bool, totalDays)
	for index, row := range table.rows {
		exchangeValue, readErr := table.stringValue(row, "exchange")
		if readErr != nil || !strings.EqualFold(strings.TrimSpace(exchangeValue), exchange) {
			return nil, fmt.Errorf("calendar row %d has mismatched exchange %q", index, exchangeValue)
		}
		dateRaw, readErr := table.stringValue(row, "cal_date")
		if readErr != nil {
			return nil, readErr
		}
		date, dateErr := tushareISODate(dateRaw)
		if dateErr != nil {
			return nil, dateErr
		}
		if date < start.Format("2006-01-02") || date > start.AddDate(0, 0, totalDays-1).Format("2006-01-02") {
			return nil, fmt.Errorf("calendar returned out-of-range date %s", date)
		}
		compact, _ := tushareCompactDate(date)
		if _, duplicate := flags[compact]; duplicate {
			return nil, fmt.Errorf("calendar returned duplicate date %s", date)
		}
		open, readErr := table.stringValue(row, "is_open")
		if readErr != nil {
			return nil, readErr
		}
		switch strings.TrimSpace(open) {
		case "0":
			flags[compact] = false
		case "1":
			flags[compact] = true
		default:
			return nil, fmt.Errorf("calendar %s has invalid is_open value %q", date, open)
		}
	}
	if len(flags) != totalDays {
		return nil, fmt.Errorf("calendar coverage incomplete: received %d of %d dates", len(flags), totalDays)
	}
	return flags, nil
}

func validateFallbackTradingCalendar(snapshot *model.TradingCalendarSnapshot, providerName, startDate, endDate string, totalDays int) error {
	if snapshot == nil {
		return errors.New("provider returned an empty calendar")
	}
	if snapshot.Market != "cn_a_share" || snapshot.StartDate != startDate || snapshot.EndDate != endDate {
		return fmt.Errorf("calendar identity mismatch: got %s/%s..%s", snapshot.Market, snapshot.StartDate, snapshot.EndDate)
	}
	if snapshot.Source != providerName || strings.TrimSpace(snapshot.SourceVersion) == "" || snapshot.FetchedAt.IsZero() {
		return errors.New("calendar source provenance is missing or mismatched")
	}
	if snapshot.TotalDays != totalDays || len(snapshot.Items) != totalDays {
		return fmt.Errorf("calendar coverage mismatch: got %d items, want %d", len(snapshot.Items), totalDays)
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("calendar quality %q is not usable", snapshot.QualityStatus)
	}
	start, _ := time.Parse("2006-01-02", startDate)
	for index, item := range snapshot.Items {
		want := start.AddDate(0, 0, index).Format("2006-01-02")
		if item.Date != want {
			return fmt.Errorf("calendar row %d date mismatch: got %q, want %q", index, item.Date, want)
		}
	}
	return nil
}
