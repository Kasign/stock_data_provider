package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

const (
	hithinkVersion        = "hithink-finance-rest-v1"
	hithinkMaxRowsPerCall = 20000
)

// Hithink 对接同花顺官方金融数据 REST API。接口需要 API Key，默认不开启。
// 认证只通过 X-api-key Header 发送，不将 Key 放入 URL、日志或错误文本。
type Hithink struct {
	client  HTTPDoer
	baseURL string
	apiKey  string

	rateMu   sync.Mutex
	lastCall time.Time
}

func NewHithinkConfigured(timeout time.Duration, baseURL, apiKey string) *Hithink {
	return NewHithinkConfiguredWithHTTPDoer(timeout, baseURL, apiKey, nil)
}

// NewHithinkConfiguredWithHTTPDoer 创建支持调用方注入受控 HTTP 执行器的同花顺 Provider。
// 注入执行器时，其超时、目的地址策略和生命周期由调用方负责。
func NewHithinkConfiguredWithHTTPDoer(timeout time.Duration, baseURL, apiKey string, doer HTTPDoer) *Hithink {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://fuyao.aicubes.cn"
	}
	if doer == nil {
		doer = &http.Client{Timeout: timeout}
	}
	return &Hithink{
		client:  doer,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
	}
}

func (p *Hithink) Name() string { return "hithink" }

