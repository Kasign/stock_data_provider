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

const eastmoneyVersion = "eastmoney-stock-api-v1"

// Bound implicit historical requests so old out-of-window rows do not pollute
// quality warnings when callers only want the most recent N trading bars.
const eastmoneyLookbackDaysPerBar = 4
const eastmoneyLookbackBufferDays = 30

// Eastmoney limit-pool responses can be shorter than the source total; fetch small pages until the requested coverage is reached.
const eastmoneyLimitPoolPageSize = 30

// eastmoneyFullLimitPoolMaxRows bounds full-pool paging. A limit pool can never hold more
// rows than the listed A-share universe (roughly 5.4k), so a larger reported total means the
// provider response is not trustworthy: fail closed instead of paging toward it.
const eastmoneyFullLimitPoolMaxRows = 6000

// defaultEastmoneyUT is the public web token commonly used by Eastmoney front-end clients.
// It is not a user credential or private API key; deployments can override it if Eastmoney rotates it.
const defaultEastmoneyUT = "7eea3edcaed734bea9cbfc24409ed989"
const defaultEastmoneyStockBasicURL = "https://datacenter.eastmoney.com/securities/api/data/v1/get"
const defaultEastmoneySectorRankingURL = "https://push2.eastmoney.com/api/qt/clist/get"
const defaultEastmoneyIndexURL = "https://push2.eastmoney.com/api/qt/ulist.np/get"
const defaultEastmoneyStockBoardsURL = "https://push2.eastmoney.com/api/qt/slist/get"
const defaultEastmoneyCapitalFlowURL = "https://push2.eastmoney.com/api/qt/stock/fflow/kline/get"

type Eastmoney struct {
	client           *http.Client
	httpDoers        map[string]HTTPDoer
	quoteURL         string
	klineURL         string
	stockBasicURL    string
	sectorRankingURL string
	stockListURL     string
	indexURL         string
	marketBreadthURL string
	limitPoolBaseURL string
	stockBoardsURL   string
	capitalFlowURL   string
	dragonTigerURL   string
	announcementURL  string
	hotRankingURL    string
	hotSurgeURL      string
	ut               string

	stockSearchMu         sync.Mutex
	stockSearchIndex      []model.StockSearchItem
	stockSearchFetchedAt  time.Time
	stockSearchQuality    model.QualityStatus
	stockSearchReasons    []string
	stockSearchLoading    chan struct{}
	stockSearchRetryAfter time.Time
	stockSearchLastError  string
}

func NewEastmoney(timeout time.Duration, quoteURL, klineURL string) *Eastmoney {
	return NewEastmoneyConfigured(timeout, quoteURL, klineURL, "")
}

// NewEastmoneyConfigured allows the public Eastmoney front-end token to be overridden without changing endpoint URLs.
func NewEastmoneyConfigured(timeout time.Duration, quoteURL, klineURL, ut string) *Eastmoney {
	return NewEastmoneyConfiguredWithStockBasic(timeout, quoteURL, klineURL, "", ut)
}

// NewEastmoneyConfiguredWithStockBasic configures the independent F10 security-identity endpoint.
func NewEastmoneyConfiguredWithStockBasic(timeout time.Duration, quoteURL, klineURL, stockBasicURL, ut string) *Eastmoney {
	return NewEastmoneyConfiguredWithMarketData(timeout, quoteURL, klineURL, stockBasicURL, "", ut)
}

// NewEastmoneyConfiguredWithMarketData configures independent F10 and sector-ranking endpoints.
func NewEastmoneyConfiguredWithMarketData(timeout time.Duration, quoteURL, klineURL, stockBasicURL, sectorRankingURL, ut string) *Eastmoney {
	return NewEastmoneyConfiguredWithIndices(timeout, quoteURL, klineURL, stockBasicURL, sectorRankingURL, "", ut)
}

// NewEastmoneyConfiguredWithIndices configures independent F10, board ranking and index endpoints.
func NewEastmoneyConfiguredWithIndices(timeout time.Duration, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, ut string) *Eastmoney {
	return NewEastmoneyConfiguredWithDomesticMarketData(timeout, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, "", "", ut)
}

func NewEastmoneyConfiguredWithDomesticMarketData(timeout time.Duration, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, marketBreadthURL, limitPoolBaseURL, ut string) *Eastmoney {
	return NewEastmoneyConfiguredWithStockBoards(timeout, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, marketBreadthURL, limitPoolBaseURL, "", ut)
}

// NewEastmoneyConfiguredWithStockBoards configures the per-security board-membership endpoint independently.
func NewEastmoneyConfiguredWithStockBoards(timeout time.Duration, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, marketBreadthURL, limitPoolBaseURL, stockBoardsURL, ut string) *Eastmoney {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	if quoteURL == "" {
		quoteURL = "https://push2.eastmoney.com/api/qt/stock/get"
	}
	if klineURL == "" {
		klineURL = "https://push2his.eastmoney.com/api/qt/stock/kline/get"
	}
	if stockBasicURL == "" {
		stockBasicURL = defaultEastmoneyStockBasicURL
	}
	if sectorRankingURL == "" {
		sectorRankingURL = defaultEastmoneySectorRankingURL
	}
	if indexURL == "" {
		indexURL = defaultEastmoneyIndexURL
	}
	if marketBreadthURL == "" {
		// Use the delay host directly for broad pagination; the primary CLIST host redirects here
		// anyway, and extra failed redirect/fallback attempts can aggravate transient rate limiting.
		marketBreadthURL = "https://push2ex.eastmoney.com/getTopicZDFenBu"
	}
	if limitPoolBaseURL == "" {
		limitPoolBaseURL = "https://push2ex.eastmoney.com"
	}
	if stockBoardsURL == "" {
		stockBoardsURL = defaultEastmoneyStockBoardsURL
	}
	ut = strings.TrimSpace(ut)
	if ut == "" {
		ut = defaultEastmoneyUT
	}
	return &Eastmoney{
		client:   &http.Client{Timeout: timeout, CheckRedirect: eastmoneyRedirectPolicy},
		quoteURL: quoteURL, klineURL: klineURL, stockBasicURL: stockBasicURL, sectorRankingURL: sectorRankingURL, stockListURL: sectorRankingURL, indexURL: indexURL, marketBreadthURL: marketBreadthURL, limitPoolBaseURL: strings.TrimRight(limitPoolBaseURL, "/"), stockBoardsURL: stockBoardsURL, capitalFlowURL: defaultEastmoneyCapitalFlowURL, dragonTigerURL: defaultEastmoneyDragonTigerURL, announcementURL: defaultEastmoneyAnnouncementURL, hotRankingURL: eastmoneyHotRankURL, hotSurgeURL: eastmoneyHotSurgeURL, ut: ut,
	}
}

// NewEastmoneyConfiguredWithAnnouncements adds an independently configurable A-share announcement endpoint.
func NewEastmoneyConfiguredWithAnnouncements(timeout time.Duration, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, marketBreadthURL, limitPoolBaseURL, stockBoardsURL, dragonTigerURL, announcementURL, ut string) *Eastmoney {
	p := NewEastmoneyConfiguredWithDragonTiger(timeout, quoteURL, klineURL, stockBasicURL, sectorRankingURL, indexURL, marketBreadthURL, limitPoolBaseURL, stockBoardsURL, dragonTigerURL, ut)
	if strings.TrimSpace(announcementURL) != "" {
		p.announcementURL = strings.TrimSpace(announcementURL)
	}
	return p
}

// WithHotRankingURLs 覆盖人气榜与飙升榜端点；传入空白值时保留原有官方默认地址。
func (p *Eastmoney) WithHotRankingURLs(popularURL, surgeURL string) *Eastmoney {
	if p == nil {
		return nil
	}
	if value := strings.TrimSpace(popularURL); value != "" {
		p.hotRankingURL = value
	}
	if value := strings.TrimSpace(surgeURL); value != "" {
		p.hotSurgeURL = value
	}
	return p
}

// WithHTTPDoers 注入按 origin（scheme://host）索引的受控 HTTP 执行器。
// 一个 origin 可服务同 Host 下多个 Eastmoney endpoint；不同 origin 必须使用独立 BoundDoer。
// map 非 nil 时采用 fail-closed：未提供某个请求 origin 的执行器将返回错误，不回退标准 Client。
func (p *Eastmoney) WithHTTPDoers(doers map[string]HTTPDoer) *Eastmoney {
	if p == nil {
		return nil
	}
	if doers == nil {
		p.httpDoers = nil
		return p
	}
	p.httpDoers = make(map[string]HTTPDoer, len(doers))
	for origin, doer := range doers {
		normalized := strings.ToLower(strings.TrimRight(strings.TrimSpace(origin), "/"))
		if normalized != "" && doer != nil {
			p.httpDoers[normalized] = doer
		}
	}
	return p
}

// EastmoneyCapabilities 描述本次装配启用的 Eastmoney 业务能力，用于计算最小出站依赖集。
type EastmoneyCapabilities struct {
	Quote, DailyBars, StockBasic, StockSearch           bool
	SectorRankings, IndexQuotes, MarketBreadth          bool
	LimitPools, StockBoards, Announcements, DragonTiger bool
	ChipDistribution, CapitalFlow, HotRankings          bool
	OrderBook, Valuations                               bool
}

// HTTPOriginsForCapabilities 只返回指定业务能力真实请求路径涉及的 endpoint origin。
// MarketBreadth 会读取证券列表并查询涨跌停池；HotRankings 会调用指数行情补全报价；
// SectorRankings 的五日榜会读取 K 线；ChipDistribution 通过日 K 计算。
func (p *Eastmoney) HTTPOriginsForCapabilities(c EastmoneyCapabilities) ([]string, error) {
	if p == nil {
		return nil, errors.New("Eastmoney provider is nil")
	}
	endpoints := make([]string, 0, 8)
	add := func(enabled bool, values ...string) {
		if enabled {
			endpoints = append(endpoints, values...)
		}
	}
	add(c.Quote || c.OrderBook, p.quoteURL)
	add(c.DailyBars || c.SectorRankings || c.ChipDistribution, p.klineURL)
	add(c.StockBasic || c.Valuations, p.stockBasicURL)
	add(c.StockSearch || c.MarketBreadth, p.stockListURL)
	add(c.SectorRankings, p.sectorRankingURL)
	add(c.IndexQuotes || c.HotRankings, p.indexURL)
	add(c.MarketBreadth, p.marketBreadthURL, p.limitPoolBaseURL)
	add(c.LimitPools, p.limitPoolBaseURL)
	add(c.StockBoards, p.stockBoardsURL)
	add(c.Announcements, p.announcementURL)
	add(c.DragonTiger, p.dragonTigerURL)
	add(c.CapitalFlow, p.capitalFlowURL)
	add(c.HotRankings, p.hotRankingURL, p.hotSurgeURL)
	origins := make(map[string]struct{}, len(endpoints))
	for _, endpoint := range endpoints {
		origin, err := EastmoneyHTTPOrigin(endpoint)
		if err != nil {
			return nil, err
		}
		origins[origin] = struct{}{}
	}
	result := make([]string, 0, len(origins))
	for origin := range origins {
		result = append(result, origin)
	}
	sort.Strings(result)
	return result, nil
}

// HTTPOrigins 返回当前 Eastmoney Provider 实际配置的全部 endpoint origin（去重并排序）。
// 从构造完成后的 Provider 读取，确保包含 Provider 自身补齐的默认 URL。
func (p *Eastmoney) HTTPOrigins() ([]string, error) {
	if p == nil {
		return nil, errors.New("Eastmoney provider is nil")
	}
	endpoints := []string{
		p.quoteURL, p.klineURL, p.stockBasicURL, p.sectorRankingURL, p.stockListURL,
		p.indexURL, p.marketBreadthURL, p.limitPoolBaseURL, p.stockBoardsURL,
		p.capitalFlowURL, p.dragonTigerURL, p.announcementURL, p.hotRankingURL, p.hotSurgeURL,
	}
	origins := make(map[string]struct{}, len(endpoints))
	for _, endpoint := range endpoints {
		origin, err := EastmoneyHTTPOrigin(endpoint)
		if err != nil {
			return nil, err
		}
		origins[origin] = struct{}{}
	}
	result := make([]string, 0, len(origins))
	for origin := range origins {
		result = append(result, origin)
	}
	sort.Strings(result)
	return result, nil
}

// EastmoneyHTTPOrigin 返回 Eastmoney endpoint 的规范 origin，供 Root 按 origin 创建 BoundDoer。
func EastmoneyHTTPOrigin(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("parse Eastmoney endpoint URL: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return "", fmt.Errorf("invalid Eastmoney endpoint origin %q", rawURL)
	}
	return strings.ToLower(parsed.Scheme + "://" + parsed.Host), nil
}

func (p *Eastmoney) doerForURL(rawURL string) (HTTPDoer, error) {
	if p.httpDoers == nil {
		return p.client, nil
	}
	origin, err := EastmoneyHTTPOrigin(rawURL)
	if err != nil {
		return nil, err
	}
	doer := p.httpDoers[origin]
	if doer == nil {
		return nil, fmt.Errorf("Eastmoney controlled HTTP executor is not configured for origin %q", origin)
	}
	return doer, nil
}

func (p *Eastmoney) Name() string { return "eastmoney" }

// WithCapitalFlowURL 覆盖东方财富个股资金流端点；空值保留默认公开地址。
func (p *Eastmoney) WithCapitalFlowURL(endpoint string) *Eastmoney {
	if p == nil {
		return nil
	}
	if value := strings.TrimSpace(endpoint); value != "" {
		p.capitalFlowURL = value
	}
	if strings.TrimSpace(p.capitalFlowURL) == "" {
		p.capitalFlowURL = defaultEastmoneyCapitalFlowURL
	}
	return p
}

