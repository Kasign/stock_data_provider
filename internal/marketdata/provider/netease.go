package provider

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
	"golang.org/x/text/encoding/htmlindex"
)

const neteaseVersion = "netease-history-csv-v1"
const neteaseQuoteVersion = "netease-finance-quote-v1"
const maxNeteaseQuoteBytes = 1 << 20
const neteaseFields = "TCLOSE;HIGH;LOW;TOPEN;LCLOSE;CHG;PCHG;TURNOVER;VOTURNOVER;VATURNOVER"

// Netease reads public quote JSONP and historical CSV endpoints. The endpoints
// are unofficial; historical bars provide raw, unadjusted OHLC only. Provider enablement
// is controlled by providers.json and MARKET_DATA_NETEASE_*_ENABLED settings.

type Netease struct {
	client          *http.Client
	quoteHTTPDoer   HTTPDoer
	historyHTTPDoer HTTPDoer
	quoteURL        string
	historyURL      string
}

func NewNetease(timeout time.Duration, historyURL string) *Netease {
	return NewNeteaseConfigured(timeout, "", historyURL)
}

func NewNeteaseConfigured(timeout time.Duration, quoteURL, historyURL string) *Netease {
	return NewNeteaseConfiguredWithHTTPDoers(timeout, quoteURL, historyURL, nil, nil)
}

// NewNeteaseConfiguredWithHTTPDoers 分别注入报价与历史 CSV 出口；两者可能指向不同 Host。
// 注入执行器由调用方负责超时、目的地址策略、重定向策略和生命周期。
func NewNeteaseConfiguredWithHTTPDoers(timeout time.Duration, quoteURL, historyURL string, quoteDoer, historyDoer HTTPDoer) *Netease {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	if strings.TrimSpace(quoteURL) == "" {
		quoteURL = "https://api.money.126.net/data/feed"
	}
	if strings.TrimSpace(historyURL) == "" {
		historyURL = "https://quotes.money.163.com/service/chddata.html"
	}
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if quoteDoer == nil {
		quoteDoer = client
	}
	if historyDoer == nil {
		historyDoer = client
	}
	return &Netease{
		client:          client,
		quoteHTTPDoer:   quoteDoer,
		historyHTTPDoer: historyDoer,
		quoteURL:        strings.TrimRight(strings.TrimSpace(quoteURL), "/"),
		historyURL:      strings.TrimSpace(historyURL),
	}
}

func (p *Netease) Name() string { return "netease" }

