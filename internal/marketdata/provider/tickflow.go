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

const tickflowVersion = "tickflow-rest-v1"

const tickflowMaxQuoteSymbolsPerRequest = 5

type tickflowIndexDefinition struct {
	Symbol string
	Code   string
	Name   string
}

var tickflowCoreIndexDefinitions = []tickflowIndexDefinition{
	{Symbol: "000001.SH", Code: "000001", Name: "上证指数"},
	{Symbol: "399001.SZ", Code: "399001", Name: "深证成指"},
	{Symbol: "399006.SZ", Code: "399006", Name: "创业板指"},
	{Symbol: "000688.SH", Code: "000688", Name: "科创50"},
	{Symbol: "000016.SH", Code: "000016", Name: "上证50"},
	{Symbol: "000300.SH", Code: "000300", Name: "沪深300"},
}

type TickFlow struct {
	client                *http.Client
	authenticatedHTTPDoer HTTPDoer
	publicHTTPDoer        HTTPDoer
	apiURL                string
	freeAPIURL            string
	apiKey                string
	rateMu                sync.Mutex
	lastFreeCall          time.Time
}

type tickflowQuotePayload struct {
	Symbol    string                     `json:"symbol"`
	Name      string                     `json:"name"`
	LastPrice *float64                   `json:"last_price"`
	PrevClose *float64                   `json:"prev_close"`
	Open      *float64                   `json:"open"`
	High      *float64                   `json:"high"`
	Low       *float64                   `json:"low"`
	Volume    *float64                   `json:"volume"`
	Amount    *float64                   `json:"amount"`
	Timestamp int64                      `json:"timestamp"`
	Ext       map[string]json.RawMessage `json:"ext"`
}

func NewTickFlowConfigured(timeout time.Duration, apiURL, freeAPIURL, apiKey string) *TickFlow {
	return NewTickFlowConfiguredWithHTTPDoers(timeout, apiURL, freeAPIURL, apiKey, nil, nil)
}

// NewTickFlowConfiguredWithHTTPDoers 创建支持分别注入认证与公开出口的 TickFlow Provider。
// 两个执行器由调用方创建并拥有；Provider 不关闭共享执行器。nil 时回退到兼容 HTTP Client。
func NewTickFlowConfiguredWithHTTPDoers(timeout time.Duration, apiURL, freeAPIURL, apiKey string, authenticatedDoer, publicDoer HTTPDoer) *TickFlow {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if strings.TrimSpace(apiURL) == "" {
		apiURL = "https://api.tickflow.org"
	}
	if strings.TrimSpace(freeAPIURL) == "" {
		freeAPIURL = "https://free-api.tickflow.org"
	}
	client := &http.Client{Timeout: timeout}
	if authenticatedDoer == nil {
		authenticatedDoer = client
	}
	if publicDoer == nil {
		publicDoer = client
	}
	return &TickFlow{
		client:                client,
		authenticatedHTTPDoer: authenticatedDoer,
		publicHTTPDoer:        publicDoer,
		apiURL:                strings.TrimRight(strings.TrimSpace(apiURL), "/"),
		freeAPIURL:            strings.TrimRight(strings.TrimSpace(freeAPIURL), "/"),
		apiKey:                strings.TrimSpace(apiKey),
	}
}

func (p *TickFlow) Name() string { return "tickflow" }

func (p *TickFlow) FetchQuote(ctx context.Context, rawSymbol string) (*model.Quote, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	if p.apiKey == "" {
		return nil, errors.New("TickFlow real-time quotes require TICKFLOW_API_KEY")
	}
	symbol, err := tickflowDomesticSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := p.getJSON(ctx, p.apiURL, "/v1/quotes", url.Values{"symbols": []string{symbol}}, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow quote request: %w", err)
	}
	data, err := tickflowResponseData(raw)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Symbol    string                     `json:"symbol"`
		Name      string                     `json:"name"`
		Last      json.RawMessage            `json:"last_price"`
		Prev      json.RawMessage            `json:"prev_close"`
		Open      json.RawMessage            `json:"open"`
		High      json.RawMessage            `json:"high"`
		Low       json.RawMessage            `json:"low"`
		Volume    json.RawMessage            `json:"volume"`
		Amount    json.RawMessage            `json:"amount"`
		Timestamp int64                      `json:"timestamp"`
		Ext       map[string]json.RawMessage `json:"ext"`
	}
	if err = json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decode TickFlow quote data: %w", err)
	}
	var q *struct {
		Symbol    string                     `json:"symbol"`
		Name      string                     `json:"name"`
		Last      json.RawMessage            `json:"last_price"`
		Prev      json.RawMessage            `json:"prev_close"`
		Open      json.RawMessage            `json:"open"`
		High      json.RawMessage            `json:"high"`
		Low       json.RawMessage            `json:"low"`
		Volume    json.RawMessage            `json:"volume"`
		Amount    json.RawMessage            `json:"amount"`
		Timestamp int64                      `json:"timestamp"`
		Ext       map[string]json.RawMessage `json:"ext"`
	}
	for i := range rows {
		if !strings.EqualFold(strings.TrimSpace(rows[i].Symbol), symbol) {
			continue
		}
		if q != nil {
			addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "symbol", "duplicate_identity", "exactly one requested security", "string", symbol, "TickFlow quote response contains duplicate requested symbol", validation.SeverityError)
			return nil, fmt.Errorf("TickFlow quote response contains duplicate requested symbol %s", symbol)
		}
		q = &rows[i]
	}
	if q == nil {
		code, actual := "missing_quote", "empty"
		if len(rows) > 0 {
			code, actual = "identity_mismatch", "no row matched "+symbol
		}
		addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "symbol", code, symbol, "string", actual, "TickFlow quote response did not contain requested symbol", validation.SeverityError)
		return nil, fmt.Errorf("TickFlow quote response did not contain requested symbol %s", symbol)
	}
	fields := []struct {
		name, provider string
		raw            json.RawMessage
		required       bool
	}{{"current_price", "last_price", q.Last, true}, {"prev_close", "prev_close", q.Prev, true}, {"open", "open", q.Open, true}, {"high", "high", q.High, true}, {"low", "low", q.Low, true}, {"volume", "volume", q.Volume, true}, {"amount", "amount", q.Amount, false}}
	values := map[string]*float64{}
	errs := []error{}
	for _, f := range fields {
		v, e := parseProviderQuoteNumber(ctx, p.Name(), f.provider, f.name, f.raw, len(f.raw) > 0, f.required)
		values[f.name] = v
		if e != nil {
			errs = append(errs, e)
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("TickFlow quote field parsing failed: %w", errors.Join(errs...))
	}
	price, prev, open, high, low, rawVolume := values["current_price"], values["prev_close"], values["open"], values["high"], values["low"], values["volume"]
	for _, f := range []struct {
		name string
		v    *float64
	}{{"current_price", price}, {"prev_close", prev}, {"open", open}, {"high", high}, {"low", low}} {
		if f.v == nil || !tickflowPositiveFinite(*f.v) {
			addProviderQuoteIssue(ctx, validation.StageValidate, f.name, f.name, "invalid_price", "finite positive price", "number", "", "TickFlow quote price must be positive and finite", validation.SeverityError)
			return nil, fmt.Errorf("TickFlow quote has invalid %s", f.name)
		}
	}
	if *low > *high || *open < *low || *open > *high || *price < *low || *price > *high {
		addProviderQuoteIssue(ctx, validation.StageValidate, "ohlc", "open/high/low/last_price", "ohlc_invariant_violation", "low <= open/current <= high", "number", "", "TickFlow quote OHLC invariant failed", validation.SeverityError)
		return nil, errors.New("TickFlow quote violates OHLC invariants")
	}
	if rawVolume == nil || *rawVolume < 0 || math.Trunc(*rawVolume) != *rawVolume {
		addProviderQuoteIssue(ctx, validation.StageValidate, "volume", "volume", "invalid_integer", "non-negative integer hands", "number", "", "TickFlow quote volume must be a non-negative integer", validation.SeverityError)
		return nil, errors.New("TickFlow quote has invalid volume")
	}
	// TickFlow /v1/quotes 与 /v1/klines 的 A 股成交量均按手返回；两条路径分别保留原始值并归一化为股。
	volume, err := normalize.HandsToShares(*rawVolume)
	if err != nil {
		addProviderQuoteIssue(ctx, validation.StageNormalize, "volume", "volume", "normalization_error", "convertible integer hands", "number", fmt.Sprintf("%g", *rawVolume), "TickFlow quote volume cannot be normalized", validation.SeverityError)
		return nil, fmt.Errorf("normalize TickFlow quote volume from hands: %w", err)
	}
	change := *price - *prev
	changePct := change / *prev * 100
	now := providerNowUTC()
	var quoteTime *time.Time
	quality := model.QualityValid
	reasons := []string{}
	if v := tickflowProviderQuoteTime(q.Timestamp, now); v != nil {
		quoteTime = v
	} else {
		quality = model.QualityDegraded
		reasons = append(reasons, "provider_quote_timestamp_missing_or_invalid")
	}
	var amount, rawAmount *float64
	amountUnit, rawAmountUnit, amountField := "unknown", "", ""
	if v := values["amount"]; v != nil && tickflowNonNegativeFinite(*v) {
		copy := *v
		amount = &copy
		rawAmount = &copy
		amountUnit, rawAmountUnit, amountField = "CNY", "CNY", "amount"
	} else {
		quality = model.QualityDegraded
		reasons = append(reasons, "amount_missing_from_provider", "amount_unit_unknown_because_amount_missing")
		if v := values["amount"]; v != nil {
			addProviderQuoteIssue(ctx, validation.StageValidate, "amount", "amount", "invalid_optional_number", "finite non-negative CNY amount", "number", fmt.Sprintf("%g", *v), "TickFlow amount invalid and omitted", validation.SeverityWarning)
		}
	}
	var turnover *float64
	if rawExt, ok := q.Ext["turnover_rate"]; ok {
		v, e := parseProviderQuoteNumber(ctx, p.Name(), "ext.turnover_rate", "turnover_rate", rawExt, true, false)
		if e == nil && v != nil && *v >= 0 {
			x := *v * 100
			turnover = &x
		} else if e == nil && v != nil {
			addProviderQuoteIssue(ctx, validation.StageValidate, "turnover_rate", "ext.turnover_rate", "invalid_optional_number", "non-negative ratio", "number", fmt.Sprintf("%g", *v), "TickFlow turnover rate invalid and omitted", validation.SeverityWarning)
		}
	}
	rawVolumeCopy := *rawVolume
	quote := &model.Quote{Symbol: symbol, Name: strings.TrimSpace(q.Name), CurrentPrice: price, Change: &change, ChangePercent: &changePct, Open: open, High: high, Low: low, PrevClose: prev, Volume: &volume, Amount: amount, TurnoverRate: turnover, QuoteTime: quoteTime, QuoteTimeSemantics: "provider_snapshot_time", FetchedAt: now, NormalizedAt: now, Source: p.Name(), SourceVersion: tickflowVersion, RawVolume: &rawVolumeCopy, RawVolumeUnit: "hands", RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: amountField, VolumeUnit: "shares", AmountUnit: amountUnit, AdjustmentBasis: model.AdjustmentNone, QualityStatus: quality, QualityReasons: reasons, NormalizationVer: normalize.Version}
	report, validationErr := normalize.ValidateQuoteWithReport(quote)
	validation.AddContextReport(ctx, report)
	if validationErr != nil {
		return nil, fmt.Errorf("TickFlow quote data contract: %w", validationErr)
	}
	return quote, nil
}

