package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// 同花顺板块排名的合成口径：
// 1. 从 index_catalog 取行业(industry)/概念(cn_concept)板块代码；
// 2. 优先用指数批量快照一次取全部板块涨跌幅/成交额；
// 3. 快照不可用（空结果或 HTTP 失败）时回退逐板块日线，取最新一根 bar；
// 4. 按 sort_by/direction 排序，返回 degraded 快照（源端不暴露榜单快照时间）。
//
// 严格边界：amount 单位为 provider_defined，不声明为 CNY；不编造领先股、
// 上涨/下跌家数、5 日涨幅等快照接口未提供的字段。

const (
	hithinkSectorRankingVersion = "hithink-sector-catalog-snapshot-v1"
	hithinkSectorBatchSize      = 100
	hithinkSectorMaxLimit       = 100
)

type hithinkSectorRow struct {
	code         string
	name         string
	change       *float64
	changePct    *float64
	amount       *float64
	latestPrice  *float64
	reportDate   string
	providerTime *time.Time
}

func (p *Hithink) FetchSectorRankings(ctx context.Context, category string, limit int) (*model.SectorRankingSnapshot, error) {
	return p.FetchSectorRankingsDirection(ctx, category, "up", limit)
}

func (p *Hithink) FetchSectorRankingsDirection(ctx context.Context, category, direction string, limit int) (*model.SectorRankingSnapshot, error) {
	return p.FetchSectorRankingsByMetric(ctx, category, "change_percent", direction, limit)
}