// FetchQuote uses NetEase's JSONP quote endpoint and validates the provider echo.
func (p *Netease) FetchQuote(ctx context.Context, rawSymbol string) (*model.Quote, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	code, err := neteaseCode(symbol)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(p.quoteURL + "/" + code + ",money.api")
	if err != nil {
		return nil, fmt.Errorf("parse Netease quote endpoint: %w", err)
	}
	query := endpoint.Query()
	query.Set("callback", "_ntes_quote_callback")
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build Netease quote request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MarketDataProvider/1.0)")
	req.Header.Set("Accept", "application/javascript,application/json,*/*")
	req.Header.Set("Referer", "https://money.163.com/")

	resp, err := p.quoteHTTPDoer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Netease quote request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Netease quote HTTP status %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxNeteaseQuoteBytes)
	if err != nil {
		return nil, fmt.Errorf("read Netease quote response: %w", err)
	}
	jsonBody, err := decodeNeteaseJSONP(body)
	if err != nil {
		return nil, fmt.Errorf("decode Netease quote JSONP: %w", err)
	}
	var payload map[string]neteaseQuoteRow
	if err := json.Unmarshal(jsonBody, &payload); err != nil {
		return nil, fmt.Errorf("parse Netease quote JSON: %w", err)
	}
	row, ok := payload[code]
	if !ok {
		addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "payload key", "missing_requested_identity",
			code, "missing", "", "NetEase quote response omitted the requested security", validation.SeverityError)
		return nil, fmt.Errorf("Netease quote response does not contain requested code %s", code)
	}
	if reported := strings.TrimSpace(row.Code); reported != "" && reported != code {
		addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "code", "symbol_mismatch",
			code, "string", quoteIssuePreview(reported), "NetEase quote code differs from the requested security", validation.SeverityError)
		return nil, fmt.Errorf("Netease quote code mismatch: requested %s got %q", code, reported)
	}
	if reported := strings.TrimSpace(row.Symbol); reported != "" && reported != symbol[:6] {
		addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "symbol", "symbol_mismatch",
			symbol[:6], "string", quoteIssuePreview(reported), "NetEase quote symbol differs from the requested security", validation.SeverityError)
		return nil, fmt.Errorf("Netease quote symbol mismatch: requested %s got %q", symbol, reported)
	}
	price, err := parseNeteaseQuoteNumber(ctx, "current_price", "price", row.Price)
	if err != nil || price <= 0 {
		return nil, errors.New("Netease quote current price is missing or invalid")
	}
	openV, err := parseNeteaseQuoteNumber(ctx, "open", "open", row.Open)
	if err != nil || openV <= 0 {
		return nil, errors.New("Netease quote open price is missing or invalid")
	}
	highV, err := parseNeteaseQuoteNumber(ctx, "high", "high", row.High)
	if err != nil || highV <= 0 {
		return nil, errors.New("Netease quote high price is missing or invalid")
	}
	lowV, err := parseNeteaseQuoteNumber(ctx, "low", "low", row.Low)
	if err != nil || lowV <= 0 {
		return nil, errors.New("Netease quote low price is missing or invalid")
	}
	prevClose, err := parseNeteaseQuoteNumber(ctx, "prev_close", "yestclose", row.YestClose)
	if err != nil || prevClose <= 0 {
		return nil, errors.New("Netease quote previous close is missing or invalid")
	}
	change, err := parseNeteaseQuoteNumber(ctx, "change", "updown", row.Updown)
	if err != nil {
		return nil, errors.New("Netease quote change is missing or invalid")
	}
	percentRatio, err := parseNeteaseQuoteNumber(ctx, "change_percent", "percent", row.Percent)
	if err != nil {
		return nil, errors.New("Netease quote percent is missing or invalid")
	}
	changePercent := percentRatio * 100
	if !finiteNumber(changePercent) || math.Abs(changePercent) > 1000 {
		return nil, errors.New("Netease quote percent is outside a plausible numeric range")
	}
	if !finiteNumber(change) {
		return nil, errors.New("Netease quote change is not a finite number")
	}
	canonicalChange := price - prevClose
	canonicalChangePercent := canonicalChange / prevClose * 100
	if !finiteNumber(canonicalChange) || !finiteNumber(canonicalChangePercent) {
		return nil, errors.New("Netease quote canonical change is not a finite number")
	}
	if math.Abs(change-canonicalChange) > 0.05 {
		addProviderQuoteIssue(ctx, validation.StageValidate, "change", "updown", "inconsistent_value",
			"price - previous close", "number", quoteIssuePreview(fmt.Sprint(change)), "NetEase quote change conflicts with canonical prices", validation.SeverityError)
		return nil, errors.New("Netease quote change is inconsistent with latest and previous close")
	}
	if math.Abs(changePercent-canonicalChangePercent) > 0.15 {
		addProviderQuoteIssue(ctx, validation.StageValidate, "change_percent", "percent", "inconsistent_value",
			"((price - previous close) / previous close) * 100", "number", quoteIssuePreview(fmt.Sprint(percentRatio)), "NetEase quote percent conflicts with canonical prices", validation.SeverityError)
		return nil, errors.New("Netease quote percent is inconsistent with latest and previous close")
	}
	// 使用最新价和昨收价计算规范值，源端涨跌字段仅用于交叉校验。
	change = canonicalChange
	changePercent = canonicalChangePercent
	rawVolume, volumeErr := parseNeteaseNumber(string(row.Volume))
	var volume *int64
	if volumeErr == nil {
		converted, convertErr := normalize.RawSharesToInt64(rawVolume)
		if convertErr == nil {
			volume = &converted
		}
	}
	rawAmount, amountErr := parseNeteaseNumber(string(row.Turnover))
	var amount *float64
	if amountErr == nil && rawAmount >= 0 && finiteNumber(rawAmount) {
		amount = &rawAmount
	}
	now := providerNowUTC()
	quoteTime := validProviderSnapshotTime(parseNeteaseQuoteTime(firstNonEmptyString(row.Time, row.Update)), now)
	q := &model.Quote{
		Symbol: symbol, Name: strings.TrimSpace(row.Name),
		CurrentPrice: &price, Change: &change, ChangePercent: &changePercent,
		Open: &openV, High: &highV, Low: &lowV, PrevClose: &prevClose,
		Volume: volume, Amount: amount, QuoteTime: quoteTime,
		QuoteTimeSemantics: "provider_snapshot_time",
		FetchedAt:          now, NormalizedAt: now, Source: p.Name(), SourceVersion: neteaseQuoteVersion,
		RawVolume: float64PointerIfValid(rawVolume, volumeErr == nil), RawVolumeUnit: optionalVolumeUnit(volume, "shares"),
		RawAmount: float64PointerIfValid(rawAmount, amountErr == nil), RawAmountUnit: optionalUnit(amount, "CNY"),
		RawAmountField: "turnover", VolumeUnit: optionalVolumeUnit(volume, "shares"),
		AmountUnit: optionalUnit(amount, "CNY"), AdjustmentBasis: model.AdjustmentNone,
		QualityStatus: model.QualityValid, NormalizationVer: normalize.Version,
	}
	if strings.TrimSpace(row.Symbol) == "" && strings.TrimSpace(row.Code) == "" {
		q.QualityStatus = model.QualityDegraded
		q.QualityReasons = append(q.QualityReasons, "provider_symbol_missing_assumed_from_request")
		addProviderQuoteFieldIssue(ctx, "symbol", "symbol/code", "missing", "provider response symbol or code", "string", "", "NetEase quote omitted both response symbol and code; request symbol was assumed", validation.SeverityWarning)
	}
	if volume == nil {
		q.QualityStatus = model.QualityDegraded
		q.QualityReasons = append(q.QualityReasons, "volume_missing_or_invalid")
		addProviderQuoteFieldIssue(ctx, "volume", "volume", "missing_or_invalid", "finite non-negative share count", providerJSONValueType(row.Volume), providerJSONPreview(row.Volume), "NetEase quote volume is missing or invalid and was omitted", validation.SeverityWarning)
	}
	if amount == nil {
		q.QualityStatus = model.QualityDegraded
		q.QualityReasons = append(q.QualityReasons, "amount_missing_or_invalid")
		addProviderQuoteFieldIssue(ctx, "amount", "turnover", "missing_or_invalid", "finite non-negative CNY amount", providerJSONValueType(row.Turnover), providerJSONPreview(row.Turnover), "NetEase quote turnover is missing or invalid and was omitted", validation.SeverityWarning)
	}
	if quoteTime == nil {
		q.QualityStatus = model.QualityDegraded
		q.QualityReasons = append(q.QualityReasons, "provider_timestamp_missing")
		addProviderQuoteFieldIssue(ctx, "quote_time", "time/update", "missing_or_invalid_timestamp", "valid provider snapshot timestamp", "string", quoteIssuePreview(firstNonEmptyString(row.Time, row.Update)), "NetEase quote timestamp is missing or invalid", validation.SeverityWarning)
	}
	if q.Name == "" {
		q.QualityStatus = model.QualityDegraded
		q.QualityReasons = append(q.QualityReasons, "provider_name_missing")
		addProviderQuoteFieldIssue(ctx, "name", "name", "missing", "non-empty security name", "string", "", "NetEase quote security name is missing", validation.SeverityWarning)
	}
	report, err := normalize.ValidateQuoteWithReport(q)
	validation.AddContextReport(ctx, report)
	if err != nil {
		return nil, fmt.Errorf("Netease quote data contract: %w", err)
	}
	return q, nil
}