type tickflowIndexQuoteRaw struct {
	Symbol    string                     `json:"symbol"`
	Name      string                     `json:"name"`
	LastPrice json.RawMessage            `json:"last_price"`
	PrevClose json.RawMessage            `json:"prev_close"`
	Open      json.RawMessage            `json:"open"`
	High      json.RawMessage            `json:"high"`
	Low       json.RawMessage            `json:"low"`
	Volume    json.RawMessage            `json:"volume"`
	Amount    json.RawMessage            `json:"amount"`
	Timestamp json.RawMessage            `json:"timestamp"`
	Ext       map[string]json.RawMessage `json:"ext"`
}

func parseTickFlowIndexNumber(ctx context.Context, rowIndex int, field string, raw json.RawMessage, required bool) (*float64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		if !required {
			return nil, nil
		}
		code := "missing"
		if trimmed == "null" {
			code = "null_value"
		}
		addProviderParseIssue(ctx, rowIndex, field, field, code, "required finite number", "missing", trimmed, "TickFlow index quote required field is missing")
		return nil, fmt.Errorf("required field is missing")
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		var textValue string
		if stringErr := json.Unmarshal(raw, &textValue); stringErr != nil {
			addProviderParseIssue(ctx, rowIndex, field, field, "type_mismatch", "number or numeric string", providerJSONValueType(raw), providerJSONPreview(raw), "TickFlow index quote field has unsupported JSON type")
			if required {
				return nil, fmt.Errorf("unsupported JSON type")
			}
			return nil, nil
		}
		parsed, parseErr := strconv.ParseFloat(strings.TrimSpace(textValue), 64)
		if parseErr != nil {
			addProviderParseIssue(ctx, rowIndex, field, field, "invalid_number", "finite number", "string", providerJSONPreview(raw), "TickFlow index quote field is not numeric")
			if required {
				return nil, fmt.Errorf("invalid numeric string")
			}
			return nil, nil
		}
		value = parsed
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		addProviderParseIssue(ctx, rowIndex, field, field, "invalid_number", "finite number", providerJSONValueType(raw), providerJSONPreview(raw), "TickFlow index quote field is not finite")
		if required {
			return nil, fmt.Errorf("number is not finite")
		}
		return nil, nil
	}
	return &value, nil
}

func decodeTickFlowIndexQuoteRows(ctx context.Context, data []byte) ([]tickflowQuotePayload, error) {
	var rows []json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		addProviderParseIssue(ctx, -1, "items", "data", "invalid_array", "array of quote objects", providerJSONValueType(json.RawMessage(data)), providerJSONPreview(json.RawMessage(data)), "TickFlow index quote data must be an array")
		return nil, err
	}
	quotes := make([]tickflowQuotePayload, 0, len(rows))
	for rowIndex, rawRow := range rows {
		var row tickflowIndexQuoteRaw
		if err := json.Unmarshal(rawRow, &row); err != nil {
			addProviderParseIssue(ctx, rowIndex, "row", "data", "invalid_object", "quote object", providerJSONValueType(rawRow), providerJSONPreview(rawRow), "TickFlow index quote row cannot be decoded")
			return nil, fmt.Errorf("row %d: %w", rowIndex, err)
		}
		quote := tickflowQuotePayload{Symbol: row.Symbol, Name: row.Name, Ext: row.Ext}
		fields := []struct {
			providerField string
			value         json.RawMessage
			target        **float64
			required      bool
		}{
			{"last_price", row.LastPrice, &quote.LastPrice, true},
			{"prev_close", row.PrevClose, &quote.PrevClose, true},
			{"open", row.Open, &quote.Open, false},
			{"high", row.High, &quote.High, false},
			{"low", row.Low, &quote.Low, false},
			{"volume", row.Volume, &quote.Volume, false},
			{"amount", row.Amount, &quote.Amount, false},
		}
		for _, field := range fields {
			parsed, err := parseTickFlowIndexNumber(ctx, rowIndex, field.providerField, field.value, field.required)
			if err != nil {
				return nil, fmt.Errorf("row %d field %s: %w", rowIndex, field.providerField, err)
			}
			*field.target = parsed
		}
		if len(row.Timestamp) > 0 && string(row.Timestamp) != "null" {
			if err := json.Unmarshal(row.Timestamp, &quote.Timestamp); err != nil {
				addProviderParseIssue(ctx, rowIndex, "quote_time", "timestamp", "invalid_timestamp", "Unix millisecond timestamp", providerJSONValueType(row.Timestamp), providerJSONPreview(row.Timestamp), "TickFlow index quote timestamp cannot be parsed")
				return nil, fmt.Errorf("row %d field timestamp: %w", rowIndex, err)
			}
		}
		quotes = append(quotes, quote)
	}
	return quotes, nil
}

func addTickflowIndexIssue(ctx context.Context, rowIndex *int, field, providerField, code, expected, actualType, preview, message string) {
	report := validation.NewReport(validation.DefaultMaxIssues)
	report.Add(validation.FieldIssue{Stage: validation.StageValidate, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType, ActualPreview: quoteIssuePreview(preview),
		Severity: validation.SeverityWarning, Message: message, RowIndex: rowIndex})
	validation.AddContextReport(ctx, report)
}

