package bootstrap

import (
	"errors"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	stockqaapp "example.com/stock-analysis-flow/internal/stockqa"
)

// newStockQAQuoteApplication 将 Data 的 Quote 只读 Port 交给 StockQA。
func newStockQAQuoteApplication(reader marketdataapp.QuoteReader) (*stockqaapp.QuoteApplication, error) {
	if reader == nil {
		return nil, errors.New("Server 未装配 Data Quote Reader")
	}
	return stockqaapp.NewQuoteApplication(reader)
}

// newStockQADailyBarsApplication 将 Server 已装配的 Data Module 交给 StockQA。
// 复权口径直接使用 Data 配置，避免问股侧另设默认值或绕过 Data Bootstrap。
func newStockQADailyBarsApplication(
	reader marketdataapp.DailyBarsV2Reader,
	adjustment marketdataapp.AdjustmentBasis,
) (*stockqaapp.DailyBarsApplication, error) {
	if reader == nil {
		return nil, errors.New("Server 未装配 Data DailyBarsV2 Reader")
	}
	return stockqaapp.NewDailyBarsApplication(reader, adjustment)
}
