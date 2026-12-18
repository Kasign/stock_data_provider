package provider

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

const baostockVersion = "baostock-public-tcp-v1"

// baostockProviderName 是证券目录等不经过接收者的构造路径共用的来源名。
const baostockProviderName = "baostock"

type baostockDailyClient interface {
	QueryDailyKLines(ctx context.Context, code, startDate, endDate, adjustFlag string) ([]baostock.DailyKLine, error)
}

type baostockHistoricalNameClient interface {
	QueryAllStocks(ctx context.Context, tradeDate string) ([]baostock.AllStockRecord, error)
}

// Baostock implements only historical daily bars; it is not a real-time quote source.
type Baostock struct {
	client baostockDailyClient

	// universeMu 保护证券目录缓存；目录请求是低频操作，网络查询在锁内完成以避免重复抓取。
	universeMu             sync.Mutex
	universe               *model.StockUniverseSnapshot
	universeFetchedAt      time.Time
	historicalNameMu       sync.Mutex
	historicalNames        map[string]map[string]string
	historicalNameDateFIFO []string
}

func NewBaostock(client baostockDailyClient) *Baostock {
	return &Baostock{client: client}
}

const baostockHistoricalSecurityNameVersion = "baostock-query-all-stock-name-v1"
const baostockHistoricalSuspensionVersion = "baostock-daily-tradestatus-v1"
const baostockHistoricalNameCacheDates = 5

func (p *Baostock) HistoricalSecurityNameSourceVersion() string {
	return baostockHistoricalSecurityNameVersion
}

// FetchHistoricalSecurityName 从 BaoStock 指定日期的全市场目录中读取证券名称。
// 该接口只证明 tradeDate 当日快照，不生成名称有效期区间。
func (p *Baostock) FetchHistoricalSecurityName(ctx context.Context, rawSymbol, tradeDate string) (string, error) {
	if p == nil || p.client == nil {
		return "", errors.New("BaoStock client is not configured")
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return "", err
	}
	date, err := time.Parse("2006-01-02", strings.TrimSpace(tradeDate))
	if err != nil || date.Format("2006-01-02") != strings.TrimSpace(tradeDate) {
		return "", fmt.Errorf("invalid BaoStock historical-name trade date %q", tradeDate)
	}
	tradeDate = date.Format("2006-01-02")
	client, ok := p.client.(baostockHistoricalNameClient)
	if !ok {
		return "", errors.New("BaoStock client does not implement historical security-directory queries")
	}
	p.historicalNameMu.Lock()
	defer p.historicalNameMu.Unlock()
	if p.historicalNames == nil {
		p.historicalNames = make(map[string]map[string]string)
	}
	names, ok := p.historicalNames[tradeDate]
	if !ok {
		records, queryErr := client.QueryAllStocks(ctx, tradeDate)
		if queryErr != nil {
			return "", fmt.Errorf("BaoStock historical security directory for %s: %w", tradeDate, queryErr)
		}
		names = make(map[string]string, len(records))
		for _, record := range records {
			canonical, _, _, isAShare := baostockAShareSymbol(record.Code)
			if !isAShare {
				continue
			}
			name := strings.TrimSpace(record.Name)
			if name == "" {
				continue
			}
			if _, duplicate := names[canonical]; duplicate {
				return "", fmt.Errorf("BaoStock historical security directory has duplicate symbol %s", canonical)
			}
			names[canonical] = name
		}
		if len(names) == 0 {
			return "", errors.New("BaoStock historical security directory contains no named A-share securities")
		}
		p.historicalNames[tradeDate] = names
		p.historicalNameDateFIFO = append(p.historicalNameDateFIFO, tradeDate)
		if len(p.historicalNameDateFIFO) > baostockHistoricalNameCacheDates {
			oldest := p.historicalNameDateFIFO[0]
			p.historicalNameDateFIFO = p.historicalNameDateFIFO[1:]
			delete(p.historicalNames, oldest)
		}
	}
	name := strings.TrimSpace(names[symbol])
	if name == "" {
		return "", fmt.Errorf("BaoStock historical security directory has no name for %s/%s", symbol, tradeDate)
	}
	return name, nil
}