func (p *TickFlow) FetchIndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	if p.apiKey == "" {
		return nil, errors.New("TickFlow index quotes require TICKFLOW_API_KEY")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	symbols := make([]string, 0, len(tickflowCoreIndexDefinitions))
	definitions := make(map[string]tickflowIndexDefinition, len(tickflowCoreIndexDefinitions))
	for _, definition := range tickflowCoreIndexDefinitions {
		symbols = append(symbols, definition.Symbol)
		definitions[definition.Symbol] = definition
	}
	quotes := make([]tickflowQuotePayload, 0, len(symbols))
	for start := 0; start < len(symbols); start += tickflowMaxQuoteSymbolsPerRequest {
		end := start + tickflowMaxQuoteSymbolsPerRequest
		if end > len(symbols) {
			end = len(symbols)
		}
		batch := symbols[start:end]
		raw, err := p.getJSON(ctx, p.apiURL, "/v1/quotes", url.Values{"symbols": []string{strings.Join(batch, ",")}}, true)
		if err != nil {
			return nil, fmt.Errorf("TickFlow index quote request (%s): %w", strings.Join(batch, ","), err)
		}
		data, err := tickflowResponseData(raw)
		if err != nil {
			return nil, err
		}
		batchQuotes, err := decodeTickFlowIndexQuoteRows(ctx, data)
		if err != nil {
			return nil, fmt.Errorf("decode TickFlow index quote data: %w", err)
		}
		quotes = append(quotes, batchQuotes...)
	}

	fetchedAt := providerNowUTC()
	snapshot := &model.IndexQuoteSnapshot{Source: p.Name(), SourceVersion: tickflowVersion + "-index-quotes-v1", FetchedAt: fetchedAt, QualityStatus: model.QualityValid, Items: make([]model.MarketIndexQuote, 0, len(tickflowCoreIndexDefinitions))}
	markSnapshotDegraded := func(reason string) {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, reason)
	}
	quotesBySymbol := make(map[string]tickflowQuotePayload, len(quotes))
	rowIndexes := make(map[string]int, len(quotes))
	for rowIndex, quote := range quotes {
		symbol := strings.ToUpper(strings.TrimSpace(quote.Symbol))
		if _, expected := definitions[symbol]; !expected {
			markSnapshotDegraded("provider_returned_unrequested_index_ignored")
			addTickflowIndexIssue(ctx, &rowIndex, "symbol", "symbol", "unrequested_identity", "requested core index symbol", "string", symbol, "TickFlow 返回未请求的指数，已忽略")
			continue
		}
		if _, duplicate := quotesBySymbol[symbol]; duplicate {
			markSnapshotDegraded("duplicate_index_row_dropped")
			addTickflowIndexIssue(ctx, &rowIndex, "symbol", "symbol", "duplicate_identity", "one row per requested index", "string", symbol, "TickFlow 返回重复指数记录，已忽略后续行")
			continue
		}
		quotesBySymbol[symbol] = quote
		rowIndexes[symbol] = rowIndex
	}

	for _, definition := range tickflowCoreIndexDefinitions {
		quote, exists := quotesBySymbol[definition.Symbol]
		if !exists {
			markSnapshotDegraded("provider_core_index_rows_missing")
			addTickflowIndexIssue(ctx, nil, "symbol", "symbol", "missing_requested_identity", "one returned row for each requested core index", "missing", definition.Symbol, "TickFlow 未返回请求的核心指数")
			continue
		}
		rowIndex := rowIndexes[definition.Symbol]
		if quote.LastPrice == nil || !tickflowPositiveFinite(*quote.LastPrice) {
			markSnapshotDegraded("provider_index_required_price_field_missing_or_invalid")
			addTickflowIndexIssue(ctx, &rowIndex, "last_price", "last_price", "missing_or_invalid_value", "positive finite latest price", "number", fmt.Sprint(quote.LastPrice), "TickFlow 核心指数最新价缺失或非法")
			continue
		}
		if quote.PrevClose == nil || !tickflowPositiveFinite(*quote.PrevClose) {
			markSnapshotDegraded("provider_index_required_price_field_missing_or_invalid")
			addTickflowIndexIssue(ctx, &rowIndex, "prev_close", "prev_close", "missing_or_invalid_value", "positive finite previous close", "number", fmt.Sprint(quote.PrevClose), "TickFlow 核心指数昨收价缺失或非法")
			continue
		}
		change := *quote.LastPrice - *quote.PrevClose
		changePercent := change / *quote.PrevClose * 100
		if math.IsNaN(change) || math.IsInf(change, 0) || math.IsNaN(changePercent) || math.IsInf(changePercent, 0) {
			markSnapshotDegraded("provider_index_change_fields_inconsistent")
			addTickflowIndexIssue(ctx, &rowIndex, "change", "last_price/prev_close", "invalid_derived_value", "finite derived change values", "number", fmt.Sprintf("change=%g change_percent=%g", change, changePercent), "TickFlow 指数推导涨跌值异常")
			continue
		}
		// 扩展字段只用于交叉校验，不能覆盖由最新价和昨收价计算的规范值。
		if rawChange, ok := quote.Ext["change_amount"]; ok {
			value, parseErr := tickflowFloat(rawChange)
			if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value-change) > 0.05 {
				markSnapshotDegraded("provider_index_change_fields_inconsistent")
				addTickflowIndexIssue(ctx, &rowIndex, "change", "ext.change_amount", "inconsistent_value", "change_amount agrees with price-derived change", "number", string(rawChange), "TickFlow 扩展涨跌额与价格推导值不一致")
				continue
			}
		}
		if rawChangePercent, ok := quote.Ext["change_pct"]; ok {
			value, parseErr := tickflowFloat(rawChangePercent)
			if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value*100-changePercent) > 0.15 {
				markSnapshotDegraded("provider_index_change_fields_inconsistent")
				addTickflowIndexIssue(ctx, &rowIndex, "change_percent", "ext.change_pct", "inconsistent_value", "change_pct agrees with derived percentage / 100", "number", string(rawChangePercent), "TickFlow 扩展涨跌幅与价格推导值不一致")
				continue
			}
		}

		reasons := []string{}
		var quoteTime *time.Time
		quoteTimeSemantics := ""
		if value := tickflowProviderQuoteTime(quote.Timestamp, fetchedAt); value != nil {
			quoteTime = value
			quoteTimeSemantics = "provider_snapshot_time"
		}
		if quoteTime == nil {
			reasons = append(reasons, "provider_quote_timestamp_missing_or_invalid")
			addTickflowIndexIssue(ctx, &rowIndex, "quote_time", "timestamp", "missing_or_invalid_value", "valid provider quote timestamp", "missing_or_invalid", fmt.Sprint(quote.Timestamp), "TickFlow 指数源端行情时间缺失或非法")
		}
		var amount *float64
		amountUnit := "unknown"
		if quote.Amount != nil && tickflowNonNegativeFinite(*quote.Amount) {
			amount, amountUnit = quote.Amount, "CNY"
		} else {
			reasons = append(reasons, "provider_amount_missing_or_invalid")
			addTickflowIndexIssue(ctx, &rowIndex, "amount", "amount", "missing_or_invalid_value", "finite non-negative CNY amount", "number", fmt.Sprint(quote.Amount), "TickFlow 指数成交额缺失或非法")
		}
		if quote.Open == nil || quote.High == nil || quote.Low == nil {
			reasons = append(reasons, "provider_index_ohlc_missing")
			addTickflowIndexIssue(ctx, &rowIndex, "ohlc", "open/high/low", "missing_value", "complete OHLC values", "missing", "", "TickFlow 指数 OHLC 字段不完整")
		} else if !tickflowPositiveFinite(*quote.Open) || !tickflowPositiveFinite(*quote.High) ||
			!tickflowPositiveFinite(*quote.Low) || *quote.Low > *quote.High ||
			*quote.Open < *quote.Low || *quote.Open > *quote.High ||
			*quote.LastPrice < *quote.Low || *quote.LastPrice > *quote.High {
			addTickflowIndexIssue(ctx, &rowIndex, "ohlc", "open/high/low/last_price", "invariant_violation", "low <= open,last_price <= high and low <= high", "number", fmt.Sprintf("open=%v high=%v low=%v last=%v", quote.Open, quote.High, quote.Low, quote.LastPrice), "TickFlow 指数 OHLC 价格关系异常")
			return nil, fmt.Errorf("TickFlow index %s has invalid OHLC values", definition.Symbol)
		}

		item := model.MarketIndexQuote{
			Symbol: definition.Symbol, Code: definition.Code, Name: definition.Name,
			LatestPrice: quote.LastPrice, Change: &change, ChangePercent: &changePercent,
			Open: quote.Open, High: quote.High, Low: quote.Low, PrevClose: quote.PrevClose,
			Amount: amount, AmountUnit: amountUnit, QuoteTime: quoteTime, QuoteTimeSemantics: quoteTimeSemantics,
			Source: p.Name(), SourceVersion: snapshot.SourceVersion, FetchedAt: fetchedAt,
			QualityStatus: model.QualityValid, QualityReasons: reasons,
		}
		if len(reasons) > 0 {
			item.QualityStatus = model.QualityDegraded
			markSnapshotDegraded("one_or_more_index_rows_degraded")
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	if len(snapshot.Items) == 0 {
		return nil, errors.New("TickFlow index quote rows failed index-code and price validation")
	}
	return snapshot, nil
}

const tickflowBreadthMaxQuoteTimestampSpread = 10 * time.Minute

