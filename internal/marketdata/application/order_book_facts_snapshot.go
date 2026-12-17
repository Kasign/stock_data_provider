package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

var (
	ErrOrderBookFactsSnapshotCreationUnavailable = errors.New("order-book facts snapshot creator unavailable")

	// ErrOrderBookFactsSnapshotStaleAsOf 表示来源盘口业务观察时刻晚于请求的 system_as_of：
	// 系统事后采集时间不参与历史业务准入。
	ErrOrderBookFactsSnapshotStaleAsOf = errors.New("order-book observation is later than the requested system_as_of")
)

// OrderBookReader 是 Data 模块内的真实盘口来源窄端口。
// 它只返回带来源时间的事实，不接受调用方传入的盘口数值。
type OrderBookReader interface {
	FetchOrderBook(ctx context.Context, symbol string) (*model.OrderBook, error)
}

type OrderBookFactsSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// OrderBookFactsSnapshotCollector 只负责产出并持久化日内盘口事实快照，**不签发授权**。
//
// 它供 Run 之前的采集工具预置事实使用：授权仍由读取方在需要时签发，
// 因此采集器不需要 Owner 级凭据，权限面最小。
type OrderBookFactsSnapshotCollector struct {
	reader     OrderBookReader
	repository snapshotport.OrderBookFactsSnapshotRepository
}

func NewOrderBookFactsSnapshotCollector(
	reader OrderBookReader,
	repository snapshotport.OrderBookFactsSnapshotRepository,
) (*OrderBookFactsSnapshotCollector, error) {
	if reader == nil || repository == nil {
		return nil, ErrOrderBookFactsSnapshotCreationUnavailable
	}
	return &OrderBookFactsSnapshotCollector{reader: reader, repository: repository}, nil
}

// Persist 产出并持久化盘口事实快照，不产生任何授权决策。
// 指定 systemAsOf 时复用不晚于该时点的快照；零值用于 Run 前准备，必须重新读取盘口，
// 避免把上一次 Run 的旧盘口当成当前可成交量。
//
// systemAsOf 为零值时，Manifest.SystemAsOf 使用 Provider 返回的实际系统观测时刻。
// Run 创建后，Stage Creator 按来源 ObservedAt 筛选；若原 Manifest.SystemAsOf 晚于 Run cutoff，
// 会重新生成绑定当前 Run cutoff 的 Manifest，Payload.SystemObservedAt 仍保留真实采集时刻。
func (c *OrderBookFactsSnapshotCollector) Persist(
	ctx context.Context, symbol string, systemAsOf time.Time, purpose string,
) (string, error) {
	if c == nil || c.reader == nil || c.repository == nil || ctx == nil {
		return "", ErrOrderBookFactsSnapshotCreationUnavailable
	}
	symbol = strings.TrimSpace(symbol)
	if symbol == "" || symbol != strings.TrimSpace(symbol) {
		return "", errors.New("order-book facts snapshot symbol is required and must be canonical")
	}
	asOfFromObservation := systemAsOf.IsZero()
	if !asOfFromObservation && systemAsOf.Location() != time.UTC {
		return "", errors.New("order-book facts snapshot requires a UTC system_as_of")
	}
	if strings.TrimSpace(purpose) == "" {
		return "", errors.New("order-book facts snapshot purpose is required")
	}
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(callerRef) == "" {
		return "", ErrDataAuthorizationDenied
	}

	// 历史 Run 可复用事后采集、但来源盘口时刻不晚于研究 cutoff 的真实历史快照。
	// 缺少此类快照时明确不可用，不能用实时盘口回填；实时 Provider 只用于 Run 前预采集。
	if !asOfFromObservation {
		existing, err := c.repository.GetLatestOrderBookFactsSnapshotAtOrBefore(ctx, symbol, purpose, systemAsOf)
		switch {
		case err == nil:
			if existing.Manifest.Symbol != symbol || existing.Manifest.PurposeCode != purpose {
				return "", errors.New("reused order-book facts snapshot binding does not match the request")
			}
			reusedObservedAt, parseErr := time.Parse(time.RFC3339Nano, existing.Manifest.ObservedAt)
			if parseErr != nil || reusedObservedAt.After(systemAsOf) {
				return "", errors.New("reused order-book facts source observation is after the requested research cutoff")
			}
			marketLocation := time.FixedZone("Asia/Shanghai", 8*60*60)
			if reusedObservedAt.In(marketLocation).Format("2006-01-02") != systemAsOf.In(marketLocation).Format("2006-01-02") {
				return "", &app.OrderBookFactsInputError{
					Reason: app.OrderBookFactsInputSourceUnavailable,
					Detail: "source_observation_trade_date_mismatch",
				}
			}
			reusedSystemAsOf, parseErr := time.Parse(time.RFC3339Nano, existing.Manifest.SystemAsOf)
			if parseErr != nil {
				return "", errors.New("reused order-book facts snapshot has an invalid system_as_of")
			}
			if reusedSystemAsOf.After(systemAsOf) || existing.Manifest.CallerRef != callerRef {
				// 快照原始采集时刻晚于 Run cutoff，但来源盘口时刻在 cutoff 前。
				// 为 Quant 提供与当前 Run 绑定的不可变 Manifest，同时保留 Payload.SystemObservedAt。
				rebound, buildErr := app.BuildOrderBookFactsSnapshot(
					existing.Payload, existing.Manifest.Sources, callerRef, purpose, systemAsOf,
				)
				if buildErr != nil {
					return "", fmt.Errorf("rebind historical order-book facts snapshot to research cutoff: %w", buildErr)
				}
				if saveErr := c.repository.SaveOrderBookFactsSnapshot(ctx, rebound); saveErr != nil {
					return "", fmt.Errorf("persist cutoff-bound order-book facts snapshot: %w", saveErr)
				}
				return rebound.Manifest.SnapshotRef, nil
			}
			return existing.Manifest.SnapshotRef, nil
		case errors.Is(err, snapshotport.ErrOrderBookFactsSnapshotNotFound):
			if !asOfFromObservation {
				return "", &app.OrderBookFactsInputError{
					Reason: app.OrderBookFactsInputSourceUnavailable,
					Detail: "no order-book snapshot has source observed_at at or before the requested research cutoff",
				}
			}
			// 零值仅用于非历史预采集：没有可复用快照时允许读取实时 Provider。
		default:
			return "", fmt.Errorf("lookup reusable order-book facts Snapshot: %w", err)
		}
	}

	book, err := c.reader.FetchOrderBook(ctx, symbol)
	if err != nil {
		return "", fmt.Errorf("read live order book for Snapshot: %w", err)
	}
	if book == nil {
		return "", errors.New("order-book reader returned an empty snapshot")
	}
	canonicalSymbol, err := normalize.NormalizeSymbol(book.Symbol)
	if err != nil || canonicalSymbol != symbol {
		return "", errors.New("order-book source identity does not match the request")
	}
	snapshotAsOf := systemAsOf
	if asOfFromObservation {
		if book.SystemObservedAt.IsZero() {
			return "", errors.New("order-book source system observation time is missing")
		}
		snapshotAsOf = book.SystemObservedAt.UTC()
	}
	// ObservedAt 是盘口事实自身的来源时刻；SystemObservedAt 是本系统采集审计时间。
	// 允许事后采集的真实历史盘口，但绝不允许用截止点之后的实时盘口回填历史。
	if book.ObservedAt.After(snapshotAsOf) {
		return "", fmt.Errorf("%w: observed_at=%s system_observed_at=%s system_as_of=%s",
			ErrOrderBookFactsSnapshotStaleAsOf,
			book.ObservedAt.Format(time.RFC3339Nano),
			book.SystemObservedAt.Format(time.RFC3339Nano),
			snapshotAsOf.Format(time.RFC3339Nano))
	}
	payload, err := app.BuildOrderBookFactsPayload(*book)
	if err != nil {
		return "", err
	}
	sources := []app.DailyBarsCloseSeriesSource{{SourceRef: book.Source}}
	snapshot, err := app.BuildOrderBookFactsSnapshot(payload, sources, callerRef, purpose, snapshotAsOf)
	if err != nil {
		return "", fmt.Errorf("build order-book facts Snapshot: %w", err)
	}
	if err := c.repository.SaveOrderBookFactsSnapshot(ctx, snapshot); err != nil {
		return "", fmt.Errorf("persist order-book facts Snapshot: %w", err)
	}
	return snapshot.Manifest.SnapshotRef, nil
}