// SearchStocks 可按中文名称、代码或 THSCode 查询 A 股证券目录；不返回或推算行情价格。
func (p *Hithink) SearchStocks(ctx context.Context, queryText string, limit int) (*model.StockSearchSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺证券检索接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	queryText = strings.TrimSpace(queryText)
	if queryText == "" {
		return nil, errors.New("同花顺证券检索词不能为空")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{}
	query.Set("q", queryText)
	query.Set("asset_type", "a-share")
	query.Set("limit", strconv.Itoa(limit))
	raw, err := p.get(ctx, "/api/meta/tickers/search", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺证券检索请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Item []struct {
			THSCode   string `json:"thscode"`
			Ticker    string `json:"ticker"`
			Name      string `json:"name"`
			Exchange  string `json:"exchange"`
			AssetType string `json:"asset_type"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺证券目录失败: %w", err)
	}
	now := providerNowUTC()
	snapshot := &model.StockSearchSnapshot{
		Query: queryText, Items: make([]model.StockSearchItem, 0, len(data.Item)),
		Source: p.Name(), SourceVersion: hithinkVersion,
		FetchedAt: now, QualityStatus: model.QualityValid,
	}
	seen := make(map[string]struct{}, len(data.Item))
	for rowIndex, item := range data.Item {
		if !strings.EqualFold(strings.TrimSpace(item.AssetType), "a-share") {
			continue
		}
		symbol, symbolErr := hithinkDomesticSymbol(item.THSCode)
		if symbolErr != nil {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_provider_symbols_were_invalid")
			addHithinkStockSearchIssue(ctx, rowIndex, "symbol", "thscode", "invalid_symbol", "valid A-share symbol with exchange", item.THSCode, "同花顺证券目录返回了无效 A 股证券代码")
			continue
		}
		code := strings.TrimSpace(item.Ticker)
		expectedCode := strings.Split(symbol, ".")[0]
		if code != "" && code != expectedCode {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_provider_stock_codes_mismatched")
			addHithinkStockSearchIssue(ctx, rowIndex, "code", "ticker", "symbol_code_mismatch", expectedCode, code, "同花顺证券目录 ticker 与 thscode 不匹配")
			continue
		}
		if _, exists := seen[symbol]; exists {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_provider_symbols_dropped")
			addHithinkStockSearchIssue(ctx, rowIndex, "symbol", "thscode", "duplicate_identity", "unique A-share symbol", item.THSCode, "同花顺证券目录返回了重复证券记录")
			continue
		}
		seen[symbol] = struct{}{}
		if code == "" {
			code = expectedCode
		}
		exchange := strings.ToUpper(strings.TrimSpace(item.Exchange))
		if exchange == "" {
			parts := strings.Split(symbol, ".")
			if len(parts) == 2 {
				exchange = parts[1]
			}
		}
		snapshot.Items = append(snapshot.Items, model.StockSearchItem{
			Symbol: symbol, Code: code, Name: strings.TrimSpace(item.Name), Exchange: exchange,
		})
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = append(snapshot.QualityReasons, "no_a_share_matches")
	}
	return snapshot, nil
}

func addHithinkStockSearchIssue(ctx context.Context, rowIndex int, field, providerField, code, expected, preview, message string) {
	addHithinkFieldIssue(ctx, &rowIndex, field, providerField, code, expected, "string", preview, message)
}

func addHithinkFieldIssue(ctx context.Context, rowIndex *int, field, providerField, code, expected, actualType, preview, message string) {
	report := validation.NewReport(validation.DefaultMaxIssues)
	report.Add(validation.FieldIssue{
		Stage: validation.StageValidate, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		ActualPreview: providerFieldIssuePreview(preview), Severity: validation.SeverityWarning,
		Message: message, RowIndex: rowIndex,
	})
	validation.AddContextReport(ctx, report)
}

func addHithinkSymbolFieldIssue(ctx context.Context, symbol string, field, providerField, code, expected, actualType, preview, message string) {
	report := validation.NewReport(validation.DefaultMaxIssues)
	report.Add(validation.FieldIssue{
		Stage: validation.StageValidate, Symbol: symbol, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		ActualPreview: providerFieldIssuePreview(preview), Severity: validation.SeverityWarning,
		Message: message,
	})
	validation.AddContextReport(ctx, report)
}

type hithinkIndexDefinition struct {
	Symbol string
	Code   string
	Name   string
}

const (
	hithinkChangeTolerance          = 0.05
	hithinkChangePercentTolerancePP = 0.15
)

var hithinkCoreIndexDefinitions = []hithinkIndexDefinition{
	{Symbol: "000001.SH", Code: "000001", Name: "上证指数"},
	{Symbol: "399001.SZ", Code: "399001", Name: "深证成指"},
	{Symbol: "399006.SZ", Code: "399006", Name: "创业板指"},
	{Symbol: "000300.SH", Code: "000300", Name: "沪深300"},
	{Symbol: "000016.SH", Code: "000016", Name: "上证50"},
	{Symbol: "000905.SH", Code: "000905", Name: "中证500"},
	{Symbol: "000688.SH", Code: "000688", Name: "科创50"},
}

// FetchIndexQuotes 查询固定白名单核心指数，绝不发送无 thscodes 的全市场请求。
func (p *Hithink) FetchIndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺指数行情接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	symbols := make([]string, 0, len(hithinkCoreIndexDefinitions))
	allowed := make(map[string]hithinkIndexDefinition, len(hithinkCoreIndexDefinitions))
	for _, definition := range hithinkCoreIndexDefinitions {
		symbols = append(symbols, definition.Symbol)
		allowed[definition.Symbol] = definition
	}
	query := url.Values{}
	query.Set("thscodes", strings.Join(symbols, ","))
	raw, err := p.get(ctx, "/api/a-share-index/prices/snapshot", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺指数行情请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			THSCode       string   `json:"thscode"`
			Name          string   `json:"name"`
			LastPrice     *float64 `json:"last_price"`
			PriceChange   *float64 `json:"price_change"`
			ChangeRatio   *float64 `json:"price_change_ratio_pct"`
			OpenPrice     *float64 `json:"open_price"`
			HighPrice     *float64 `json:"high_price"`
			LowPrice      *float64 `json:"low_price"`
			PreviousPrice *float64 `json:"prev_price"`
			Turnover      *float64 `json:"turnover"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺指数行情失败: %w", err)
	}
	if len(data.Item) == 0 {
		return nil, errors.New("同花顺指数行情未返回任何记录")
	}
	now := providerNowUTC()
	snapshot := &model.IndexQuoteSnapshot{
		Items:  make([]model.MarketIndexQuote, 0, len(hithinkCoreIndexDefinitions)),
		Source: p.Name(), SourceVersion: hithinkVersion, FetchedAt: now, QualityStatus: model.QualityValid,
	}
	var quoteTime *time.Time
	quoteTimeSemantics := ""
	if data.Timestamp != nil && *data.Timestamp > 0 {
		value := time.UnixMilli(*data.Timestamp).UTC()
		if !value.After(now.Add(5 * time.Minute)) {
			quoteTime = &value
			quoteTimeSemantics = "provider_snapshot_time"
		}
	}
	if quoteTime == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_snapshot_timestamp_missing_or_invalid")
		timestampPreview := "missing"
		if data.Timestamp != nil {
			timestampPreview = strconv.FormatInt(*data.Timestamp, 10)
		}
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider snapshot timestamp in milliseconds", "missing_or_invalid", timestampPreview, "同花顺指数行情快照时间缺失或非法；不使用本地采集时间替代")
	}
	bySymbol := make(map[string]model.MarketIndexQuote, len(hithinkCoreIndexDefinitions))
	seen := make(map[string]struct{}, len(hithinkCoreIndexDefinitions))
	for rowIndex, item := range data.Item {
		symbol := strings.ToUpper(strings.TrimSpace(item.THSCode))
		definition, ok := allowed[symbol]
		if !ok {
			continue
		}
		if _, duplicate := seen[symbol]; duplicate {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_index_row_dropped")
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "duplicate_identity", "unique allowlisted index symbol", "string", item.THSCode, "同花顺指数行情返回重复指数记录")
			continue
		}
		seen[symbol] = struct{}{}
		if item.LastPrice == nil || item.PreviousPrice == nil || item.OpenPrice == nil || item.HighPrice == nil || item.LowPrice == nil ||
			!hithinkPositiveFinite(*item.LastPrice) || !hithinkPositiveFinite(*item.PreviousPrice) ||
			!hithinkPositiveFinite(*item.OpenPrice) || !hithinkPositiveFinite(*item.HighPrice) || !hithinkPositiveFinite(*item.LowPrice) ||
			*item.LowPrice > *item.HighPrice || *item.OpenPrice < *item.LowPrice || *item.OpenPrice > *item.HighPrice ||
			*item.LastPrice < *item.LowPrice || *item.LastPrice > *item.HighPrice {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_index_rows_have_invalid_required_prices")
			addHithinkFieldIssue(ctx, &rowIndex, "current_price", "last_price", "invalid_required_price", "finite positive price and internally consistent OHLC range", "number", fmt.Sprint(item.LastPrice), "同花顺指数行情必需价格缺失或价格区间无效")
			continue
		}
		// 涨跌额与涨跌幅以最新价、昨收价计算为规范值；源端扩展字段仅用于交叉校验。
		change := *item.LastPrice - *item.PreviousPrice
		changePercent := change / *item.PreviousPrice * 100
		if item.PriceChange != nil &&
			(!hithinkFinite(*item.PriceChange) || math.Abs(*item.PriceChange-change) > hithinkChangeTolerance) {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_index_change_fields_inconsistent")
			addHithinkFieldIssue(ctx, &rowIndex, "change", "price_change", "provider_value_inconsistent", "last_price - prev_price", "number", fmt.Sprint(item.PriceChange), "同花顺指数涨跌额与规范价格计算结果不一致")
			continue
		}
		if item.ChangeRatio != nil &&
			(!hithinkFinite(*item.ChangeRatio) || math.Abs(*item.ChangeRatio-changePercent) > hithinkChangePercentTolerancePP) {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_index_change_fields_inconsistent")
			addHithinkFieldIssue(ctx, &rowIndex, "change_percent", "price_change_ratio_pct", "provider_value_inconsistent", "change / prev_price * 100", "number", fmt.Sprint(item.ChangeRatio), "同花顺指数涨跌幅与规范价格计算结果不一致")
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = definition.Name
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_index_name_missing_used_allowlisted_name")
			addHithinkFieldIssue(ctx, &rowIndex, "name", "name", "missing_value", "non-empty index name", "string", item.Name, "同花顺指数名称缺失，已使用白名单名称")
		}
		var amount *float64
		amountUnit := "unknown"
		reasons := []string{}
		if quoteTime == nil {
			reasons = append(reasons, "provider_snapshot_timestamp_missing_or_invalid")
		}
		if item.Turnover != nil && hithinkNonNegativeFinite(*item.Turnover) {
			value := *item.Turnover
			amount = &value
			amountUnit = "CNY"
		} else {
			reasons = append(reasons, "provider_amount_missing_or_invalid")
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_amount_missing_or_invalid")
			addHithinkFieldIssue(ctx, &rowIndex, "amount", "turnover", "missing_or_invalid_value", "finite non-negative turnover", "number", fmt.Sprint(item.Turnover), "同花顺指数成交额缺失或非法")
		}
		itemQuality := model.QualityValid
		if len(reasons) > 0 {
			itemQuality = model.QualityDegraded
			snapshot.QualityStatus = model.QualityDegraded
		}
		bySymbol[symbol] = model.MarketIndexQuote{
			Symbol: symbol, Code: definition.Code, Name: name,
			LatestPrice: item.LastPrice, Change: &change, ChangePercent: &changePercent,
			Open: item.OpenPrice, High: item.HighPrice, Low: item.LowPrice, PrevClose: item.PreviousPrice,
			Amount: amount, AmountUnit: amountUnit, QuoteTime: quoteTime, QuoteTimeSemantics: quoteTimeSemantics,
			Source: p.Name(), SourceVersion: hithinkVersion, FetchedAt: now,
			QualityStatus: itemQuality, QualityReasons: reasons,
		}
	}
	missingIndices := 0
	for _, definition := range hithinkCoreIndexDefinitions {
		item, ok := bySymbol[definition.Symbol]
		if !ok {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_allowlisted_indices_missing")
			missingIndices++
			continue
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	if missingIndices > 0 {
		addHithinkFieldIssue(ctx, nil, "index_coverage", "item.thscode", "allowlisted_index_unavailable", "all allowlisted core indices represented by usable rows", "incomplete", strconv.Itoa(missingIndices), "同花顺指数行情未能提供全部白名单核心指数的可用记录")
	}
	if len(snapshot.Items) == 0 {
		return nil, errors.New("同花顺指数行情未返回可用的核心指数记录")
	}
	return snapshot, nil
}

func appendUniqueHithinkReason(reasons []string, reason string) []string {
	for _, item := range reasons {
		if item == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

// FetchTradingCalendar 调用同花顺滚动一年日历。上游只列开市日期，非交易日由适配器推断并降级。
func (p *Hithink) FetchTradingCalendar(ctx context.Context, startDate, endDate string) (*model.TradingCalendarSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺交易日历接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return nil, fmt.Errorf("无效的同花顺交易日历起始日期 %q", startDate)
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return nil, fmt.Errorf("无效的同花顺交易日历结束日期 %q", endDate)
	}
	if start.After(end) {
		return nil, errors.New("同花顺交易日历起始日期不能晚于结束日期")
	}
	loc := providerMarketLocation()
	nowCN := providerNowUTC().In(loc)
	todayDate := nowCN.Format("2006-01-02")
	firstSupportedDate := nowCN.AddDate(-1, 0, 0).Format("2006-01-02")
	if startDate < firstSupportedDate || endDate > todayDate {
		return nil, errors.New("同花顺交易日历仅覆盖 Asia/Shanghai 最近一年至今日；该区间应回退到支持完整日期范围的数据源")
	}
	if int(end.Sub(start)/(24*time.Hour))+1 > 3660 {
		return nil, errors.New("同花顺交易日历请求区间不能超过 3660 天")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := p.get(ctx, "/api/a-share/calendar/trading-days", nil)
	if err != nil {
		return nil, fmt.Errorf("同花顺交易日历请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			DateMS *int64 `json:"date_ms"`
			Date   string `json:"date"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺交易日历失败: %w", err)
	}
	if len(data.Item) == 0 {
		addHithinkFieldIssue(ctx, nil, "trading_days", "item", "empty_result", "at least one provider trading day", "empty", "0 rows", "同花顺交易日历未返回交易日记录")
		return nil, errors.New("同花顺交易日历返回空的交易日列表")
	}
	tradingDates := make(map[string]struct{}, len(data.Item))
	for index, item := range data.Item {
		dateText := strings.TrimSpace(item.Date)
		var parsed time.Time
		if dateText != "" {
			parsed, err = time.Parse("20060102", dateText)
			if err != nil {
				parsed, err = time.Parse("2006-01-02", dateText)
			}
		} else if item.DateMS != nil && *item.DateMS > 0 {
			parsed = time.UnixMilli(*item.DateMS).In(loc)
		} else {
			addHithinkFieldIssue(ctx, &index, "trade_date", "date/date_ms", "missing_value", "valid provider trading date", "missing", "", "同花顺交易日历记录缺少日期")
			return nil, fmt.Errorf("同花顺交易日历第 %d 项缺少有效日期", index)
		}
		if err != nil {
			addHithinkFieldIssue(ctx, &index, "trade_date", "date/date_ms", "invalid_value", "valid YYYYMMDD or epoch-millisecond date", "string", dateText, "同花顺交易日历记录日期格式非法")
			return nil, fmt.Errorf("同花顺交易日历第 %d 项日期无效", index)
		}
		date := parsed.In(loc).Format("2006-01-02")
		if date < firstSupportedDate || date > todayDate {
			addHithinkFieldIssue(ctx, &index, "trade_date", "date/date_ms", "out_of_supported_range", "date within provider rolling one-year range", "date", date, "同花顺交易日历返回日期超出供应商支持范围")
			return nil, fmt.Errorf("同花顺交易日历返回了超出滚动一年范围的日期 %s", date)
		}
		if _, duplicate := tradingDates[date]; duplicate {
			addHithinkFieldIssue(ctx, &index, "trade_date", "date/date_ms", "duplicate_identity", "unique provider trading date", "date", date, "同花顺交易日历返回重复日期")
			return nil, fmt.Errorf("同花顺交易日历返回重复日期 %s", date)
		}
		tradingDates[date] = struct{}{}
	}
	startLocal := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	endLocal := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)
	totalDays := int(endLocal.Sub(startLocal)/(24*time.Hour)) + 1
	items := make([]model.TradingCalendarDay, 0, totalDays)
	tradingDays := 0
	for current := startLocal; !current.After(endLocal); current = current.AddDate(0, 0, 1) {
		date := current.Format("2006-01-02")
		_, isTradingDay := tradingDates[date]
		if isTradingDay {
			tradingDays++
		}
		items = append(items, model.TradingCalendarDay{Date: date, IsTradingDay: isTradingDay})
	}
	snapshot := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: startDate, EndDate: endDate,
		TotalDays: totalDays, TradingDays: tradingDays, Items: items,
		Source: p.Name(), SourceVersion: hithinkVersion, FetchedAt: providerNowUTC(),
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_returns_trading_days_only_non_trading_dates_inferred"},
	}
	if data.Timestamp == nil || *data.Timestamp <= 0 {
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_snapshot_timestamp_missing")
		preview := "missing"
		if data.Timestamp != nil {
			preview = strconv.FormatInt(*data.Timestamp, 10)
		}
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "positive provider snapshot timestamp in milliseconds", "missing_or_invalid", preview, "同花顺交易日历源端快照时间缺失或非法")
	}
	return snapshot, nil
}

// FetchLimitPool maps the THS up/down/broken limit pools. Amount units remain provider-defined.
// FetchHotStocks maps the THS daily popularity or surge list into the shared ranking contract.
// The provider ranking is delayed and must not be treated as an executable real-time trading signal.
func (p *Hithink) FetchHotStocks(ctx context.Context, rankingType string, limit int) (*model.HotRankingSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺人气榜接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	rankingType = strings.ToLower(strings.TrimSpace(rankingType))
	endpoint := ""
	switch rankingType {
	case "popular":
		endpoint = "/api/a-share/special-data/hot-stock-list"
	case "surge":
		endpoint = "/api/a-share/special-data/skyrocket-list"
	default:
		return nil, fmt.Errorf("不支持的同花顺榜单类型 %q；可选 popular/surge", rankingType)
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		return nil, errors.New("同花顺榜单条数不能超过 100")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{"period": []string{"day"}}
	raw, err := p.get(ctx, endpoint, query)
	if err != nil {
		return nil, fmt.Errorf("同花顺%s请求失败: %w", map[string]string{"popular": "人气榜", "surge": "飙升榜"}[rankingType], err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp json.RawMessage              `json:"timestamp"`
		Item      []map[string]json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺%s失败: %w", map[string]string{"popular": "人气榜", "surge": "飙升榜"}[rankingType], err)
	}
	if len(data.Item) > 5000 {
		return nil, errors.New("同花顺榜单响应超过 5000 项安全上限")
	}
	now := providerNowUTC()
	sourceVersion := hithinkVersion + "-hot-ranking-v1"
	snapshot := &model.HotRankingSnapshot{
		RankingType: rankingType, Items: make([]model.HotRankingItem, 0, min(limit, len(data.Item))),
		ProviderReturned: len(data.Item), TotalIsLowerBound: true,
		Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_hot_ranking_is_delayed_not_a_real_time_trading_signal", "provider_total_missing_using_returned_count"},
	}
	timestampValue, timestampValid := hithinkParseFundamentalValue(data.Timestamp)
	if timestampValid && math.Trunc(timestampValue) == timestampValue && timestampValue > 0 && timestampValue < float64(1<<63) {
		candidate := time.UnixMilli(int64(timestampValue)).UTC()
		if !candidate.After(now.Add(5*time.Minute)) && !candidate.Before(now.AddDate(-10, 0, 0)) {
			snapshot.ProviderTime = &candidate
		}
	}
	if snapshot.ProviderTime == nil {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_ranking_timestamp_missing_or_invalid")
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider ranking snapshot timestamp", "missing_or_invalid", "", "同花顺人气榜/飙升榜源端快照时间缺失或非法")
	}
	if len(data.Item) == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "empty_hot_ranking_cannot_confirm_zero_rows")
		return snapshot, nil
	}

	seen := make(map[string]struct{}, min(limit, len(data.Item)))
	for index, row := range data.Item {
		if len(snapshot.Items) >= limit {
			break
		}
		symbol, symbolErr := hithinkDomesticSymbol(hithinkFieldString(row, "thscode"))
		if symbolErr != nil {
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "invalid_identity", "valid A-share security code", "string", hithinkFieldString(row, "thscode"), "同花顺榜单证券代码无效")
			return nil, fmt.Errorf("同花顺榜单第 %d 行证券代码无效: %w", index, symbolErr)
		}
		code := hithinkFieldString(row, "ticker")
		if code == "" {
			code = strings.Split(symbol, ".")[0]
		}
		if code != strings.Split(symbol, ".")[0] {
			addHithinkFieldIssue(ctx, &index, "symbol", "ticker/thscode", "identity_mismatch", "ticker matches thscode code", "string", code+"/"+hithinkFieldString(row, "thscode"), "同花顺榜单 ticker 与 thscode 不一致")
			return nil, fmt.Errorf("同花顺榜单第 %d 行 ticker 与 thscode 不一致", index)
		}
		rankValue := hithinkFieldNumber(row, "rank")
		if rankValue == nil || *rankValue < 1 || math.Trunc(*rankValue) != *rankValue || *rankValue > 1000000 {
			addHithinkFieldIssue(ctx, &index, "rank", "rank", "missing_or_invalid_value", "positive bounded integer rank", "missing_or_invalid", hithinkFieldString(row, "rank"), "同花顺榜单排名缺失或非法")
			return nil, fmt.Errorf("同花顺榜单第 %d 行排名无效", index)
		}
		if _, duplicate := seen[symbol]; duplicate {
			snapshot.ExcludedRows++
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_hot_ranking_symbol_dropped")
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "duplicate_identity", "unique ranking symbol", "string", hithinkFieldString(row, "thscode"), "同花顺榜单返回重复证券记录")
			continue
		}
		seen[symbol] = struct{}{}
		name := hithinkFieldString(row, "name")
		itemReasons := []string{"provider_hot_ranking_is_delayed_not_a_real_time_trading_signal"}
		if snapshot.ProviderTime == nil {
			itemReasons = append(itemReasons, "provider_ranking_timestamp_missing_or_invalid")
		}
		if name == "" {
			itemReasons = append(itemReasons, "provider_stock_name_missing")
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_stock_names_missing")
			addHithinkFieldIssue(ctx, &index, "name", "name", "missing_value", "non-empty stock name", "string", "", "同花顺榜单证券名称缺失")
		}
		rank := int(*rankValue)
		var rankChange *int
		if value := hithinkFieldNumber(row, "rank_change"); value != nil &&
			math.Trunc(*value) == *value && *value >= -1000000 && *value <= 1000000 {
			v := int(*value)
			rankChange = &v
		}
		item := model.HotRankingItem{
			Rank: rank, Symbol: symbol, Code: code, Name: name,
			Heat:       hithinkFieldNumber(row, "heat"),
			RankChange: rankChange, RankTrend: hithinkFieldString(row, "rank_trend"),
			Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
			QualityStatus: model.QualityDegraded, QualityReasons: itemReasons,
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "no_valid_hot_ranking_rows")
	}
	return snapshot, nil
}

func (p *Hithink) FetchLimitPool(ctx context.Context, poolType, tradeDate string, limit int) (*model.LimitPoolSnapshot, error) {
	snapshot, _, err := p.fetchLimitPoolPage(ctx, poolType, tradeDate, 1, limit)
	return snapshot, err
}

// FetchFullLimitPool 按来源分页契约读取完整涨跌停池。
// 每页固定读取 100 条；所有分页必须保持总数、页数、数据就绪时间和报告日期一致。
func (p *Hithink) FetchFullLimitPool(ctx context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error) {
	const pageSize = 100
	const maxPages = 100 // 个人使用场景的安全上限：最多 10,000 条证券记录。

	poolType = strings.ToLower(strings.TrimSpace(poolType))
	if poolType != "up" && poolType != "down" {
		return nil, fmt.Errorf("同花顺完整涨跌停池只支持 up/down，收到 %q", poolType)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	first, pages, err := p.fetchLimitPoolPage(ctx, poolType, tradeDate, 1, pageSize)
	if err != nil {
		return nil, err
	}
	if first.Total == 0 {
		// 空池保留原始 unknown 语义；上层还会结合来源时间及同日另一池判断。
		return first, nil
	}
	expectedPages := (first.Total + pageSize - 1) / pageSize
	if pages != expectedPages || pages < 1 {
		return nil, fmt.Errorf("同花顺 %s 完整池分页总数不一致: total=%d pages=%d expected=%d", poolType, first.Total, pages, expectedPages)
	}
	if pages > maxPages {
		return nil, fmt.Errorf("同花顺 %s 完整池超过分页安全上限: pages=%d max=%d", poolType, pages, maxPages)
	}
	if first.ProviderTimestamp == nil || first.ProviderReportDate != strings.TrimSpace(tradeDate) {
		return nil, fmt.Errorf("同花顺 %s 完整池缺少匹配交易日的数据就绪时间", poolType)
	}

	items := make([]model.LimitPoolItem, 0, first.Total)
	seen := make(map[string]struct{}, first.Total)
	appendPage := func(snapshot *model.LimitPoolSnapshot, page int) error {
		expectedRows := pageSize
		if remaining := first.Total - (page-1)*pageSize; remaining < expectedRows {
			expectedRows = remaining
		}
		if snapshot.Total != first.Total || snapshot.ProviderReportDate != first.ProviderReportDate ||
			snapshot.ProviderTimestamp == nil || !snapshot.ProviderTimestamp.Equal(*first.ProviderTimestamp) {
			return fmt.Errorf("同花顺 %s 完整池第 %d 页与首页来源版本不一致", poolType, page)
		}
		if len(snapshot.Items) != expectedRows || snapshot.ProviderReturned != expectedRows {
			return fmt.Errorf("同花顺 %s 完整池第 %d 页行数不完整: got=%d expected=%d", poolType, page, len(snapshot.Items), expectedRows)
		}
		for _, item := range snapshot.Items {
			if _, exists := seen[item.Symbol]; exists {
				return fmt.Errorf("同花顺 %s 完整池跨页出现重复证券 %s", poolType, item.Symbol)
			}
			seen[item.Symbol] = struct{}{}
			items = append(items, item)
		}
		return nil
	}
	if err := appendPage(first, 1); err != nil {
		return nil, err
	}
	for page := 2; page <= pages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		next, nextPages, fetchErr := p.fetchLimitPoolPage(ctx, poolType, tradeDate, page, pageSize)
		if fetchErr != nil {
			return nil, fmt.Errorf("同花顺 %s 完整池第 %d 页请求失败: %w", poolType, page, fetchErr)
		}
		if nextPages != pages {
			return nil, fmt.Errorf("同花顺 %s 完整池分页总页数在读取期间发生变化: first=%d page_%d=%d", poolType, pages, page, nextPages)
		}
		if err := appendPage(next, page); err != nil {
			return nil, err
		}
		for _, reason := range next.QualityReasons {
			first.QualityReasons = appendUniqueHithinkReason(first.QualityReasons, reason)
		}
		if next.QualityStatus == model.QualityUnknown {
			first.QualityStatus = model.QualityUnknown
		} else if next.QualityStatus == model.QualityDegraded && first.QualityStatus == model.QualityValid {
			first.QualityStatus = model.QualityDegraded
		}
	}
	if len(items) != first.Total {
		return nil, fmt.Errorf("同花顺 %s 完整池最终覆盖不完整: got=%d total=%d", poolType, len(items), first.Total)
	}
	first.Items = items
	first.ProviderReturned = len(items)
	first.HasData = true
	return first, nil
}

func (p *Hithink) fetchLimitPoolPage(ctx context.Context, poolType, tradeDate string, page, limit int) (*model.LimitPoolSnapshot, int, error) {
	if p == nil || p.client == nil {
		return nil, 0, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, 0, errors.New("同花顺涨跌停池接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}

	poolType = strings.ToLower(strings.TrimSpace(poolType))
	endpoint, sortField, sortDir := "", "", ""
	switch poolType {
	case "up":
		endpoint, sortField, sortDir = "/api/a-share/special-data/limit-up-pool", "limit_up_time", "asc"
	case "down":
		endpoint, sortField, sortDir = "/api/a-share/special-data/limit-down-pool", "last_limit_time", "desc"
	case "broken":
		endpoint, sortField, sortDir = "/api/a-share/special-data/limit-break-pool", "price_change_ratio_pct", "desc"
	default:
		return nil, 0, fmt.Errorf("不支持的同花顺涨跌停池类型 %q；可选 up/down/broken", poolType)
	}
	if page < 1 {
		return nil, 0, errors.New("同花顺涨跌停池 page 必须大于等于 1")
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		return nil, 0, errors.New("同花顺涨跌停池单页条数不能超过 100")
	}

	loc := providerMarketLocation()
	rawDate := strings.TrimSpace(tradeDate)
	if rawDate == "" {
		rawDate = providerNowUTC().In(loc).Format("2006-01-02")
	}
	date, err := time.Parse("2006-01-02", rawDate)
	if err != nil || date.Format("2006-01-02") != rawDate {
		return nil, 0, fmt.Errorf("无效的同花顺涨跌停池交易日 %q，应为 YYYY-MM-DD", tradeDate)
	}
	if rawDate > providerNowUTC().In(loc).Format("2006-01-02") {
		return nil, 0, errors.New("同花顺涨跌停池交易日不能晚于今日")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dateMS := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc).UnixMilli()
	query := url.Values{
		"date_ms":    []string{strconv.FormatInt(dateMS, 10)},
		"page":       []string{strconv.Itoa(page)},
		"size":       []string{strconv.Itoa(limit)},
		"sort_field": []string{sortField},
		"sort_dir":   []string{sortDir},
	}
	raw, err := p.get(ctx, endpoint, query)
	if err != nil {
		return nil, 0, fmt.Errorf("同花顺 %s 池请求失败: %w", map[string]string{"up": "涨停", "down": "跌停", "broken": "炸板"}[poolType], err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp  *int64 `json:"timestamp"`
		Pagination *struct {
			Total *int `json:"total"`
			Pages *int `json:"pages"`
			Size  *int `json:"size"`
			Page  *int `json:"page"`
		} `json:"pagination"`
		Item []map[string]json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, 0, fmt.Errorf("解析同花顺 %s 池失败: %w", map[string]string{"up": "涨停", "down": "跌停", "broken": "炸板"}[poolType], err)
	}
	if data.Pagination == nil || data.Pagination.Total == nil || *data.Pagination.Total < 0 {
		addHithinkFieldIssue(ctx, nil, "pagination_total", "pagination.total", "missing_or_invalid_value", "non-negative provider total", "missing_or_invalid", "", "同花顺涨跌停池分页总数缺失或非法")
		return nil, 0, errors.New("同花顺涨跌停池响应缺少有效 pagination.total")
	}
	total := *data.Pagination.Total
	pageCount := 0
	if data.Pagination.Pages != nil {
		pageCount = *data.Pagination.Pages
		if pageCount < 0 || (pageCount > 0 && page > pageCount) {
			return nil, 0, fmt.Errorf("同花顺 %s 池返回非法分页总页数: page=%d pages=%d", poolType, page, pageCount)
		}
	}
	if len(data.Item) > limit || total < len(data.Item) {
		addHithinkFieldIssue(ctx, nil, "pagination", "pagination.total/item", "count_inconsistent", "returned rows <= requested limit and total >= returned rows", "inconsistent", fmt.Sprintf("total=%d items=%d limit=%d", total, len(data.Item), limit), "同花顺涨跌停池分页总数与当前页返回行数不一致")
		return nil, 0, fmt.Errorf("同花顺 %s 池分页计数不一致: total=%d items=%d limit=%d", poolType, total, len(data.Item), limit)
	}
	returnedPage := -1
	if data.Pagination.Page != nil {
		returnedPage = *data.Pagination.Page
	}
	if returnedPage != page {
		addHithinkFieldIssue(ctx, nil, "page", "pagination.page", "page_mismatch", "requested page "+strconv.Itoa(page), "number", strconv.Itoa(returnedPage), "同花顺涨跌停池返回页码与请求不一致")
		return nil, 0, fmt.Errorf("同花顺 %s 池返回页码不匹配: requested=%d returned=%d", poolType, page, returnedPage)
	}
	if data.Pagination.Size != nil && (*data.Pagination.Size < len(data.Item) || *data.Pagination.Size > 100) {
		addHithinkFieldIssue(ctx, nil, "page_size", "pagination.size", "invalid_value", "returned size between item count and 100", "number", strconv.Itoa(*data.Pagination.Size), "同花顺涨跌停池返回分页 size 无效")
		return nil, 0, fmt.Errorf("同花顺 %s 池返回的分页 size 无效: %d", poolType, *data.Pagination.Size)
	}

	now := providerNowUTC()
	// 仅从可信的供应商时间戳派生报告日期，不能用请求日期伪造来源报告日期。
	reportDate := ""
	var providerTimestamp *time.Time
	providerTimestampValid := false
	if data.Timestamp != nil && *data.Timestamp > 0 {
		providerTime := time.UnixMilli(*data.Timestamp).UTC()
		providerTimestampValid = providerTime.Year() >= 2000 && !providerTime.After(now)
		if providerTimestampValid {
			reportDate = providerTime.In(loc).Format("2006-01-02")
			providerTimestamp = &providerTime
		}
	}
	sourceVersion := hithinkVersion + "-limit-" + poolType + "-pool-v2"
	snapshot := &model.LimitPoolSnapshot{
		PoolType: poolType, TradeDate: rawDate, ProviderReportDate: reportDate,
		ProviderTimestamp: providerTimestamp,
		Total:             total, ProviderReturned: len(data.Item),
		HasData: len(data.Item) > 0, Items: make([]model.LimitPoolItem, 0, len(data.Item)),
		Source: p.Name(), SourceVersion: sourceVersion,
		FetchedAt: now, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_amount_units_not_explicitly_documented"},
	}
	if poolType == "up" {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "limit_up_time_mapped_to_first_touch_time")
	}
	if !providerTimestampValid {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_data_ready_timestamp_missing_or_invalid")
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider data-ready timestamp", "missing_or_invalid", "", "同花顺涨跌停池源端数据就绪时间缺失或非法")
	}
	if providerTimestampValid && reportDate != rawDate {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_data_ready_date_differs_from_requested_trade_date")
	}
	if total == 0 && len(data.Item) == 0 {
		snapshot.HasData = false
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "empty_limit_pool_cannot_distinguish_no_events_from_unavailable_or_non_trading_day")
		return snapshot, pageCount, nil
	}
	if total > 0 && len(data.Item) == 0 {
		addHithinkFieldIssue(ctx, nil, "pagination", "pagination.total/item", "page_rows_missing", "non-empty first page when provider total is positive", "inconsistent", fmt.Sprintf("total=%d items=0", total), "同花顺涨跌停池声明存在记录，但当前页为空")
		return nil, 0, fmt.Errorf("同花顺 %s 池 total=%d 但当前页没有返回数据", poolType, total)
	}

	seenPoolSymbols := make(map[string]struct{}, len(data.Item))
	for index, row := range data.Item {
		rawSymbol := hithinkFieldString(row, "thscode")
		symbol, symbolErr := hithinkDomesticSymbol(rawSymbol)
		if symbolErr != nil {
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "invalid_identity", "valid A-share security code", "string", rawSymbol, "同花顺涨跌停池证券代码无效")
			return nil, 0, fmt.Errorf("同花顺 %s 池第 %d 行证券代码无效: %w", poolType, index, symbolErr)
		}
		code := hithinkFieldString(row, "ticker")
		if code == "" {
			code = strings.Split(symbol, ".")[0]
		}
		if code != strings.Split(symbol, ".")[0] {
			addHithinkFieldIssue(ctx, &index, "symbol", "ticker/thscode", "identity_mismatch", "ticker matches thscode code", "string", code+"/"+rawSymbol, "同花顺涨跌停池 ticker 与 thscode 不一致")
			return nil, 0, fmt.Errorf("同花顺 %s 池第 %d 行代码不匹配: symbol=%s ticker=%s", poolType, index, symbol, code)
		}
		if _, exists := seenPoolSymbols[symbol]; exists {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_limit_pool_symbol_dropped")
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "duplicate_identity", "unique limit-pool symbol", "string", rawSymbol, "同花顺涨跌停池返回重复证券记录")
			continue
		}
		seenPoolSymbols[symbol] = struct{}{}
		name := hithinkFieldString(row, "name")
		if name == "" {
			addHithinkFieldIssue(ctx, &index, "name", "name", "missing_value", "non-empty security name", "string", "", "同花顺涨跌停池证券名称缺失")
			return nil, 0, fmt.Errorf("同花顺 %s 池第 %d 行缺少证券名称", poolType, index)
		}
		change := hithinkFieldNumber(row, "price_change_ratio_pct")
		if change == nil {
			addHithinkFieldIssue(ctx, &index, "change_percent", "price_change_ratio_pct", "missing_or_invalid_value", "finite provider change percent", "number", fmt.Sprint(hithinkFieldNumber(row, "price_change_ratio_pct")), "同花顺涨跌停池涨跌幅缺失或非法")
			return nil, 0, fmt.Errorf("同花顺 %s 池第 %d 行缺少有效涨跌幅", poolType, index)
		}

		lastPrice := hithinkFieldNumber(row, "last_price")
		if lastPrice != nil && !hithinkPositiveFinite(*lastPrice) {
			lastPrice = nil
		}
		if poolType != "up" && lastPrice == nil {
			addHithinkFieldIssue(ctx, &index, "last_price", "last_price", "missing_or_invalid_value", "positive finite latest price", "number", fmt.Sprint(hithinkFieldNumber(row, "last_price")), "同花顺跌停/炸板池最新价缺失或非法")
			return nil, 0, fmt.Errorf("同花顺 %s 池第 %d 行缺少有效最新价", poolType, index)
		}
		var consecutive *int
		if poolType == "up" {
			if value := hithinkFieldNumber(row, "continue_day_cnt"); value != nil &&
				*value >= 0 && math.Trunc(*value) == *value && *value <= 1000 {
				v := int(*value)
				consecutive = &v
			}
		}
		firstTouch, lastTouch := "", ""
		switch poolType {
		case "up":
			firstTouch = hithinkFieldString(row, "limit_up_time")
		case "down":
			firstTouch = hithinkFieldString(row, "first_limit_time")
			lastTouch = hithinkFieldString(row, "last_limit_time")
		}

		var sealMoney, maxSealMoney *float64
		if poolType == "up" {
			if value := hithinkFieldNumber(row, "seal_money"); value != nil && *value >= 0 {
				sealMoney = value
			}
			if value := hithinkFieldNumber(row, "max_seal_money"); value != nil && *value >= 0 {
				maxSealMoney = value
			}
		}
		var turnoverRatio, turnover *float64
		if value := hithinkFieldNumber(row, "turnover_ratio_pct"); value != nil && *value >= 0 {
			turnoverRatio = value
		}
		if poolType == "broken" {
			if value := hithinkFieldNumber(row, "turnover"); value != nil && *value >= 0 {
				turnover = value
			}
		}
		var openTimes *int
		if poolType == "broken" {
			if value := hithinkFieldNumber(row, "open_times"); value != nil &&
				*value >= 0 && math.Trunc(*value) == *value && *value <= 1000000 {
				v := int(*value)
				openTimes = &v
			}
		}

		itemReasons := []string{"provider_amount_unit_not_explicitly_documented"}
		if data.Timestamp == nil || *data.Timestamp <= 0 || time.UnixMilli(*data.Timestamp).After(now.Add(5*time.Minute)) {
			itemReasons = append(itemReasons, "provider_snapshot_timestamp_missing_or_invalid")
		}
		if poolType == "up" && firstTouch == "" {
			itemReasons = append(itemReasons, "provider_limit_up_time_missing")
			addHithinkFieldIssue(ctx, &index, "first_touch_time", "limit_up_time", "missing_value", "provider limit-up time", "string", "", "同花顺涨停池首次触板时间缺失")
		}
		if poolType == "down" && (firstTouch == "" || lastTouch == "") {
			itemReasons = append(itemReasons, "provider_limit_down_time_missing")
			if firstTouch == "" {
				addHithinkFieldIssue(ctx, &index, "first_touch_time", "first_limit_time", "missing_value", "provider first limit time", "string", "", "同花顺跌停池首次触板时间缺失")
			}
			if lastTouch == "" {
				addHithinkFieldIssue(ctx, &index, "last_touch_time", "last_limit_time", "missing_value", "provider last limit time", "string", "", "同花顺跌停池末次触板时间缺失")
			}
		}
		if poolType == "broken" && openTimes == nil {
			itemReasons = append(itemReasons, "provider_open_times_missing_or_invalid")
			addHithinkFieldIssue(ctx, &index, "open_times", "open_times", "missing_or_invalid_value", "non-negative integer", "number", fmt.Sprint(hithinkFieldNumber(row, "open_times")), "同花顺炸板池开板次数缺失或非法")
		}
		if poolType == "broken" && turnover == nil {
			itemReasons = append(itemReasons, "provider_turnover_missing_or_invalid")
			addHithinkFieldIssue(ctx, &index, "turnover", "turnover", "missing_or_invalid_value", "finite non-negative turnover", "number", fmt.Sprint(hithinkFieldNumber(row, "turnover")), "同花顺炸板池成交额缺失或非法")
		}
		if turnoverRatio == nil && (poolType == "down" || poolType == "broken") {
			itemReasons = append(itemReasons, "provider_turnover_ratio_missing_or_invalid")
			addHithinkFieldIssue(ctx, &index, "turnover_ratio", "turnover_ratio_pct", "missing_or_invalid_value", "finite non-negative turnover ratio", "number", fmt.Sprint(hithinkFieldNumber(row, "turnover_ratio_pct")), "同花顺涨跌停池换手率缺失或非法")
		}

		snapshot.Items = append(snapshot.Items, model.LimitPoolItem{
			Symbol: symbol, Code: code, Name: name, ChangePercent: change,
			LastPrice: lastPrice, FirstTouchTime: firstTouch, LastTouchTime: lastTouch,
			ConsecutiveBoards: consecutive, SealMoney: sealMoney, MaxSealMoney: maxSealMoney,
			OpenTimes: openTimes, TurnoverRatioPercent: turnoverRatio, Turnover: turnover,
			ProviderAmountUnit: "provider_defined",
			Source:             p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
			QualityStatus: model.QualityDegraded, QualityReasons: itemReasons,
		})
	}
	return snapshot, pageCount, nil
}

// FetchDragonTiger maps the THS A-share stock rows into the shared paginated response.
// Provider-specific money values are preserved separately with unit=provider_defined; *_CNY fields remain unset.
func (p *Hithink) FetchDragonTiger(ctx context.Context, tradeDate string, page, pageSize int) (*model.DragonTigerSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺龙虎榜接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	if page < 1 || page > 1000 {
		return nil, errors.New("同花顺龙虎榜 page 必须在 1..1000")
	}
	if pageSize < 1 || pageSize > 500 {
		return nil, errors.New("同花顺龙虎榜 page_size 必须在 1..500")
	}
	loc := providerMarketLocation()
	rawDate := strings.TrimSpace(tradeDate)
	if rawDate != "" {
		date, parseErr := time.Parse("2006-01-02", rawDate)
		if parseErr != nil || date.Format("2006-01-02") != rawDate {
			return nil, fmt.Errorf("无效的同花顺龙虎榜交易日 %q，应为 YYYY-MM-DD", tradeDate)
		}
		today := providerNowUTC().In(loc).Format("2006-01-02")
		firstSupported := providerNowUTC().In(loc).AddDate(-1, 0, 0).Format("2006-01-02")
		if rawDate < firstSupported || rawDate > today {
			return nil, errors.New("同花顺龙虎榜显式交易日需位于最近一年且不能晚于今日")
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{"board_type": []string{"all"}}
	if rawDate != "" {
		query.Set("date", rawDate)
	}
	raw, err := p.get(ctx, "/api/a-share/special-data/dragon-tiger-list", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺龙虎榜请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp  *int64                       `json:"timestamp"`
		BoardType  string                       `json:"board_type"`
		TradeDate  string                       `json:"trade_date"`
		Count      *int                         `json:"count"`
		StockCount *int                         `json:"stock_count"`
		StockItems []map[string]json.RawMessage `json:"stock_items"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺龙虎榜失败: %w", err)
	}
	responseDate := strings.TrimSpace(data.TradeDate)
	if responseDate == "" {
		addHithinkFieldIssue(ctx, nil, "trade_date", "trade_date", "missing_value", "provider report trade date", "string", "", "同花顺龙虎榜响应缺少交易日")
		return nil, errors.New("同花顺龙虎榜响应缺少 trade_date")
	}
	parsedResponseDate, err := time.Parse("2006-01-02", responseDate)
	if err != nil || parsedResponseDate.Format("2006-01-02") != responseDate {
		addHithinkFieldIssue(ctx, nil, "trade_date", "trade_date", "invalid_value", "valid YYYY-MM-DD provider trade date", "string", responseDate, "同花顺龙虎榜返回交易日非法")
		return nil, fmt.Errorf("同花顺龙虎榜返回了无效交易日 %q", responseDate)
	}
	today := providerNowUTC().In(loc).Format("2006-01-02")
	if responseDate > today {
		return nil, fmt.Errorf("同花顺龙虎榜源端交易日 %s 晚于中国市场当前日期 %s", responseDate, today)
	}
	if rawDate != "" && rawDate != responseDate {
		addHithinkFieldIssue(ctx, nil, "trade_date", "trade_date", "date_mismatch", "returned date equals requested date", "string", responseDate, "同花顺龙虎榜返回交易日与请求日期不一致")
		return nil, fmt.Errorf("同花顺龙虎榜交易日不匹配: requested=%s returned=%s", rawDate, responseDate)
	}
	// stock_items 是榜单事件行，单只证券可能因多个上榜原因出现多行；
	// stock_count 表示证券数。先按 thscode 去重，再按证券数分页。
	uniqueStockItems := make([]map[string]json.RawMessage, 0, len(data.StockItems))
	seenSourceSymbols := make(map[string]struct{}, len(data.StockItems))
	duplicateRows := 0
	for rowIndex, row := range data.StockItems {
		rawSymbol := hithinkFieldString(row, "thscode")
		symbol, symbolErr := hithinkDomesticSymbol(rawSymbol)
		if symbolErr != nil {
			uniqueStockItems = append(uniqueStockItems, row)
			continue
		}
		if _, exists := seenSourceSymbols[symbol]; exists {
			duplicateRows++
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "duplicate_identity",
				"one stock row per unique security", "string", rawSymbol, "同花顺龙虎榜同一证券因多个上榜原因返回重复事件行")
			continue
		}
		seenSourceSymbols[symbol] = struct{}{}
		uniqueStockItems = append(uniqueStockItems, row)
	}
	total := len(uniqueStockItems)
	if data.StockCount != nil {
		if *data.StockCount < 0 || *data.StockCount != total {
			addHithinkFieldIssue(ctx, nil, "row_count", "stock_count/stock_items", "count_inconsistent",
				"stock_count equals unique thscode count", "inconsistent",
				fmt.Sprintf("declared=%d unique=%d source_rows=%d", *data.StockCount, total, len(data.StockItems)),
				"同花顺龙虎榜声明证券数与去重后的证券数不一致")
			return nil, fmt.Errorf("同花顺龙虎榜 stock_count 与去重证券数不一致: declared=%d unique=%d source_rows=%d",
				*data.StockCount, total, len(data.StockItems))
		}
		total = *data.StockCount
	}
	now := providerNowUTC()
	sourceVersion := hithinkVersion + "-dragon-tiger-v1"
	pages := 0
	if total > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	snapshot := &model.DragonTigerSnapshot{
		TradeDate: responseDate, ProviderReportDate: responseDate,
		Page: page, PageSize: pageSize, Total: total, Pages: pages,
		SourceReturned: len(data.StockItems), Items: []model.DragonTigerItem{},
		Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_amount_units_not_explicitly_documented", "hot_money_detail_not_represented_in_shared_stock_pagination"},
	}
	if duplicateRows > 0 {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_dragon_tiger_symbol_dropped")
	}
	if data.Timestamp == nil || *data.Timestamp <= 0 || time.UnixMilli(*data.Timestamp).After(now.Add(5*time.Minute)) {
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_snapshot_timestamp_missing_or_invalid")
	}
	if data.Timestamp == nil || *data.Timestamp <= 0 || time.UnixMilli(*data.Timestamp).After(now.Add(5*time.Minute)) {
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider snapshot timestamp", "missing_or_invalid", "", "同花顺龙虎榜源端快照时间缺失或非法")
	}
	if total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "empty_dragon_tiger_report_cannot_distinguish_no_events_from_unavailable_or_not_yet_published")
		return snapshot, nil
	}
	if pages == 0 || page > pages {
		addHithinkFieldIssue(ctx, nil, "page", "page/page_size/stock_count", "page_out_of_range", "requested page within computed page count", "number", fmt.Sprintf("page=%d pages=%d", page, pages), "同花顺龙虎榜请求页超出总页数")
		return nil, fmt.Errorf("同花顺龙虎榜请求页 %d 超出总页数 %d", page, pages)
	}
	startIndex := (page - 1) * pageSize
	endIndex := min(startIndex+pageSize, total)
	if startIndex >= len(uniqueStockItems) {
		addHithinkFieldIssue(ctx, nil, "pagination", "stock_items", "page_rows_missing", "rows available for requested page", "missing", fmt.Sprintf("start=%d returned=%d", startIndex, len(uniqueStockItems)), "同花顺龙虎榜请求页没有对应返回行")
		return nil, fmt.Errorf("同花顺龙虎榜请求页 %d 超出了当前返回数据", page)
	}
	snapshot.HasMore = page < pages
	snapshot.HasData = true
	seenDragonTigerSymbols := make(map[string]struct{}, endIndex-startIndex)
	for index, row := range uniqueStockItems[startIndex:endIndex] {
		rowIndex := startIndex + index
		rawSymbol := hithinkFieldString(row, "thscode")
		symbol, symbolErr := hithinkDomesticSymbol(rawSymbol)
		if symbolErr != nil {
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "invalid_identity", "valid A-share security code", "string", rawSymbol, "同花顺龙虎榜证券代码无效")
			return nil, fmt.Errorf("同花顺龙虎榜第 %d 行证券代码无效: %w", startIndex+index, symbolErr)
		}
		code := hithinkFieldString(row, "ticker")
		if code == "" {
			code = strings.Split(symbol, ".")[0]
		}
		if code != strings.Split(symbol, ".")[0] {
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "ticker/thscode", "identity_mismatch", "ticker matches thscode code", "string", code+"/"+rawSymbol, "同花顺龙虎榜 ticker 与 thscode 不一致")
			return nil, fmt.Errorf("同花顺龙虎榜第 %d 行代码不匹配", startIndex+index)
		}
		if _, exists := seenDragonTigerSymbols[symbol]; exists {
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_dragon_tiger_symbol_dropped")
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "duplicate_identity", "unique dragon-tiger symbol per page", "string", rawSymbol, "同花顺龙虎榜当前页返回重复证券记录")
			continue
		}
		seenDragonTigerSymbols[symbol] = struct{}{}
		name := hithinkFieldString(row, "name")
		if name == "" {
			addHithinkFieldIssue(ctx, &rowIndex, "name", "name", "missing_value", "non-empty security name", "string", "", "同花顺龙虎榜证券名称缺失")
			return nil, fmt.Errorf("同花顺龙虎榜第 %d 行缺少证券名称", startIndex+index)
		}
		change := hithinkFieldNumber(row, "change")
		if change == nil {
			addHithinkFieldIssue(ctx, &rowIndex, "change_percent", "change", "missing_or_invalid_value", "finite percentage value", "number", fmt.Sprint(row["change"]), "同花顺龙虎榜涨跌幅缺失或非法")
		}
		buy := hithinkFieldNumber(row, "buy_value")
		sell := hithinkFieldNumber(row, "sell_value")
		net := hithinkFieldNumber(row, "net_value")
		netRate := hithinkFieldNumber(row, "net_rate")
		orgNet := hithinkFieldNumber(row, "org_net_value")
		hotNet := hithinkFieldNumber(row, "hot_money_net_value")
		hotRank := hithinkFieldInteger(row, "hot_rank")
		rangeDays := hithinkFieldInteger(row, "range_days")
		if buy != nil && *buy < 0 || sell != nil && *sell < 0 {
			addHithinkFieldIssue(ctx, &rowIndex, "buy_sell_amount", "buy_value/sell_value", "negative_amount", "non-negative buy and sell amounts", "number", fmt.Sprintf("buy=%v sell=%v", buy, sell), "同花顺龙虎榜买入或卖出金额为负")
			return nil, fmt.Errorf("同花顺龙虎榜第 %d 行买入/卖出金额不能为负", startIndex+index)
		}
		var concepts []string
		if rawConcepts, ok := row["concept_list"]; ok && len(rawConcepts) > 0 {
			_ = json.Unmarshal(rawConcepts, &concepts)
		}
		itemReasons := []string{"provider_amount_unit_not_explicitly_documented"}
		if data.Timestamp == nil || *data.Timestamp <= 0 {
			itemReasons = append(itemReasons, "provider_snapshot_timestamp_missing_or_invalid")
		}
		item := model.DragonTigerItem{
			Symbol: symbol, Code: code, Name: name, TradeDate: responseDate,
			ChangePercent: change, Reason: hithinkFieldString(row, "limit_reason"),
			ProviderBuyValue: buy, ProviderSellValue: sell, ProviderNetValue: net, ProviderNetRate: netRate,
			ProviderOrgNetValue: orgNet, ProviderHotMoneyNetValue: hotNet, ProviderAmountUnit: "provider_defined",
			HotRank: hotRank, RangeDays: rangeDays, Concepts: concepts,
			Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
			QualityStatus: model.QualityDegraded, QualityReasons: itemReasons,
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	snapshot.Returned = len(snapshot.Items)
	return snapshot, nil
}

func hithinkFieldString(row map[string]json.RawMessage, key string) string {
	var value string
	if json.Unmarshal(row[key], &value) == nil {
		return strings.TrimSpace(value)
	}
	return ""
}

// hithinkValuationMetricInputInvalid 区分源端未提供值与提供了不可解析的值。
// 空字段、JSON null 和空字符串表示缺失；其他无法解析的内容表示源端值无效。
func hithinkValuationMetricInputInvalid(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false
	}
	var textValue string
	if json.Unmarshal(raw, &textValue) == nil {
		return strings.TrimSpace(textValue) != "" && !hithinkParseableFiniteNumber(textValue)
	}
	return !hithinkParseableFiniteNumber(trimmed)
}