func (p *TickFlow) FetchMarketBreadth(ctx context.Context) (*model.MarketBreadthSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	if p.apiKey == "" {
		return nil, errors.New("TickFlow market breadth requires TICKFLOW_API_KEY")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 先读取上游证券池目录，不能使用硬编码股票数量推断全市场覆盖。
	universeRaw, err := p.getJSON(ctx, p.apiURL, "/v1/universes/CN_Equity_A", nil, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow A-share universe request: %w", err)
	}
	universeData, err := tickflowResponseData(universeRaw)
	if err != nil {
		return nil, err
	}
	var universe struct {
		ID          string   `json:"id"`
		SymbolCount int      `json:"symbol_count"`
		Symbols     []string `json:"symbols"`
	}
	if err := json.Unmarshal(universeData, &universe); err != nil {
		return nil, fmt.Errorf("decode TickFlow A-share universe: %w", err)
	}
	if universe.ID != "CN_Equity_A" || universe.SymbolCount <= 0 || len(universe.Symbols) != universe.SymbolCount {
		return nil, fmt.Errorf("TickFlow A-share universe metadata is incomplete: id=%q symbol_count=%d symbols=%d", universe.ID, universe.SymbolCount, len(universe.Symbols))
	}
	// 防止异常配置/响应造成超大快照聚合；正常 A 股全集远低于该上限。
	const maxUniverseSecurities = 20000
	if universe.SymbolCount > maxUniverseSecurities {
		return nil, fmt.Errorf("TickFlow A-share universe symbol_count=%d exceeds safety limit %d", universe.SymbolCount, maxUniverseSecurities)
	}
	symbols := make([]string, 0, len(universe.Symbols))
	expected := make(map[string]struct{}, len(universe.Symbols))
	excluded := make(map[string]struct{})
	for _, rawSymbol := range universe.Symbols {
		symbol, supported, normalizeErr := tickflowClassifyUniverseSymbol(rawSymbol)
		if normalizeErr != nil {
			return nil, fmt.Errorf("TickFlow A-share universe contains an invalid symbol %q: %w", rawSymbol, normalizeErr)
		}
		if _, duplicate := expected[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow A-share universe contains duplicate symbol %s", symbol)
		}
		if _, duplicate := excluded[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow A-share universe contains duplicate symbol %s", symbol)
		}
		if !supported {
			excluded[symbol] = struct{}{}
			continue
		}
		expected[symbol] = struct{}{}
		symbols = append(symbols, symbol)
	}
	if len(expected)+len(excluded) != universe.SymbolCount {
		return nil, fmt.Errorf("TickFlow A-share universe normalized symbol count mismatch: expected=%d actual=%d", universe.SymbolCount, len(expected)+len(excluded))
	}

	// 全市场实时行情需授权 Key；免费日 K endpoint 不提供此能力。
	quotesRaw, err := p.getJSON(ctx, p.apiURL, "/v1/quotes", url.Values{"universes": []string{"CN_Equity_A"}}, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow A-share universe quotes request: %w", err)
	}
	quotesData, err := tickflowResponseData(quotesRaw)
	if err != nil {
		return nil, err
	}
	var quotes []tickflowQuotePayload
	if err := json.Unmarshal(quotesData, &quotes); err != nil {
		return nil, fmt.Errorf("decode TickFlow A-share universe quotes: %w", err)
	}
	quotesBySymbol := make(map[string]tickflowQuotePayload, len(quotes))
	for _, quote := range quotes {
		symbol, supported, normalizeErr := tickflowClassifyUniverseSymbol(quote.Symbol)
		if normalizeErr != nil {
			return nil, fmt.Errorf("TickFlow A-share quote has an invalid symbol %q: %w", quote.Symbol, normalizeErr)
		}
		if !supported {
			if _, knownExcluded := excluded[symbol]; !knownExcluded {
				return nil, fmt.Errorf("TickFlow returned unsupported symbol %s outside the declared exclusion set", symbol)
			}
			continue
		}
		if _, ok := expected[symbol]; !ok {
			return nil, fmt.Errorf("TickFlow returned quote for symbol %s outside CN_Equity_A", symbol)
		}
		if _, duplicate := quotesBySymbol[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow returned duplicate A-share quote for %s", symbol)
		}
		quotesBySymbol[symbol] = quote
	}

	fetchedAt := providerNowUTC()
	location := providerMarketLocation()
	snapshot := &model.MarketBreadthSnapshot{
		Market: "cn_a_share", TotalSecurities: universe.SymbolCount, CoveredSecurities: len(quotesBySymbol),
		ExcludedNonAShareCount: len(excluded),
		Source:                 p.Name(), SourceVersion: tickflowVersion + "-market-breadth-v1",
		FetchedAt: fetchedAt, QualityStatus: model.QualityValid,
	}
	degrade := func(reason string) {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, reason)
	}
	if len(excluded) > 0 {
		degrade("provider_universe_contains_non_common_equities_excluded")
	}
	amountTotal := 0.0
	amountCoverage := 0
	timestampCoverage := 0
	var oldestQuoteTime, newestQuoteTime *time.Time
	reportDate := ""
	limitUpCount, limitDownCount := 0, 0
	limitCountsComplete := snapshot.CoveredSecurities == snapshot.TotalSecurities
	if snapshot.CoveredSecurities+snapshot.ExcludedNonAShareCount < snapshot.TotalSecurities {
		degrade("provider_quote_coverage_incomplete")
	}

	for _, symbol := range symbols {
		quote, exists := quotesBySymbol[symbol]
		if !exists {
			continue
		}
		quoteTime := tickflowProviderQuoteTime(quote.Timestamp, fetchedAt)
		if quoteTime == nil {
			degrade("provider_quote_timestamp_missing_or_invalid")
		} else {
			timestampCoverage++
			date := quoteTime.In(location).Format("2006-01-02")
			if reportDate == "" {
				reportDate = date
			} else if reportDate != date {
				return nil, fmt.Errorf("TickFlow A-share quotes span multiple report dates: %s and %s", reportDate, date)
			}
			if oldestQuoteTime == nil || quoteTime.Before(*oldestQuoteTime) {
				oldest := quoteTime.UTC()
				oldestQuoteTime = &oldest
			}
			if newestQuoteTime == nil || quoteTime.After(*newestQuoteTime) {
				newest := quoteTime.UTC()
				newestQuoteTime = &newest
			}
		}

		priceValid := quote.LastPrice != nil && quote.PrevClose != nil &&
			tickflowPositiveFinite(*quote.LastPrice) && tickflowPositiveFinite(*quote.PrevClose)
		if !priceValid {
			snapshot.UnclassifiedCount++
			degrade("provider_required_price_missing_or_invalid")
			limitCountsComplete = false
		} else {
			switch {
			case *quote.LastPrice > *quote.PrevClose:
				snapshot.AdvancingCount++
			case *quote.LastPrice < *quote.PrevClose:
				snapshot.DecliningCount++
			default:
				snapshot.UnchangedCount++
			}
		}

		if quote.Amount != nil && tickflowNonNegativeFinite(*quote.Amount) {
			amountTotal += *quote.Amount
			if math.IsNaN(amountTotal) || math.IsInf(amountTotal, 0) {
				return nil, errors.New("TickFlow A-share total amount overflow")
			}
			amountCoverage++
		} else {
			degrade("provider_amount_missing_or_invalid")
		}

		// TickFlow Quote 扩展字段不保证带涨跌停价，按原 Python 适配器的 A 股规则推导。
		// 主板证券若缺少名称，就无法判断 ST 状态；此时不推测涨跌停比例。
		if !priceValid {
			limitCountsComplete = false
			continue
		}
		name := strings.TrimSpace(quote.Name)
		if name == "" {
			if rawName, exists := quote.Ext["name"]; exists {
				_ = json.Unmarshal(rawName, &name)
				name = strings.TrimSpace(name)
			}
		}
		ratio, ratioKnown := tickflowLimitRatio(symbol, name)
		if !ratioKnown {
			limitCountsComplete = false
			continue
		}
		limitUp, limitUpTolerance, validLimitUp := tickflowLimitPrice(*quote.PrevClose, ratio, true)
		limitDown, limitDownTolerance, validLimitDown := tickflowLimitPrice(*quote.PrevClose, ratio, false)
		if !validLimitUp || !validLimitDown {
			limitCountsComplete = false
			continue
		}
		if math.Abs(*quote.LastPrice-limitUp) <= limitUpTolerance {
			limitUpCount++
		}
		if math.Abs(*quote.LastPrice-limitDown) <= limitDownTolerance {
			limitDownCount++
		}
	}
	if reportDate == "" {
		degrade("provider_quote_timestamp_missing_or_invalid")
	}
	snapshot.QuoteTimestampCoverageCount = timestampCoverage
	snapshot.OldestQuoteTime = oldestQuoteTime
	snapshot.NewestQuoteTime = newestQuoteTime
	if timestampCoverage != snapshot.CoveredSecurities {
		degrade("provider_quote_timestamp_coverage_incomplete")
	}
	if oldestQuoteTime != nil && newestQuoteTime != nil && newestQuoteTime.Sub(*oldestQuoteTime) > tickflowBreadthMaxQuoteTimestampSpread {
		degrade("provider_quote_timestamp_spread_exceeds_10_minutes")
	}
	if !limitCountsComplete {
		degrade("provider_limit_counts_unavailable_or_incomplete")
	}
	snapshot.ProviderReportDate = reportDate
	snapshot.AmountCoverageCount = amountCoverage
	if amountCoverage == snapshot.TotalSecurities && snapshot.CoveredSecurities == snapshot.TotalSecurities {
		snapshot.TotalAmountCNY = &amountTotal
	} else {
		// 金额有缺失时不把部分累加值暴露为全市场成交额。
		snapshot.TotalAmountCNY = nil
	}
	if limitCountsComplete {
		snapshot.LimitUpCount = &limitUpCount
		snapshot.LimitDownCount = &limitDownCount
	}
	return snapshot, nil
}