func baoStockDailyBarStandardField(providerField string) string {
	switch providerField {
	case "date":
		return "trade_date"
	case "code":
		return "symbol"
	case "open", "high", "low", "close", "volume", "amount":
		return providerField
	case "preclose":
		return "prev_close"
	case "adjustflag":
		return "adjustment_basis"
	case "turn":
		return "turnover_rate"
	case "tradestatus":
		return "trade_status"
	case "pctChg":
		return "change_percent"
	case "isST":
		return "is_st"
	default:
		return "provider." + providerField
	}
}

func (p *Baostock) Name() string { return baostockProviderName }

func (p *Baostock) HistoricalSuspensionSourceVersion() string {
	return baostockHistoricalSuspensionVersion
}

// FetchHistoricalSuspension 仅将 BaoStock tradestatus=0 识别为全天停牌。
// tradestatus=1 只证明当天发生过交易，无法排除盘中临停，因此必须保持 unknown。
func (p *Baostock) FetchHistoricalSuspension(ctx context.Context, rawSymbol, rawTradeDate string) (model.SuspensionStatus, error) {
	if p == nil || p.client == nil {
		return model.SuspensionStatusUnknown, errors.New("BaoStock client is not configured")
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return model.SuspensionStatusUnknown, err
	}
	code, err := baostockSecurityCode(symbol)
	if err != nil {
		return model.SuspensionStatusUnknown, err
	}
	tradeDate := strings.TrimSpace(rawTradeDate)
	parsedDate, err := time.Parse("2006-01-02", tradeDate)
	if err != nil || parsedDate.Format("2006-01-02") != tradeDate {
		return model.SuspensionStatusUnknown, fmt.Errorf("invalid BaoStock suspension trade date %q", rawTradeDate)
	}
	rows, err := p.client.QueryDailyKLines(ctx, code, tradeDate, tradeDate, "3")
	if err != nil {
		return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock daily tradestatus query: %w", err)
	}
	if len(rows) != 1 {
		return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock returned %d daily rows for %s/%s; suspension status is unproven", len(rows), symbol, tradeDate)
	}
	row := rows[0]
	returnedSymbol, err := baostockReturnedSymbol(row.Code)
	if err != nil || returnedSymbol != symbol {
		return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock suspension row has mismatched symbol %q", row.Code)
	}
	if row.Date != tradeDate {
		return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock suspension row date mismatch: requested=%s returned=%q", tradeDate, row.Date)
	}
	for _, issue := range row.FieldIssues {
		if issue.SourceField == "tradestatus" {
			return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock tradestatus field is invalid: %s", issue.Code)
		}
	}
	switch strings.TrimSpace(row.TradeStatus) {
	case "0":
		return model.SuspensionStatusSuspended, nil
	case "1":
		return model.SuspensionStatusUnknown, errors.New("BaoStock tradestatus=1 proves trading occurred but cannot exclude an intraday suspension")
	default:
		return model.SuspensionStatusUnknown, fmt.Errorf("BaoStock returned missing or unsupported tradestatus %q", row.TradeStatus)
	}
}

