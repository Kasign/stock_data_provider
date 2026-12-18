package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func TestHithinkLimitPoolReportsDuplicateSymbol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/limit-up-pool" {
			t.Errorf("unexpected request path %q", r.URL.Path)
		}
		now := time.Now().UTC().UnixMilli()
		row := map[string]any{
			"thscode": "600519.SH", "ticker": "600519", "name": "贵州茅台",
			"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"timestamp":  now,
				"pagination": map[string]any{"total": 2, "page": 1, "size": 2},
				"item":       []map[string]any{row, row},
			},
		})
	}))
	defer server.Close()

	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	got, err := p.FetchLimitPool(ctx, "up", time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), 10)
	if err != nil {
		t.Fatalf("FetchLimitPool: %v", err)
	}
	if len(got.Items) != 1 || !containsHithinkReason(got.QualityReasons, "duplicate_limit_pool_symbol_dropped") {
		t.Fatalf("unexpected duplicate exclusion: items=%d reasons=%v", len(got.Items), got.QualityReasons)
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Code != "duplicate_identity" || issues[0].RowIndex == nil || *issues[0].RowIndex != 1 {
		t.Fatalf("unexpected Reporter issues: %+v", issues)
	}
}

func TestHithinkLimitPoolReportsMissingSnapshotTimestamp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"pagination": map[string]any{"total": 0, "page": 1, "size": 10},
				"item":       []any{},
			},
		})
	}))
	defer server.Close()

	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	got, err := p.FetchLimitPool(ctx, "up", time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), 10)
	if err != nil {
		t.Fatalf("FetchLimitPool: %v", err)
	}
	if !containsHithinkReason(got.QualityReasons, "provider_data_ready_timestamp_missing_or_invalid") {
		t.Fatalf("missing snapshot timestamp reason: %v", got.QualityReasons)
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Field != "provider_time" || issues[0].ProviderField != "timestamp" ||
		issues[0].Code != "missing_or_invalid_value" || issues[0].RowIndex != nil {
		t.Fatalf("unexpected snapshot-level Reporter issue: %+v", issues)
	}
}

func TestHithinkDragonTigerReportsMissingSnapshotTimestamp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"trade_date": time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), "stock_count": 0, "stock_items": []any{}},
		})
	}))
	defer server.Close()

	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	got, err := p.FetchDragonTiger(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("FetchDragonTiger: %v", err)
	}
	if !containsHithinkReason(got.QualityReasons, "provider_snapshot_timestamp_missing_or_invalid") {
		t.Fatalf("missing snapshot timestamp reason: %v", got.QualityReasons)
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Field != "provider_time" || issues[0].ProviderField != "timestamp" ||
		issues[0].Code != "missing_or_invalid_value" || issues[0].RowIndex != nil {
		t.Fatalf("unexpected snapshot-level Reporter issue: %+v", issues)
	}
}

func TestHithinkLimitPoolReportsPaginationMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"timestamp":  time.Now().UTC().UnixMilli(),
				"pagination": map[string]any{"total": 0, "page": 1, "size": 10},
				"item":       []any{map[string]any{"thscode": "600519.SH"}},
			},
		})
	}))
	defer server.Close()
	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	if _, err := p.FetchLimitPool(ctx, "up", time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), 10); err == nil {
		t.Fatal("expected pagination mismatch error")
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Field != "pagination" || issues[0].Code != "count_inconsistent" || issues[0].RowIndex != nil {
		t.Fatalf("unexpected pagination Reporter issue: %+v", issues)
	}
}

func TestHithinkDragonTigerReportsStockCountMismatch(t *testing.T) {
	tradeDate := time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"trade_date": tradeDate, "stock_count": 2, "stock_items": []any{},
		}})
	}))
	defer server.Close()
	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	if _, err := p.FetchDragonTiger(ctx, tradeDate, 1, 20); err == nil {
		t.Fatal("expected stock_count mismatch error")
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Field != "row_count" || issues[0].Code != "count_inconsistent" || issues[0].RowIndex != nil {
		t.Fatalf("unexpected stock-count Reporter issue: %+v", issues)
	}
}

func TestHithinkLimitPoolReportsPositiveTotalWithEmptyPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"timestamp":  time.Now().UTC().UnixMilli(),
				"pagination": map[string]any{"total": 1, "page": 1, "size": 10},
				"item":       []any{},
			},
		})
	}))
	defer server.Close()

	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	if _, err := p.FetchLimitPool(ctx, "up", time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), 10); err == nil {
		t.Fatal("expected a positive provider total with an empty page to be rejected")
	}
	issues := reporter.Snapshot().Issues
	if len(issues) != 1 || issues[0].Field != "pagination" || issues[0].ProviderField != "pagination.total/item" ||
		issues[0].Code != "page_rows_missing" || issues[0].RowIndex != nil {
		t.Fatalf("unexpected empty-page Reporter issue: %+v", issues)
	}
}

