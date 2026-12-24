package stage

import (
	"context"
	"errors"
	"testing"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type riskTradingCreatorFake struct {
	calls int
	err   error
	fn    func(context.Context) (string, string, error)
}

func (fake *riskTradingCreatorFake) CreateTradingFactsSnapshot(ctx context.Context, _ string, _ string, _ time.Time, _ string) (string, string, error) {
	fake.calls++
	if fake.fn != nil {
		return fake.fn(ctx)
	}
	return "", "", fake.err
}

type riskOrderBookCreatorFake struct {
	calls int
	err   error
	fn    func(context.Context) (string, string, error)
}

func (fake *riskOrderBookCreatorFake) CreateOrderBookFactsSnapshot(ctx context.Context, _ string, _ time.Time, _ string) (string, string, error) {
	fake.calls++
	if fake.fn != nil {
		return fake.fn(ctx)
	}
	return "", "", fake.err
}

type riskLimitPoolCreatorFake struct {
	calls int
	err   error
	fn    func(context.Context) (string, string, error)
}

func (fake *riskLimitPoolCreatorFake) CreateLimitPoolFactsSnapshot(ctx context.Context, _ string, _ string, _ time.Time, _ string) (string, string, error) {
	fake.calls++
	if fake.fn != nil {
		return fake.fn(ctx)
	}
	return "", "", fake.err
}

type riskTradingReaderFake struct{ calls int }

func (fake *riskTradingReaderFake) ReadTradingFactsSnapshot(context.Context, string, string, string) (application.TradingFactsSnapshot, error) {
	fake.calls++
	return application.TradingFactsSnapshot{}, nil
}

type riskOrderBookReaderFake struct{ calls int }

func (fake *riskOrderBookReaderFake) ReadOrderBookFactsSnapshot(context.Context, string, string, string) (application.OrderBookFactsSnapshot, error) {
	fake.calls++
	return application.OrderBookFactsSnapshot{}, nil
}

type riskLimitPoolReaderFake struct{ calls int }

func (fake *riskLimitPoolReaderFake) ReadLimitPoolFactsSnapshot(context.Context, string, string, string) (application.LimitPoolFactsSnapshot, error) {
	fake.calls++
	return application.LimitPoolFactsSnapshot{}, nil
}

type riskDecisionIDFake struct{}

func (riskDecisionIDFake) NewDecisionID(context.Context) (string, error) {
	return "risk-decision-missing-facts", nil
}

func TestRiskAdapterAttemptsAllCreatorsAndAssessesExplicitMissingFacts(t *testing.T) {
	tradingCreator := &riskTradingCreatorFake{
		err: &marketdatacontract.TradingFactsInputError{Reason: marketdatacontract.TradingFactsInputPITUnavailable},
	}
	orderBookCreator := &riskOrderBookCreatorFake{
		err: &marketdatacontract.OrderBookFactsInputError{Reason: marketdatacontract.OrderBookFactsInputSourceUnavailable},
	}
	limitPoolCreator := &riskLimitPoolCreatorFake{
		err: &marketdatacontract.LimitPoolFactsInputError{Reason: marketdatacontract.LimitPoolFactsInputSourceIncomplete},
	}
	tradingReader := &riskTradingReaderFake{}
	orderBookReader := &riskOrderBookReaderFake{}
	limitPoolReader := &riskLimitPoolReaderFake{}
	now := time.Date(2026, 11, 24, 23, 30, 0, 0, time.UTC) // UTC 仍是前一天，但上海已进入 11 月 25 日
	service, err := application.NewCreateRiskService(
		tradingReader, orderBookReader, limitPoolReader, riskDecisionIDFake{},
		result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil {
		t.Fatalf("NewCreateRiskService() error = %v", err)
	}
	adapter, err := NewRiskAdapter(tradingCreator, orderBookCreator, limitPoolCreator, service)
	if err != nil {
		t.Fatalf("NewRiskAdapter() error = %v", err)
	}

	output, quality, err := adapter.Execute(context.Background(), RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now.In(time.FixedZone("UTC+0", 0)),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if tradingCreator.calls != 1 || orderBookCreator.calls != 1 || limitPoolCreator.calls != 1 {
		t.Fatalf("creator calls = %d/%d/%d, want 1/1/1", tradingCreator.calls, orderBookCreator.calls, limitPoolCreator.calls)
	}
	if tradingReader.calls != 0 || orderBookReader.calls != 0 || limitPoolReader.calls != 0 {
		t.Fatalf("missing snapshots were read: %d/%d/%d", tradingReader.calls, orderBookReader.calls, limitPoolReader.calls)
	}
	if output.Status != "reject" || output.ResultStatus != "rejected" {
		t.Fatalf("Risk decision = %q/%q, want reject/rejected", output.Status, output.ResultStatus)
	}
	if len(output.MissingFacts) != 4 {
		t.Fatalf("missing facts = %v, want all four gate facts", output.MissingFacts)
	}
	if len(output.InputRefs) != 0 || len(output.Reasons) != 1 || len(output.Reasons[0].EvidenceRefs) != 0 {
		t.Fatalf("fabricated evidence references: input=%v evidence=%v", output.InputRefs, output.Reasons[0].EvidenceRefs)
	}
	if quality.QualityStatus != "degraded" || len(quality.MissingFactReasons) != 3 {
		t.Fatalf("quality summary = %+v, want degraded with three stable input reasons", quality)
	}
	wantReasons := []string{
		application.ReasonInputTradingFactsUnavailable,
		application.ReasonInputOrderBookUnavailable,
		application.ReasonInputLimitPoolIncomplete,
	}
	for i, want := range wantReasons {
		if quality.MissingFactReasons[i] != want {
			t.Fatalf("missing_fact_reasons[%d] = %q, want %q", i, quality.MissingFactReasons[i], want)
		}
	}
}

// 非零 UTC 偏移不是规范的系统截止时间，必须在调用数据生产者前拒绝。
func TestRiskAdapterRejectsNonUTCOffsetBeforeCreatingFacts(t *testing.T) {
	now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	trading := &riskTradingCreatorFake{}
	orderBook := &riskOrderBookCreatorFake{}
	limitPool := &riskLimitPoolCreatorFake{}
	service, err := application.NewCreateRiskService(
		&riskTradingReaderFake{}, &riskOrderBookReaderFake{}, &riskLimitPoolReaderFake{},
		riskDecisionIDFake{}, result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewRiskAdapter(trading, orderBook, limitPool, service)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = adapter.Execute(context.Background(), RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25",
		SystemAsOf: now.In(time.FixedZone("UTC+8", 8*60*60)),
	})
	if !errors.Is(err, ErrInvalidRiskStageRequest) {
		t.Fatalf("Execute() error = %v, want ErrInvalidRiskStageRequest for non-zero UTC offset", err)
	}
	if trading.calls != 0 || orderBook.calls != 0 || limitPool.calls != 0 {
		t.Fatalf("creators called for non-UTC cutoff: %d/%d/%d", trading.calls, orderBook.calls, limitPool.calls)
	}
}

// A non-input error must not prevent attempts to collect the remaining fact classes.
func TestRiskAdapterAttemptsRemainingCreatorsAfterExecutionError(t *testing.T) {
	tradingErr := errors.New("trading snapshot storage failed")
	limitPoolErr := errors.New("limit-pool authorization storage failed")
	trading := &riskTradingCreatorFake{err: tradingErr}
	orderBook := &riskOrderBookCreatorFake{
		err: &marketdatacontract.OrderBookFactsInputError{Reason: marketdatacontract.OrderBookFactsInputSourceUnavailable},
	}
	limitPool := &riskLimitPoolCreatorFake{err: limitPoolErr}
	now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	service, err := application.NewCreateRiskService(
		&riskTradingReaderFake{}, &riskOrderBookReaderFake{}, &riskLimitPoolReaderFake{},
		riskDecisionIDFake{}, result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewRiskAdapter(trading, orderBook, limitPool, service)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = adapter.Execute(context.Background(), RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now,
	})
	if !errors.Is(err, tradingErr) || !errors.Is(err, limitPoolErr) {
		t.Fatalf("Execute() error = %v, want both execution errors", err)
	}
	if trading.calls != 1 || orderBook.calls != 1 || limitPool.calls != 1 {
		t.Fatalf("creator calls = %d/%d/%d, want 1/1/1", trading.calls, orderBook.calls, limitPool.calls)
	}
}

// Cancellation during one creator must stop the sequence before later creators run.
func TestRiskAdapterStopsImmediatelyWhenContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	trading := &riskTradingCreatorFake{fn: func(context.Context) (string, string, error) {
		cancel()
		return "", "", context.Canceled
	}}
	orderBook := &riskOrderBookCreatorFake{}
	limitPool := &riskLimitPoolCreatorFake{}
	now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	service, err := application.NewCreateRiskService(
		&riskTradingReaderFake{}, &riskOrderBookReaderFake{}, &riskLimitPoolReaderFake{},
		riskDecisionIDFake{}, result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewRiskAdapter(trading, orderBook, limitPool, service)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = adapter.Execute(ctx, RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if trading.calls != 1 || orderBook.calls != 0 || limitPool.calls != 0 {
		t.Fatalf("creator calls = %d/%d/%d, want 1/0/0", trading.calls, orderBook.calls, limitPool.calls)
	}
}

// An already-expired deadline must be observed before any provider work starts.
func TestRiskAdapterStopsBeforeCreatorsWhenDeadlineExpired(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	trading := &riskTradingCreatorFake{}
	orderBook := &riskOrderBookCreatorFake{}
	limitPool := &riskLimitPoolCreatorFake{}
	now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	service, err := application.NewCreateRiskService(
		&riskTradingReaderFake{}, &riskOrderBookReaderFake{}, &riskLimitPoolReaderFake{},
		riskDecisionIDFake{}, result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewRiskAdapter(trading, orderBook, limitPool, service)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = adapter.Execute(ctx, RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Execute() error = %v, want context.DeadlineExceeded", err)
	}
	if trading.calls != 0 || orderBook.calls != 0 || limitPool.calls != 0 {
		t.Fatalf("creator calls = %d/%d/%d, want 0/0/0", trading.calls, orderBook.calls, limitPool.calls)
	}
}

func TestRiskAdapterStopsWhenCreatorReturnsContextError(t *testing.T) {
	for _, creatorErr := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(creatorErr.Error(), func(t *testing.T) {
			trading := &riskTradingCreatorFake{
				fn: func(context.Context) (string, string, error) {
					return "", "", creatorErr
				},
			}
			orderBook := &riskOrderBookCreatorFake{}
			limitPool := &riskLimitPoolCreatorFake{}
			now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
			service, err := application.NewCreateRiskService(
				&riskTradingReaderFake{}, &riskOrderBookReaderFake{}, &riskLimitPoolReaderFake{},
				riskDecisionIDFake{}, result.NewMemoryRepository(), func() time.Time { return now },
			)
			if err != nil {
				t.Fatal(err)
			}
			adapter, err := NewRiskAdapter(trading, orderBook, limitPool, service)
			if err != nil {
				t.Fatal(err)
			}

			_, _, err = adapter.Execute(context.Background(), RiskRequest{
				Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now,
			})
			if !errors.Is(err, creatorErr) {
				t.Fatalf("Execute() error = %v, want %v", err, creatorErr)
			}
			if trading.calls != 1 || orderBook.calls != 0 || limitPool.calls != 0 {
				t.Fatalf("creator calls = %d/%d/%d, want 1/0/0", trading.calls, orderBook.calls, limitPool.calls)
			}
		})
	}
}