func hithinkParseableFiniteNumber(value string) bool {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return err == nil && hithinkFinite(number)
}

func hithinkFieldNumber(row map[string]json.RawMessage, key string) *float64 {
	value, ok := hithinkParseFundamentalValue(row[key])
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

func hithinkFieldInteger(row map[string]json.RawMessage, key string) *int {
	value := hithinkFieldNumber(row, key)
	if value == nil || math.Trunc(*value) != *value || *value < 0 || *value > 1000000 {
		return nil
	}
	result := int(*value)
	return &result
}

func hithinkIndexSymbol(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	parts := strings.Split(value, ".")
	if len(parts) != 2 || (parts[1] != "TI" && parts[1] != "SH" && parts[1] != "SZ") || len(parts[0]) != 6 {
		return "", fmt.Errorf("同花顺指数代码必须是六位代码加 .TI/.SH/.SZ 后缀，收到 %q", raw)
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("同花顺指数代码必须是六位数字，收到 %q", raw)
		}
	}
	return value, nil
}

func hithinkProviderTime(timestamp *int64, now time.Time) *time.Time {
	if timestamp == nil || *timestamp <= 0 {
		return nil
	}
	value := time.UnixMilli(*timestamp).UTC()
	if value.After(now.Add(5*time.Minute)) || value.Before(now.AddDate(-10, 0, 0)) {
		return nil
	}
	return &value
}

