package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/model"
)

const liveProbeBodySampleLimit = 2048

type tickflowDailyRawRowDiagnostic struct {
	Index     int    `json:"index"`
	Timestamp string `json:"timestamp,omitempty"`
	Open      string `json:"open,omitempty"`
	High      string `json:"high,omitempty"`
	Low       string `json:"low,omitempty"`
	Close     string `json:"close,omitempty"`
	Volume    string `json:"volume,omitempty"`
	Amount    string `json:"amount,omitempty"`
	PrevClose string `json:"prev_close,omitempty"`
}

type tickflowDailyRawDiagnostic struct {
	TimestampCount int                             `json:"timestamp_count"`
	OpenCount      int                             `json:"open_count"`
	HighCount      int                             `json:"high_count"`
	LowCount       int                             `json:"low_count"`
	CloseCount     int                             `json:"close_count"`
	VolumeCount    int                             `json:"volume_count"`
	AmountCount    int                             `json:"amount_count"`
	PrevCloseCount int                             `json:"prev_close_count"`
	BodyTruncated  bool                            `json:"body_truncated"`
	SampleRows     []tickflowDailyRawRowDiagnostic `json:"sample_rows,omitempty"`
}

func summarizeTickFlowDailyRawResponse(body string, truncated bool) *tickflowDailyRawDiagnostic {
	result := &tickflowDailyRawDiagnostic{BodyTruncated: truncated}
	var envelope struct {
		Data struct {
			Timestamp []json.RawMessage `json:"timestamp"`
			Open      []json.RawMessage `json:"open"`
			High      []json.RawMessage `json:"high"`
			Low       []json.RawMessage `json:"low"`
			Close     []json.RawMessage `json:"close"`
			Volume    []json.RawMessage `json:"volume"`
			Amount    []json.RawMessage `json:"amount"`
			PrevClose []json.RawMessage `json:"prev_close"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(body), &envelope) != nil {
		return result
	}
	d := envelope.Data
	result.TimestampCount, result.OpenCount, result.HighCount = len(d.Timestamp), len(d.Open), len(d.High)
	result.LowCount, result.CloseCount, result.VolumeCount = len(d.Low), len(d.Close), len(d.Volume)
	result.AmountCount, result.PrevCloseCount = len(d.Amount), len(d.PrevClose)
	valueAt := func(values []json.RawMessage, index int) string {
		if index < 0 || index >= len(values) || string(bytesTrim(values[index])) == "null" {
			return ""
		}
		return string(bytesTrim(values[index]))
	}
	indices := make([]int, 0, 4)
	for index := 0; index < len(d.Timestamp) && index < 3; index++ {
		indices = append(indices, index)
	}
	if len(d.Timestamp) > 3 {
		indices = append(indices, len(d.Timestamp)-1)
	}
	for _, index := range indices {
		result.SampleRows = append(result.SampleRows, tickflowDailyRawRowDiagnostic{
			Index: index, Timestamp: valueAt(d.Timestamp, index), Open: valueAt(d.Open, index),
			High: valueAt(d.High, index), Low: valueAt(d.Low, index), Close: valueAt(d.Close, index),
			Volume: valueAt(d.Volume, index), Amount: valueAt(d.Amount, index), PrevClose: valueAt(d.PrevClose, index),
		})
	}
	return result
}

var liveProbeURLQuery = regexp.MustCompile(`(?i)(https?://[^\s"?]+)\?[^\s"']*`)

func liveProbeErrorSummary(err error) (string, string) {
	if err == nil {
		return "unknown", "provider returned an unspecified error"
	}
	kind := "provider_error"
	var networkErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.Is(err, context.Canceled):
		kind = "canceled"
	case errors.As(err, &networkErr) && networkErr.Timeout():
		kind = "timeout"
	default:
		lower := strings.ToLower(err.Error())
		switch {
		case strings.Contains(lower, "i/o timeout"),
			strings.Contains(lower, "timed out"),
			strings.Contains(lower, "timeout"):
			kind = "timeout"
		case strings.Contains(lower, "network is unreachable"),
			strings.Contains(lower, "no route to host"),
			strings.Contains(lower, "connection refused"),
			strings.Contains(lower, "dial tcp"):
			kind = "network_connect"
		case strings.Contains(lower, "eof"):
			kind = "connection_closed"
		case strings.Contains(lower, "http status"):
			kind = "http_status"
		case strings.Contains(lower, "decode"),
			strings.Contains(lower, "no parsable"),
			strings.Contains(lower, "empty"):
			kind = "empty_or_unparseable_response"
		}
	}
	message := liveProbeURLQuery.ReplaceAllString(err.Error(), `$1?[query redacted]`)
	if len(message) > 500 {
		message = message[:500] + "…"
	}
	return kind, message
}

type liveProbeReport struct {
	GeneratedAt string            `json:"generated_at"`
	Runner      string            `json:"runner"`
	QuoteSymbol string            `json:"quote_symbol"`
	DailySymbol string            `json:"daily_symbol"`
	StartDate   string            `json:"start_date"`
	EndDate     string            `json:"end_date"`
	Results     []liveProbeResult `json:"results"`
	Failures    []string          `json:"failures,omitempty"`
}

type liveProbeResult struct {
	Provider          string                           `json:"provider"`
	Capability        string                           `json:"capability"`
	SectorType        string                           `json:"sector_type,omitempty"`
	SectorRankings    *model.SectorRankingSnapshot     `json:"sector_rankings,omitempty"`
	IndexQuotes       *model.IndexQuoteSnapshot        `json:"index_quotes,omitempty"`
	MarketBreadth     *model.MarketBreadthSnapshot     `json:"market_breadth,omitempty"`
	MarketCapitalFlow *model.MarketCapitalFlowSnapshot `json:"market_capital_flow,omitempty"`
	LimitPool         *model.LimitPoolSnapshot         `json:"limit_pool,omitempty"`
	DragonTiger       *model.DragonTigerSnapshot       `json:"dragon_tiger,omitempty"`
	Announcements     *model.StockAnnouncementSnapshot `json:"announcements,omitempty"`
	StockBoards       *model.StockBoardSnapshot        `json:"stock_boards,omitempty"`
	TradingCalendar   *model.TradingCalendarSnapshot   `json:"trading_calendar,omitempty"`
	PoolType          string                           `json:"pool_type,omitempty"`
	Symbol            string                           `json:"symbol,omitempty"`
	Adjustment        model.AdjustmentBasis            `json:"adjustment,omitempty"`
	Status            string                           `json:"status"`
	ErrorKind         string                           `json:"error_kind,omitempty"`
	Error             string                           `json:"error,omitempty"`
	ElapsedMS         int64                            `json:"elapsed_ms"`
	Quote             *model.Quote                     `json:"quote,omitempty"`
	StockBasic        *model.StockBasic                `json:"stock_basic,omitempty"`
	StockSearch       *model.StockSearchSnapshot       `json:"stock_search,omitempty"`
	BarCount          int                              `json:"bar_count,omitempty"`
	SampleBars        []model.DailyBar                 `json:"sample_bars,omitempty"`
	ChipDistribution  *model.ChipDistribution          `json:"chip_distribution,omitempty"`
	CapitalFlow       *model.CapitalFlow               `json:"capital_flow,omitempty"`
	HTTP              []liveProbeHTTPResponse          `json:"http_responses,omitempty"`
}

type liveProbeHTTPResponse struct {
	Endpoint            string   `json:"endpoint"`
	RequestMethod       string   `json:"request_method,omitempty"`
	RequestContentType  string   `json:"request_content_type,omitempty"`
	RequestBodyBytes    int64    `json:"request_body_bytes,omitempty"`
	APIKeyHeaderPresent bool     `json:"api_key_header_present,omitempty"`
	StatusCode          int      `json:"status_code,omitempty"`
	ContentType         string   `json:"content_type,omitempty"`
	TransportError      string   `json:"transport_error,omitempty"`
	RedirectEndpoint    string   `json:"redirect_endpoint,omitempty"`
	RedirectQueryKeys   []string `json:"redirect_query_keys,omitempty"`
	BodyBytesObserved   int64    `json:"body_bytes_observed,omitempty"`
	BodyTruncated       bool     `json:"body_truncated,omitempty"`
	BodySample          string   `json:"body_sample,omitempty"`
	rawSample           []byte
}

type liveProbeCapture struct {
	mu        sync.Mutex
	responses []*liveProbeHTTPResponse
}

func (c *liveProbeCapture) add(response *liveProbeHTTPResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.responses = append(c.responses, response)
}

func (c *liveProbeCapture) snapshot() []liveProbeHTTPResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]liveProbeHTTPResponse, 0, len(c.responses))
	for _, response := range c.responses {
		copyOfResponse := *response
		copyOfResponse.rawSample = nil
		out = append(out, copyOfResponse)
	}
	return out
}