// FetchStockBoards returns the board memberships associated with one security via Eastmoney's slist endpoint.
func (p *Eastmoney) FetchStockBoards(ctx context.Context, rawSymbol string) (*model.StockBoardSnapshot, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney stock boards only support common A-share equities, got %q", rawSymbol)
	}
	secID, err := eastmoneySecID(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{
		"forcect": {"1"},
		"spt":     {"3"},
		"fields":  {"f1,f12,f152,f3,f14,f128,f136"},
		"pi":      {"0"},
		"pz":      {"1000"},
		"po":      {"1"},
		"fid":     {"f3"},
		"fid0":    {"f4003"},
		"invt":    {"2"},
		"secid":   {secID},
		"ut":      {p.ut},
		"_":       {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Total int             `json:"total"`
			Diff  json.RawMessage `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.stockBoardsURL, params, &payload, 6*time.Second); err != nil {
		return nil, fmt.Errorf("Eastmoney stock boards request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney stock boards provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil {
		return nil, errors.New("Eastmoney stock boards response has no data object")
	}
	if payload.Data.Total < 0 || payload.Data.Total > 1000 {
		return nil, fmt.Errorf("Eastmoney stock boards returned unsupported total %d", payload.Data.Total)
	}
	rows, err := decodeEastmoneyBoardRows(payload.Data.Diff)
	if err != nil {
		return nil, fmt.Errorf("decode Eastmoney stock-board rows: %w", err)
	}
	if payload.Data.Total != len(rows) {
		return nil, fmt.Errorf("Eastmoney stock boards coverage incomplete: received %d of %d rows", len(rows), payload.Data.Total)
	}
	now := providerNowUTC()
	snapshot := &model.StockBoardSnapshot{
		Symbol: symbol, Total: payload.Data.Total, HasData: payload.Data.Total > 0,
		ProviderReturned: len(rows),
		Items:            make([]model.StockBoard, 0, len(rows)),
		Source:           p.Name(), SourceVersion: "eastmoney-slist-stock-boards-v1",
		FetchedAt: now, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
	}
	if payload.Data.Total == 1000 {
		// 请求本身最多返回 1000 条；命中边界时不能声称已取得完整板块列表。
		snapshot.TotalIsLowerBound = true
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_stock_boards_response_may_be_capped_at_1000_rows")
	}
	if !snapshot.HasData {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = []string{"provider_returned_empty_board_list_cannot_distinguish_no_membership_from_unavailable_data"}
		return snapshot, nil
	}
	seen := make(map[string]struct{}, len(rows))
	for index, row := range rows {
		code, name := parseEastmoneyBoardString(row, "f12"), parseEastmoneyBoardString(row, "f14")
		if code == "" || name == "" {
			return nil, fmt.Errorf("Eastmoney stock-board row %d has an empty code or name", index)
		}
		if _, exists := seen[code]; exists {
			return nil, fmt.Errorf("Eastmoney stock boards contains duplicate board code %s", code)
		}
		seen[code] = struct{}{}
		change := parseEastmoneyBoardNumber(row, "f3")
		reasons := []string{"provider_snapshot_timestamp_not_exposed"}
		if change == nil {
			reasons = append(reasons, "provider_board_change_percent_missing")
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_board_change_percent_missing")
		}
		snapshot.Items = append(snapshot.Items, model.StockBoard{
			Code: code, Name: name, ChangePercent: change, Source: p.Name(),
			SourceVersion: snapshot.SourceVersion, FetchedAt: now,
			QualityStatus: model.QualityDegraded, QualityReasons: reasons,
		})
	}
	return snapshot, nil
}

// FetchStockBasic retrieves low-frequency A-share identity and listing metadata from Eastmoney F10.
var errEastmoneyF10NoRows = errors.New("eastmoney F10 report returned no rows")

// fetchF10Rows 查询 datacenter F10 报表。filter/columns/排序/页大小由调用方给出：
// 股票详情要求“恰好一行”，估值要求“按交易日取最新一行”。datacenter 端点在
// push2 行情域名整段不可用时仍可访问，因此详情与估值都优先走这里。
func (p *Eastmoney) fetchF10Rows(
	ctx context.Context, reportName, filter, columns, sortColumns, sortTypes string, pageSize int,
) ([]map[string]json.RawMessage, error) {
	params := url.Values{
		"reportName":   {reportName},
		"columns":      {columns},
		"quoteColumns": {""},
		"filter":       {filter},
		"pageNumber":   {"1"},
		"pageSize":     {strconv.Itoa(pageSize)},
		"sortTypes":    {sortTypes},
		"sortColumns":  {sortColumns},
		"source":       {"HSF10"},
		"client":       {"PC"},
		"v":            {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		Result *struct {
			Data []map[string]json.RawMessage `json:"data"`
		} `json:"result"`
	}
	u, err := url.Parse(p.stockBasicURL)
	if err != nil {
		return nil, fmt.Errorf("eastmoney F10 endpoint URL: %w", err)
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://emweb.securities.eastmoney.com/")
	req.Header.Set("Origin", "https://emweb.securities.eastmoney.com")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	doer, doerErr := p.doerForURL(u.String())
	if doerErr != nil {
		return nil, doerErr
	}
	resp, err := doer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("eastmoney F10 %s request: %w", reportName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("eastmoney F10 %s HTTP status %d", reportName, resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxProviderPayloadBytes)
	if err != nil {
		return nil, fmt.Errorf("read Eastmoney F10 %s payload: %w", reportName, err)
	}
	if err := decodeSingleJSON(body, &payload); err != nil {
		return nil, fmt.Errorf("decode Eastmoney F10 %s JSON: %w", reportName, err)
	}
	if payload.Result == nil || len(payload.Result.Data) == 0 {
		return nil, errEastmoneyF10NoRows
	}
	return payload.Result.Data, nil
}

func (p *Eastmoney) FetchStockBasic(ctx context.Context, rawSymbol string) (*model.StockBasic, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney stock-basic only supports common A-share equities, got %q", rawSymbol)
	}

	fetchRow := func(reportName string) (map[string]json.RawMessage, error) {
		rows, err := p.fetchF10Rows(ctx, reportName, fmt.Sprintf(`(SECUCODE="%s")`, symbol), "ALL", "", "", 1)
		if errors.Is(err, errEastmoneyF10NoRows) {
			return nil, fmt.Errorf("eastmoney stock-basic report %s returned no row for %s", reportName, symbol)
		}
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, fmt.Errorf("eastmoney stock-basic report %s expected exactly one row for %s, got %d", reportName, symbol, len(rows))
		}
		row := rows[0]
		field := func(name string) string {
			raw, ok := row[name]
			if !ok || len(raw) == 0 || string(raw) == "null" {
				return ""
			}
			var value string
			if json.Unmarshal(raw, &value) == nil {
				return strings.TrimSpace(value)
			}
			return strings.TrimSpace(strings.Trim(string(raw), `"`))
		}
		providerSymbol := field("SECUCODE")
		if providerSymbol == "" {
			providerSymbol = field("SECURITY_CODE")
			if len(providerSymbol) == 6 {
				if strings.HasPrefix(providerSymbol, "6") {
					providerSymbol += ".SH"
				} else if strings.HasPrefix(providerSymbol, "0") || strings.HasPrefix(providerSymbol, "3") {
					providerSymbol += ".SZ"
				}
			}
		}
		canonical, symbolErr := normalize.NormalizeSymbol(providerSymbol)
		if symbolErr != nil || canonical != symbol {
			return nil, fmt.Errorf("eastmoney stock-basic symbol mismatch in %s: requested %s, returned %q", reportName, symbol, providerSymbol)
		}
		return row, nil
	}

	readField := func(row map[string]json.RawMessage, name string) string {
		raw, ok := row[name]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			return ""
		}
		var value string
		if json.Unmarshal(raw, &value) == nil {
			return strings.TrimSpace(value)
		}
		return strings.TrimSpace(strings.Trim(string(raw), `"`))
	}

	// 发行信息表有上市日期，但没有稳定的 A 股简称字段。
	issueRow, err := fetchRow("RPT_PCF10_ORG_ISSUEINFO")
	if err != nil {
		return nil, err
	}
	// 公司概况表同时提供简称兜底与行业分类。始终查询：quote 行情域名整段不可用时，
	// 行业只能从这里取得，不能等到 name 为空才查。
	orgRow, orgErr := fetchRow("RPT_F10_BASIC_ORGINFO")
	if orgErr != nil && readField(issueRow, "SECURITY_NAME_ABBR") == "" {
		return nil, orgErr
	}
	name := readField(issueRow, "SECURITY_NAME_ABBR")
	if name == "" {
		for _, key := range []string{"STR_NAMEA", "SECURITY_NAME_ABBR", "ORG_NAME"} {
			if name = readField(orgRow, key); name != "" {
				break
			}
		}
	}
	if name == "" {
		return nil, fmt.Errorf("eastmoney stock-basic name is empty for %s", symbol)
	}
	ipoDate, err := parseEastmoneyProfileDate(readField(issueRow, "LISTING_DATE"))
	if err != nil {
		return nil, err
	}
	outDate, err := parseEastmoneyProfileDate(readField(issueRow, "OUT_DATE"))
	if err != nil {
		return nil, err
	}
	status, statusLabel := 1, "listed"
	if outDate != "" {
		status, statusLabel = 0, "delisted"
	}
	item := &model.StockBasic{
		Symbol: symbol, Name: name, IPODate: ipoDate, OutDate: outDate,
		SecurityType: 1, SecurityTypeLabel: "stock",
		ListingStatus: status, ListingStatusLabel: statusLabel,
		Source: p.Name(), SourceVersion: "eastmoney-f10-market-profile-v3",
		FetchedAt: providerNowUTC(), QualityStatus: model.QualityDegraded,
		QualityReasons:   []string{"market_profile_timestamp_not_exposed"},
		NormalizationVer: normalize.Version,
	}

	// 详情字段优先取 F10 数据中心：datacenter 端点在 quote 行情域名整段不可用时仍可访问，
	// 且价值分析与主要财务指标各自带明确 trade_date / report_date，比没有快照时间的实时
	// quote 更适合作为可审计来源。quote 仅作实时补充（见下）。
	if orgRow != nil {
		if industry := firstNonEmptyEastmoneyField(orgRow, "EM2016", "BOARD_NAME_LEVEL", "INDUSTRYCSRC1"); industry != "" {
			item.Industry = industry
		}
	}
	if valueRow, valueErr := fetchRow("RPT_VALUEANALYSIS_DET"); valueErr == nil {
		item.DynamicPE = parseEastmoneyProfileNumber(valueRow["PE_TTM"])
		item.PB = parseEastmoneyProfileNumber(valueRow["PB_MRQ"])
		item.MarketCapCNY = parseEastmoneyProfileNumber(valueRow["TOTAL_MARKET_CAP"])
		item.FloatMarketCapCNY = parseEastmoneyProfileNumber(valueRow["NOTLIMITED_MARKETCAP_A"])
		item.TotalShares = parseEastmoneyProfileNumber(valueRow["TOTAL_SHARES"])
		item.FloatShares = parseEastmoneyProfileNumber(valueRow["FREE_SHARES_A"])
		item.BoardCode = readField(valueRow, "BOARD_CODE")
	} else {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_value_analysis_unavailable")
	}
	if financeRow, financeErr := fetchRow("RPT_F10_FINANCE_MAINFINADATA"); financeErr == nil {
		item.ROEPercent = parseEastmoneyProfileNumber(financeRow["ROEJQ"])
		item.NetProfitMarginPercent = parseEastmoneyProfileNumber(financeRow["XSJLL"])
		item.GrossMarginPercent = parseEastmoneyProfileNumber(financeRow["XSMLL"])
		item.NetProfitCNY = parseEastmoneyProfileNumber(financeRow["PARENTNETPROFIT"])
	} else {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_finance_metrics_unavailable")
	}

	// Efinance get_base_info() uses the same Eastmoney quote endpoint and field mapping.
	// 该端点没有可独立验证的快照时间，且行情域名可能整段不可用；因此它只作为 F10
	// 日频数据的实时补充：成功时覆盖，失败时保留 F10 值并记录信息性原因，不阻断详情。
	quoteFields := p.fetchStockBasicQuoteFields(ctx, symbol, item)
	if quoteFields != nil {
		if itemName := readEastmoneyField(quoteFields, "f58"); itemName != "" && itemName != name {
			item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_name_differs_from_f10_identity")
		}
		item.DynamicPE = parseEastmoneyProfileNumber(quoteFields["f162"])
		item.PB = parseEastmoneyProfileNumber(quoteFields["f167"])
		if industry := readEastmoneyField(quoteFields, "f127"); industry != "" {
			item.Industry = industry
		}
		item.MarketCapCNY = parseEastmoneyProfileNumber(quoteFields["f116"])
		item.FloatMarketCapCNY = parseEastmoneyProfileNumber(quoteFields["f117"])
		item.TotalShares = parseEastmoneyProfileNumber(quoteFields["f84"])
		item.FloatShares = parseEastmoneyProfileNumber(quoteFields["f85"])
		if boardCode := readEastmoneyField(quoteFields, "f198"); boardCode != "" {
			item.BoardCode = boardCode
		}
		item.ROEPercent = parseEastmoneyProfileNumber(quoteFields["f173"])
		item.NetProfitMarginPercent = parseEastmoneyProfileNumber(quoteFields["f187"])
		item.NetProfitCNY = parseEastmoneyProfileNumber(quoteFields["f105"])
		item.GrossMarginPercent = parseEastmoneyProfileNumber(quoteFields["f186"])
	}

	for key, value := range map[string]*float64{
		"pe_dynamic": item.DynamicPE, "pb": item.PB, "market_cap_cny": item.MarketCapCNY,
		"float_market_cap_cny": item.FloatMarketCapCNY,
		"total_shares":         item.TotalShares, "float_shares": item.FloatShares,
		"roe_percent":               item.ROEPercent,
		"net_profit_margin_percent": item.NetProfitMarginPercent, "net_profit_cny": item.NetProfitCNY,
		"gross_margin_percent": item.GrossMarginPercent,
	} {
		if value == nil {
			item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_"+key+"_missing_or_invalid")
		}
	}
	if item.MarketCapCNY != nil && *item.MarketCapCNY < 0 {
		item.MarketCapCNY = nil
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_market_cap_cny_negative")
	}
	if item.FloatMarketCapCNY != nil && *item.FloatMarketCapCNY < 0 {
		item.FloatMarketCapCNY = nil
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_float_market_cap_cny_negative")
	}
	if item.TotalShares != nil && *item.TotalShares <= 0 {
		item.TotalShares = nil
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_total_shares_non_positive")
	}
	if item.FloatShares != nil && *item.FloatShares < 0 {
		item.FloatShares = nil
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_float_shares_negative")
	}
	if item.TotalShares != nil && item.FloatShares != nil && *item.FloatShares > *item.TotalShares {
		item.FloatShares = nil
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_float_shares_exceed_total_shares")
	}
	if item.Industry == "" {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_industry_missing")
	}
	if item.BoardCode == "" {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_board_code_missing")
	}
	return item, nil
}

