package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// fullLimitPoolTestProvider 只实现全量接口，用于验证 DataService 的全量入口语义。
type fullLimitPoolTestProvider struct {
	name     string
	snapshot *model.LimitPoolSnapshot
	err      error
	calls    int
}

func (p *fullLimitPoolTestProvider) Name() string { return p.name }

func (p *fullLimitPoolTestProvider) FetchLimitPool(
	context.Context, string, string, int,
) (*model.LimitPoolSnapshot, error) {
	return nil, errors.New("capped interface must not be used by the full entry point")
}

func (p *fullLimitPoolTestProvider) FetchFullLimitPool(
	_ context.Context, poolType, tradeDate string,
) (*model.LimitPoolSnapshot, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	if p.snapshot == nil {
		return nil, errors.New("test snapshot is nil")
	}
	out := *p.snapshot
	out.PoolType = poolType
	out.TradeDate = tradeDate
	return &out, nil
}

// TestFetchFullLimitPoolReturnsZeroEventPool 覆盖真实强势交易日：跌停池 tc=0、pool=[]，
// 客户端给出 HasData=false。这不是"源不可用"，而是"当日该池零事件"。
// 该歧义必须留给载荷层结合同日兄弟池判定；取数层把它升级成硬错误会让 price_limit
// 在没有跌停的日子整体不可用。
func TestFetchFullLimitPoolReturnsZeroEventPool(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	svc := newLimitPoolFallbackService(&fullLimitPoolTestProvider{
		name:     "eastmoney",
		snapshot: unknownEmptyLimitPoolForTest("eastmoney", tradeDate),
	})

	got, err := svc.FetchFullLimitPool(context.Background(), "down", tradeDate)
	if err != nil {
		t.Fatalf("zero-event pool must be returned instead of rejected: %v", err)
	}
	if got == nil || got.Total != 0 || len(got.Items) != 0 {
		t.Fatalf("expected an empty pool snapshot, got %+v", got)
	}
	if got.HasData {
		t.Fatal("empty pool must not claim data")
	}
	if got.TradeDate != tradeDate || got.Source != "eastmoney" {
		t.Fatalf("empty pool lost identity: %+v", got)
	}
}

// TestFetchFullLimitPoolRejectsPartialPool 确认「部分池冒充完整池」仍是硬错误。
func TestFetchFullLimitPoolRejectsPartialPool(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	partial := dataLimitPoolForTest("eastmoney", tradeDate)
	partial.Total = 2 // 只返回 1 条
	svc := newLimitPoolFallbackService(&fullLimitPoolTestProvider{name: "eastmoney", snapshot: partial})

	if _, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate); err == nil {
		t.Fatal("partial pool must be rejected")
	} else if !errors.Is(err, ErrLimitPoolSourceIncomplete) {
		t.Fatalf("partial pool error = %v, want ErrLimitPoolSourceIncomplete", err)
	} else {
		var input *app.LimitPoolFactsInputError
		if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceIncomplete {
			t.Fatalf("error = %v, want source_incomplete", err)
		}
	}
}

// TestFetchFullLimitPoolClassifiesUnavailableSource 确认网络/协议失败被归类为「源不可用」，
// 与「源给了脏数据」区分开：前者重试有意义，后者没有。
func TestFetchFullLimitPoolClassifiesUnavailableSource(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	svc := newLimitPoolFallbackService(&fullLimitPoolTestProvider{
		name: "eastmoney",
		err:  errors.New("dial tcp: connection reset by peer"),
	})

	if _, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate); err == nil {
		t.Fatal("unavailable source must return an error")
	} else if !errors.Is(err, ErrLimitPoolSourceUnavailable) {
		t.Fatalf("unavailable source error = %v, want ErrLimitPoolSourceUnavailable", err)
	} else {
		var input *app.LimitPoolFactsInputError
		if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceUnavailable {
			t.Fatalf("error = %v, want source_unavailable", err)
		}
	}
}

// TestFetchFullLimitPoolRequiresFullProvider 确认只有限额接口的来源不能被当作全量来源。
func TestFetchFullLimitPoolRequiresFullProvider(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	svc := newLimitPoolFallbackService(&limitPoolFallbackTestProvider{
		name:     "capped-only",
		snapshot: dataLimitPoolForTest("capped-only", tradeDate),
	})

	if _, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate); err == nil {
		t.Fatal("capped-only provider must not satisfy the full entry point")
	} else if !errors.Is(err, ErrLimitPoolSourceUnavailable) {
		t.Fatalf("capped-only error = %v, want ErrLimitPoolSourceUnavailable", err)
	}
}