func (p *TickFlow) FetchSectorRankings(ctx context.Context, rawCategory string, limit int) (*model.SectorRankingSnapshot, error) {
	category := strings.ToLower(strings.TrimSpace(rawCategory))
	if category != "industry" {
		return nil, fmt.Errorf("TickFlow supports only SW1 industry rankings, got category %q", rawCategory)
	}
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	if p.apiKey == "" {
		return nil, errors.New("TickFlow SW1 sector rankings require TICKFLOW_API_KEY")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		return nil, errors.New("TickFlow SW1 sector ranking limit must not exceed 100")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 从官方证券池目录发现 SW1 行业分类，避免硬编码行业列表。
	universeListRaw, err := p.getJSON(ctx, p.apiURL, "/v1/universes", nil, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow universe-list request: %w", err)
	}
	universeListData, err := tickflowResponseData(universeListRaw)
	if err != nil {
		return nil, err
	}
	var universeSummaries []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		SymbolCount int    `json:"symbol_count"`
	}
	if err := json.Unmarshal(universeListData, &universeSummaries); err != nil {
		return nil, fmt.Errorf("decode TickFlow universe list: %w", err)
	}
	summaries := make(map[string]struct {
		ID          string
		Name        string
		SymbolCount int
	}, len(universeSummaries))
	sw1IDs := make([]string, 0, 40)
	for _, item := range universeSummaries {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, duplicate := summaries[id]; duplicate {
			return nil, fmt.Errorf("TickFlow universe list contains duplicate ID %s", id)
		}
		summaries[id] = struct {
			ID          string
			Name        string
			SymbolCount int
		}{ID: id, Name: strings.TrimSpace(item.Name), SymbolCount: item.SymbolCount}
		if strings.HasPrefix(id, "CN_Equity_SW1_") && strings.HasPrefix(strings.TrimSpace(item.Name), "SW1") {
			sw1IDs = append(sw1IDs, id)
		}
	}
	if len(sw1IDs) == 0 {
		return nil, errors.New("TickFlow returned no CN_Equity_SW1_* universes")
	}
	sort.Strings(sw1IDs)

	// 读取 A 股全集作为证券代码白名单，避免把海外证券或指数混入行业收益率。
	universeRaw, err := p.getJSON(ctx, p.apiURL, "/v1/universes/CN_Equity_A", nil, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow A-share universe request: %w", err)
	}
	universeData, err := tickflowResponseData(universeRaw)
	if err != nil {
		return nil, err
	}
	var shareUniverse struct {
		ID          string   `json:"id"`
		SymbolCount int      `json:"symbol_count"`
		Symbols     []string `json:"symbols"`
	}
	if err := json.Unmarshal(universeData, &shareUniverse); err != nil {
		return nil, fmt.Errorf("decode TickFlow A-share universe: %w", err)
	}
	if shareUniverse.ID != "CN_Equity_A" || shareUniverse.SymbolCount <= 0 ||
		len(shareUniverse.Symbols) != shareUniverse.SymbolCount {
		return nil, fmt.Errorf("TickFlow A-share universe metadata is incomplete: id=%q count=%d symbols=%d",
			shareUniverse.ID, shareUniverse.SymbolCount, len(shareUniverse.Symbols))
	}
	const maxUniverseSecurities = 20000
	if shareUniverse.SymbolCount > maxUniverseSecurities {
		return nil, fmt.Errorf("TickFlow A-share universe count %d exceeds safety limit %d",
			shareUniverse.SymbolCount, maxUniverseSecurities)
	}
	expectedSymbols := make(map[string]struct{}, len(shareUniverse.Symbols))
	excludedSymbols := make(map[string]struct{})
	for _, rawSymbol := range shareUniverse.Symbols {
		symbol, supported, normalizeErr := tickflowClassifyUniverseSymbol(rawSymbol)
		if normalizeErr != nil {
			return nil, fmt.Errorf("TickFlow A-share universe contains invalid symbol %q: %w", rawSymbol, normalizeErr)
		}
		if _, duplicate := expectedSymbols[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow A-share universe contains duplicate symbol %s", symbol)
		}
		if _, duplicate := excludedSymbols[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow A-share universe contains duplicate symbol %s", symbol)
		}
		if !supported {
			excludedSymbols[symbol] = struct{}{}
			continue
		}
		expectedSymbols[symbol] = struct{}{}
	}
	if len(expectedSymbols)+len(excludedSymbols) != shareUniverse.SymbolCount {
		return nil, fmt.Errorf("TickFlow A-share universe unique count mismatch: expected=%d actual=%d",
			shareUniverse.SymbolCount, len(expectedSymbols)+len(excludedSymbols))
	}

	batchRaw, err := p.postJSON(ctx, p.apiURL, "/v1/universes/batch", map[string]any{"ids": sw1IDs}, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow SW1 universe-batch request: %w", err)
	}
	batchData, err := tickflowResponseData(batchRaw)
	if err != nil {
		return nil, err
	}
	var details map[string]struct {
		ID          string   `json:"id"`
		SymbolCount int      `json:"symbol_count"`
		Symbols     []string `json:"symbols"`
	}
	if err := json.Unmarshal(batchData, &details); err != nil {
		return nil, fmt.Errorf("decode TickFlow SW1 universe details: %w", err)
	}
	if len(details) != len(sw1IDs) {
		return nil, fmt.Errorf("TickFlow SW1 detail coverage mismatch: returned=%d requested=%d", len(details), len(sw1IDs))
	}

	// Universe ID is the stable identity. Display names are not guaranteed unique
	// in the upstream catalog and must never be used as a grouping key.
	industrySymbols := make(map[string]map[string]struct{}, len(sw1IDs))
	industryNames := make(map[string]string, len(sw1IDs))
	symbolIndustry := make(map[string]string, shareUniverse.SymbolCount)
	outsideCurrentAShareSymbols := make(map[string]struct{})
	for _, id := range sw1IDs {
		summary := summaries[id]
		detail, ok := details[id]
		if !ok {
			return nil, fmt.Errorf("TickFlow SW1 universe detail is missing %s", id)
		}
		if detail.ID != "" && detail.ID != id {
			return nil, fmt.Errorf("TickFlow SW1 detail ID mismatch: requested=%s returned=%s", id, detail.ID)
		}
		if detail.SymbolCount <= 0 || len(detail.Symbols) != detail.SymbolCount {
			return nil, fmt.Errorf("TickFlow SW1 universe %s is incomplete: count=%d symbols=%d",
				id, detail.SymbolCount, len(detail.Symbols))
		}
		if summary.SymbolCount > 0 && summary.SymbolCount != detail.SymbolCount {
			return nil, fmt.Errorf("TickFlow SW1 universe %s summary/detail count mismatch: summary=%d detail=%d",
				id, summary.SymbolCount, detail.SymbolCount)
		}
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(summary.Name), "SW1"))
		if name == "" {
			return nil, fmt.Errorf("TickFlow SW1 universe %s has no industry name", id)
		}
		if existingName, exists := industryNames[id]; exists && existingName != name {
			return nil, fmt.Errorf("TickFlow SW1 universe %s changed industry name within one snapshot: %q != %q", id, existingName, name)
		}
		if _, exists := industrySymbols[id]; !exists {
			industrySymbols[id] = make(map[string]struct{}, len(detail.Symbols))
			industryNames[id] = name
		}
		seenIndustrySymbols := make(map[string]struct{}, len(detail.Symbols))
		for _, rawSymbol := range detail.Symbols {
			symbol, supported, normalizeErr := tickflowClassifyUniverseSymbol(rawSymbol)
			if normalizeErr != nil {
				return nil, fmt.Errorf("TickFlow SW1 universe %s contains invalid symbol %q: %w", id, rawSymbol, normalizeErr)
			}
			if !supported {
				if _, knownExcluded := excludedSymbols[symbol]; !knownExcluded {
					return nil, fmt.Errorf("TickFlow SW1 universe %s includes unsupported symbol %s outside CN_Equity_A exclusion set", id, symbol)
				}
				continue
			}
			if _, duplicate := seenIndustrySymbols[symbol]; duplicate {
				return nil, fmt.Errorf("TickFlow SW1 universe %s contains duplicate constituent %s", id, symbol)
			}
			seenIndustrySymbols[symbol] = struct{}{}
			if previousIndustryID, exists := symbolIndustry[symbol]; exists && previousIndustryID != id {
				return nil, fmt.Errorf("TickFlow A-share %s belongs to multiple SW1 universes (%s, %s)",
					symbol, previousIndustryID, id)
			}
			symbolIndustry[symbol] = id
			if _, allowed := expectedSymbols[symbol]; !allowed {
				// SW1 memberships can retain delisted securities after the current
				// A-share universe has removed them. Exclude, count and degrade rather
				// than aborting the entire current-sector snapshot.
				outsideCurrentAShareSymbols[symbol] = struct{}{}
				continue
			}
			industrySymbols[id][symbol] = struct{}{}
		}
	}
	if len(industrySymbols) == 0 {
		return nil, errors.New("TickFlow SW1 universes contain no industry constituents")
	}

	quotesRaw, err := p.getJSON(ctx, p.apiURL, "/v1/quotes",
		url.Values{"universes": []string{"CN_Equity_A"}}, true)
	if err != nil {
		return nil, fmt.Errorf("TickFlow A-share universe quotes request: %w", err)
	}
	quotesData, err := tickflowResponseData(quotesRaw)
	if err != nil {
		return nil, err
	}
	var quotes []tickflowQuotePayload
	if err := json.Unmarshal(quotesData, &quotes); err != nil {
		return nil, fmt.Errorf("decode TickFlow A-share quotes: %w", err)
	}
	if len(quotes) < len(expectedSymbols) {
		return nil, fmt.Errorf("TickFlow A-share quotes coverage mismatch: returned=%d supported_universe=%d",
			len(quotes), len(expectedSymbols))
	}
	quotesBySymbol := make(map[string]tickflowQuotePayload, len(quotes))
	reportDate := ""
	fetchedAt := providerNowUTC()
	location := providerMarketLocation()
	timestampIncomplete := false
	for _, quote := range quotes {
		symbol, supported, normalizeErr := tickflowClassifyUniverseSymbol(quote.Symbol)
		if normalizeErr != nil {
			return nil, fmt.Errorf("TickFlow A-share quote has invalid symbol %q: %w", quote.Symbol, normalizeErr)
		}
		if !supported {
			if _, knownExcluded := excludedSymbols[symbol]; !knownExcluded {
				return nil, fmt.Errorf("TickFlow returned unsupported symbol %s outside CN_Equity_A exclusion set", symbol)
			}
			continue
		}
		if _, allowed := expectedSymbols[symbol]; !allowed {
			return nil, fmt.Errorf("TickFlow returned quote for %s outside CN_Equity_A", symbol)
		}
		if _, duplicate := quotesBySymbol[symbol]; duplicate {
			return nil, fmt.Errorf("TickFlow returned duplicate A-share quote for %s", symbol)
		}
		quotesBySymbol[symbol] = quote
		quoteTime := tickflowProviderQuoteTime(quote.Timestamp, fetchedAt)
		if quoteTime == nil {
			timestampIncomplete = true
			continue
		}
		date := quoteTime.In(location).Format("2006-01-02")
		if reportDate == "" {
			reportDate = date
		} else if date != reportDate {
			return nil, fmt.Errorf("TickFlow A-share quotes span multiple report dates: %s and %s", reportDate, date)
		}
	}
	if len(quotesBySymbol) != len(expectedSymbols) {
		return nil, fmt.Errorf("TickFlow A-share unique quote coverage mismatch: returned=%d supported_universe=%d",
			len(quotesBySymbol), len(expectedSymbols))
	}
	if reportDate == "" {
		return nil, errors.New("TickFlow A-share quotes contain no valid provider timestamp for an industry report date")
	}
	for symbol := range expectedSymbols {
		if _, ok := quotesBySymbol[symbol]; !ok {
			return nil, fmt.Errorf("TickFlow A-share quote is missing universe member %s", symbol)
		}
	}

	type industryValue struct {
		id              string
		name            string
		changeTotal     float64
		changeCount     int
		advancingCount  int
		decliningCount  int
		partialCoverage bool
	}
	industries := make([]industryValue, 0, len(industrySymbols))
	industriesWithoutUsableChanges := 0
	for id, symbols := range industrySymbols {
		name := industryNames[id]
		value := industryValue{id: id, name: name}
		for symbol := range symbols {
			quote := quotesBySymbol[symbol]
			last, prev := quote.LastPrice, quote.PrevClose
			if last == nil || prev == nil || !tickflowPositiveFinite(*last) || !tickflowPositiveFinite(*prev) {
				value.partialCoverage = true
				continue
			}
			changePercent, hasChange := 0.0, false
			if raw, exists := quote.Ext["change_pct"]; exists {
				if parsed, parseErr := tickflowFloat(raw); parseErr == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
					changePercent, hasChange = parsed*100, true
				}
			}
			if !hasChange {
				changePercent = (*last - *prev) / *prev * 100
			}
			if math.IsNaN(changePercent) || math.IsInf(changePercent, 0) {
				value.partialCoverage = true
				continue
			}
			value.changeTotal += changePercent
			if math.IsNaN(value.changeTotal) || math.IsInf(value.changeTotal, 0) {
				return nil, fmt.Errorf("TickFlow SW1 industry %s change average overflow", name)
			}
			value.changeCount++
			switch {
			case *last > *prev:
				value.advancingCount++
			case *last < *prev:
				value.decliningCount++
			}
		}
		if value.changeCount == 0 {
			industriesWithoutUsableChanges++
			continue
		}
		industries = append(industries, value)
	}
	if len(industries) == 0 {
		return nil, errors.New("TickFlow SW1 sector rankings contain no valid constituent quote changes")
	}
	sort.Slice(industries, func(i, j int) bool {
		left := industries[i].changeTotal / float64(industries[i].changeCount)
		right := industries[j].changeTotal / float64(industries[j].changeCount)
		if left == right {
			if industries[i].name == industries[j].name {
				return industries[i].id < industries[j].id
			}
			return industries[i].name < industries[j].name
		}
		return left > right
	})
	snapshot := &model.SectorRankingSnapshot{
		Category: category, Total: len(industrySymbols),
		ProviderReturned: len(industrySymbols), ExcludedRows: industriesWithoutUsableChanges,
		ExcludedNonAShareCount: len(excludedSymbols) + len(outsideCurrentAShareSymbols),
		Source:                 p.Name(), SourceVersion: tickflowVersion + "-sw1-sector-rankings-v1", FetchedAt: fetchedAt,
		QualityStatus: model.QualityDegraded,
		QualityReasons: []string{
			"provider_snapshot_time_not_exposed_for_aggregated_sector",
			"sector_change_percent_is_average_of_constituent_changes",
			"sector_rankings_collected_non_atomically",
		},
		Items: make([]model.SectorRanking, 0, min(limit, len(industries))),
	}
	if len(excludedSymbols) > 0 {
		snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, "provider_universe_contains_non_common_equities_excluded")
	}
	if len(outsideCurrentAShareSymbols) > 0 {
		snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, "provider_sw1_constituents_outside_current_a_share_universe_excluded")
	}
	if timestampIncomplete {
		snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, "one_or_more_quote_timestamps_missing_or_invalid")
	}
	if industriesWithoutUsableChanges > 0 {
		snapshot.QualityReasons = appendTickflowUniqueReason(
			snapshot.QualityReasons, "one_or_more_industries_omitted_without_valid_constituent_quote_changes",
		)
	}
	for i, item := range industries {
		if i >= limit {
			break
		}
		averageChange := item.changeTotal / float64(item.changeCount)
		reasons := []string{
			"sector_change_percent_is_average_of_constituent_changes",
			"provider_snapshot_time_not_exposed_for_aggregated_sector",
		}
		if timestampIncomplete {
			reasons = appendTickflowUniqueReason(reasons, "one_or_more_quote_timestamps_missing_or_invalid")
		}
		if item.partialCoverage {
			reasons = appendTickflowUniqueReason(reasons, "sector_constituent_quote_coverage_partial")
			snapshot.QualityReasons = appendTickflowUniqueReason(snapshot.QualityReasons, "one_or_more_industry_constituent_quotes_missing_or_invalid")
		}
		advancing, declining := item.advancingCount, item.decliningCount
		snapshot.Items = append(snapshot.Items, model.SectorRanking{
			Rank: i + 1, Code: item.id, Name: item.name, Category: category,
			ChangePercent: &averageChange, AmountUnit: "unknown",
			AdvancingCount: &advancing, DecliningCount: &declining,
			Source: p.Name(), SourceVersion: snapshot.SourceVersion, FetchedAt: fetchedAt,
			ProviderReportDate: reportDate, QualityStatus: model.QualityDegraded, QualityReasons: reasons,
		})
	}
	return snapshot, nil
}