// parseNeteaseQuoteNumber 在 JSON RawMessage 尚未丢失类型信息时生成字段级 Parse 诊断。
func parseNeteaseQuoteNumber(ctx context.Context, field, providerField string, raw json.RawMessage) (float64, error) {
	actualType := providerJSONValueType(raw)
	preview := strings.TrimSpace(string(raw))
	if actualType == "missing" || actualType == "null" {
		addProviderQuoteFieldIssue(ctx, field, providerField, "missing", "number or numeric string", actualType, preview, "NetEase quote field is missing or null", validation.SeverityError)
		return 0, errors.New("NetEase quote field is missing")
	}
	if actualType != "number" && actualType != "string" {
		addProviderQuoteFieldIssue(ctx, field, providerField, "type_mismatch", "number or numeric string", actualType, preview, "NetEase quote field has an unsupported JSON type", validation.SeverityError)
		return 0, errors.New("NetEase quote field has an unsupported JSON type")
	}
	var value string
	if actualType == "string" {
		if err := json.Unmarshal(raw, &value); err != nil {
			addProviderQuoteFieldIssue(ctx, field, providerField, "type_mismatch", "number or numeric string", actualType, preview, "NetEase quote field cannot be decoded as a string", validation.SeverityError)
			return 0, err
		}
	} else {
		value = string(raw)
	}
	number, err := parseNeteaseNumber(value)
	if err != nil {
		code := "invalid_value"
		if strings.TrimSpace(value) == "" || strings.TrimSpace(value) == "-" {
			code = "missing"
		}
		addProviderQuoteFieldIssue(ctx, field, providerField, code, "finite number", actualType, preview, "NetEase quote field is not a finite numeric value", validation.SeverityError)
		return 0, err
	}
	return number, nil
}

