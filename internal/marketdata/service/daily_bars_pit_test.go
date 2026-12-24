package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestCollapseDailyBarRevisionsAllowsDuplicateCollectionButRejectsConflictingBusinessValues(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	base := model.DailyBar{
		Symbol: "600519.SH", TradeDate: "2026-12-11", Period: "1d",
		Open: 100, High: 110, Low: 90, Close: 105,
		AdjustmentBasis: model.AdjustmentNone, Source: "tushare", SourceVersion: "adapter-v1",
		FetchedAt: fetchedAt, NormalizedAt: fetchedAt, SystemObservedAt: &fetchedAt,
		VolumeUnit: "shares", AmountUnit: "CNY", QualityStatus: model.QualityValid,
		NormalizationVer: "daily-bars-v2",
		ExactValues:      &model.DailyBarExactValues{Open: "100", High: "110", Low: "90", Close: "105"},
	}
	duplicate := base
	duplicate.SourceVersion = "adapter-v2"
	duplicate.FetchedAt = fetchedAt.Add(time.Hour)
	duplicate.NormalizedAt = duplicate.FetchedAt
	duplicate.SystemObservedAt = &duplicate.FetchedAt
	duplicate.RecordedAt = &duplicate.FetchedAt
	got, ambiguous := collapseDailyBarRevisions([]model.DailyBar{base, duplicate})
	if len(ambiguous) != 0 || len(got) != 1 {
		t.Fatalf("identical duplicate collection should collapse: got=%d ambiguous=%v", len(got), ambiguous)
	}
	if !got[0].FetchedAt.Equal(duplicate.FetchedAt) {
		t.Fatalf("collapsed audit record should retain the newest collection time: got %s want %s", got[0].FetchedAt, duplicate.FetchedAt)
	}
	invalidQuality := duplicate
	invalidQuality.QualityStatus = model.QualityInvalid
	got, ambiguous = collapseDailyBarRevisions([]model.DailyBar{base, invalidQuality})
	if len(ambiguous) != 0 || len(got) != 1 || got[0].QualityStatus != model.QualityInvalid {
		t.Fatalf("invalid quality must not be upgraded during duplicate collapse: got=%+v ambiguous=%v", got, ambiguous)
	}

	conflict := duplicate
	conflict.Close = 106
	conflict.ExactValues = &model.DailyBarExactValues{Open: "100", High: "110", Low: "90", Close: "106"}
	got, ambiguous = collapseDailyBarRevisions([]model.DailyBar{base, conflict})
	if ambiguous["tushare"] != 1 || len(got) != 0 {
		t.Fatalf("conflicting business revisions with the same source time must be excluded: got=%d ambiguous=%v", len(got), ambiguous)
	}

	// 抓取时间较晚也不能证明业务内容修订顺序；冲突版本必须保持歧义。
	laterConflict := conflict
	laterConflict.FetchedAt = fetchedAt.Add(2 * time.Hour)
	got, ambiguous = collapseDailyBarRevisions([]model.DailyBar{base, laterConflict})
	if ambiguous["tushare"] != 1 || len(got) != 0 {
		t.Fatalf("later collection time must not resolve conflicting business revisions: got=%d ambiguous=%v", len(got), ambiguous)
	}

	otherSource := base
	otherSource.Source = "baostock"
	got, ambiguous = collapseDailyBarRevisions([]model.DailyBar{base, otherSource})
	if len(ambiguous) != 0 || len(got) != 2 {
		t.Fatalf("different providers are independent source series: got=%d ambiguous=%v", len(got), ambiguous)
	}
}

func TestDailyBarsAsOfRequiresRevisionStorage(t *testing.T) {
	svc := &DataService{defaultBars: 200, maxBars: 2000}
	asOf := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	_, _, err := svc.DailyBarsAsOf(context.Background(), "600519.SH", "2026-10-01", "2026-10-28", 100, model.AdjustmentNone, asOf)
	if !errors.Is(err, ErrDailyBarsAsOfUnavailable) {
		t.Fatalf("expected explicit PIT-storage-unavailable error, got %v", err)
	}
}

func TestDailyBarsAsOfClampsFutureEndDateToResearchCutoff(t *testing.T) {
	svc := &DataService{defaultBars: 200, maxBars: 2000}
	asOf := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	_, _, err := svc.DailyBarsAsOf(context.Background(), "600519.SH", "2026-10-01", "2026-12-30", 100, model.AdjustmentNone, asOf)
	if !errors.Is(err, ErrDailyBarsAsOfUnavailable) {
		t.Fatalf("a wider request window must be clamped before PIT storage lookup, got %v", err)
	}
}