func (c *liveProbeCapture) transport() http.RoundTripper {
	return liveProbeCaptureTransport{capture: c, base: http.DefaultTransport}
}

type liveProbeCaptureTransport struct {
	capture *liveProbeCapture
	base    http.RoundTripper
}

func (t liveProbeCaptureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	// Never record RawQuery: provider URLs may include public tokens or request parameters.
	record := &liveProbeHTTPResponse{
		Endpoint:            request.URL.Host + request.URL.EscapedPath(),
		RequestMethod:       request.Method,
		RequestContentType:  request.Header.Get("Content-Type"),
		RequestBodyBytes:    request.ContentLength,
		APIKeyHeaderPresent: strings.TrimSpace(request.Header.Get("apikey")) != "" || strings.TrimSpace(request.Header.Get("x-api-key")) != "",
	}
	t.capture.add(record)

	response, err := t.base.RoundTrip(request)
	if err != nil {
		_, message := liveProbeErrorSummary(err)
		record.TransportError = message
		return nil, err
	}
	record.StatusCode = response.StatusCode
	record.ContentType = response.Header.Get("Content-Type")
	if location := strings.TrimSpace(response.Header.Get("Location")); location != "" {
		if parsed, parseErr := url.Parse(location); parseErr == nil {
			redirectURL := request.URL.ResolveReference(parsed)
			record.RedirectEndpoint = redirectURL.Host + redirectURL.EscapedPath()
			for key := range redirectURL.Query() {
				record.RedirectQueryKeys = append(record.RedirectQueryKeys, key)
			}
			sort.Strings(record.RedirectQueryKeys)
		}
	}
	response.Body = &liveProbeCaptureBody{ReadCloser: response.Body, record: record}
	return response, nil
}

type liveProbeCaptureBody struct {
	io.ReadCloser
	record *liveProbeHTTPResponse
}

func (b *liveProbeCaptureBody) Read(buffer []byte) (int, error) {
	n, err := b.ReadCloser.Read(buffer)
	if n > 0 {
		b.record.BodyBytesObserved += int64(n)
		remaining := liveProbeBodySampleLimit - len(b.record.rawSample)
		if remaining > 0 {
			take := n
			if take > remaining {
				take = remaining
			}
			b.record.rawSample = append(b.record.rawSample, buffer[:take]...)
		}
	}
	return n, err
}

func (b *liveProbeCaptureBody) Close() error {
	err := b.ReadCloser.Close()
	b.record.BodySample = strings.ToValidUTF8(string(b.record.rawSample), "�")
	b.record.BodyTruncated = b.record.BodyBytesObserved > int64(len(b.record.rawSample))
	return err
}

func liveProbeDailyContractError(bars []model.DailyBar, providerLabel, sourceName, symbol string, basis model.AdjustmentBasis, startDate, endDate string, limit int) string {
	if limit > 0 && len(bars) > limit {
		return fmt.Sprintf("provider returned %d bars above requested limit %d", len(bars), limit)
	}
	seenDates := make(map[string]struct{}, len(bars))
	for index, bar := range bars {
		if bar.Source != sourceName || bar.Symbol != symbol {
			return fmt.Sprintf("provider %s bar %d identity mismatch: symbol=%q source=%q", providerLabel, index, bar.Symbol, bar.Source)
		}
		if bar.AdjustmentBasis != basis {
			return fmt.Sprintf("bar %d adjustment mismatch: requested=%q got=%q", index, basis, bar.AdjustmentBasis)
		}
		if _, err := time.Parse("2006-01-02", bar.TradeDate); err != nil {
			return fmt.Sprintf("bar %d has invalid trade date %q", index, bar.TradeDate)
		}
		if bar.TradeDate < startDate || bar.TradeDate > endDate {
			return fmt.Sprintf("bar %d trade date %s falls outside requested range %s..%s", index, bar.TradeDate, startDate, endDate)
		}
		if index > 0 && bar.TradeDate < bars[index-1].TradeDate {
			return fmt.Sprintf("bars are not sorted ascending at index %d: %s follows %s", index, bar.TradeDate, bars[index-1].TradeDate)
		}
		if _, exists := seenDates[bar.TradeDate]; exists {
			return fmt.Sprintf("duplicate trade date %s", bar.TradeDate)
		}
		seenDates[bar.TradeDate] = struct{}{}
		if bar.Volume == nil || *bar.Volume < 0 {
			return fmt.Sprintf("bar %s has missing or negative volume", bar.TradeDate)
		}
		prices := []float64{bar.Open, bar.High, bar.Low, bar.Close}
		for _, value := range prices {
			if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
				return fmt.Sprintf("bar %s has invalid OHLC value", bar.TradeDate)
			}
		}
		if bar.Low > bar.High || bar.Open < bar.Low || bar.Open > bar.High || bar.Close < bar.Low || bar.Close > bar.High {
			return fmt.Sprintf("bar %s violates OHLC range invariant", bar.TradeDate)
		}
		if bar.Amount == nil && bar.QualityStatus == model.QualityValid {
			return fmt.Sprintf("bar %s has no amount but quality is marked valid", bar.TradeDate)
		}
		if bar.Amount == nil && bar.RawAmountField != "" {
			hasUnverifiedAmountReason := false
			for _, reason := range bar.QualityReasons {
				if reason == "amount_unit_unverified" {
					hasUnverifiedAmountReason = true
					break
				}
			}
			if bar.RawAmount == nil || bar.RawAmountUnit != "" || bar.AmountUnit != "unknown" ||
				bar.QualityStatus != model.QualityDegraded || !hasUnverifiedAmountReason {
				return fmt.Sprintf("bar %s has inconsistent unverified raw amount metadata", bar.TradeDate)
			}
		}
	}
	return ""
}

func TestSummarizeTickFlowDailyRawResponse(t *testing.T) {
	body := `{"code":0,"data":{"timestamp":[1000,2000],"open":[10,11],"high":[12,13],"low":[9,10],"close":[11,12],"volume":[100,200],"amount":[1100,2400],"prev_close":[10,11]}}`
	got := summarizeTickFlowDailyRawResponse(body, false)
	if got.TimestampCount != 2 || got.VolumeCount != 2 || got.AmountCount != 2 || got.BodyTruncated {
		t.Fatalf("unexpected daily raw summary counts: %+v", got)
	}
	if len(got.SampleRows) != 2 || got.SampleRows[0].Volume != "100" || got.SampleRows[1].Amount != "2400" {
		t.Fatalf("unexpected daily raw sample rows: %+v", got.SampleRows)
	}
	if !summarizeTickFlowDailyRawResponse(body, true).BodyTruncated {
		t.Fatal("truncated body marker must be retained")
	}
}

func TestLiveProbeDailyContractRejectsLimitAndUnsortedBars(t *testing.T) {
	volume := int64(1000)
	makeBar := func(date string) model.DailyBar {
		return model.DailyBar{
			Symbol: "600036.SH", TradeDate: date, Period: "1d",
			Open: 10, High: 11, Low: 9, Close: 10.5,
			Volume: &volume, VolumeUnit: "shares", AmountUnit: "unknown",
			AdjustmentBasis: model.AdjustmentForward, Source: "eastmoney",
			QualityStatus: model.QualityDegraded,
		}
	}
	older, newer := makeBar("2026-10-20"), makeBar("2026-10-21")
	const startDate, endDate = "2026-10-19", "2026-10-22"

	if got := liveProbeDailyContractError([]model.DailyBar{older, newer}, "eastmoney", "eastmoney", "600036.SH", model.AdjustmentForward, startDate, endDate, 1); !strings.Contains(got, "above requested limit") {
		t.Fatalf("expected limit violation, got %q", got)
	}
	if got := liveProbeDailyContractError([]model.DailyBar{newer, older}, "eastmoney", "eastmoney", "600036.SH", model.AdjustmentForward, startDate, endDate, 8); !strings.Contains(got, "not sorted ascending") {
		t.Fatalf("expected unsorted bar violation, got %q", got)
	}
	if got := liveProbeDailyContractError([]model.DailyBar{older, newer}, "eastmoney", "eastmoney", "600036.SH", model.AdjustmentForward, startDate, endDate, 8); got != "" {
		t.Fatalf("valid ordered bars should pass the shared contract, got %q", got)
	}
}