// FetchIndexCatalog retrieves one complete, non-paginated category from the THS index/board catalog.
func (p *Hithink) FetchIndexCatalog(ctx context.Context, rawTag string) (*model.IndexCatalogSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺指数/板块目录需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	tag := strings.ToLower(strings.TrimSpace(rawTag))
	if tag == "" {
		tag = "cn_concept"
	}
	switch tag {
	case "cn_concept", "region", "tszs", "industry":
	default:
		return nil, fmt.Errorf("不支持的同花顺指数目录类别 %q；可选 cn_concept/region/tszs/industry", rawTag)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{"tag": []string{tag}}
	raw, err := p.get(ctx, "/api/a-share-index/catalog/ths-index-list", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺指数/板块目录请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			THSCode string `json:"thscode"`
			Name    string `json:"name"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺指数/板块目录失败: %w", err)
	}
	if len(data.Item) == 0 {
		addHithinkFieldIssue(ctx, nil, "catalog_items", "item", "empty_result", "at least one index catalog item", "empty", "0 rows", "同花顺指数/板块目录返回空列表")
		return nil, fmt.Errorf("同花顺指数/板块目录 %s 返回空列表", tag)
	}
	if len(data.Item) > 30000 {
		addHithinkFieldIssue(ctx, nil, "catalog_items", "item", "result_limit_exceeded", "at most 30000 catalog items", "row_count", strconv.Itoa(len(data.Item)), "同花顺指数/板块目录超过本地安全行数上限")
		return nil, fmt.Errorf("同花顺指数/板块目录 %s 超过 30000 项安全上限", tag)
	}
	now := providerNowUTC()
	snapshot := &model.IndexCatalogSnapshot{
		Tag: tag, Items: make([]model.IndexCatalogItem, 0, len(data.Item)),
		ProviderReturned: len(data.Item),
		Source:           p.Name(), SourceVersion: hithinkVersion + "-index-catalog-v1",
		FetchedAt: now, QualityStatus: model.QualityValid,
	}
	if len(data.Item) == 30000 {
		// 正好触及本地安全边界时，无法证明来源没有在更早位置截断。
		snapshot.TotalIsLowerBound = true
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_catalog_response_hits_30000_item_safety_boundary")
		addHithinkFieldIssue(ctx, nil, "catalog_items", "item", "safety_limit_reached", "complete catalog response below 30000 rows", "row_count", "30000", "同花顺指数/板块目录触及本地安全行数边界，结果总数只能视为下界")
	}
	snapshot.ProviderTime = hithinkProviderTime(data.Timestamp, now)
	if snapshot.ProviderTime == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_catalog_timestamp_missing_or_invalid")
		preview := "missing"
		if data.Timestamp != nil {
			preview = strconv.FormatInt(*data.Timestamp, 10)
		}
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider snapshot timestamp in milliseconds", "missing_or_invalid", preview, "同花顺指数/板块目录源端快照时间缺失或非法")
	}
	seen := make(map[string]struct{}, len(data.Item))
	for index, row := range data.Item {
		symbol, symbolErr := hithinkIndexSymbol(row.THSCode)
		name := strings.TrimSpace(row.Name)
		if symbolErr != nil || name == "" {
			if symbolErr != nil {
				addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "invalid_symbol", "valid THS index symbol with exchange suffix", "string", row.THSCode, "同花顺指数/板块目录代码无效")
			}
			if name == "" {
				addHithinkFieldIssue(ctx, &index, "name", "name", "missing_value", "non-empty index name", "string", "", "同花顺指数/板块目录名称缺失")
			}
			return nil, fmt.Errorf("同花顺指数/板块目录第 %d 项缺少有效代码或名称", index)
		}
		if _, exists := seen[symbol]; exists {
			snapshot.ExcludedRows++
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_catalog_symbol_dropped")
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "duplicate_identity", "unique catalog symbol", "string", row.THSCode, "同花顺指数/板块目录返回重复代码")
			continue
		}
		seen[symbol] = struct{}{}
		snapshot.Items = append(snapshot.Items, model.IndexCatalogItem{Symbol: symbol, Name: name, Tag: tag})
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		addHithinkFieldIssue(ctx, nil, "catalog_items", "item", "no_usable_rows", "at least one valid index catalog item", "empty", "0 usable rows", "同花顺指数/板块目录没有可用记录")
		return nil, fmt.Errorf("同花顺指数/板块目录 %s 没有可用记录", tag)
	}
	return snapshot, nil
}

// FetchIndexConstituents returns current membership only; the THS endpoint does not provide historical membership changes.
func (p *Hithink) FetchIndexConstituents(ctx context.Context, rawIndexSymbol string) (*model.IndexConstituentSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺指数/板块成分股需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	indexSymbol, err := hithinkIndexSymbol(rawIndexSymbol)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{"thscode": []string{indexSymbol}}
	raw, err := p.get(ctx, "/api/a-share-index/constituents/ths-stock-list", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺指数/板块 %s 成分股请求失败: %w", indexSymbol, err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			THSCode string `json:"thscode"`
			Ticker  string `json:"ticker"`
			Name    string `json:"name"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺成分股失败: %w", err)
	}
	if len(data.Item) > 10000 {
		return nil, errors.New("同花顺成分股返回超过 10000 项安全上限")
	}
	now := providerNowUTC()
	snapshot := &model.IndexConstituentSnapshot{
		IndexSymbol: indexSymbol, Items: make([]model.IndexConstituent, 0, len(data.Item)),
		ProviderReturned: len(data.Item),
		Source:           p.Name(), SourceVersion: hithinkVersion + "-index-constituents-v1",
		FetchedAt: now, QualityStatus: model.QualityValid,
	}
	snapshot.ProviderTime = hithinkProviderTime(data.Timestamp, now)
	if snapshot.ProviderTime == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_constituents_timestamp_missing_or_invalid")
	}
	if snapshot.ProviderTime == nil {
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider snapshot timestamp", "number", "", "同花顺指数成分股快照时间缺失或非法")
	}
	seen := make(map[string]struct{}, len(data.Item))
	for index, row := range data.Item {
		symbol, symbolErr := hithinkDomesticSymbol(row.THSCode)
		code := strings.TrimSpace(row.Ticker)
		name := strings.TrimSpace(row.Name)
		if symbolErr != nil || name == "" {
			return nil, fmt.Errorf("同花顺成分股第 %d 项缺少有效股票代码或名称", index)
		}
		if code == "" {
			code = strings.Split(symbol, ".")[0]
		}
		if code != strings.Split(symbol, ".")[0] {
			return nil, fmt.Errorf("同花顺成分股第 %d 项 ticker 与 thscode 不一致", index)
		}
		if _, duplicate := seen[symbol]; duplicate {
			snapshot.ExcludedCount++
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "duplicate_constituent_symbol_dropped")
			addHithinkFieldIssue(ctx, &index, "symbol", "thscode", "duplicate_identity", "unique constituent symbol", "string", row.THSCode, "同花顺指数成分股返回重复证券代码")
			continue
		}
		seen[symbol] = struct{}{}
		snapshot.Items = append(snapshot.Items, model.IndexConstituent{Symbol: symbol, Code: code, Name: name})
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_returned_empty_constituents_cannot_distinguish_empty_index_from_unavailable_data")
	}
	return snapshot, nil
}

