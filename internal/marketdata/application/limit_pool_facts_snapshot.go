package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/markettime"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

var ErrLimitPoolFactsSnapshotCreationUnavailable = errors.New("limit-pool facts snapshot creator unavailable")

// LimitPoolReader 是 Data 模块内的全量涨跌停池来源窄端口。
// 必须返回完整池（Total == len(Items)）；部分池不得被当作「未涨跌停」的证据。
type LimitPoolReader interface {
	FetchFullLimitPool(ctx context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error)
}

type LimitPoolFactsSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// LimitPoolFactsSnapshotCollector 只负责产出并持久化涨跌停事实快照，**不签发授权**。
//
// 它供采集工具/调度在 Run 之前预置事实使用：授权仍由读取方在需要时签发，
// 因此采集器不需要 Owner 级凭据，权限面最小。
type LimitPoolFactsSnapshotCollector struct {
	reader     LimitPoolReader
	repository snapshotport.LimitPoolFactsSnapshotRepository
}

func NewLimitPoolFactsSnapshotCollector(
	reader LimitPoolReader,
	repository snapshotport.LimitPoolFactsSnapshotRepository,
) (*LimitPoolFactsSnapshotCollector, error) {
	if reader == nil || repository == nil {
		return nil, ErrLimitPoolFactsSnapshotCreationUnavailable
	}
	return &LimitPoolFactsSnapshotCollector{reader: reader, repository: repository}, nil
}

// Persist 按来源业务时刻不晚于研究截止点的条件复用不可变事实快照；没有合格快照时按指定 trade_date 补采。
// systemAsOf 同时约束研究业务日期已收盘，并筛选 Payload.ObservedAt；不限制 FetchedAt/SystemObservedAt。
// 它只做事实固化，不产生任何授权决策。
func (c *LimitPoolFactsSnapshotCollector) Persist(
	ctx context.Context, symbol, tradeDate string, systemAsOf time.Time, purpose string,
) (string, error) {
	if c == nil || c.reader == nil || c.repository == nil || ctx == nil {
		return "", ErrLimitPoolFactsSnapshotCreationUnavailable
	}
	symbol = strings.TrimSpace(symbol)
	tradeDate = strings.TrimSpace(tradeDate)
	if symbol == "" || symbol != strings.TrimSpace(symbol) {
		return "", errors.New("limit-pool facts snapshot symbol is required and must be canonical")
	}
	if tradeDate == "" || tradeDate != strings.TrimSpace(tradeDate) {
		return "", errors.New("limit-pool facts snapshot trade_date is required")
	}
	asOfFromObservation := systemAsOf.IsZero()
	if !asOfFromObservation && !zeroUTCOffset(systemAsOf) {
		return "", errors.New("limit-pool facts snapshot requires a UTC system_as_of")
	}
	if !asOfFromObservation && !limitPoolTradeDateClosed(tradeDate, systemAsOf) {
		return "", errors.New("limit-pool facts require a system_as_of at or after the trade date close")
	}
	if strings.TrimSpace(purpose) == "" {
		return "", errors.New("limit-pool facts snapshot purpose is required")
	}
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(callerRef) == "" {
		return "", ErrDataAuthorizationDenied
	}

	existing, err := c.repository.GetReusableLimitPoolFactsSnapshotAtOrBefore(ctx, symbol, tradeDate, purpose, systemAsOf)
	switch {
	case err == nil:
		if existing.Manifest.Symbol != symbol || existing.Manifest.TradeDate != tradeDate ||
			existing.Manifest.PurposeCode != purpose {
			return "", errors.New("reused limit-pool facts snapshot binding does not match the request")
		}
		if existing.Payload.TradeDate != tradeDate || existing.Payload.Symbol != symbol {
			return "", errors.New("reused limit-pool facts payload identity does not match the request")
		}
		// 复用时只比较来源业务时刻；快照生成/采集时间晚于 cutoff 不应阻止真实历史事实，
		// 但来源事实本身晚于 cutoff 必须拒绝。
		if !asOfFromObservation && existing.Payload.ObservedAt.After(systemAsOf) {
			return "", &app.LimitPoolFactsInputError{
				Reason: app.LimitPoolFactsInputSourceUnavailable,
				Detail: "reused_business_trade_date_after_research_cutoff",
			}
		}
		reusedSystemAsOf, parseErr := time.Parse(time.RFC3339Nano, existing.Manifest.SystemAsOf)
		if parseErr != nil {
			return "", errors.New("reused limit-pool facts snapshot has an invalid system_as_of")
		}
		needsRebind := existing.Manifest.CallerRef != callerRef
		if !asOfFromObservation && reusedSystemAsOf.After(systemAsOf) {
			needsRebind = true
		}
		if needsRebind {
			// 事后采集的历史事实可以复用，但 Manifest 必须绑定当前 Run cutoff；
			// 预采集时则保留原采集时点。Payload.SystemObservedAt 始终保留真实审计时间。
			rebindAsOf := systemAsOf
			if asOfFromObservation {
				rebindAsOf = reusedSystemAsOf
			}
			rebound, buildErr := app.BuildLimitPoolFactsSnapshot(
				existing.Payload, existing.Manifest.Sources, callerRef, purpose, rebindAsOf,
			)
			if buildErr != nil {
				return "", fmt.Errorf("rebind historical limit-pool facts snapshot: %w", buildErr)
			}
			if saveErr := c.repository.SaveLimitPoolFactsSnapshot(ctx, rebound); saveErr != nil {
				return "", fmt.Errorf("persist rebound limit-pool facts snapshot: %w", saveErr)
			}
			return rebound.Manifest.SnapshotRef, nil
		}
		return existing.Manifest.SnapshotRef, nil
	case errors.Is(err, snapshotport.ErrLimitPoolFactsSnapshotNotFound):
		// Provider 接口按 trade_date 查询历史全量池；允许事后补采，不允许使用当前日期数据替代。
	default:
		return "", fmt.Errorf("lookup reusable limit-pool facts Snapshot: %w", err)
	}

	up, err := c.reader.FetchFullLimitPool(ctx, "up", tradeDate)
	if err != nil {
		return "", fmt.Errorf("read full limit-up pool: %w", err)
	}
	down, err := c.reader.FetchFullLimitPool(ctx, "down", tradeDate)
	if err != nil {
		return "", fmt.Errorf("read full limit-down pool: %w", err)
	}
	if up == nil || down == nil {
		return "", errors.New("limit-pool reader returned an empty snapshot")
	}
	if up.TradeDate != tradeDate || down.TradeDate != tradeDate {
		return "", errors.New("limit-pool source trade date does not match the request")
	}
	canonicalSymbol, err := normalize.NormalizeSymbol(symbol)
	if err != nil || canonicalSymbol != symbol || strings.ContainsAny(symbol, " \t\n") {
		return "", errors.New("limit-pool request symbol is not canonical")
	}

	payload, err := app.BuildLimitPoolFactsPayload(up, down, symbol)
	if err != nil {
		if errors.Is(err, app.ErrLimitPoolFactsSourceTimeUnknown) {
			return "", &app.LimitPoolFactsInputError{
				Reason: app.LimitPoolFactsInputSourceUnavailable,
				Detail: "source_business_available_time_unknown",
			}
		}
		return "", err
	}
	if !asOfFromObservation && payload.ObservedAt.After(systemAsOf) {
		return "", &app.LimitPoolFactsInputError{
			Reason: app.LimitPoolFactsInputSourceUnavailable,
			Detail: "source_business_available_time_after_research_cutoff",
		}
	}
	snapshotAsOf := systemAsOf
	if asOfFromObservation {
		// 预采集快照的 SystemAsOf 记录采集时点；ObservedAt 保持交易日收盘业务时刻。
		snapshotAsOf = payload.SystemObservedAt.UTC()
	}
	if !limitPoolTradeDateClosed(tradeDate, snapshotAsOf) {
		return "", errors.New("limit-pool facts require a snapshot instant at or after the trade date close")
	}
	sources := []app.DailyBarsCloseSeriesSource{{SourceRef: up.Source}}
	snapshot, err := app.BuildLimitPoolFactsSnapshot(payload, sources, callerRef, purpose, snapshotAsOf)
	if err != nil {
		return "", fmt.Errorf("build limit-pool facts Snapshot: %w", err)
	}
	if err := c.repository.SaveLimitPoolFactsSnapshot(ctx, snapshot); err != nil {
		return "", fmt.Errorf("persist limit-pool facts Snapshot: %w", err)
	}
	return snapshot.Manifest.SnapshotRef, nil
}