func TestLiveProbeDailyContractAcceptsUnverifiedRawAmountWithoutNormalizedAmount(t *testing.T) {
	volume := int64(1000)
	rawAmount := 123456.78
	bar := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-21", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, VolumeUnit: "shares",
		RawAmount: &rawAmount, RawAmountField: "turnover",
		RawAmountUnit: "", AmountUnit: "unknown",
		AdjustmentBasis: model.AdjustmentNone, Source: "hithink",
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"amount_unit_unverified"},
	}
	if got := liveProbeDailyContractError([]model.DailyBar{bar}, "hithink", "hithink", "600519.SH",
		model.AdjustmentNone, "2026-10-20", "2026-10-22", 8); got != "" {
		t.Fatalf("unverified raw amount must remain preserved without claiming normalized Amount: %q", got)
	}
}

func TestLiveProbeDailyContractRejectsIncompleteUnverifiedRawAmountMetadata(t *testing.T) {
	volume := int64(1000)
	bar := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-10-21", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, VolumeUnit: "shares",
		RawAmountField: "turnover", AmountUnit: "unknown",
		AdjustmentBasis: model.AdjustmentNone, Source: "hithink",
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"amount_unit_unverified"},
	}
	got := liveProbeDailyContractError([]model.DailyBar{bar}, "hithink", "hithink", "600519.SH",
		model.AdjustmentNone, "2026-10-20", "2026-10-22", 8)
	if !strings.Contains(got, "inconsistent unverified raw amount metadata") {
		t.Fatalf("missing raw amount value must be rejected, got %q", got)
	}
}

func TestLiveProbeDailyContractSeparatesDisplayLabelFromSource(t *testing.T) {
	volume := int64(1000)
	bar := model.DailyBar{
		Symbol: "300750.SZ", TradeDate: "2026-10-29", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Volume: &volume, VolumeUnit: "shares", AmountUnit: "unknown",
		AdjustmentBasis: model.AdjustmentNone, Source: "sina",
		QualityStatus: model.QualityDegraded,
	}
	const startDate, endDate = "2026-10-28", "2026-10-30"
	if got := liveProbeDailyContractError([]model.DailyBar{bar}, "sina-chinext", "sina", "300750.SZ", model.AdjustmentNone, startDate, endDate, 8); got != "" {
		t.Fatalf("display label must not be compared with canonical source, got %q", got)
	}
}

func TestLiveProbeCaptureRecordsRequestMetadataWithoutSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":0}`)
	}))
	defer server.Close()

	capture := &liveProbeCapture{}
	client := &http.Client{Transport: capture.transport()}
	request, err := http.NewRequest(http.MethodPost, server.URL+"/query", strings.NewReader(`{"toolQuery":"600519 最新价"}`))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("apikey", "must-never-appear-in-report")
	request.Header.Set("x-api-key", "must-also-never-appear-in-report")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	_ = response.Body.Close()

	responses := capture.snapshot()
	if len(responses) != 1 {
		t.Fatalf("captured response count=%d, want 1", len(responses))
	}
	got := responses[0]
	if got.RequestMethod != http.MethodPost || got.RequestContentType != "application/json" {
		t.Fatalf("request metadata mismatch: %+v", got)
	}
	if !got.APIKeyHeaderPresent {
		t.Fatal("API key header presence should be recorded")
	}
	if got.RequestBodyBytes <= 0 {
		t.Fatalf("request body length should be recorded: %+v", got)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), "must-never-appear-in-report") || strings.Contains(string(encoded), "must-also-never-appear-in-report") {
		t.Fatalf("API key value leaked into probe report: %s", encoded)
	}
}

func TestLiveProbeCaptureRedactsRedirectQueryValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://redirect.example.invalid/path?token=secret&symbol=600036&mode=full", http.StatusFound)
	}))
	defer server.Close()

	capture := &liveProbeCapture{}
	client := &http.Client{
		Transport:     capture.transport(),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(server.URL + "/quote")
	if err != nil {
		t.Fatalf("GET redirect fixture: %v", err)
	}
	_ = resp.Body.Close()

	responses := capture.snapshot()
	if len(responses) != 1 {
		t.Fatalf("captured response count=%d, want 1", len(responses))
	}
	got := responses[0]
	if got.StatusCode != http.StatusFound {
		t.Fatalf("status=%d, want %d", got.StatusCode, http.StatusFound)
	}
	if got.RedirectEndpoint != "redirect.example.invalid/path" {
		t.Fatalf("redirect endpoint=%q", got.RedirectEndpoint)
	}
	if strings.Join(got.RedirectQueryKeys, ",") != "mode,symbol,token" {
		t.Fatalf("redirect query keys=%v", got.RedirectQueryKeys)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "600036") {
		t.Fatalf("redirect query values leaked into probe report: %s", encoded)
	}
}

func TestLiveProbeErrorSummaryRedactsURLQuery(t *testing.T) {
	err := fmt.Errorf(`tencent request: Get "https://example.invalid/quote?token=secret&symbol=600519": EOF`)
	kind, message := liveProbeErrorSummary(err)
	if kind != "connection_closed" {
		t.Fatalf("error kind = %q, want connection_closed", kind)
	}
	if strings.Contains(message, "secret") || strings.Contains(message, "symbol=600519") {
		t.Fatalf("provider URL query parameters leaked: %q", message)
	}
	if !strings.Contains(message, "https://example.invalid/quote?[query redacted]") {
		t.Fatalf("sanitized endpoint path missing: %q", message)
	}
}

func TestLiveProbeErrorSummaryClassifiesNetworkTimeout(t *testing.T) {
	err := fmt.Errorf("BaoStock login: receive response: %w", &net.OpError{
		Op:  "read",
		Net: "tcp",
		Err: os.ErrDeadlineExceeded,
	})
	kind, message := liveProbeErrorSummary(err)
	if kind != "timeout" {
		t.Fatalf("error kind = %q, want timeout", kind)
	}
	if !strings.Contains(message, "timeout") {
		t.Fatalf("timeout symptom was not preserved: %q", message)
	}
}

func TestLiveProbeErrorSummaryClassifiesNetworkUnavailable(t *testing.T) {
	kind, message := liveProbeErrorSummary(fmt.Errorf("dial tcp 61.129.129.199:443: connect: Network unreachable"))
	if kind != "network_connect" {
		t.Fatalf("error kind = %q, want network_connect", kind)
	}
	if !strings.Contains(message, "Network unreachable") {
		t.Fatalf("network symptom was not preserved: %q", message)
	}
}

func liveProbeTradingCalendarContractError(snapshot *model.TradingCalendarSnapshot, startDate, endDate string) string {
	if snapshot == nil {
		return "provider returned an empty trading-calendar snapshot"
	}
	start, startErr := time.Parse("2006-01-02", startDate)
	end, endErr := time.Parse("2006-01-02", endDate)
	if startErr != nil || endErr != nil || start.After(end) {
		return "invalid trading-calendar probe range"
	}
	expected := int(end.Sub(start)/(24*time.Hour)) + 1
	if snapshot.Market != "cn_a_share" || snapshot.StartDate != startDate || snapshot.EndDate != endDate {
		return "trading-calendar market/date-range identity mismatch"
	}
	if snapshot.TotalDays != expected || len(snapshot.Items) != expected {
		return fmt.Sprintf("trading-calendar coverage mismatch: total=%d items=%d expected=%d", snapshot.TotalDays, len(snapshot.Items), expected)
	}
	tradingDays := 0
	for index, item := range snapshot.Items {
		wantDate := start.AddDate(0, 0, index).Format("2006-01-02")
		if item.Date != wantDate {
			return fmt.Sprintf("trading-calendar row %d date mismatch: got %s want %s", index, item.Date, wantDate)
		}
		if item.IsTradingDay {
			tradingDays++
		}
	}
	if tradingDays != snapshot.TradingDays {
		return fmt.Sprintf("trading-calendar trading-days mismatch: got %d calculated %d", snapshot.TradingDays, tradingDays)
	}
	if snapshot.Source != "baostock" || snapshot.FetchedAt.IsZero() {
		return "trading-calendar source or fetched_at is missing"
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Sprintf("unexpected trading-calendar quality %q", snapshot.QualityStatus)
	}
	return ""
}

