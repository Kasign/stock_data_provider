package service

import (
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestPreferPITSourceRevisionPrioritizesBusinessTimeWithinSource(t *testing.T) {
	earlier := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	tests := []struct {
		name            string
		candidateSource string
		candidateAt     time.Time
		candidateScore  int
		currentSource   string
		currentAt       time.Time
		currentScore    int
		want            bool
	}{
		{name: "same source newer degraded revision wins", candidateSource: "provider-a", candidateAt: later, candidateScore: 1, currentSource: "provider-a", currentAt: earlier, currentScore: 2, want: true},
		{name: "same source older valid revision does not win", candidateSource: "provider-a", candidateAt: earlier, candidateScore: 2, currentSource: "provider-a", currentAt: later, currentScore: 1, want: false},
		{name: "different source quality remains a provider preference", candidateSource: "provider-b", candidateAt: earlier, candidateScore: 2, currentSource: "provider-a", currentAt: later, currentScore: 1, want: true},
		{name: "different source equal quality prefers newer business time", candidateSource: "provider-b", candidateAt: later, candidateScore: 1, currentSource: "provider-a", currentAt: earlier, currentScore: 1, want: true},
		{name: "same source equal time remains ambiguous for caller", candidateSource: "provider-a", candidateAt: earlier, candidateScore: 2, currentSource: "provider-a", currentAt: earlier, currentScore: 2, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := preferPITSourceRevision(test.candidateSource, test.candidateAt, test.candidateScore, test.currentSource, test.currentAt, test.currentScore)
			if got != test.want {
				t.Fatalf("preferPITSourceRevision() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestSamePITSourceRevisionPriority(t *testing.T) {
	at := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	tests := []struct {
		name             string
		sourceA, sourceB string
		timeA, timeB     time.Time
		scoreA, scoreB   int
		want             bool
	}{
		{name: "same source same business time", sourceA: "tushare", sourceB: "tushare", timeA: at, timeB: at, scoreA: 1, scoreB: 2, want: true},
		{name: "different source equal priority", sourceA: "baostock", sourceB: "tushare", timeA: at, timeB: at, scoreA: 1, scoreB: 1, want: true},
		{name: "different source quality differs", sourceA: "baostock", sourceB: "tushare", timeA: at, timeB: at, scoreA: 2, scoreB: 1, want: false},
		{name: "different source time differs", sourceA: "baostock", sourceB: "tushare", timeA: at, timeB: at.Add(time.Second), scoreA: 1, scoreB: 1, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := samePITSourceRevisionPriority(test.sourceA, test.timeA, test.scoreA, test.sourceB, test.timeB, test.scoreB); got != test.want {
				t.Fatalf("samePITSourceRevisionPriority()=%v want %v", got, test.want)
			}
		})
	}
}


// TestCoherentStoredSeriesPrefersHistoricalCoverageBeforeLatestTradeDate
// 验证最新日期只有少量数据的来源，不能挤掉历史覆盖更完整的来源。
func TestCoherentStoredSeriesPrefersHistoricalCoverageBeforeLatestTradeDate(t *testing.T) {
	makeBars := func(source string, count int, newest string) []model.DailyBar {
		latest, err := time.Parse("2006-01-02", newest)
		if err != nil {
			t.Fatalf("解析测试交易日期失败: %v", err)
		}
		bars := make([]model.DailyBar, 0, count)
		for index := 0; index < count; index++ {
			tradeDate := latest.AddDate(0, 0, -index).Format("2006-01-02")
			bars = append(bars, model.DailyBar{
				Symbol: "600519.SH", TradeDate: tradeDate, Period: "1d",
				AdjustmentBasis: model.AdjustmentNone,
				Source: source, SourceVersion: "provider-v1",
				NormalizationVer: "daily-bars-v2",
				QualityStatus: model.QualityValid,
			})
		}
		return bars
	}

	// A 来源更新到 12 月 21 日，但只有两根；B 来源稍旧，却有完整的 61 根历史。
	newerButShort := makeBars("provider-a", 2, "2026-12-21")
	olderButComplete := makeBars("provider-b", 61, "2026-12-19")
	candidates := append(newerButShort, olderButComplete...)

	got, detail := coherentStoredSeries(candidates, model.AdjustmentNone)
	if detail != "" {
		t.Fatalf("coherentStoredSeries() 返回错误: %s", detail)
	}
	if len(got) != 61 {
		t.Fatalf("应优先选择历史覆盖更完整的来源，实际返回 %d 根", len(got))
	}
	if got[0].Source != "provider-b" {
		t.Fatalf("应选择 provider-b，实际选择 %q", got[0].Source)
	}
}