// FetchIndexDailyBars reads the THS index/board daily history. Index series has no adjustment semantics.
func (p *Hithink) FetchIndexDailyBars(ctx context.Context, rawIndexSymbol, startDate, endDate string) (*model.IndexDailyBarsSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺指数/板块历史 K 线需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	indexSymbol, err := hithinkIndexSymbol(rawIndexSymbol)
	if err != nil {
		return nil, err
	}
	startText, endText := strings.TrimSpace(startDate), strings.TrimSpace(endDate)
	start, err := time.Parse("2006-01-02", startText)
	if err != nil || start.Format("2006-01-02") != startText {
		return nil, fmt.Errorf("无效的同花顺指数日 K 起始日期 %q", startDate)
	}
	end, err := time.Parse("2006-01-02", endText)
	if err != nil || end.Format("2006-01-02") != endText {
		return nil, fmt.Errorf("无效的同花顺指数日 K 结束日期 %q", endDate)
	}
	if start.After(end) {
		return nil, errors.New("同花顺指数日 K 起始日期不能晚于结束日期")
	}
	if end.After(start.AddDate(10, 0, 0)) {
		return nil, errors.New("同花顺指数日 K 单次查询范围不能超过 10 年")
	}
	loc := providerMarketLocation()
	if endText > providerNowUTC().In(loc).Format("2006-01-02") {
		return nil, errors.New("同花顺指数日 K 结束日期不能晚于今日")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	startMS := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc).UnixMilli()
	endMS := time.Date(end.Year(), end.Month(), end.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), loc).UnixMilli()
	query := url.Values{
		"thscode":  []string{indexSymbol},
		"interval": []string{"1d"},
		"start":    []string{strconv.FormatInt(startMS, 10)},
		"end":      []string{strconv.FormatInt(endMS, 10)},
	}
	raw, err := p.get(ctx, "/api/a-share-index/prices/historical", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺指数/板块 %s 历史 K 线请求失败: %w", indexSymbol, err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			DateMS     *int64   `json:"date_ms"`
			OpenPrice  *float64 `json:"open_price"`
			HighPrice  *float64 `json:"high_price"`
			LowPrice   *float64 `json:"low_price"`
			ClosePrice *float64 `json:"close_price"`
			Volume     *float64 `json:"volume"`
			Turnover   *float64 `json:"turnover"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺指数/板块历史 K 线失败: %w", err)
	}
	if len(data.Item) > 4000 {
		return nil, errors.New("同花顺指数历史 K 线超过 4000 行安全上限")
	}
	now := providerNowUTC()
	sourceVersion := hithinkVersion + "-index-daily-bars-v1"
	snapshot := &model.IndexDailyBarsSnapshot{
		IndexSymbol: indexSymbol, StartDate: startText, EndDate: endText,
		Items:  make([]model.IndexDailyBar, 0, len(data.Item)),
		Source: p.Name(), SourceVersion: sourceVersion,
		FetchedAt: now, QualityStatus: model.QualityValid,
	}
	snapshot.ProviderTime = hithinkProviderTime(data.Timestamp, now)
	if snapshot.ProviderTime == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_index_history_timestamp_missing_or_invalid")
	}
	if snapshot.ProviderTime == nil {
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value", "valid provider snapshot timestamp", "number", "", "同花顺指数历史 K 线快照时间缺失或非法")
	}
	seen := make(map[string]struct{}, len(data.Item))
	for index, row := range data.Item {
		if row.DateMS == nil || row.OpenPrice == nil || row.HighPrice == nil || row.LowPrice == nil || row.ClosePrice == nil {
			return nil, fmt.Errorf("同花顺指数日 K 第 %d 项缺少日期或 OHLC", index)
		}
		date := time.UnixMilli(*row.DateMS).In(loc).Format("2006-01-02")
		if date < startText || date > endText {
			return nil, fmt.Errorf("同花顺指数日 K 日期 %s 超出请求区间", date)
		}
		if _, duplicate := seen[date]; duplicate {
			return nil, fmt.Errorf("同花顺指数日 K 返回重复日期 %s", date)
		}
		seen[date] = struct{}{}
		open, high, low, closeValue := *row.OpenPrice, *row.HighPrice, *row.LowPrice, *row.ClosePrice
		if !hithinkPositiveFinite(open) || !hithinkPositiveFinite(high) || !hithinkPositiveFinite(low) || !hithinkPositiveFinite(closeValue) ||
			low > high || open < low || open > high || closeValue < low || closeValue > high {
			return nil, fmt.Errorf("同花顺指数日 K %s 的 OHLC 不满足数据契约", date)
		}
		bar := model.IndexDailyBar{
			IndexSymbol: indexSymbol, TradeDate: date,
			Open: open, High: high, Low: low, Close: closeValue,
			VolumeUnit: "unknown", AmountUnit: "unknown",
			Source: p.Name(), SourceVersion: sourceVersion, ProviderTime: snapshot.ProviderTime,
			FetchedAt: now, QualityStatus: model.QualityValid,
		}
		if volume, ok := hithinkNonNegativeInt64(row.Volume); ok {
			bar.Volume = &volume
			bar.VolumeUnit = "shares"
		} else {
			bar.QualityStatus = model.QualityDegraded
			bar.QualityReasons = append(bar.QualityReasons, "provider_volume_missing_or_invalid")
			addHithinkFieldIssue(ctx, &index, "volume", "volume", "missing_or_invalid_value", "finite non-negative integer volume", "number", fmt.Sprint(row.Volume), "同花顺指数历史 K 线成交量缺失或非法")
		}
		if row.Turnover != nil && hithinkNonNegativeFinite(*row.Turnover) {
			amount := *row.Turnover
			bar.Amount = &amount
			bar.AmountUnit = "provider_defined"
			bar.QualityStatus = model.QualityDegraded
			bar.QualityReasons = append(bar.QualityReasons, "provider_amount_unit_not_verified_as_cny")
		} else {
			bar.QualityStatus = model.QualityDegraded
			bar.QualityReasons = append(bar.QualityReasons, "provider_turnover_missing_or_invalid")
			addHithinkFieldIssue(ctx, &index, "amount", "turnover", "missing_or_invalid_value", "finite non-negative turnover", "number", fmt.Sprint(row.Turnover), "同花顺指数历史 K 线成交额缺失或非法")
		}
		if snapshot.ProviderTime == nil {
			bar.QualityStatus = model.QualityDegraded
			bar.QualityReasons = append(bar.QualityReasons, "provider_index_history_timestamp_missing_or_invalid")
		}
		snapshot.Items = append(snapshot.Items, bar)
	}
	sort.Slice(snapshot.Items, func(i, j int) bool { return snapshot.Items[i].TradeDate < snapshot.Items[j].TradeDate })
	for i := range snapshot.Items {
		if i > 0 && snapshot.Items[i-1].Close > 0 {
			change := (snapshot.Items[i].Close - snapshot.Items[i-1].Close) / snapshot.Items[i-1].Close * 100
			snapshot.Items[i].ChangePercent = &change
		}
		if snapshot.Items[i].QualityStatus == model.QualityDegraded {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_index_bars_have_missing_values")
		}
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_returned_no_index_bars_for_requested_range")
	}
	return snapshot, nil
}

func (p *Hithink) FetchValuations(ctx context.Context, rawSymbols []string) (*model.ValuationSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺估值接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	if len(rawSymbols) == 0 || len(rawSymbols) > 100 {
		return nil, errors.New("同花顺估值接口每次需要 1..100 个 A 股证券代码")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	symbols := make([]string, 0, len(rawSymbols))
	seen := make(map[string]struct{}, len(rawSymbols))
	for _, rawSymbol := range rawSymbols {
		symbol, err := hithinkDomesticSymbol(rawSymbol)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[symbol]; duplicate {
			continue
		}
		seen[symbol] = struct{}{}
		symbols = append(symbols, symbol)
	}
	if len(symbols) == 0 {
		return nil, errors.New("同花顺估值接口没有有效证券代码")
	}
	query := url.Values{}
	query.Set("thscodes", strings.Join(symbols, ","))
	raw, err := p.get(ctx, "/api/a-share/valuations/snapshot", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺批量估值请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp json.RawMessage              `json:"timestamp"`
		Total     *int                         `json:"total"`
		Item      []map[string]json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺批量估值失败: %w", err)
	}
	if data.Total != nil && (*data.Total < 0 || *data.Total != len(data.Item)) {
		addHithinkFieldIssue(ctx, nil, "row_count", "total/item", "provider_count_mismatch",
			"total equals non-negative item count", "number",
			fmt.Sprintf("total=%d items=%d", *data.Total, len(data.Item)),
			"同花顺估值响应 total 与 item 数量不一致")
		return nil, fmt.Errorf("同花顺估值响应 total 与 item 数量不一致: total=%d items=%d", *data.Total, len(data.Item))
	}
	now := providerNowUTC()
	snapshot := &model.ValuationSnapshot{
		RequestedSymbols: append([]string(nil), symbols...),
		Items:            make([]model.ValuationItem, 0, len(data.Item)),
		Source:           p.Name(), SourceVersion: hithinkVersion + "-valuation-snapshot-v1",
		FetchedAt: now, QualityStatus: model.QualityValid,
	}
	var providerTimestamp int64
	if len(data.Timestamp) > 0 && string(data.Timestamp) != "null" &&
		json.Unmarshal(data.Timestamp, &providerTimestamp) == nil && providerTimestamp > 0 {
		timestamp := time.UnixMilli(providerTimestamp).UTC()
		if !timestamp.After(now.Add(time.Minute)) && !timestamp.Before(now.AddDate(-10, 0, 0)) {
			snapshot.ProviderTimestamp = &timestamp
		}
	}
	if snapshot.ProviderTimestamp == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = append(snapshot.QualityReasons, "provider_valuation_timestamp_missing_or_invalid")
		code, actualType, timestampPreview := "invalid_timestamp", providerJSONValueType(data.Timestamp), strings.TrimSpace(string(data.Timestamp))
		if len(data.Timestamp) == 0 || string(data.Timestamp) == "null" {
			code = "missing_value"
			if len(data.Timestamp) == 0 {
				actualType = "missing"
			}
		} else {
			var timestampString string
			if json.Unmarshal(data.Timestamp, &timestampString) == nil {
				timestampPreview = timestampString
			}
		}
		addProviderFieldParseIssue(ctx, "", "provider_timestamp", "timestamp", code,
			"positive integer epoch-millisecond timestamp", actualType, timestampPreview, -1)
	}
	// 同花顺估值响应未提供独立报告日期字段。ProviderTimestamp 仅表示
	// 五项估值中最新有效时间，不能据此伪造 ProviderReportDate。
	snapshot.QualityStatus = model.QualityDegraded
	snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_valuation_report_date_not_exposed")
	requested := make(map[string]struct{}, len(symbols))
	for _, symbol := range symbols {
		requested[symbol] = struct{}{}
	}
	bySymbol := make(map[string]model.ValuationItem, len(data.Item))
	for rowIndex, row := range data.Item {
		rawSymbol := hithinkFieldString(row, "thscode")
		symbol, symbolErr := hithinkDomesticSymbol(rawSymbol)
		if symbolErr != nil {
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "invalid_symbol",
				"valid A-share symbol with exchange", "string", rawSymbol, "同花顺估值响应证券代码无效")
			return nil, fmt.Errorf("同花顺估值第 %d 行证券代码无效: %w", rowIndex, symbolErr)
		}
		if _, ok := requested[symbol]; !ok {
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "unrequested_identity",
				"one of requested symbols", "string", rawSymbol, "同花顺估值响应包含未请求证券")
			return nil, fmt.Errorf("同花顺估值响应包含未请求代码 %s", symbol)
		}
		if _, duplicate := bySymbol[symbol]; duplicate {
			addHithinkFieldIssue(ctx, &rowIndex, "symbol", "thscode", "duplicate_identity",
				"unique requested symbol", "string", rawSymbol, "同花顺估值响应包含重复证券记录")
			return nil, fmt.Errorf("同花顺估值响应包含重复代码 %s", symbol)
		}
		code := hithinkFieldString(row, "ticker")
		if code == "" {
			code = strings.Split(symbol, ".")[0]
		}
		if code != strings.Split(symbol, ".")[0] {
			addHithinkFieldIssue(ctx, &rowIndex, "code", "ticker", "symbol_code_mismatch",
				strings.Split(symbol, ".")[0], "string", code, "同花顺估值 ticker 与 thscode 不一致")
			return nil, fmt.Errorf("同花顺估值第 %d 行 ticker 与 thscode 不一致", rowIndex)
		}
		name := hithinkFieldString(row, "name")
		itemReasons := make([]string, 0, 2)
		if name == "" {
			itemReasons = append(itemReasons, "provider_stock_name_missing")
			addHithinkFieldIssue(ctx, &rowIndex, "name", "name", "missing_value", "non-empty stock name", "string", "", "同花顺估值证券名称缺失")
		}
		var pet, pem, pbm, pst, pcft *float64
		metricIssue := false
		metricFields := []struct {
			key   string
			value **float64
		}{
			{key: "pe_ttm", value: &pet},
			{key: "pe_mrq", value: &pem},
			{key: "pb_mrq", value: &pbm},
			{key: "ps_ttm", value: &pst},
			{key: "pcf_ttm", value: &pcft},
		}
		for _, field := range metricFields {
			rawValue := row[field.key]
			*field.value = hithinkFieldNumber(row, field.key)
			if *field.value == nil {
				metricIssue = true
				code, reason := "missing_value", "valuation_metric_missing:"+field.key
				if hithinkValuationMetricInputInvalid(rawValue) {
					code, reason = "invalid_number", "valuation_metric_invalid:"+field.key
				}
				actualType := providerJSONValueType(rawValue)
				addProviderFieldParseIssue(ctx, symbol, field.key, field.key, code,
					"finite number or numeric string", actualType, string(rawValue), rowIndex)
				itemReasons = append(itemReasons, reason)
			}
		}
		if metricIssue {
			itemReasons = append(itemReasons, "one_or_more_valuation_metrics_missing_or_invalid")
		}
		itemQuality := model.QualityValid
		if len(itemReasons) > 0 {
			itemQuality = model.QualityDegraded
			snapshot.QualityStatus = model.QualityDegraded
		}
		bySymbol[symbol] = model.ValuationItem{
			Symbol: symbol, Code: code, Name: name,
			PETTM: pet, PEMRQ: pem, PBMRQ: pbm, PSTTM: pst, PCFTTM: pcft,
			Source: p.Name(), SourceVersion: snapshot.SourceVersion, FetchedAt: now,
			QualityStatus: itemQuality, QualityReasons: itemReasons,
		}
	}
	for _, symbol := range symbols {
		item, ok := bySymbol[symbol]
		if !ok {
			snapshot.MissingSymbols = append(snapshot.MissingSymbols, symbol)
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "one_or_more_requested_symbols_missing_from_provider_response")
			addHithinkSymbolFieldIssue(ctx, symbol, "symbol", "thscode", "missing_requested_row", "provider response row for requested symbol", "missing", "", "同花顺估值响应缺少已请求证券")
			continue
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	snapshot.Total = len(snapshot.Items)
	if snapshot.Total == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_returned_no_valuation_rows")
	}
	if data.Total == nil {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_total_missing")
		addHithinkFieldIssue(ctx, nil, "total", "total", "missing_value", "provider returned item count", "missing", "", "同花顺估值响应缺少 total 计数字段")
	}
	return snapshot, nil
}

func (p *Hithink) FetchQuote(ctx context.Context, rawSymbol string) (*model.Quote, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺行情接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	symbol, err := hithinkDomesticSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	q := url.Values{}
	q.Set("thscodes", symbol)
	raw, err := p.get(ctx, "/api/a-share/prices/snapshot", q)
	if err != nil {
		return nil, fmt.Errorf("同花顺行情请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		Timestamp json.RawMessage `json:"timestamp"`
		Item      []struct {
			THSCode   string          `json:"thscode"`
			Name      string          `json:"name"`
			Last      json.RawMessage `json:"last_price"`
			Change    json.RawMessage `json:"price_change"`
			ChangePct json.RawMessage `json:"price_change_ratio_pct"`
			Open      json.RawMessage `json:"open_price"`
			High      json.RawMessage `json:"high_price"`
			Low       json.RawMessage `json:"low_price"`
			Prev      json.RawMessage `json:"prev_price"`
			Volume    json.RawMessage `json:"volume"`
			Amount    json.RawMessage `json:"turnover"`
		} `json:"item"`
	}
	if err = json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺行情数据失败: %w", err)
	}
	var item *struct {
		THSCode   string          `json:"thscode"`
		Name      string          `json:"name"`
		Last      json.RawMessage `json:"last_price"`
		Change    json.RawMessage `json:"price_change"`
		ChangePct json.RawMessage `json:"price_change_ratio_pct"`
		Open      json.RawMessage `json:"open_price"`
		High      json.RawMessage `json:"high_price"`
		Low       json.RawMessage `json:"low_price"`
		Prev      json.RawMessage `json:"prev_price"`
		Volume    json.RawMessage `json:"volume"`
		Amount    json.RawMessage `json:"turnover"`
	}
	for i := range data.Item {
		if !strings.EqualFold(strings.TrimSpace(data.Item[i].THSCode), symbol) {
			continue
		}
		if item != nil {
			addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "thscode", "duplicate_identity", "exactly one requested security", "string", symbol, "同花顺行情响应包含重复请求证券", validation.SeverityError)
			return nil, fmt.Errorf("同花顺行情响应包含重复请求证券 %s", symbol)
		}
		item = &data.Item[i]
	}
	if item == nil {
		code, actual := "missing_quote", "empty"
		if len(data.Item) > 0 {
			code, actual = "identity_mismatch", "no row matched "+symbol
		}
		addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "thscode", code, symbol, "string", actual, "同花顺行情响应未包含请求证券", validation.SeverityError)
		return nil, fmt.Errorf("同花顺行情响应未包含请求证券 %s", symbol)
	}
	fields := []struct {
		name, provider string
		raw            json.RawMessage
		required       bool
	}{
		{"current_price", "last_price", item.Last, true}, {"prev_close", "prev_price", item.Prev, true}, {"open", "open_price", item.Open, true}, {"high", "high_price", item.High, true}, {"low", "low_price", item.Low, true},
		{"change", "price_change", item.Change, false}, {"change_percent", "price_change_ratio_pct", item.ChangePct, false}, {"volume", "volume", item.Volume, false}, {"amount", "turnover", item.Amount, false},
	}
	values := map[string]*float64{}
	parseErrors := []error{}
	for _, f := range fields {
		v, e := parseProviderQuoteNumber(ctx, p.Name(), f.provider, f.name, f.raw, len(f.raw) > 0, f.required)
		values[f.name] = v
		if e != nil {
			parseErrors = append(parseErrors, e)
		}
	}
	if len(parseErrors) > 0 {
		return nil, fmt.Errorf("同花顺行情字段解析失败: %w", errors.Join(parseErrors...))
	}
	price, prev, open, high, low := values["current_price"], values["prev_close"], values["open"], values["high"], values["low"]
	for _, f := range []struct {
		name string
		v    *float64
	}{{"current_price", price}, {"prev_close", prev}, {"open", open}, {"high", high}, {"low", low}} {
		if f.v == nil || !hithinkPositiveFinite(*f.v) {
			addProviderQuoteIssue(ctx, validation.StageValidate, f.name, f.name, "invalid_price", "finite positive price", "number", "", "同花顺行情价格必须为正有限数值", validation.SeverityError)
			return nil, fmt.Errorf("同花顺行情价格字段 %s 无效", f.name)
		}
	}
	if *low > *high || *open < *low || *open > *high || *price < *low || *price > *high {
		addProviderQuoteIssue(ctx, validation.StageValidate, "ohlc", "open/high/low/last_price", "ohlc_invariant_violation", "low <= open/current <= high", "number", "", "同花顺行情 OHLC 区间关系异常", validation.SeverityError)
		return nil, errors.New("同花顺行情 OHLC/价格字段不满足数据契约")
	}
	change := *price - *prev
	changePct := change / *prev * 100
	if v := values["change"]; v != nil && (!hithinkFinite(*v) || math.Abs(*v-change) > hithinkChangeTolerance) {
		addProviderQuoteIssue(ctx, validation.StageValidate, "change", "price_change", "cross_field_mismatch", "last_price - prev_price", "number", fmt.Sprintf("%g", *v), "同花顺行情涨跌额与最新价/昨收价不一致", validation.SeverityError)
		return nil, errors.New("同花顺行情涨跌额与最新价/昨收价不一致")
	}
	if v := values["change_percent"]; v != nil && (!hithinkFinite(*v) || math.Abs(*v-changePct) > hithinkChangePercentTolerancePP) {
		addProviderQuoteIssue(ctx, validation.StageValidate, "change_percent", "price_change_ratio_pct", "cross_field_mismatch", "calculated percentage points", "number", fmt.Sprintf("%g", *v), "同花顺行情涨跌幅与最新价/昨收价不一致", validation.SeverityError)
		return nil, errors.New("同花顺行情涨跌幅与最新价/昨收价不一致")
	}
	now := providerNowUTC()
	var quoteTime *time.Time
	quoteTimeSemantics := ""
	var timestamp int64
	if len(data.Timestamp) > 0 && json.Unmarshal(data.Timestamp, &timestamp) == nil && timestamp > 0 {
		v := time.UnixMilli(timestamp).UTC()
		if !v.After(now.Add(5 * time.Minute)) {
			quoteTime = &v
			quoteTimeSemantics = "provider_snapshot_time"
		}
	}
	quality := model.QualityValid
	reasons := []string{}
	if quoteTime == nil {
		quality = model.QualityDegraded
		reasons = append(reasons, "provider_snapshot_timestamp_missing_or_invalid")
	}
	var volume *int64
	var rawVolume *float64
	if v := values["volume"]; v != nil {
		if n, ok := hithinkNonNegativeInt64(v); ok {
			volume = &n
			copy := *v
			rawVolume = &copy
		} else {
			quality = model.QualityDegraded
			reasons = append(reasons, "volume_missing_or_invalid")
			addProviderQuoteIssue(ctx, validation.StageValidate, "volume", "volume", "invalid_optional_integer", "non-negative integer shares", "number", fmt.Sprintf("%g", *v), "同花顺成交量不是非负整数，已置空并降级", validation.SeverityWarning)
		}
	} else {
		quality = model.QualityDegraded
		reasons = append(reasons, "volume_missing_or_invalid")
	}
	var amount, rawAmount *float64
	amountUnit, rawAmountUnit, rawAmountField := "unknown", "", ""
	if v := values["amount"]; v != nil && hithinkNonNegativeFinite(*v) {
		copy := *v
		amount = &copy
		rawAmount = &copy
		amountUnit, rawAmountUnit, rawAmountField = "CNY", "CNY", "turnover"
	} else {
		quality = model.QualityDegraded
		reasons = append(reasons, "amount_missing_or_invalid")
		if v := values["amount"]; v != nil {
			addProviderQuoteIssue(ctx, validation.StageValidate, "amount", "turnover", "invalid_optional_number", "finite non-negative CNY amount", "number", fmt.Sprintf("%g", *v), "同花顺成交额无效，已置空并降级", validation.SeverityWarning)
		}
	}
	if values["change"] == nil || values["change_percent"] == nil {
		quality = model.QualityDegraded
		reasons = append(reasons, "provider_change_extension_missing_or_invalid")
	}
	name := strings.TrimSpace(item.Name)
	if name == "" {
		quality = model.QualityDegraded
		reasons = append(reasons, "provider_quote_name_missing")
	}
	quote := &model.Quote{Symbol: symbol, Name: name, CurrentPrice: price, Change: &change, ChangePercent: &changePct, Open: open, High: high, Low: low, PrevClose: prev, QuoteTime: quoteTime, QuoteTimeSemantics: quoteTimeSemantics, Volume: volume, Amount: amount, FetchedAt: now, NormalizedAt: now, Source: p.Name(), SourceVersion: hithinkVersion, RawVolume: rawVolume, RawVolumeUnit: "shares", RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: rawAmountField, VolumeUnit: "shares", AmountUnit: amountUnit, AdjustmentBasis: model.AdjustmentNone, QualityStatus: quality, QualityReasons: reasons, NormalizationVer: normalize.Version}
	report, validationErr := normalize.ValidateQuoteWithReport(quote)
	validation.AddContextReport(ctx, report)
	if validationErr != nil {
		return nil, fmt.Errorf("同花顺行情数据契约校验失败: %w", validationErr)
	}
	return quote, nil
}

func (p *Hithink) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺历史 K 线接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	symbol, err := hithinkDomesticSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return nil, fmt.Errorf("无效的同花顺日 K 起始日期 %q", startDate)
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return nil, fmt.Errorf("无效的同花顺日 K 结束日期 %q", endDate)
	}
	if start.After(end) {
		return nil, errors.New("同花顺日 K 起始日期不能晚于结束日期")
	}
	loc := providerMarketLocation()
	if end.Format("2006-01-02") > providerNowUTC().In(loc).Format("2006-01-02") {
		return nil, errors.New("同花顺日 K 结束日期不能晚于 Asia/Shanghai 今日")
	}
	if limit <= 0 {
		limit = 120
	}
	if limit > 2000 {
		return nil, errors.New("同花顺日 K 条数上限为 2000")
	}
	adjust := ""
	switch adjustment {
	case model.AdjustmentNone:
		adjust = "none"
	case model.AdjustmentForward:
		adjust = "forward"
	case model.AdjustmentBackward:
		adjust = "backward"
	default:
		return nil, fmt.Errorf("不支持的同花顺复权口径 %q", adjustment)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	all := make([]model.DailyBar, 0, min(limit, 2000))
	segmentStart := start
	for !segmentStart.After(end) {
		segmentEnd := segmentStart.AddDate(9, 0, 0)
		if segmentEnd.After(end) {
			segmentEnd = end
		}
		segmentBars, err := p.fetchDailySegment(ctx, symbol, segmentStart, segmentEnd, adjust, loc)
		if err != nil {
			return nil, err
		}
		all = append(all, segmentBars...)
		if len(all) > hithinkMaxRowsPerCall {
			hithinkDailyResponseIssue(ctx, "result_limit_exceeded", "daily_bar_result", fmt.Sprintf("at most %d rows", hithinkMaxRowsPerCall), "row_count", strconv.Itoa(len(all)), "同花顺日 K 结果超过单次调用安全行数上限")
			return nil, fmt.Errorf("同花顺日 K 结果超过安全上限 %d 行", hithinkMaxRowsPerCall)
		}
		segmentStart = segmentEnd.AddDate(0, 0, 1)
	}
	if len(all) == 0 {
		hithinkDailyResponseIssue(ctx, "empty_result", "daily_bar_result", "at least one daily K-line row", "empty", "0 rows", "同花顺未返回请求区间的日 K")
		return nil, errors.New("同花顺未返回请求区间的日 K")
	}
	sort.Slice(all, func(i, j int) bool { return all[i].TradeDate < all[j].TradeDate })
	for i := 1; i < len(all); i++ {
		if all[i].TradeDate == all[i-1].TradeDate {
			hithinkDailyResponseIssue(ctx, "duplicate_trade_date", "trade_date", "unique trade date across requested segments", "date", all[i].TradeDate, "同花顺日 K 分段结果包含重复交易日")
			return nil, fmt.Errorf("同花顺返回重复交易日 %s", all[i].TradeDate)
		}
	}
	for i := range all {
		if all[i].ChangePercent == nil && i > 0 && all[i-1].Close > 0 {
			v := (all[i].Close - all[i-1].Close) / all[i-1].Close * 100
			all[i].ChangePercent = &v
		}
		if all[i].ChangePercent == nil {
			all[i].QualityStatus = model.QualityDegraded
			all[i].QualityReasons = append(all[i].QualityReasons, "change_percent_unavailable_for_first_bar")
		}
	}
	return normalizeProviderDailyBarsWithReport(ctx, symbol, start.Format("2006-01-02"), end.Format("2006-01-02"), limit, all, 0)
}

// FetchFundamentals 使用同花顺财务指标端点读取单个报告期的能力指标。
// 官方响应不包含可确认的披露时间，也未为每个指标提供单位说明；因此缺失项不补零，完整性/时间可用性不满足要求时保持 degraded。
func (p *Hithink) FetchFundamentals(ctx context.Context, rawSymbol string, year, quarter int) (*model.FundamentalsSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺财务指标接口需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	symbol, err := hithinkDomesticSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	nowYear := providerNowUTC().Year()
	if year < 2000 || year > nowYear {
		return nil, fmt.Errorf("同花顺财务指标年份必须在 2000..%d", nowYear)
	}
	if quarter < 1 || quarter > 4 {
		return nil, errors.New("同花顺财务指标季度必须为 1..4")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	report := fmt.Sprintf("%d-%d", year, quarter)
	query := url.Values{}
	query.Set("thscode", symbol)
	query.Set("report", report)
	raw, err := p.get(ctx, "/api/a-share/financials/indicators", query)
	if err != nil {
		return nil, fmt.Errorf("同花顺财务指标请求失败: %w", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return nil, err
	}
	var data struct {
		THSCode   string `json:"thscode"`
		Report    string `json:"report"`
		Abilities []struct {
			Ability    string `json:"ability"`
			Indicators []struct {
				IndexID json.RawMessage `json:"index_id"`
				Value   json.RawMessage `json:"value"`
			} `json:"indicators"`
		} `json:"abilities"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return nil, fmt.Errorf("解析同花顺财务指标失败: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(data.THSCode), symbol) {
		addHithinkSymbolFieldIssue(ctx, symbol, "symbol", "thscode", "symbol_mismatch",
			"requested symbol "+symbol, "string", data.THSCode, "同花顺财务响应证券代码与请求不匹配")
		return nil, fmt.Errorf("同花顺财务响应证券代码不匹配: requested=%s returned=%q", symbol, data.THSCode)
	}
	if strings.TrimSpace(data.Report) != report {
		addHithinkFieldIssue(ctx, nil, "report_period", "report", "report_period_mismatch",
			report, "string", data.Report, "同花顺财务响应报告期与请求不匹配")
		return nil, fmt.Errorf("同花顺财务响应报告期不匹配: requested=%s returned=%q", report, data.Report)
	}

	reportDate := time.Date(year, time.Month(quarter*3+1), 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	snapshot := &model.FundamentalsSnapshot{
		Symbol: symbol, Year: year, Quarter: quarter,
		Sections: make([]model.FundamentalSection, 0, len(data.Abilities)),
		Source:   p.Name(), SourceVersion: hithinkVersion,
		FetchedAt: providerNowUTC(), QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"publication_date_not_exposed_by_provider", "indicator_units_not_exposed_by_provider"},
	}
	standardCategories := []string{"profitability", "operating", "growth", "solvency", "cash_flow", "dupont"}
	standardCategorySet := make(map[string]struct{}, len(standardCategories))
	for _, category := range standardCategories {
		standardCategorySet[category] = struct{}{}
	}
	seenCategories := make(map[string]struct{}, len(data.Abilities))
	for abilityIndex, ability := range data.Abilities {
		category := hithinkFundamentalCategory(ability.Ability)
		if _, allowed := standardCategorySet[category]; !allowed {
			addHithinkFieldIssue(ctx, &abilityIndex, "category", "ability", "unknown_category",
				"one of supported financial ability categories", "string", ability.Ability, "同花顺财务指标返回未知能力分区")
			return nil, fmt.Errorf("同花顺财务指标返回未知能力分区 %q", ability.Ability)
		}
		if _, duplicate := seenCategories[category]; duplicate {
			addHithinkFieldIssue(ctx, &abilityIndex, "category", "ability", "duplicate_category",
				"unique financial ability category", "string", ability.Ability, "同花顺财务指标返回重复能力分区")
			return nil, fmt.Errorf("同花顺财务指标返回重复能力分区 %q", category)
		}
		seenCategories[category] = struct{}{}
		section := model.FundamentalSection{
			Category: category, ReportDate: reportDate,
			Metrics:        make([]model.FundamentalMetric, 0, len(ability.Indicators)),
			QualityStatus:  model.QualityDegraded,
			QualityReasons: []string{"publication_date_not_exposed_by_provider", "metric_unit_not_exposed_by_provider"},
		}
		invalidValueCount := 0
		seenIndexIDs := make(map[string]struct{}, len(ability.Indicators))
		for rowIndex, item := range ability.Indicators {
			var indexID string
			if err := json.Unmarshal(item.IndexID, &indexID); err != nil || strings.TrimSpace(indexID) == "" {
				invalidValueCount++
				code := "invalid_field"
				if len(item.IndexID) == 0 || strings.TrimSpace(string(item.IndexID)) == "" || strings.TrimSpace(string(item.IndexID)) == "null" {
					code = "missing_field"
				}
				addProviderFieldParseIssue(ctx, symbol, "metric_key", "index_id", code, "non-empty string", providerJSONValueType(item.IndexID), string(item.IndexID), rowIndex)
				continue
			}
			indexID = strings.TrimSpace(indexID)
			normalizedIndexID := strings.ToLower(indexID)
			if _, duplicate := seenIndexIDs[normalizedIndexID]; duplicate {
				addHithinkFieldIssue(ctx, &rowIndex, "metric_key", "index_id", "duplicate_metric_identity",
					"unique index_id within ability category", "string", indexID, "同花顺财务指标分区返回重复指标 ID")
				return nil, fmt.Errorf("同花顺财务指标返回重复指标 ID %q（分区 %s）", indexID, category)
			}
			seenIndexIDs[normalizedIndexID] = struct{}{}
			value, ok := hithinkParseFundamentalValue(item.Value)
			if !ok {
				invalidValueCount++
				code := "invalid_number"
				actualType := providerJSONValueType(item.Value)
				if actualType == "missing" || actualType == "null" || (actualType == "string" && strings.TrimSpace(strings.Trim(string(item.Value), "\"")) == "") {
					code = "missing_value"
				}
				addProviderFieldParseIssue(ctx, symbol, indexID, "value", code, "finite number or numeric string", actualType, string(item.Value), rowIndex)
				continue
			}
			section.Metrics = append(section.Metrics, model.FundamentalMetric{
				Key: indexID, Name: indexID, Value: value,
				Unit: "provider_defined", SourceField: indexID,
			})
		}
		section.HasData = len(section.Metrics) > 0
		if invalidValueCount > 0 {
			section.QualityReasons = append(section.QualityReasons, "one_or_more_metrics_missing_or_invalid")
		}
		if !section.HasData {
			section.QualityReasons = append(section.QualityReasons, "no_numeric_metrics_available")
		} else {
			snapshot.HasData = true
		}
		snapshot.Sections = append(snapshot.Sections, section)
	}
	// 同花顺可能省略暂时无数据的标准能力分区；显式补为 unknown，避免整份快照被拒绝，也不伪造零值。
	for _, category := range standardCategories {
		if _, exists := seenCategories[category]; exists {
			continue
		}
		seenCategories[category] = struct{}{}
		snapshot.Sections = append(snapshot.Sections, model.FundamentalSection{
			Category: category, ReportDate: reportDate,
			Metrics: []model.FundamentalMetric{}, HasData: false,
			QualityStatus:  model.QualityUnknown,
			QualityReasons: []string{"provider_fundamental_ability_not_returned"},
		})
		snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, "provider_fundamental_ability_missing:"+category)
	}
	// 报表接口按年度/季度返回多期数据，按报告期末精确匹配，不把相邻期间误当作目标季度。
	statementRequests := []struct {
		path     string
		category string
	}{
		{path: "/api/a-share/financials/income-statements", category: "income_statement"},
		{path: "/api/a-share/financials/balance-sheets", category: "balance_sheet"},
		{path: "/api/a-share/financials/cash-flow-statements", category: "cash_flow_statement"},
	}
	for _, request := range statementRequests {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		section, statementErr := p.fetchFinancialStatementSection(ctx, symbol, year, quarter, reportDate, request.path, request.category)
		if statementErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			snapshot.QualityReasons = appendUniqueHithinkReason(snapshot.QualityReasons, request.category+"_provider_unavailable")
			section = model.FundamentalSection{
				Category: request.category, ReportDate: reportDate,
				Metrics: []model.FundamentalMetric{}, QualityStatus: model.QualityDegraded,
				QualityReasons: []string{"provider_statement_unavailable_or_target_period_missing"},
			}
		}
		if section.HasData {
			snapshot.HasData = true
		}
		snapshot.Sections = append(snapshot.Sections, section)
	}
	if !snapshot.HasData {
		snapshot.QualityReasons = append(snapshot.QualityReasons, "no_numeric_metrics_for_requested_report")
	}
	return snapshot, nil
}

