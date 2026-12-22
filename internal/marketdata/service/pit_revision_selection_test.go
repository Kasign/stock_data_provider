package service

import (
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

// TestPreferPITSourceRevisionPrioritizesBusinessTimeWithinSource 验证同一来源的修订顺序
// 只按业务时间判断；不同来源之间则按质量和业务时间进行来源偏好比较。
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

// TestSamePITSourceRevisionPriority 验证两个版本是否具有相同优先级。
// 返回 true 表示调用方无法仅凭这些字段区分先后，需要继续按歧义处理。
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

// makePITSelectionTestBars 构造属于同一来源版本的完整日线组，供来源选择测试复用。
func makePITSelectionTestBars(t *testing.T, source string, count int, newest string, quality model.QualityStatus) []model.DailyBar {
	// 生成同一 Provider、同一版本、同一复权口径的日线，模拟一个可独立比较的来源组。
	// 测试重点是来源选择规则，不在这里验证交易日历，所以日期按自然日倒推即可。
	t.Helper()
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
			Source:          source, SourceVersion: "provider-v1",
			NormalizationVer: normalize.Version,
			QualityStatus:    quality,
		})
	}
	return bars
}

// TestCoherentStoredSeriesPrefersCompleteCoverageThenNewest 验证来源选择先判断覆盖是否达标。
// 最新但只有两根的来源不能挤掉满足历史窗口的来源。
func TestCoherentStoredSeriesPrefersCompleteCoverageThenNewest(t *testing.T) {
	newerButShort := makePITSelectionTestBars(t, "provider-a", 2, "2026-12-21", model.QualityValid)
	olderButComplete := makePITSelectionTestBars(t, "provider-b", 61, "2026-12-19", model.QualityValid)
	got, detail := coherentStoredSeriesWithMinimum(append(newerButShort, olderButComplete...), model.AdjustmentNone, 40)
	if detail != "" {
		t.Fatalf("coherentStoredSeries() 返回错误: %s", detail)
	}
	if len(got) != 61 || got[0].Source != "provider-b" {
		t.Fatalf("应选择达标的 provider-b 61 根历史序列，实际 source=%q bars=%d", pitSelectionTestSource(got), len(got))
	}
}

// TestCoherentStoredSeriesUsesRecencyAmongCompleteGroups 验证两个来源都满足最低根数时，
// 应优先使用更新的完整序列，而不是机械选择数量最多但明显陈旧的来源。
func TestCoherentStoredSeriesUsesRecencyAmongCompleteGroups(t *testing.T) {
	olderMoreBars := makePITSelectionTestBars(t, "provider-a", 61, "2026-12-19", model.QualityValid)
	newerEnoughBars := makePITSelectionTestBars(t, "provider-b", 55, "2026-12-21", model.QualityValid)
	got, detail := coherentStoredSeriesWithMinimum(append(olderMoreBars, newerEnoughBars...), model.AdjustmentNone, 40)
	if detail != "" {
		t.Fatalf("coherentStoredSeries() 返回错误: %s", detail)
	}
	if len(got) != 55 || pitSelectionTestSource(got) != "provider-b" {
		t.Fatalf("应选择更新且覆盖达标的 provider-b，实际 source=%q bars=%d", pitSelectionTestSource(got), len(got))
	}
}

// TestCoherentStoredSeriesUsesBestCoverageWhenNoGroupMeetsThreshold 验证所有来源都不达标时，
// 仍选择历史根数最多的一组，交由后续覆盖率门禁明确降级，而不是选一个更短的来源。
func TestCoherentStoredSeriesUsesBestCoverageWhenNoGroupMeetsThreshold(t *testing.T) {
	moreHistory := makePITSelectionTestBars(t, "provider-a", 30, "2026-12-19", model.QualityValid)
	newerButShorter := makePITSelectionTestBars(t, "provider-b", 20, "2026-12-21", model.QualityValid)
	got, detail := coherentStoredSeriesWithMinimum(append(moreHistory, newerButShorter...), model.AdjustmentNone, 40)
	if detail != "" {
		t.Fatalf("coherentStoredSeries() 返回错误: %s", detail)
	}
	if len(got) != 30 || pitSelectionTestSource(got) != "provider-a" {
		t.Fatalf("应选择覆盖更好的 provider-a，实际 source=%q bars=%d", pitSelectionTestSource(got), len(got))
	}
}

// TestCoherentStoredSeriesUsesAverageQualityAsTieBreaker 验证最新交易日相同后比较平均质量，
// 不让数据根数对质量总分造成偏置。
func TestCoherentStoredSeriesUsesAverageQualityAsTieBreaker(t *testing.T) {
	valid := makePITSelectionTestBars(t, "provider-a", 10, "2026-12-21", model.QualityValid)
	degraded := makePITSelectionTestBars(t, "provider-b", 10, "2026-12-21", model.QualityDegraded)
	got, detail := coherentStoredSeriesWithMinimum(append(valid, degraded...), model.AdjustmentNone, 5)
	if detail != "" {
		t.Fatalf("coherentStoredSeries() 返回错误: %s", detail)
	}
	if pitSelectionTestSource(got) != "provider-a" {
		t.Fatalf("应选择质量更好的 provider-a，实际 source=%q", pitSelectionTestSource(got))
	}
}

// pitSelectionTestSource 读取测试结果中第一根日线的来源；空结果返回空字符串，便于断言。
func pitSelectionTestSource(bars []model.DailyBar) string {
	if len(bars) == 0 {
		return ""
	}
	return bars[0].Source
}
