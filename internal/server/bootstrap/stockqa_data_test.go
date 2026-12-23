package bootstrap

import (
	"context"
	"testing"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

type stockQADailyBarsReaderStub struct{}

func (stockQADailyBarsReaderStub) GetDailyBarsV2(context.Context, marketdataapp.DailyBarsQuery) (marketdataapp.DailyBarsV2Snapshot, error) {
	return marketdataapp.DailyBarsV2Snapshot{}, nil
}

type stockQAQuoteReaderStub struct{}

func (stockQAQuoteReaderStub) GetQuote(context.Context, string) (marketdataapp.QuoteSnapshot, error) {
	return marketdataapp.QuoteSnapshot{}, nil
}

func TestNewStockQAQuoteApplicationUsesDataReader(t *testing.T) {
	application, err := newStockQAQuoteApplication(stockQAQuoteReaderStub{})
	if err != nil {
		t.Fatalf("newStockQAQuoteApplication() error = %v", err)
	}
	if application == nil {
		t.Fatal("StockQA Quote application is nil")
	}
}

func TestNewStockQAQuoteApplicationRejectsMissingReader(t *testing.T) {
	if _, err := newStockQAQuoteApplication(nil); err == nil {
		t.Fatal("nil Data Quote reader unexpectedly accepted")
	}
}

func TestNewStockQADailyBarsApplicationUsesServerDataConfiguration(t *testing.T) {
	application, err := newStockQADailyBarsApplication(stockQADailyBarsReaderStub{}, marketdataapp.AdjustmentBackward)
	if err != nil {
		t.Fatalf("newStockQADailyBarsApplication() error = %v", err)
	}
	if application == nil {
		t.Fatal("StockQA daily-bars application is nil")
	}
}

func TestNewStockQADailyBarsApplicationRejectsMissingDataReader(t *testing.T) {
	if _, err := newStockQADailyBarsApplication(nil, marketdataapp.AdjustmentForward); err == nil {
		t.Fatal("nil Data reader unexpectedly accepted")
	}
}
