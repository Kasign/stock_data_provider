package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

const tushareVersion = "tushare-pro-daily-v2-adjustment-factor"

// Tushare 通过 HTTP JSON 接口读取 A 股日 K。需要用户自己的 Token，默认关闭。
// daily 接口返回原始 OHLC；前/后复权通过 adj_factor 明确换算，因子不完整时拒绝结果。
type Tushare struct {
	client                   HTTPDoer
	endpoint                 string
	token                    string
	rateMu                   sync.Mutex
	lastCall                 time.Time
	stockBasicFallbacks      []StockBasicProvider
	tradingCalendarFallbacks []TradingCalendarProvider
	riskWarningFallbacks     []HistoricalRiskWarningProvider
	securityNameFallbacks    []HistoricalSecurityNameProvider
	suspensionFallbacks      []HistoricalSuspensionProvider
}

// SetStockBasicFallbackProviders 按 Data 的 Provider 优先级注入上市日期后备来源。
// 必须在 Provider 开始接收请求前调用；仅用于 Tushare stock_basic 无法提供上市日期时。
func (p *Tushare) SetStockBasicFallbackProviders(providers []StockBasicProvider) {
	if p == nil {
		return
	}
	p.stockBasicFallbacks = append([]StockBasicProvider(nil), providers...)
}

// SetTradingCalendarFallbackProviders 注入独立交易日历来源，必须在 Provider 接收请求前调用。
func (p *Tushare) SetTradingCalendarFallbackProviders(providers []TradingCalendarProvider) {
	if p == nil {
		return
	}
	p.tradingCalendarFallbacks = append([]TradingCalendarProvider(nil), providers...)
}

// SetHistoricalRiskWarningFallbackProviders 注入独立的历史风险警示证据来源。
func (p *Tushare) SetHistoricalRiskWarningFallbackProviders(providers []HistoricalRiskWarningProvider) {
	if p == nil {
		return
	}
	p.riskWarningFallbacks = append([]HistoricalRiskWarningProvider(nil), providers...)
}

// SetHistoricalSecurityNameFallbackProviders 注入按优先级排列的历史日期名称快照来源。
func (p *Tushare) SetHistoricalSecurityNameFallbackProviders(providers []HistoricalSecurityNameProvider) {
	if p == nil {
		return
	}
	p.securityNameFallbacks = append([]HistoricalSecurityNameProvider(nil), providers...)
}

// SetHistoricalSuspensionFallbackProviders 注入按 Provider 优先级排列的历史停牌事实来源。
func (p *Tushare) SetHistoricalSuspensionFallbackProviders(providers []HistoricalSuspensionProvider) {
	if p == nil {
		return
	}
	p.suspensionFallbacks = append([]HistoricalSuspensionProvider(nil), providers...)
}

// HTTPDoer 是 Provider 调用外部 HTTP 服务所需的最小接口。
//
// Root Server 可注入 Platform BoundDoer，使 Tushare 请求固定绑定目标 Host/Port、
// DNS/IP 校验、重定向策略和响应体上限；独立兼容部署继续使用标准 http.Client。
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

func NewTushareConfigured(timeout time.Duration, endpoint, token string) *Tushare {
	return NewTushareConfiguredWithHTTPDoer(timeout, endpoint, token, nil)
}

// NewTushareConfiguredWithHTTPDoer 创建 Tushare Provider。
// doer 非 nil 时由调用方负责其超时、目标策略和生命周期；Provider 不关闭共享执行器。
func NewTushareConfiguredWithHTTPDoer(timeout time.Duration, endpoint, token string, doer HTTPDoer) *Tushare {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = "https://api.tushare.pro"
	}
	if doer == nil {
		doer = &http.Client{Timeout: timeout}
	}
	return &Tushare{client: doer, endpoint: strings.TrimSpace(endpoint), token: strings.TrimSpace(token)}
}

func (p *Tushare) Name() string { return "tushare" }

