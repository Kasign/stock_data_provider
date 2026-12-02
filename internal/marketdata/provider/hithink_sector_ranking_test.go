package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// hithinkSectorFake 提供指数目录 + 指数批量快照 + 指数日线三个端点。
// mode 控制快照端点行为：ok 返回全部板块，empty 返回空、http_error 返回 500。
type hithinkSectorFake struct {
	t             *testing.T
	mode          string
	snapshotHit   int
	dailyHit      int
	catalogTag    string
	snapshotCodes []string
}

func (f *hithinkSectorFake) handler(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-api-key") != "unit-test-key" {
		http.Error(w, "missing key", http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/api/a-share-index/catalog/ths-index-list":
		f.catalogTag = r.URL.Query().Get("tag")
		writeHithinkEnvelope(f.t, w, map[string]any{
			"timestamp": time.Now().UnixMilli(),
			"item": []map[string]any{
				{"thscode": "881101.TI", "name": "行业A"},
				{"thscode": "881102.TI", "name": "行业B"},
				{"thscode": "881103.TI", "name": "行业C"},
			},
		})
	case "/api/a-share-index/prices/snapshot":
		f.snapshotHit++
		if f.mode == "http_error" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		codes := strings.Split(r.URL.Query().Get("thscodes"), ",")
		f.snapshotCodes = codes
		items := []map[string]any{}
		if f.mode != "empty" {
			for idx, code := range codes {
				pct := float64(5 - idx) // 5,4,3 ...
				items = append(items, map[string]any{
					"thscode": code, "name": "",
					"last_price": 100.0 + pct, "price_change": pct,
					"price_change_ratio_pct": pct, "turnover": 5000000.0 - float64(idx)*1000000,
				})
			}
		}
		writeHithinkEnvelope(f.t, w, map[string]any{"timestamp": time.Now().UnixMilli(), "item": items})
	case "/api/a-share-index/prices/historical":
		f.dailyHit++
		code := r.URL.Query().Get("thscode")
		pct := map[string]float64{"881101.TI": 3.0, "881102.TI": 5.0, "881103.TI": 1.0}[code]
		now := time.Now()
		prevMS := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -2).UnixMilli()
		dayMS := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).UnixMilli()
		baseClose := 100.0
		lastClose := baseClose * (1 + pct/100)
		writeHithinkEnvelope(f.t, w, map[string]any{
			"timestamp": now.UnixMilli(),
			"item": []map[string]any{
				{"date_ms": prevMS, "open_price": 99.0, "high_price": 101.0, "low_price": 98.0, "close_price": baseClose, "volume": 1000, "turnover": 2000000.0},
				{"date_ms": dayMS, "open_price": 100.0, "high_price": 105.0, "low_price": 99.0, "close_price": lastClose, "volume": 1000, "turnover": 2000000.0 + pct},
			},
		})
	default:
		http.NotFound(w, r)
	}
}

func writeHithinkEnvelope(t *testing.T, w http.ResponseWriter, data any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func newHithinkSectorTestProvider(t *testing.T, fake *hithinkSectorFake) *Hithink {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(server.Close)
	return NewHithinkConfigured(2*time.Second, server.URL, "unit-test-key")
}

func TestHithinkSectorRankingUsesBatchSnapshotForIndustry(t *testing.T) {
	fake := &hithinkSectorFake{t: t, mode: "ok"}
	p := newHithinkSectorTestProvider(t, fake)
	snap, err := p.FetchSectorRankingsByMetric(context.Background(), "industry", "change_percent", "up", 2)
	if err != nil {
		t.Fatalf("FetchSectorRankingsByMetric: %v", err)
	}
	if fake.catalogTag != "industry" {
		t.Fatalf("catalog tag = %q, want industry", fake.catalogTag)
	}
	if fake.snapshotHit != 1 || fake.dailyHit != 0 {
		t.Fatalf("snapshotHit=%d dailyHit=%d, want 1/0", fake.snapshotHit, fake.dailyHit)
	}
	if len(fake.snapshotCodes) != 3 || fake.snapshotCodes[0] != "881101.TI" {
		t.Fatalf("snapshot thscodes = %v, want all 3 .TI codes", fake.snapshotCodes)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(snap.Items))
	}
	if snap.Items[0].Code != "881101.TI" || snap.Items[0].Rank != 1 {
		t.Fatalf("top item = %+v, want 881101.TI rank 1", snap.Items[0])
	}
	if snap.Category != "industry" || snap.Direction != "up" || snap.SortBy != "change_percent" {
		t.Fatalf("snapshot meta = %s/%s/%s", snap.Category, snap.Direction, snap.SortBy)
	}
}