// FetchSectorRankingsDirection adds a bottom SW1 ranking. It requires the complete industry set,
// because reversing a top-N slice would not produce the actual bottom-N sectors.
func (p *TickFlow) FetchSectorRankingsDirection(ctx context.Context, rawCategory, rawDirection string, limit int) (*model.SectorRankingSnapshot, error) {
	direction := strings.ToLower(strings.TrimSpace(rawDirection))
	if direction == "" {
		direction = "up"
	}
	if direction != "up" && direction != "down" {
		return nil, fmt.Errorf("TickFlow sector ranking direction must be up or down, got %q", rawDirection)
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		return nil, errors.New("TickFlow SW1 sector ranking limit must not exceed 100")
	}
	fetchLimit := limit
	if direction == "down" {
		fetchLimit = 100
	}
	snapshot, err := p.FetchSectorRankings(ctx, rawCategory, fetchLimit)
	if err != nil {
		return nil, err
	}
	if direction == "down" && snapshot.Total != len(snapshot.Items) {
		return nil, fmt.Errorf("TickFlow cannot provide a complete SW1 bottom ranking: total=%d returned=%d", snapshot.Total, len(snapshot.Items))
	}
	if err := sortSectorRankingSnapshot(snapshot, direction); err != nil {
		return nil, err
	}
	if len(snapshot.Items) > limit {
		snapshot.Items = snapshot.Items[:limit]
	}
	return snapshot, nil
}