func (p *Tushare) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("Tushare HTTP client is not configured")
	}
	if p.token == "" {
		return nil, errors.New("Tushare token is not configured")
	}
	symbol, err := tushareExchangeCode(rawSymbol)
	if err != nil {
		return nil, err
	}
	// daily 是普通 A 股日线接口；ETF、指数与其他证券类型必须走各自的接口，不能误标为股票 K 线。
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Tushare daily endpoint only supports common A-share equities, got %q", rawSymbol)
	}
	switch adjustment {
	case model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward:
	default:
		return nil, fmt.Errorf("Tushare daily endpoint does not support adjustment basis %q", adjustment)
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return nil, fmt.Errorf("invalid Tushare start date %q", startDate)
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return nil, fmt.Errorf("invalid Tushare end date %q", endDate)
	}
	if start.After(end) {
		return nil, errors.New("Tushare start date must not be after end date")
	}
	// 统一使用解析后的标准日期比较，避免接受首尾空白后又用原始字符串误判未来日期。
	startDate = start.Format("2006-01-02")
	endDate = end.Format("2006-01-02")
	loc := providerMarketLocation()
	if endDate > providerNowUTC().In(loc).Format("2006-01-02") {
		return nil, errors.New("Tushare end date must not be after today in Asia/Shanghai")
	}
	if limit <= 0 {
		limit = 120
	}
	if limit > 2000 {
		return nil, errors.New("Tushare daily-bar limit must not exceed 2000")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.waitForRateLimit(ctx); err != nil {
		return nil, err
	}

	payload := map[string]any{
		"api_name": "daily",
		"token":    p.token,
		"params":   map[string]string{"ts_code": symbol, "start_date": start.Format("20060102"), "end_date": end.Format("20060102")},
		"fields":   "ts_code,trade_date,open,high,low,close,pct_chg,vol,amount",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Tushare daily request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create Tushare daily request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MarketDataService/1.0")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Tushare daily request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Tushare HTTP status %d", resp.StatusCode)
	}
	raw, err := readBoundedBody(resp.Body, maxProviderPayloadBytes)
	if err != nil {
		return nil, fmt.Errorf("read Tushare daily response: %w", err)
	}
	var envelope struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			Fields []string            `json:"fields"`
			Items  [][]json.RawMessage `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decode Tushare daily response: %w", err)
	}
	if envelope.Code == nil {
		return nil, errors.New("Tushare response is missing code")
	}
	if *envelope.Code != 0 {
		msg := strings.TrimSpace(envelope.Msg)
		if msg == "" {
			msg = "unspecified provider error"
		}
		return nil, fmt.Errorf("Tushare provider error code=%d: %s", *envelope.Code, msg)
	}
	if envelope.Data == nil {
		return nil, errors.New("Tushare response is missing data")
	}
	indices := make(map[string]int, len(envelope.Data.Fields))
	for i, field := range envelope.Data.Fields {
		field = strings.TrimSpace(field)
		if field == "" {
			return nil, errors.New("Tushare daily response contains an empty field name")
		}
		if _, duplicate := indices[field]; duplicate {
			return nil, fmt.Errorf("Tushare daily response contains duplicate field %q", field)
		}
		indices[field] = i
	}
	for _, required := range []string{"ts_code", "trade_date", "open", "high", "low", "close", "vol"} {
		if _, ok := indices[required]; !ok {
			return nil, fmt.Errorf("Tushare daily response is missing field %q", required)
		}
	}
	if len(envelope.Data.Items) == 0 {
		return nil, errors.New("Tushare returned no daily K-line rows")
	}

	get := func(row []json.RawMessage, field string, rowIndex int) (json.RawMessage, error) {
		index, ok := indices[field]
		if !ok {
			return nil, nil
		}
		if index >= len(row) {
			addProviderParseIssue(ctx, rowIndex, field, field, "missing_column_value", "provider row contains this field", "missing", "", "Tushare row is missing a value for a declared field")
			return nil, fmt.Errorf("Tushare row %d is missing value for field %q", rowIndex, field)
		}
		return row[index], nil
	}
	fetchedAt := providerNowUTC()
	out := make([]model.DailyBar, 0, len(envelope.Data.Items))
	seenDates := make(map[string]struct{}, len(envelope.Data.Items))
	for rowIndex, row := range envelope.Data.Items {
		codeRaw, err := get(row, "ts_code", rowIndex)
		if err != nil {
			return nil, err
		}
		code, err := tushareString(codeRaw)
		if err != nil || strings.ToUpper(strings.TrimSpace(code)) != symbol {
			addProviderParseIssue(ctx, rowIndex, "symbol", "ts_code", "symbol_mismatch", symbol, providerJSONValueType(codeRaw), providerJSONPreview(codeRaw), "Tushare row security code is invalid or differs from the requested symbol")
			return nil, fmt.Errorf("Tushare row %d symbol mismatch: requested %s, returned %q", rowIndex, symbol, code)
		}
		dateRaw, err := get(row, "trade_date", rowIndex)
		if err != nil {
			return nil, err
		}
		dateText, err := tushareString(dateRaw)
		if err != nil {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "invalid_date", "YYYYMMDD or YYYY-MM-DD", providerJSONValueType(dateRaw), providerJSONPreview(dateRaw), "Tushare row trade date cannot be decoded")
			return nil, fmt.Errorf("Tushare row %d has an invalid trade date", rowIndex)
		}
		tradeDate, err := time.Parse("20060102", dateText)
		if err != nil {
			tradeDate, err = time.Parse("2006-01-02", dateText)
		}
		if err != nil {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "invalid_date", "YYYYMMDD or YYYY-MM-DD", "string", dateText, "Tushare row trade date has an unsupported format")
			return nil, fmt.Errorf("Tushare row %d has invalid trade date %q", rowIndex, dateText)
		}
		isoDate := tradeDate.Format("2006-01-02")
		if isoDate < start.Format("2006-01-02") || isoDate > end.Format("2006-01-02") {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "date_out_of_requested_range",
				start.Format("2006-01-02")+".."+end.Format("2006-01-02"), "string", isoDate,
				"Tushare daily trade date is outside the requested range")
			return nil, fmt.Errorf("Tushare row %d date %s is outside requested range", rowIndex, isoDate)
		}
		if _, duplicate := seenDates[isoDate]; duplicate {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "duplicate_trade_date",
				"one daily bar per trade date", "string", isoDate,
				"Tushare returned a duplicate daily trade date")
			return nil, fmt.Errorf("Tushare returned duplicate trade date %s", isoDate)
		}
		seenDates[isoDate] = struct{}{}

		readFloat := func(field string, positive bool) (float64, error) {
			rawValue, e := get(row, field, rowIndex)
			if e != nil {
				return 0, e
			}
			value, e := tushareRawFloat(rawValue)
			if e != nil || (positive && value <= 0) || (!positive && value < 0) {
				addProviderParseIssue(ctx, rowIndex, field, field, "invalid_number", "finite positive numeric value or finite non-negative numeric value", providerJSONValueType(rawValue), providerJSONPreview(rawValue), "Tushare daily numeric field is invalid")
				return 0, fmt.Errorf("invalid Tushare %s on %s", field, isoDate)
			}
			return value, nil
		}
		open, err := readFloat("open", true)
		if err != nil {
			return nil, err
		}
		high, err := readFloat("high", true)
		if err != nil {
			return nil, err
		}
		low, err := readFloat("low", true)
		if err != nil {
			return nil, err
		}
		closePrice, err := readFloat("close", true)
		if err != nil {
			return nil, err
		}
		if low > high || open < low || open > high || closePrice < low || closePrice > high {
			addProviderParseIssue(ctx, rowIndex, "ohlc", "open/high/low/close", "ohlc_invariant_violation", "low <= open/close <= high", "number", "", "Tushare daily OHLC values violate the price range")
			return nil, fmt.Errorf("Tushare OHLC invariant failed on %s", isoDate)
		}
		rawVolume, err := readFloat("vol", false)
		if err != nil {
			return nil, err
		}
		volume, err := normalize.HandsToShares(rawVolume)
		if err != nil {
			addProviderParseIssue(ctx, rowIndex, "volume", "vol", "normalization_error",
				"non-negative integer number of hands convertible to shares", "number",
				fmt.Sprintf("%g", rawVolume), "Tushare daily volume cannot be normalized from hands to shares")
			return nil, fmt.Errorf("normalize Tushare volume on %s: %w", isoDate, err)
		}

		var amount, rawAmount *float64
		amountUnit, rawAmountUnit, rawAmountField := "unknown", "", ""
		quality := model.QualityValid
		var reasons []string
		amountRaw, err := get(row, "amount", rowIndex)
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(amountRaw)) == 0 || bytes.Equal(bytes.TrimSpace(amountRaw), []byte("null")) || bytes.Equal(bytes.TrimSpace(amountRaw), []byte("\"\"")) {
			quality = model.QualityDegraded
			reasons = append(reasons, "amount_missing_from_provider", "amount_unit_unknown_because_amount_missing")
		} else {
			value, parseErr := tushareRawFloat(amountRaw)
			if parseErr != nil || value < 0 {
				addProviderParseIssue(ctx, rowIndex, "amount", "amount", "invalid_number", "finite non-negative numeric value or null", providerJSONValueType(amountRaw), providerJSONPreview(amountRaw), "Tushare daily amount is invalid")
				return nil, fmt.Errorf("invalid Tushare amount on %s", isoDate)
			}
			rawCopy := value
			rawAmount = &rawCopy
			rawAmountUnit, rawAmountField = "thousand_CNY", "amount"
			normalizedAmount := value * 1000 // Tushare daily.amount uses thousand CNY.
			if math.IsInf(normalizedAmount, 0) || math.IsNaN(normalizedAmount) {
				return nil, fmt.Errorf("Tushare amount overflow on %s", isoDate)
			}
			amount = &normalizedAmount
			amountUnit = "CNY"
		}
		rawVolumeCopy := rawVolume
		pctRaw, err := get(row, "pct_chg", rowIndex)
		if err != nil {
			return nil, err
		}
		var pct *float64
		pctBytes := bytes.TrimSpace(pctRaw)
		if len(pctBytes) == 0 || bytes.Equal(pctBytes, []byte("null")) || bytes.Equal(pctBytes, []byte("\"\"")) {
			quality = model.QualityDegraded
			reasons = append(reasons, "provider_change_percent_unavailable")
		} else {
			value, parseErr := tushareRawFloat(pctRaw)
			if parseErr == nil {
				pct = &value
			} else {
				addProviderParseIssue(ctx, rowIndex, "change_percent", "pct_chg", "invalid_number", "finite numeric value or null", providerJSONValueType(pctRaw), providerJSONPreview(pctRaw), "Tushare daily change percent is invalid")
				quality = model.QualityDegraded
				reasons = append(reasons, "provider_change_percent_unavailable")
			}
		}
		var exactValues *model.DailyBarExactValues
		if adjustment == model.AdjustmentNone {
			rawOpen, _ := get(row, "open", rowIndex)
			rawHigh, _ := get(row, "high", rowIndex)
			rawLow, _ := get(row, "low", rowIndex)
			rawClose, _ := get(row, "close", rowIndex)
			rawAmountValue, _ := get(row, "amount", rowIndex)
			exactValues = dailyBarExactValuesFromJSON(rawOpen, rawHigh, rawLow, rawClose, func() json.RawMessage { v, _ := get(row, "vol", rowIndex); return v }(), rawAmountValue, "thousand_CNY", amountUnit)
			if exactValues != nil {
				setDailyBarExactChangePercentFromJSON(exactValues, pctRaw, "pct_chg")
			}
			if exactValues != nil && exactValues.RawAmount != nil {
				amountCNY, scaleErr := canonicalDailyBarDecimal(*exactValues.RawAmount + "e3")
				if scaleErr != nil {
					return nil, fmt.Errorf("Tushare exact amount conversion on %s: %w", isoDate, scaleErr)
				}
				exactValues.AmountCNY = &amountCNY
				exactValues.AmountCNYEvidence = cloneDailyBarDecimalEvidence(exactValues.RawAmountEvidence)
				if exactValues.AmountCNYEvidence != nil {
					exactValues.AmountCNYEvidence.UnitConversionFactor = "1000"
				}
			}
		}
		out = append(out, model.DailyBar{
			Symbol: symbol, TradeDate: isoDate, Period: "1d",
			Open: open, High: high, Low: low, Close: closePrice,
			Volume: &volume, Amount: amount, ChangePercent: pct,
			AdjustmentBasis: model.AdjustmentNone, AdjustmentMethod: "tushare_daily_raw_ohlc_no_adjustment",
			Source: p.Name(), SourceVersion: tushareVersion, FetchedAt: fetchedAt, NormalizedAt: providerNowUTC(),
			// Tushare 文档说明日线在交易日 15:00–17:00 更新（https://tushare.pro/document/1?doc_id=108）。
			// 使用窗口上界 17:00 作为保守来源可用时间；只有采集时该上界已经过去，才允许进入历史 PIT。
			ProviderTime: tushareDailyAvailabilityUpperBound(isoDate, fetchedAt),
			RawVolume:    &rawVolumeCopy, RawVolumeUnit: "hands", RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: rawAmountField,
			VolumeUnit: "shares", AmountUnit: amountUnit, QualityStatus: quality, QualityReasons: reasons, NormalizationVer: normalize.Version,
			ExactValues: exactValues,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TradeDate < out[j].TradeDate })
	if adjustment != model.AdjustmentNone {
		factors, factorErr := p.fetchAdjustmentFactors(ctx, symbol, startDate, endDate)
		if factorErr != nil {
			return nil, factorErr
		}
		if _, factorErr = applyTushareAdjustment(out, factors, adjustment); factorErr != nil {
			return nil, factorErr
		}
	}
	return normalizeProviderDailyBarsWithReport(ctx, symbol, start.Format("2006-01-02"), end.Format("2006-01-02"), limit, out, 0)
}


// tushareDailyAvailabilityUpperBound 返回 Tushare 日线文档更新窗口的保守上界。
// trade_date 只是业务日期；只有来源文档规定的当日数据更新窗口已结束，才把它转换为 PIT 可用时间。
// fetchedAt 仅用于确认该上界已经过去，不会被写入 ProviderTime，也不会替代来源业务时间。
func tushareDailyAvailabilityUpperBound(tradeDate string, fetchedAt time.Time) *time.Time {
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(tradeDate), providerMarketLocation())
	if err != nil || fetchedAt.IsZero() {
		return nil
	}
	availableAt := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 17, 0, 0, 0, providerMarketLocation())
	if availableAt.After(fetchedAt.In(providerMarketLocation())) {
		return nil
	}
	availableAt = availableAt.UTC()
	return &availableAt
}

func (p *Tushare) fetchAdjustmentFactors(ctx context.Context, symbol, startDate, endDate string) (map[string]float64, error) {
	startCompact, err := tushareCompactDate(startDate)
	if err != nil {
		return nil, fmt.Errorf("Tushare adjustment-factor start date: %w", err)
	}
	endCompact, err := tushareCompactDate(endDate)
	if err != nil {
		return nil, fmt.Errorf("Tushare adjustment-factor end date: %w", err)
	}
	table, err := p.fetchCapabilityTable(ctx, "adj_factor", map[string]string{
		"ts_code": symbol, "start_date": startCompact, "end_date": endCompact,
	}, "ts_code,trade_date,adj_factor")
	if err != nil {
		return nil, fmt.Errorf("fetch Tushare adjustment factors: %w", err)
	}
	if len(table.rows) == 0 {
		return nil, errors.New("Tushare returned no adjustment-factor rows")
	}
	factors := make(map[string]float64, len(table.rows))
	for rowIndex, row := range table.rows {
		code, rowErr := table.stringValue(row, "ts_code")
		if rowErr != nil || strings.ToUpper(strings.TrimSpace(code)) != symbol {
			addProviderParseIssue(ctx, rowIndex, "symbol", "ts_code", "symbol_mismatch", symbol, "string", code, "Tushare adjustment-factor security code is invalid or mismatched")
			return nil, fmt.Errorf("Tushare adjustment-factor row %d symbol mismatch: requested %s, returned %q", rowIndex, symbol, code)
		}
		dateText, rowErr := table.stringValue(row, "trade_date")
		if rowErr != nil {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "invalid_date", "YYYYMMDD", "invalid", "", "Tushare adjustment-factor date cannot be decoded")
			return nil, fmt.Errorf("Tushare adjustment-factor row %d has an invalid trade date: %w", rowIndex, rowErr)
		}
		isoDate, rowErr := tushareISODate(dateText)
		if rowErr != nil {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "invalid_date", "YYYYMMDD", "string", dateText, "Tushare adjustment-factor date is invalid")
			return nil, fmt.Errorf("Tushare adjustment-factor row %d date: %w", rowIndex, rowErr)
		}
		if isoDate < startDate || isoDate > endDate {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "date_out_of_range", startDate+".."+endDate, "string", dateText, "Tushare adjustment-factor date is outside requested range")
			return nil, fmt.Errorf("Tushare adjustment-factor row %d date %s is outside requested range", rowIndex, isoDate)
		}
		if _, duplicate := factors[isoDate]; duplicate {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "trade_date", "duplicate_trade_date", "unique trade date", "string", dateText, "Tushare returned a duplicate adjustment-factor date")
			return nil, fmt.Errorf("Tushare returned duplicate adjustment factor for %s", isoDate)
		}
		factor, rowErr := table.optionalFloat(row, "adj_factor")
		if rowErr != nil || factor == nil || *factor <= 0 || math.IsNaN(*factor) || math.IsInf(*factor, 0) {
			code, preview := "invalid_factor", ""
			if rowErr == nil && factor == nil {
				code = "missing_factor"
			} else if factor != nil {
				preview = fmt.Sprint(*factor)
			}
			addProviderParseIssue(ctx, rowIndex, "adjustment_factor", "adj_factor", code, "finite positive number", "number_or_missing", preview, "Tushare adjustment factor is missing or invalid")
			return nil, fmt.Errorf("Tushare adjustment factor on %s must be a finite positive number", isoDate)
		}
		factors[isoDate] = *factor
	}
	return factors, nil
}

// applyTushareAdjustment 使用 Tushare 累计复权因子换算 OHLC；成交量与成交额保持原始日行情口径。
func applyTushareAdjustment(bars []model.DailyBar, factors map[string]float64, adjustment model.AdjustmentBasis) (string, error) {
	if adjustment != model.AdjustmentForward && adjustment != model.AdjustmentBackward {
		return "", fmt.Errorf("Tushare adjustment-factor conversion does not support basis %q", adjustment)
	}
	if len(bars) == 0 || len(factors) == 0 {
		return "", errors.New("Tushare adjustment requires daily bars and adjustment factors")
	}
	referenceDate := ""
	referenceFactor := 0.0
	for date, factor := range factors {
		if date > referenceDate {
			referenceDate = date
			referenceFactor = factor
		}
	}
	if adjustment == model.AdjustmentForward && referenceFactor <= 0 {
		return "", errors.New("Tushare forward adjustment has no valid reference factor")
	}
	method := "tushare_adj_factor_qfq_v1"
	if adjustment == model.AdjustmentBackward {
		method = "tushare_adj_factor_hfq_v1"
	}
	for i := range bars {
		factor, ok := factors[bars[i].TradeDate]
		if !ok {
			return "", fmt.Errorf("Tushare adjustment factor is missing for daily bar date %s", bars[i].TradeDate)
		}
		multiplier := factor
		if adjustment == model.AdjustmentForward {
			multiplier = factor / referenceFactor
		}
		if multiplier <= 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
			return "", fmt.Errorf("Tushare adjustment multiplier is invalid on %s", bars[i].TradeDate)
		}
		for _, price := range []*float64{&bars[i].Open, &bars[i].High, &bars[i].Low, &bars[i].Close} {
			*price *= multiplier
			if *price <= 0 || math.IsNaN(*price) || math.IsInf(*price, 0) {
				return "", fmt.Errorf("Tushare adjusted OHLC is invalid on %s", bars[i].TradeDate)
			}
		}
		bars[i].AdjustmentBasis = adjustment
		bars[i].AdjustmentMethod = method
		if adjustment == model.AdjustmentForward {
			bars[i].AdjustmentRefDate = referenceDate
		}
	}
	if adjustment == model.AdjustmentForward {
		return referenceDate, nil
	}
	return "", nil
}

func (p *Tushare) waitForRateLimit(ctx context.Context) error {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	if !p.lastCall.IsZero() {
		delay := time.Until(p.lastCall.Add(700 * time.Millisecond))
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	p.lastCall = time.Now()
	return nil
}

func tushareString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", errors.New("empty Tushare string")
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), nil
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err != nil {
		return "", err
	}
	return number.String(), nil
}

func tushareRawFloat(raw json.RawMessage) (float64, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, errors.New("empty Tushare number")
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, errors.New("non-finite Tushare number")
		}
		return number, nil
	}
	text, err := tushareString(raw)
	if err != nil || text == "" {
		return 0, errors.New("invalid Tushare number")
	}
	number, err = strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, errors.New("invalid Tushare number")
	}
	return number, nil
}
