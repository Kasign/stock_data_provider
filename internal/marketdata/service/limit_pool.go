package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

// 全量涨跌停池取数的失败分类。
//
// 区分这两类不是措辞问题：源不可用（网络/协议/超时）重试可能成功，
// 源返回不自洽的池（部分行、下界总量）重试没有意义。上层诊断与告警需要据此分流。
var (
	ErrLimitPoolSourceUnavailable = app.ErrLimitPoolFactsSourceUnavailable
	ErrLimitPoolSourceIncomplete  = app.ErrLimitPoolFactsSourceIncomplete
)

// FetchFullLimitPool 按配置的 Provider 顺序读取指定交易日的**全量**涨跌停池。
//
// 该方法是「可交易性事实」的唯一来源：只有能表达「某证券不在池内」的完整池
// 才能支撑 price_limit 结论。因此：
//   - 只接受实现 provider.FullLimitPoolProvider 的来源，限额接口一律跳过；
//   - 返回前复核 Total == len(Items) 且非下界，任一不成立即视为该来源失败；
//   - 绝不以部分池冒充完整池，也不跨来源拼接。
func (s *DataService) FetchFullLimitPool(
	ctx context.Context, poolType, tradeDate string,
) (*model.LimitPoolSnapshot, error) {
	if s == nil || len(s.limitPoolProviders) == 0 {
		return nil, &app.LimitPoolFactsInputError{Reason: app.LimitPoolFactsInputSourceUnavailable, Detail: "no enabled limit-pool provider"}
	}
	poolType = strings.ToLower(strings.TrimSpace(poolType))
	if poolType != "up" && poolType != "down" {
		return nil, fmt.Errorf("unsupported limit-pool type %q; want up or down", poolType)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var failures []string
	incomplete := false
	var accepted *model.LimitPoolSnapshot
	walkErr := s.walkLimitPoolProviders(ctx,
		func(candidate provider.LimitPoolProvider) (*model.LimitPoolSnapshot, error) {
			full, ok := candidate.(provider.FullLimitPoolProvider)
			if !ok {
				return nil, errors.New("provider cannot return a full limit pool")
			}
			return full.FetchFullLimitPool(ctx, poolType, tradeDate)
		},
		func(candidate provider.LimitPoolProvider, snapshot *model.LimitPoolSnapshot, fetchErr error) (bool, error) {
			if fetchErr != nil {
				failures = append(failures, formatLimitPoolProviderFailure(candidate.Name(), fetchErr))
				return false, nil
			}
			if err := validateFullLimitPool(poolType, tradeDate, candidate.Name(), snapshot); err != nil {
				incomplete = true
				failures = append(failures, formatLimitPoolProviderFailure(candidate.Name(), err))
				return false, nil
			}
			// 零事件池是合法结果：是否可用由载荷层结合同日兄弟池判定，这里原样返回。
			accepted = snapshot
			return true, nil
		},
	)
	if walkErr != nil {
		return nil, walkErr
	}
	if accepted != nil {
		return accepted, nil
	}
	reason := app.LimitPoolFactsInputSourceUnavailable
	if incomplete {
		reason = app.LimitPoolFactsInputSourceIncomplete
	}
	detail := strings.Join(failures, "; ")
	if detail == "" {
		detail = "all limit-pool providers returned no usable data"
	}
	return nil, &app.LimitPoolFactsInputError{Reason: reason, Detail: detail}
}

type limitPoolProviderFetch func(provider.LimitPoolProvider) (*model.LimitPoolSnapshot, error)
type limitPoolProviderVisit func(provider.LimitPoolProvider, *model.LimitPoolSnapshot, error) (bool, error)

// walkLimitPoolProviders 统一两种涨跌停池查询的 Provider 顺序、Context 检查和 fallback 停止机制。
// 查询模式自己的完整性、质量、缓存和错误分类仍由调用方处理。
func (s *DataService) walkLimitPoolProviders(
	ctx context.Context,
	fetch limitPoolProviderFetch,
	visit limitPoolProviderVisit,
) error {
	if s == nil || fetch == nil || visit == nil {
		return errors.New("limit-pool Provider traversal is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, candidate := range s.limitPoolProviders {
		if err := ctx.Err(); err != nil {
			return err
		}
		snapshot, fetchErr := fetch(candidate)
		if errors.Is(fetchErr, context.Canceled) || errors.Is(fetchErr, context.DeadlineExceeded) {
			return fetchErr
		}
		stop, visitErr := visit(candidate, snapshot, fetchErr)
		if visitErr != nil {
			return visitErr
		}
		if stop {
			return nil
		}
	}
	return nil
}

func formatLimitPoolProviderFailure(providerName string, err error) string {
	if err == nil {
		return providerName
	}
	return providerName + ": " + err.Error()
}

func validateFullLimitPool(poolType, tradeDate, providerName string, snapshot *model.LimitPoolSnapshot) error {
	if snapshot == nil {
		return errors.New("limit-pool provider returned an empty snapshot")
	}
	if snapshot.PoolType != poolType {
		return fmt.Errorf("limit-pool type mismatch: requested %s got %q", poolType, snapshot.PoolType)
	}
	if snapshot.TradeDate != tradeDate {
		return fmt.Errorf("limit-pool trade_date mismatch: requested %s got %q", tradeDate, snapshot.TradeDate)
	}
	if strings.TrimSpace(snapshot.Source) == "" || snapshot.Source != providerName {
		return errors.New("limit-pool source is missing or does not match the provider")
	}
	// ProviderTimestamp 按上游契约表示数据就绪时间，是业务可用性证据；
	// FetchedAt 则是本地采集审计时间，不得用它代替来源数据就绪时间。
	if snapshot.FetchedAt.IsZero() || snapshot.ProviderTimestamp == nil ||
		snapshot.ProviderTimestamp.IsZero() ||
		snapshot.ProviderTimestamp.After(snapshot.FetchedAt) ||
		snapshot.ProviderTimestamp.In(marketLocation()).Format("2006-01-02") != tradeDate {
		return errors.New("limit-pool source business available_at is missing or inconsistent with trade_date")
	}
	if reportDate := strings.TrimSpace(snapshot.ProviderReportDate); reportDate != "" && reportDate != tradeDate {
		return fmt.Errorf("limit-pool provider report date does not match requested trade_date: requested=%s returned=%s", tradeDate, reportDate)
	}
	// 零行是合法形态：当日该池没有涨跌停证券（强势日跌停常为 0）。
	// 「零事件」还是「该交易日不可用」是日期级歧义，必须由载荷层结合同日兄弟池判定；
	// 取数层把它升级成硬错误，会让 price_limit 在没有跌停的日子整体不可用。
	if len(snapshot.Items) == 0 {
		if snapshot.Total != 0 {
			return fmt.Errorf("limit-pool is partial: total=%d items=0", snapshot.Total)
		}
		return nil
	}
	if !snapshot.HasData {
		return errors.New("limit-pool provider returned no data flag")
	}
	if snapshot.TotalIsLowerBound {
		return errors.New("limit-pool total is a lower bound; completeness cannot be asserted")
	}
	if snapshot.Total != len(snapshot.Items) {
		return fmt.Errorf("limit-pool is partial: total=%d items=%d", snapshot.Total, len(snapshot.Items))
	}
	return nil
}
