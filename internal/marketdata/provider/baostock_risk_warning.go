package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

func (p *Baostock) HistoricalRiskWarningSourceVersion() string { return "baostock-daily-isST-v1" }

// FetchHistoricalRiskWarningStatus 使用 BaoStock 日线 isST 字段获取指定日期的风险警示标记。
// 该字段仅证明该交易日的 ST 指示，不推导退市状态或盘中停牌状态。
func (p *Baostock) FetchHistoricalRiskWarningStatus(ctx context.Context, rawSymbol, tradeDate string) (model.RiskWarningStatus, error) {
	if p == nil || p.client == nil {
		return model.RiskWarningUnknown, errors.New("BaoStock client is not configured")
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	code, err := baostockSecurityCode(symbol)
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	if _, err := time.Parse("2006-01-02", tradeDate); err != nil {
		return model.RiskWarningUnknown, fmt.Errorf("invalid BaoStock risk-warning trade date %q", tradeDate)
	}
	rows, err := p.client.QueryDailyKLines(ctx, code, tradeDate, tradeDate, "3")
	if err != nil {
		return model.RiskWarningUnknown, fmt.Errorf("BaoStock daily isST query: %w", err)
	}
	if len(rows) != 1 {
		return model.RiskWarningUnknown, fmt.Errorf("BaoStock isST query returned %d rows for %s/%s", len(rows), symbol, tradeDate)
	}
	row := rows[0]
	returnedSymbol, err := baostockReturnedSymbol(row.Code)
	if err != nil || returnedSymbol != symbol || row.Date != tradeDate {
		return model.RiskWarningUnknown, fmt.Errorf("BaoStock isST identity mismatch: requested %s/%s, got %q/%s", symbol, tradeDate, row.Code, row.Date)
	}
	if len(row.FieldIssues) != 0 {
		return model.RiskWarningUnknown, fmt.Errorf("BaoStock isST field has %d parse issue(s)", len(row.FieldIssues))
	}
	value := strings.TrimSpace(row.IsST)
	flag, err := strconv.Atoi(value)
	if err != nil || (flag != 0 && flag != 1) {
		return model.RiskWarningUnknown, fmt.Errorf("BaoStock isST has invalid value %q", row.IsST)
	}
	if flag == 1 {
		return model.RiskWarningApplied, nil
	}
	return model.RiskWarningNormal, nil
}