func TestFetchFullLimitPoolSkipsCappedProviderAndFallsBackToFullProvider(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	capped := &limitPoolFallbackTestProvider{
		name: "capped-only", snapshot: dataLimitPoolForTest("capped-only", tradeDate),
	}
	full := &fullLimitPoolTestProvider{
		name: "eastmoney", snapshot: dataLimitPoolForTest("eastmoney", tradeDate),
	}
	svc := newLimitPoolFallbackService(capped, full)

	got, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate)
	if err != nil {
		t.Fatalf("FetchFullLimitPool returned error: %v", err)
	}
	if got == nil || got.Source != "eastmoney" {
		t.Fatalf("expected the full provider result after skipping capped provider, got %+v", got)
	}
	if capped.calls != 0 || full.calls != 1 {
		t.Fatalf("provider calls capped=%d full=%d, want 0/1", capped.calls, full.calls)
	}
}

func TestFetchFullLimitPoolAcceptsProviderWithoutObservationTimestamp(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	withoutObservationTime := dataLimitPoolForTest("eastmoney", tradeDate)
	withoutObservationTime.ProviderTimestamp = nil
	first := &fullLimitPoolTestProvider{name: "eastmoney", snapshot: withoutObservationTime}
	fallback := &fullLimitPoolTestProvider{
		name: "hithink", snapshot: dataLimitPoolForTest("hithink", tradeDate),
	}
	svc := newLimitPoolFallbackService(first, fallback)

	got, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate)
	if err != nil {
		t.Fatalf("provider observation timestamp is audit-only and must not block a valid trade-date fact: %v", err)
	}
	if got == nil || got.Source != "eastmoney" {
		t.Fatalf("expected the first valid historical provider result, got %+v", got)
	}
	if first.calls != 1 || fallback.calls != 0 {
		t.Fatalf("provider calls without_observation=%d fallback=%d, want 1/0", first.calls, fallback.calls)
	}
}

func TestFetchFullLimitPoolDoesNotGateOnProviderObservationDate(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	observationDateDiffers := dataLimitPoolForTest("eastmoney", tradeDate)
	observationDateDiffers.ProviderReportDate = "2026-12-10"
	first := &fullLimitPoolTestProvider{name: "eastmoney", snapshot: observationDateDiffers}
	fallback := &fullLimitPoolTestProvider{
		name: "hithink", snapshot: dataLimitPoolForTest("hithink", tradeDate),
	}
	svc := newLimitPoolFallbackService(first, fallback)

	got, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate)
	if err != nil {
		t.Fatalf("provider observation date is audit-only and must not block a valid trade-date fact: %v", err)
	}
	if got == nil || got.Source != "eastmoney" {
		t.Fatalf("expected first provider result despite its observation date, got %+v", got)
	}
	if first.calls != 1 || fallback.calls != 0 {
		t.Fatalf("provider calls observation=%d fallback=%d, want 1/0", first.calls, fallback.calls)
	}
}

func TestFetchFullLimitPoolFallsBackAfterIncompleteProvider(t *testing.T) {
	tradeDate := time.Now().In(marketLocation()).Format("2006-01-02")
	partial := dataLimitPoolForTest("partial", tradeDate)
	partial.Total = 2
	first := &fullLimitPoolTestProvider{name: "partial", snapshot: partial}
	fallback := &fullLimitPoolTestProvider{
		name: "complete", snapshot: dataLimitPoolForTest("complete", tradeDate),
	}
	svc := newLimitPoolFallbackService(first, fallback)

	got, err := svc.FetchFullLimitPool(context.Background(), "up", tradeDate)
	if err != nil {
		t.Fatalf("FetchFullLimitPool should fall back after an incomplete pool: %v", err)
	}
	if got == nil || got.Source != "complete" {
		t.Fatalf("expected complete fallback snapshot, got %+v", got)
	}
	if first.calls != 1 || fallback.calls != 1 {
		t.Fatalf("provider calls partial=%d complete=%d, want 1/1", first.calls, fallback.calls)
	}
}