func TestLiveTradingCalendarContractRejectsGaps(t *testing.T) {
	snapshot := &model.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: "2026-10-22", EndDate: "2026-10-24",
		TotalDays: 3, TradingDays: 2, Source: "baostock", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityDegraded,
		Items: []model.TradingCalendarDay{
			{Date: "2026-10-22", IsTradingDay: true},
			{Date: "2026-10-24", IsTradingDay: false},
		},
	}
	if got := liveProbeTradingCalendarContractError(snapshot, "2026-10-22", "2026-10-24"); !strings.Contains(got, "coverage mismatch") {
		t.Fatalf("expected coverage mismatch, got %q", got)
	}
}

func liveProbeDragonTigerTradeDate(now time.Time, calendar *model.TradingCalendarSnapshot) string {
	today := now.Format("2006-01-02")
	best := ""
	if calendar != nil {
		for _, day := range calendar.Items {
			if day.IsTradingDay && day.Date < today && day.Date > best {
				best = day.Date
			}
		}
	}
	if best != "" {
		return best
	}
	// 当 BaoStock 日历探测不可用时，退回到上一个工作日；节假日的准确性仍以日历为准。
	candidate := now.AddDate(0, 0, -1)
	for candidate.Weekday() == time.Saturday || candidate.Weekday() == time.Sunday {
		candidate = candidate.AddDate(0, 0, -1)
	}
	return candidate.Format("2006-01-02")
}

func TestLiveProbeDragonTigerDateUsesLastTradingDay(t *testing.T) {
	now := time.Date(2026, 10, 26, 9, 50, 0, 0, time.FixedZone("CST", 8*60*60))
	calendar := &model.TradingCalendarSnapshot{Items: []model.TradingCalendarDay{
		{Date: "2026-10-23", IsTradingDay: true},
		{Date: "2026-10-24", IsTradingDay: false},
		{Date: "2026-10-25", IsTradingDay: false},
		{Date: "2026-10-26", IsTradingDay: true},
	}}
	if got := liveProbeDragonTigerTradeDate(now, calendar); got != "2026-10-23" {
		t.Fatalf("dragon-tiger trade date=%s, want 2026-10-23", got)
	}
	if got := liveProbeDragonTigerTradeDate(now, nil); got != "2026-10-23" {
		t.Fatalf("weekday fallback trade date=%s, want 2026-10-23", got)
	}
}

func hasLiveProbeQualityReason(reasons []string, target string) bool {
	for _, reason := range reasons {
		if reason == target {
			return true
		}
	}
	return false
}

func parseLiveProbeDailySymbols(configured, fallback string) ([]string, error) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return []string{strings.TrimSpace(fallback)}, nil
	}
	symbols := strings.Split(configured, ",")
	seen := make(map[string]struct{}, len(symbols))
	for index := range symbols {
		symbols[index] = strings.TrimSpace(symbols[index])
		if symbols[index] == "" {
			return nil, errors.New("LIVE_PROBE_DAILY_SYMBOLS must not contain empty symbols")
		}
		if _, exists := seen[symbols[index]]; exists {
			return nil, fmt.Errorf("LIVE_PROBE_DAILY_SYMBOLS contains duplicate symbol %q", symbols[index])
		}
		seen[symbols[index]] = struct{}{}
	}
	return symbols, nil
}

func TestParseLiveProbeDailySymbols(t *testing.T) {
	got, err := parseLiveProbeDailySymbols("600036.SH, 002982.SZ", "600519.SH")
	if err != nil || len(got) != 2 || got[0] != "600036.SH" || got[1] != "002982.SZ" {
		t.Fatalf("unexpected parsed daily symbols: symbols=%v err=%v", got, err)
	}
	if got, err := parseLiveProbeDailySymbols("", "600519.SH"); err != nil || len(got) != 1 || got[0] != "600519.SH" {
		t.Fatalf("fallback daily symbol mismatch: symbols=%v err=%v", got, err)
	}
	for _, configured := range []string{"600036.SH,", "600036.SH, ,002982.SZ", "600036.SH,600036.SH"} {
		if _, err := parseLiveProbeDailySymbols(configured, "600519.SH"); err == nil {
			t.Errorf("expected invalid daily symbol list %q to be rejected", configured)
		}
	}
}

