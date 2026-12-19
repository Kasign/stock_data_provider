package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestSelectAdjustmentFactorVersionsAsOfRejectsSameTimeConflicts(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	availableAt := cutoff.Add(-time.Minute)
	first := model.AdjustmentFactor{
		Symbol: "600519.SH", TradeDate: "2026-12-11", Factor: 1.25,
		Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "v1", QualityStatus: model.QualityValid,
		AvailableAt: &availableAt, FetchedAt: cutoff.Add(time.Hour),
	}
	duplicate := first
	duplicate.FetchedAt = cutoff.Add(2 * time.Hour)
	duplicate.SystemObservedAt = &duplicate.FetchedAt
	duplicate.SourceVersion = "v2"
	duplicate.QualityStatus = model.QualityDegraded
	selected, err := selectAdjustmentFactorVersionsAsOf([]model.AdjustmentFactor{duplicate, first}, cutoff)
	if err != nil || len(selected) != 1 || selected[0].SourceVersion != "v1" {
		t.Fatalf("identical business factor across adapter versions should deduplicate and prefer valid quality: selected=%+v err=%v", selected, err)
	}

	conflict := first
	conflict.Factor = 1.3
	if _, err := selectAdjustmentFactorVersionsAsOf([]model.AdjustmentFactor{first, conflict}, cutoff); !errors.Is(err, ErrAdjustmentFactorsAsOfAmbiguous) {
		t.Fatalf("same-time factor conflict should be unavailable, got %v", err)
	}
	newSourceVersion := first
	newSourceVersion.SourceVersion = "v2"
	newSourceVersion.Factor = 1.3
	if _, err := selectAdjustmentFactorVersionsAsOf([]model.AdjustmentFactor{first, newSourceVersion}, cutoff); !errors.Is(err, ErrAdjustmentFactorsAsOfAmbiguous) {
		t.Fatalf("same-time factor-value conflict must be unavailable even when adapter version differs, got %v", err)
	}

	laterAvailableAt := availableAt.Add(time.Minute)
	later := conflict
	later.AvailableAt = &laterAvailableAt
	selected, err = selectAdjustmentFactorVersionsAsOf([]model.AdjustmentFactor{first, later}, cutoff)
	if err != nil || len(selected) != 1 || selected[0].Factor != later.Factor {
		t.Fatalf("later source availability should win: selected=%+v err=%v", selected, err)
	}
}

func TestSelectCorporateActionVersionsAsOfRejectsSameTimeConflicts(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	availableAt := cutoff.Add(-time.Minute)
	cash := 0.5
	first := model.CorporateAction{
		Symbol: "600519.SH", ProviderEventID: "event-1", EventType: "cash_dividend",
		Source: "tushare", SourceVersion: "v1", AvailableAt: &availableAt,
		FetchedAt: cutoff.Add(time.Hour), CashDividendCNY: &cash, QualityStatus: model.QualityValid,
	}
	duplicate := first
	duplicate.FetchedAt = cutoff.Add(2 * time.Hour)
	duplicate.SourceVersion = "v2"
	duplicate.QualityStatus = model.QualityDegraded
	selected, err := selectCorporateActionVersionsAsOf([]model.CorporateAction{duplicate, first}, cutoff)
	if err != nil || len(selected) != 1 || selected[0].SourceVersion != "v1" {
		t.Fatalf("identical business action across adapter versions should deduplicate and prefer valid quality: selected=%+v err=%v", selected, err)
	}

	changedCash := 0.6
	conflict := first
	conflict.CashDividendCNY = &changedCash
	if _, err := selectCorporateActionVersionsAsOf([]model.CorporateAction{first, conflict}, cutoff); !errors.Is(err, ErrCorporateActionsAsOfAmbiguous) {
		t.Fatalf("same-time corporate-action conflict should be unavailable, got %v", err)
	}

	laterAvailableAt := availableAt.Add(time.Minute)
	later := conflict
	later.AvailableAt = &laterAvailableAt
	selected, err = selectCorporateActionVersionsAsOf([]model.CorporateAction{first, later}, cutoff)
	if err != nil || len(selected) != 1 || selected[0].CashDividendCNY == nil || *selected[0].CashDividendCNY != changedCash {
		t.Fatalf("later source availability should win: selected=%+v err=%v", selected, err)
	}
}

