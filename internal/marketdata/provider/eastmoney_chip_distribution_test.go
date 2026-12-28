package provider

import (
	"math"
	"testing"
)

func TestCalculateEastmoneyChipMetricsReturnsHistogramAndWeightedAverage(t *testing.T) {
	rows := []eastmoneyChipKline{
		{date: "2026-12-25", open: 10, close: 10, high: 10, low: 10, turnoverRate: 50},
		{date: "2026-12-26", open: 20, close: 20, high: 20, low: 20, turnoverRate: 50},
	}
	metrics, err := calculateEastmoneyChipMetrics(rows)
	if err != nil {
		t.Fatalf("calculateEastmoneyChipMetrics() error = %v", err)
	}
	if math.Abs(metrics.averageCost-16.6666666667) > 0.01 {
		t.Fatalf("averageCost should be weighted mean, got %.6f", metrics.averageCost)
	}
	if math.Abs(metrics.medianCost-20) > 0.01 {
		t.Fatalf("medianCost should retain the 50%% cumulative cost point, got %.6f", metrics.medianCost)
	}
	if len(metrics.distribution) != 150 {
		t.Fatalf("the two occupied endpoints should retain the inner empty price buckets, got %d", len(metrics.distribution))
	}
	totalShare := 0.0
	nonZeroBuckets := 0
	for index, bucket := range metrics.distribution {
		if bucket.Price <= 0 || bucket.Share < 0 || (index > 0 && bucket.Price <= metrics.distribution[index-1].Price) {
			t.Fatalf("invalid histogram bucket order/value: %+v", metrics.distribution)
		}
		if bucket.Share > 0 {
			nonZeroBuckets++
		}
		totalShare += bucket.Share
	}
	if nonZeroBuckets != 2 {
		t.Fatalf("expected two occupied price buckets, got %d", nonZeroBuckets)
	}
	if math.Abs(totalShare-1) > 1e-8 {
		t.Fatalf("histogram share should sum to 1, got %.12f", totalShare)
	}
}

func TestCalculateEastmoneyChipMetricsNormalizesEachTradingDayTurnover(t *testing.T) {
	rows := []eastmoneyChipKline{
		{date: "2026-12-25", open: 15, close: 15, high: 20, low: 10, turnoverRate: 10},
		{date: "2026-12-26", open: 10, close: 10, high: 10, low: 10, turnoverRate: 10},
	}
	metrics, err := calculateEastmoneyChipMetrics(rows)
	if err != nil {
		t.Fatalf("calculateEastmoneyChipMetrics() error = %v", err)
	}
	if len(metrics.distribution) == 0 || metrics.distribution[0].Price != 10 {
		t.Fatalf("expected the flat-price turnover to occupy the lowest price bucket: %+v", metrics.distribution)
	}
	// 两个交易日换手率相同，第二天的平盘 K 线也应贡献相同的新增筹码质量。
	// 第一日筹码经第二日 10% 换手后剩 9%，第二日新增 10%，故低价桶占比约为 10/19。
	want := 10.0 / 19.0
	if math.Abs(metrics.distribution[0].Share-want) > 0.02 {
		t.Fatalf("daily turnover must be normalized independently of candle range: low-price share=%.6f want≈%.6f", metrics.distribution[0].Share, want)
	}
}

func TestCalculateEastmoneyChipMetricsKeepsNarrowCandleTurnover(t *testing.T) {
	rows := []eastmoneyChipKline{
		{date: "2026-12-25", open: 15, close: 15, high: 20, low: 10, turnoverRate: 10},
		{date: "2026-12-26", open: 10.015, close: 10.015, high: 10.02, low: 10.01, turnoverRate: 10},
	}
	metrics, err := calculateEastmoneyChipMetrics(rows)
	if err != nil {
		t.Fatalf("a candle narrower than histogram resolution must still contribute turnover: %v", err)
	}
	totalShare := 0.0
	for _, bucket := range metrics.distribution {
		totalShare += bucket.Share
	}
	if math.Abs(totalShare-1) > 1e-8 {
		t.Fatalf("narrow candle histogram share should remain normalized, got %.12f", totalShare)
	}
}

func TestCalculateEastmoneyChipMetricsTrimsEmptyOuterBuckets(t *testing.T) {
	rows := []eastmoneyChipKline{
		{date: "2026-12-26", open: 10, close: 10, high: 10, low: 10, turnoverRate: 50},
	}
	metrics, err := calculateEastmoneyChipMetrics(rows)
	if err != nil {
		t.Fatalf("calculateEastmoneyChipMetrics() error = %v", err)
	}
	if len(metrics.distribution) != 1 {
		t.Fatalf("flat-price sample should not expose 149 empty buckets, got %d", len(metrics.distribution))
	}
	if metrics.distribution[0].Price != 10 || math.Abs(metrics.distribution[0].Share-1) > 1e-8 {
		t.Fatalf("unexpected compact histogram: %+v", metrics.distribution)
	}
}