func (p *Baostock) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("BaoStock client is not configured")
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	code, err := baostockSecurityCode(symbol)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}
	start, end, err := baostockDateRange(startDate, endDate, limit, providerNowUTC())
	if err != nil {
		return nil, err
	}
	adjustFlag, adjustmentMethod, err := baostockAdjustFlag(adjustment)
	if err != nil {
		return nil, err
	}
	rows, err := p.client.QueryDailyKLines(ctx, code, start, end, adjustFlag)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("BaoStock returned no daily K-line rows")
	}

	fetchedAt := providerNowUTC()
	out := make([]model.DailyBar, 0, len(rows))
	seenDates := make(map[string]struct{}, len(rows))
	for index, row := range rows {
		if len(row.FieldIssues) > 0 {
			for _, issue := range row.FieldIssues {
				addProviderParseIssue(ctx, index, baoStockDailyBarStandardField(issue.SourceField), issue.SourceField,
					issue.Code, "supported scalar cell", issue.ActualType, issue.Preview,
					"BaoStock daily-bar field has an unsupported raw cell type")
			}
			return nil, fmt.Errorf("BaoStock row %d contains %d unsupported daily-bar field cell(s)", index, len(row.FieldIssues))
		}
		tradeDate := strings.TrimSpace(row.Date)
		if _, err := time.Parse("2006-01-02", tradeDate); err != nil {
			addProviderParseIssue(ctx, index, "trade_date", "date", "invalid_date", "YYYY-MM-DD", "string", tradeDate, "BaoStock daily-bar date is invalid")
			return nil, fmt.Errorf("BaoStock row %d has invalid trade date %q", index, tradeDate)
		}
		if tradeDate < start || tradeDate > end {
			addProviderParseIssue(ctx, index, "trade_date", "date", "date_out_of_requested_range",
				start+".."+end, "string", tradeDate, "BaoStock daily-bar date is outside the requested range")
			return nil, fmt.Errorf("BaoStock row %d date %s is outside requested range %s..%s", index, tradeDate, start, end)
		}
		// 同一交易日只允许一根日 K；重复记录通常意味着上游分页或协议数据异常。
		if _, exists := seenDates[tradeDate]; exists {
			addProviderParseIssue(ctx, index, "trade_date", "date", "duplicate_trade_date", "unique trade date", "string", tradeDate, "BaoStock returned a duplicate daily-bar date")
			return nil, fmt.Errorf("BaoStock returned duplicate trade date %s", tradeDate)
		}
		seenDates[tradeDate] = struct{}{}
		returnedSymbol, err := baostockReturnedSymbol(row.Code)
		if err != nil {
			addProviderParseIssue(ctx, index, "symbol", "code", "invalid_symbol", "sh.###### or sz.######", "string", row.Code, "BaoStock returned an invalid security code")
			return nil, fmt.Errorf("BaoStock row %d has invalid code %q: %w", index, row.Code, err)
		}
		if returnedSymbol != symbol {
			addProviderParseIssue(ctx, index, "symbol", "code", "symbol_mismatch", symbol, "string", row.Code, "BaoStock returned a different security code")
			return nil, fmt.Errorf("BaoStock row %d symbol mismatch: requested %s, got %s", index, symbol, returnedSymbol)
		}
		if strings.TrimSpace(row.AdjustFlag) != adjustFlag {
			addProviderParseIssue(ctx, index, "adjustment_basis", "adjustFlag", "adjustment_mismatch", adjustFlag, "string", row.AdjustFlag, "BaoStock returned a different adjustment flag")
			return nil, fmt.Errorf("BaoStock adjustment mismatch on %s: requested flag %s, got %q", tradeDate, adjustFlag, row.AdjustFlag)
		}

		open, err := parseBaoStockNumber(row.Open, "open", tradeDate, true)
		if err != nil {
			addProviderParseIssue(ctx, index, "open", "open", "invalid_number", "finite positive numeric value", "string", row.Open, "BaoStock open field is invalid")
			return nil, err
		}
		high, err := parseBaoStockNumber(row.High, "high", tradeDate, true)
		if err != nil {
			addProviderParseIssue(ctx, index, "high", "high", "invalid_number", "finite positive numeric value", "string", row.High, "BaoStock high field is invalid")
			return nil, err
		}
		low, err := parseBaoStockNumber(row.Low, "low", tradeDate, true)
		if err != nil {
			addProviderParseIssue(ctx, index, "low", "low", "invalid_number", "finite positive numeric value", "string", row.Low, "BaoStock low field is invalid")
			return nil, err
		}
		closePrice, err := parseBaoStockNumber(row.Close, "close", tradeDate, true)
		if err != nil {
			addProviderParseIssue(ctx, index, "close", "close", "invalid_number", "finite positive numeric value", "string", row.Close, "BaoStock close field is invalid")
			return nil, err
		}
		// OHLC 必须满足最低价不高于最高价，开盘价和收盘价都落在当日区间内。
		// 检查失败时整批拒绝，避免把异常报价标记为 valid 或混入其他来源的数据。
		if low > high || open < low || open > high || closePrice < low || closePrice > high {
			addProviderParseIssue(ctx, index, "ohlc", "open/high/low/close", "ohlc_invariant_violation", "low <= open/close <= high", "number", "", "BaoStock OHLC values violate the daily price range")
			return nil, fmt.Errorf("BaoStock OHLC invariant failed on %s: open=%g high=%g low=%g close=%g", tradeDate, open, high, low, closePrice)
		}
		rawVolumeValue, err := parseBaoStockNumber(row.Volume, "volume", tradeDate, false)
		if err != nil {
			addProviderParseIssue(ctx, index, "volume", "volume", "invalid_number", "finite non-negative numeric value", "string", row.Volume, "BaoStock volume field is invalid")
			return nil, err
		}
		if math.Abs(rawVolumeValue-math.Round(rawVolumeValue)) > 1e-6 {
			addProviderParseIssue(ctx, index, "volume", "volume", "non_integer_volume", "whole number of shares", "string", row.Volume, "BaoStock volume is not a whole number of shares")
			return nil, fmt.Errorf("BaoStock volume on %s is not a whole number of shares: %q", tradeDate, row.Volume)
		}
		volume, err := normalize.RawSharesToInt64(rawVolumeValue)
		if err != nil {
			addProviderParseIssue(ctx, index, "volume", "volume", "normalization_error",
				"int64 share count", "number", row.Volume, "BaoStock volume cannot be represented as normalized shares")
			return nil, fmt.Errorf("normalize BaoStock volume on %s: %w", tradeDate, err)
		}

		var amount *float64
		var rawAmount *float64
		rawAmountUnit := ""
		rawAmountField := ""
		quality := model.QualityValid
		var reasons []string
		if strings.TrimSpace(row.Amount) == "" {
			quality = model.QualityDegraded
			reasons = append(reasons, "amount_missing_from_provider", "amount_unit_unknown_because_amount_missing")
			addProviderFieldParseIssue(ctx, symbol, "amount", "amount", "missing_optional_value",
				"finite non-negative numeric value when exposed", "missing_or_empty", "", index)
		} else {
			value, amountErr := parseBaoStockNumber(row.Amount, "amount", tradeDate, false)
			if amountErr != nil {
				addProviderParseIssue(ctx, index, "amount", "amount", "invalid_number", "finite non-negative numeric value", "string", row.Amount, "BaoStock amount field is invalid")
				return nil, amountErr
			}
			amountCopy := value
			rawAmountCopy := value
			amount = &amountCopy
			rawAmount = &rawAmountCopy
			rawAmountUnit = "CNY"
			rawAmountField = "amount"
		}
		rawVolume := rawVolumeValue
		amountUnit := "CNY"
		if amount == nil {
			amountUnit = "unknown"
		}
		changePercent, err := parseBaoStockOptionalNumber(row.PctChg, "pctChg", tradeDate)
		if err != nil {
			addProviderParseIssue(ctx, index, "change_percent", "pctChg", "invalid_number", "finite numeric value or missing", "string", row.PctChg, "BaoStock percentage change field is invalid")
			return nil, err
		}
		exactValues := dailyBarExactValuesFromStrings(row.Open, row.High, row.Low, row.Close, row.Volume, row.Amount, rawAmountUnit, amountUnit)
		setDailyBarExactChangePercentFromString(exactValues, row.PctChg, "pctChg")
		out = append(out, model.DailyBar{
			Symbol: symbol, TradeDate: tradeDate, Period: "1d",
			Open: open, High: high, Low: low, Close: closePrice,
			Volume: &volume, Amount: amount, ChangePercent: changePercent,
			AdjustmentBasis: adjustment, AdjustmentMethod: adjustmentMethod,
			Source: p.Name(), SourceVersion: baostockVersion,
			FetchedAt: fetchedAt, NormalizedAt: providerNowUTC(),
			RawVolume: &rawVolume, RawVolumeUnit: "shares",
			RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: rawAmountField,
			VolumeUnit: "shares", AmountUnit: amountUnit,
			QualityStatus: quality, QualityReasons: reasons, NormalizationVer: normalize.Version,
			ExactValues: exactValues,
		})
	}
	// 所有 Provider 都遵守 limit 上限；显式日期区间不能绕过返回条数限制。
	return normalizeProviderDailyBarsWithReport(ctx, symbol, start, end, limit, out, 0)
}