func TestValidServiceDateRange(t *testing.T) {
	cases := []struct {
		start, end string
		want       bool
	}{
		{"2026-01-01", "2026-10-30", true},
		{"2026-10-30", "2026-01-01", false},
		{"20260101", "2026-10-30", false},
		{"", "2026-10-30", true},
		{"2026-01-01", "", true},
		{"", "", true},
	}
	for _, tc := range cases {
		if got := validServiceDateRange(tc.start, tc.end); got != tc.want {
			t.Errorf("validServiceDateRange(%q, %q) = %t, want %t", tc.start, tc.end, got, tc.want)
		}
	}
}

func TestAdjustmentFactorHistoricalVisibilityUsesBusinessAvailabilityTime(t *testing.T) {
	asOf := time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC)
	before, after := asOf.Add(-time.Minute), asOf.Add(time.Minute)
	base := model.AdjustmentFactor{FetchedAt: before, AvailableAt: &before, SystemObservedAt: &before}
	if !adjustmentFactorVisibleAsOf(base, asOf) {
		t.Fatal("complete pre-as-of factor should be visible")
	}
	missingAvailable := base
	missingAvailable.AvailableAt = nil
	if adjustmentFactorVisibleAsOf(missingAvailable, asOf) {
		t.Fatal("factor without available_at must be invisible")
	}
	observedLater := base
	observedLater.SystemObservedAt = &after
	if !adjustmentFactorVisibleAsOf(observedLater, asOf) {
		t.Fatal("later-observed historical factor with pre-cutoff availability must remain visible")
	}
	fetchedLater := base
	fetchedLater.FetchedAt = after
	if !adjustmentFactorVisibleAsOf(fetchedLater, asOf) {
		t.Fatal("later-fetched historical factor with pre-cutoff availability must remain visible")
	}
}

func TestCorporateActionHistoricalVisibilityUsesBusinessAvailabilityTime(t *testing.T) {
	asOf := time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC)
	before, after := asOf.Add(-time.Minute), asOf.Add(time.Minute)
	base := model.CorporateAction{FetchedAt: before, AvailableAt: &before, SystemObservedAt: &before}
	if !corporateActionVisibleAsOf(base, asOf) {
		t.Fatal("complete pre-as-of action should be visible")
	}
	missingAvailable := base
	missingAvailable.AvailableAt = nil
	if corporateActionVisibleAsOf(missingAvailable, asOf) {
		t.Fatal("action without available_at must be invisible")
	}
	observedLater := base
	observedLater.SystemObservedAt = &after
	if !corporateActionVisibleAsOf(observedLater, asOf) {
		t.Fatal("later-observed historical action with pre-cutoff availability must remain visible")
	}
	fetchedLater := base
	fetchedLater.FetchedAt = after
	if !corporateActionVisibleAsOf(fetchedLater, asOf) {
		t.Fatal("later-fetched historical action with pre-cutoff availability must remain visible")
	}
}


// 两个 PIT 查询都可能由可选模块调用；nil 接收者必须返回配置错误，不能在读取当前时间时 panic。
func TestAdjustmentAndCorporateActionAsOfRejectNilService(t *testing.T) {
	asOf := time.Now().UTC()
	if _, err := (*DataService)(nil).AdjustmentFactorsAsOf(context.Background(), "600519.SH", "", "", asOf); err == nil {
		t.Fatal("AdjustmentFactorsAsOf must return an error for a nil DataService")
	}
	if _, err := (*DataService)(nil).CorporateActionsAsOf(context.Background(), "600519.SH", "", "", asOf); err == nil {
		t.Fatal("CorporateActionsAsOf must return an error for a nil DataService")
	}
}
