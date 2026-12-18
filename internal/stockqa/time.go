package stockqa

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

const marketTimezone = "Asia/Shanghai"

var (
	errInvalidTimeExpression = errors.New("时间表达无效")
	errTimeDependencyFailure = errors.New("服务端时间依赖不可用")
)

var lookbackExpression = regexp.MustCompile(`^(?:近|最近)([1-9][0-9]{0,2})天$`)

// AnalysisTime 表示本轮问答固定的服务端时点和可选查询窗口，所有时间均为 UTC。
type AnalysisTime struct {
	SystemAsOf time.Time
	AsOf       time.Time
	WindowFrom *time.Time
	Mode       AnalysisTimeMode
}

// AnalysisTimeMode 记录截止时间的来源，便于回答中解释默认值和用户显式要求。
type AnalysisTimeMode string

const (
	AnalysisTimeCurrent  AnalysisTimeMode = "current"
	AnalysisTimeDate     AnalysisTimeMode = "calendar_date"
	AnalysisTimeInstant  AnalysisTimeMode = "instant"
	AnalysisTimeLookback AnalysisTimeMode = "lookback"
)

// TimeSource 复用 Platform 的可信服务端时钟。
type TimeSource interface {
	NowUTC(ctx context.Context) (time.Time, error)
}

// ResolveAnalysisTime 使用服务端时钟锚定时间表达；不识别的表达直接失败，不静默猜测。
func ResolveAnalysisTime(ctx context.Context, source TimeSource, expression string) (AnalysisTime, error) {
	if ctx == nil {
		return AnalysisTime{}, errors.New("时间解析 context 不能为空")
	}
	if source == nil {
		return AnalysisTime{}, errors.New("Platform 时间服务未装配")
	}
	now, err := source.NowUTC(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return AnalysisTime{}, fmt.Errorf("时间解析已取消: %w", ctxErr)
	}
	if err != nil {
		return AnalysisTime{}, fmt.Errorf("%w: 读取服务端分析时点失败: %w", errTimeDependencyFailure, err)
	}
	if now.IsZero() {
		return AnalysisTime{}, fmt.Errorf("%w: Platform 时间服务返回零时间", errTimeDependencyFailure)
	}
	now = now.UTC()
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeCurrent}, nil
	}

	location, err := platformtime.LoadLocation(marketTimezone)
	if err != nil {
		return AnalysisTime{}, fmt.Errorf("%w: 加载中国市场时区失败: %v", errTimeDependencyFailure, err)
	}
	localNow := now.In(location)
	localDate := localNow.Format("2006-01-02")

	switch expression {
	case "今天", "今日":
		return AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeDate}, nil
	case "昨天", "昨日":
		yesterday := localNow.AddDate(0, 0, -1).Format("2006-01-02")
		asOf, err := platformtime.EndOfDayUTC(yesterday, marketTimezone)
		if err != nil {
			return AnalysisTime{}, fmt.Errorf("%w: 解析昨天的日期边界失败: %v", errTimeDependencyFailure, err)
		}
		return AnalysisTime{SystemAsOf: now, AsOf: asOf, Mode: AnalysisTimeDate}, nil
	}

	if match := lookbackExpression.FindStringSubmatch(expression); len(match) == 2 {
		days, _ := strconv.Atoi(match[1])
		if days > 365 {
			return AnalysisTime{}, fmt.Errorf("%w: 相对查询范围最多支持 365 个自然日", errInvalidTimeExpression)
		}
		from := localNow.AddDate(0, 0, -(days - 1))
		start, err := platformtime.StartOfDay(from, marketTimezone)
		if err != nil {
			return AnalysisTime{}, fmt.Errorf("%w: 计算查询窗口起点失败: %v", errTimeDependencyFailure, err)
		}
		start = start.UTC()
		return AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &start, Mode: AnalysisTimeLookback}, nil
	}

	if date, err := time.Parse("2006-01-02", expression); err == nil && date.Format("2006-01-02") == expression {
		if expression > localDate {
			return AnalysisTime{}, fmt.Errorf("%w: 分析日期不能晚于服务端当前日期", errInvalidTimeExpression)
		}
		asOf := now
		if expression < localDate {
			asOf, err = platformtime.EndOfDayUTC(expression, marketTimezone)
			if err != nil {
				return AnalysisTime{}, fmt.Errorf("%w: 计算历史日期截止点失败: %v", errTimeDependencyFailure, err)
			}
		}
		return AnalysisTime{SystemAsOf: now, AsOf: asOf, Mode: AnalysisTimeDate}, nil
	}

	if instant, err := time.Parse(time.RFC3339Nano, expression); err == nil {
		instant = instant.UTC()
		if instant.After(now) {
			return AnalysisTime{}, fmt.Errorf("%w: 分析时点不能晚于服务端当前时点", errInvalidTimeExpression)
		}
		return AnalysisTime{SystemAsOf: now, AsOf: instant, Mode: AnalysisTimeInstant}, nil
	}
	return AnalysisTime{}, fmt.Errorf("%w: 无法识别时间表达 %q；支持日期、RFC3339 时间、今天/昨天和近 N 天", errInvalidTimeExpression, expression)
}

