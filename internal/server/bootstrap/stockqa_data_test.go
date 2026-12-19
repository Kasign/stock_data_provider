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