func baostockSecurityCode(symbol string) (string, error) {
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 {
		return "", fmt.Errorf("BaoStock requires a canonical symbol with exchange suffix: %q", symbol)
	}
	if !isTushareAShareSymbol(symbol) {
		return "", fmt.Errorf("BaoStock daily K-lines only support common A-share equities, got %q", symbol)
	}
	switch parts[1] {
	case "SH":
		return "sh." + parts[0], nil
	case "SZ":
		return "sz." + parts[0], nil
	default:
		return "", fmt.Errorf("BaoStock daily K-lines currently support Shanghai/Shenzhen only, got %s", symbol)
	}
}

func baostockReturnedSymbol(raw string) (string, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(raw)), ".")
	if len(parts) != 2 || len(parts[1]) != 6 {
		return "", errors.New("expected sh.###### or sz.###### format")
	}
	switch parts[0] {
	case "sh":
		return normalize.NormalizeSymbol(parts[1] + ".SH")
	case "sz":
		return normalize.NormalizeSymbol(parts[1] + ".SZ")
	default:
		return "", fmt.Errorf("unsupported BaoStock exchange code %q", parts[0])
	}
}

func baostockAdjustFlag(adjustment model.AdjustmentBasis) (string, string, error) {
	switch adjustment {
	case model.AdjustmentForward:
		return "2", "baostock_pct_change", nil
	case model.AdjustmentBackward:
		return "1", "baostock_pct_change", nil
	case model.AdjustmentNone:
		return "3", "none", nil
	default:
		return "", "", fmt.Errorf("unsupported BaoStock adjustment basis %q", adjustment)
	}
}

