package stage

import (
	"context"
	"testing"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type riskTradingCreatorFake struct { calls int; err error }
func (fake *riskTradingCreatorFake) CreateTradingFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error) {
	fake.calls++
	return "", "", fake.err
}

type riskOrderBookCreatorFake struct { calls int; err error }
func (fake *riskOrderBookCreatorFake) CreateOrderBookFactsSnapshot(context.Context, string, time.Time, string) (string, string, error) {
	fake.calls++
	return "", "", fake.err
}

type riskLimitPoolCreatorFake struct { calls int; err error }
func (fake *riskLimitPoolCreatorFake) CreateLimitPoolFactsSnapshot(context.Context, string, string, time.Time, string) (string, string, error) {
	fake.calls++
	return "", "", fake.err
}

type riskTradingReaderFake struct { calls int }
func (fake *riskTradingReaderFake) ReadTradingFactsSnapshot(context.Context, string, string, string) (application.TradingFactsSnapshot, error) {
	fake.calls++
	return application.TradingFactsSnapshot{}, nil
}

type riskOrderBookReaderFake struct { calls int }
func (fake *riskOrderBookReaderFake) ReadOrderBookFactsSnapshot(context.Context, string, string, string) (application.OrderBookFactsSnapshot, error) {
	fake.calls++
	return application.OrderBookFactsSnapshot{}, nil
}

type riskLimitPoolReaderFake struct { calls int }
func (fake *riskLimitPoolReaderFake) ReadLimitPoolFactsSnapshot(context.Context, string, string, string) (application.LimitPoolFactsSnapshot, error) {
	fake.calls++
	return application.LimitPoolFactsSnapshot{}, nil
}

type riskDecisionIDFake struct{}
func (riskDecisionIDFake) NewDecisionID(context.Context) (string, error) { return "risk-decision-missing-facts", nil }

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
	now := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	service, err := application.NewCreateRiskService(
		tradingReader, orderBookReader, limitPoolReader, riskDecisionIDFake{},
		result.NewMemoryRepository(), func() time.Time { return now },
	)
	if err != nil { t.Fatalf("NewCreateRiskService() error = %v", err) }
	adapter, err := NewRiskAdapter(tradingCreator, orderBookCreator, limitPoolCreator, service)
	if err != nil { t.Fatalf("NewRiskAdapter() error = %v", err) }

	output, quality, err := adapter.Execute(context.Background(), RiskRequest{
		Symbol: "600519.SH", TradeDate: "2026-11-25", SystemAsOf: now,
	})
	if err != nil { t.Fatalf("Execute() error = %v", err) }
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