func TestHithinkSectorRankingFallsBackToDailyBars(t *testing.T) {
	for _, mode := range []string{"empty", "http_error"} {
		t.Run(mode, func(t *testing.T) {
			fake := &hithinkSectorFake{t: t, mode: mode}
			p := newHithinkSectorTestProvider(t, fake)
			snap, err := p.FetchSectorRankings(context.Background(), "industry", 10)
			if err != nil {
				t.Fatalf("FetchSectorRankings: %v", err)
			}
			if fake.dailyHit != 3 {
				t.Fatalf("dailyHit = %d, want 3", fake.dailyHit)
			}
			if len(snap.Items) != 3 {
				t.Fatalf("items = %d, want 3", len(snap.Items))
			}
			// 日线回退路径按涨跌幅降序：881102(5) > 881101(3) > 881103(1)
			if snap.Items[0].Code != "881102.TI" {
				t.Fatalf("top = %s, want 881102.TI", snap.Items[0].Code)
			}
			if snap.QualityStatus != model.QualityDegraded {
				t.Fatalf("quality = %s, want degraded", snap.QualityStatus)
			}
		})
	}
}

func TestHithinkSectorRankingDownDirectionAndAmountSort(t *testing.T) {
	fake := &hithinkSectorFake{t: t, mode: "ok"}
	p := newHithinkSectorTestProvider(t, fake)
	down, err := p.FetchSectorRankingsByMetric(context.Background(), "concept", "change_percent", "down", 10)
	if err != nil {
		t.Fatalf("down: %v", err)
	}
	if fake.catalogTag != "cn_concept" {
		t.Fatalf("concept catalog tag = %q, want cn_concept", fake.catalogTag)
	}
	if down.Items[0].Code != "881103.TI" {
		t.Fatalf("down top = %s, want lowest pct 881103.TI", down.Items[0].Code)
	}
	if down.Direction != "down" {
		t.Fatalf("direction = %q", down.Direction)
	}

	fake2 := &hithinkSectorFake{t: t, mode: "ok"}
	p2 := newHithinkSectorTestProvider(t, fake2)
	byAmt, err := p2.FetchSectorRankingsByMetric(context.Background(), "industry", "amount", "up", 10)
	if err != nil {
		t.Fatalf("amount: %v", err)
	}
	if byAmt.SortBy != "amount" || byAmt.Items[0].Code != "881101.TI" {
		t.Fatalf("amount sort = %s / %+v", byAmt.SortBy, byAmt.Items[0])
	}
	// 展示 amount 来自 turnover 且标注 provider_defined，不冒充 CNY
	if byAmt.Items[0].AmountUnit != "provider_defined" || byAmt.Items[0].Amount == nil {
		t.Fatalf("amount unit=%q value=%v", byAmt.Items[0].AmountUnit, byAmt.Items[0].Amount)
	}
}

func TestHithinkSectorRankingRejectsInvalidInputs(t *testing.T) {
	fake := &hithinkSectorFake{t: t, mode: "ok"}
	p := newHithinkSectorTestProvider(t, fake)
	cases := []struct {
		category, sortBy, direction string
		limit                       int
	}{
		{"region", "change_percent", "up", 10},
		{"industry", "volume", "up", 10},
		{"industry", "change_percent", "sideways", 10},
		{"industry", "change_percent", "up", 101},
	}
	for _, tc := range cases {
		_, err := p.FetchSectorRankingsByMetric(context.Background(), tc.category, tc.sortBy, tc.direction, tc.limit)
		if err == nil {
			t.Errorf("want error for %+v", tc)
		}
	}
	if fake.snapshotHit != 0 && fake.catalogTag != "" {
		t.Fatalf("invalid input triggered upstream calls: snapshotHit=%d tag=%q", fake.snapshotHit, fake.catalogTag)
	}
}

func TestHithinkSectorRankingRejectsChange5D(t *testing.T) {
	// 同花顺板块批量快照不提供 5 日涨幅，日线回退也没有合成 5 日口径，
	// 因此明确拒绝，避免编造 ChangePercent5D 字段。
	fake := &hithinkSectorFake{t: t, mode: "ok"}
	p := newHithinkSectorTestProvider(t, fake)
	if _, err := p.FetchSectorRankingsByMetric(context.Background(), "industry", "change_5d", "up", 10); err == nil {
		t.Fatal("want change_5d to be rejected")
	}
	if fake.snapshotHit != 0 {
		t.Fatalf("snapshot called %d times for rejected sortBy", fake.snapshotHit)
	}
}

// 编译期契约断言：确保 Hithink 同时满足基础/指标/方向三个板块排名接口。
var (
	_ SectorRankingProvider            = (*Hithink)(nil)
	_ MetricSectorRankingProvider      = (*Hithink)(nil)
	_ DirectionalSectorRankingProvider = (*Hithink)(nil)
)