func hithinkParseFundamentalValue(raw json.RawMessage) (float64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	var textValue string
	if json.Unmarshal(raw, &textValue) == nil {
		textValue = strings.TrimSpace(textValue)
		if textValue == "" {
			return 0, false
		}
		value, err := strconv.ParseFloat(textValue, 64)
		return value, err == nil && hithinkFinite(value)
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	return value, err == nil && hithinkFinite(value)
}

func hithinkFundamentalCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "growth":
		return "growth"
	case "profitability":
		return "profitability"
	case "solvency":
		return "solvency"
	case "operation":
		return "operating"
	case "cash-flow":
		return "cash_flow"
	default:
		value := strings.ToLower(strings.TrimSpace(raw))
		value = strings.ReplaceAll(value, "-", "_")
		if value == "" {
			return "other"
		}
		return value
	}
}

type hithinkStatementField struct {
	Key  string
	Name string
	Unit string
}

var hithinkStatementFields = map[string][]hithinkStatementField{
	"income_statement": {
		{Key: "basic_eps", Name: "基本每股收益", Unit: "CNY/share"},
		{Key: "operating_income", Name: "营业收入", Unit: "CNY"},
		{Key: "operating_costs", Name: "营业成本", Unit: "CNY"},
		{Key: "operating_expenses", Name: "营业支出", Unit: "CNY"},
		{Key: "operating_profit", Name: "营业利润", Unit: "CNY"},
		{Key: "profit_total", Name: "利润总额", Unit: "CNY"},
		{Key: "net_profit", Name: "净利润", Unit: "CNY"},
		{Key: "parent_holder_net_profit", Name: "归属于母公司所有者的净利润", Unit: "CNY"},
		{Key: "income_tax_expense", Name: "所得税费用", Unit: "CNY"},
		{Key: "interest_expenses", Name: "利息支出", Unit: "CNY"},
		{Key: "manage_fee", Name: "管理费用", Unit: "CNY"},
		{Key: "sales_fee", Name: "销售费用", Unit: "CNY"},
		{Key: "research_and_development_expenses", Name: "研发费用", Unit: "CNY"},
	},
	"balance_sheet": {
		{Key: "total_current_assets", Name: "流动资产合计", Unit: "CNY"},
		{Key: "non_current_nets_total", Name: "非流动资产净值合计", Unit: "CNY"},
		{Key: "assets_total", Name: "资产总计", Unit: "CNY"},
		{Key: "total_debt", Name: "负债合计", Unit: "CNY"},
		{Key: "holder_equity_total", Name: "所有者权益合计", Unit: "CNY"},
		{Key: "cash", Name: "货币资金", Unit: "CNY"},
		{Key: "accounts_receivable", Name: "应收账款", Unit: "CNY"},
	},
	"cash_flow_statement": {
		{Key: "act_cash_flow_net", Name: "经营活动产生的现金流量净额", Unit: "CNY"},
		{Key: "invest_cash_flow_net", Name: "投资活动产生的现金流量净额", Unit: "CNY"},
		{Key: "financing_cash_flow_net", Name: "筹资活动产生的现金流量净额", Unit: "CNY"},
		{Key: "cash_equivalents_net_addition", Name: "现金及现金等价物净增加额", Unit: "CNY"},
		{Key: "pay_dividends_profits_interest_cash", Name: "分配股利、利润或偿付利息支付的现金", Unit: "CNY"},
		{Key: "pay_fixed_assets_etc_cash", Name: "购建固定资产等支付的现金", Unit: "CNY"},
	},
}