// fetchStockBasicQuoteFields 读取实时行情用于补充股票详情。
// 行情域名不可用（TCP 可达但无 HTTP 响应）时返回 nil，只在 item 上记录信息性原因，
// 由调用方保留 F10 日频数据继续返回详情，而不是整体降级为只有身份字段。
func (p *Eastmoney) fetchStockBasicQuoteFields(
	ctx context.Context, symbol string, item *model.StockBasic,
) map[string]json.RawMessage {
	secid, secidErr := eastmoneySecID(symbol)
	if secidErr != nil {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_symbol_not_supported_by_quote_endpoint")
		return nil
	}
	quoteParams := url.Values{
		"secid":  []string{secid},
		"fields": []string{"f57,f58,f162,f167,f127,f116,f117,f84,f85,f198,f173,f187,f105,f186"},
		"fltt":   []string{"2"},
		"invt":   []string{"2"},
		"ut":     []string{p.ut},
	}
	var quotePayload struct {
		RC   *int                       `json:"rc"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if quoteErr := p.getJSONWithRetry(ctx, p.quoteURL, quoteParams, &quotePayload, 8*time.Second); quoteErr != nil {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_quote_supplement_unavailable")
		return nil
	}
	if quotePayload.RC != nil && *quotePayload.RC != 0 {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_provider_error")
		return nil
	}
	if len(quotePayload.Data) == 0 {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_data_missing")
		return nil
	}
	if sourceCode := readEastmoneyField(quotePayload.Data, "f57"); sourceCode != "" && sourceCode != strings.Split(symbol, ".")[0] {
		item.QualityReasons = appendUniqueEastmoneyReason(item.QualityReasons, "market_profile_security_code_mismatch")
		return nil
	}
	return quotePayload.Data
}

// firstNonEmptyEastmoneyField 按顺序返回第一个非空字段，用于不同 F10 报表的行业字段兜底。
const (
	eastmoneyValuationVersion = "eastmoney-f10-value-analysis-v1"
	eastmoneyValuationColumns = "SECUCODE,SECURITY_NAME_ABBR,TRADE_DATE,PE_TTM,PE_LAR,PB_MRQ,PS_TTM,PCF_OCF_TTM"
)

// FetchValuations 从 datacenter 的 F10 价值分析报表读取估值。
// 该报表按交易日给出 PE_TTM / PE_LAR / PB_MRQ / PS_TTM / PCF_OCF_TTM，并带明确 TRADE_DATE；
// 不含 PE_MRQ、换手率、量比与股息率，因此快照固定为 degraded，并在原因里逐项声明缺口，
// 不把缺失值伪造成 0。逐标的查询并只取最新交易日一行，避免一个标的的历史行挤占页容量。
func (p *Eastmoney) FetchValuations(ctx context.Context, rawSymbols []string) (*model.ValuationSnapshot, error) {
	if len(rawSymbols) == 0 || len(rawSymbols) > 100 {
		return nil, errors.New("eastmoney valuations require 1..100 symbols")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	symbols := make([]string, 0, len(rawSymbols))
	seen := make(map[string]struct{}, len(rawSymbols))
	for _, raw := range rawSymbols {
		symbol, err := normalize.NormalizeSymbol(raw)
		if err != nil {
			return nil, err
		}
		if !isTushareAShareSymbol(symbol) {
			return nil, fmt.Errorf("eastmoney valuations only support common A-share equities, got %q", raw)
		}
		if _, duplicate := seen[symbol]; duplicate {
			continue
		}
		seen[symbol] = struct{}{}
		symbols = append(symbols, symbol)
	}
	now := providerNowUTC()
	snapshot := &model.ValuationSnapshot{
		RequestedSymbols: symbols,
		Source:           p.Name(), SourceVersion: eastmoneyValuationVersion, FetchedAt: now,
		QualityStatus: model.QualityDegraded,
		QualityReasons: []string{
			"eastmoney_valuation_pe_mrq_not_supported",
			"eastmoney_valuation_turnover_rate_not_supported",
			"eastmoney_valuation_volume_ratio_not_supported",
			"eastmoney_valuation_dividend_yield_not_supported",
			"eastmoney_valuation_provider_snapshot_time_not_exposed",
		},
	}
	reportDate := ""
	var lastErr error
	for _, symbol := range symbols {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := p.fetchF10Rows(ctx, "RPT_VALUEANALYSIS_DET",
			fmt.Sprintf(`(SECUCODE="%s")`, symbol), eastmoneyValuationColumns, "TRADE_DATE", "-1", 1)
		if errors.Is(err, errEastmoneyF10NoRows) {
			snapshot.MissingSymbols = append(snapshot.MissingSymbols, symbol)
			continue
		}
		if err != nil {
			lastErr = err
			snapshot.MissingSymbols = append(snapshot.MissingSymbols, symbol)
			continue
		}
		row := rows[0]
		canonical, symbolErr := normalize.NormalizeSymbol(readEastmoneyField(row, "SECUCODE"))
		if symbolErr != nil || canonical != symbol {
			snapshot.MissingSymbols = append(snapshot.MissingSymbols, symbol)
			continue
		}
		tradeDate, dateErr := parseEastmoneyProfileDate(readEastmoneyField(row, "TRADE_DATE"))
		if dateErr != nil {
			snapshot.MissingSymbols = append(snapshot.MissingSymbols, symbol)
			continue
		}
		if tradeDate != "" && tradeDate > reportDate {
			reportDate = tradeDate
		}
		snapshot.Items = append(snapshot.Items, model.ValuationItem{
			Symbol: symbol, Code: strings.Split(symbol, ".")[0],
			Name:     readEastmoneyField(row, "SECURITY_NAME_ABBR"),
			PETTM:    parseEastmoneyProfileNumber(row["PE_TTM"]),
			PEStatic: parseEastmoneyProfileNumber(row["PE_LAR"]),
			PBMRQ:    parseEastmoneyProfileNumber(row["PB_MRQ"]),
			PSTTM:    parseEastmoneyProfileNumber(row["PS_TTM"]),
			PCFTTM:   parseEastmoneyProfileNumber(row["PCF_OCF_TTM"]),
			Source:   p.Name(), SourceVersion: eastmoneyValuationVersion, FetchedAt: now,
			QualityStatus:  model.QualityDegraded,
			QualityReasons: []string{"eastmoney_valuation_pe_mrq_not_supported"},
		})
	}
	if len(snapshot.Items) == 0 {
		if lastErr != nil {
			return nil, fmt.Errorf("eastmoney valuations failed for all requested symbols: %w", lastErr)
		}
		return nil, errors.New("eastmoney F10 value analysis returned no rows for the requested symbols")
	}
	if len(snapshot.MissingSymbols) > 0 {
		snapshot.QualityReasons = append(snapshot.QualityReasons, "eastmoney_valuation_missing_symbols")
	}
	snapshot.ProviderReportDate = reportDate
	snapshot.Total = len(snapshot.Items)
	return snapshot, nil
}

func firstNonEmptyEastmoneyField(row map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		if value := readEastmoneyField(row, name); value != "" {
			return value
		}
	}
	return ""
}

func readEastmoneyField(row map[string]json.RawMessage, name string) string {
	raw, ok := row[name]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(strings.Trim(string(raw), `"`))
}

func parseEastmoneyProfileNumber(raw json.RawMessage) *float64 {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	value := strings.TrimSpace(strings.Trim(string(raw), `"`))
	if value == "" || value == "-" || strings.EqualFold(value, "null") {
		return nil
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	result := n
	return &result
}

func parseEastmoneyProfileDate(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" || strings.EqualFold(value, "null") {
		return "", nil
	}
	for _, layout := range []string{
		"2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05",
		"2006/01/02", "20060102", time.RFC3339,
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("eastmoney stock-basic date %q has an unsupported format", value)
}

func parseEastmoneyQuoteNumber(ctx context.Context, data map[string]json.RawMessage, providerField, field string, required bool) (*float64, error) {
	raw, exists := data[providerField]
	actualType := "missing"
	preview := ""
	value := ""
	if exists {
		trimmed := strings.TrimSpace(string(raw))
		preview = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, trimmed)
		preview = truncateDiagnosticPreview(preview, 160)
		switch {
		case len(trimmed) == 0:
			actualType = "missing"
		case trimmed == "null":
			actualType = "null"
		case strings.HasPrefix(trimmed, "{"):
			actualType = "object"
		case strings.HasPrefix(trimmed, "["):
			actualType = "array"
		case trimmed == "true" || trimmed == "false":
			actualType = "boolean"
		case strings.HasPrefix(trimmed, "\""):
			actualType = "string"
		default:
			actualType = "number"
		}
		if actualType == "string" {
			if err := json.Unmarshal(raw, &value); err != nil {
				actualType = "invalid"
			} else {
				preview = strings.Map(func(r rune) rune {
					if r < 0x20 || r == 0x7f {
						return ' '
					}
					return r
				}, value)
				preview = truncateDiagnosticPreview(preview, 160)
			}
		} else if actualType == "number" {
			value = trimmed
		}
	}
	missing := !exists || actualType == "missing" || actualType == "null" ||
		(actualType == "string" && (value == "" || value == "-"))
	addIssue := func(code, expected, message string, severity validation.Severity) {
		report := validation.NewReport(4)
		report.Add(validation.FieldIssue{
			Stage: validation.StageParse, Field: field, ProviderField: providerField,
			Code: code, Expected: expected, ActualType: actualType,
			ActualPreview: preview, Severity: severity, Message: message,
		})
		validation.AddContextReport(ctx, report)
	}
	if missing {
		if required {
			code := "missing"
			if actualType == "null" {
				code = "null_value"
			}
			addIssue(code, "required finite number", "Eastmoney quote source field is missing or null", validation.SeverityError)
			return nil, fmt.Errorf("Eastmoney quote field %s (%s) is missing", field, providerField)
		}
		return nil, nil
	}
	if actualType != "number" && actualType != "string" {
		addIssue("type_mismatch", "number or numeric string", "Eastmoney quote source field has an unsupported JSON type", validation.SeverityError)
		return nil, fmt.Errorf("Eastmoney quote field %s (%s) has type %s", field, providerField, actualType)
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		addIssue("invalid_number", "finite number", "Eastmoney quote source field is not a finite number", validation.SeverityError)
		return nil, fmt.Errorf("Eastmoney quote field %s (%s) is not a finite number", field, providerField)
	}
	return &number, nil
}

func (p *Eastmoney) FetchQuote(ctx context.Context, rawSymbol string) (*model.Quote, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney stock quote only supports common A-share equities, got %q", rawSymbol)
	}
	secid, err := eastmoneySecID(symbol)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("secid", secid)
	q.Set("fields", "f43,f44,f45,f46,f47,f48,f50,f57,f58,f60,f86,f169,f170,f168")
	q.Set("fltt", "2") // request formatted prices in yuan and percentages in percentage points
	q.Set("invt", "2")
	q.Set("_", strconv.FormatInt(providerNowUTC().UnixMilli(), 10))
	var payload struct {
		RC   *int                       `json:"rc"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := p.getJSON(ctx, p.quoteURL, q, &payload); err != nil {
		return nil, err
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney quote provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil {
		addProviderQuoteIssue(ctx, validation.StageParse, "quote", "data", "required_data_missing", "quote data object", "null", "", "Eastmoney returned an empty quote object", validation.SeverityError)
		return nil, errors.New("eastmoney returned an empty quote")
	}
	getString := func(key string) string {
		var s string
		if json.Unmarshal(payload.Data[key], &s) == nil {
			return s
		}
		var n json.Number
		dec := json.NewDecoder(strings.NewReader(string(payload.Data[key])))
		dec.UseNumber()
		if dec.Decode(&n) == nil {
			return n.String()
		}
		return ""
	}
	reportedSymbol := strings.TrimSpace(getString("f57"))
	if reportedSymbol != "" {
		canonical, canonicalErr := normalize.NormalizeSymbol(reportedSymbol)
		if canonicalErr != nil || canonical != symbol {
			addProviderQuoteIssue(ctx, validation.StageValidate, "symbol", "f57", "identity_mismatch", symbol, "string", reportedSymbol, "Eastmoney quote response symbol does not match requested security", validation.SeverityError)
			return nil, fmt.Errorf("Eastmoney quote symbol mismatch: requested %s got %q", symbol, reportedSymbol)
		}
	}
	parseErrors := make([]error, 0)
	parseNumber := func(key, field string, required bool) *float64 {
		value, parseErr := parseEastmoneyQuoteNumber(ctx, payload.Data, key, field, required)
		if parseErr != nil {
			parseErrors = append(parseErrors, parseErr)
		}
		return value
	}
	price := parseNumber("f43", "current_price", true)
	high := parseNumber("f44", "high", true)
	low := parseNumber("f45", "low", true)
	open := parseNumber("f46", "open", true)
	prev := parseNumber("f60", "prev_close", true)
	change := parseNumber("f169", "change", false)
	pct := parseNumber("f170", "change_percent", false)
	rawVol := parseNumber("f47", "volume", true)
	var volume *int64
	var volumePtr *float64
	if rawVol != nil {
		shares, conversionErr := normalize.HandsToShares(*rawVol)
		if conversionErr != nil {
			return nil, fmt.Errorf("normalize Eastmoney quote volume: %w", conversionErr)
		}
		volume = &shares
		volumePtr = rawVol
	}
	rawAmount := parseNumber("f48", "amount", true)
	amount := rawAmount // Eastmoney quote amount is CNY
	volumeRatio := parseNumber("f50", "volume_ratio", false)
	turnoverRate := parseNumber("f168", "turnover_rate", false)
	if len(parseErrors) > 0 {
		return nil, fmt.Errorf("Eastmoney quote parse: %w", errors.Join(parseErrors...))
	}
	name := getString("f58")
	fetchedAt := providerNowUTC()
	providerTime := validProviderSnapshotTime(parseEastmoneyTime(getString("f86")), fetchedAt)
	quote := &model.Quote{Symbol: symbol, Name: name, CurrentPrice: price, Change: change, ChangePercent: pct, Open: open, High: high, Low: low, PrevClose: prev, Volume: volume, Amount: amount, VolumeRatio: volumeRatio, TurnoverRate: turnoverRate, QuoteTime: providerTime, QuoteTimeSemantics: "provider_snapshot_time", FetchedAt: fetchedAt, NormalizedAt: fetchedAt, Source: p.Name(), SourceVersion: eastmoneyVersion, RawVolume: volumePtr, RawVolumeUnit: "hands", RawAmount: rawAmount, RawAmountUnit: optionalUnit(rawAmount, "CNY"), RawAmountField: optionalUnitName(rawAmount, "f48"), VolumeUnit: "shares", AmountUnit: optionalUnit(amount, "CNY"), AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid, NormalizationVer: normalize.Version}
	if reportedSymbol == "" {
		quote.QualityStatus = model.QualityDegraded
		quote.QualityReasons = append(quote.QualityReasons, "provider_symbol_missing_assumed_from_request")
	}
	if providerTime == nil {
		quote.QualityStatus = model.QualityDegraded
		quote.QualityReasons = append(quote.QualityReasons, "provider_timestamp_missing")
	}
	if name == "" {
		quote.QualityReasons = append(quote.QualityReasons, "name_missing")
		quote.QualityStatus = model.QualityDegraded
	}
	report, validationErr := normalize.ValidateQuoteWithReport(quote)
	validation.AddContextReport(ctx, report)
	if validationErr != nil {
		return nil, fmt.Errorf("Eastmoney quote data contract: %w", validationErr)
	}
	// 源端涨跌字段已通过容差校验；输出值统一以最新价和昨收价计算。
	canonicalChange := *quote.CurrentPrice - *quote.PrevClose
	canonicalChangePercent := canonicalChange / *quote.PrevClose * 100
	quote.Change = &canonicalChange
	quote.ChangePercent = &canonicalChangePercent
	return quote, nil
}

type eastmoneyChipKline struct {
	date         string
	open         float64
	close        float64
	high         float64
	low          float64
	turnoverRate float64
}

// FetchChipDistribution 在 Go 中复刻 AkShare 的 CYQCalculator 核心指标计算。
// 东方财富未提供筹码分布的独立快照时间，因此返回值保守标记为 degraded。
const (
	eastmoneyHotRankURL  = "https://emappdata.eastmoney.com/stockrank/getAllCurrentList"
	eastmoneyHotSurgeURL = "https://emappdata.eastmoney.com/stockrank/getAllHisRcList"
	eastmoneyHotAppID    = "appId01"
	eastmoneyHotGlobalID = "786e4c21-70dc-435a-93bb-38"
)

// FetchHotStocks maps the domestic Eastmoney popularity/surge ranking into a bounded, typed snapshot.
// The ranking API exposes no trustworthy snapshot timestamp, so every successful result remains degraded.
func (p *Eastmoney) FetchHotStocks(ctx context.Context, rankingType string, limit int) (*model.HotRankingSnapshot, error) {
	rankingType = strings.ToLower(strings.TrimSpace(rankingType))
	if rankingType == "" {
		rankingType = "popular"
	}
	endpoint := ""
	switch rankingType {
	case "popular":
		endpoint = strings.TrimSpace(p.hotRankingURL)
		if endpoint == "" {
			endpoint = eastmoneyHotRankURL
		}
	case "surge":
		endpoint = strings.TrimSpace(p.hotSurgeURL)
		if endpoint == "" {
			endpoint = eastmoneyHotSurgeURL
		}
	default:
		return nil, fmt.Errorf("unsupported hot-ranking type %q; want popular or surge", rankingType)
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		return nil, errors.New("Eastmoney hot-ranking limit must be between 1 and 100")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rankRows, err := p.fetchHotRankingRows(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if len(rankRows) == 0 {
		return nil, errors.New("Eastmoney hot-ranking endpoint returned an empty list")
	}
	if len(rankRows) > 1000 {
		return nil, errors.New("Eastmoney hot-ranking response exceeds 1000 rows")
	}

	type rankedCode struct {
		symbol     string
		code       string
		secid      string
		rank       int
		rankChange *int
	}
	ranked := make([]rankedCode, 0, min(limit, len(rankRows)))
	seen := make(map[string]struct{}, len(rankRows))
	for index, row := range rankRows {
		if len(ranked) >= limit {
			break
		}
		rawCode := eastmoneyHotRowString(row, "sc")
		symbol, code, secid, symbolErr := eastmoneyHotRankingSymbol(rawCode)
		if symbolErr != nil {
			return nil, fmt.Errorf("Eastmoney hot-ranking row %d has invalid security code: %w", index, symbolErr)
		}
		if _, duplicate := seen[symbol]; duplicate {
			return nil, fmt.Errorf("Eastmoney hot-ranking response contains duplicate symbol %s", symbol)
		}
		seen[symbol] = struct{}{}
		rank, ok := eastmoneyHotRowInt(row, "rk")
		if !ok || rank < 1 {
			return nil, fmt.Errorf("Eastmoney hot-ranking row %d has invalid rank", index)
		}
		var rankChange *int
		if rankingType == "surge" {
			if value, valid := eastmoneyHotRowInt(row, "hrc"); valid {
				rankChange = &value
			}
		}
		ranked = append(ranked, rankedCode{symbol: symbol, code: code, secid: secid, rank: rank, rankChange: rankChange})
	}
	if len(ranked) == 0 {
		return nil, errors.New("Eastmoney hot-ranking response contains no supported A-share symbols")
	}

	secids := make([]string, 0, len(ranked))
	for _, item := range ranked {
		secids = append(secids, item.secid)
	}
	q := url.Values{
		"ut":     []string{p.ut},
		"fltt":   []string{"2"},
		"invt":   []string{"2"},
		"fields": []string{"f14,f3,f12,f2"},
		"secids": []string{strings.Join(secids, ",")},
	}
	var quotePayload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Diff []map[string]json.RawMessage `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.indexURL, q, &quotePayload, 8*time.Second); err != nil {
		return nil, fmt.Errorf("Eastmoney hot-ranking quote enrichment failed: %w", err)
	}
	if quotePayload.RC != nil && *quotePayload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney hot-ranking quote enrichment provider error rc=%d", *quotePayload.RC)
	}
	if quotePayload.Data == nil {
		return nil, errors.New("Eastmoney hot-ranking quote enrichment returned no data")
	}
	requestedQuoteCodes := make(map[string]struct{}, len(ranked))
	for _, item := range ranked {
		requestedQuoteCodes[item.code] = struct{}{}
	}
	quotes := make(map[string]map[string]json.RawMessage, len(quotePayload.Data.Diff))
	for index, row := range quotePayload.Data.Diff {
		code := eastmoneyHotRowString(row, "f12")
		if code == "" {
			return nil, fmt.Errorf("Eastmoney hot-ranking quote enrichment row %d is missing security code f12", index)
		}
		if _, requested := requestedQuoteCodes[code]; !requested {
			return nil, fmt.Errorf("Eastmoney hot-ranking quote enrichment returned unrequested code %s", code)
		}
		if _, duplicate := quotes[code]; duplicate {
			return nil, fmt.Errorf("Eastmoney hot-ranking quote enrichment contains duplicate code %s", code)
		}
		quotes[code] = row
	}
	now := providerNowUTC()
	sourceVersion := eastmoneyVersion + "-hot-ranking-v1"
	snapshot := &model.HotRankingSnapshot{
		RankingType: rankingType, Items: make([]model.HotRankingItem, 0, len(ranked)),
		ProviderReturned: len(rankRows), TotalIsLowerBound: true,
		Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_ranking_snapshot_timestamp_not_exposed", "provider_total_missing_using_returned_count"},
	}
	for _, ranking := range ranked {
		item := model.HotRankingItem{
			Rank: ranking.rank, Symbol: ranking.symbol, Code: ranking.code, RankChange: ranking.rankChange,
			Source: p.Name(), SourceVersion: sourceVersion, FetchedAt: now,
			QualityStatus:  model.QualityDegraded,
			QualityReasons: []string{"provider_ranking_snapshot_timestamp_not_exposed"},
		}
		quote, exists := quotes[ranking.code]
		if !exists {
			item.QualityReasons = append(item.QualityReasons, "quote_enrichment_missing")
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "one_or_more_quote_enrichment_rows_missing")
		} else {
			item.Name = eastmoneyHotRowString(quote, "f14")
			if value, ok := eastmoneyHotRowFloat(quote, "f2"); ok && value > 0 {
				item.LatestPrice = &value
			}
			if value, ok := eastmoneyHotRowFloat(quote, "f3"); ok {
				item.ChangePercent = &value
			}
			if item.LatestPrice != nil && item.ChangePercent != nil {
				change := *item.LatestPrice * *item.ChangePercent / 100
				item.Change = &change
			}
			if item.Name == "" || item.LatestPrice == nil || item.ChangePercent == nil {
				item.QualityReasons = append(item.QualityReasons, "quote_name_or_price_fields_missing")
				snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "one_or_more_quote_fields_missing")
			}
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	snapshot.Total = len(snapshot.Items)
	return snapshot, nil
}

