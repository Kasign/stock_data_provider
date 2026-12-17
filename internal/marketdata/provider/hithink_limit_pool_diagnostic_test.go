package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