func TestDailyBarsAsOfDoesNotCompareDatabaseCutoffWithApplicationClock(t *testing.T) {
	svc := &DataService{defaultBars: 200, maxBars: 2000}
	// PIT 截止时间由 Run 创建时的数据库时钟冻结；Data 不应再用应用时钟重复比较。
	// 此处无存储，因此有效的非零截止时间最终应得到“PIT 存储不可用”，而不是时钟校验错误。
	_, _, err := svc.DailyBarsAsOf(context.Background(), "600519.SH", "", "", 100, model.AdjustmentNone, time.Now().UTC().Add(time.Hour))
	if !errors.Is(err, ErrDailyBarsAsOfUnavailable) {
		t.Fatalf("valid cutoff must proceed to storage lookup without application-clock comparison, got %v", err)
	}
}

func TestDailyBarsAsOfRejectsInvalidDateBoundsBeforeStorageLookup(t *testing.T) {
	svc := &DataService{defaultBars: 200, maxBars: 2000}
	asOf := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name, start, end string
	}{
		{name: "invalid start date", start: "2026-10-2", end: "2026-10-28"},
		{name: "invalid end date", start: "2026-10-01", end: "2026-10-2"},
		{name: "reversed date range", start: "2026-10-29", end: "2026-10-28"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.DailyBarsAsOf(context.Background(), "600519.SH", tc.start, tc.end, 100, model.AdjustmentNone, asOf)
			if err == nil || errors.Is(err, ErrDailyBarsAsOfUnavailable) {
				t.Fatalf("invalid date bounds must fail before storage lookup, got %v", err)
			}
		})
	}
}