func (p *Eastmoney) fetchHotRankingRows(ctx context.Context, endpoint string) ([]map[string]json.RawMessage, error) {
	payload := map[string]any{
		"appId":      eastmoneyHotAppID,
		"globalId":   eastmoneyHotGlobalID,
		"marketType": "",
		"pageNo":     1,
		"pageSize":   100,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Eastmoney hot-ranking request: %w", err)
	}
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		req, reqErr := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(body))
		if reqErr == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/plain, */*")
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
			req.Header.Set("Referer", "https://guba.eastmoney.com/rank/")
			var resp *http.Response
			var doer HTTPDoer
			doer, reqErr = p.doerForURL(endpoint)
			if reqErr == nil {
				resp, reqErr = doer.Do(req)
			}
			if reqErr == nil {
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
					reqErr = fmt.Errorf("Eastmoney hot-ranking HTTP status %d", resp.StatusCode)
				} else {
					raw, readErr := readBoundedBody(resp.Body, maxProviderPayloadBytes)
					if readErr != nil {
						reqErr = fmt.Errorf("read Eastmoney hot-ranking response: %w", readErr)
					} else {
						var envelope struct {
							Code    *int                         `json:"code"`
							Message string                       `json:"message"`
							Data    []map[string]json.RawMessage `json:"data"`
						}
						if decodeErr := decodeSingleJSON(raw, &envelope); decodeErr != nil {
							reqErr = fmt.Errorf("decode Eastmoney hot-ranking response: %w", decodeErr)
						} else if envelope.Code != nil && *envelope.Code != 0 {
							reqErr = fmt.Errorf("Eastmoney hot-ranking response code=%d: %s", *envelope.Code, strings.TrimSpace(envelope.Message))
						} else if envelope.Data == nil {
							reqErr = errors.New("Eastmoney hot-ranking response is missing data")
						} else {
							_ = resp.Body.Close()
							cancel()
							return envelope.Data, nil
						}
					}
				}
				_ = resp.Body.Close()
			}
		}
		cancel()
		lastErr = reqErr
		if attempt == 3 || ctx.Err() != nil || (reqErr != nil && !isRetryableEastmoneyRequestError(reqErr)) {
			return nil, fmt.Errorf("Eastmoney hot-ranking request failed: %w", lastErr)
		}
		timer := time.NewTimer(time.Duration(attempt) * 500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}

func eastmoneyHotRankingSymbol(raw string) (symbol, code, secid string, err error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if len(value) != 8 {
		return "", "", "", fmt.Errorf("unexpected stock code %q", raw)
	}
	exchange, bare := value[:2], value[2:]
	if exchange != "SH" && exchange != "SZ" {
		return "", "", "", fmt.Errorf("unsupported market prefix in %q", raw)
	}
	for _, digit := range bare {
		if digit < '0' || digit > '9' {
			return "", "", "", fmt.Errorf("non-numeric stock code %q", raw)
		}
	}
	// 热度榜契约是普通 A 股股票；仅识别交易所前缀会把 ETF、指数和可转债误作个股。
	stockCode := false
	prefixes := []string{"600", "601", "603", "605", "688", "689"}
	if exchange == "SZ" {
		prefixes = []string{"000", "001", "002", "003", "300", "301"}
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(bare, prefix) {
			stockCode = true
			break
		}
	}
	if !stockCode {
		return "", "", "", fmt.Errorf("unsupported non-equity or unrecognized stock code %q", raw)
	}
	market := "1"
	if exchange == "SZ" {
		market = "0"
	}
	return bare + "." + exchange, bare, market + "." + bare, nil
}

func eastmoneyHotRowString(row map[string]json.RawMessage, key string) string {
	raw, ok := row[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(strings.Trim(string(raw), `"`))
}

func eastmoneyHotRowFloat(row map[string]json.RawMessage, key string) (float64, bool) {
	raw := eastmoneyHotRowString(row, key)
	if raw == "" || raw == "-" {
		return 0, false
	}
	value, err := strconv.ParseFloat(raw, 64)
	return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func eastmoneyHotRowInt(row map[string]json.RawMessage, key string) (int, bool) {
	value, ok := eastmoneyHotRowFloat(row, key)
	if !ok || math.Trunc(value) != value || value < -1000000 || value > 1000000 {
		return 0, false
	}
	return int(value), true
}

func appendUniqueEastmoneyReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

func (p *Eastmoney) FetchChipDistribution(ctx context.Context, rawSymbol string) (*model.ChipDistribution, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney chip distribution only supports common A-share equities, got %q", rawSymbol)
	}
	secid, err := eastmoneySecID(symbol)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query := url.Values{
		"secid":   []string{secid},
		"fields1": []string{"f1,f2,f3,f4,f5,f6"},
		"fields2": []string{"f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61"},
		"klt":     []string{"101"},
		// 筹码成本统一换算到当前价格基准，避免除权除息前后的历史价格混在不同坐标系。
		"fqt": []string{"1"},
		"beg": []string{"0"},
		"end": []string{providerMarketDate(providerNowUTC())},
		"lmt": []string{"210"},
		"ut":  []string{p.ut},
		"_":   []string{strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Code   string   `json:"code"`
			KLines []string `json:"klines"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.klineURL, query, &payload, 8*time.Second); err != nil {
		return nil, fmt.Errorf("Eastmoney chip-distribution daily bars request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney chip-distribution provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil || len(payload.Data.KLines) == 0 {
		return nil, errors.New("Eastmoney chip-distribution response has no daily bars")
	}
	if reported := strings.TrimSpace(payload.Data.Code); reported != "" {
		reportedSymbol, normalizeErr := normalize.NormalizeSymbol(reported)
		if normalizeErr != nil || reportedSymbol != symbol {
			return nil, fmt.Errorf("Eastmoney chip-distribution symbol mismatch: requested %s got %q", symbol, reported)
		}
	}
	rows := make([]eastmoneyChipKline, 0, len(payload.Data.KLines))
	seen := make(map[string]struct{}, len(payload.Data.KLines))
	for index, line := range payload.Data.KLines {
		parts := strings.Split(line, ",")
		if len(parts) < 11 {
			return nil, fmt.Errorf("Eastmoney chip-distribution row %d lacks turnover-rate field", index)
		}
		date, dateErr := time.Parse("2006-01-02", strings.TrimSpace(parts[0]))
		if dateErr != nil {
			return nil, fmt.Errorf("Eastmoney chip-distribution row %d has invalid date", index)
		}
		dateText := date.Format("2006-01-02")
		if _, exists := seen[dateText]; exists {
			return nil, fmt.Errorf("Eastmoney chip-distribution has duplicate date %s", dateText)
		}
		seen[dateText] = struct{}{}
		values := make([]float64, 0, 5)
		for _, field := range []string{parts[1], parts[2], parts[3], parts[4], parts[10]} {
			value, parseErr := strconv.ParseFloat(strings.TrimSpace(field), 64)
			if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("Eastmoney chip-distribution row %s has invalid price/turnover data", dateText)
			}
			values = append(values, value)
		}
		open, closeValue, high, low, turnoverRate := values[0], values[1], values[2], values[3], values[4]
		if open <= 0 || closeValue <= 0 || high <= 0 || low <= 0 || low > high ||
			open < low || open > high || closeValue < low || closeValue > high || turnoverRate < 0 {
			return nil, fmt.Errorf("Eastmoney chip-distribution row %s violates OHLC/turnover constraints", dateText)
		}
		rows = append(rows, eastmoneyChipKline{date: dateText, open: open, close: closeValue, high: high, low: low, turnoverRate: turnoverRate})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].date < rows[j].date })
	if len(rows) > 120 {
		rows = rows[len(rows)-120:]
	}
	metrics, err := calculateEastmoneyChipMetrics(rows)
	if err != nil {
		return nil, err
	}
	now := providerNowUTC()
	return &model.ChipDistribution{
		Symbol: symbol, Date: rows[len(rows)-1].date, ProviderDate: rows[len(rows)-1].date,
		AverageCost: metrics.averageCost, MedianCost: &metrics.medianCost, Distribution: metrics.distribution, ProfitRatio: &metrics.profitRatio,
		Cost90Low: &metrics.cost90Low, Cost90High: &metrics.cost90High,
		Cost70Low: &metrics.cost70Low, Cost70High: &metrics.cost70High,
		Concentration90: &metrics.concentration90, Concentration70: &metrics.concentration70,
		Source: p.Name(), SourceVersion: "eastmoney-cyq-go-v3",
		FetchedAt: now, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{
			"provider_chip_snapshot_timestamp_not_exposed",
			"chip_metrics_computed_from_latest_120_daily_bars",
			"daily_ohlc_based_turnover_estimation",
			"limited_120_trading_day_history",
		},
	}, nil
}

type eastmoneyChipMetrics struct {
	averageCost     float64
	medianCost      float64
	distribution    []model.ChipDistributionBucket
	profitRatio     float64
	cost90Low       float64
	cost90High      float64
	concentration90 float64
	cost70Low       float64
	cost70High      float64
	concentration70 float64
}

func calculateEastmoneyChipMetrics(rows []eastmoneyChipKline) (eastmoneyChipMetrics, error) {
	if len(rows) == 0 {
		return eastmoneyChipMetrics{}, errors.New("cannot calculate chip distribution from an empty series")
	}
	minPrice, maxPrice := rows[0].low, rows[0].high
	for _, row := range rows[1:] {
		if row.low < minPrice {
			minPrice = row.low
		}
		if row.high > maxPrice {
			maxPrice = row.high
		}
	}
	const factor = 150
	accuracy := math.Max(0.01, (maxPrice-minPrice)/float64(factor-1))
	chips := make([]float64, factor)
	for _, row := range rows {
		averagePrice := (row.open + row.close + row.high + row.low) / 4
		turnover := math.Min(1, row.turnoverRate/100)
		if turnover < 0 || math.IsNaN(turnover) || math.IsInf(turnover, 0) {
			return eastmoneyChipMetrics{}, errors.New("invalid turnover ratio while calculating chip distribution")
		}
		// 新换手先从旧筹码中扣除；每天新增筹码的总权重必须等于当天换手率。
		for i := range chips {
			chips[i] *= 1 - turnover
		}
		if turnover == 0 {
			continue
		}
		rowWeights := make([]float64, factor)
		if row.high == row.low {
			index := int(math.Floor((averagePrice - minPrice) / accuracy))
			if index < 0 || index >= factor {
				return eastmoneyChipMetrics{}, errors.New("flat-price chip bucket is outside the histogram")
			}
			rowWeights[index] = 1
		} else {
			highIndex := int(math.Floor((row.high - minPrice) / accuracy))
			lowIndex := int(math.Ceil((row.low - minPrice) / accuracy))
			groupFactor := 2 / (row.high - row.low)
			for j := lowIndex; j <= highIndex; j++ {
				if j < 0 || j >= factor {
					continue
				}
				currentPrice := minPrice + accuracy*float64(j)
				if currentPrice <= averagePrice {
					if math.Abs(averagePrice-row.low) < 1e-8 {
						rowWeights[j] = groupFactor
					} else {
						rowWeights[j] = (currentPrice - row.low) / (averagePrice - row.low) * groupFactor
					}
				} else {
					if math.Abs(row.high-averagePrice) < 1e-8 {
						rowWeights[j] = groupFactor
					} else {
						rowWeights[j] = (row.high - currentPrice) / (row.high - averagePrice) * groupFactor
					}
				}
				if rowWeights[j] < 0 || math.IsNaN(rowWeights[j]) || math.IsInf(rowWeights[j], 0) {
					return eastmoneyChipMetrics{}, errors.New("daily chip distribution produced an invalid weight")
				}
			}
		}
		// 先把当天的价格形状归一化，再乘换手率，避免宽幅 K 线凭空贡献更多筹码。
		rowTotal := 0.0
		for _, weight := range rowWeights {
			rowTotal += weight
		}
		if math.IsNaN(rowTotal) || math.IsInf(rowTotal, 0) {
			return eastmoneyChipMetrics{}, errors.New("daily chip distribution has an invalid total price weight")
		}
		if rowTotal <= 0 {
			// 当日价格区间窄于直方图分辨率时，落到最接近平均价的桶，不丢掉这一天的换手。
			index := int(math.Floor((averagePrice-minPrice)/accuracy + 0.5))
			if index < 0 {
				index = 0
			}
			if index >= factor {
				index = factor - 1
			}
			rowWeights[index] = 1
			rowTotal = 1
		}
		for i, weight := range rowWeights {
			chips[i] += weight / rowTotal * turnover
		}
	}
	total := 0.0
	for i := range chips {
		if chips[i] < 0 || math.IsNaN(chips[i]) || math.IsInf(chips[i], 0) {
			return eastmoneyChipMetrics{}, errors.New("chip distribution produced an invalid density")
		}
		total += chips[i]
	}
	if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return eastmoneyChipMetrics{}, errors.New("chip distribution has no accumulated turnover density")
	}
	costFor := func(target float64) float64 {
		accumulated := 0.0
		for i, value := range chips {
			if accumulated+value > target {
				return minPrice + float64(i)*accuracy
			}
			accumulated += value
		}
		return 0
	}
	weightedCost := 0.0
	for index, value := range chips {
		weightedCost += (minPrice + float64(index)*accuracy) * value
	}
	out := eastmoneyChipMetrics{
		averageCost:  weightedCost / total,
		medianCost:   costFor(total * 0.5),
		distribution: make([]model.ChipDistributionBucket, 0, factor),
	}
	firstOccupied, lastOccupied := -1, -1
	for index, value := range chips {
		if value <= 0 {
			continue
		}
		if firstOccupied < 0 {
			firstOccupied = index
		}
		lastOccupied = index
	}
	// 只返回有筹码质量覆盖的价格区间，避免窄幅/横盘样本被空桶拉长坐标轴。
	for index := firstOccupied; index <= lastOccupied; index++ {
		out.distribution = append(out.distribution, model.ChipDistributionBucket{
			Price: minPrice + float64(index)*accuracy,
			Share: chips[index] / total,
		})
	}
	if out.averageCost <= 0 || math.IsNaN(out.averageCost) || math.IsInf(out.averageCost, 0) ||
		out.medianCost <= 0 || math.IsNaN(out.medianCost) || math.IsInf(out.medianCost, 0) {
		return eastmoneyChipMetrics{}, errors.New("chip distribution could not determine average cost")
	}
	below := 0.0
	currentPrice := rows[len(rows)-1].close
	for i, value := range chips {
		if currentPrice >= minPrice+float64(i)*accuracy {
			below += value
		}
	}
	out.profitRatio = below / total
	out.cost90Low = costFor(total * 0.05)
	out.cost90High = costFor(total * 0.95)
	out.cost70Low = costFor(total * 0.15)
	out.cost70High = costFor(total * 0.85)
	if out.cost90Low <= 0 || out.cost90High <= 0 || out.cost70Low <= 0 || out.cost70High <= 0 {
		return eastmoneyChipMetrics{}, errors.New("chip distribution could not determine cost percentile bounds")
	}
	if denominator := out.cost90High + out.cost90Low; denominator > 0 {
		out.concentration90 = (out.cost90High - out.cost90Low) / denominator
	}
	if denominator := out.cost70High + out.cost70Low; denominator > 0 {
		out.concentration70 = (out.cost70High - out.cost70Low) / denominator
	}
	if out.profitRatio < 0 || out.profitRatio > 1 || out.concentration90 < 0 || out.concentration90 > 1 || out.concentration70 < 0 || out.concentration70 > 1 {
		return eastmoneyChipMetrics{}, errors.New("chip distribution produced ratio outside [0,1]")
	}
	return out, nil
}

func (p *Eastmoney) FetchDailyBars(ctx context.Context, rawSymbol, startDate, endDate string, limit int, adjustment model.AdjustmentBasis) ([]model.DailyBar, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney daily bars only support common A-share equities, got %q", rawSymbol)
	}
	secid, err := eastmoneySecID(symbol)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}
	beg, end, err := eastmoneyDateRange(startDate, endDate, limit, providerNowUTC())
	if err != nil {
		return nil, err
	}
	fqt := "1"
	basis := adjustment
	switch adjustment {
	case model.AdjustmentForward:
		fqt = "1"
	case model.AdjustmentBackward:
		fqt = "2"
	case model.AdjustmentNone:
		fqt = "0"
	default:
		return nil, fmt.Errorf("unsupported adjustment basis %q", adjustment)
	}
	q := url.Values{}
	q.Set("secid", secid)
	q.Set("fields1", "f1,f2,f3,f4,f5,f6")
	q.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61")
	q.Set("klt", "101")
	q.Set("fqt", fqt)
	q.Set("beg", beg)
	q.Set("end", end)
	q.Set("lmt", strconv.Itoa(limit))
	q.Set("ut", p.ut)
	q.Set("_", strconv.FormatInt(providerNowUTC().UnixMilli(), 10))
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Code   string   `json:"code"`
			Name   string   `json:"name"`
			KLines []string `json:"klines"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, p.klineURL, q, &payload); err != nil {
		addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "provider_response", "chart_response", "request_error", "successful Eastmoney daily-bars JSON response", "request_error", "", validation.SeverityError, "Eastmoney daily-bars request or response decoding failed")
		return nil, err
	}
	if payload.RC != nil && *payload.RC != 0 {
		addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "provider_status", "rc", "provider_error", "rc=0", "number", strconv.Itoa(*payload.RC), validation.SeverityError, "Eastmoney daily-bars provider returned a non-zero result code")
		return nil, fmt.Errorf("Eastmoney daily-bars provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil {
		addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "daily_bars", "data", "empty_result", "non-null data object", "missing", "", validation.SeverityError, "Eastmoney daily-bars response has no data object")
		return nil, errors.New("eastmoney returned empty daily bars")
	}
	reported := strings.TrimSpace(payload.Data.Code)
	reportedSymbolMissing := reported == ""
	if reportedSymbolMissing {
		addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "symbol", "code", "missing_requested_identity", "requested symbol echoed by provider", "missing", "", validation.SeverityWarning, "Eastmoney daily-bars response does not echo the requested security identity")
	} else {
		reportedSymbol, normalizeErr := normalize.NormalizeSymbol(reported)
		if normalizeErr != nil || reportedSymbol != symbol {
			addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "symbol", "code", "symbol_mismatch", symbol, "string", reported, validation.SeverityError, "Eastmoney daily-bars response security identity does not match the request")
			return nil, fmt.Errorf("Eastmoney daily-bars symbol mismatch: requested %s got %q", symbol, reported)
		}
	}
	if len(payload.Data.KLines) == 0 {
		addEastmoneyDailyBarParseIssue(ctx, -1, symbol, "", "daily_bars", "klines", "empty_result", "at least one daily-bar row", "array", "0 rows", validation.SeverityWarning, "Eastmoney daily-bars response contains no rows")
	}
	out := make([]model.DailyBar, 0, len(payload.Data.KLines))
	rejectedRows := 0
	for rowIndex, line := range payload.Data.KLines {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			rejectedRows++
			addEastmoneyDailyBarParseIssue(ctx, rowIndex, symbol, "", "row", "kline", "missing_column_value", "date,open,close,high,low,volume,amount", "string", line, validation.SeverityError, "Eastmoney daily-bar row has fewer than seven fields")
			continue
		}
		tradeDate := strings.TrimSpace(parts[0])
		if parsedDate, dateErr := time.Parse("2006-01-02", tradeDate); dateErr != nil || parsedDate.Format("2006-01-02") != tradeDate {
			rejectedRows++
			addEastmoneyDailyBarParseIssue(ctx, rowIndex, symbol, tradeDate, "trade_date", "f51", "invalid_date", "YYYY-MM-DD", "string", tradeDate, validation.SeverityError, "Eastmoney daily-bar trade date is invalid")
			continue
		}
		values := []struct {
			field, providerField string
			value                float64
			err                  error
			positive             bool
		}{
			{field: "open", providerField: "f52", positive: true},
			{field: "close", providerField: "f53", positive: true},
			{field: "high", providerField: "f54", positive: true},
			{field: "low", providerField: "f55", positive: true},
			{field: "volume", providerField: "f56"},
			{field: "amount", providerField: "f57"},
		}
		for i := range values {
			values[i].value, values[i].err = strconv.ParseFloat(strings.TrimSpace(parts[i+1]), 64)
		}
		invalid := false
		for i, item := range values {
			bad := item.err != nil || !finiteNumber(item.value)
			if item.positive && item.value <= 0 {
				bad = true
			}
			if (item.field == "volume" || item.field == "amount") && item.value < 0 {
				bad = true
			}
			if bad {
				invalid = true
				addEastmoneyDailyBarParseIssue(ctx, rowIndex, symbol, tradeDate, item.field, item.providerField, "invalid_number", "finite positive price or finite non-negative quantity", "string", parts[i+1], validation.SeverityError, "Eastmoney daily-bar numeric field is invalid")
			}
		}
		open, closeV, high, low := values[0].value, values[1].value, values[2].value, values[3].value
		rawVol, amount := values[4].value, values[5].value
		if invalid {
			rejectedRows++
			continue
		}
		shares, conversionErr := normalize.HandsToShares(rawVol)
		if conversionErr != nil {
			rejectedRows++
			addEastmoneyDailyBarParseIssue(ctx, rowIndex, symbol, tradeDate, "volume", "f56", "invalid_unit_value", "non-negative volume convertible from hands to shares", "string", parts[5], validation.SeverityError, "Eastmoney daily-bar volume cannot be normalized")
			continue
		}
		amountValue := amount
		rawVolume := rawVol
		rawAmount := amount
		bar := model.DailyBar{Symbol: symbol, TradeDate: tradeDate, Period: "1d", Open: open, High: high, Low: low, Close: closeV, Volume: &shares, Amount: &amountValue, AdjustmentBasis: basis, AdjustmentMethod: "eastmoney_fqt_" + fqt, Source: p.Name(), SourceVersion: eastmoneyVersion, FetchedAt: providerNowUTC(), NormalizedAt: providerNowUTC(), RawVolume: &rawVolume, RawVolumeUnit: "hands", RawAmount: &rawAmount, RawAmountUnit: "CNY", RawAmountField: "kline_field_6", VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid, NormalizationVer: normalize.Version, ExactValues: dailyBarExactValuesFromStrings(parts[1], parts[3], parts[4], parts[2], parts[5], parts[6], "CNY", "CNY")}
		if len(parts) > 8 && strings.TrimSpace(parts[8]) != "" && strings.TrimSpace(parts[8]) != "-" {
			if pct, parseErr := strconv.ParseFloat(strings.TrimSpace(parts[8]), 64); parseErr == nil && finiteNumber(pct) {
				bar.ChangePercent = &pct
				setDailyBarExactChangePercentFromString(bar.ExactValues, parts[8], "f59")
			} else {
				addEastmoneyDailyBarParseIssue(ctx, rowIndex, symbol, tradeDate, "change_percent", "f59", "invalid_optional_number", "finite percentage number", "string", parts[8], validation.SeverityWarning, "Eastmoney optional daily-bar change percent is invalid and was omitted")
			}
		}
		out = append(out, bar)
	}
	// 使用实际发给上游的查询区间（包括自动计算的回溯起始日）过滤结果。
	startISO := beg[:4] + "-" + beg[4:6] + "-" + beg[6:]
	endISO := end[:4] + "-" + end[4:6] + "-" + end[6:]
	bars, normalizeErr := normalizeProviderDailyBarsWithReport(ctx, symbol, startISO, endISO, limit, out, rejectedRows)
	if normalizeErr != nil {
		return nil, normalizeErr
	}
	if reportedSymbolMissing {
		for index := range bars {
			if bars[index].QualityStatus == model.QualityValid || bars[index].QualityStatus == model.QualityUnknown || bars[index].QualityStatus == "" {
				bars[index].QualityStatus = model.QualityDegraded
			}
			bars[index].QualityReasons = appendProviderQualityReason(bars[index].QualityReasons, "provider_symbol_missing_assumed_from_request")
		}
	}
	return bars, nil
}

// eastmoneyDateRange preserves explicit caller ranges. When no start date is
// specified, it asks for a bounded lookback large enough to normally cover the
// requested trading-bar limit, while avoiding an unnecessary all-history scan.
// Four calendar days per requested bar plus a 30-day buffer accommodates
// weekends, exchange holidays, and short suspensions without relying on lmt alone.
func eastmoneyDateRange(startDate, endDate string, limit int, now time.Time) (string, string, error) {
	loc := providerMarketLocation()
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}

	end := now.In(loc)
	if endDate != "" {
		parsed, parseErr := time.ParseInLocation("2006-01-02", endDate, loc)
		if parseErr != nil {
			return "", "", fmt.Errorf("invalid end date: %w", parseErr)
		}
		end = parsed
	}

	start := end.AddDate(0, 0, -(limit*eastmoneyLookbackDaysPerBar + eastmoneyLookbackBufferDays))
	if startDate != "" {
		parsed, parseErr := time.ParseInLocation("2006-01-02", startDate, loc)
		if parseErr != nil {
			return "", "", fmt.Errorf("invalid start date: %w", parseErr)
		}
		start = parsed
	}
	if start.After(end) {
		return "", "", errors.New("start date must not be after end date")
	}
	return start.Format("20060102"), end.Format("20060102"), nil
}

func (p *Eastmoney) getJSON(ctx context.Context, base string, params url.Values, out any) error {
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	doer, err := p.doerForURL(u.String())
	if err != nil {
		return err
	}
	resp, err := doer.Do(req)
	if err != nil {
		return fmt.Errorf("eastmoney request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("eastmoney HTTP status %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxProviderPayloadBytes)
	if err != nil {
		return fmt.Errorf("read Eastmoney payload: %w", err)
	}
	if err := decodeSingleJSON(body, out); err != nil {
		return fmt.Errorf("decode Eastmoney JSON: %w", err)
	}
	return nil
}

func (p *Eastmoney) getJSONWithRetry(ctx context.Context, base string, params url.Values, out any, attemptTimeout time.Duration) error {
	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		requestCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		err := p.getJSON(requestCtx, base, params, out)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt == maxAttempts || ctx.Err() != nil || !isRetryableEastmoneyRequestError(err) {
			return err
		}
		// Public quote gateways can briefly rate-limit large market-list pages. Spread retries
		// out rather than issuing a burst of requests to the same redirected host.
		timer := time.NewTimer(time.Duration(attempt) * 700 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func isRetryableEastmoneyRequestError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, fragment := range []string{"http status 429", "http status 500", "http status 502", "http status 503", "http status 504", "timeout", "timed out", "deadline exceeded", "unexpected eof", "connection reset", "connection refused", "server closed", "temporary"} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

func eastmoneySecID(symbol string) (string, error) {
	p := strings.Split(symbol, ".")
	code := p[0]
	exchange := ""
	if len(p) == 2 {
		exchange = p[1]
	}
	if exchange == "" {
		symbol2, err := normalize.NormalizeSymbol(code)
		if err != nil {
			return "", err
		}
		exchange = strings.Split(symbol2, ".")[1]
	}
	switch exchange {
	case "SH":
		return "1." + code, nil
	case "SZ":
		return "0." + code, nil
	case "BJ":
		return "0." + code, nil
	default:
		return "", fmt.Errorf("unsupported A-share exchange %q", exchange)
	}
}

func parseEastmoneyTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return nil
	}
	loc := providerMarketLocation()
	// 常见响应将 f86 编码为上海本地时间；遇到数字型 Unix 时间戳时再按秒/毫秒处理。
	for _, layout := range []string{"20060102150405", "200601021504", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, parseErr := time.ParseInLocation(layout, s, loc); parseErr == nil {
			t = t.UTC()
			return &t
		}
	}
	if epoch, parseErr := strconv.ParseInt(s, 10, 64); parseErr == nil {
		var t time.Time
		switch len(s) {
		case 10:
			t = time.Unix(epoch, 0).UTC()
		case 13:
			t = time.UnixMilli(epoch).UTC()
		default:
			return nil
		}
		// 避免把任意十位数字或明显错误的时间值当成有效报价时间。
		if t.Year() < 2000 || t.After(providerNowUTC().Add(24*time.Hour)) {
			return nil
		}
		return &t
	}
	return nil
}

func finiteNumber(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// eastmoneyRedirectPolicy 只跟随 HTTPS 下的东方财富自有域名重定向，兼容 push2 -> push2delay 的行情调度。
func eastmoneyRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("Eastmoney redirect limit exceeded")
	}
	if req.URL.Scheme == "https" && isEastmoneyHostname(req.URL.Hostname()) {
		return nil
	}
	// 对外部域名和 HTTPS 降级到 HTTP 的跳转，不发送第二次请求。
	return http.ErrUseLastResponse
}

func isEastmoneyHostname(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	return host == "eastmoney.com" || strings.HasSuffix(host, ".eastmoney.com")
}

const (
	eastmoneyStockSearchIndexTTL = 6 * time.Hour
	// Live provider testing shows the CLIST endpoint returns at most 100 rows per page,
	// even when a much larger pz is requested. Walk every source page within a safety cap.
	eastmoneyStockSearchPageSize   = 100
	eastmoneyStockSearchMaxPages   = 100
	eastmoneyStockSearchRetryDelay = 30 * time.Second
)

// ListStockUniverse returns the complete validated A-share directory used by market-wide pagination.
func (p *Eastmoney) ListStockUniverse(ctx context.Context) (*model.StockUniverseSnapshot, error) {
	items, fetchedAt, quality, reasons, stale, err := p.loadStockSearchIndex(ctx)
	if err != nil {
		return nil, fmt.Errorf("eastmoney stock universe: %w", err)
	}
	if stale {
		quality = model.QualityStale
		reasons = appendUniqueEastmoneyReason(reasons, "provider_refresh_failed_cached_directory_used")
	}
	return &model.StockUniverseSnapshot{
		Items: items, Total: len(items), TotalIsLowerBound: quality != model.QualityValid,
		Source: p.Name(), SourceVersion: "eastmoney-stock-universe-clist-v1",
		FetchedAt: fetchedAt, QualityStatus: quality, QualityReasons: reasons,
	}, nil
}

// SearchStocks searches Eastmoney's real A-share security directory by Chinese name or code.
// The directory is cached for six hours so autocomplete does not trigger a full-market request
// on every keystroke. The response intentionally contains identity only, not quote data.
func (p *Eastmoney) SearchStocks(ctx context.Context, rawQuery string, limit int) (*model.StockSearchSnapshot, error) {
	query := strings.TrimSpace(rawQuery)
	if query == "" {
		return nil, errors.New("stock-search query is required")
	}
	if len([]rune(query)) > 64 {
		return nil, errors.New("stock-search query must not exceed 64 characters")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		return nil, errors.New("stock-search limit must not exceed 50")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	items, fetchedAt, quality, reasons, stale, err := p.loadStockSearchIndex(ctx)
	if err != nil {
		return nil, fmt.Errorf("eastmoney stock-search directory: %w", err)
	}
	needle := strings.ToLower(query)
	type rankedItem struct {
		item model.StockSearchItem
		rank int
	}
	matches := make([]rankedItem, 0)
	for _, item := range items {
		name := strings.ToLower(item.Name)
		code := strings.ToLower(item.Code)
		symbol := strings.ToLower(item.Symbol)
		rank := -1
		switch {
		case name == needle || code == needle || symbol == needle:
			rank = 0
		case strings.HasPrefix(name, needle) || strings.HasPrefix(code, needle) || strings.HasPrefix(symbol, needle):
			rank = 1
		case strings.Contains(name, needle) || strings.Contains(code, needle) || strings.Contains(symbol, needle):
			rank = 2
		}
		if rank >= 0 {
			matches = append(matches, rankedItem{item: item, rank: rank})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		if matches[i].item.Name != matches[j].item.Name {
			return matches[i].item.Name < matches[j].item.Name
		}
		return matches[i].item.Symbol < matches[j].item.Symbol
	})
	if limit > len(matches) {
		limit = len(matches)
	}
	results := make([]model.StockSearchItem, 0, limit)
	for _, match := range matches[:limit] {
		results = append(results, match.item)
	}
	if stale {
		quality = model.QualityStale
		reasons = appendUniqueEastmoneyReason(reasons, "provider_refresh_failed_cached_directory_used")
	}
	if quality == "" {
		quality = model.QualityUnknown
	}
	return &model.StockSearchSnapshot{
		Query: query, Total: len(matches), TotalIsExact: quality == model.QualityValid, Items: results,
		Source: p.Name(), SourceVersion: "eastmoney-stock-search-clist-v1",
		FetchedAt: fetchedAt, QualityStatus: quality, QualityReasons: reasons,
	}, nil
}

func (p *Eastmoney) loadStockSearchIndex(ctx context.Context) ([]model.StockSearchItem, time.Time, model.QualityStatus, []string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, time.Time{}, model.QualityUnknown, nil, false, err
		}
		p.stockSearchMu.Lock()
		cached := append([]model.StockSearchItem(nil), p.stockSearchIndex...)
		fetchedAt := p.stockSearchFetchedAt
		quality := p.stockSearchQuality
		reasons := append([]string(nil), p.stockSearchReasons...)
		age := providerNowUTC().Sub(fetchedAt)
		fresh := len(cached) > 0 && !fetchedAt.IsZero() && age >= 0 && age < eastmoneyStockSearchIndexTTL
		if fresh {
			p.stockSearchMu.Unlock()
			return cached, fetchedAt, quality, reasons, false, nil
		}
		if loading := p.stockSearchLoading; loading != nil {
			p.stockSearchMu.Unlock()
			select {
			case <-ctx.Done():
				return nil, time.Time{}, model.QualityUnknown, nil, false, ctx.Err()
			case <-loading:
				continue
			}
		}
		if providerNowUTC().Before(p.stockSearchRetryAfter) {
			lastError := p.stockSearchLastError
			p.stockSearchMu.Unlock()
			if len(cached) > 0 {
				return cached, fetchedAt, model.QualityStale, appendUniqueEastmoneyReason(reasons, "provider_refresh_failed_cached_directory_used"), true, nil
			}
			if lastError == "" {
				lastError = "stock-search directory refresh is cooling down"
			}
			return nil, time.Time{}, model.QualityUnknown, nil, false, errors.New(lastError)
		}
		loading := make(chan struct{})
		p.stockSearchLoading = loading
		p.stockSearchMu.Unlock()

		items, loadedQuality, loadedReasons, err := p.fetchStockSearchIndex(ctx)
		now := providerNowUTC()

		p.stockSearchMu.Lock()
		if err == nil {
			p.stockSearchIndex = append([]model.StockSearchItem(nil), items...)
			p.stockSearchFetchedAt = now
			p.stockSearchQuality = loadedQuality
			p.stockSearchReasons = append([]string(nil), loadedReasons...)
			p.stockSearchRetryAfter = time.Time{}
			p.stockSearchLastError = ""
		} else {
			p.stockSearchRetryAfter = now.Add(eastmoneyStockSearchRetryDelay)
			p.stockSearchLastError = err.Error()
		}
		cached = append([]model.StockSearchItem(nil), p.stockSearchIndex...)
		fetchedAt = p.stockSearchFetchedAt
		quality = p.stockSearchQuality
		reasons = append([]string(nil), p.stockSearchReasons...)
		p.stockSearchLoading = nil
		close(loading)
		p.stockSearchMu.Unlock()

		if err != nil {
			if len(cached) > 0 && !fetchedAt.IsZero() {
				return cached, fetchedAt, model.QualityStale, appendUniqueEastmoneyReason(reasons, "provider_refresh_failed_cached_directory_used"), true, nil
			}
			return nil, time.Time{}, model.QualityUnknown, nil, false, err
		}
		return items, now, quality, loadedReasons, false, nil
	}
}

func (p *Eastmoney) fetchStockSearchIndex(ctx context.Context) ([]model.StockSearchItem, model.QualityStatus, []string, error) {
	baseURL := strings.TrimSpace(p.stockListURL)
	if baseURL == "" {
		baseURL = defaultEastmoneySectorRankingURL
	}
	items := make([]model.StockSearchItem, 0, 6000)
	seen := make(map[string]struct{}, 6000)
	reasons := make([]string, 0)
	quality := model.QualityValid
	total := 0
	for page := 1; page <= eastmoneyStockSearchMaxPages; page++ {
		params := url.Values{
			"pn": {strconv.Itoa(page)}, "pz": {strconv.Itoa(eastmoneyStockSearchPageSize)},
			"po": {"1"}, "np": {"1"}, "ut": {p.ut}, "fltt": {"2"}, "invt": {"2"},
			"fid": {"f3"}, "fs": {"m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81+s:2048"},
			"fields": {"f12,f13,f14"}, "_": {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
		}
		var payload struct {
			RC   *int `json:"rc"`
			Data *struct {
				Total int             `json:"total"`
				Diff  json.RawMessage `json:"diff"`
			} `json:"data"`
		}
		if err := p.getJSONWithRetry(ctx, baseURL, params, &payload, 6*time.Second); err != nil {
			return nil, model.QualityUnknown, nil, err
		}
		if payload.RC != nil && *payload.RC != 0 {
			return nil, model.QualityUnknown, nil, fmt.Errorf("Eastmoney stock-search provider error rc=%d", *payload.RC)
		}
		if payload.Data == nil {
			return nil, model.QualityUnknown, nil, errors.New("Eastmoney stock-search response has no data")
		}
		if page == 1 {
			total = payload.Data.Total
			if total <= 0 {
				return nil, model.QualityUnknown, nil, errors.New("Eastmoney stock-search directory is empty")
			}
			if total > eastmoneyStockSearchPageSize*eastmoneyStockSearchMaxPages {
				return nil, model.QualityUnknown, nil, fmt.Errorf("Eastmoney stock-search directory total %d exceeds safety limit", total)
			}
		} else if payload.Data.Total != total {
			// 全量目录没有源端快照令牌；分页总数漂移表示无法证明各页属于同一完整目录。
			return nil, model.QualityUnknown, nil, fmt.Errorf(
				"Eastmoney stock-search directory total changed across pages: first=%d page=%d got=%d",
				total, page, payload.Data.Total,
			)
		}
		expectedRows := total - (page-1)*eastmoneyStockSearchPageSize
		if expectedRows > eastmoneyStockSearchPageSize {
			expectedRows = eastmoneyStockSearchPageSize
		}
		if expectedRows <= 0 {
			return nil, model.QualityUnknown, nil, fmt.Errorf(
				"Eastmoney stock-search page %d exceeds the declared directory total %d", page, total,
			)
		}
		rows, err := decodeEastmoneyBoardRows(payload.Data.Diff)
		if err != nil {
			return nil, model.QualityUnknown, nil, fmt.Errorf("decode Eastmoney stock-search rows: %w", err)
		}
		if len(rows) > expectedRows {
			return nil, model.QualityUnknown, nil, fmt.Errorf(
				"Eastmoney stock-search page %d returned %d rows, exceeding %d rows implied by total %d",
				page, len(rows), expectedRows, total,
			)
		}
		if len(rows) == 0 {
			if page == 1 {
				return nil, model.QualityUnknown, nil, errors.New("Eastmoney stock-search directory returned no rows")
			}
			quality = model.QualityDegraded
			reasons = appendUniqueEastmoneyReason(reasons, "provider_directory_page_missing")
			break
		}
		for _, row := range rows {
			code := parseEastmoneyBoardString(row, "f12")
			name := parseEastmoneyBoardString(row, "f14")
			market := parseEastmoneyBoardString(row, "f13")
			if code == "" || name == "" || (market != "0" && market != "1") {
				quality = model.QualityDegraded
				reasons = appendUniqueEastmoneyReason(reasons, "provider_rows_dropped_after_validation")
				continue
			}
			suffix := ".SZ"
			if market == "1" {
				suffix = ".SH"
			}
			if strings.HasPrefix(code, "8") || strings.HasPrefix(code, "4") || strings.HasPrefix(code, "920") {
				suffix = ".BJ"
			}
			symbol, normalizeErr := normalize.NormalizeSymbol(code + suffix)
			if normalizeErr != nil {
				quality = model.QualityDegraded
				reasons = appendUniqueEastmoneyReason(reasons, "provider_rows_dropped_after_validation")
				continue
			}
			parts := strings.Split(symbol, ".")
			if len(parts) != 2 {
				quality = model.QualityDegraded
				reasons = appendUniqueEastmoneyReason(reasons, "provider_rows_dropped_after_validation")
				continue
			}
			if !isTushareAShareSymbol(symbol) {
				quality = model.QualityDegraded
				reasons = appendUniqueEastmoneyReason(reasons, "provider_non_a_share_security_rows_dropped")
				continue
			}
			if _, exists := seen[symbol]; exists {
				quality = model.QualityDegraded
				reasons = appendUniqueEastmoneyReason(reasons, "provider_duplicate_symbols_dropped")
				continue
			}
			seen[symbol] = struct{}{}
			items = append(items, model.StockSearchItem{Symbol: symbol, Code: parts[0], Name: name, Exchange: parts[1]})
		}
		if page*eastmoneyStockSearchPageSize >= total {
			break
		}
		if len(rows) < eastmoneyStockSearchPageSize {
			quality = model.QualityDegraded
			reasons = appendUniqueEastmoneyReason(reasons, "provider_directory_incomplete")
			break
		}
	}
	if len(items) == 0 {
		return nil, model.QualityUnknown, nil, errors.New("Eastmoney stock-search directory contained no valid A-share rows")
	}
	if len(items) < total {
		quality = model.QualityDegraded
		reasons = appendUniqueEastmoneyReason(reasons, "provider_rows_dropped_or_directory_incomplete")
	}
	return items, quality, reasons, nil
}

func (p *Eastmoney) FetchSectorRankings(ctx context.Context, rawCategory string, limit int) (*model.SectorRankingSnapshot, error) {
	return p.FetchSectorRankingsDirection(ctx, rawCategory, "up", limit)
}

func (p *Eastmoney) FetchSectorRankingsDirection(ctx context.Context, rawCategory, rawDirection string, limit int) (*model.SectorRankingSnapshot, error) {
	return p.FetchSectorRankingsByMetric(ctx, rawCategory, "change_percent", rawDirection, limit)
}

func (p *Eastmoney) FetchSectorRankingsByMetric(ctx context.Context, rawCategory, rawSortBy, rawDirection string, limit int) (*model.SectorRankingSnapshot, error) {
	category := strings.ToLower(strings.TrimSpace(rawCategory))
	filters := map[string]string{
		"industry": "m:90+t:2+f:!50",
		"concept":  "m:90+t:3+f:!50",
	}
	filter, ok := filters[category]
	if !ok {
		return nil, fmt.Errorf("unsupported sector category %q; want industry or concept", rawCategory)
	}
	direction := strings.ToLower(strings.TrimSpace(rawDirection))
	if direction == "" {
		direction = "up"
	}
	if direction != "up" && direction != "down" {
		return nil, fmt.Errorf("unsupported sector ranking direction %q; want up or down", rawDirection)
	}
	sortBy := strings.ToLower(strings.TrimSpace(rawSortBy))
	if sortBy == "" {
		sortBy = "change_percent"
	}
	if sortBy == "change_5d" {
		return p.fetchSectorRankings5D(ctx, category, direction, limit)
	}
	if sortBy != "change_percent" && sortBy != "amount" {
		return nil, fmt.Errorf("unsupported sector ranking sort_by %q; want change_percent, amount or change_5d", rawSortBy)
	}
	sortField := "f3"
	if sortBy == "amount" {
		sortField = "f6"
	}
	sortOrder := "1"
	if direction == "down" {
		sortOrder = "0"
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		return nil, errors.New("sector ranking limit must not exceed 100")
	}
	params := url.Values{
		"pn": {"1"}, "pz": {strconv.Itoa(limit)}, "po": {sortOrder}, "np": {"1"},
		"ut": {p.ut}, "fltt": {"2"}, "invt": {"2"}, "fid": {sortField},
		"fs": {filter}, "fields": {"f2,f3,f4,f6,f12,f14,f104,f105,f128,f136"},
		"_": {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Total *int                         `json:"total"`
			Diff  []map[string]json.RawMessage `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.sectorRankingURL, params, &payload, 6*time.Second); err != nil {
		return nil, fmt.Errorf("eastmoney sector ranking request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney sector ranking provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil || len(payload.Data.Diff) == 0 {
		return nil, errors.New("Eastmoney sector ranking returned no rows")
	}
	reportedTotal := 0
	sourceTotalKnown := payload.Data.Total != nil
	if sourceTotalKnown {
		reportedTotal = *payload.Data.Total
		if reportedTotal < 0 {
			return nil, fmt.Errorf("Eastmoney sector ranking total is negative: %d", reportedTotal)
		}
		if reportedTotal == 0 {
			return nil, errors.New("Eastmoney sector ranking reports total=0 with non-empty rows")
		}
		expectedRows := limit
		if reportedTotal < expectedRows {
			expectedRows = reportedTotal
		}
		if len(payload.Data.Diff) != expectedRows {
			return nil, fmt.Errorf(
				"Eastmoney sector ranking returned %d rows, expected %d rows from total=%d and limit=%d",
				len(payload.Data.Diff), expectedRows, reportedTotal, limit,
			)
		}
	}
	fetchedAt := providerNowUTC()
	snapshot := &model.SectorRankingSnapshot{
		Category: category, Direction: direction, SortBy: sortBy, Total: reportedTotal,
		ProviderReturned: len(payload.Data.Diff), TotalIsLowerBound: !sourceTotalKnown,
		Source: p.Name(), SourceVersion: "eastmoney-sector-clist-v1",
		FetchedAt: fetchedAt, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		Items:          make([]model.SectorRanking, 0, len(payload.Data.Diff)),
	}
	addEastmoneyDragonTigerIssue(ctx, nil, "provider_time", "sector ranking endpoint", "not_exposed_by_provider_contract", "verifiable provider snapshot timestamp", "unavailable", "", "东方财富行业/概念板块排名接口未暴露可验证的源端快照时间")
	for _, raw := range payload.Data.Diff {
		code := parseEastmoneyBoardString(raw, "f12")
		name := parseEastmoneyBoardString(raw, "f14")
		changePercent := parseEastmoneyBoardNumber(raw, "f3")
		if code == "" || name == "" || changePercent == nil {
			snapshot.ExcludedRows++
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_rows_failed_required_field_validation")
			continue
		}
		reasons := []string{"provider_snapshot_timestamp_not_exposed"}
		amount := parseEastmoneyBoardNumber(raw, "f6")
		amountUnit := "CNY"
		if amount == nil {
			amountUnit = "unknown"
			reasons = append(reasons, "provider_amount_missing")
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_amount_missing")
		}
		snapshot.Items = append(snapshot.Items, model.SectorRanking{
			Rank: len(snapshot.Items) + 1, Code: code, Name: name, Category: category,
			LatestPrice: parseEastmoneyBoardNumber(raw, "f2"), Change: parseEastmoneyBoardNumber(raw, "f4"),
			ChangePercent: changePercent, Amount: amount, AmountUnit: amountUnit,
			AdvancingCount: parseEastmoneyBoardInteger(raw, "f104"), DecliningCount: parseEastmoneyBoardInteger(raw, "f105"),
			LeadingStock: parseEastmoneyBoardString(raw, "f128"), LeaderChangePercent: parseEastmoneyBoardNumber(raw, "f136"),
			Source: p.Name(), SourceVersion: snapshot.SourceVersion, FetchedAt: fetchedAt,
			QualityStatus: model.QualityDegraded, QualityReasons: reasons,
		})
	}
	if len(snapshot.Items) == 0 {
		return nil, errors.New("Eastmoney sector ranking rows failed code/name/change-percent validation")
	}
	if snapshot.Total == 0 {
		// 某些响应可能缺少总数；用已解析条数作为下界，但明确标记总量未知。
		snapshot.Total = len(snapshot.Items)
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_total_missing_using_returned_count")
	}
	if len(snapshot.Items) < len(payload.Data.Diff) {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_rows_dropped_after_validation")
	}
	if err := sortSectorRankingSnapshotByMetric(snapshot, direction, sortBy); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// decodeEastmoneyBoardRows accepts array payloads and Eastmoney's indexed-object shape
// ({"0": {...}, "1": {...}}). Numeric index ordering is preserved explicitly because
// Go map iteration order is intentionally unspecified.
func decodeEastmoneyBoardRows(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return nil, nil
	}
	switch value[0] {
	case '[':
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
		return rows, nil
	case '{':
		var indexed map[string]json.RawMessage
		if err := json.Unmarshal(raw, &indexed); err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(indexed))
		for key := range indexed {
			if _, err := strconv.Atoi(key); err != nil {
				return nil, fmt.Errorf("unexpected non-numeric row key %q", key)
			}
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, _ := strconv.Atoi(keys[i])
			b, _ := strconv.Atoi(keys[j])
			return a < b
		})
		rows := make([]map[string]json.RawMessage, 0, len(keys))
		for _, key := range keys {
			var row map[string]json.RawMessage
			if err := json.Unmarshal(indexed[key], &row); err != nil {
				return nil, fmt.Errorf("row %s: %w", key, err)
			}
			if row == nil {
				return nil, fmt.Errorf("row %s is not a JSON object", key)
			}
			rows = append(rows, row)
		}
		return rows, nil
	default:
		return nil, fmt.Errorf("expected JSON array or indexed object")
	}
}

func parseEastmoneyBoardString(row map[string]json.RawMessage, key string) string {
	raw, ok := row[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(strings.Trim(string(raw), `"`))
}

func parseEastmoneyBoardNumber(row map[string]json.RawMessage, key string) *float64 {
	raw, ok := row[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err == nil {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil
		}
		return &value
	}
	var textValue string
	if err := json.Unmarshal(raw, &textValue); err != nil {
		textValue = strings.TrimSpace(strings.Trim(string(raw), `"`))
	}
	textValue = strings.TrimSpace(textValue)
	if textValue == "" || textValue == "-" || strings.EqualFold(textValue, "null") {
		return nil
	}
	value, err := strconv.ParseFloat(textValue, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

func parseEastmoneyBoardInteger(row map[string]json.RawMessage, key string) *int {
	value := parseEastmoneyBoardNumber(row, key)
	if value == nil || *value < 0 || math.Trunc(*value) != *value {
		return nil
	}
	// 计数字段必须是非负整数；同时限制在浮点数可精确表示的整数范围内，
	// 避免小数被截断或超大值转换为 int 时发生精度/溢出问题。
	const maxExactInteger = 1 << 53
	maxInt := int(^uint(0) >> 1)
	if *value >= maxExactInteger || *value > float64(maxInt) {
		return nil
	}
	integer := int(*value)
	return &integer
}

type eastmoneyIndexDefinition struct {
	Symbol string
	Code   string
	SecID  string
	Market string
	Name   string
}

const eastmoneyIndexChangeTolerance = 0.05
const eastmoneyIndexChangePercentTolerancePP = 0.15

var eastmoneyCoreIndexDefinitions = []eastmoneyIndexDefinition{
	{Symbol: "000001.SH", Code: "000001", SecID: "1.000001", Market: "1", Name: "上证指数"},
	{Symbol: "399001.SZ", Code: "399001", SecID: "0.399001", Market: "0", Name: "深证成指"},
	{Symbol: "399006.SZ", Code: "399006", SecID: "0.399006", Market: "0", Name: "创业板指"},
	{Symbol: "000300.SH", Code: "000300", SecID: "1.000300", Market: "1", Name: "沪深300"},
	{Symbol: "000016.SH", Code: "000016", SecID: "1.000016", Market: "1", Name: "上证50"},
	{Symbol: "000905.SH", Code: "000905", SecID: "1.000905", Market: "1", Name: "中证500"},
	{Symbol: "000688.SH", Code: "000688", SecID: "1.000688", Market: "1", Name: "科创50"},
}

func (p *Eastmoney) FetchIndexQuotes(ctx context.Context) (*model.IndexQuoteSnapshot, error) {
	secids := make([]string, 0, len(eastmoneyCoreIndexDefinitions))
	definitions := make(map[string]eastmoneyIndexDefinition, len(eastmoneyCoreIndexDefinitions))
	for _, index := range eastmoneyCoreIndexDefinitions {
		secids = append(secids, index.SecID)
		definitions[index.Market+"."+index.Code] = index
	}
	params := url.Values{
		"secids": {strings.Join(secids, ",")},
		"fields": {"f2,f3,f4,f6,f12,f13,f14,f15,f16,f17,f18,f86"},
		"fltt":   {"2"}, "invt": {"2"}, "ut": {p.ut},
		"_": {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Total *int                         `json:"total"`
			Diff  []map[string]json.RawMessage `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, p.indexURL, params, &payload); err != nil {
		return nil, fmt.Errorf("Eastmoney index quote request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney index quote provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil {
		return nil, errors.New("Eastmoney index quote response has no data object")
	}
	if payload.Data.Total != nil {
		if *payload.Data.Total < 0 {
			return nil, fmt.Errorf("Eastmoney index quote total is negative: %d", *payload.Data.Total)
		}
		if *payload.Data.Total == 0 && len(payload.Data.Diff) > 0 {
			return nil, errors.New("Eastmoney index quote reports total=0 with non-empty rows")
		}
		if *payload.Data.Total < len(payload.Data.Diff) {
			return nil, fmt.Errorf("Eastmoney index quote reports total=%d with %d returned rows", *payload.Data.Total, len(payload.Data.Diff))
		}
	}
	if len(payload.Data.Diff) == 0 {
		return nil, errors.New("Eastmoney index quote returned no rows")
	}
	fetchedAt := providerNowUTC()
	snapshot := &model.IndexQuoteSnapshot{Source: p.Name(), SourceVersion: "eastmoney-ulist-index-v1", FetchedAt: fetchedAt, QualityStatus: model.QualityValid, Items: make([]model.MarketIndexQuote, 0, len(eastmoneyCoreIndexDefinitions))}
	if payload.Data.Total != nil && *payload.Data.Total > len(payload.Data.Diff) {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_total_exceeds_returned_rows")
		addEastmoneyDragonTigerIssue(ctx, nil, "row_count", "data.total/diff", "provider_total_exceeds_returned_rows", "returned rows cover provider total", "incomplete", fmt.Sprintf("total=%d returned=%d", *payload.Data.Total, len(payload.Data.Diff)), "东方财富指数行情声明总数大于实际返回行数")
	}
	seen := make(map[string]bool, len(eastmoneyCoreIndexDefinitions))
	for rowIndex, raw := range payload.Data.Diff {
		market, code := parseEastmoneyBoardString(raw, "f13"), parseEastmoneyBoardString(raw, "f12")
		definition, ok := definitions[market+"."+code]
		if !ok {
			continue
		}
		if seen[definition.Symbol] {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "duplicate_index_row_dropped")
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "symbol", "f13/f12", "duplicate_identity", "one row per allowlisted index", "duplicate", market+"."+code, "东方财富指数行情重复指数行被排除")
			continue
		}
		name := parseEastmoneyBoardString(raw, "f14")
		if name == "" {
			name = definition.Name
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_index_name_missing_used_allowlisted_name")
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "name", "f14", "missing_value", "non-empty provider index name", "empty", "", "东方财富指数行情名称缺失，使用白名单名称回退")
		}
		price, changePercent := parseEastmoneyBoardNumber(raw, "f2"), parseEastmoneyBoardNumber(raw, "f3")
		change := parseEastmoneyBoardNumber(raw, "f4")
		if price == nil || *price <= 0 || changePercent == nil {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_index_required_price_field_missing_or_invalid")
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "latest_price/change_percent", "f2/f3", "missing_or_invalid_value", "positive price and finite change percent", "invalid", fmt.Sprintf("price=%q change_percent=%q", parseEastmoneyBoardString(raw, "f2"), parseEastmoneyBoardString(raw, "f3")), "东方财富指数行情必需价格或涨跌幅字段缺失/非法")
			continue
		}
		openPrice := parseEastmoneyBoardNumber(raw, "f17")
		high := parseEastmoneyBoardNumber(raw, "f15")
		low := parseEastmoneyBoardNumber(raw, "f16")
		prevClose := parseEastmoneyBoardNumber(raw, "f18")
		invalidOptionalPrice := false
		for _, value := range []*float64{openPrice, high, low, prevClose} {
			if value != nil && *value <= 0 {
				invalidOptionalPrice = true
				break
			}
		}
		if invalidOptionalPrice || (high != nil && low != nil && (*low > *high || *price < *low || *price > *high || (openPrice != nil && (*openPrice < *low || *openPrice > *high)))) {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_index_ohlc_invariant_failed")
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "ohlc", "f15/f16/f17/f18/f2", "invariant_failed", "positive and internally consistent OHLC values", "inconsistent", fmt.Sprintf("open=%q high=%q low=%q prev_close=%q price=%q", parseEastmoneyBoardString(raw, "f17"), parseEastmoneyBoardString(raw, "f15"), parseEastmoneyBoardString(raw, "f16"), parseEastmoneyBoardString(raw, "f18"), parseEastmoneyBoardString(raw, "f2")), "东方财富指数行情 OHLC 区间约束校验失败")
			continue
		}
		if prevClose != nil {
			priceChange := *price - *prevClose
			if (change != nil && math.Abs(*change-priceChange) > eastmoneyIndexChangeTolerance) ||
				math.Abs(*changePercent - priceChange / *prevClose * 100) > eastmoneyIndexChangePercentTolerancePP {
				snapshot.QualityStatus = model.QualityDegraded
				snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_index_change_fields_inconsistent")
				addEastmoneyDragonTigerIssue(ctx, &rowIndex, "change/change_percent", "f4/f3/f2/f18", "inconsistent_value", "change fields agree with latest and previous close", "inconsistent", fmt.Sprintf("change=%q change_percent=%q price=%q prev_close=%q", parseEastmoneyBoardString(raw, "f4"), parseEastmoneyBoardString(raw, "f3"), parseEastmoneyBoardString(raw, "f2"), parseEastmoneyBoardString(raw, "f18")), "东方财富指数行情涨跌额/涨跌幅与价格关系不一致")
				continue
			}
		}
		reasons := []string{}
		amount := parseEastmoneyBoardNumber(raw, "f6")
		amountUnit := "CNY"
		if amount != nil && *amount < 0 {
			amount = nil
			reasons = append(reasons, "provider_amount_negative_or_invalid")
		}
		if amount == nil {
			amountUnit = "unknown"
			reasons = append(reasons, "provider_amount_missing")
		}
		if amount == nil {
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "amount", "f6", "missing_or_invalid_value", "finite non-negative amount", "number", parseEastmoneyBoardString(raw, "f6"), "东方财富指数行情成交额缺失或非法")
		}
		quoteTime := validProviderSnapshotTime(parseEastmoneyTime(parseEastmoneyBoardString(raw, "f86")), providerNowUTC())
		quoteTimeSemantics := ""
		if quoteTime == nil {
			reasons = append(reasons, "provider_snapshot_timestamp_not_exposed")
			addEastmoneyDragonTigerIssue(ctx, &rowIndex, "provider_time", "f86", "missing_or_invalid_value", "valid provider snapshot timestamp", "string", parseEastmoneyBoardString(raw, "f86"), "东方财富指数行情源端快照时间缺失或非法")
		} else {
			quoteTimeSemantics = "provider_snapshot_time"
		}
		if len(reasons) > 0 {
			snapshot.QualityStatus = model.QualityDegraded
		}
		for _, reason := range reasons {
			snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, reason)
		}
		item := model.MarketIndexQuote{
			Symbol: definition.Symbol, Code: definition.Code, Name: name,
			LatestPrice: price, Change: change, ChangePercent: changePercent,
			Open: openPrice, High: high, Low: low, PrevClose: prevClose,
			Amount: amount, AmountUnit: amountUnit, QuoteTime: quoteTime, QuoteTimeSemantics: quoteTimeSemantics,
			Source: p.Name(), SourceVersion: snapshot.SourceVersion, FetchedAt: fetchedAt, QualityStatus: model.QualityValid, QualityReasons: reasons,
		}
		if len(reasons) > 0 {
			item.QualityStatus = model.QualityDegraded
		}
		snapshot.Items = append(snapshot.Items, item)
		seen[definition.Symbol] = true
	}
	if missing := len(eastmoneyCoreIndexDefinitions) - len(snapshot.Items); missing > 0 {
		snapshot.QualityStatus = model.QualityDegraded
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_core_index_rows_missing")
		addEastmoneyDragonTigerIssue(ctx, nil, "index_coverage", "Eastmoney core index allowlist", "allowlisted_index_unavailable", "all allowlisted core indices", "incomplete", strconv.Itoa(missing), "东方财富指数行情未形成全部白名单核心指数的可用记录")
	}
	if len(snapshot.Items) == 0 {
		return nil, errors.New("Eastmoney index quote rows failed index-code and price validation")
	}
	bySymbol := make(map[string]model.MarketIndexQuote, len(snapshot.Items))
	for _, item := range snapshot.Items {
		bySymbol[item.Symbol] = item
	}
	ordered := make([]model.MarketIndexQuote, 0, len(snapshot.Items))
	for _, index := range eastmoneyCoreIndexDefinitions {
		if item, ok := bySymbol[index.Symbol]; ok {
			ordered = append(ordered, item)
		}
	}
	snapshot.Items = ordered
	return snapshot, nil
}

const eastmoneyMarketUniverseFilter = "m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81+s:2048"
const eastmoneyMarketBreadthPageSize = 20000
const eastmoneyMarketBreadthMaxSecurities = 12000
const eastmoneyMarketTurnoverPageSize = 100
const eastmoneyMarketTurnoverWorkers = 4
const eastmoneyMarketTurnoverTimeout = 60 * time.Second

type eastmoneyMarketTurnoverItem struct {
	securityKey string
	amountCNY   float64
}

// fetchMarketTurnover 从东方财富证券列表接口分页汇总全市场成交额。
// 只有分页完整、证券唯一、金额字段有效且报价日期与广度报告日一致时才返回总额。
func (p *Eastmoney) fetchMarketTurnover(ctx context.Context, reportDate string) (float64, int, string) {
	fail := func(reason string) (float64, int, string) {
		return 0, 0, reason
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fail("market_amount_collection_cancelled")
	}
	if _, err := time.Parse("2006-01-02", reportDate); err != nil {
		return fail("market_amount_report_date_invalid")
	}

	location := providerMarketLocation()

	fetchPage := func(requestCtx context.Context, page, expectedTotal int) (int, []eastmoneyMarketTurnoverItem, string) {
		baseURL := strings.TrimSpace(p.stockListURL)
		if baseURL == "" {
			baseURL = defaultEastmoneySectorRankingURL
		}

		params := url.Values{
			"pn":     {strconv.Itoa(page)},
			"pz":     {strconv.Itoa(eastmoneyMarketTurnoverPageSize)},
			"po":     {"1"},
			"np":     {"1"},
			"fid":    {"f12"},
			"fs":     {eastmoneyMarketUniverseFilter},
			"fields": {"f12,f13,f6,f86"},
			"fltt":   {"2"},
			"invt":   {"2"},
			"ut":     {p.ut},
			"_":      {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
		}
		var payload struct {
			RC   *int `json:"rc"`
			Data *struct {
				Total int             `json:"total"`
				Diff  json.RawMessage `json:"diff"`
			} `json:"data"`
		}
		if err := p.getJSONWithRetry(requestCtx, baseURL, params, &payload, 6*time.Second); err != nil {
			if requestCtx.Err() != nil {
				return 0, nil, "market_amount_collection_cancelled"
			}
			return 0, nil, "market_amount_provider_request_failed"
		}
		if payload.RC != nil && *payload.RC != 0 {
			return 0, nil, "market_amount_provider_rejected_request"
		}
		if payload.Data == nil || payload.Data.Total <= 0 {
			return 0, nil, "market_amount_provider_total_missing"
		}

		total := payload.Data.Total
		if total > eastmoneyMarketBreadthMaxSecurities {
			return 0, nil, "market_amount_universe_exceeds_safety_limit"
		}
		if expectedTotal > 0 && total != expectedTotal {
			return 0, nil, "market_amount_provider_total_changed_during_pagination"
		}

		rows, err := decodeEastmoneyBoardRows(payload.Data.Diff)
		if err != nil {
			return 0, nil, "market_amount_provider_payload_invalid"
		}
		expectedRows := eastmoneyMarketTurnoverPageSize
		remaining := total - (page-1)*eastmoneyMarketTurnoverPageSize
		if remaining < expectedRows {
			expectedRows = remaining
		}
		if expectedRows <= 0 || len(rows) != expectedRows {
			return 0, nil, "market_amount_provider_pagination_incomplete"
		}

		items := make([]eastmoneyMarketTurnoverItem, 0, len(rows))
		for _, row := range rows {
			code := parseEastmoneyBoardString(row, "f12")
			market := parseEastmoneyBoardString(row, "f13")
			if len(code) != 6 || (market != "0" && market != "1") {
				return 0, nil, "market_amount_provider_security_identity_invalid"
			}
			for _, digit := range code {
				if digit < '0' || digit > '9' {
					return 0, nil, "market_amount_provider_security_identity_invalid"
				}
			}

			amount := parseEastmoneyBoardNumber(row, "f6")
			if amount == nil || *amount < 0 || !finiteNumber(*amount) {
				return 0, nil, "market_amount_provider_amount_invalid"
			}
			quoteTime := parseEastmoneyTime(parseEastmoneyBoardString(row, "f86"))
			if quoteTime == nil || quoteTime.In(location).Format("2006-01-02") != reportDate {
				return 0, nil, "market_amount_quote_date_mismatch"
			}

			items = append(items, eastmoneyMarketTurnoverItem{
				securityKey: market + "." + code,
				amountCNY:   *amount,
			})
		}
		return total, items, ""
	}

	total, firstPage, reason := fetchPage(ctx, 1, 0)
	if reason != "" {
		return fail(reason)
	}
	pageCount := (total + eastmoneyMarketTurnoverPageSize - 1) / eastmoneyMarketTurnoverPageSize
	if pageCount <= 0 || pageCount > eastmoneyStockSearchMaxPages {
		return fail("market_amount_provider_page_count_invalid")
	}

	pages := make([][]eastmoneyMarketTurnoverItem, pageCount)
	pages[0] = firstPage
	if pageCount > 1 {
		type pageResult struct {
			page   int
			items  []eastmoneyMarketTurnoverItem
			reason string
		}
		workCtx, cancel := context.WithCancel(ctx)
		jobs := make(chan int, pageCount-1)
		results := make(chan pageResult, pageCount-1)
		for page := 2; page <= pageCount; page++ {
			jobs <- page
		}
		close(jobs)

		workerCount := eastmoneyMarketTurnoverWorkers
		if workerCount > pageCount-1 {
			workerCount = pageCount - 1
		}
		var workers sync.WaitGroup
		var failureMu sync.Mutex
		firstFailureReason := ""
		workers.Add(workerCount)
		for worker := 0; worker < workerCount; worker++ {
			go func() {
				defer workers.Done()
				for page := range jobs {
					if workCtx.Err() != nil {
						results <- pageResult{page: page, reason: "market_amount_collection_cancelled"}
						continue
					}
					_, items, pageReason := fetchPage(workCtx, page, total)
					if pageReason != "" {
						failureMu.Lock()
						if firstFailureReason == "" {
							firstFailureReason = pageReason
						}
						failureMu.Unlock()
						cancel()
					}
					results <- pageResult{page: page, items: items, reason: pageReason}
				}
			}()
		}

		pageReasons := make([]string, pageCount)
		for i := 0; i < pageCount-1; i++ {
			result := <-results
			pageReasons[result.page-1] = result.reason
			if result.reason == "" {
				pages[result.page-1] = result.items
			}
		}
		workers.Wait()
		cancel()
		if firstFailureReason != "" {
			return fail(firstFailureReason)
		}
		for _, pageReason := range pageReasons {
			if pageReason != "" {
				return fail(pageReason)
			}
		}
	}

	seen := make(map[string]struct{}, total)
	var totalAmount float64
	for _, page := range pages {
		for _, item := range page {
			if _, exists := seen[item.securityKey]; exists {
				return fail("market_amount_provider_duplicate_security")
			}
			seen[item.securityKey] = struct{}{}
			totalAmount += item.amountCNY
			if !finiteNumber(totalAmount) {
				return fail("market_amount_provider_total_invalid")
			}
		}
	}
	if len(seen) != total {
		return fail("market_amount_provider_pagination_incomplete")
	}
	return totalAmount, len(seen), ""
}

func eastmoneyMarketStocksFallbackURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	if !strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/api/qt/clist/get") {
		return ""
	}
	switch strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) {
	case "push2.eastmoney.com", "82.push2.eastmoney.com":
		// 82.push2 is the bulk-query candidate; use the delay hostname only as fallback.
	default:
		return ""
	}
	port := u.Port()
	u.Host = "push2delay.eastmoney.com"
	if port != "" {
		u.Host += ":" + port
	}
	return u.String()
}

func (p *Eastmoney) FetchMarketBreadth(ctx context.Context) (*model.MarketBreadthSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	params := url.Values{
		"dpt": {"wz.ztzt"},
		"ut":  {p.ut},
		"_":   {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			QDate json.RawMessage              `json:"qdate"`
			Fenbu []map[string]json.RawMessage `json:"fenbu"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.marketBreadthURL, params, &payload, 8*time.Second); err != nil {
		return nil, fmt.Errorf("Eastmoney market-breadth distribution request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		return nil, fmt.Errorf("Eastmoney market-breadth distribution provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil || len(payload.Data.Fenbu) == 0 {
		return nil, errors.New("Eastmoney market-breadth distribution returned no fenbu buckets")
	}
	qdate := parseEastmoneyBoardString(map[string]json.RawMessage{"qdate": payload.Data.QDate}, "qdate")
	reportDate := ""
	if len(qdate) == 8 {
		if parsed, err := time.Parse("20060102", qdate); err == nil {
			reportDate = parsed.Format("2006-01-02")
		}
	}
	if reportDate == "" {
		return nil, errors.New("Eastmoney market-breadth distribution has an invalid or missing qdate")
	}

	snapshot := &model.MarketBreadthSnapshot{
		Market:             "cn_a_share",
		Source:             p.Name(),
		SourceVersion:      "eastmoney-push2ex-zdfenbu-v1",
		ProviderReportDate: reportDate,
		FetchedAt:          providerNowUTC(),
		QualityStatus:      model.QualityDegraded,
		QualityReasons: []string{
			"provider_snapshot_timestamp_not_exposed",
			"provider_distribution_population_not_verified_against_security_master",
		},
	}
	seenBuckets := make(map[int]struct{}, len(payload.Data.Fenbu))
	total := 0
	for rowIndex, bucket := range payload.Data.Fenbu {
		if len(bucket) != 1 {
			return nil, fmt.Errorf("Eastmoney market-breadth bucket %d must contain exactly one range/count pair", rowIndex)
		}
		for rawKey, rawCount := range bucket {
			key, err := strconv.Atoi(rawKey)
			if err != nil || key < -11 || key > 11 {
				return nil, fmt.Errorf("Eastmoney market-breadth bucket %d has invalid range key %q", rowIndex, rawKey)
			}
			if _, exists := seenBuckets[key]; exists {
				return nil, fmt.Errorf("Eastmoney market-breadth distribution contains duplicate range %d", key)
			}
			seenBuckets[key] = struct{}{}
			value := parseEastmoneyBoardNumber(map[string]json.RawMessage{"count": rawCount}, "count")
			if value == nil || *value < 0 || math.Trunc(*value) != *value || *value > float64(eastmoneyMarketBreadthMaxSecurities) {
				return nil, fmt.Errorf("Eastmoney market-breadth bucket %d has invalid count", key)
			}
			count := int(*value)
			total += count
			switch {
			case key > 0:
				snapshot.AdvancingCount += count
			case key < 0:
				snapshot.DecliningCount += count
			default:
				snapshot.UnchangedCount += count
			}
		}
	}
	if total <= 0 {
		return nil, errors.New("Eastmoney market-breadth distribution count is not positive")
	}
	if total > eastmoneyMarketBreadthMaxSecurities {
		return nil, fmt.Errorf("Eastmoney market-breadth distribution count %d exceeds safety cap %d", total, eastmoneyMarketBreadthMaxSecurities)
	}
	snapshot.TotalSecurities = total
	snapshot.CoveredSecurities = total
	snapshot.UnclassifiedCount = 0
	snapshot.AmountCoverageCount = 0
	snapshot.TotalAmountCNY = nil

	// 全市场金额需要分页遍历证券列表。限制额外耗时，失败时保留广度计数，不阻断主接口。
	turnoverCtx, cancelTurnover := context.WithTimeout(ctx, eastmoneyMarketTurnoverTimeout)
	totalAmount, amountCoverage, amountReason := p.fetchMarketTurnover(turnoverCtx, reportDate)
	cancelTurnover()
	if amountReason != "" {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, amountReason)
	} else if amountCoverage != snapshot.TotalSecurities {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "market_amount_security_count_mismatch")
	} else {
		snapshot.TotalAmountCNY = &totalAmount
		snapshot.AmountCoverageCount = amountCoverage
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "market_amount_quotes_collected_non_atomically")
	}

	// Limit-pool totals are separate upstream queries. Only attach them when the
	// provider report date matches the breadth snapshot date; missing values stay nil.
	upCount, upReason, err := p.fetchMarketBreadthLimitCount(ctx, "up", reportDate)
	if err != nil {
		return nil, err
	}
	snapshot.LimitUpCount = upCount
	if upReason != "" {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, upReason)
	}
	downCount, downReason, err := p.fetchMarketBreadthLimitCount(ctx, "down", reportDate)
	if err != nil {
		return nil, err
	}
	snapshot.LimitDownCount = downCount
	if downReason != "" {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, downReason)
	}
	return snapshot, nil
}

func (p *Eastmoney) fetchMarketBreadthLimitCount(ctx context.Context, poolType, reportDate string) (*int, string, error) {
	pool, err := p.FetchLimitPool(ctx, poolType, reportDate, 1)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", ctxErr
		}
		return nil, "market_breadth_limit_" + poolType + "_count_unavailable", nil
	}
	if pool == nil || pool.ProviderReportDate != reportDate {
		return nil, "market_breadth_limit_" + poolType + "_count_report_date_mismatch", nil
	}
	if !pool.HasData || pool.Total <= 0 {
		// A source's empty pool is not sufficient evidence of zero events.
		return nil, "market_breadth_limit_" + poolType + "_count_not_confirmed", nil
	}
	count := pool.Total
	return &count, "", nil
}

// FetchLimitPool 取回至多 limit 条涨跌停池条目。
//
// limit 的上限是 100，且取满即停；limit <= 0 表示默认 100，**不表示全量**。需要完整池
// （例如判断"某证券不在池内"）必须改用 FetchFullLimitPool。
func (p *Eastmoney) FetchLimitPool(ctx context.Context, poolType, tradeDate string, limit int) (*model.LimitPoolSnapshot, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		return nil, errors.New("limit-pool limit must not exceed 100")
	}
	return p.fetchLimitPool(ctx, poolType, tradeDate, limit)
}

// FetchFullLimitPool 取回该交易日该池的全部条目，不受 100 条限制。
//
// maxRows=0 表示不按条数截断，只受 eastmoneyFullLimitPoolMaxRows 安全上界约束。返回前
// 断言 len(Items) == Total：只要源端 tc 与实际取到的行数不一致就报错，绝不返回"部分但
// 自称完整"的快照——那会让未返回的证券被误判为未涨跌停。
func (p *Eastmoney) FetchFullLimitPool(ctx context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error) {
	return p.fetchLimitPool(ctx, poolType, tradeDate, 0)
}

// fetchLimitPool 是限额与全量共用的取数核心。maxRows<=0 表示全量（受安全上界约束）。
func (p *Eastmoney) fetchLimitPool(ctx context.Context, poolType, tradeDate string, maxRows int) (*model.LimitPoolSnapshot, error) {
	poolType = strings.ToLower(strings.TrimSpace(poolType))
	endpoints := map[string]string{"up": "getTopicZTPool", "down": "getTopicDTPool", "broken": "getTopicZBPool"}
	endpointPath, ok := endpoints[poolType]
	if !ok {
		return nil, fmt.Errorf("unsupported limit-pool type %q; want up, down or broken", poolType)
	}
	rawDate := strings.TrimSpace(tradeDate)
	date, err := time.Parse("2006-01-02", rawDate)
	if err != nil || date.Format("2006-01-02") != rawDate {
		return nil, fmt.Errorf("invalid limit-pool trade date %q: expected YYYY-MM-DD", tradeDate)
	}
	loc := providerMarketLocation()
	today := providerNowUTC().In(loc).Format("2006-01-02")
	if rawDate > today {
		return nil, fmt.Errorf("limit-pool trade date %s must not be in the future (China market date %s)", rawDate, today)
	}
	// pageSize 决定单页请求量：限额模式不超过 limit（历史行为），全量模式固定 30。
	pageSize := eastmoneyLimitPoolPageSize
	if maxRows > 0 && maxRows < pageSize {
		pageSize = maxRows
	}
	sortField := "fbt:asc"
	if poolType == "down" {
		// The DTPool endpoint has returned tc>0/pool=[] with fbt:asc; fund:asc returns its rows.
		sortField = "fund:asc"
	}
	requestPage := func(pageIndex int) (int, json.RawMessage, []map[string]json.RawMessage, error) {
		params := url.Values{
			"ut": {p.ut}, "dpt": {"wz.ztzt"}, "Pageindex": {strconv.Itoa(pageIndex)}, "pagesize": {strconv.Itoa(pageSize)},
			"sort": {sortField}, "date": {date.Format("20060102")},
			"_": {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
		}
		var payload struct {
			RC   *int `json:"rc"`
			Data *struct {
				Total int                          `json:"tc"`
				QDate json.RawMessage              `json:"qdate"`
				Pool  []map[string]json.RawMessage `json:"pool"`
			} `json:"data"`
		}
		if err := p.getJSONWithRetry(ctx, p.limitPoolBaseURL+"/"+endpointPath, params, &payload, 6*time.Second); err != nil {
			return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d request: %w", poolType, pageIndex, err)
		}
		if payload.RC != nil && *payload.RC != 0 {
			return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool provider error rc=%d on page %d", poolType, *payload.RC, pageIndex)
		}
		if payload.Data == nil {
			return 0, nil, nil, fmt.Errorf("Eastmoney limit-pool page %d has no data object", pageIndex)
		}
		if payload.Data.Total > 0 && len(payload.Data.Pool) == 0 {
			// push2ex can briefly report a non-empty total while omitting all pool rows (full=0).
			// Retry this semantic partial response once; never reinterpret tc>0 with no rows as an empty pool.
			firstTotal := payload.Data.Total
			timer := time.NewTimer(350 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return 0, nil, nil, ctx.Err()
			case <-timer.C:
			}
			payload.RC, payload.Data = nil, nil
			if retryErr := p.getJSONWithRetry(ctx, p.limitPoolBaseURL+"/"+endpointPath, params, &payload, 6*time.Second); retryErr != nil {
				return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d partial response (tc=%d, pool empty); retry failed: %w", poolType, pageIndex, firstTotal, retryErr)
			}
			if payload.RC != nil && *payload.RC != 0 {
				return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool provider error after partial-response retry rc=%d", poolType, *payload.RC)
			}
			if payload.Data == nil {
				return 0, nil, nil, fmt.Errorf("Eastmoney limit-pool page %d retry returned no data object", pageIndex)
			}
			if payload.Data.Total > 0 && len(payload.Data.Pool) == 0 {
				return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d total/pool mismatch after retry (tc=%d, first tc=%d, pool empty)", poolType, pageIndex, payload.Data.Total, firstTotal)
			}
		}
		if payload.Data.Total < 0 {
			return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d returned negative total %d", poolType, pageIndex, payload.Data.Total)
		}
		if len(payload.Data.Pool) > pageSize {
			return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d returned %d rows above requested page size %d", poolType, pageIndex, len(payload.Data.Pool), pageSize)
		}
		// Validate raw rows against the source total before caller-limit truncation.
		// Trimming extra rows could otherwise hide a contradictory tc/pool response.
		expectedRows := payload.Data.Total - pageIndex*pageSize
		if expectedRows < 0 {
			expectedRows = 0
		}
		if expectedRows > pageSize {
			expectedRows = pageSize
		}
		if len(payload.Data.Pool) != expectedRows {
			return 0, nil, nil, fmt.Errorf("Eastmoney %s limit-pool page %d coverage mismatch: received %d rows, expected %d for source total %d", poolType, pageIndex, len(payload.Data.Pool), expectedRows, payload.Data.Total)
		}
		return payload.Data.Total, payload.Data.QDate, payload.Data.Pool, nil
	}

	var sourceTotal int
	var sourceQDate json.RawMessage
	sourceRowsReturned := 0
	// 全量模式不预分配上限容量，避免为安全上界一次性分配 6000 个 map 头。
	initialCapacity := maxRows
	if initialCapacity <= 0 {
		initialCapacity = eastmoneyLimitPoolPageSize * 4
	}
	poolRows := make([]map[string]json.RawMessage, 0, initialCapacity)
	// maxPages 沿用既有的宽松安全界；全量模式按安全上界推导，避免行数多时提前中止。
	maxPages := 100
	if maxRows <= 0 {
		maxPages = eastmoneyFullLimitPoolMaxRows/eastmoneyLimitPoolPageSize + 2
	}
	for pageIndex := 0; pageIndex < maxPages; pageIndex++ {
		total, qdate, rows, requestErr := requestPage(pageIndex)
		if requestErr != nil {
			return nil, requestErr
		}
		sourceRowsReturned += len(rows)
		if pageIndex == 0 {
			sourceTotal, sourceQDate = total, qdate
			if total == 0 && len(rows) == 0 {
				break
			}
			// 全量模式下超界即 fail-closed：不朝一个不可信的总数翻页。
			if maxRows <= 0 && total > eastmoneyFullLimitPoolMaxRows {
				return nil, fmt.Errorf("Eastmoney %s limit-pool total %d exceeds full-fetch safety bound %d", poolType, total, eastmoneyFullLimitPoolMaxRows)
			}
		} else {
			if total != sourceTotal {
				return nil, fmt.Errorf("Eastmoney %s limit-pool total changed across pages: first=%d page_%d=%d", poolType, sourceTotal, pageIndex, total)
			}
			if !bytes.Equal(bytes.TrimSpace(qdate), bytes.TrimSpace(sourceQDate)) {
				return nil, fmt.Errorf("Eastmoney %s limit-pool report date changed across pages", poolType)
			}
		}
		if total < 0 {
			return nil, fmt.Errorf("Eastmoney %s limit-pool returned negative total %d", poolType, total)
		}
		take := len(rows)
		if maxRows > 0 {
			if remaining := maxRows - len(poolRows); remaining < take {
				take = remaining
			}
		}
		if take > 0 {
			poolRows = append(poolRows, rows[:take]...)
		}
		targetRows := sourceTotal
		if maxRows > 0 && targetRows > maxRows {
			targetRows = maxRows
		}
		if sourceTotal == 0 || len(poolRows) >= targetRows {
			break
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("Eastmoney %s limit-pool coverage ended at %d rows before target %d (source total %d)", poolType, len(poolRows), targetRows, sourceTotal)
		}
		if pageIndex == maxPages-1 {
			return nil, fmt.Errorf("Eastmoney %s limit-pool exceeded pagination safety limit", poolType)
		}
	}
	fetchedAt, requestedDate := providerNowUTC(), date.Format("2006-01-02")
	snapshot := &model.LimitPoolSnapshot{
		PoolType: poolType, TradeDate: requestedDate, ProviderReportDate: normalizeEastmoneyCompactDate(strings.Trim(strings.TrimSpace(string(sourceQDate)), `"`)),
		Total: sourceTotal, ProviderReturned: sourceRowsReturned,
		HasData: sourceTotal > 0 && len(poolRows) > 0,
		Items:   make([]model.LimitPoolItem, 0, len(poolRows)), Source: p.Name(),
		SourceVersion: "eastmoney-push2ex-limit-pool-v1", FetchedAt: fetchedAt, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed", "requested_trade_date_is_authoritative"},
	}
	if sourceTotal > len(poolRows) {
		snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_total_exceeds_returned_rows")
	}
	if sourceTotal == 0 && len(poolRows) == 0 {
		snapshot.QualityStatus = model.QualityUnknown
		snapshot.QualityReasons = []string{"provider_returned_empty_pool_cannot_distinguish_zero_events_from_unavailable_date"}
		return snapshot, nil
	}
	if sourceTotal <= 0 || len(poolRows) == 0 {
		return nil, errors.New("Eastmoney limit-pool total/pool mismatch")
	}
	if maxRows > 0 && len(poolRows) > maxRows {
		return nil, fmt.Errorf("Eastmoney limit-pool returned %d rows above requested limit %d", len(poolRows), maxRows)
	}
	if maxRows <= 0 && len(poolRows) != sourceTotal {
		// 全量模式必须自洽：宁可报错，也不能把"部分但自称完整"的快照交给调用方。
		return nil, fmt.Errorf("Eastmoney %s limit-pool full-fetch coverage mismatch: %d rows for source total %d", poolType, len(poolRows), sourceTotal)
	}
	seen := make(map[string]struct{}, len(poolRows))
	for index, raw := range poolRows {
		code, name, market := parseEastmoneyBoardString(raw, "c"), parseEastmoneyBoardString(raw, "n"), parseEastmoneyBoardString(raw, "m")
		change := parseEastmoneyBoardNumber(raw, "zdp")
		if code == "" || name == "" || (market != "0" && market != "1") || change == nil {
			return nil, fmt.Errorf("Eastmoney limit-pool row %d failed code/name/market/change validation", index)
		}
		suffix := ".SZ"
		if market == "1" {
			suffix = ".SH"
		}
		if strings.HasPrefix(code, "8") || strings.HasPrefix(code, "4") || strings.HasPrefix(code, "920") {
			suffix = ".BJ"
		}
		symbol := code + suffix
		if !isTushareAShareSymbol(symbol) {
			return nil, fmt.Errorf("Eastmoney limit-pool row %d is not a supported ordinary A-share security: %s", index, symbol)
		}
		if _, exists := seen[symbol]; exists {
			return nil, fmt.Errorf("Eastmoney limit-pool contains duplicate symbol %s", symbol)
		}
		seen[symbol] = struct{}{}
		firstTouchRaw, lastTouchRaw := parseEastmoneyBoardString(raw, "fbt"), parseEastmoneyBoardString(raw, "lbt")
		firstTouch, lastTouch := parseEastmoneyLimitTime(firstTouchRaw), parseEastmoneyLimitTime(lastTouchRaw)
		itemQualityReasons := []string{"provider_snapshot_timestamp_not_exposed"}
		for _, touchTime := range []struct{ raw, parsed string }{
			{raw: firstTouchRaw, parsed: firstTouch},
			{raw: lastTouchRaw, parsed: lastTouch},
		} {
			if strings.TrimSpace(touchTime.raw) != "" && touchTime.parsed == "" {
				itemQualityReasons = appendUniqueEastmoneyReason(itemQualityReasons, "provider_limit_pool_touch_time_invalid")
				snapshot.QualityReasons = appendUniqueEastmoneyReason(snapshot.QualityReasons, "provider_limit_pool_touch_time_invalid")
			}
		}
		snapshot.Items = append(snapshot.Items, model.LimitPoolItem{
			Symbol: symbol, Code: code, Name: name, ChangePercent: change,
			FirstTouchTime: firstTouch, LastTouchTime: lastTouch,
			ConsecutiveBoards: parseEastmoneyBoardInteger(raw, "lbc"), BrokenCount: parseEastmoneyBoardInteger(raw, "zbc"),
			Industry: parseEastmoneyBoardString(raw, "hybk"), Source: p.Name(), SourceVersion: snapshot.SourceVersion,
			FetchedAt: fetchedAt, QualityStatus: model.QualityDegraded, QualityReasons: itemQualityReasons,
		})
	}
	return snapshot, nil
}

func parseEastmoneyLimitTime(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 6 {
		return ""
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return ""
		}
	}
	value = strings.Repeat("0", 6-len(value)) + value
	hour, hourErr := strconv.Atoi(value[:2])
	minute, minuteErr := strconv.Atoi(value[2:4])
	second, secondErr := strconv.Atoi(value[4:])
	if hourErr != nil || minuteErr != nil || secondErr != nil || hour > 23 || minute > 59 || second > 59 {
		return ""
	}
	return value[:2] + ":" + value[2:4] + ":" + value[4:]
}

func normalizeEastmoneyCompactDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) != 8 {
		return ""
	}
	if parsed, err := time.Parse("20060102", value); err == nil {
		return parsed.Format("2006-01-02")
	}
	return ""
}

func addEastmoneyDailyBarParseIssue(ctx context.Context, rowIndex int, symbol, tradeDate, field, providerField, code, expected, actualType, preview string, severity validation.Severity, message string) {
	report := validation.NewReport(12)
	issue := validation.FieldIssue{
		Stage: validation.StageParse, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		ActualPreview: quoteIssuePreview(preview), Severity: severity,
		Message: message, Symbol: symbol, TradeDate: tradeDate,
	}
	if rowIndex >= 0 {
		issue.RowIndex = &rowIndex
	}
	report.Add(issue)
	validation.AddContextReport(ctx, report)
}
