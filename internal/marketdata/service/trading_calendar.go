package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

const maxTradingCalendarDays = 3660

func parseTradingCalendarRange(startDate, endDate string) (time.Time, time.Time, int, error) {
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("invalid trading-calendar start date %q: expected YYYY-MM-DD", startDate)
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("invalid trading-calendar end date %q: expected YYYY-MM-DD", endDate)
	}
	if start.After(end) {
		return time.Time{}, time.Time{}, 0, errors.New("trading-calendar start date must not be after end date")
	}
	totalDays := int(end.Sub(start)/(24*time.Hour)) + 1
	if totalDays > maxTradingCalendarDays {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("trading-calendar range exceeds %d calendar days", maxTradingCalendarDays)
	}
	return start, end, totalDays, nil
}

func validateTradingCalendarSnapshot(snapshot *model.TradingCalendarSnapshot, startDate, endDate string) error {
	return validateTradingCalendarSnapshotAt(snapshot, startDate, endDate, platformtime.SystemClock{}.Now().UTC())
}

func validateTradingCalendarSnapshotAt(snapshot *model.TradingCalendarSnapshot, startDate, endDate string, now time.Time) error {
	if snapshot == nil {
		return errors.New("trading-calendar provider returned an empty snapshot")
	}
	start, _, expectedDays, err := parseTradingCalendarRange(startDate, endDate)
	if err != nil {
		return err
	}
	if snapshot.Market != "cn_a_share" || snapshot.StartDate != startDate || snapshot.EndDate != endDate {
		return fmt.Errorf("trading-calendar identity mismatch: requested cn_a_share/%s..%s, got %s/%s..%s", startDate, endDate, snapshot.Market, snapshot.StartDate, snapshot.EndDate)
	}
	if snapshot.TotalDays != expectedDays || len(snapshot.Items) != expectedDays {
		return fmt.Errorf("trading-calendar coverage mismatch: total_days=%d items=%d expected=%d", snapshot.TotalDays, len(snapshot.Items), expectedDays)
	}
	count := 0
	for index, item := range snapshot.Items {
		expectedDate := start.AddDate(0, 0, index).Format("2006-01-02")
		if item.Date != expectedDate {
			return fmt.Errorf("trading-calendar row %d is missing, duplicate or out of order: got %q, want %q", index, item.Date, expectedDate)
		}
		if item.IsTradingDay {
			count++
		}
	}
	if snapshot.TradingDays != count {
		return fmt.Errorf("trading-calendar trading_days mismatch: declared=%d observed=%d", snapshot.TradingDays, count)
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("trading-calendar source, source_version or fetched_at is missing")
	}
	if snapshot.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("trading-calendar fetched_at is in the future")
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("trading-calendar quality status %q is unsupported", snapshot.QualityStatus)
	}
	return nil
}

func (s *DataService) TradingCalendar(ctx context.Context, rawStartDate, rawEndDate string) (*model.TradingCalendarSnapshot, bool, error) {
	start, end, totalDays, err := parseTradingCalendarRange(rawStartDate, rawEndDate)
	if err != nil {
		return nil, false, err
	}
	startDate, endDate := start.Format("2006-01-02"), end.Format("2006-01-02")
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	const ttl = 12 * time.Hour
	now := s.nowUTC()
	key := fmt.Sprintf("md:v1:trading-calendar:cn-a-share:%s:%s", startDate, endDate)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.TradingCalendarSnapshot
		if json.Unmarshal(data, &cached) == nil && validateTradingCalendarSnapshotAt(&cached, startDate, endDate, now) == nil &&
			!cached.FetchedAt.After(now) && now.Sub(cached.FetchedAt) < ttl {
			s.persistTradingCalendarSnapshot(ctx, &cached, now)
			return &cached, true, nil
		}
	} else if cacheErr != nil {
		s.logger.Warn("trading-calendar cache read failed", "start_date", startDate, "end_date", endDate, "error", cacheErr)
	}
	if len(s.tradingCalendarProviders) == 0 {
		return nil, false, errors.New("no enabled trading-calendar provider")
	}
	var failures []string
	var best *model.TradingCalendarSnapshot
	bestScore := -1
	hasConflict := false
	for _, p := range s.tradingCalendarProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		snapshot, fetchErr := p.FetchTradingCalendar(ctx, startDate, endDate)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			failures = append(failures, p.Name()+": trading-calendar source does not match Provider.Name()")
			continue
		}
		if err := validateTradingCalendarSnapshotAt(snapshot, startDate, endDate, now); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if snapshot.TotalDays != totalDays {
			failures = append(failures, p.Name()+": returned date count does not match request")
			continue
		}
		if best != nil && !sameTradingCalendarDays(best, snapshot) {
			hasConflict = true
		}
		score := tradingCalendarEvidenceScore(snapshot)
		if score > bestScore {
			best, bestScore = snapshot, score
		}
	}
	if best == nil {
		return nil, false, fmt.Errorf("all trading-calendar providers failed: %s", strings.Join(failures, "; "))
	}
	if hasConflict {
		best.QualityStatus = model.QualityDegraded
		best.QualityReasons = appendTradingCalendarReason(best.QualityReasons, "provider_trading_calendar_sources_disagree")
	}
	s.persistTradingCalendarSnapshot(ctx, best, s.nowUTC())
	if data, marshalErr := json.Marshal(best); marshalErr == nil {
		if cacheErr := s.cache.Set(ctx, key, data, ttl); cacheErr != nil {
			s.logger.Warn("trading-calendar cache write failed", "start_date", startDate, "end_date", endDate, "error", cacheErr)
		}
	}
	return best, false, nil
}