func (p *Hithink) FetchSectorRankingsByMetric(ctx context.Context, rawCategory, rawSortBy, rawDirection string, limit int) (*model.SectorRankingSnapshot, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("同花顺 HTTP client 未配置")
	}
	if p.apiKey == "" {
		return nil, errors.New("同花顺板块排名需要配置 MARKET_DATA_HITHINK_API_KEY")
	}
	category := strings.ToLower(strings.TrimSpace(rawCategory))
	tag, ok := hithinkSectorCategoryTag(category)
	if !ok {
		return nil, fmt.Errorf("unsupported sector category %q; want industry or concept", rawCategory)
	}
	sortBy := strings.ToLower(strings.TrimSpace(rawSortBy))
	if sortBy == "" {
		sortBy = "change_percent"
	}
	switch sortBy {
	case "change_percent", "amount":
	default:
		return nil, fmt.Errorf("unsupported sector ranking sort_by %q; want change_percent or amount", rawSortBy)
	}
	direction := strings.ToLower(strings.TrimSpace(rawDirection))
	if direction == "" {
		direction = "up"
	}
	if direction != "up" && direction != "down" {
		return nil, fmt.Errorf("unsupported sector ranking direction %q; want up or down", rawDirection)
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > hithinkSectorMaxLimit {
		return nil, fmt.Errorf("sector ranking limit must not exceed %d", hithinkSectorMaxLimit)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	catalog, err := p.FetchIndexCatalog(ctx, tag)
	if err != nil {
		return nil, fmt.Errorf("同花顺板块目录请求失败: %w", err)
	}
	if catalog == nil || len(catalog.Items) == 0 {
		return nil, errors.New("同花顺板块目录为空")
	}

	rows := make([]hithinkSectorRow, 0, len(catalog.Items))
	names := make(map[string]string, len(catalog.Items))
	seen := make(map[string]struct{}, len(catalog.Items))
	codes := make([]string, 0, len(catalog.Items))
	for _, item := range catalog.Items {
		symbol, symbolErr := hithinkIndexSymbol(item.Symbol)
		if symbolErr != nil {
			continue
		}
		if _, duplicate := seen[symbol]; duplicate {
			continue
		}
		seen[symbol] = struct{}{}
		names[symbol] = strings.TrimSpace(item.Name)
		codes = append(codes, symbol)
		rows = append(rows, hithinkSectorRow{code: symbol, name: names[symbol]})
	}
	if len(rows) == 0 {
		return nil, errors.New("同花顺板块目录没有有效的 .TI 代码")
	}

	snapshotRows, fromSnapshot, snapshotErr := p.fetchSectorSnapshotRows(ctx, codes, names)
	if snapshotErr != nil || len(snapshotRows) == 0 {
		snapshotRows, fromSnapshot = p.fetchSectorDailyRows(ctx, codes, names)
	}
	if len(snapshotRows) == 0 {
		if snapshotErr != nil {
			return nil, fmt.Errorf("同花顺板块快照与日线回退均未取到数据: %w", snapshotErr)
		}
		return nil, errors.New("同花顺板块快照与日线回退均未取到数据")
	}

	sort.SliceStable(snapshotRows, func(i, j int) bool {
		left := hithinkSectorSortValue(snapshotRows[i], sortBy)
		right := hithinkSectorSortValue(snapshotRows[j], sortBy)
		if left == nil && right == nil {
			return snapshotRows[i].code < snapshotRows[j].code
		}
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		if *left == *right {
			return snapshotRows[i].code < snapshotRows[j].code
		}
		if direction == "down" {
			return *left < *right
		}
		return *left > *right
	})
	if len(snapshotRows) > limit {
		snapshotRows = snapshotRows[:limit]
	}

	fetchedAt := providerNowUTC()
	quality := model.QualityDegraded
	reasons := []string{"provider_sector_ranking_synthesized_from_catalog"}
	if !fromSnapshot {
		reasons = append(reasons, "provider_sector_snapshot_unavailable_used_daily_bars")
	}
	reasons = append(reasons, "provider_sector_amount_unit_not_verified_as_cny")
	reportDate := ""
	if len(snapshotRows) > 0 {
		reportDate = snapshotRows[0].reportDate
	}

	snapshot := &model.SectorRankingSnapshot{
		Category: category, Direction: direction, SortBy: sortBy,
		Total: len(rows), ProviderReturned: len(snapshotRows),
		ExcludedRows:      len(rows) - len(snapshotRows),
		TotalIsLowerBound: false, ProviderReportDate: reportDate,
		Source: p.Name(), SourceVersion: hithinkSectorRankingVersion,
		FetchedAt: fetchedAt, QualityStatus: quality, QualityReasons: reasons,
		Items: make([]model.SectorRanking, 0, len(snapshotRows)),
	}
	for rank, row := range snapshotRows {
		item := model.SectorRanking{
			Rank: rank + 1, Code: row.code, Name: row.name, Category: category,
			LatestPrice: row.latestPrice, Change: row.change, ChangePercent: row.changePct,
			Amount: row.amount, AmountUnit: "provider_defined",
			Source: p.Name(), ProviderReportDate: row.reportDate,
			SourceVersion: hithinkSectorRankingVersion, FetchedAt: fetchedAt,
			QualityStatus:  model.QualityDegraded,
			QualityReasons: []string{"provider_sector_amount_unit_not_verified_as_cny"},
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	return snapshot, nil
}

func hithinkSectorCategoryTag(category string) (string, bool) {
	switch category {
	case "industry":
		return "industry", true
	case "concept":
		return "cn_concept", true
	default:
		return "", false
	}
}

func hithinkSectorSortValue(row hithinkSectorRow, sortBy string) *float64 {
	switch sortBy {
	case "amount":
		return row.amount
	default:
		return row.changePct
	}
}

// fetchSectorSnapshotRows 通过指数批量快照接口取全部板块的涨跌幅/成交额。
// 快照不支持板块代码时可能返回空结果，由调用方回退日线。
func (p *Hithink) fetchSectorSnapshotRows(ctx context.Context, codes []string, names map[string]string) ([]hithinkSectorRow, bool, error) {
	rows := make([]hithinkSectorRow, 0, len(codes))
	for start := 0; start < len(codes); start += hithinkSectorBatchSize {
		end := start + hithinkSectorBatchSize
		if end > len(codes) {
			end = len(codes)
		}
		batch := codes[start:end]
		query := urlValuesThsCodes(batch)
		raw, err := p.get(ctx, "/api/a-share-index/prices/snapshot", query)
		if err != nil {
			return nil, false, fmt.Errorf("同花顺板块批量快照请求失败: %w", err)
		}
		var data struct {
			Timestamp *int64 `json:"timestamp"`
			Item      []struct {
				THSCode     string   `json:"thscode"`
				Name        string   `json:"name"`
				LastPrice   *float64 `json:"last_price"`
				PriceChange *float64 `json:"price_change"`
				ChangeRatio *float64 `json:"price_change_ratio_pct"`
				Turnover    *float64 `json:"turnover"`
			} `json:"item"`
		}
		if err := json.Unmarshal(hithinkResponseDataRaw(raw), &data); err != nil {
			return nil, false, fmt.Errorf("解析同花顺板块批量快照失败: %w", err)
		}
		for _, item := range data.Item {
			code := strings.ToUpper(strings.TrimSpace(item.THSCode))
			if _, allowed := names[code]; !allowed {
				continue
			}
			row := hithinkSectorRow{code: code, name: names[code], latestPrice: item.LastPrice, change: item.PriceChange, changePct: item.ChangeRatio, amount: item.Turnover}
			if row.amount != nil && !hithinkNonNegativeFinite(*row.amount) {
				row.amount = nil
			}
			rows = append(rows, row)
		}
	}
	return rows, true, nil
}

// fetchSectorDailyRows 逐板块取最新日线，用于快照接口不支持板块代码时的回退。
func (p *Hithink) fetchSectorDailyRows(ctx context.Context, codes []string, names map[string]string) ([]hithinkSectorRow, bool) {
	loc := providerMarketLocation()
	today := providerNowUTC().In(loc).Format("2006-01-02")
	// 至少有前收才能推导涨跌幅；7 天窗口覆盖周末与节假日。
	startDate := providerNowUTC().In(loc).AddDate(0, 0, -7).Format("2006-01-02")
	rows := make([]hithinkSectorRow, 0, len(codes))
	for _, code := range codes {
		snapshot, err := p.FetchIndexDailyBars(ctx, code, startDate, today)
		if err != nil || snapshot == nil || len(snapshot.Items) == 0 {
			continue
		}
		latest := snapshot.Items[len(snapshot.Items)-1]
		row := hithinkSectorRow{
			code: code, name: names[code], changePct: latest.ChangePercent,
			amount: latest.Amount, reportDate: latest.TradeDate,
			providerTime: latest.ProviderTime,
		}
		price := latest.Close
		row.latestPrice = &price
		rows = append(rows, row)
	}
	return rows, false
}

// hithinkResponseDataRaw 复用 hithinkResponseData，但避免在错误时返回 nil 导致 json.Unmarshal(nil) 混淆。
func hithinkResponseDataRaw(raw []byte) []byte {
	data, err := hithinkResponseData(raw)
	if err != nil {
		return []byte("null")
	}
	return data
}

// urlValuesThsCodes 构造 thscodes 查询参数。
func urlValuesThsCodes(codes []string) url.Values {
	query := url.Values{}
	query.Set("thscodes", strings.Join(codes, ","))
	return query
}
