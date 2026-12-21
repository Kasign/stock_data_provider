package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

const maxDailyBarSecurityStatusLookupsPerProbe = 10

var errDailyBarContextStatusBudgetExceeded = errors.New("daily-bar context security-status lookup budget exceeded")

type dailyBarContextCacheKey struct{}

type dailyBarContextCacheEntry struct {
	ready  chan struct{}
	status *model.SecurityTradingStatusSnapshot
	err    error
}

type dailyBarContextCache struct {
	mu      sync.Mutex
	entries map[string]*dailyBarContextCacheEntry
	used    int
	budget  int
}

func withDailyBarContextCache(ctx context.Context, budget int) context.Context {
	if ctx == nil || budget <= 0 {
		return ctx
	}
	return context.WithValue(ctx, dailyBarContextCacheKey{}, &dailyBarContextCache{
		entries: make(map[string]*dailyBarContextCacheEntry), budget: budget,
	})
}

func loadDailyBarContextSecurityStatus(
	ctx context.Context,
	symbol, tradeDate string,
	loader func(context.Context) (*model.SecurityTradingStatusSnapshot, error),
) (*model.SecurityTradingStatusSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cache, _ := ctx.Value(dailyBarContextCacheKey{}).(*dailyBarContextCache)
	if cache == nil {
		return loader(ctx)
	}
	key := symbol + "|" + tradeDate
	cache.mu.Lock()
	if entry, exists := cache.entries[key]; exists {
		cache.mu.Unlock()
		select {
		case <-entry.ready:
			return entry.status, entry.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if cache.used >= cache.budget {
		cache.mu.Unlock()
		return nil, errDailyBarContextStatusBudgetExceeded
	}
	entry := &dailyBarContextCacheEntry{ready: make(chan struct{})}
	cache.entries[key] = entry
	cache.used++
	cache.mu.Unlock()

	entry.status, entry.err = loader(ctx)
	close(entry.ready)
	return entry.status, entry.err
}

type dailyBarTradingContextResult struct {
	QualityStatus model.QualityStatus
	Reasons       []string
}

func (s *DataService) assessDailyBarTradingContext(ctx context.Context, symbol string, bars []model.DailyBar, startDate, endDate string) dailyBarTradingContextResult {
	calendar, _, err := s.TradingCalendar(ctx, startDate, endDate)
	if err != nil {
		return dailyBarTradingContextResult{QualityStatus: model.QualityDegraded, Reasons: []string{"daily_bar_context_calendar_unavailable"}}
	}
	statuses := make(map[string]*model.SecurityTradingStatusSnapshot)
	statusErrors := make(map[string]error)
	barDates := make(map[string]struct{}, len(bars))
	for _, bar := range bars {
		barDates[bar.TradeDate] = struct{}{}
	}
	for _, day := range calendar.Items {
		if !day.IsTradingDay {
			continue
		}
		if _, exists := barDates[day.Date]; exists {
			continue
		}
		status, statusErr := loadDailyBarContextSecurityStatus(ctx, symbol, day.Date, func(loadCtx context.Context) (*model.SecurityTradingStatusSnapshot, error) {
			return s.SecurityTradingStatus(loadCtx, symbol, day.Date)
		})
		if statusErr != nil {
			statusErrors[day.Date] = statusErr
			continue
		}
		statuses[day.Date] = status
	}
	return assessDailyBarTradingContextAt(calendar, bars, statuses, statusErrors, s.nowUTC())
}

// historicalCalendarTimestampOnlyDegradation accepts a complete historical date calendar
// when the only provider quality gap is an unavailable source publication timestamp.
func historicalCalendarTimestampOnlyDegradation(calendar *model.TradingCalendarSnapshot) bool {
	return historicalCalendarTimestampOnlyDegradationAt(calendar, platformtime.SystemClock{}.Now())
}

// historicalCalendarTimestampOnlyDegradationIncludingToday 与 historicalCalendarTimestampOnlyDegradation
// 相同，但额外允许 end_date == 今天的日历也豁免。
//
// 场景差异："今天是不是交易日"是交易所早已排定的稳定事实，与"历史某天是不是交易日"
// 一样可信，缺的只是 Provider 发布时间这个元数据。因此 Quant close-series 门禁（场景 B）
// 在判断日历能否入样时，不应因为 end_date 恰好落在今天而拒绝；真正的边界只该拒绝
// end_date 严格位于未来的日历（未来节假日安排仍可能调整）。
// 该变体只用于 Close Series 准入，不用于日线上下文缺 bar 判定（后者仍用严格版本）。
func historicalCalendarTimestampOnlyDegradationIncludingToday(calendar *model.TradingCalendarSnapshot) bool {
	return historicalCalendarTimestampOnlyDegradationAtBoundary(calendar, platformtime.SystemClock{}.Now(), true)
}

func historicalCalendarTimestampOnlyDegradationAt(calendar *model.TradingCalendarSnapshot, now time.Time) bool {
	return historicalCalendarTimestampOnlyDegradationAtBoundary(calendar, now, false)
}

// historicalCalendarTimestampOnlyDegradationAtBoundary 是两类豁免判定共享的核心。
// allowToday=false 时 end_date >= today 不豁免（历史日历才豁免，场景 A）；
// allowToday=true 时 end_date > today 不豁免（今天及历史都豁免，场景 B）。
func historicalCalendarTimestampOnlyDegradationAtBoundary(calendar *model.TradingCalendarSnapshot, now time.Time, allowToday bool) bool {
	if calendar == nil || calendar.QualityStatus != model.QualityDegraded || calendar.EndDate == "" {
		return false
	}
	endDate, err := time.ParseInLocation("2006-01-02", calendar.EndDate, marketLocation())
	today := now.In(marketLocation()).Format("2006-01-02")
	if err != nil {
		return false
	}
	if allowToday {
		if endDate.Format("2006-01-02") > today {
			return false
		}
	} else {
		if endDate.Format("2006-01-02") >= today {
			return false
		}
	}
	if len(calendar.QualityReasons) == 0 {
		return false
	}
	for _, reason := range calendar.QualityReasons {
		switch reason {
		case "provider_snapshot_timestamp_missing", "provider_snapshot_timestamp_not_exposed":
		default:
			return false
		}
	}
	return true
}

// assessDailyBarTradingContext never treats an unknown security state as a confirmed missing bar.
func assessDailyBarTradingContext(calendar *model.TradingCalendarSnapshot, bars []model.DailyBar, statuses map[string]*model.SecurityTradingStatusSnapshot, statusErrors map[string]error) dailyBarTradingContextResult {
	return assessDailyBarTradingContextAt(calendar, bars, statuses, statusErrors, platformtime.SystemClock{}.Now())
}

func assessDailyBarTradingContextAt(calendar *model.TradingCalendarSnapshot, bars []model.DailyBar, statuses map[string]*model.SecurityTradingStatusSnapshot, statusErrors map[string]error, now time.Time) dailyBarTradingContextResult {
	result := dailyBarTradingContextResult{QualityStatus: model.QualityValid}
	if calendar == nil {
		result.QualityStatus = model.QualityDegraded
		result.Reasons = append(result.Reasons, "daily_bar_context_calendar_unavailable")
		return result
	}
	calendarCanConfirmMissingBar := calendar.QualityStatus == model.QualityValid
	if calendar.QualityStatus != model.QualityValid {
		if historicalCalendarTimestampOnlyDegradationAt(calendar, now) {
			// 历史交易日历日期是稳定事实；缺少上游发布时间不应单独污染历史 K 线质量。
			// 该元数据缺口仍显式保留，当前/未来日历则继续降级。
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_snapshot_time_unverified")
			calendarCanConfirmMissingBar = true
		} else {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_degraded")
			for _, reason := range calendar.QualityReasons {
				if reason == "provider_trading_calendar_sources_disagree" {
					result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_calendar_sources_disagree")
					return result
				}
			}
			// 不完整日历不能确认漏数，但独立证券状态仍可提供上市和停牌证据。
			// 具体漏数结论只允许由质量有效的交易日历支持。
		}
	}
	for _, reason := range calendar.QualityReasons {
		if reason == "provider_trading_calendar_sources_disagree" {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = append(result.Reasons, "daily_bar_context_calendar_sources_disagree")
			return result
		}
	}
	barDates := make(map[string]struct{}, len(bars))
	for _, bar := range bars {
		barDates[bar.TradeDate] = struct{}{}
	}
	for _, bar := range bars {
		for _, day := range calendar.Items {
			if calendarCanConfirmMissingBar && day.Date == bar.TradeDate && !day.IsTradingDay {
				result.QualityStatus = model.QualityDegraded
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_returned_on_non_trading_date:"+bar.TradeDate)
				break
			}
		}
	}
	for _, day := range calendar.Items {
		if !day.IsTradingDay {
			continue
		}
		if _, ok := barDates[day.Date]; ok {
			continue
		}
		status := statuses[day.Date]
		if status == nil {
			result.QualityStatus = model.QualityDegraded
			if errors.Is(statusErrors[day.Date], errDailyBarContextStatusBudgetExceeded) {
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_budget_exceeded:"+day.Date)
			} else if statusErrors[day.Date] != nil {
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_unavailable:"+day.Date)
			} else {
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_missing:"+day.Date)
			}
			continue
		}
		if status.QualityStatus != model.QualityValid {
			// 字段级已知标志不能覆盖快照整体降级/未知状态，避免将非有效证据提升为有效上下文。
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_security_status_quality_not_valid:"+day.Date)
		}
		if status.TradeDate != day.Date || !status.TradingDayKnown || !status.IsTradingDay {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_trading_day_unknown_or_conflicting:"+day.Date)
			continue
		}
		if !status.ListingStatusKnown {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_listing_status_unknown:"+day.Date)
			continue
		}
		if status.ListingDate == "" {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_listing_date_invalid:"+day.Date)
			continue
		}
		listingDate, parseErr := time.Parse("2006-01-02", status.ListingDate)
		if parseErr != nil || listingDate.Format("2006-01-02") != status.ListingDate {
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_context_listing_date_invalid:"+day.Date)
			continue
		}
		if day.Date < status.ListingDate {
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_excluded_before_listing:"+day.Date)
			continue
		}
		switch status.SuspensionStatus {
		case model.SuspensionStatusSuspended:
			result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_excluded_suspended:"+day.Date)
		case model.SuspensionStatusIntraday:
			// An intraday suspension does not explain a missing full-day bar.
			// A degraded calendar cannot establish the missing-bar conclusion.
			if calendarCanConfirmMissingBar {
				result.QualityStatus = model.QualityDegraded
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_missing_during_intraday_suspension:"+day.Date)
			}
		case model.SuspensionStatusNoEvent, model.SuspensionStatusResumed:
			if calendarCanConfirmMissingBar {
				result.QualityStatus = model.QualityDegraded
				result.Reasons = appendDailyBarContextReason(result.Reasons, "daily_bar_missing_on_confirmed_trading_day:"+day.Date)
			}
		default:
			result.QualityStatus = model.QualityDegraded
			result.Reasons = appendDailyBarContextReason(result.Reasons, fmt.Sprintf("daily_bar_context_suspension_status_unknown:%s", day.Date))
		}
	}
	return result
}

func appendDailyBarContextReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}