type neteaseQuoteRow struct {
	Code      string          `json:"code"`
	Symbol    string          `json:"symbol"`
	Name      string          `json:"name"`
	Price     json.RawMessage `json:"price"`
	Percent   json.RawMessage `json:"percent"`
	Updown    json.RawMessage `json:"updown"`
	Open      json.RawMessage `json:"open"`
	High      json.RawMessage `json:"high"`
	Low       json.RawMessage `json:"low"`
	YestClose json.RawMessage `json:"yestclose"`
	Volume    json.RawMessage `json:"volume"`
	Turnover  json.RawMessage `json:"turnover"`
	Time      string          `json:"time"`
	Update    string          `json:"update"`
}

func decodeNeteaseJSONP(body []byte) ([]byte, error) {
	text := strings.TrimSpace(string(body))
	open := strings.IndexByte(text, '(')
	close := strings.LastIndexByte(text, ')')
	if open <= 0 || close <= open {
		return nil, errors.New("JSONP callback wrapper is missing")
	}
	callback := strings.TrimSpace(text[:open])
	for _, r := range callback {
		if !(r == '_' || r == '.' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return nil, errors.New("JSONP callback name contains invalid characters")
		}
	}
	trailing := strings.TrimSpace(text[close+1:])
	if trailing != "" && trailing != ";" {
		return nil, errors.New("unexpected content after JSONP callback")
	}
	return []byte(strings.TrimSpace(text[open+1 : close])), nil
}

func parseNeteaseQuoteTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	loc := providerMarketLocation()
	for _, layout := range []string{"2006/01/02 15:04:05", "2006-01-02 15:04:05", time.RFC3339} {
		var parsed time.Time
		var parseErr error
		if layout == time.RFC3339 {
			parsed, parseErr = time.Parse(layout, raw)
		} else {
			parsed, parseErr = time.ParseInLocation(layout, raw, loc)
		}
		if parseErr == nil {
			return &parsed
		}
	}
	return nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func float64PointerIfValid(value float64, ok bool) *float64 {
	if !ok || !finiteNumber(value) {
		return nil
	}
	return &value
}

func (p *Netease) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	code, err := neteaseCode(symbol)
	if err != nil {
		return nil, err
	}
	if adjustment != model.AdjustmentNone {
		return nil, fmt.Errorf("Netease historical CSV only supports verified adjustment basis %q", model.AdjustmentNone)
	}
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}
	start, end, err := neteaseDateRange(startDate, endDate, limit, providerNowUTC())
	if err != nil {
		return nil, err
	}
	startISO, endISO := start.Format("2006-01-02"), end.Format("2006-01-02")

	u, err := url.Parse(p.historyURL)
	if err != nil {
		return nil, fmt.Errorf("parse Netease history endpoint: %w", err)
	}
	query := u.Query()
	query.Set("code", code)
	query.Set("start", start.Format("20060102"))
	query.Set("end", end.Format("20060102"))
	query.Set("fields", neteaseFields)
	u.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build Netease history request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MarketDataProvider/1.0)")
	req.Header.Set("Accept", "text/csv,text/plain,application/octet-stream,*/*")
	req.Header.Set("Referer", "https://money.163.com/")

	resp, err := p.historyHTTPDoer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Netease history request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Netease history HTTP status %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxProviderPayloadBytes)
	if err != nil {
		return nil, fmt.Errorf("read Netease history response: %w", err)
	}
	decoded := decodeSinaResponseBody(body, resp.Header.Get("Content-Type"))
	if !utf8.Valid(decoded) {
		// Some responses omit charset even though the CSV is encoded in GBK.
		gbk, lookupErr := htmlindex.Get("gbk")
		if lookupErr == nil {
			if converted, convertErr := gbk.NewDecoder().Bytes(body); convertErr == nil {
				decoded = converted
			}
		}
	}
	if !utf8.Valid(decoded) {
		return nil, errors.New("Netease history CSV is not valid UTF-8 or GBK after charset decoding")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(decoded), "\uFEFF")))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read Netease CSV header: %w", err)
	}
	columns := neteaseCSVColumns(header)
	for _, required := range []string{"date", "code", "open", "high", "low", "close"} {
		if _, ok := columns[required]; !ok {
			addProviderParseIssue(ctx, -1, required, required, "missing_column", "required CSV column", "header", strings.Join(header, ","), "Netease CSV response is missing a required column")
			return nil, fmt.Errorf("Netease CSV missing required column %q; header=%q", required, header)
		}
	}

	rows := make([]model.DailyBar, 0, 256)
	rejectedRows := 0
	now := providerNowUTC()
	rowIndex := 0
	for {
		record, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			addProviderParseIssue(ctx, rowIndex, "row", "csv_record", "invalid_csv_record", "valid CSV record", "string", "", "Netease CSV record could not be decoded")
			rejectedRows++
			rowIndex++
			continue
		}
		if len(record) == 0 || (len(record) == 1 && strings.TrimSpace(record[0]) == "") {
			rowIndex++
			continue
		}
		get := func(name string) string {
			index, ok := columns[name]
			if !ok || index < 0 || index >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[index])
		}
		dateRaw, codeRaw := get("date"), get("code")
		date, dateErr := time.Parse("2006-01-02", dateRaw)
		rowCode := neteaseCleanCode(codeRaw)
		openRaw, highRaw, lowRaw := get("open"), get("high"), get("low")
		closeRaw, volumeRaw, amountRaw := get("close"), get("volume"), get("amount")
		openV, openErr := parseNeteaseNumber(openRaw)
		highV, highErr := parseNeteaseNumber(highRaw)
		lowV, lowErr := parseNeteaseNumber(lowRaw)
		closeV, closeErr := parseNeteaseNumber(closeRaw)
		var rawVolume, rawAmount float64
		var volumeErr, amountErr error
		volumePresent, amountPresent := volumeRaw != "", amountRaw != ""
		if volumePresent {
			rawVolume, volumeErr = parseNeteaseNumber(volumeRaw)
		}
		if amountPresent {
			rawAmount, amountErr = parseNeteaseNumber(amountRaw)
		}
		volumeValid := volumePresent && volumeErr == nil && finiteNumber(rawVolume) && rawVolume >= 0
		amountValid := amountPresent && amountErr == nil && finiteNumber(rawAmount) && rawAmount >= 0
		if !volumeValid {
			code, message := "missing_optional_value", "Netease CSV optional volume is missing and has been omitted"
			if volumePresent {
				code, message = "invalid_optional_number", "Netease CSV optional volume is invalid and has been omitted"
			}
			addProviderParseIssue(ctx, rowIndex, "volume", "成交量", code, "finite non-negative value when available", "string", volumeRaw, message)
		}
		if !amountValid {
			code, message := "missing_optional_value", "Netease CSV optional amount is missing and has been omitted"
			if amountPresent {
				code, message = "invalid_optional_number", "Netease CSV optional amount is invalid and has been omitted"
			}
			addProviderParseIssue(ctx, rowIndex, "amount", "成交金额", code, "finite non-negative value when available", "string", amountRaw, message)
		}
		if dateErr != nil {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "日期", "invalid_date", "YYYY-MM-DD", "string", dateRaw, "Netease CSV trade date is invalid")
		}
		if rowCode == "" || rowCode != symbol[:6] {
			addProviderParseIssue(ctx, rowIndex, "symbol", "股票代码", "symbol_mismatch", symbol[:6], "string", codeRaw, "Netease CSV security code is missing or does not match the request")
		}
		numericFields := []struct {
			field         string
			providerField string
			raw           string
			err           error
			value         float64
		}{
			{"open", "开盘价", openRaw, openErr, openV},
			{"high", "最高价", highRaw, highErr, highV},
			{"low", "最低价", lowRaw, lowErr, lowV},
			{"close", "收盘价", closeRaw, closeErr, closeV},
		}
		for _, field := range numericFields {
			invalid := field.err != nil || !finiteNumber(field.value)
			if field.field != "amount" && field.field != "volume" && field.value <= 0 {
				invalid = true
			}
			if (field.field == "amount" || field.field == "volume") && field.value < 0 {
				invalid = true
			}
			if invalid {
				addProviderParseIssue(ctx, rowIndex, field.field, field.providerField, "invalid_number", "finite non-negative numeric value", "string", field.raw, "Netease CSV numeric field is invalid")
			}
		}
		if dateErr != nil || rowCode == "" || rowCode != symbol[:6] ||
			openErr != nil || highErr != nil || lowErr != nil || closeErr != nil ||
			!finiteNumber(openV) || !finiteNumber(highV) ||
			!finiteNumber(lowV) || !finiteNumber(closeV) || openV <= 0 || highV <= 0 || lowV <= 0 || closeV <= 0 {
			rejectedRows++
			rowIndex++
			continue
		}
		tradeDate := date.Format("2006-01-02")
		if tradeDate < startISO || tradeDate > endISO {
			addProviderParseIssue(ctx, rowIndex, "trade_date", "日期", "date_out_of_requested_range",
				startISO+".."+endISO, "string", tradeDate, "Netease CSV trade date is outside the requested range")
			rejectedRows++
			rowIndex++
			continue
		}
		if !volumeValid {
			rawVolume = 0
		}
		if !amountValid {
			rawAmount = 0
		}
		shares, volumeUnit, amount, amountUnit, quality, reasons := neteaseValidateTradingUnits(rawVolume, rawAmount, lowV, highV)
		bar := model.DailyBar{
			Symbol: symbol, TradeDate: tradeDate, Period: "1d",
			Open: openV, High: highV, Low: lowV, Close: closeV,
			Volume: shares, Amount: amount, AdjustmentBasis: model.AdjustmentNone,
			AdjustmentMethod: "netease_raw_ohlc_no_adjustment",
			Source:           p.Name(), SourceVersion: neteaseVersion,
			FetchedAt: now, NormalizedAt: now, RawVolume: float64PointerIfValid(rawVolume, volumeValid),
			RawVolumeUnit: volumeUnit, RawAmount: float64PointerIfValid(rawAmount, amountValid), RawAmountUnit: amountUnit,
			RawAmountField: "VATURNOVER", VolumeUnit: optionalVolumeUnit(shares, "shares"), AmountUnit: amountUnit,
			QualityStatus: quality, QualityReasons: reasons,
			NormalizationVer: normalize.Version,
			ExactValues:      dailyBarExactValuesFromStrings(openRaw, highRaw, lowRaw, closeRaw, volumeRaw, amountRaw, amountUnit, amountUnit),
		}
		if index, ok := columns["change_percent"]; ok && index >= 0 && index < len(record) {
			rawChangePercent := strings.TrimSpace(record[index])
			if rawChangePercent != "" {
				if changePercent, parseErr := parseNeteaseNumber(rawChangePercent); parseErr == nil && finiteNumber(changePercent) {
					bar.ChangePercent = &changePercent
					setDailyBarExactChangePercentFromString(bar.ExactValues, rawChangePercent, "change_percent")
				} else {
					addProviderParseIssue(ctx, rowIndex, "change_percent", "涨跌幅", "invalid_optional_number", "finite percentage points", "string", rawChangePercent, "Netease CSV optional change percent is invalid and omitted")
				}
			}
		}
		rows = append(rows, bar)
		rowIndex++
	}
	if len(rows) == 0 {
		return nil, errors.New("Netease returned no valid daily bars in the requested date range")
	}
	return normalizeProviderDailyBarsWithReport(ctx, symbol, startISO, endISO, limit, rows, rejectedRows)
}

