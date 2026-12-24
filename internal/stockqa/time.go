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

const (
	marketTimezone = "Asia/Shanghai"
	// 日线查询自身最多返回 2000 条；时间窗口不应额外限制为一年。
	maxLookbackCalendarDays = 9999
)

var (
	errInvalidTimeExpression = errors.New("时间表达无效")
	errTimeDependencyFailure = errors.New("服务端时间依赖不可用")
)

var lookbackExpression = regexp.MustCompile(`^(?:近|最近)([1-9][0-9]{0,3})天package stockqa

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

const (
	marketTimezone = "Asia/Shanghai"
	// 日线查询自身最多返回 2000 条；时间窗口不应额外限制为一年。
	maxLookbackCalendarDays = 9999
)

var (
	errInvalidTimeExpression = errors.New("时间表达无效")
	errTimeDependencyFailure = errors.New("服务端时间依赖不可用")
)

var lookbackExpression = )

// AnalysisTime 表示本轮问答固定的服务端时点和可选查询窗口，所有时间均为 UTC。
// 它是问股检索的业务时间锚点，不表示数据实际采集或入库时间。
type AnalysisTime struct {
	// SystemAsOf 是本轮准备问题时读取的服务端当前时点，用于拒绝未来分析时点。
	SystemAsOf time.Time
	// AsOf 是用户要求的业务研究截止时点；历史自然日统一截止北京时间 23:59:59。
	AsOf time.Time
	// WindowFrom 仅用于“近 N 天”等明确范围，表示北京时间自然日零点对应的 UTC 时刻。
	WindowFrom *time.Time
	// Mode 记录 AsOf 的解释方式，ValidateAnalysisTime 会按模式检查字段组合。
	Mode AnalysisTimeMode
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
// 日期按中国市场时区解释，返回值统一转为 UTC；历史数据是否在 AsOf 可用，由生产者按来源业务可用时间判断。
// SystemAsOf 和数据系统观察时间只用于锚定/诊断，不能替代历史事实的业务可用时间。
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

	// “近 N 天”按自然日计算，起点是北京时间当天零点；不是简单回退 N×24 小时。
	if match := lookbackExpression.FindStringSubmatch(expression); len(match) == 2 {
		days, _ := strconv.Atoi(match[1])
		if days > maxLookbackCalendarDays {
			return AnalysisTime{}, fmt.Errorf("%w: 相对查询范围最多支持 9999 个自然日", errInvalidTimeExpression)
		}
		from := localNow.AddDate(0, 0, -(days - 1))
		start, err := platformtime.StartOfDay(from, marketTimezone)
		if err != nil {
			return AnalysisTime{}, fmt.Errorf("%w: 计算查询窗口起点失败: %v", errTimeDependencyFailure, err)
		}
		start = start.UTC()
		return AnalysisTime{SystemAsOf: now, AsOf: now, WindowFrom: &start, Mode: AnalysisTimeLookback}, nil
	}

	// 历史日期统一使用北京时间日终作为 AsOf；今天则固定为本次服务端读取的 now。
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

	// RFC3339 表达必须携带时区偏移；解析后统一转 UTC，并拒绝未来时点。
	if instant, err := time.Parse(time.RFC3339Nano, expression); err == nil {
		instant = instant.UTC()
		if instant.After(now) {
			return AnalysisTime{}, fmt.Errorf("%w: 分析时点不能晚于服务端当前时点", errInvalidTimeExpression)
		}
		return AnalysisTime{SystemAsOf: now, AsOf: instant, Mode: AnalysisTimeInstant}, nil
	}
	return AnalysisTime{}, fmt.Errorf("%w: 无法识别时间表达 %q；支持日期、RFC3339 时间、今天/昨天和近 N 天", errInvalidTimeExpression, expression)
}

// ValidateAnalysisTime 校验服务端锚点、时间模式和窗口字段之间的一致性，防止未来时点或反向窗口。
// 它不判断行情、新闻或财务事实在 AsOf 时是否已公开；PublishedAt/AvailableAt 的 PIT 判断属于生产者读取 Port。
func ValidateAnalysisTime(value AnalysisTime) error {
	if value.SystemAsOf.IsZero() || value.AsOf.IsZero() {
		return errors.New("SystemAsOf 和 AsOf 必须有值")
	}
	if !hasZeroUTCOffset(value.SystemAsOf) || !hasZeroUTCOffset(value.AsOf) {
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
		if !hasZeroUTCOffset(*value.WindowFrom) {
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
		if calendarDays < 1 || calendarDays > maxLookbackCalendarDays {
			return errors.New("近 N 天模式的自然日范围必须在 1–9999 天之间")
		}
	}
	return nil
}

// hasZeroUTCOffset 判断时刻的实际 UTC 偏移，不比较 Go Location 对象身份。
func hasZeroUTCOffset(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
