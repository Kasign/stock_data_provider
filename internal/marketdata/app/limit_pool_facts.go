package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

var (
	ErrInvalidLimitPoolFacts           = errors.New("invalid limit pool facts payload")
	ErrLimitPoolFactsSourceTimeUnknown = errors.New("limit pool source business available time is unknown")
)

const (
	LimitPoolFactsPayloadKind          = "limit_pool"
	LimitPoolFactsPayloadSchemaVersion = "2.0.0"
)

// LimitPoolLimitStatus 是 price_limit 门禁事实的唯一取值。
// none 只有在涨停池与跌停池都完整时才可信；池不完整只能给出 unknown。
type LimitPoolLimitStatus string

const (
	LimitPoolStatusNone    LimitPoolLimitStatus = "none"
	LimitPoolStatusUp      LimitPoolLimitStatus = "limit_up"
	LimitPoolStatusDown    LimitPoolLimitStatus = "limit_down"
	LimitPoolStatusUnknown LimitPoolLimitStatus = "unknown"
)

// LimitPoolFactsPayload 是单证券当日涨跌停状态的授权快照载荷。
// 它只回答「是否触及涨跌停」，不推导涨跌幅比例，也不把「未在池中」解释为
// 除「当日未涨跌停」以外的任何结论。
type LimitPoolFactsPayload struct {
	SchemaVersion string `json:"schema_version"`
	PayloadKind   string `json:"payload_kind"`
	Symbol        string `json:"symbol"`
	TradeDate     string `json:"trade_date"`
	// ObservedAt 是涨停池与跌停池中较晚的来源数据就绪时刻，用于历史 PIT。
	ObservedAt time.Time `json:"observed_at"`
	// SystemObservedAt 是两池中较晚的本地采集观察时刻，只作审计。
	SystemObservedAt time.Time            `json:"system_observed_at"`
	LimitStatus      LimitPoolLimitStatus `json:"limit_status"`
	UpPoolTotal      int                  `json:"up_pool_total"`
	DownPoolTotal    int                  `json:"down_pool_total"`
	UpPoolComplete   bool                 `json:"up_pool_complete"`
	DownPoolComplete bool                 `json:"down_pool_complete"`
	Source           string               `json:"source"`
	QualityStatus    QualityStatus        `json:"quality_status"`
}

// BuildLimitPoolFactsPayload 从两个全量池构造事实载荷。
// 完整性判定同时要求非下界与 Total == len(Items)：任何一方不成立都不得断言 none。
func BuildLimitPoolFactsPayload(
	up, down *model.LimitPoolSnapshot,
	symbol string,
) (LimitPoolFactsPayload, error) {
	if up == nil || down == nil {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: both limit pools are required", ErrInvalidLimitPoolFacts)
	}
	if up.PoolType != "up" || down.PoolType != "down" {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: pool types must be up/down", ErrInvalidLimitPoolFacts)
	}
	symbol = strings.TrimSpace(symbol)
	if !validLimitPoolSymbol(symbol) {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: symbol is invalid", ErrInvalidLimitPoolFacts)
	}
	if !validLimitPoolTradeDate(up.TradeDate) || up.TradeDate != down.TradeDate {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: trade dates are missing or inconsistent", ErrInvalidLimitPoolFacts)
	}
	if up.Source == "" || down.Source == "" || up.Source != down.Source {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: pool sources are missing or inconsistent", ErrInvalidLimitPoolFacts)
	}
	if up.FetchedAt.IsZero() || down.FetchedAt.IsZero() {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: pool collection time is required", ErrInvalidLimitPoolFacts)
	}
	// ProviderTimestamp 是来源明确提供的数据就绪时刻，区别于 FetchedAt/SystemObservedAt
	// 等本地采集观察审计时间。历史 PIT 必须有该业务可用时间证据。
	if up.ProviderTimestamp == nil || up.ProviderTimestamp.IsZero() ||
		down.ProviderTimestamp == nil || down.ProviderTimestamp.IsZero() {
		return LimitPoolFactsPayload{}, fmt.Errorf("%w: %w", ErrInvalidLimitPoolFacts, ErrLimitPoolFactsSourceTimeUnknown)
	}
	marketLocation := time.FixedZone("Asia/Shanghai", 8*60*60)
	for _, pool := range []*model.LimitPoolSnapshot{up, down} {
		sourceAt := pool.ProviderTimestamp.UTC()
		_, sourceOffset := pool.ProviderTimestamp.Zone()
		if sourceOffset != 0 ||
			sourceAt.After(pool.FetchedAt.UTC()) ||
			sourceAt.In(marketLocation).Format("2006-01-02") != pool.TradeDate {
			return LimitPoolFactsPayload{}, fmt.Errorf("%w: %s pool source available_at is inconsistent with its collection time or trade_date", ErrInvalidLimitPoolFacts, pool.PoolType)
		}
	}
	quality, err := limitPoolQuality(up, down)
	if err != nil {
		return LimitPoolFactsPayload{}, err
	}
	// 空池的歧义属于「该交易日是否可用」，而不是「该池是否为零事件」。
	// 同一天只要有一个池返回了真实行，日期即可用，另一个空池就是零事件；
	// 两个池都没有行时无法区分零事件与日期不可用，只能保持 unknown（fail-closed）。
	dateLive := up.HasData || down.HasData
	upComplete := dateLive && limitPoolComplete(up)
	downComplete := dateLive && limitPoolComplete(down)

	status := LimitPoolStatusUnknown
	switch {
	case limitPoolContainsSymbol(up, symbol):
		status = LimitPoolStatusUp
	case limitPoolContainsSymbol(down, symbol):
		status = LimitPoolStatusDown
	case upComplete && downComplete:
		status = LimitPoolStatusNone
	}

	// 完整事实由涨停池和跌停池共同组成，采用两者较晚的数据就绪时刻作为可用边界。
	// 本地 FetchedAt 仅用于采集审计，不参与历史业务准入。
	observedAt := up.ProviderTimestamp.UTC()
	if down.ProviderTimestamp.After(observedAt) {
		observedAt = down.ProviderTimestamp.UTC()
	}
	systemObservedAt := up.FetchedAt.UTC()
	if down.FetchedAt.After(systemObservedAt) {
		systemObservedAt = down.FetchedAt.UTC()
	}
	payload := LimitPoolFactsPayload{
		SchemaVersion: LimitPoolFactsPayloadSchemaVersion,
		PayloadKind:   LimitPoolFactsPayloadKind,
		Symbol:        symbol, TradeDate: up.TradeDate,
		ObservedAt: observedAt, SystemObservedAt: systemObservedAt,
		LimitStatus:      status,
		UpPoolTotal:      up.Total,
		DownPoolTotal:    down.Total,
		UpPoolComplete:   upComplete,
		DownPoolComplete: downComplete,
		Source:           up.Source,
		QualityStatus:    quality,
	}
	if err := payload.Validate(); err != nil {
		return LimitPoolFactsPayload{}, err
	}
	return payload, nil
}