func (p *TickFlow) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	symbol, err := tickflowDomesticSymbol(rawSymbol)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("unsupported TickFlow adjustment %q", adjustment)
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return nil, fmt.Errorf("invalid TickFlow start date %q", startDate)
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return nil, fmt.Errorf("invalid TickFlow end date %q", endDate)
	}
	if start.After(end) {
		return nil, errors.New("TickFlow start date must not be after end date")
	}
	loc := providerMarketLocation()
	if end.Format("2006-01-02") > providerNowUTC().In(loc).Format("2006-01-02") {
		return nil, errors.New("TickFlow end date must not be after today in Asia/Shanghai")
	}
	if limit <= 0 {
		limit = 120
	}
	if limit > 2000 {
		return nil, errors.New("TickFlow daily-bar limit must not exceed 2000")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL, authenticated := p.freeAPIURL, false
	if p.apiKey != "" {
		baseURL, authenticated = p.apiURL, true
	} else {
		if err := p.waitForFreeRateLimit(ctx); err != nil {
			return nil, err
		}
	}
	startMS := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc).UnixMilli()
	endMS := time.Date(end.Year(), end.Month(), end.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), loc).UnixMilli()
	params := url.Values{
		"symbol":     []string{symbol},
		"period":     []string{"1d"},
		"count":      []string{strconv.Itoa(limit)},
		"start_time": []string{strconv.FormatInt(startMS, 10)},
		"end_time":   []string{strconv.FormatInt(endMS, 10)},
		"adjust":     []string{adjust},
	}
	raw, err := p.getJSON(ctx, baseURL, "/v1/klines", params, authenticated)
	if err != nil {
		addProviderParseIssue(ctx, -1, "provider_response", "response", "request_error", "successful TickFlow K-line response", "http_or_transport_error", "", "TickFlow K-line request did not produce a successful response")
		return nil, fmt.Errorf("TickFlow daily K-line request: %w", err)
	}
	dataRaw, err := tickflowResponseData(raw)
	if err != nil {
		addTickflowDailyEnvelopeIssue(ctx, raw)
		return nil, err
	}
	var data struct {
		Timestamp []json.RawMessage `json:"timestamp"`
		Open      []json.RawMessage `json:"open"`
		High      []json.RawMessage `json:"high"`
		Low       []json.RawMessage `json:"low"`
		Close     []json.RawMessage `json:"close"`
		Volume    []json.RawMessage `json:"volume"`
		Amount    []json.RawMessage `json:"amount"`
		PrevClose []json.RawMessage `json:"prev_close"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		addProviderParseIssue(ctx, -1, "daily_bars", "data", "decode_error", "K-line data object with timestamp and value arrays", "json", providerJSONPreview(dataRaw), "TickFlow K-line data payload could not be decoded")
		return nil, fmt.Errorf("decode TickFlow K-line data: %w", err)
	}
	n := len(data.Timestamp)
	if n == 0 {
		addProviderParseIssue(ctx, -1, "daily_bars", "timestamp", "empty_result", "at least one timestamp", "array", "0 rows", "TickFlow returned an empty daily K-line series")
		return nil, errors.New("TickFlow returned no daily K-line rows")
	}
	for name, length := range map[string]int{"open": len(data.Open), "high": len(data.High), "low": len(data.Low), "close": len(data.Close)} {
		if length != n {
			addProviderParseIssue(ctx, -1, name, name, "array_length_mismatch", fmt.Sprintf("length %d matching timestamp", n), "array", strconv.Itoa(length), "TickFlow K-line required field array length does not match timestamp")
			return nil, fmt.Errorf("TickFlow K-line %s length %d does not match timestamp length %d", name, length, n)
		}
	}
	volumeArrayUsable := len(data.Volume) == n
	volumeRawUnit := "unknown"
	if volumeArrayUsable {
		volumeRawUnit = "hands"
	}
	if !volumeArrayUsable {
		addProviderParseIssue(ctx, -1, "volume", "volume", "optional_array_unavailable",
			fmt.Sprintf("optional array with %d entries", n), "array",
			fmt.Sprintf("length=%d", len(data.Volume)),
			"TickFlow volume array is missing or misaligned; valid OHLC rows will be retained without volume")
	}
	amountArrayUsable := len(data.Amount) == n
	if !amountArrayUsable && len(data.Amount) > 0 {
		addProviderParseIssue(ctx, -1, "amount", "amount", "optional_array_unavailable",
			fmt.Sprintf("optional array with %d entries", n), "array",
			fmt.Sprintf("length=%d", len(data.Amount)),
			"TickFlow amount array is misaligned; valid OHLC rows will be retained without amount")
	}
	prevCloseArrayUsable := len(data.PrevClose) == n
	if !prevCloseArrayUsable && len(data.PrevClose) > 0 {
		addProviderParseIssue(ctx, -1, "prev_close", "prev_close", "optional_array_unavailable",
			fmt.Sprintf("optional array with %d entries", n), "array",
			fmt.Sprintf("length=%d", len(data.PrevClose)),
			"TickFlow previous-close array is misaligned; change percent will be omitted or derived chronologically")
	}
	fetchedAt := providerNowUTC()
	out := make([]model.DailyBar, 0, n)
	seen := make(map[string]struct{}, n)
	for i := 0; i < n; i++ {
		timestamp, err := tickflowInt64(data.Timestamp[i])
		if err != nil || timestamp <= 0 {
			addProviderParseIssue(ctx, i, "trade_date", "timestamp", "invalid_timestamp", "positive Unix millisecond timestamp", providerJSONValueType(data.Timestamp[i]), providerJSONPreview(data.Timestamp[i]), "TickFlow K-line timestamp cannot be parsed")
			return nil, fmt.Errorf("TickFlow K-line row %d has invalid timestamp", i)
		}
		tradeDate := time.UnixMilli(timestamp).In(loc).Format("2006-01-02")
		if tradeDate < start.Format("2006-01-02") || tradeDate > end.Format("2006-01-02") {
			addProviderParseIssue(ctx, i, "trade_date", "timestamp", "date_out_of_requested_range", "date within requested range", "timestamp", tradeDate, "TickFlow K-line date is outside the requested range")
			return nil, fmt.Errorf("TickFlow K-line row %d date %s is outside requested range", i, tradeDate)
		}
		if _, duplicate := seen[tradeDate]; duplicate {
			addProviderParseIssue(ctx, i, "trade_date", "timestamp", "duplicate_trade_date", "one daily bar per trade date", "timestamp", tradeDate, "TickFlow returned a duplicate daily-bar trade date")
			return nil, fmt.Errorf("TickFlow returned duplicate trade date %s", tradeDate)
		}
		seen[tradeDate] = struct{}{}
		open, err := tickflowFloat(data.Open[i])
		if err != nil || !tickflowPositiveFinite(open) {
			addProviderParseIssue(ctx, i, "open", "open", "invalid_number", "finite positive price", providerJSONValueType(data.Open[i]), providerJSONPreview(data.Open[i]), "TickFlow K-line price field is invalid")
			return nil, fmt.Errorf("TickFlow invalid open on %s", tradeDate)
		}
		high, err := tickflowFloat(data.High[i])
		if err != nil || !tickflowPositiveFinite(high) {
			addProviderParseIssue(ctx, i, "high", "high", "invalid_number", "finite positive price", providerJSONValueType(data.High[i]), providerJSONPreview(data.High[i]), "TickFlow K-line price field is invalid")
			return nil, fmt.Errorf("TickFlow invalid high on %s", tradeDate)
		}
		low, err := tickflowFloat(data.Low[i])
		if err != nil || !tickflowPositiveFinite(low) {
			addProviderParseIssue(ctx, i, "low", "low", "invalid_number", "finite positive price", providerJSONValueType(data.Low[i]), providerJSONPreview(data.Low[i]), "TickFlow K-line price field is invalid")
			return nil, fmt.Errorf("TickFlow invalid low on %s", tradeDate)
		}
		closePrice, err := tickflowFloat(data.Close[i])
		if err != nil || !tickflowPositiveFinite(closePrice) {
			addProviderParseIssue(ctx, i, "close", "close", "invalid_number", "finite positive price", providerJSONValueType(data.Close[i]), providerJSONPreview(data.Close[i]), "TickFlow K-line price field is invalid")
			return nil, fmt.Errorf("TickFlow invalid close on %s", tradeDate)
		}
		if low > high || open < low || open > high || closePrice < low || closePrice > high {
			addProviderParseIssue(ctx, i, "ohlc", "open/high/low/close", "ohlc_invariant_violation", "low <= open/close <= high", "number", "", "TickFlow K-line OHLC values violate price range")
			return nil, fmt.Errorf("TickFlow OHLC invariant failed on %s", tradeDate)
		}
		var rawVolume float64
		var volumeRaw json.RawMessage
		var volumeParseErr error
		if volumeArrayUsable {
			volumeRaw = data.Volume[i]
			rawVolume, volumeParseErr = tickflowFloat(volumeRaw)
		} else {
			volumeParseErr = errors.New("TickFlow volume array is unavailable")
		}
		var volumeExactRaw, amountExactRaw json.RawMessage
		if volumeArrayUsable {
			volumeExactRaw = data.Volume[i]
		}
		if amountArrayUsable {
			amountExactRaw = data.Amount[i]
		}
		volumeErr := volumeParseErr
		var volume *int64
		quality := model.QualityValid
		var reasons []string
		if volumeErr == nil {
			if normalized, convertErr := normalize.HandsToShares(rawVolume); convertErr == nil {
				volume = &normalized
			} else {
				volumeErr = convertErr
			}
		}
		if volumeErr != nil {
			// 成交量不是价格日线的核心事实；单位或数值无法确认时只舍弃成交量。
			quality = model.QualityDegraded
			reasons = append(reasons, "volume_missing_or_invalid")
			addProviderParseIssue(ctx, i, "volume", "volume", "invalid_optional_value", "finite non-negative integer hands when available", providerJSONValueType(volumeRaw), providerJSONPreview(volumeRaw), "TickFlow K-line volume is invalid or unavailable; OHLC is retained")
		}

		var amount, rawAmount *float64
		amountUnit, rawAmountUnit, rawAmountField := "unknown", "", ""
		if amountArrayUsable && len(bytesTrim(data.Amount[i])) > 0 && string(bytesTrim(data.Amount[i])) != "null" {
			value, parseErr := tickflowFloat(data.Amount[i])
			if parseErr != nil || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
				quality = model.QualityDegraded
				reasons = append(reasons, "amount_missing_or_invalid")
				addProviderParseIssue(ctx, i, "amount", "amount", "invalid_optional_number", "finite non-negative CNY amount", providerJSONValueType(data.Amount[i]), providerJSONPreview(data.Amount[i]), "TickFlow K-line amount is invalid and has been omitted")
			} else {
				amount, rawAmount = &value, &value
				amountUnit, rawAmountUnit, rawAmountField = "CNY", "CNY", "amount"
			}
		} else {
			quality = model.QualityDegraded
			reasons = append(reasons, "amount_missing_from_provider", "amount_unit_unknown_because_amount_missing")
			addProviderParseIssue(ctx, i, "amount", "amount", "missing_optional_value", "optional finite non-negative CNY amount when exposed", "missing", "", "TickFlow K-line amount is not exposed for this row")
		}
		var pct *float64
		if prevCloseArrayUsable {
			prev, parseErr := tickflowFloat(data.PrevClose[i])
			if parseErr == nil && tickflowPositiveFinite(prev) {
				value := (closePrice - prev) / prev * 100
				if !math.IsNaN(value) && !math.IsInf(value, 0) {
					pct = &value
				}
			}
			if pct == nil {
				if parseErr != nil || !tickflowPositiveFinite(prev) {
					addProviderParseIssue(ctx, i, "prev_close", "prev_close", "invalid_optional_number", "finite positive previous close", providerJSONValueType(data.PrevClose[i]), providerJSONPreview(data.PrevClose[i]), "TickFlow K-line previous close is invalid; change percent omitted")
				}
				quality = model.QualityDegraded
				reasons = append(reasons, "provider_change_percent_missing_or_invalid")
			}
		} else {
			quality = model.QualityDegraded
			reasons = append(reasons, "provider_change_percent_missing_or_invalid")
			addProviderParseIssue(ctx, i, "prev_close", "prev_close", "not_exposed_by_provider_contract", "provider previous close when exposed", "missing", "", "TickFlow K-line response does not expose a usable previous close; change percent requires chronological-close derivation")
		}
		out = append(out, model.DailyBar{
			Symbol: symbol, TradeDate: tradeDate, Period: "1d",
			Open: open, High: high, Low: low, Close: closePrice, Volume: volume,
			Amount: amount, ChangePercent: pct, AdjustmentBasis: adjustment,
			AdjustmentMethod: "tickflow_api_" + adjust,
			Source:           p.Name(), SourceVersion: tickflowVersion,
			FetchedAt: fetchedAt, NormalizedAt: providerNowUTC(),
			RawVolume: float64PointerIfValid(rawVolume, volumeParseErr == nil), RawVolumeUnit: volumeRawUnit,
			RawAmount: rawAmount, RawAmountUnit: rawAmountUnit, RawAmountField: rawAmountField,
			VolumeUnit: optionalVolumeUnit(volume, "shares"), AmountUnit: amountUnit, QualityStatus: quality, QualityReasons: reasons,
			NormalizationVer: normalize.Version,
			ExactValues:      dailyBarExactValuesFromJSON(data.Open[i], data.High[i], data.Low[i], data.Close[i], volumeExactRaw, amountExactRaw, rawAmountUnit, amountUnit),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TradeDate < out[j].TradeDate })
	if !prevCloseArrayUsable {
		// 仅在排序后用前一个自然时间顺序的收盘价回算，避免上游倒序返回时算反涨跌幅。
		// 这种回算无法替代供应商原始涨跌幅，所有受影响记录明确降级。
		for i := range out {
			if i == 0 {
				out[i].QualityStatus = model.QualityDegraded
				out[i].QualityReasons = appendTickflowUniqueReason(out[i].QualityReasons, "provider_change_percent_unavailable_for_first_bar")
				continue
			}
			previousClose := out[i-1].Close
			if !tickflowPositiveFinite(previousClose) || !tickflowPositiveFinite(out[i].Close) {
				out[i].ChangePercent = nil
				out[i].QualityStatus = model.QualityDegraded
				out[i].QualityReasons = appendTickflowUniqueReason(out[i].QualityReasons, "provider_change_percent_derived_from_previous_chronological_close_unavailable")
				continue
			}
			changePercent := (out[i].Close - previousClose) / previousClose * 100
			if math.IsNaN(changePercent) || math.IsInf(changePercent, 0) {
				out[i].ChangePercent = nil
				out[i].QualityStatus = model.QualityDegraded
				out[i].QualityReasons = appendTickflowUniqueReason(out[i].QualityReasons, "provider_change_percent_derived_from_previous_chronological_close_unavailable")
				continue
			}
			out[i].ChangePercent = &changePercent
			out[i].QualityStatus = model.QualityDegraded
			out[i].QualityReasons = appendTickflowUniqueReason(out[i].QualityReasons, "provider_change_percent_derived_from_previous_chronological_close")
		}
	}
	return normalizeProviderDailyBarsWithReport(ctx, symbol, start.Format("2006-01-02"), end.Format("2006-01-02"), limit, out, 0)
}

func (p *TickFlow) getJSON(ctx context.Context, baseURL, path string, query url.Values, authenticated bool) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MarketDataService/1.0")
	if authenticated && p.apiKey != "" {
		req.Header.Set("x-api-key", p.apiKey)
	}
	doer := p.publicHTTPDoer
	if authenticated {
		doer = p.authenticatedHTTPDoer
	}
	if doer == nil {
		return nil, errors.New("TickFlow HTTP executor is not configured")
	}
	resp, err := doer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, p.tickflowHTTPStatusError(resp)
	}
	return readBoundedBody(resp.Body, maxProviderPayloadBytes)
}

func (p *TickFlow) postJSON(ctx context.Context, baseURL, path string, payload any, authenticated bool) ([]byte, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("TickFlow HTTP client is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode TickFlow request body: %w", err)
	}
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "MarketDataService/1.0")
	if authenticated && p.apiKey != "" {
		req.Header.Set("x-api-key", p.apiKey)
	}
	doer := p.publicHTTPDoer
	if authenticated {
		doer = p.authenticatedHTTPDoer
	}
	if doer == nil {
		return nil, errors.New("TickFlow HTTP executor is not configured")
	}
	resp, err := doer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, p.tickflowHTTPStatusError(resp)
	}
	return readBoundedBody(resp.Body, maxProviderPayloadBytes)
}

func (p *TickFlow) tickflowHTTPStatusError(resp *http.Response) error {
	if resp == nil {
		return errors.New("TickFlow HTTP request failed without a response")
	}
	const maxErrorBodyBytes = 2048
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes+1))
	truncated := len(body) > maxErrorBodyBytes
	if truncated {
		body = body[:maxErrorBodyBytes]
	}
	sample := strings.ToValidUTF8(strings.TrimSpace(string(body)), "�")
	sample = truncateDiagnosticPreview(sample, maxErrorBodyBytes)
	if p != nil && p.apiKey != "" {
		sample = strings.ReplaceAll(sample, p.apiKey, "[REDACTED]")
	}
	if sample == "" {
		return fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	if truncated {
		sample += "…[truncated]"
	}
	return fmt.Errorf("HTTP status %d: %s", resp.StatusCode, sample)
}

func (p *TickFlow) waitForFreeRateLimit(ctx context.Context) error {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	if !p.lastFreeCall.IsZero() {
		delay := time.Until(p.lastFreeCall.Add(time.Second))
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
	p.lastFreeCall = time.Now()
	return nil
}

// tickflowClassifyUniverseSymbol 区分无效代码与上游证券池中可识别但非普通 A 股的成员。
func tickflowClassifyUniverseSymbol(raw string) (string, bool, error) {
	symbol, err := normalize.NormalizeSymbol(raw)
	if err != nil {
		return "", false, err
	}
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 || (parts[1] != "SH" && parts[1] != "SZ" && parts[1] != "BJ") {
		return "", false, fmt.Errorf("unsupported domestic exchange symbol %q", raw)
	}
	return symbol, isTushareAShareSymbol(symbol), nil
}

func tickflowDomesticSymbol(raw string) (string, error) {
	symbol, err := normalize.NormalizeSymbol(raw)
	if err != nil {
		return "", err
	}
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 || (parts[1] != "SH" && parts[1] != "SZ" && parts[1] != "BJ") {
		return "", fmt.Errorf("TickFlow Go adapter only accepts domestic SH/SZ/BJ securities, got %q", raw)
	}
	if !isTushareAShareSymbol(symbol) {
		return "", fmt.Errorf("TickFlow stock endpoints only support common A-share equities, got %q", raw)
	}
	return symbol, nil
}

func addTickflowDailyEnvelopeIssue(ctx context.Context, raw []byte) {
	var envelope struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Msg     string          `json:"msg"`
		Error   string          `json:"error"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		addProviderParseIssue(ctx, -1, "provider_response", "envelope", "decode_error", "TickFlow response envelope JSON", "json", providerJSONPreview(json.RawMessage(strconv.Quote(string(raw)))), "TickFlow response envelope could not be decoded")
		return
	}
	if envelope.Code != nil && *envelope.Code != 0 || strings.TrimSpace(envelope.Error) != "" {
		addProviderParseIssue(ctx, -1, "provider_response", "code", "provider_error", "provider success code 0", "provider_error", "", "TickFlow rejected the daily K-line request")
		return
	}
	if len(bytesTrim(envelope.Data)) == 0 || string(bytesTrim(envelope.Data)) == "null" {
		addProviderParseIssue(ctx, -1, "daily_bars", "data", "missing_data", "non-null K-line data payload", "missing", "", "TickFlow response envelope did not contain K-line data")
	}
}