func TestRebuildAdjustedDailyBarsUsesAsOfFactorReferenceAndProvenance(t *testing.T) {
	observed := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	bars := []model.DailyBar{
		{Symbol: "600519.SH", TradeDate: "2026-09-29", Open: 100, High: 110, Low: 90, Close: 100, Source: "factor-provider", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone},
		{Symbol: "600519.SH", TradeDate: "2026-09-30", Open: 110, High: 120, Low: 100, Close: 110, Source: "factor-provider", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone},
	}
	factors := []model.AdjustmentFactor{{Symbol: "600519.SH", TradeDate: "2026-09-29", Factor: 2, Basis: model.AdjustmentFactorShared, Source: "factor-provider", SourceVersion: "v1", FetchedAt: observed, SystemObservedAt: &observed, AvailableAt: &observed, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2026-09-30", Factor: 4, Basis: model.AdjustmentFactorShared, Source: "factor-provider", SourceVersion: "v1", FetchedAt: observed, SystemObservedAt: &observed, AvailableAt: &observed, QualityStatus: model.QualityValid}}
	got, err := rebuildAdjustedDailyBars(bars, factors, model.AdjustmentForward, "2026-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Close != 50 || got[1].Close != 110 || got[0].AdjustmentRefDate != "2026-09-30" {
		t.Fatalf("unexpected qfq values: %+v", got)
	}
	if got[0].AdjustmentFactorSource != "factor-provider" || got[0].AdjustmentFactorSourceVersion != "v1" || got[0].AdjustmentFactorSystemObservedAt == nil {
		t.Fatalf("factor provenance missing: %+v", got[0])
	}
	back, err := rebuildAdjustedDailyBars(bars, factors, model.AdjustmentBackward, "2026-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if back[0].Close != 200 || back[1].Close != 440 {
		t.Fatalf("unexpected hfq values: %+v", back)
	}
	if back[0].AdjustmentRefDate != "" || back[1].AdjustmentRefDate != "" {
		t.Fatalf("cumulative-factor backward adjustment must not claim a request-end reference date: %+v", back)
	}
}

func TestRebuildAdjustedDailyBarsRejectsUnprovenFactor(t *testing.T) {
	observed := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	bars := []model.DailyBar{{Symbol: "600519.SH", TradeDate: "2026-09-29", Open: 10, High: 11, Low: 9, Close: 10, Source: "p", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone}}
	factors := []model.AdjustmentFactor{{Symbol: "600519.SH", TradeDate: "2026-09-29", Factor: 2, Source: "p", SourceVersion: "v1", FetchedAt: observed, SystemObservedAt: &observed, QualityStatus: model.QualityValid}}
	if _, err := rebuildAdjustedDailyBars(bars, factors, model.AdjustmentForward, "2026-09-29"); err == nil {
		t.Fatal("factor without available_at must be rejected")
	}
}

func TestRebuildAdjustedDailyBarsPropagatesDegradedFactorQuality(t *testing.T) {
	observed := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	bars := []model.DailyBar{
		{Symbol: "600519.SH", TradeDate: "2026-09-29", Open: 100, High: 110, Low: 90, Close: 100, Source: "factor-provider", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2026-09-30", Open: 110, High: 120, Low: 100, Close: 110, Source: "factor-provider", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
	}
	factors := []model.AdjustmentFactor{
		{Symbol: "600519.SH", TradeDate: "2026-09-29", Factor: 2, Basis: model.AdjustmentFactorShared, Source: "factor-provider", SourceVersion: "v1", FetchedAt: observed, SystemObservedAt: &observed, AvailableAt: &observed, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2026-09-30", Factor: 4, Basis: model.AdjustmentFactorShared, Source: "factor-provider", SourceVersion: "v1", FetchedAt: observed, SystemObservedAt: &observed, AvailableAt: &observed, QualityStatus: model.QualityDegraded, QualityReasons: []string{"factor_revision_incomplete"}},
	}
	got, err := rebuildAdjustedDailyBars(bars, factors, model.AdjustmentForward, "2026-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].QualityStatus != model.QualityDegraded || !dailyBarsPITContainsQualityReason(got[0].QualityReasons, "adjustment_factor_reference_quality_degraded") || !dailyBarsPITContainsQualityReason(got[0].QualityReasons, "adjustment_factor_reference:factor_revision_incomplete") {
		t.Fatalf("reference-factor quality was not propagated to every qfq bar: %+v", got[0])
	}
	if got[1].QualityStatus != model.QualityDegraded || !dailyBarsPITContainsQualityReason(got[1].QualityReasons, "adjustment_factor_bar_quality_degraded") {
		t.Fatalf("bar-factor quality was not propagated: %+v", got[1])
	}
}

func dailyBarsPITContainsQualityReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func TestRebuildAdjustedDailyBarsCurrentAcceptsObservedBaoStockFactorWithoutAvailableAt(t *testing.T) {
	observed := time.Date(2025, 7, 8, 8, 0, 0, 0, time.UTC)
	bars := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-07-07",
		Open: 10, High: 11, Low: 9, Close: 10,
		Source: "baostock", SourceVersion: "baostock-public-tcp-v1", AdjustmentBasis: model.AdjustmentNone,
		QualityStatus: model.QualityValid,
	}}
	factors := []model.AdjustmentFactor{{
		Symbol: "600036.SH", TradeDate: "2025-07-07", Factor: 2,
		Basis: model.AdjustmentFactorForward, Source: "baostock", SourceVersion: "baostock-public-tcp-v1",
		FetchedAt: observed.Add(-time.Minute), AvailableAt: nil, SystemObservedAt: &observed,
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_available_at_not_exposed_by_query_adjust_factor"},
	}}

	got, err := rebuildAdjustedDailyBarsCurrent(bars, factors, model.AdjustmentForward, "2025-07-07")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Close != 20 || got[0].AdjustmentFactorSource != "baostock" {
		t.Fatalf("unexpected current rebuild result: %+v", got[0])
	}
	if got[0].QualityStatus != model.QualityDegraded ||
		!dailyBarsPITContainsQualityReason(got[0].QualityReasons, "adjustment_factor_bar_quality_degraded") ||
		!dailyBarsPITContainsQualityReason(got[0].QualityReasons, "adjustment_factor_bar:provider_available_at_not_exposed_by_query_adjust_factor") {
		t.Fatalf("BaoStock factor degradation was not preserved: %+v", got[0])
	}

	if _, err := rebuildAdjustedDailyBarsPIT(bars, factors, model.AdjustmentForward, "2025-07-07"); err == nil {
		t.Fatal("PIT rebuild must reject BaoStock factor without provider available_at")
	}
}

func TestRebuildAdjustedDailyBarsCurrentStillRequiresSystemObservation(t *testing.T) {
	bars := []model.DailyBar{{Symbol: "600036.SH", TradeDate: "2025-07-07", Open: 10, High: 11, Low: 9, Close: 10, Source: "baostock", SourceVersion: "v1", AdjustmentBasis: model.AdjustmentNone}}
	factors := []model.AdjustmentFactor{{
		Symbol: "600036.SH", TradeDate: "2025-07-07", Factor: 2,
		Basis: model.AdjustmentFactorForward, Source: "baostock", SourceVersion: "v1",
		FetchedAt: time.Now().UTC().Add(-time.Minute), QualityStatus: model.QualityDegraded,
	}}
	if _, err := rebuildAdjustedDailyBarsCurrent(bars, factors, model.AdjustmentForward, "2025-07-07"); err == nil {
		t.Fatal("current rebuild must reject factors that have not been observed by this system")
	}
}


func TestDailyBarPITCompletionUsesResearchCutoffNotCollectionTime(t *testing.T) {
	cases := []struct {
		name     string
		cutoff   time.Time
		wantOpen bool
	}{
		{name: "before post-close publication boundary", cutoff: time.Date(2026, 12, 24, 7, 4, 59, 0, time.UTC), wantOpen: true},
		{name: "at post-close publication boundary", cutoff: time.Date(2026, 12, 24, 7, 5, 0, 0, time.UTC), wantOpen: false},
		{name: "after post-close publication boundary", cutoff: time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC), wantOpen: false},
		{name: "previous trading date", cutoff: time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC), wantOpen: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isDailyBarIncompleteAt("2026-12-24", tc.cutoff)
			if got != tc.wantOpen {
				t.Fatalf("isDailyBarIncompleteAt() = %t, want %t", got, tc.wantOpen)
			}
		})
	}
}