func TestHithinkFetchFullLimitPoolReadsAllPagesWithStableBusinessTime(t *testing.T) {
	loc := providerMarketLocation()
	tradeDate := time.Now().In(loc).Format("2006-01-02")
	timestamp := providerNowUTC().Add(-time.Minute).UnixMilli()
	requestedPages := make(map[int]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			t.Errorf("invalid page query: %v", err)
			http.Error(w, "invalid page", http.StatusBadRequest)
			return
		}
		requestedPages[page]++
		if r.URL.Query().Get("size") != "100" {
			t.Errorf("unexpected page size %q", r.URL.Query().Get("size"))
		}
		start, count := 0, 100
		if page == 2 {
			start, count = 100, 1
		} else if page != 1 {
			t.Errorf("unexpected page %d", page)
			http.Error(w, "unexpected page", http.StatusBadRequest)
			return
		}
		items := make([]map[string]any, 0, count)
		for index := start; index < start+count; index++ {
			code := fmt.Sprintf("600%03d", index)
			items = append(items, map[string]any{
				"thscode": code + ".SH", "ticker": code, "name": fmt.Sprintf("测试证券%d", index),
				"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"timestamp":  timestamp,
				"pagination": map[string]any{"total": 101, "pages": 2, "page": page, "size": 100},
				"item":       items,
			},
		})
	}))
	defer server.Close()

	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	got, err := p.FetchFullLimitPool(context.Background(), "up", tradeDate)
	if err != nil {
		t.Fatalf("FetchFullLimitPool: %v", err)
	}
	if got.Total != 101 || got.ProviderReturned != 101 || len(got.Items) != 101 || !got.HasData {
		t.Fatalf("full pool is incomplete: total=%d returned=%d items=%d has_data=%v", got.Total, got.ProviderReturned, len(got.Items), got.HasData)
	}
	if got.ProviderTimestamp == nil || got.ProviderTimestamp.UnixMilli() != timestamp || got.ProviderReportDate != tradeDate {
		t.Fatalf("provider business time was not preserved: timestamp=%v report_date=%s", got.ProviderTimestamp, got.ProviderReportDate)
	}
	if requestedPages[1] != 1 || requestedPages[2] != 1 || len(requestedPages) != 2 {
		t.Fatalf("expected exactly two page requests, got %+v", requestedPages)
	}
}

func TestHithinkFetchFullLimitPoolRejectsTimestampChangeAcrossPages(t *testing.T) {
	loc := providerMarketLocation()
	tradeDate := time.Now().In(loc).Format("2006-01-02")
	firstTimestamp := providerNowUTC().Add(-2 * time.Minute).UnixMilli()
	requestedPages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			t.Errorf("invalid page query: %v", err)
			http.Error(w, "invalid page", http.StatusBadRequest)
			return
		}
		requestedPages++
		timestamp := firstTimestamp
		if page == 2 {
			timestamp = firstTimestamp + 30_000
		}
		start, count := 0, 100
		if page == 2 {
			start, count = 100, 1
		}
		items := make([]map[string]any, 0, count)
		for index := start; index < start+count; index++ {
			code := fmt.Sprintf("600%03d", index)
			items = append(items, map[string]any{
				"thscode": code + ".SH", "ticker": code, "name": fmt.Sprintf("测试证券%d", index),
				"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"timestamp":  timestamp,
				"pagination": map[string]any{"total": 101, "pages": 2, "page": page, "size": 100},
				"item":       items,
			},
		})
	}))
	defer server.Close()

	p := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
	if _, err := p.FetchFullLimitPool(context.Background(), "up", tradeDate); err == nil {
		t.Fatal("expected full-pool read to reject pages with different source data-ready timestamps")
	}
	if requestedPages != 2 {
		t.Fatalf("expected both pages to be requested before detecting the timestamp conflict, got %d", requestedPages)
	}
}

func TestHithinkFetchFullLimitPoolRejectsCrossPagePaginationAnomalies(t *testing.T) {
	tests := []struct {
		name       string
		secondPage string
		wantErr    string
	}{
		{name: "page count changes", secondPage: "page_count", wantErr: "分页总页数在读取期间发生变化"},
		{name: "duplicate symbol across pages", secondPage: "duplicate", wantErr: "跨页出现重复证券"},
		{name: "total changes", secondPage: "total", wantErr: "第 2 页与首页来源版本不一致"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tradeDate := time.Now().In(providerMarketLocation()).Format("2006-01-02")
			timestamp := providerNowUTC().Add(-time.Minute).UnixMilli()
			requestedPages := make(map[int]int)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page, err := strconv.Atoi(r.URL.Query().Get("page"))
				if err != nil {
					t.Errorf("invalid page query: %v", err)
					http.Error(w, "invalid page", http.StatusBadRequest)
					return
				}
				requestedPages[page]++
				items := make([]map[string]any, 0, 100)
				if page == 1 {
					for index := 0; index < 100; index++ {
						code := fmt.Sprintf("600%03d", index)
						items = append(items, map[string]any{
							"thscode": code + ".SH", "ticker": code, "name": fmt.Sprintf("测试证券%d", index),
							"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
						})
					}
				} else if page == 2 {
					switch test.secondPage {
					case "duplicate":
						items = append(items, map[string]any{
							"thscode": "600000.SH", "ticker": "600000", "name": "重复证券",
							"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
						})
					case "total":
						items = append(items, map[string]any{
							"thscode": "600100.SH", "ticker": "600100", "name": "测试证券100",
							"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
						})
					case "page_count":
						items = append(items, map[string]any{
							"thscode": "600100.SH", "ticker": "600100", "name": "测试证券100",
							"price_change_ratio_pct": 10.0, "limit_up_time": "09:30:00",
						})
					}
				} else {
					t.Errorf("unexpected page %d", page)
					http.Error(w, "unexpected page", http.StatusBadRequest)
					return
				}
				pages := 2
				if page == 2 && test.secondPage == "page_count" {
					pages = 3
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"timestamp":  timestamp,
						"pagination": map[string]any{"total": map[bool]int{true: 100, false: 101}[page == 2 && test.secondPage == "total"], "pages": pages, "page": page, "size": 100},
						"item":       items,
					},
				})
			}))
			defer server.Close()

			provider := NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
			_, err := provider.FetchFullLimitPool(context.Background(), "up", tradeDate)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
			}
			if requestedPages[1] != 1 || requestedPages[2] != 1 || len(requestedPages) != 2 {
				t.Fatalf("expected exactly pages 1 and 2, got %+v", requestedPages)
			}
		})
	}
}
