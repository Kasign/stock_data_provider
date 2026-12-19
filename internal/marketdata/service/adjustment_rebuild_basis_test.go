package service

import (
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestRebuildAdjustedDailyBarsPrefersMatchingFactorBasis(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	raw := []model.DailyBar{
		{Symbol: "600036.SH", TradeDate: "2025-06-30", Period: "1d", Open: 10, High: 10, Low: 10, Close: 10, Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600036.SH", TradeDate: "2025-07-01", Period: "1d", Open: 20, High: 20, Low: 20, Close: 20, Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600036.SH", TradeDate: "2025-07-02", Period: "1d", Open: 30, High: 30, Low: 30, Close: 30, Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
	}
	factor := func(date string, value float64, factorBasis model.AdjustmentFactorBasis) model.AdjustmentFactor {
		return model.AdjustmentFactor{
			Symbol:           "600036.SH",
			TradeDate:        date,
			Factor:           value,
			Basis:            factorBasis,
			Source:           "baostock",
			SourceVersion:    "baostock-test-v1",
			FetchedAt:        available,
			AvailableAt:      &available,
			SystemObservedAt: &observed,
			QualityStatus:    model.QualityValid,
		}
	}
	factors := []model.AdjustmentFactor{
		factor("2025-06-30", 10, model.AdjustmentFactorShared),
		factor("2025-07-01", 20, model.AdjustmentFactorShared),
		factor("2025-06-30", 2, model.AdjustmentFactorForward),
		factor("2025-07-01", 4, model.AdjustmentFactorForward),
		factor("2025-06-30", 5, model.AdjustmentFactorBackward),
		factor("2025-07-01", 10, model.AdjustmentFactorBackward),
	}
	forward, err := rebuildAdjustedDailyBars(raw, factors, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	if forward[0].Close != 20 || forward[1].Close != 80 || forward[2].Close != 120 {
		t.Fatalf("BaoStock forward event factors are direct multipliers and must not be divided by a reference factor: got closes %.4f, %.4f, %.4f", forward[0].Close, forward[1].Close, forward[2].Close)
	}
	backward, err := rebuildAdjustedDailyBars(raw, factors, model.AdjustmentBackward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	if backward[0].Close != 50 || backward[1].Close != 200 || backward[2].Close != 300 {
		t.Fatalf("backward rebuild must carry the latest event factor across dates: got closes %.4f, %.4f, %.4f", backward[0].Close, backward[1].Close, backward[2].Close)
	}
}

func TestRebuildAdjustedDailyBarsAppliesBackwardAffineTransformAndPreservesVolumeAmount(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	volume := int64(100)
	amount := 1000.0
	raw := []model.DailyBar{
		{Symbol: "600519.SH", TradeDate: "2025-06-30", Period: "1d", Open: 9, High: 11, Low: 8, Close: 10, Volume: &volume, Amount: &amount, Source: "hithink", SourceVersion: "hithink-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2025-07-01", Period: "1d", Open: 19, High: 21, Low: 18, Close: 20, Volume: &volume, Amount: &amount, Source: "hithink", SourceVersion: "hithink-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
	}
	offset := 5.0
	factors := []model.AdjustmentFactor{
		{Symbol: "600519.SH", TradeDate: "2025-06-30", Factor: 2, PriceOffsetCNY: &offset, Basis: model.AdjustmentFactorBackward, Source: "hithink", SourceVersion: "hithink-test-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2025-07-01", Factor: 2, PriceOffsetCNY: &offset, Basis: model.AdjustmentFactorBackward, Source: "hithink", SourceVersion: "hithink-test-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
	}
	got, err := rebuildAdjustedDailyBarsPIT(raw, factors, model.AdjustmentBackward, "2025-07-01")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Open != 23 || got[0].High != 27 || got[0].Low != 21 || got[0].Close != 25 ||
		got[1].Open != 43 || got[1].High != 47 || got[1].Low != 41 || got[1].Close != 45 {
		t.Fatalf("backward affine transform mismatch: %+v", got)
	}
	for _, bar := range got {
		if bar.Volume == nil || *bar.Volume != volume || bar.Amount == nil || *bar.Amount != amount {
			t.Fatalf("affine price adjustment must preserve raw Volume and Amount: %+v", bar)
		}
		if bar.AdjustmentPriceScale != 2 || bar.AdjustmentPriceOffsetCNY != 5 ||
			bar.AdjustmentAlgorithmVersion != "cumulative_affine_adjustment_v2" {
			t.Fatalf("applied affine transform metadata missing: %+v", bar)
		}
	}
}

func TestRebuildAdjustedDailyBarsNormalizesSharedAffineForwardTransform(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	volume := int64(100)
	amount := 1000.0
	raw := []model.DailyBar{
		{Symbol: "600519.SH", TradeDate: "2025-07-01", Period: "1d", Open: 9, High: 11, Low: 8, Close: 10, Volume: &volume, Amount: &amount, Source: "tushare", SourceVersion: "tushare-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2025-07-02", Period: "1d", Open: 19, High: 21, Low: 18, Close: 20, Volume: &volume, Amount: &amount, Source: "tushare", SourceVersion: "tushare-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
	}
	offsetA, offsetB := 5.0, 9.0
	factors := []model.AdjustmentFactor{
		{Symbol: "600519.SH", TradeDate: "2025-07-01", Factor: 2, PriceOffsetCNY: &offsetA, Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-test-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
		{Symbol: "600519.SH", TradeDate: "2025-07-02", Factor: 4, PriceOffsetCNY: &offsetB, Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-test-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
	}
	got, err := rebuildAdjustedDailyBarsPIT(raw, factors, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Close != 4 || got[1].Close != 20 {
		t.Fatalf("shared affine forward transform mismatch: got closes %.4f, %.4f; want 4, 20", got[0].Close, got[1].Close)
	}
	if got[0].AdjustmentPriceScale != 0.5 || got[0].AdjustmentPriceOffsetCNY != -1 ||
		got[1].AdjustmentPriceScale != 1 || got[1].AdjustmentPriceOffsetCNY != 0 {
		t.Fatalf("shared affine forward transform metadata mismatch: %+v", got)
	}
	for _, bar := range got {
		if bar.Volume == nil || *bar.Volume != volume || bar.Amount == nil || *bar.Amount != amount {
			t.Fatalf("affine forward adjustment must preserve raw Volume and Amount: %+v", bar)
		}
	}
}

func TestRebuildAdjustedDailyBarsKeepsSharedFactorFallback(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	raw := []model.DailyBar{
		{Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10, Source: "tushare", SourceVersion: "tushare-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: "600036.SH", TradeDate: "2025-07-02", Open: 20, High: 20, Low: 20, Close: 20, Source: "tushare", SourceVersion: "tushare-test-v1", AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
	}
	factors := []model.AdjustmentFactor{
		{
			Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2,
			Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-test-v1", FetchedAt: available,
			AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid,
		},
		{
			Symbol: "600036.SH", TradeDate: "2025-07-02", Factor: 4,
			Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-test-v1", FetchedAt: available,
			AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid,
		},
	}
	got, err := rebuildAdjustedDailyBars(raw, factors, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Close != 5 || got[1].Close != 20 {
		t.Fatalf("shared Tushare factors must normalize against the reference-date factor: got %.4f, %.4f; want 5, 20", got[0].Close, got[1].Close)
	}
}

func TestRebuildAdjustedDailyBarsRejectsCrossProviderOrSymbolFactors(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	raw := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "eastmoney", SourceVersion: "eastmoney-test-v1", AdjustmentBasis: model.AdjustmentNone,
	}}
	factor := model.AdjustmentFactor{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorForward,
		Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: available,
		AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid,
	}
	if _, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-02"); err == nil {
		t.Fatal("cross-Provider adjustment factors must never be applied to raw bars")
	}
	factor.Source, factor.SourceVersion = "eastmoney", "eastmoney-test-v1"
	factor.Symbol = "000001.SZ"
	if _, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-01"); err == nil {
		t.Fatal("adjustment factors from another security must never be applied")
	}
}

func TestRebuildAdjustedDailyBarsRejectsRawBarsBeforeFirstFactorEvent(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	raw := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-06-30", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone,
	}}
	factor := model.AdjustmentFactor{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorForward,
		Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: available,
		AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid,
	}
	if _, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-01"); err == nil {
		t.Fatal("no factor on or before the first raw bar must not be extrapolated")
	}
}

func TestRebuildAdjustedDailyBarsCurrentAllowsUnknownAvailabilityButKeepsDegradedQuality(t *testing.T) {
	fetched := time.Now().UTC().Add(-time.Minute)
	observed := fetched.Add(time.Second)
	raw := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone,
		QualityStatus: model.QualityValid,
	}}
	factor := model.AdjustmentFactor{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorShared,
		Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: fetched,
		SystemObservedAt: &observed, QualityStatus: model.QualityValid,
		QualityReasons: []string{"provider_available_at_not_exposed_by_query_adjust_factor"},
	}
	got, err := rebuildAdjustedDailyBarsCurrent(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Close != 10 || got[0].AdjustmentRefDate != "2025-07-02" ||
		got[0].QualityStatus != model.QualityDegraded ||
		!containsReason(got[0].QualityReasons, "adjustment_factor_reference_quality_degraded") ||
		!containsReason(got[0].QualityReasons, "adjustment_factor_reference:provider_available_at_unknown") {
		t.Fatalf("current rebuild must preserve unknown availability as degraded: %+v", got[0])
	}
	if _, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-01"); err == nil {
		t.Fatal("PIT rebuild must reject factors without proven AvailableAt")
	}
	factor.SystemObservedAt = nil
	if _, err := rebuildAdjustedDailyBarsCurrent(raw, []model.AdjustmentFactor{factor}, model.AdjustmentForward, "2025-07-01"); err == nil {
		t.Fatal("current rebuild must require persisted SystemObservedAt")
	}
}

func TestRebuildAdjustedDailyBarsRejectsConflictingFactorsWithSameAvailableAt(t *testing.T) {
	fetched := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	available := fetched.Add(-time.Minute)
	observed := fetched.Add(time.Hour)
	raw := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone,
	}}
	factor := model.AdjustmentFactor{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorForward,
		Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: fetched,
		AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid,
	}
	conflict := factor
	conflict.Factor = 3
	laterObserved := observed.Add(time.Hour)
	conflict.SystemObservedAt = &laterObserved
	for _, values := range [][]model.AdjustmentFactor{{factor, conflict}, {conflict, factor}} {
		if _, err := rebuildAdjustedDailyBarsPIT(raw, values, model.AdjustmentForward, "2025-07-01"); err == nil {
			t.Fatal("conflicting factor revisions with the same source available_at must fail closed regardless of local observation order")
		}
	}
}

func TestRebuildAdjustedDailyBarsPITDoesNotRequireLocalAuditTimestamps(t *testing.T) {
	available := time.Date(2025, 7, 1, 9, 0, 0, 0, time.UTC)
	raw := []model.DailyBar{{
		Symbol: "600519.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "tushare", SourceVersion: "tushare-test-v1", AdjustmentBasis: model.AdjustmentNone,
	}}
	factor := model.AdjustmentFactor{
		Symbol: "600519.SH", TradeDate: "2025-07-01", Factor: 2,
		Basis: model.AdjustmentFactorBackward, Source: "tushare", SourceVersion: "tushare-test-v1",
		AvailableAt: &available, QualityStatus: model.QualityValid,
	}
	got, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factor}, model.AdjustmentBackward, "2025-07-01")
	if err != nil {
		t.Fatalf("PIT must accept source-timed factor without local audit timestamps: %v", err)
	}
	if len(got) != 1 || got[0].Close != 20 || got[0].AdjustmentFactorSystemObservedAt != nil {
		t.Fatalf("PIT factor result must preserve missing observation metadata without rejecting business data: %+v", got)
	}
}