// LimitPoolFactsSnapshotCreator 是涨跌停事实授权快照的唯一生产入口。
// 它在 Collector 之上追加授权签发，供 Risk Stage 在读取时使用。
type LimitPoolFactsSnapshotCreator struct {
	collector *LimitPoolFactsSnapshotCollector
	owner     *DataAuthorizationOwner
}

func NewLimitPoolFactsSnapshotCreator(
	reader LimitPoolReader,
	repository snapshotport.LimitPoolFactsSnapshotRepository,
	owner *DataAuthorizationOwner,
) (*LimitPoolFactsSnapshotCreator, error) {
	if reader == nil || repository == nil || owner == nil {
		return nil, ErrLimitPoolFactsSnapshotCreationUnavailable
	}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		return nil, err
	}
	return &LimitPoolFactsSnapshotCreator{collector: collector, owner: owner}, nil
}

// Create 读取当日两个全量池、构建并持久化不可变快照，最后签发绑定的数据类授权。
func (c *LimitPoolFactsSnapshotCreator) Create(
	ctx context.Context, symbol, tradeDate string, systemAsOf time.Time, purpose string,
) (LimitPoolFactsSnapshotReferences, error) {
	if c == nil || c.collector == nil || c.owner == nil || ctx == nil {
		return LimitPoolFactsSnapshotReferences{}, ErrLimitPoolFactsSnapshotCreationUnavailable
	}
	snapshotRef, err := c.collector.Persist(ctx, symbol, tradeDate, systemAsOf, purpose)
	if err != nil {
		return LimitPoolFactsSnapshotReferences{}, err
	}
	authorizationRef, err := c.owner.IssueFor(
		ctx, snapshotRef, purpose, authorization.LimitPoolFactsPolicyRef,
	)
	if err != nil {
		return LimitPoolFactsSnapshotReferences{}, fmt.Errorf("limit-pool facts Snapshot exists but authorization was not issued: %w", err)
	}
	return LimitPoolFactsSnapshotReferences{SnapshotRef: snapshotRef, AuthorizationRef: authorizationRef}, nil
}

// limitPoolTradeDateClosed 要求 system_as_of 不早于交易日 15:00 市场本地时间。
// 收盘前的池子不完整，不能用来断言「未涨跌停」。
func limitPoolTradeDateClosed(tradeDate string, systemAsOf time.Time) bool {
	location := markettime.Location()
	day, err := time.ParseInLocation("2006-01-02", tradeDate, location)
	if err != nil {
		return false
	}
	closeAt := time.Date(day.Year(), day.Month(), day.Day(), 15, 0, 0, 0, location)
	return !systemAsOf.Before(closeAt)
}

// zeroUTCOffset 只判断时间的 UTC 偏移，不依赖 Go Location 对象身份。
func zeroUTCOffset(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