// ValidateAnalysisTime 防止调用方覆盖服务端时点或提交未来、反向的查询窗口。
func ValidateAnalysisTime(value AnalysisTime) error {
	if value.SystemAsOf.IsZero() || value.AsOf.IsZero() {
		return errors.New("SystemAsOf 和 AsOf 必须有值")
	}
	if value.SystemAsOf.Location() != time.UTC || value.AsOf.Location() != time.UTC {
		return errors.New("SystemAsOf 和 AsOf 必须统一使用 UTC")
	}
	switch value.Mode {
	case AnalysisTimeCurrent, AnalysisTimeDate, AnalysisTimeInstant, AnalysisTimeLookback:
	default:
		return errors.New("分析时点来源类型无效")
	}
	if (value.Mode == AnalysisTimeLookback) != (value.WindowFrom != nil) {
		return errors.New("近 N 天模式必须且只能提供 WindowFrom")
	}
	if value.AsOf.After(value.SystemAsOf) {
		return errors.New("AsOf 不能晚于 SystemAsOf")
	}
	if (value.Mode == AnalysisTimeCurrent || value.Mode == AnalysisTimeLookback) && !value.AsOf.Equal(value.SystemAsOf) {
		return errors.New("当前时点和近 N 天模式的 AsOf 必须锚定 SystemAsOf")
	}
	if value.WindowFrom != nil {
		if value.WindowFrom.IsZero() {
			return errors.New("WindowFrom 不能是零时间")
		}
		if value.WindowFrom.Location() != time.UTC {
			return errors.New("WindowFrom 必须使用 UTC")
		}
		if value.WindowFrom.After(value.AsOf) {
			return errors.New("WindowFrom 不能晚于 AsOf")
		}
	}

	location, err := platformtime.LoadLocation(marketTimezone)
	if err != nil {
		return fmt.Errorf("加载中国市场时区失败: %w", err)
	}
	switch value.Mode {
	case AnalysisTimeDate:
		// 日期模式只允许“今天”的服务端当前时点，或历史日期的北京时间日终边界。
		if value.AsOf.Equal(value.SystemAsOf) {
			return nil
		}
		localAsOf := value.AsOf.In(location)
		localSystemAsOf := value.SystemAsOf.In(location)
		if !localAsOf.Before(localSystemAsOf) || localAsOf.Hour() != 23 ||
			localAsOf.Minute() != 59 || localAsOf.Second() != 59 || localAsOf.Nanosecond() != 0 {
			return errors.New("日期模式的 AsOf 必须是当前服务端时点或历史日期的北京时间 23:59:59")
		}
	case AnalysisTimeLookback:
		if !value.AsOf.Equal(value.SystemAsOf) {
			return errors.New("近 N 天模式的 AsOf 必须等于 SystemAsOf")
		}
		localFrom := value.WindowFrom.In(location)
		if localFrom.Hour() != 0 || localFrom.Minute() != 0 || localFrom.Second() != 0 || localFrom.Nanosecond() != 0 {
			return errors.New("近 N 天模式的 WindowFrom 必须是北京时间自然日开始")
		}
		fromDate := time.Date(localFrom.Year(), localFrom.Month(), localFrom.Day(), 0, 0, 0, 0, time.UTC)
		toLocal := value.AsOf.In(location)
		toDate := time.Date(toLocal.Year(), toLocal.Month(), toLocal.Day(), 0, 0, 0, 0, time.UTC)
		calendarDays := int(toDate.Sub(fromDate)/(24*time.Hour)) + 1
		if calendarDays < 1 || calendarDays > 365 {
			return errors.New("近 N 天模式的自然日范围必须在 1–365 天之间")
		}
	}
	return nil
}