// OrderBookFactsSnapshotCreator 是日内盘口授权快照的唯一生产入口。
// 它在 Collector 之上追加授权签发；不返回 Payload，下游必须通过授权读取入口获得事实。
type OrderBookFactsSnapshotCreator struct {
	collector *OrderBookFactsSnapshotCollector
	owner     *DataAuthorizationOwner
}

func NewOrderBookFactsSnapshotCreator(
	reader OrderBookReader,
	repository snapshotport.OrderBookFactsSnapshotRepository,
	owner *DataAuthorizationOwner,
) (*OrderBookFactsSnapshotCreator, error) {
	if owner == nil {
		return nil, ErrOrderBookFactsSnapshotCreationUnavailable
	}
	collector, err := NewOrderBookFactsSnapshotCollector(reader, repository)
	if err != nil {
		return nil, err
	}
	return &OrderBookFactsSnapshotCreator{collector: collector, owner: owner}, nil
}

// Create 读取一次真实盘口、构建并持久化不可变快照，最后签发绑定的盘口数据类授权。
// 授权签发失败时允许留下不可变快照，但绝不返回可消费引用。
func (c *OrderBookFactsSnapshotCreator) Create(
	ctx context.Context, symbol string, systemAsOf time.Time, purpose string,
) (OrderBookFactsSnapshotReferences, error) {
	if c == nil || c.collector == nil || c.owner == nil || ctx == nil {
		return OrderBookFactsSnapshotReferences{}, ErrOrderBookFactsSnapshotCreationUnavailable
	}
	if systemAsOf.IsZero() || systemAsOf.Location() != time.UTC {
		return OrderBookFactsSnapshotReferences{}, errors.New("order-book facts snapshot requires a UTC system_as_of")
	}
	snapshotRef, err := c.collector.Persist(ctx, symbol, systemAsOf, purpose)
	if err != nil {
		return OrderBookFactsSnapshotReferences{}, err
	}
	authorizationRef, err := c.owner.IssueFor(
		ctx, snapshotRef, purpose, authorization.OrderBookFactsPolicyRef,
	)
	if err != nil {
		return OrderBookFactsSnapshotReferences{}, fmt.Errorf("Snapshot exists but authorization was not issued: %w", err)
	}
	return OrderBookFactsSnapshotReferences{
		SnapshotRef: snapshotRef, AuthorizationRef: authorizationRef,
	}, nil
}