func TestRebuildAdjustedDailyBarsPITPrefersLatestAvailableAtOverLaterObservation(t *testing.T) {
	raw := []model.DailyBar{{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10,
		Source: "baostock", SourceVersion: "baostock-test-v1", AdjustmentBasis: model.AdjustmentNone,
	}}
	olderAvailable := time.Date(2025, 7, 1, 9, 0, 0, 0, time.UTC)
	newerAvailable := olderAvailable.Add(24 * time.Hour)
	olderFetched := time.Date(2025, 7, 10, 10, 0, 0, 0, time.UTC)
	olderObserved := olderFetched.Add(time.Hour)
	newerFetched := time.Date(2025, 7, 9, 10, 0, 0, 0, time.UTC)
	newerObserved := newerFetched.Add(time.Hour)
	factors := []model.AdjustmentFactor{
		{
			Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorForward,
			Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: olderFetched,
			AvailableAt: &olderAvailable, SystemObservedAt: &olderObserved, QualityStatus: model.QualityValid,
		},
		{
			Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 3, Basis: model.AdjustmentFactorForward,
			Source: "baostock", SourceVersion: "baostock-test-v1", FetchedAt: newerFetched,
			AvailableAt: &newerAvailable, SystemObservedAt: &newerObserved, QualityStatus: model.QualityValid,
		},
	}
	for _, values := range [][]model.AdjustmentFactor{factors, {factors[1], factors[0]}} {
		rebuilt, err := rebuildAdjustedDailyBarsPIT(raw, values, model.AdjustmentForward, "2025-07-01")
		if err != nil {
			t.Fatal(err)
		}
		if len(rebuilt) != 1 || rebuilt[0].Close != 30 {
			t.Fatalf("latest source-available revision must win even when collected earlier: %+v", rebuilt)
		}
	}
}