func tickflowResponseData(raw []byte) (json.RawMessage, error) {
	var envelope struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Msg     string          `json:"msg"`
		Error   string          `json:"error"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decode TickFlow response envelope: %w", err)
	}
	if envelope.Code != nil && *envelope.Code != 0 {
		message := strings.TrimSpace(envelope.Message)
		if message == "" {
			message = strings.TrimSpace(envelope.Msg)
		}
		if message == "" {
			message = strings.TrimSpace(envelope.Error)
		}
		return nil, fmt.Errorf("TickFlow provider error code=%d: %s", *envelope.Code, message)
	}
	if strings.TrimSpace(envelope.Error) != "" {
		return nil, fmt.Errorf("TickFlow provider error: %s", strings.TrimSpace(envelope.Error))
	}
	if len(bytesTrim(envelope.Data)) == 0 || string(bytesTrim(envelope.Data)) == "null" {
		msg := strings.TrimSpace(envelope.Message)
		if msg == "" {
			msg = strings.TrimSpace(envelope.Msg)
		}
		return nil, fmt.Errorf("TickFlow response has no data: %s", msg)
	}
	return envelope.Data, nil
}

func tickflowFloat(raw json.RawMessage) (float64, error) {
	raw = json.RawMessage(bytesTrim(raw))
	if len(raw) == 0 || string(raw) == "null" {
		return 0, errors.New("empty TickFlow number")
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return 0, errors.New("empty TickFlow number")
		}
		return strconv.ParseFloat(strings.TrimSpace(s), 64)
	}
	return strconv.ParseFloat(string(raw), 64)
}

func tickflowInt64(raw json.RawMessage) (int64, error) {
	value, err := tickflowFloat(raw)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value ||
		value < -float64(math.MaxInt64) || value >= float64(math.MaxInt64) {
		return 0, errors.New("invalid TickFlow integer")
	}
	return int64(value), nil
}

func appendTickflowUniqueReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

func tickflowNonNegativeFinite(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func tickflowPositiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func bytesTrim(raw []byte) []byte {
	return []byte(strings.TrimSpace(string(raw)))
}

// tickflowProviderQuoteTime 仅接受毫秒 Unix 时间戳；拒绝明显不合理的历史值和未来值。
// 不在这里猜测“过期”阈值，避免把休市、节假日或盘后最后一次有效快照误判成错误。
func tickflowProviderQuoteTime(timestamp int64, reference time.Time) *time.Time {
	const earliestPlausibleTimestamp int64 = 946684800000 // 2000-01-01 00:00:00 UTC
	if timestamp < earliestPlausibleTimestamp || timestamp > reference.Add(5*time.Minute).UnixMilli() {
		return nil
	}
	value := time.UnixMilli(timestamp).UTC()
	return &value
}

// tickflowLimitRatio follows the domestic A-share limit rules used by the original Python adapter.
// Beijing-market rules take precedence, followed by STAR/ChiNext, ST, then the main board.
// Without a main-board name, ST status is unknown, so no limit ratio is inferred.
func tickflowLimitRatio(symbol, name string) (float64, bool) {
	code := strings.Split(strings.ToUpper(strings.TrimSpace(symbol)), ".")[0]
	if len(code) != 6 {
		return 0, false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	if strings.HasPrefix(code, "900") {
		return 0, false
	}
	for _, prefix := range []string{"92", "43", "81", "82", "83", "87", "88"} {
		if strings.HasPrefix(code, prefix) {
			return 0.30, true
		}
	}
	if strings.HasPrefix(code, "688") || strings.HasPrefix(code, "300") {
		return 0.20, true
	}
	name = strings.ToUpper(strings.TrimSpace(name))
	if name == "" {
		return 0, false
	}
	if strings.Contains(name, "ST") {
		return 0.05, true
	}
	return 0.10, true
}

// tickflowLimitPrice reproduces the source adapter's cent-rounding and boundary tolerance.
func tickflowLimitPrice(prevClose, ratio float64, upper bool) (float64, float64, bool) {
	if !tickflowPositiveFinite(prevClose) || !tickflowPositiveFinite(ratio) || ratio >= 1 {
		return 0, 0, false
	}
	rawPrice := prevClose * (1 - ratio)
	if upper {
		rawPrice = prevClose * (1 + ratio)
	}
	if !tickflowPositiveFinite(rawPrice) || math.IsInf(rawPrice*100, 0) {
		return 0, 0, false
	}
	roundedPrice := math.Floor(rawPrice*100+0.5) / 100
	tolerance := math.Round(math.Abs(rawPrice-roundedPrice)*1e10) / 1e10
	if !tickflowPositiveFinite(roundedPrice) || math.IsNaN(tolerance) || math.IsInf(tolerance, 0) {
		return 0, 0, false
	}
	return roundedPrice, tolerance, true
}