func TestLiveProviderProbe(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_PROVIDER_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_PROVIDER_TESTS=1 to call real public provider endpoints")
	}

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	now := time.Now().In(loc)
	startDate := now.AddDate(0, 0, -35).Format("2006-01-02")
	endDate := now.AddDate(0, 0, -1).Format("2006-01-02")
	dailyLimit := 8
	if configuredStart := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_START_DATE")); configuredStart != "" {
		startDate = configuredStart
		dailyLimit = 40
	}
	if configuredEnd := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_END_DATE")); configuredEnd != "" {
		endDate = configuredEnd
		dailyLimit = 40
	}
	parsedStart, startErr := time.ParseInLocation("2006-01-02", startDate, loc)
	parsedEnd, endErr := time.ParseInLocation("2006-01-02", endDate, loc)
	if startErr != nil || endErr != nil || parsedStart.After(parsedEnd) || parsedEnd.After(now) {
		t.Fatalf("invalid live probe daily date range: %s..%s", startDate, endDate)
	}
	quoteSymbol := strings.TrimSpace(os.Getenv("LIVE_PROBE_QUOTE_SYMBOL"))
	if quoteSymbol == "" {
		quoteSymbol = "600519.SH"
	}
	dailySymbol := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_SYMBOL"))
	if dailySymbol == "" {
		dailySymbol = "600036.SH"
	}
	dailySymbols, symbolErr := parseLiveProbeDailySymbols(os.Getenv("LIVE_PROBE_DAILY_SYMBOLS"), dailySymbol)
	if symbolErr != nil {
		t.Fatal(symbolErr)
	}
	dailySymbol = dailySymbols[0]

	report := liveProbeReport{
		GeneratedAt: now.Format(time.RFC3339),
		Runner:      "GitHub Actions hosted runner",
		QuoteSymbol: quoteSymbol,
		DailySymbol: strings.Join(dailySymbols, ","),
		StartDate:   startDate,
		EndDate:     endDate,
		Results:     make([]liveProbeResult, 0, 15),
	}
	var failures []string

	runQuote := func(providerName, expectedSource, symbol string, client *http.Client, call func(context.Context) (*model.Quote, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		quote, callErr := call(ctx)
		result := liveProbeResult{
			Provider: providerName, Capability: "quote", Symbol: symbol,
			ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" quote: "+result.ErrorKind+" ("+result.Error+")")
		case quote == nil:
			result.Status = "invalid"
			result.Error = "provider returned a nil quote without an error"
			failures = append(failures, providerName+" quote: nil result")
		case quote.Symbol != symbol || quote.Source != expectedSource:
			result.Status = "invalid"
			result.Quote = quote
			result.Error = fmt.Sprintf("identity mismatch: symbol=%q source=%q", quote.Symbol, quote.Source)
			failures = append(failures, providerName+" quote: identity mismatch")
		case quote.CurrentPrice == nil || quote.Volume == nil:
			result.Status = "invalid"
			result.Quote = quote
			result.Error = "quote response is missing current_price or volume"
			failures = append(failures, providerName+" quote: incomplete required fields")
		case math.IsNaN(*quote.CurrentPrice) || math.IsInf(*quote.CurrentPrice, 0) || *quote.CurrentPrice <= 0 || *quote.Volume < 0:
			result.Status = "invalid"
			result.Quote = quote
			result.Error = "quote response has an invalid price or volume"
			failures = append(failures, providerName+" quote: invalid numeric fields")
		case quote.Amount == nil && (quote.RawAmount != nil || quote.RawAmountField != ""):
			result.Status = "invalid"
			result.Quote = quote
			result.Error = "missing amount still has raw amount value/field metadata"
			failures = append(failures, providerName+" quote: inconsistent amount metadata")
		case quote.Amount == nil && quote.QualityStatus == model.QualityValid:
			result.Status = "invalid"
			result.Quote = quote
			result.Error = "amount is missing but quote quality is marked valid"
			failures = append(failures, providerName+" quote: missing amount not marked degraded")
		default:
			result.Status = "returned"
			result.Quote = quote
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runStockBasic := func(providerName, symbol string, client *http.Client, call func(context.Context) (*model.StockBasic, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := call(ctx)
		result := liveProbeResult{Provider: providerName, Capability: "stock_basic", Symbol: symbol, ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" stock_basic: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil:
			result.Status, result.Error = "invalid", "provider returned an empty stock-basic response"
			failures = append(failures, providerName+" stock_basic: nil result")
		case item.Symbol != symbol || item.Source != providerName || strings.TrimSpace(item.Name) == "":
			result.Status, result.Error, result.StockBasic = "invalid", "stock-basic identity/name contract mismatch", item
			failures = append(failures, providerName+" stock_basic: contract mismatch")
		case item.QualityStatus == model.QualityDegraded && (hasLiveProbeQualityReason(item.QualityReasons, "provider_snapshot_timestamp_not_exposed") || hasLiveProbeQualityReason(item.QualityReasons, "market_profile_timestamp_not_exposed")):
			// 静态身份字段没有源端快照时间时应保留 degraded；这不是身份数据无效。
			result.Status, result.StockBasic = "returned_degraded", item
		case item.QualityStatus != model.QualityValid:
			result.Status, result.Error, result.StockBasic = "invalid", "stock-basic quality status is not acceptable for the identity contract", item
			failures = append(failures, providerName+" stock_basic: invalid quality")
		default:
			result.Status, result.StockBasic = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runStockSearch := func(searchProvider StockSearchProvider, client *http.Client, query, expectedSymbol string, timeout time.Duration) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		started := time.Now()
		snapshot, callErr := searchProvider.SearchStocks(ctx, query, 10)
		providerName := searchProvider.Name()
		result := liveProbeResult{
			Provider: providerName, Capability: "stock_search", Symbol: expectedSymbol,
			ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" stock_search: "+result.ErrorKind+" ("+result.Error+")")
		case snapshot == nil || snapshot.Query != query || snapshot.Source != providerName || snapshot.FetchedAt.IsZero():
			result.Status, result.Error, result.StockSearch = "invalid", "stock-search snapshot identity/source/fetched_at mismatch", snapshot
			failures = append(failures, providerName+" stock_search: snapshot identity mismatch")
		case snapshot.Total < len(snapshot.Items) || len(snapshot.Items) == 0:
			result.Status, result.Error, result.StockSearch = "invalid", "stock-search total/items are inconsistent or empty", snapshot
			failures = append(failures, providerName+" stock_search: empty or inconsistent result")
		default:
			found := false
			for _, item := range snapshot.Items {
				if item.Symbol == expectedSymbol && item.Name != "" && item.Code != "" {
					found = true
					break
				}
			}
			if !found {
				result.Status, result.Error = "invalid", "known Chinese stock-name query did not return 600519.SH"
				failures = append(failures, providerName+" stock_search: expected 600519.SH was not returned")
			} else if snapshot.QualityStatus == model.QualityInvalid || snapshot.QualityStatus == model.QualityUnknown {
				result.Status, result.Error = "invalid", "stock-search result has unusable quality"
				failures = append(failures, providerName+" stock_search: unusable quality")
			} else {
				result.Status = "returned"
			}
			result.StockSearch = snapshot
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runStockAnnouncements := func(eastmoney *Eastmoney, symbol, startDate, endDate string) {
		capture := &liveProbeCapture{}
		eastmoney.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := eastmoney.FetchStockAnnouncements(ctx, symbol, startDate, endDate, 1, 20)
		result := liveProbeResult{Provider: eastmoney.Name(), Capability: "stock_announcements", Symbol: symbol, ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "eastmoney stock_announcements: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.Symbol != symbol || item.StartDate != startDate || item.EndDate != endDate || item.Source != "eastmoney":
			result.Status, result.Error, result.Announcements = "invalid", "announcement snapshot identity mismatch", item
			failures = append(failures, "eastmoney stock_announcements: identity mismatch")
		case item.Total == 0 && !item.HasData && item.QualityStatus == model.QualityUnknown:
			result.Status, result.Announcements = "empty", item
		case item.Total < 0 || item.Pages < 1 || item.Returned != len(item.Items) || item.Returned == 0 || item.Total < item.Returned:
			result.Status, result.Error, result.Announcements = "invalid", "announcement page counters are inconsistent", item
			failures = append(failures, "eastmoney stock_announcements: page counters inconsistent")
		default:
			result.Status, result.Announcements = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runStockBoards := func(providerName, symbol string, client *http.Client, call func(context.Context) (*model.StockBoardSnapshot, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := call(ctx)
		result := liveProbeResult{Provider: providerName, Capability: "stock_boards", Symbol: symbol, ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" stock_boards: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.Symbol != symbol || item.Source != providerName:
			result.Status, result.Error, result.StockBoards = "invalid", "stock-board symbol/source contract mismatch", item
			failures = append(failures, providerName+" stock_boards: contract mismatch")
		case !item.HasData || len(item.Items) == 0 || item.Total != len(item.Items):
			result.Status, result.Error, result.StockBoards = "invalid", "stock-board membership response is empty or incomplete", item
			failures = append(failures, providerName+" stock_boards: empty or incomplete result")
		default:
			result.Status, result.StockBoards = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runSectorRankings := func(providerName, category string, client *http.Client, call func(context.Context) (*model.SectorRankingSnapshot, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := call(ctx)
		result := liveProbeResult{
			Provider: providerName, Capability: "sector_rankings", SectorType: category,
			ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" sector_rankings/"+category+": "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.Category != category || item.Source != providerName || len(item.Items) == 0:
			result.Status, result.Error, result.SectorRankings = "invalid", "sector-ranking category, source, or item contract mismatch", item
			failures = append(failures, providerName+" sector_rankings/"+category+": contract mismatch")
		default:
			result.Status, result.SectorRankings = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runIndexQuotes := func(providerName string, client *http.Client, call func(context.Context) (*model.IndexQuoteSnapshot, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := call(ctx)
		result := liveProbeResult{Provider: providerName, Capability: "index_quotes", ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" index_quotes: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || len(item.Items) == 0 || item.Source != providerName:
			result.Status, result.Error, result.IndexQuotes = "invalid", "index-quote source/item contract mismatch", item
			failures = append(failures, providerName+" index_quotes: contract mismatch")
		default:
			result.Status, result.IndexQuotes = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runMarketBreadth := func(eastmoney *Eastmoney) {
		capture := &liveProbeCapture{}
		eastmoney.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := eastmoney.FetchMarketBreadth(ctx)
		result := liveProbeResult{Provider: eastmoney.Name(), Capability: "market_breadth", ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "eastmoney market_breadth: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil:
			result.Status, result.Error = "invalid", "market-breadth provider returned nil"
			failures = append(failures, "eastmoney market_breadth: nil snapshot")
		case item.Source != "eastmoney" || item.TotalSecurities <= 0 || item.CoveredSecurities != item.TotalSecurities || item.AdvancingCount+item.DecliningCount+item.UnchangedCount+item.UnclassifiedCount != item.CoveredSecurities:
			result.Status, result.Error, result.MarketBreadth = "invalid", "market-breadth coverage/count contract mismatch", item
			failures = append(failures, "eastmoney market_breadth: coverage/count contract mismatch")
		default:
			result.Status, result.MarketBreadth = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}
	runMarketCapitalFlow := func(eastmoney *Eastmoney, startDate, endDate string) {
		capture := &liveProbeCapture{}
		eastmoney.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := eastmoney.FetchMarketCapitalFlow(ctx, startDate, endDate)
		result := liveProbeResult{Provider: eastmoney.Name(), Capability: "market_capital_flow", ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "eastmoney market_capital_flow: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.Source != "eastmoney" || item.StartDate != startDate || item.EndDate != endDate:
			result.Status, result.Error, result.MarketCapitalFlow = "invalid", "market capital-flow source/date-range contract mismatch", item
			failures = append(failures, "eastmoney market_capital_flow: source/date-range mismatch")
		case item.Total != len(item.Items) || item.Total == 0 || item.QualityStatus != model.QualityDegraded:
			result.Status, result.Error, result.MarketCapitalFlow = "invalid", "market capital-flow count or publication-quality contract mismatch", item
			failures = append(failures, "eastmoney market_capital_flow: count/quality mismatch")
		default:
			hasMainFlow := false
			for index, row := range item.Items {
				if row.TradeDate < startDate || row.TradeDate > endDate || (index > 0 && row.TradeDate <= item.Items[index-1].TradeDate) {
					result.Status, result.Error = "invalid", "market capital-flow rows are out of range or not strictly ascending"
					break
				}
				if row.NetAmountCNY != nil && finiteNumber(*row.NetAmountCNY) {
					hasMainFlow = true
				}
			}
			if result.Status == "invalid" {
				failures = append(failures, "eastmoney market_capital_flow: row date/order contract mismatch")
			} else if !hasMainFlow {
				result.Status, result.Error = "invalid", "market capital-flow has no usable main net-inflow observations"
				failures = append(failures, "eastmoney market_capital_flow: no usable main net-inflow values")
			} else {
				result.Status, result.MarketCapitalFlow = "returned_degraded", item
			}
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runLimitPool := func(eastmoney *Eastmoney, poolType, tradeDate string) {
		capture := &liveProbeCapture{}
		eastmoney.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := eastmoney.FetchLimitPool(ctx, poolType, tradeDate, 30)
		result := liveProbeResult{Provider: eastmoney.Name(), Capability: "limit_pool", PoolType: poolType, ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "eastmoney limit_pool/"+poolType+": "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.PoolType != poolType || item.TradeDate != tradeDate || item.Source != "eastmoney":
			result.Status, result.Error, result.LimitPool = "invalid", "limit-pool identity contract mismatch", item
			failures = append(failures, "eastmoney limit_pool/"+poolType+": identity mismatch")
		case item.HasData && len(item.Items) == 0:
			result.Status, result.Error, result.LimitPool = "invalid", "has_data=true but item list is empty", item
			failures = append(failures, "eastmoney limit_pool/"+poolType+": empty items despite has_data")
		case !item.HasData:
			// Empty may mean non-trading date or unavailable source, never a verified zero count.
			result.Status, result.LimitPool = "empty", item
		default:
			result.Status, result.LimitPool = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runDragonTiger := func(eastmoney *Eastmoney, tradeDate string) {
		capture := &liveProbeCapture{}
		eastmoney.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := eastmoney.FetchDragonTiger(ctx, tradeDate, 1, 100)
		result := liveProbeResult{Provider: eastmoney.Name(), Capability: "dragon_tiger", ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot()}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "eastmoney dragon_tiger: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil || item.TradeDate != tradeDate || item.Source != "eastmoney":
			result.Status, result.Error, result.DragonTiger = "invalid", "dragon-tiger date/source contract mismatch", item
			failures = append(failures, "eastmoney dragon_tiger: identity mismatch")
		case item.Total < item.SourceReturned || item.SourceReturned != item.Returned+item.ExcludedNonAShareCount || item.Returned != len(item.Items):
			result.Status, result.Error, result.DragonTiger = "invalid", "dragon-tiger source/accepted/excluded count mismatch", item
			failures = append(failures, "eastmoney dragon_tiger: source/accepted/excluded count mismatch")
		case !item.HasData:
			// 当前源分页可能只含非 A 股记录；保持 unknown，不把它归为确定的零上榜。
			result.Status, result.DragonTiger = "empty", item
		case item.Total < item.Returned || item.Returned == 0 || item.Pages < 1:
			result.Status, result.Error, result.DragonTiger = "invalid", "dragon-tiger page contract mismatch", item
			failures = append(failures, "eastmoney dragon_tiger: incomplete page contract")
		default:
			result.Status, result.DragonTiger = "returned", item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runDaily := func(providerName, sourceName, symbol string, basis model.AdjustmentBasis, client *http.Client, call func(context.Context) ([]model.DailyBar, error)) {
		capture := &liveProbeCapture{}
		if client != nil {
			client.Transport = capture.transport()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		started := time.Now()
		bars, callErr := call(ctx)
		result := liveProbeResult{
			Provider: providerName, Capability: "daily_bars", Symbol: symbol,
			Adjustment: basis, ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
			BarCount: len(bars),
		}
		contractError := ""
		if callErr == nil && len(bars) > 0 {
			contractError = liveProbeDailyContractError(bars, providerName, sourceName, symbol, basis, startDate, endDate, dailyLimit)
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, providerName+" daily_bars "+string(basis)+": "+result.ErrorKind+" ("+result.Error+")")
		case len(bars) == 0:
			result.Status = "invalid"
			result.Error = "provider returned an empty bar series without an error"
			failures = append(failures, providerName+" daily_bars "+string(basis)+": empty result")
		case contractError != "":
			result.Status = "invalid"
			result.Error = contractError
			failures = append(failures, providerName+" daily_bars "+string(basis)+": "+contractError)
			result.SampleBars = append([]model.DailyBar(nil), bars...)
		default:
			result.Status = "returned"
			// 历史窗口探测保留完整样本以便离线对账；常规近期探测仍只保留最新三条。
			first := 0
			if dailyLimit <= 8 {
				first = len(bars) - 3
				if first < 0 {
					first = 0
				}
			}
			result.SampleBars = append([]model.DailyBar(nil), bars[first:]...)
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	// public-daily-only 对 Sina、Tencent、Eastmoney、Yahoo 各执行一次未复权日 K 请求；跳过 quote、复权、Universe、新闻及其他高成本能力。
	if os.Getenv("MARKET_DATA_LIVE_PUBLIC_DAILY_ONLY") == "1" {
		sina := NewSina(12*time.Second, "")
		tencent := NewTencent(12 * time.Second)
		eastmoney := NewEastmoney(12*time.Second, "", "")
		yahoo := NewYahooFinance(12*time.Second, "")
		for _, symbol := range dailySymbols {
			runDaily("sina", "sina", symbol, model.AdjustmentNone, sina.client, func(ctx context.Context) ([]model.DailyBar, error) {
				return sina.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
			})
			runDaily("tencent", "tencent", symbol, model.AdjustmentNone, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
				return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
			})
			runDaily("eastmoney", "eastmoney", symbol, model.AdjustmentNone, eastmoney.client, func(ctx context.Context) ([]model.DailyBar, error) {
				return eastmoney.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
			})
			runDaily("yahoo", "yahoo", symbol, model.AdjustmentNone, yahoo.client, func(ctx context.Context) ([]model.DailyBar, error) {
				return yahoo.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
			})
		}
		if os.Getenv("MARKET_DATA_LIVE_PUBLIC_ADJUSTED") == "1" {
			for _, symbol := range dailySymbols {
				for _, adjustment := range []model.AdjustmentBasis{model.AdjustmentForward, model.AdjustmentBackward} {
					// Sina 明确只支持 none；不发送无效的 adjusted 请求。
					report.Results = append(report.Results, liveProbeResult{
						Provider: "sina", Capability: "daily_bars", Symbol: symbol,
						Adjustment: adjustment, Status: "not_supported",
						Error: "Sina K-line endpoint only supports none adjustment; adjusted request intentionally skipped",
					})
					runDaily("tencent", "tencent", symbol, adjustment, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
						return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, adjustment)
					})
					runDaily("eastmoney", "eastmoney", symbol, adjustment, eastmoney.client, func(ctx context.Context) ([]model.DailyBar, error) {
						return eastmoney.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, adjustment)
					})
					runDaily("yahoo", "yahoo", symbol, adjustment, yahoo.client, func(ctx context.Context) ([]model.DailyBar, error) {
						return yahoo.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, adjustment)
					})
				}
			}
		}
		report.Failures = failures
		encoded, marshalErr := json.MarshalIndent(report, "", "  ")
		if marshalErr != nil {
			t.Errorf("marshal public daily-only report: %v", marshalErr)
		} else {
			t.Logf("LIVE_PROVIDER_REPORT_BEGIN\n%s\nLIVE_PROVIDER_REPORT_END", encoded)
			if outputPath := strings.TrimSpace(os.Getenv("LIVE_PROVIDER_REPORT_PATH")); outputPath != "" {
				if writeErr := os.WriteFile(outputPath, append(encoded, '\n'), 0o644); writeErr != nil {
					t.Errorf("write public daily-only report: %v", writeErr)
				}
			}
		}
		if len(failures) > 0 {
			t.Errorf("%d public daily-only probe(s) failed; inspect LIVE_PROVIDER_RESULT records", len(failures))
		}
		return
	}
	runChip := func(mx *MiaoXiang, symbol string) {
		capture := &liveProbeCapture{}
		mx.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := mx.FetchChipDistribution(ctx, symbol)
		result := liveProbeResult{
			Provider: mx.Name(), Capability: "chip_distribution", Symbol: symbol,
			ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "miaoxiang chip_distribution: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil:
			result.Status = "invalid"
			result.Error = "MX API returned a nil chip distribution without an error"
			failures = append(failures, "miaoxiang chip_distribution: nil result")
		case item.Symbol != symbol || item.Source != mx.Name() || item.FetchedAt.IsZero() || !finiteNumber(item.AverageCost) || item.AverageCost <= 0:
			result.Status = "invalid"
			result.ChipDistribution = item
			result.Error = "MX chip distribution identity or average-cost contract is invalid"
			failures = append(failures, "miaoxiang chip_distribution: contract mismatch")
		case item.QualityStatus != model.QualityDegraded:
			result.Status = "invalid"
			result.ChipDistribution = item
			result.Error = "MX chip distribution must retain degraded publication-availability quality"
			failures = append(failures, "miaoxiang chip_distribution: invalid quality")
		default:
			// 妙想缺少明确可用时间，degraded 是预期结果，不能要求它伪装成 valid。
			result.Status = "returned"
			result.ChipDistribution = item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runFlow := func(mx *MiaoXiang, symbol string) {
		capture := &liveProbeCapture{}
		mx.client.Transport = capture.transport()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		started := time.Now()
		item, callErr := mx.FetchCapitalFlow(ctx, symbol)
		result := liveProbeResult{
			Provider: mx.Name(), Capability: "capital_flow", Symbol: symbol,
			ElapsedMS: time.Since(started).Milliseconds(), HTTP: capture.snapshot(),
		}
		switch {
		case callErr != nil:
			result.Status = "failed"
			result.ErrorKind, result.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "miaoxiang capital_flow: "+result.ErrorKind+" ("+result.Error+")")
		case item == nil:
			result.Status = "invalid"
			result.Error = "MX API returned a nil capital-flow response without an error"
			failures = append(failures, "miaoxiang capital_flow: nil result")
		case item.Symbol != symbol || item.Source != mx.Name() || item.FetchedAt.IsZero() || item.Observations <= 0 || item.ProviderDate == "":
			result.Status = "invalid"
			result.CapitalFlow = item
			result.Error = "MX capital-flow identity or observation count is invalid"
			failures = append(failures, "miaoxiang capital_flow: contract mismatch")
		case item.QualityStatus != model.QualityDegraded:
			result.Status = "invalid"
			result.CapitalFlow = item
			result.Error = "MX capital flow must retain degraded publication-availability quality"
			failures = append(failures, "miaoxiang capital_flow: invalid quality")
		case item.MainNetInflow != nil && !finiteNumber(*item.MainNetInflow),
			item.Inflow5D != nil && !finiteNumber(*item.Inflow5D),
			item.Inflow10D != nil && !finiteNumber(*item.Inflow10D):
			result.Status = "invalid"
			result.CapitalFlow = item
			result.Error = "MX capital flow contains a non-finite amount"
			failures = append(failures, "miaoxiang capital_flow: non-finite amount")
		default:
			result.Status = "returned"
			result.CapitalFlow = item
		}
		report.Results = append(report.Results, result)
		encoded, _ := json.Marshal(result)
		t.Logf("LIVE_PROVIDER_RESULT %s", encoded)
	}

	runMX := strings.TrimSpace(os.Getenv("MARKET_DATA_LIVE_MX_TESTS")) == "1"
	mxAPIKey := strings.TrimSpace(os.Getenv("MARKET_DATA_MX_API_KEY"))
	if mxAPIKey == "" {
		mxAPIKey = strings.TrimSpace(os.Getenv("MX_APIKEY"))
	}
	if runMX {
		if mxAPIKey == "" {
			failures = append(failures, "miaoxiang: live test explicitly enabled but MX API key is missing")
			report.Results = append(report.Results,
				liveProbeResult{Provider: "miaoxiang", Capability: "chip_distribution", Symbol: dailySymbol, Status: "failed", Error: "MX API key is missing"},
				liveProbeResult{Provider: "miaoxiang", Capability: "capital_flow", Symbol: dailySymbol, Status: "failed", Error: "MX API key is missing"})
		} else if mx, mxErr := NewMiaoXiang(mxAPIKey, strings.TrimSpace(os.Getenv("MARKET_DATA_MX_API_URL")), 20*time.Second); mxErr != nil {
			failures = append(failures, "miaoxiang: configure live probe failed: "+mxErr.Error())
			report.Results = append(report.Results,
				liveProbeResult{Provider: "miaoxiang", Capability: "chip_distribution", Symbol: dailySymbol, Status: "failed", Error: "MX API configuration rejected"},
				liveProbeResult{Provider: "miaoxiang", Capability: "capital_flow", Symbol: dailySymbol, Status: "failed", Error: "MX API configuration rejected"})
		} else {
			runChip(mx, dailySymbol)
			runFlow(mx, dailySymbol)
		}
	} else {
		// MX API 有独立 Key/调用配额，普通 PR CI 明确记录为 skipped，不偷偷消耗线上请求额度。
		report.Results = append(report.Results,
			liveProbeResult{Provider: "miaoxiang", Capability: "chip_distribution", Symbol: dailySymbol, Status: "skipped", Error: "set MARKET_DATA_LIVE_MX_TESTS=1 and provide MX_APIKEY to run the opt-in live probe"},
			liveProbeResult{Provider: "miaoxiang", Capability: "capital_flow", Symbol: dailySymbol, Status: "skipped", Error: "set MARKET_DATA_LIVE_MX_TESTS=1 and provide MX_APIKEY to run the opt-in live probe"})
	}

	sina := NewSina(12*time.Second, "")
	runQuote("sina", "sina", quoteSymbol, sina.client, func(ctx context.Context) (*model.Quote, error) {
		return sina.FetchQuote(ctx, quoteSymbol)
	})
	for _, symbol := range dailySymbols {
		runDaily("sina", "sina", symbol, model.AdjustmentNone, sina.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return sina.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
		})
	}

	tencent := NewTencent(12 * time.Second)
	runQuote("tencent", "tencent", quoteSymbol, tencent.client, func(ctx context.Context) (*model.Quote, error) {
		return tencent.FetchQuote(ctx, quoteSymbol)
	})
	for _, symbol := range dailySymbols {
		runDaily("tencent", "tencent", symbol, model.AdjustmentNone, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
		})
		runDaily("tencent", "tencent", symbol, model.AdjustmentForward, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentForward)
		})
		runDaily("tencent", "tencent", symbol, model.AdjustmentBackward, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentBackward)
		})
	}

	// Cross-market coverage: Shenzhen ChiNext and Shanghai STAR Market are probed
	// independently so a Shanghai Main Board success cannot stand in for them.
	for _, marketSample := range []struct {
		name   string
		symbol string
	}{
		{name: "chinext", symbol: "300750.SZ"},
		{name: "star_market", symbol: "688981.SH"},
	} {
		symbol := marketSample.symbol
		runQuote("sina-"+marketSample.name, "sina", symbol, sina.client, func(ctx context.Context) (*model.Quote, error) {
			return sina.FetchQuote(ctx, symbol)
		})
		runQuote("tencent-"+marketSample.name, "tencent", symbol, tencent.client, func(ctx context.Context) (*model.Quote, error) {
			return tencent.FetchQuote(ctx, symbol)
		})
		runDaily("sina-"+marketSample.name, "sina", symbol, model.AdjustmentNone, sina.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return sina.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
		})
		runDaily("tencent-"+marketSample.name, "tencent", symbol, model.AdjustmentNone, tencent.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return tencent.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
		})
	}

	eastmoney := NewEastmoney(12*time.Second, "", "")
	runStockBasic("eastmoney", dailySymbol, eastmoney.client, func(ctx context.Context) (*model.StockBasic, error) {
		return eastmoney.FetchStockBasic(ctx, dailySymbol)
	})
	tencentSearch := NewTencent(15 * time.Second)
	runStockSearch(tencentSearch, tencentSearch.client, "贵州茅台", "600519.SH", 15*time.Second)
	runStockSearch(eastmoney, eastmoney.client, "贵州茅台", "600519.SH", 4*time.Minute)
	announcementStart := now.AddDate(0, 0, -7).Format("2006-01-02")
	announcementEnd := now.AddDate(0, 0, -1).Format("2006-01-02")
	runStockAnnouncements(eastmoney, dailySymbol, announcementStart, announcementEnd)
	runStockBoards("eastmoney", dailySymbol, eastmoney.client, func(ctx context.Context) (*model.StockBoardSnapshot, error) {
		return eastmoney.FetchStockBoards(ctx, dailySymbol)
	})
	runSectorRankings("eastmoney", "industry", eastmoney.client, func(ctx context.Context) (*model.SectorRankingSnapshot, error) {
		return eastmoney.FetchSectorRankings(ctx, "industry", 10)
	})
	runSectorRankings("eastmoney", "concept", eastmoney.client, func(ctx context.Context) (*model.SectorRankingSnapshot, error) {
		return eastmoney.FetchSectorRankings(ctx, "concept", 10)
	})
	runIndexQuotes("eastmoney", eastmoney.client, func(ctx context.Context) (*model.IndexQuoteSnapshot, error) {
		return eastmoney.FetchIndexQuotes(ctx)
	})
	runMarketBreadth(eastmoney)
	runMarketCapitalFlow(eastmoney, startDate, endDate)
	for _, poolType := range []string{"up", "down", "broken"} {
		runLimitPool(eastmoney, poolType, now.Format("2006-01-02"))
	}
	runQuote("eastmoney", "eastmoney", dailySymbol, eastmoney.client, func(ctx context.Context) (*model.Quote, error) {
		return eastmoney.FetchQuote(ctx, dailySymbol)
	})
	eastmoneyDelay := NewEastmoneyConfigured(12*time.Second, "https://push2delay.eastmoney.com/api/qt/stock/get", "", "")
	runQuote("eastmoney-delay", "eastmoney", dailySymbol, eastmoneyDelay.client, func(ctx context.Context) (*model.Quote, error) {
		return eastmoneyDelay.FetchQuote(ctx, dailySymbol)
	})
	for _, symbol := range dailySymbols {
		runDaily("eastmoney", "eastmoney", symbol, model.AdjustmentForward, eastmoney.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return eastmoney.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentForward)
		})
		runDaily("eastmoney", "eastmoney", symbol, model.AdjustmentBackward, eastmoney.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return eastmoney.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentBackward)
		})
	}

	baostockClient := baostock.NewClient(baostock.Config{ConnectTimeout: 8 * time.Second, RequestTimeout: 20 * time.Second})
	baostockProvider := NewBaostock(baostockClient)
	beforeBaoStockDaily := len(report.Results)
	for _, symbol := range dailySymbols {
		runDaily("baostock", "baostock", symbol, model.AdjustmentForward, nil, func(ctx context.Context) ([]model.DailyBar, error) {
			return baostockProvider.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentForward)
		})
		runDaily("baostock", "baostock", symbol, model.AdjustmentBackward, nil, func(ctx context.Context) ([]model.DailyBar, error) {
			return baostockProvider.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentBackward)
		})
	}
	dailyProbePassed := false
	for _, result := range report.Results[beforeBaoStockDaily:] {
		if result.Provider == "baostock" &&
			result.Capability == "daily_bars" &&
			result.Adjustment == model.AdjustmentForward &&
			result.Status == "returned" {
			dailyProbePassed = true
			break
		}
	}
	calendarStart := now.AddDate(0, 0, -14).Format("2006-01-02")
	calendarEnd := now.Format("2006-01-02")
	calendarResult := liveProbeResult{Provider: "baostock", Capability: "trading_calendar"}
	if dailyProbePassed {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		started := time.Now()
		snapshot, callErr := baostockProvider.FetchTradingCalendar(ctx, calendarStart, calendarEnd)
		cancel()
		calendarResult.ElapsedMS = time.Since(started).Milliseconds()
		calendarResult.TradingCalendar = snapshot
		switch {
		case callErr != nil:
			calendarResult.Status = "failed"
			calendarResult.ErrorKind, calendarResult.Error = liveProbeErrorSummary(callErr)
			failures = append(failures, "baostock trading_calendar: "+calendarResult.ErrorKind+" ("+calendarResult.Error+")")
		case liveProbeTradingCalendarContractError(snapshot, calendarStart, calendarEnd) != "":
			calendarResult.Status = "invalid"
			calendarResult.Error = liveProbeTradingCalendarContractError(snapshot, calendarStart, calendarEnd)
			failures = append(failures, "baostock trading_calendar: "+calendarResult.Error)
		default:
			calendarResult.Status = "returned"
		}
	} else {
		calendarResult.Status = "skipped"
		calendarResult.Error = "skipped because BaoStock daily-bar probe could not establish a working TCP session; no duplicate timeout request was sent"
	}
	report.Results = append(report.Results, calendarResult)
	runDragonTiger(eastmoney, liveProbeDragonTigerTradeDate(now, calendarResult.TradingCalendar))
	calendarJSON, _ := json.Marshal(calendarResult)
	t.Logf("LIVE_PROVIDER_RESULT %s", calendarJSON)
	yahoo := NewYahooFinance(12*time.Second, "")
	runQuote("yahoo", "yahoo", quoteSymbol, yahoo.client, func(ctx context.Context) (*model.Quote, error) {
		return yahoo.FetchQuote(ctx, quoteSymbol)
	})
	for _, symbol := range dailySymbols {
		runDaily("yahoo", "yahoo", symbol, model.AdjustmentForward, yahoo.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return yahoo.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentForward)
		})
		runDaily("yahoo", "yahoo", symbol, model.AdjustmentBackward, yahoo.client, func(ctx context.Context) ([]model.DailyBar, error) {
			return yahoo.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentBackward)
		})
	}

	if os.Getenv("MARKET_DATA_LIVE_NETEASE_TESTS") == "1" {
		netease := NewNetease(12*time.Second, "")
		runQuote("netease", "netease", quoteSymbol, netease.client, func(ctx context.Context) (*model.Quote, error) {
			return netease.FetchQuote(ctx, quoteSymbol)
		})
		for _, symbol := range dailySymbols {
			runDaily("netease", "netease", symbol, model.AdjustmentNone, netease.client, func(ctx context.Context) ([]model.DailyBar, error) {
				return netease.FetchDailyBars(ctx, symbol, startDate, endDate, dailyLimit, model.AdjustmentNone)
			})
		}
	} else {
		report.Results = append(report.Results,
			liveProbeResult{Provider: "netease", Capability: "quote", Symbol: quoteSymbol, Status: "skipped", Error: "NetEase quote endpoint DNS resolution failed in hosted runners; set MARKET_DATA_LIVE_NETEASE_TESTS=1 to retry"},
			liveProbeResult{Provider: "netease", Capability: "daily_bars", Symbol: dailySymbol, Adjustment: model.AdjustmentNone, Status: "skipped", Error: "NetEase historical CSV endpoint returned HTTP 502; set MARKET_DATA_LIVE_NETEASE_TESTS=1 to retry"},
		)
	}

	if closeErr := baostockClient.Close(); closeErr != nil {
		t.Logf("LIVE_PROVIDER_CLEANUP warning provider=baostock error=%q", closeErr.Error())
	}

	report.Failures = failures
	encoded, marshalErr := json.MarshalIndent(report, "", "  ")
	if marshalErr != nil {
		t.Errorf("marshal live provider report: %v", marshalErr)
	} else {
		t.Logf("LIVE_PROVIDER_REPORT_BEGIN\n%s\nLIVE_PROVIDER_REPORT_END", encoded)
		if outputPath := strings.TrimSpace(os.Getenv("LIVE_PROVIDER_REPORT_PATH")); outputPath != "" {
			if writeErr := os.WriteFile(outputPath, append(encoded, '\n'), 0o644); writeErr != nil {
				t.Errorf("write live provider report: %v", writeErr)
			}
		}
	}
	if len(failures) > 0 {
		t.Errorf("%d live provider probe(s) failed; inspect LIVE_PROVIDER_RESULT records and the uploaded report artifact", len(failures))
	}
}