func neteaseCSVColumns(header []string) map[string]int {
	columns := make(map[string]int, len(header))
	for index, value := range header {
		key := strings.TrimSpace(strings.TrimPrefix(value, "\uFEFF"))
		switch key {
		case "日期", "date", "Date":
			columns["date"] = index
		case "股票代码", "代码", "code", "Code":
			columns["code"] = index
		case "开盘价", "开盘", "open", "Open":
			columns["open"] = index
		case "最高价", "最高", "high", "High":
			columns["high"] = index
		case "最低价", "最低", "low", "Low":
			columns["low"] = index
		case "收盘价", "收盘", "close", "Close":
			columns["close"] = index
		case "成交量", "成交股数", "volume", "Volume":
			columns["volume"] = index
		case "成交金额", "成交额", "amount", "Amount":
			columns["amount"] = index
		case "涨跌幅", "change_percent", "ChangePercent":
			columns["change_percent"] = index
		}
	}
	return columns
}

func neteaseCleanCode(raw string) string {
	value := strings.TrimSpace(strings.Trim(raw, "'\""))
	if len(value) > 6 {
		value = value[len(value)-6:]
	}
	return value
}

func parseNeteaseNumber(raw string) (float64, error) {
	value := strings.TrimSpace(strings.Trim(raw, "'\""))
	value = strings.ReplaceAll(value, ",", "")
	if value == "" || value == "-" || strings.EqualFold(value, "null") {
		return 0, errors.New("Netease numeric value is empty")
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || !finiteNumber(number) {
		return 0, errors.New("Netease numeric value is not finite")
	}
	return number, nil
}

// neteaseValidateTradingUnits uses the reported amount and daily OHLC range to
// test whether volume is in shares or hands. Ambiguous values stay unknown.
func neteaseValidateTradingUnits(rawVolume, rawAmount, low, high float64) (*int64, string, *float64, string, model.QualityStatus, []string) {
	rawAmountCopy := rawAmount
	if rawVolume <= 0 || rawAmount <= 0 || low <= 0 || high < low {
		// 单位尚不能判断时，不向标准 volume 字段填入未经转换的原始数字。
		return nil, "unknown", nil, "unknown", model.QualityDegraded,
			[]string{"netease_amount_volume_price_consistency_unavailable", "netease_volume_unit_unverified"}
	}
	sharesAverage := rawAmount / rawVolume
	handsAverage := rawAmount / (rawVolume * 100)
	sharesMatch := sharesAverage >= low*0.95 && sharesAverage <= high*1.05
	handsMatch := handsAverage >= low*0.95 && handsAverage <= high*1.05
	if sharesMatch && !handsMatch {
		shares, err := normalize.RawSharesToInt64(rawVolume)
		if err == nil {
			return &shares, "shares", &rawAmountCopy, "CNY", model.QualityValid, nil
		}
	}
	if handsMatch && !sharesMatch {
		if rawVolume >= float64(math.MaxInt64)/100 {
			return nil, "unknown", nil, "unknown", model.QualityDegraded, []string{"netease_volume_overflow", "netease_volume_unit_unverified"}
		}
		shares, err := normalize.RawSharesToInt64(rawVolume * 100)
		if err == nil {
			return &shares, "hands_inferred", &rawAmountCopy, "CNY", model.QualityDegraded,
				[]string{"netease_volume_unit_inferred_from_amount_price"}
		}
	}
	if _, err := normalize.RawSharesToInt64(rawVolume); err != nil {
		return nil, "unknown", nil, "unknown", model.QualityDegraded, []string{"netease_volume_unit_unverified"}
	}
	// 即使原始数字可转成整数，若股/手两种解释均不符合成交金额与价格区间，
	// 也不能把它冒充为标准化股数；调用方应让统一校验器剔除此行。
	return nil, "unknown", nil, "unknown", model.QualityDegraded,
		[]string{"netease_amount_volume_price_consistency_failed", "netease_volume_unit_unverified"}
}

func neteaseCode(symbol string) (string, error) {
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 || len(parts[0]) != 6 {
		return "", fmt.Errorf("unsupported Netease symbol %q", symbol)
	}
	if !isTushareAShareSymbol(symbol) {
		return "", fmt.Errorf("Netease only supports common A-share equities, got %q", symbol)
	}
	switch parts[1] {
	case "SH":
		return "0" + parts[0], nil
	case "SZ":
		return "1" + parts[0], nil
	default:
		return "", fmt.Errorf("Netease supports Shanghai and Shenzhen A-share symbols only, got %q", symbol)
	}
}

func neteaseDateRange(startDate, endDate string, limit int, now time.Time) (time.Time, time.Time, error) {
	loc := providerMarketLocation()
	localNow := now.In(loc)
	end := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	if strings.TrimSpace(endDate) != "" {
		parsed, parseErr := time.ParseInLocation("2006-01-02", strings.TrimSpace(endDate), loc)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid Netease end date: %w", parseErr)
		}
		end = parsed
	}
	if end.Format("2006-01-02") > localNow.Format("2006-01-02") {
		return time.Time{}, time.Time{}, errors.New("Netease end date must not be after today in Asia/Shanghai")
	}
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}
	start := end.AddDate(0, 0, -(limit*4 + 30))
	if strings.TrimSpace(startDate) != "" {
		parsed, parseErr := time.ParseInLocation("2006-01-02", strings.TrimSpace(startDate), loc)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid Netease start date: %w", parseErr)
		}
		start = parsed
	}
	if start.After(end) {
		return time.Time{}, time.Time{}, errors.New("Netease start date must not be after end date")
	}
	return start, end, nil
}