func (p *Hithink) fetchFinancialStatementSection(ctx context.Context, symbol string, year, quarter int, targetReportDate, endpoint, category string) (model.FundamentalSection, error) {
	period := "quarterly"
	if quarter == 4 {
		period = "annual"
	}
	query := url.Values{}
	query.Set("thscode", symbol)
	query.Set("period", period)
	query.Set("limit", "20")
	raw, err := p.get(ctx, endpoint, query)
	if err != nil {
		return model.FundamentalSection{}, fmt.Errorf("同花顺 %s 请求失败: %w", category, err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		return model.FundamentalSection{}, err
	}
	var data struct {
		Item []map[string]json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return model.FundamentalSection{}, fmt.Errorf("解析同花顺 %s 失败: %w", category, err)
	}
	loc := providerMarketLocation()
	var selected map[string]json.RawMessage
	selectedRowIndex := -1
	for rowIndex, row := range data.Item {
		var rowSymbol string
		if err := json.Unmarshal(row["thscode"], &rowSymbol); err != nil || !strings.EqualFold(strings.TrimSpace(rowSymbol), symbol) {
			continue
		}
		rawPeriodEnd, periodEndPresent := row["period_end_ms"]
		endValue, ok := hithinkParseFundamentalValue(rawPeriodEnd)
		if !ok {
			code := "invalid_date"
			actualType := providerJSONValueType(rawPeriodEnd)
			if !periodEndPresent || actualType == "missing" || actualType == "null" {
				code = "missing_value"
			}
			addProviderFieldParseIssue(ctx, symbol, "report_date", "period_end_ms", code,
				"valid epoch-millisecond report period end", actualType, string(rawPeriodEnd), rowIndex)
			continue
		}
		rowDate, validDate := hithinkDateFromMillis(endValue, loc)
		if !validDate {
			addProviderFieldParseIssue(ctx, symbol, "report_date", "period_end_ms", "invalid_date",
				"valid epoch-millisecond report period end", actualTypeForHithinkRaw(rawPeriodEnd), string(rawPeriodEnd), rowIndex)
			continue
		}
		if rowDate == targetReportDate {
			if selected != nil {
				return model.FundamentalSection{}, fmt.Errorf("同花顺 %s 返回重复报告期 %s 记录", category, targetReportDate)
			}
			selected = row
			selectedRowIndex = rowIndex
		}
	}
	if selected == nil {
		return model.FundamentalSection{}, fmt.Errorf("同花顺 %s 未返回报告期末为 %s 的记录", category, targetReportDate)
	}
	section := model.FundamentalSection{
		Category: category, ReportDate: targetReportDate,
		Metrics:       make([]model.FundamentalMetric, 0, len(hithinkStatementFields[category])),
		QualityStatus: model.QualityValid,
	}
	// report_date_ms 不能证明财务内容何时对外公开，不映射为 PublicationDate 或 AvailableAt。
	section.QualityStatus = model.QualityDegraded
	section.QualityReasons = append(section.QualityReasons, "publication_date_not_exposed_by_provider")
	missingMetrics := 0
	for _, field := range hithinkStatementFields[category] {
		rawValue, present := selected[field.Key]
		value, exists := hithinkParseFundamentalValue(rawValue)
		if !exists {
			missingMetrics++
			code := "invalid_number"
			actualType := providerJSONValueType(rawValue)
			if !present || actualType == "missing" || actualType == "null" || (actualType == "string" && strings.TrimSpace(strings.Trim(string(rawValue), "\"")) == "") {
				code = "missing_value"
			}
			addProviderFieldParseIssue(ctx, symbol, field.Key, field.Key, code, "finite number or numeric string", actualType, string(rawValue), selectedRowIndex)
			continue
		}
		section.Metrics = append(section.Metrics, model.FundamentalMetric{
			Key: field.Key, Name: field.Name, Value: value, Unit: field.Unit, SourceField: field.Key,
		})
	}
	section.HasData = len(section.Metrics) > 0
	if missingMetrics > 0 {
		section.QualityStatus = model.QualityDegraded
		section.QualityReasons = append(section.QualityReasons, "one_or_more_statement_fields_missing_or_invalid")
	}
	if !section.HasData {
		section.QualityStatus = model.QualityDegraded
		section.QualityReasons = append(section.QualityReasons, "no_numeric_statement_fields_available")
	}
	return section, nil
}

func actualTypeForHithinkRaw(raw json.RawMessage) string {
	return providerJSONValueType(raw)
}

func hithinkDailyResponseIssue(ctx context.Context, code, field, expected, actualType, actualPreview, message string) {
	report := validation.NewReport(1)
	report.Add(validation.FieldIssue{
		Stage: validation.StageParse, Field: field, ProviderField: field,
		Code: code, Expected: expected, ActualType: actualType, ActualPreview: actualPreview,
		Severity: validation.SeverityError, Message: message,
	})
	validation.AddContextReport(ctx, report)
}

func (p *Hithink) fetchDailySegment(ctx context.Context, symbol string, start, end time.Time, adjust string, loc *time.Location) ([]model.DailyBar, error) {
	startMS := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc).UnixMilli()
	endMS := time.Date(end.Year(), end.Month(), end.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), loc).UnixMilli()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set("thscode", symbol)
	query.Set("interval", "1d")
	query.Set("start", strconv.FormatInt(startMS, 10))
	query.Set("end", strconv.FormatInt(endMS, 10))
	query.Set("adjust", adjust)
	raw, err := p.get(ctx, "/api/a-share/prices/historical", query)
	if err != nil {
		hithinkDailyResponseIssue(ctx, "request_error", "daily_bar_request", "successful historical K-line response", "request_error", "", "同花顺历史 K 线请求失败")
		return nil, fmt.Errorf("同花顺历史 K 线区间 %s..%s 请求失败: %w", start.Format("2006-01-02"), end.Format("2006-01-02"), err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		hithinkDailyResponseIssue(ctx, "provider_response_error", "daily_bar_response", "successful response envelope containing data", "response_error", "", "同花顺历史 K 线响应信封无效或 Provider 拒绝请求")
		return nil, err
	}
	var data struct {
		Timestamp *int64 `json:"timestamp"`
		Item      []struct {
			DateMS     json.RawMessage `json:"date_ms"`
			OpenPrice  json.RawMessage `json:"open_price"`
			HighPrice  json.RawMessage `json:"high_price"`
			LowPrice   json.RawMessage `json:"low_price"`
			ClosePrice json.RawMessage `json:"close_price"`
			Volume     json.RawMessage `json:"volume"`
			Turnover   json.RawMessage `json:"turnover"`
		} `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		addProviderParseIssue(ctx, -1, "daily_bar_response", "data.item", "decode_error", "object containing item rows", providerJSONValueType(dataRaw), "", "同花顺历史 K 线数据结构无法解析")
		return nil, fmt.Errorf("解析同花顺历史 K 线失败: %w", err)
	}
	if len(data.Item) == 0 {
		return nil, nil
	}
	if len(data.Item) > hithinkMaxRowsPerCall {
		hithinkDailyResponseIssue(ctx, "result_limit_exceeded", "daily_bar_response", fmt.Sprintf("at most %d rows", hithinkMaxRowsPerCall), "row_count", strconv.Itoa(len(data.Item)), "同花顺日 K 单次响应超过安全行数上限")
		return nil, fmt.Errorf("同花顺日 K 单次响应超过安全上限 %d 行", hithinkMaxRowsPerCall)
	}

	responseFirstDate := hithinkDailyDateForDiagnostic(data.Item[0].DateMS, loc)
	responseLastDate := hithinkDailyDateForDiagnostic(data.Item[len(data.Item)-1].DateMS, loc)
	fetchedAt := providerNowUTC()
	// timestamp 是本次历史 K 线响应中最新一根 K 线的数据就绪时间。
	// 对同一响应的更早交易日，将它作为保守的来源可用时间上界；缺失时不伪造时间。
	providerTime := hithinkProviderTime(data.Timestamp, fetchedAt)
	if providerTime == nil {
		timestampPreview := ""
		if data.Timestamp != nil {
			timestampPreview = strconv.FormatInt(*data.Timestamp, 10)
		}
		addHithinkFieldIssue(ctx, nil, "provider_time", "timestamp", "missing_or_invalid_value",
			"valid data-ready timestamp for the newest bar in the historical response",
			"number", timestampPreview, "同花顺历史日 K 数据就绪时间缺失或非法；不使用本地采集时间替代")
	}
	out := make([]model.DailyBar, 0, len(data.Item))
	seen := make(map[string]int, len(data.Item))
	for rowIndex, item := range data.Item {
		absoluteRowIndex := rowIndex
		dateMS, datePresent, parseErr := parseHithinkDailyInt64(ctx, absoluteRowIndex, "trade_date", "date_ms", item.DateMS, true)
		if parseErr != nil || !datePresent {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行缺少或包含无效日期", absoluteRowIndex)
		}
		open, openPresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "open", "open_price", item.OpenPrice, true)
		if parseErr != nil || !openPresent {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行开盘价缺失或无效", absoluteRowIndex)
		}
		high, highPresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "high", "high_price", item.HighPrice, true)
		if parseErr != nil || !highPresent {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行最高价缺失或无效", absoluteRowIndex)
		}
		low, lowPresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "low", "low_price", item.LowPrice, true)
		if parseErr != nil || !lowPresent {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行最低价缺失或无效", absoluteRowIndex)
		}
		closePrice, closePresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "close", "close_price", item.ClosePrice, true)
		if parseErr != nil || !closePresent {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行收盘价缺失或无效", absoluteRowIndex)
		}
		volumeValue, volumePresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "volume", "volume", item.Volume, false)
		if parseErr != nil {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行成交量类型无效", absoluteRowIndex)
		}
		turnoverValue, turnoverPresent, parseErr := parseHithinkDailyFloat(ctx, absoluteRowIndex, "amount", "turnover", item.Turnover, false)
		if parseErr != nil {
			return nil, fmt.Errorf("同花顺日 K 第 %d 行成交额类型无效", absoluteRowIndex)
		}
		tradeDate := time.UnixMilli(dateMS).In(loc).Format("2006-01-02")
		if tradeDate < start.Format("2006-01-02") || tradeDate > end.Format("2006-01-02") {
			addProviderParseIssue(ctx, absoluteRowIndex, "trade_date", "date_ms", "date_out_of_requested_range",
				start.Format("2006-01-02")+".."+end.Format("2006-01-02"), "timestamp", tradeDate,
				"同花顺日 K 日期超出当前请求区间")
			return nil, fmt.Errorf("同花顺日 K 日期 %s 超出请求区间", tradeDate)
		}
		if firstRow, duplicate := seen[tradeDate]; duplicate {
			addProviderParseIssue(ctx, absoluteRowIndex, "trade_date", "date_ms", "duplicate_trade_date",
				"unique trade date within one historical response", "timestamp", tradeDate,
				"同花顺历史 K 线响应包含重复交易日")
			return nil, fmt.Errorf("同花顺历史 K 线响应包含重复交易日 %s (first_row=%d duplicate_row=%d returned_rows=%d response_first_date=%s response_last_date=%s)",
				tradeDate, firstRow, rowIndex, len(data.Item), responseFirstDate, responseLastDate)
		}
		seen[tradeDate] = rowIndex
		if !hithinkPositiveFinite(open) || !hithinkPositiveFinite(high) || !hithinkPositiveFinite(low) || !hithinkPositiveFinite(closePrice) ||
			low > high || open < low || open > high || closePrice < low || closePrice > high {
			addProviderParseIssue(ctx, absoluteRowIndex, "ohlc", "open_price/high_price/low_price/close_price", "invariant_violation",
				"positive finite prices and low <= open/close <= high", "number",
				fmt.Sprintf("open=%g high=%g low=%g close=%g", open, high, low, closePrice),
				"同花顺日 K OHLC 价格关系不满足数据约束")
			return nil, fmt.Errorf("同花顺日 K %s 的 OHLC 不满足数据约束", tradeDate)
		}
		var volume *int64
		var rawVolume *float64
		quality := model.QualityValid
		var reasons []string
		if providerTime == nil {
			quality = model.QualityDegraded
			reasons = append(reasons, "provider_data_ready_time_missing_or_invalid")
		}
		var volumeInput *float64
		if volumePresent {
			volumeInput = &volumeValue
		}
		v, volumeOK := hithinkNonNegativeInt64(volumeInput)
		if !volumeOK {
			quality = model.QualityDegraded
			reason := "volume_missing_or_invalid"
			if volumePresent {
				issueCode := "invalid_number"
				expected := "finite non-negative integer"
				message := "同花顺成交量必须是非负整数"
				if volumeValue >= 0 && math.Trunc(volumeValue) != volumeValue {
					reason = "volume_not_integer_shares"
					issueCode = "non_integer_share_volume"
					expected = "integer number of shares"
					message = "同花顺历史日 K 成交量返回小数股数，不能安全映射为整数 shares"
				}
				addProviderParseIssue(ctx, absoluteRowIndex, "volume", "volume", issueCode, expected, "number", providerJSONPreview(item.Volume), message)
			}
			reasons = append(reasons, reason)
		} else {
			volume = &v
			raw := volumeValue
			rawVolume = &raw
		}
		var amount *float64
		var rawAmount *float64
		amountUnit, rawAmountUnit, rawAmountField := "unknown", "", ""
		if !turnoverPresent || !hithinkNonNegativeFinite(turnoverValue) {
			quality = model.QualityDegraded
			reasons = append(reasons, "amount_missing_or_invalid")
			if turnoverPresent {
				addProviderParseIssue(ctx, absoluteRowIndex, "amount", "turnover", "invalid_number", "finite non-negative numeric value", "number", providerJSONPreview(item.Turnover), "同花顺成交额必须是非负有限数值")
			}
		} else {
			// Hithink's historical DailyBar turnover unit has not been verified
			// against a provider field contract. Preserve the raw observation,
			// but do not expose it as normalized CNY Amount or claim a unit.
			v := turnoverValue
			rawAmount = &v
			rawAmountField = "turnover"
			quality = model.QualityDegraded
			reasons = append(reasons, "amount_unit_unverified")
			addProviderParseIssue(ctx, absoluteRowIndex, "amount", "turnover", "unit_not_verified",
				"provider-confirmed currency unit", "number", providerJSONPreview(item.Turnover),
				"同花顺历史日 K turnover 单位缺少可核验契约，保留原值但不映射为 CNY")
		}
		exactValues := dailyBarExactValuesFromJSON(item.OpenPrice, item.HighPrice, item.LowPrice, item.ClosePrice, item.Volume, item.Turnover, "unknown", "unknown")
		out = append(out, model.DailyBar{
			Symbol: symbol, TradeDate: tradeDate, Period: "1d",
			Open: open, High: high, Low: low, Close: closePrice,
			Volume: volume, Amount: amount,
			AdjustmentBasis:  model.AdjustmentBasis(hithinkAdjustmentBasis(adjust)),
			AdjustmentMethod: "hithink_api_" + adjust,
			Source:           p.Name(), SourceVersion: hithinkVersion, ProviderTime: providerTime,
			FetchedAt: fetchedAt, NormalizedAt: providerNowUTC(),
			RawVolume: rawVolume, RawVolumeUnit: "shares",
			RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: rawAmountField,
			VolumeUnit: "shares", AmountUnit: amountUnit,
			QualityStatus: quality, QualityReasons: reasons, NormalizationVer: normalize.Version,
			ExactValues: exactValues,
		})
	}
	return out, nil
}

func hithinkDailyDateForDiagnostic(raw json.RawMessage, loc *time.Location) string {
	var timestamp int64
	if err := json.Unmarshal(raw, &timestamp); err != nil {
		var text string
		if stringErr := json.Unmarshal(raw, &text); stringErr != nil {
			return "unknown"
		}
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if parseErr != nil {
			return "unknown"
		}
		timestamp = parsed
	}
	return time.UnixMilli(timestamp).In(loc).Format("2006-01-02")
}

func parseHithinkDailyInt64(ctx context.Context, rowIndex int, field, providerField string, raw json.RawMessage, required bool) (int64, bool, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		if required {
			addProviderParseIssue(ctx, rowIndex, field, providerField, "required_missing", "integer timestamp", providerJSONValueType(raw), providerJSONPreview(raw), "同花顺日 K 必需日期字段缺失")
			return 0, false, errors.New("required timestamp is missing")
		}
		return 0, false, nil
	}
	var parsed int64
	if err := json.Unmarshal(raw, &parsed); err != nil {
		addProviderParseIssue(ctx, rowIndex, field, providerField, "type_mismatch", "integer timestamp", providerJSONValueType(raw), providerJSONPreview(raw), "同花顺日 K 日期字段类型无效")
		return 0, false, err
	}
	return parsed, true, nil
}

func parseHithinkDailyFloat(ctx context.Context, rowIndex int, field, providerField string, raw json.RawMessage, required bool) (float64, bool, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		if required {
			addProviderParseIssue(ctx, rowIndex, field, providerField, "required_missing", "numeric value", providerJSONValueType(raw), providerJSONPreview(raw), "同花顺日 K 必需数值字段缺失")
			return 0, false, errors.New("required numeric field is missing")
		}
		return 0, false, nil
	}
	var parsed float64
	if err := json.Unmarshal(raw, &parsed); err != nil {
		addProviderParseIssue(ctx, rowIndex, field, providerField, "type_mismatch", "number", providerJSONValueType(raw), providerJSONPreview(raw), "同花顺日 K 数值字段类型无效")
		return 0, false, err
	}
	if !hithinkFinite(parsed) {
		addProviderParseIssue(ctx, rowIndex, field, providerField, "invalid_number", "finite numeric value", providerJSONValueType(raw), providerJSONPreview(raw), "同花顺日 K 数值字段不是有限数值")
		return 0, false, errors.New("numeric field is not finite")
	}
	return parsed, true, nil
}

func (p *Hithink) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := p.waitForRateLimit(ctx); err != nil {
		return nil, err
	}
	endpoint := p.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MarketDataService/1.0")
	req.Header.Set("X-api-key", p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = readBoundedBody(resp.Body, 4096)
		return nil, fmt.Errorf("HTTP 状态码 %d", resp.StatusCode)
	}
	return readBoundedBody(resp.Body, maxProviderPayloadBytes)
}

func (p *Hithink) waitForRateLimit(ctx context.Context) error {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	if !p.lastCall.IsZero() {
		delay := time.Until(p.lastCall.Add(150 * time.Millisecond))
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

func hithinkResponseData(raw []byte) (json.RawMessage, error) {
	var envelope struct {
		Code      *int            `json:"code"`
		Message   string          `json:"message"`
		RequestID string          `json:"request_id"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("解析同花顺响应信封失败: %w", err)
	}
	if envelope.Code == nil {
		return nil, errors.New("同花顺响应缺少 code")
	}
	if *envelope.Code != 0 {
		message := strings.TrimSpace(envelope.Message)
		if message == "" {
			message = "unspecified provider error"
		}
		if envelope.RequestID != "" {
			return nil, fmt.Errorf("同花顺业务错误 code=%d request_id=%s: %s", *envelope.Code, envelope.RequestID, message)
		}
		return nil, fmt.Errorf("同花顺业务错误 code=%d: %s", *envelope.Code, message)
	}
	if len(strings.TrimSpace(string(envelope.Data))) == 0 || strings.TrimSpace(string(envelope.Data)) == "null" {
		return nil, errors.New("同花顺成功响应缺少 data")
	}
	return envelope.Data, nil
}