func TestSameAdjustmentFactorObservationIgnoresFetchAndZoneRepresentation(t *testing.T) {
	instant := time.Date(2025, 7, 1, 8, 0, 0, 0, time.UTC)
	otherZone := instant.In(time.FixedZone("UTC+8", 8*60*60))
	left := model.AdjustmentFactor{Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorShared, Source: "baostock",
		SourceVersion: "v1", FetchedAt: instant, ProviderTime: &instant, AvailableAt: &instant,
		SystemObservedAt: &instant, QualityStatus: model.QualityValid}
	right := left
	right.FetchedAt = instant.Add(time.Minute)
	right.ProviderTime, right.AvailableAt, right.SystemObservedAt = &otherZone, &otherZone, &otherZone
	if !sameAdjustmentFactorObservation(left, right) {
		t.Fatal("same observation payload must compare equal despite fetch time and equivalent timestamp zone representation")
	}
}

func TestRebuildAdjustedDailyBarsEmitsDeterministicFactorProvenance(t *testing.T) {
	available := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	observed := available.Add(time.Hour)
	raw := []model.DailyBar{
		{Symbol: "600036.SH", TradeDate: "2025-07-01", Open: 10, High: 10, Low: 10, Close: 10, Source: "tushare", SourceVersion: "tushare-v1", AdjustmentBasis: model.AdjustmentNone},
		{Symbol: "600036.SH", TradeDate: "2025-07-02", Open: 20, High: 20, Low: 20, Close: 20, Source: "tushare", SourceVersion: "tushare-v1", AdjustmentBasis: model.AdjustmentNone},
	}
	factors := []model.AdjustmentFactor{
		{Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2, Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
		{Symbol: "600036.SH", TradeDate: "2025-07-02", Factor: 4, Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "tushare-v1", FetchedAt: available, AvailableAt: &available, SystemObservedAt: &observed, QualityStatus: model.QualityValid},
	}
	first, err := rebuildAdjustedDailyBarsPIT(raw, factors, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	second, err := rebuildAdjustedDailyBarsPIT(raw, []model.AdjustmentFactor{factors[1], factors[0]}, model.AdjustmentForward, "2025-07-02")
	if err != nil {
		t.Fatal(err)
	}
	for i := range first {
		if first[i].AdjustmentFactorRevisionHash == "" || first[i].AdjustmentFactorSetHash == "" ||
			first[i].AdjustmentFactorReferenceRevisionHash == "" || first[i].AdjustmentAlgorithmVersion != "cumulative_affine_adjustment_v2" {
			t.Fatalf("bar %s missing factor provenance: %+v", first[i].TradeDate, first[i])
		}
		if first[i].AdjustmentFactorSetHash != second[i].AdjustmentFactorSetHash ||
			first[i].AdjustmentFactorRevisionHash != second[i].AdjustmentFactorRevisionHash {
			t.Fatalf("factor provenance must not depend on input order: first=%+v second=%+v", first[i], second[i])
		}
	}
	if first[0].AdjustmentFactorReferenceRevisionHash != first[1].AdjustmentFactorReferenceRevisionHash {
		t.Fatal("shared forward bars must identify the same reference factor revision")
	}
}

func TestAdjustmentFactorFingerprintSeparatesContentFromObservationMetadata(t *testing.T) {
	instant := time.Date(2025, 7, 1, 8, 0, 0, 0, time.UTC)
	observed := instant.Add(time.Hour)
	factor := model.AdjustmentFactor{
		Symbol: "600036.SH", TradeDate: "2025-07-01", Factor: 2,
		Basis: model.AdjustmentFactorShared, Source: "tushare", SourceVersion: "v1",
		FetchedAt: instant, ProviderTime: &instant, AvailableAt: &instant,
		SystemObservedAt: &observed, QualityStatus: model.QualityValid,
	}
	first, err := adjustmentFactorFingerprint(factor)
	if err != nil {
		t.Fatal(err)
	}
	factor.FetchedAt = instant.Add(5 * time.Minute)
	laterObserved := observed.Add(5 * time.Minute)
	factor.SystemObservedAt = &laterObserved
	second, err := adjustmentFactorFingerprint(factor)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("fetch and system observation metadata must not alter content revision fingerprint")
	}
	laterAvailable := instant.Add(time.Minute)
	factor.AvailableAt = &laterAvailable
	third, err := adjustmentFactorFingerprint(factor)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("provider availability evidence must alter content revision fingerprint")
	}
}