// TradingCalendarAsOf 读取覆盖历史业务日期的不可变日历事实。
// 优先使用已持久化快照；缺失时只对截止日及之前的历史日期补采并持久化，不把未来日期带入 PIT。
// 采集/入库时间保留为审计信息，不限制历史事实的使用。
func (s *DataService) TradingCalendarAsOf(ctx context.Context, rawStartDate, rawEndDate string, asOf time.Time) (*model.TradingCalendarSnapshot, error) {
	if s == nil || s.store == nil || !s.store.Configured() {
		return nil, errors.New("immutable trading-calendar storage is unavailable")
	}
	if ctx == nil {
		return nil, errors.New("trading-calendar as_of context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("trading-calendar as_of must be a valid non-future timestamp")
	}
	start, end, _, err := parseTradingCalendarRange(rawStartDate, rawEndDate)
	if err != nil {
		return nil, err
	}
	startDate, endDate := start.Format("2006-01-02"), end.Format("2006-01-02")
	// 研究截止时点按上海时区映射到 A 股业务日期，禁止请求截止日之后的日历日期。
	if endDate > asOf.In(marketLocation()).Format("2006-01-02") {
		return nil, errors.New("trading-calendar end date is after as_of market date")
	}
	snapshot, err := s.store.GetTradingCalendarSnapshotAsOf(ctx, "cn_a_share", startDate, endDate, asOf)
	if errors.Is(err, repository.ErrTradingCalendarSnapshotNotFound) {
		// 历史日历尚未落库时，允许 Provider 按精确历史区间补采。
		// 请求范围已在上方限制到 asOf 业务日期；补采时间只写入审计字段。
		snapshot, _, err = s.TradingCalendar(ctx, startDate, endDate)
		if err == nil && snapshot != nil {
			// Redis 可能保留了数据库清理前的旧快照缓存；缓存命中也必须重新物化到当前数据库。
			s.persistTradingCalendarSnapshot(ctx, snapshot, s.nowUTC())
			if strings.TrimSpace(snapshot.CalendarRef) == "" {
				return nil, errors.New("historical trading-calendar snapshot could not be persisted")
			}
			snapshot, err = s.store.GetTradingCalendarSnapshot(ctx, snapshot.CalendarRef)
		}
	}
	if err != nil {
		return nil, err
	}
	// Repository 按"区间包含"语义读回快照，落库窗口可能宽于请求区间。这里裁剪到请求
	// 区间，保证下游拿到的是精确匹配请求的日历：身份校验、交易日计数、覆盖率分母都不
	// 受落库窗口宽度影响。
	snapshot = trimTradingCalendarSnapshotToRange(snapshot, startDate, endDate)
	// 用当前系统时钟校验快照元数据是否真实、是否存在异常未来时间；
	// 不能用历史 asOf 校验 fetched_at，否则事后采集的真实历史日历会被误判为无效。
	now := s.nowUTC()
	if err := validateTradingCalendarSnapshotAt(snapshot, startDate, endDate, now); err != nil {
		return nil, fmt.Errorf("historical trading-calendar snapshot is invalid: %w", err)
	}
	// 观察时间不是历史业务有效性的门槛，但自身仍必须是可信的审计时间。
	if snapshot.SystemObservedAt == nil || snapshot.SystemObservedAt.After(now.Add(5*time.Minute)) {
		return nil, errors.New("historical trading-calendar snapshot observation metadata is missing or invalid")
	}
	return snapshot, nil
}

// GetTradingCalendarAsOf 将 Data 持久化的 PIT 日历转换为横截面研究读取 DTO。
// 这里只返回明确标记为交易日的日期；完整日历覆盖和 CalendarRef 已由 PIT 读取器校验。
func (s *DataService) GetTradingCalendarAsOf(
	ctx context.Context, startDate, endDate string, asOf time.Time,
) (app.TradingCalendarSnapshot, error) {
	snapshot, err := s.TradingCalendarAsOf(ctx, startDate, endDate, asOf)
	if err != nil {
		return app.TradingCalendarSnapshot{}, err
	}
	return buildAppTradingCalendarSnapshot(snapshot)
}

func buildAppTradingCalendarSnapshot(snapshot *model.TradingCalendarSnapshot) (app.TradingCalendarSnapshot, error) {
	if snapshot == nil || strings.TrimSpace(snapshot.CalendarRef) == "" {
		return app.TradingCalendarSnapshot{}, errors.New("historical trading calendar has no immutable reference")
	}
	tradingDates := make([]string, 0, snapshot.TradingDays)
	for _, day := range snapshot.Items {
		if day.IsTradingDay {
			tradingDates = append(tradingDates, day.Date)
		}
	}
	return app.TradingCalendarSnapshot{
		CalendarRef:      snapshot.CalendarRef,
		StartDate:        snapshot.StartDate,
		EndDate:          snapshot.EndDate,
		QualityStatus:    app.QualityStatus(snapshot.QualityStatus),
		QualityReasons:   append([]string(nil), snapshot.QualityReasons...),
		TradingDates:     tradingDates,
		SystemObservedAt: snapshot.SystemObservedAt,
	}, nil
}

var _ app.TradingCalendarReader = (*DataService)(nil)

func tradingCalendarEvidenceScore(snapshot *model.TradingCalendarSnapshot) int {
	if snapshot == nil {
		return -1
	}
	score := 100
	for _, reason := range snapshot.QualityReasons {
		switch reason {
		case "provider_returns_trading_days_only_non_trading_dates_inferred":
			// 由交易日反推非交易日的来源，不能优先于明确覆盖完整日期范围的日历。
			score -= 60
		case "provider_snapshot_timestamp_missing", "provider_snapshot_timestamp_not_exposed":
			score -= 5
		}
	}
	if snapshot.QualityStatus == model.QualityValid {
		score += 10
	}
	return score
}

func sameTradingCalendarDays(left, right *model.TradingCalendarSnapshot) bool {
	if left == nil || right == nil || len(left.Items) != len(right.Items) {
		return false
	}
	for i := range left.Items {
		if left.Items[i].Date != right.Items[i].Date || left.Items[i].IsTradingDay != right.Items[i].IsTradingDay {
			return false
		}
	}
	return true
}

// trimTradingCalendarSnapshotToRange 把按"区间包含"读回的宽日历裁剪到 [startDate, endDate]。
// Items 按日期升序存储（落库时已校验），截取边界内的连续段并重算 StartDate/EndDate/
// TotalDays/TradingDays，其余元数据（来源、质量、CalendarRef、SystemObservedAt）原样保留。
// 若请求区间完全落在快照窗口之外则返回 nil，由下游校验报错。
func trimTradingCalendarSnapshotToRange(snapshot *model.TradingCalendarSnapshot, startDate, endDate string) *model.TradingCalendarSnapshot {
	if snapshot == nil {
		return nil
	}
	trimmed := &model.TradingCalendarSnapshot{
		Market:           snapshot.Market,
		StartDate:        startDate,
		EndDate:          endDate,
		Source:           snapshot.Source,
		SourceVersion:    snapshot.SourceVersion,
		FetchedAt:        snapshot.FetchedAt,
		QualityStatus:    snapshot.QualityStatus,
		QualityReasons:   append([]string(nil), snapshot.QualityReasons...),
		CalendarRef:      snapshot.CalendarRef,
		SystemObservedAt: snapshot.SystemObservedAt,
	}
	tradingDays := 0
	for _, item := range snapshot.Items {
		if item.Date < startDate || item.Date > endDate {
			continue
		}
		trimmed.Items = append(trimmed.Items, item)
		if item.IsTradingDay {
			tradingDays++
		}
	}
	trimmed.TotalDays = len(trimmed.Items)
	trimmed.TradingDays = tradingDays
	return trimmed
}

func appendTradingCalendarReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

// persistTradingCalendarSnapshot materializes the selected normalized calendar as
// an immutable Data-owned resource. Legacy calendar reads remain available when
// MariaDB is disabled; consumers requiring PIT must reject an empty CalendarRef.
func (s *DataService) persistTradingCalendarSnapshot(ctx context.Context, snapshot *model.TradingCalendarSnapshot, observedAt time.Time) {
	if s == nil || snapshot == nil || s.store == nil || !s.store.Configured() {
		return
	}
	calendarRef, systemObservedAt, err := s.store.SaveTradingCalendarSnapshot(ctx, snapshot, observedAt)
	if err != nil {
		logger := s.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("trading-calendar immutable snapshot persistence failed",
			"market", snapshot.Market, "start_date", snapshot.StartDate, "end_date", snapshot.EndDate,
			"source", snapshot.Source, "error", err)
		return
	}
	snapshot.CalendarRef = calendarRef
	snapshot.SystemObservedAt = &systemObservedAt
}

// latestTradingDayOnOrBefore 返回指定日期及之前最近一个交易日。
// 使用有限的历史日历窗口，避免 end 落在周末/节假日时把非交易日当作必需行情日期。
func (s *DataService) latestTradingDayOnOrBefore(ctx context.Context, endDate string) (string, error) {
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil || end.Format("2006-01-02") != endDate {
		return "", fmt.Errorf("invalid trading-day lookup end date %q", endDate)
	}
	today := s.nowUTC().In(marketLocation()).Format("2006-01-02")
	if endDate > today {
		return "", fmt.Errorf("trading-day lookup end date %s is after today %s", endDate, today)
	}
	// 当前交易日尚未收盘时，不能把盘中日期当作必需的完整日线日期。
	if endDate == today {
		return s.LatestTradingDay(ctx)
	}
	const lookbackDays = 30
	start := end.AddDate(0, 0, -lookbackDays)
	snapshot, _, err := s.TradingCalendar(ctx, start.Format("2006-01-02"), endDate)
	if err != nil {
		return "", fmt.Errorf("read trading calendar for %s: %w", endDate, err)
	}
	for index := len(snapshot.Items) - 1; index >= 0; index-- {
		if snapshot.Items[index].IsTradingDay {
			return snapshot.Items[index].Date, nil
		}
	}
	return "", fmt.Errorf("no trading day found on or before %s within %d days", endDate, lookbackDays)
}

// LatestTradingDay 返回今天之前最近一个 A 股交易日（YYYY-MM-DD），作为日常分析默认 TradeDate。
// 日常操作约定为今天分析上一个交易日，因此即使今天已经收盘，也必须跳过今天。
// 该路径走实时日历（顺带把日历 PIT 快照落库），而非 asOf 不可变读取，
// 因为默认值本就是要给"当前"发起的 Run 用的最新已知交易日。
func (s *DataService) LatestTradingDay(ctx context.Context) (string, error) {
	if s == nil {
		return "", errors.New("market-data service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	now := s.nowUTC()
	local := now.In(marketLocation())
	today := local.Format("2006-01-02")
	// 除了定位最近已收盘交易日，这个查询还负责在创建 Researchflow Run 前
	// 预热 PIT 交易日历。Quant Trend 最长读取 120 个自然日窗口，保留 180 天
	// 历史可确保该快照覆盖 quant.research 的全部行情 Stage。
	const lookbackDays = 180
	start, err := time.Parse("2006-01-02", today)
	if err != nil {
		return "", fmt.Errorf("parse today %q: %w", today, err)
	}
	start = start.AddDate(0, 0, -(lookbackDays - 1))
	startDate := start.Format("2006-01-02")

	snapshot, _, err := s.TradingCalendar(ctx, startDate, today)
	if err != nil {
		return "", fmt.Errorf("resolve previous trading day: %w", err)
	}
	// 日常研究默认分析上一个交易日：无论今天是否已经收盘，都跳过今天。
	// 这样收盘后发起的分析不会意外把今天作为 TradeDate。
	for i := len(snapshot.Items) - 1; i >= 0; i-- {
		item := snapshot.Items[i]
		if !item.IsTradingDay || item.Date >= today {
			continue
		}
		return item.Date, nil
	}
	return "", errors.New("no trading day found within the recent calendar window")
}