func limitPoolComplete(pool *model.LimitPoolSnapshot) bool {
	return !pool.TotalIsLowerBound && pool.Total >= 0 && pool.Total == len(pool.Items)
}

func limitPoolContainsSymbol(pool *model.LimitPoolSnapshot, symbol string) bool {
	for _, item := range pool.Items {
		if strings.TrimSpace(item.Symbol) == symbol {
			return true
		}
	}
	return false
}

func limitPoolQuality(up, down *model.LimitPoolSnapshot) (QualityStatus, error) {
	degraded := false
	for _, pool := range []*model.LimitPoolSnapshot{up, down} {
		switch {
		case !pool.HasData:
			// 空池只能由源端声明歧义（unknown）：这正是「无法区分零事件与日期不可用」。
			// 声称 valid/degraded 却没有任何行属于自相矛盾，必须拒绝。
			if pool.QualityStatus != model.QualityUnknown {
				return "", fmt.Errorf("%w: empty %s pool reports quality %q", ErrInvalidLimitPoolFacts, pool.PoolType, pool.QualityStatus)
			}
			degraded = true
		case pool.QualityStatus == model.QualityValid:
		case pool.QualityStatus == model.QualityDegraded:
			degraded = true
		default:
			return "", fmt.Errorf("%w: unusable pool quality %q", ErrInvalidLimitPoolFacts, pool.QualityStatus)
		}
	}
	if degraded {
		return QualityDegraded, nil
	}
	return QualityValid, nil
}

func validLimitPoolSymbol(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && len(value) <= 32 && !strings.ContainsAny(value, " \t\n")
}

func validLimitPoolTradeDate(value string) bool {
	if value == "" || len(value) != len("2006-01-02") {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return false
	}
	return parsed.Format("2006-01-02") == value
}

// Validate 校验身份、时间顺序与状态自洽性。
// none 是唯一可能让门禁放行的取值，因此必须由两个完整池共同支撑。
func (payload LimitPoolFactsPayload) Validate() error {
	if payload.SchemaVersion != LimitPoolFactsPayloadSchemaVersion ||
		payload.PayloadKind != LimitPoolFactsPayloadKind ||
		!validLimitPoolSymbol(payload.Symbol) ||
		!validLimitPoolTradeDate(payload.TradeDate) ||
		payload.Source == "" {
		return ErrInvalidLimitPoolFacts
	}
	if payload.UpPoolTotal < 0 || payload.DownPoolTotal < 0 {
		return ErrInvalidLimitPoolFacts
	}
	if payload.ObservedAt.IsZero() || payload.SystemObservedAt.IsZero() ||
		!isZeroUTCOffset(payload.ObservedAt) || !isZeroUTCOffset(payload.SystemObservedAt) ||
		payload.ObservedAt.After(payload.SystemObservedAt) {
		return ErrInvalidLimitPoolFacts
	}
	switch payload.LimitStatus {
	case LimitPoolStatusNone:
		if !payload.UpPoolComplete || !payload.DownPoolComplete {
			return ErrInvalidLimitPoolFacts
		}
	case LimitPoolStatusUp, LimitPoolStatusDown, LimitPoolStatusUnknown:
	default:
		return ErrInvalidLimitPoolFacts
	}
	if payload.QualityStatus != QualityValid && payload.QualityStatus != QualityDegraded {
		return ErrInvalidLimitPoolFacts
	}
	return nil
}

// isZeroUTCOffset 只判断时刻的 UTC 偏移，不依赖 Go Location 对象身份。
func isZeroUTCOffset(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