// Explicit start/end dates are preserved. An implicit start uses a bounded
// lookback so an unbounded all-history scan does not flood the public endpoint.
func baostockDateRange(startDate, endDate string, limit int, now time.Time) (string, string, error) {
	loc := providerMarketLocation()
	var err error
	end := now.In(loc)
	if strings.TrimSpace(endDate) != "" {
		end, err = time.ParseInLocation("2006-01-02", strings.TrimSpace(endDate), loc)
		if err != nil {
			return "", "", fmt.Errorf("invalid BaoStock end date: %w", err)
		}
	}
	today := now.In(loc).Format("2006-01-02")
	endDateText := end.Format("2006-01-02")
	if endDateText > today {
		return "", "", errors.New("BaoStock end date must not be after today in Asia/Shanghai")
	}

	start := end.AddDate(0, 0, -(limit*4 + 30))
	if strings.TrimSpace(startDate) != "" {
		start, err = time.ParseInLocation("2006-01-02", strings.TrimSpace(startDate), loc)
		if err != nil {
			return "", "", fmt.Errorf("invalid BaoStock start date: %w", err)
		}
		if start.After(end) {
			return "", "", errors.New("BaoStock start date must not be after end date")
		}
	}
	return start.Format("2006-01-02"), endDateText, nil
}

func parseBaoStockNumber(raw, field, date string, positive bool) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || (positive && value <= 0) || (!positive && value < 0) {
		return 0, fmt.Errorf("invalid BaoStock %s on %s: %q", field, date, raw)
	}
	return value, nil
}

func parseBaoStockOptionalNumber(raw, field, date string) (*float64, error) {
	valueText := strings.TrimSpace(raw)
	if valueText == "" || strings.EqualFold(valueText, "null") {
		return nil, nil
	}
	value, err := strconv.ParseFloat(valueText, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("invalid BaoStock %s on %s: %q", field, date, raw)
	}
	return &value, nil
}