func hithinkDomesticSymbol(raw string) (string, error) {
	symbol, err := normalize.NormalizeSymbol(raw)
	if err != nil {
		return "", err
	}
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 || (parts[1] != "SH" && parts[1] != "SZ" && parts[1] != "BJ") {
		return "", fmt.Errorf("同花顺 A 股适配器只支持 SH/SZ/BJ 证券，收到 %q", raw)
	}
	if !isTushareAShareSymbol(symbol) {
		return "", fmt.Errorf("同花顺个股接口仅支持 A 股普通股票，收到 %q", raw)
	}
	return symbol, nil
}

func hithinkPositiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func hithinkNonNegativeInt64(value *float64) (int64, bool) {
	if value == nil || !hithinkNonNegativeFinite(*value) || math.Trunc(*value) != *value || *value >= float64(math.MaxInt64) {
		return 0, false
	}
	return int64(*value), true
}

func hithinkDateFromMillis(value float64, location *time.Location) (string, bool) {
	if !hithinkPositiveFinite(value) || math.Trunc(value) != value || value >= float64(math.MaxInt64) {
		return "", false
	}
	return time.UnixMilli(int64(value)).In(location).Format("2006-01-02"), true
}

func hithinkNonNegativeFinite(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func hithinkFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func hithinkAdjustmentBasis(adjust string) string {
	switch adjust {
	case "forward":
		return string(model.AdjustmentForward)
	case "backward":
		return string(model.AdjustmentBackward)
	default:
		return string(model.AdjustmentNone)
	}
}
