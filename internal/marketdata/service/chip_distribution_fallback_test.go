package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

type chipFallbackTestProvider struct {
	name  string
	item  *model.ChipDistribution
	err   error
	calls int
}

func (p *chipFallbackTestProvider) Name() string { return p.name }

func (p *chipFallbackTestProvider) FetchChipDistribution(_ context.Context, symbol string) (*model.ChipDistribution, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	if p.item == nil {
		return nil, errors.New("test chip snapshot is nil")
	}
	out := *p.item
	out.Symbol = symbol
	return &out, nil
}

func chipFallbackService(providers ...provider.ChipDistributionProvider) *DataService {
	svc := NewWithCapabilities(nil, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetChipDistributionProviders(providers)
	return svc
}

func chipFallbackItem(source string, quality model.QualityStatus) *model.ChipDistribution {
	return &model.ChipDistribution{
		Symbol: "600519.SH", AverageCost: 1500, Date: "2026-10-27",
		Source: source, SourceVersion: "test-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: quality, QualityReasons: []string{"test_quality"},
	}
}

func TestChipDistributionFallsBackWhenSourceVersionIsMissing(t *testing.T) {
	missingVersion := chipFallbackItem("eastmoney", model.QualityDegraded)
	missingVersion.SourceVersion = ""
	first := &chipFallbackTestProvider{name: "eastmoney", item: missingVersion}
	second := &chipFallbackTestProvider{name: "miaoxiang", item: chipFallbackItem("miaoxiang", model.QualityDegraded)}

	got, hit, err := chipFallbackService(first, second).ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || first.calls != 1 || second.calls != 1 {
		t.Fatalf("missing source version must trigger fallback: got=%+v calls=%d/%d", got, first.calls, second.calls)
	}
}

func TestChipDistributionFallsBackFromUnknownQualitySnapshot(t *testing.T) {
	unknown := &chipFallbackTestProvider{name: "eastmoney", item: chipFallbackItem("eastmoney", model.QualityUnknown)}
	fallback := &chipFallbackTestProvider{name: "miaoxiang", item: chipFallbackItem("miaoxiang", model.QualityDegraded)}
	svc := chipFallbackService(unknown, fallback)

	got, hit, err := svc.ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.QualityStatus != model.QualityDegraded {
		t.Fatalf("expected degraded fallback snapshot, got %+v", got)
	}
	if unknown.calls != 1 || fallback.calls != 1 {
		t.Fatalf("expected both chip sources to be tried, first=%d fallback=%d", unknown.calls, fallback.calls)
	}
}

func TestChipDistributionKeepsUnknownCandidateWithMoreMetrics(t *testing.T) {
	partial := chipFallbackItem("eastmoney", model.QualityUnknown)
	full := chipFallbackItem("miaoxiang", model.QualityUnknown)
	cost90Low, cost90High, cost70Low, cost70High := 1300.0, 1700.0, 1400.0, 1600.0
	profit, concentration90, concentration70 := 0.82, 0.15, 0.11
	full.Cost90Low, full.Cost90High = &cost90Low, &cost90High
	full.Cost70Low, full.Cost70High = &cost70Low, &cost70High
	full.ProfitRatio, full.Concentration90, full.Concentration70 = &profit, &concentration90, &concentration70
	first := &chipFallbackTestProvider{name: "eastmoney", item: partial}
	second := &chipFallbackTestProvider{name: "miaoxiang", item: full}
	failed := &chipFallbackTestProvider{name: "third-source", err: errors.New("test source unavailable")}
	svc := chipFallbackService(first, second, failed)

	got, hit, err := svc.ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.Cost90Low == nil || got.ProfitRatio == nil ||
		got.QualityStatus != model.QualityUnknown {
		t.Fatalf("expected unknown candidate with more chip metrics, got %+v", got)
	}
	if first.calls != 1 || second.calls != 1 || failed.calls != 1 {
		t.Fatalf("expected all Providers to be tried, calls=%d/%d/%d", first.calls, second.calls, failed.calls)
	}
}

func TestChipDistributionUnknownQualityIsReturnedOnlyAfterFallbackExhaustion(t *testing.T) {
	unknown := &chipFallbackTestProvider{name: "eastmoney", item: chipFallbackItem("eastmoney", model.QualityUnknown)}
	failed := &chipFallbackTestProvider{name: "miaoxiang", err: errors.New("test source unavailable")}
	svc := chipFallbackService(unknown, failed)

	got, hit, err := svc.ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.QualityStatus != model.QualityUnknown {
		t.Fatalf("expected unknown snapshot after fallback exhaustion, got %+v", got)
	}
	found := false
	for _, reason := range got.QualityReasons {
		if reason == "chip_distribution_fallback_exhausted_without_usable_quality" {
			found = true
		}
	}
	if !found || unknown.calls != 1 || failed.calls != 1 {
		t.Fatalf("missing fallback marker or source was not attempted: reasons=%v unknown=%d failed=%d", got.QualityReasons, unknown.calls, failed.calls)
	}
}

func TestChipDistributionDeduplicatesProviderNamesIgnoringCaseAndWhitespace(t *testing.T) {
	first := &chipFallbackTestProvider{name: "eastmoney", item: chipFallbackItem("eastmoney", model.QualityUnknown)}
	duplicate := &chipFallbackTestProvider{name: " EASTMONEY ", err: errors.New("duplicate provider should not be called")}
	unnamed := &chipFallbackTestProvider{name: " ", err: errors.New("unnamed provider should not be called")}
	fallback := &chipFallbackTestProvider{name: "miaoxiang", item: chipFallbackItem("miaoxiang", model.QualityDegraded)}
	svc := chipFallbackService(nil, first, duplicate, unnamed, fallback)

	got, hit, err := svc.ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || first.calls != 1 || duplicate.calls != 0 || unnamed.calls != 0 || fallback.calls != 1 {
		t.Fatalf("expected duplicate and unnamed providers to be skipped: got=%+v calls=%d/%d/%d/%d", got, first.calls, duplicate.calls, unnamed.calls, fallback.calls)
	}
}

func TestChipDistributionLegacyUnknownCacheDoesNotBlockFallback(t *testing.T) {
	legacy := chipFallbackItem("eastmoney", model.QualityUnknown)
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	mem := newMemoryCache()
	mem.values["md:chip:eastmoney,miaoxiang:600519.SH"] = encoded
	first := &chipFallbackTestProvider{name: "eastmoney", item: legacy}
	fallback := &chipFallbackTestProvider{name: "miaoxiang", item: chipFallbackItem("miaoxiang", model.QualityDegraded)}
	svc := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetChipDistributionProviders([]provider.ChipDistributionProvider{first, fallback})

	got, hit, err := svc.ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("legacy unknown cache must not short-circuit fallback: hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || fallback.calls != 1 {
		t.Fatalf("expected fallback provider after bypassing unknown cache, got %+v calls=%d", got, fallback.calls)
	}
}

func TestValidateChipDistributionRejectsFutureFetchedAt(t *testing.T) {
	item := chipFallbackItem("eastmoney", model.QualityDegraded)
	item.FetchedAt = time.Now().UTC().Add(10 * time.Minute)
	if err := validateChipDistributionSnapshot("600519.SH", item); err == nil {
		t.Fatal("future fetched_at must be rejected")
	}
}

func TestChipDistributionPreservesProviderVerifiedQualityAndHistogram(t *testing.T) {
	item := chipFallbackItem("eastmoney", model.QualityValid)
	median := 20.0
	item.MedianCost = &median
	item.Distribution = []model.ChipDistributionBucket{{Price: 10, Share: 0.4}, {Price: 20, Share: 0.6}}
	provider := &chipFallbackTestProvider{name: "eastmoney", item: item}
	got, cacheHit, err := chipFallbackService(provider).ChipDistribution(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("ChipDistribution returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.QualityStatus != model.QualityValid || len(got.Distribution) != 2 ||
		got.MedianCost == nil || *got.MedianCost != median {
		t.Fatalf("verified provider quality and histogram must be preserved, got %+v", got)
	}
	for _, reason := range got.QualityReasons {
		if reason == "publication_availability_timestamp_unverified" {
			t.Fatalf("service must not downgrade a verified provider snapshot for missing sub-second publication time: %v", got.QualityReasons)
		}
	}
}

func TestValidateChipDistributionRejectsInvalidHistogram(t *testing.T) {
	item := chipFallbackItem("eastmoney", model.QualityDegraded)
	item.Distribution = []model.ChipDistributionBucket{{Price: 20, Share: 0.7}, {Price: 10, Share: 0.3}}
	if err := validateChipDistributionSnapshot("600519.SH", item); err == nil {
		t.Fatal("unordered histogram buckets must be rejected")
	}
}

func TestChipDistributionPrefersValidOverDegraded(t *testing.T) {
	degraded := &chipFallbackTestProvider{name: "eastmoney", item: chipFallbackItem("eastmoney", model.QualityDegraded)}
	validItem := chipFallbackItem("miaoxiang", model.QualityValid)
	valid := &chipFallbackTestProvider{name: "miaoxiang", item: validItem}

	got, hit, err := chipFallbackService(degraded, valid).ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.QualityStatus != model.QualityValid {
		t.Fatalf("valid fallback must win over an earlier degraded result, got %+v", got)
	}
	if degraded.calls != 1 || valid.calls != 1 {
		t.Fatalf("degraded candidate must not stop fallback, calls=%d/%d", degraded.calls, valid.calls)
	}
}

func TestChipDistributionSelectsMoreCompleteDegradedCandidate(t *testing.T) {
	partial := chipFallbackItem("eastmoney", model.QualityDegraded)
	full := chipFallbackItem("miaoxiang", model.QualityDegraded)
	cost90Low, cost90High, cost70Low, cost70High := 1300.0, 1700.0, 1400.0, 1600.0
	profit, concentration90, concentration70 := 0.82, 0.15, 0.11
	full.Cost90Low, full.Cost90High = &cost90Low, &cost90High
	full.Cost70Low, full.Cost70High = &cost70Low, &cost70High
	full.ProfitRatio, full.Concentration90, full.Concentration70 = &profit, &concentration90, &concentration70
	full.Distribution = []model.ChipDistributionBucket{{Price: 1400, Share: 0.4}, {Price: 1600, Share: 0.6}}
	first := &chipFallbackTestProvider{name: "eastmoney", item: partial}
	second := &chipFallbackTestProvider{name: "miaoxiang", item: full}

	got, hit, err := chipFallbackService(first, second).ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.Cost90Low == nil || got.ProfitRatio == nil {
		t.Fatalf("more complete degraded candidate should win after fallback exhaustion, got %+v", got)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("both degraded sources should be evaluated, calls=%d/%d", first.calls, second.calls)
	}
}

func TestChipDistributionCacheIsScopedToProviderChain(t *testing.T) {
	mem := newMemoryCache()
	first := &chipFallbackTestProvider{name: "eastmoney", item: chipFallbackItem("eastmoney", model.QualityDegraded)}
	second := &chipFallbackTestProvider{name: "miaoxiang", item: chipFallbackItem("miaoxiang", model.QualityDegraded)}
	svc := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetChipDistributionProviders([]provider.ChipDistributionProvider{first, second})
	if _, hit, err := svc.ChipDistribution(context.Background(), "600519.SH"); err != nil || hit {
		t.Fatalf("initial chain lookup hit=%v err=%v", hit, err)
	}

	changedChain := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	changedChain.SetChipDistributionProviders([]provider.ChipDistributionProvider{first})
	if _, hit, err := changedChain.ChipDistribution(context.Background(), "600519.SH"); err != nil || hit {
		t.Fatalf("changed provider chain must not reuse the previous chain cache: hit=%v err=%v", hit, err)
	}
	if first.calls != 2 {
		t.Fatalf("changed provider chain should fetch again, eastmoney calls=%d", first.calls)
	}
}

func TestChipDistributionPrefersUpstreamMetricsOverEstimatedEastmoney(t *testing.T) {
	estimated := chipFallbackItem("eastmoney", model.QualityDegraded)
	cost90Low, cost90High, cost70Low, cost70High := 1400.0, 1700.0, 1450.0, 1650.0
	median, profit, concentration90, concentration70 := 1550.0, 0.8, 0.12, 0.09
	estimated.Cost90Low, estimated.Cost90High = &cost90Low, &cost90High
	estimated.Cost70Low, estimated.Cost70High = &cost70Low, &cost70High
	estimated.MedianCost, estimated.ProfitRatio = &median, &profit
	estimated.Concentration90, estimated.Concentration70 = &concentration90, &concentration70
	estimated.Distribution = []model.ChipDistributionBucket{{Price: 1400, Share: 0.4}, {Price: 1700, Share: 0.6}}

	upstream := chipFallbackItem("miaoxiang", model.QualityDegraded)
	// 上游只返回平均成本及少量指标时，也不能被项目估算出的完整直方图覆盖。
	upstream.ProfitRatio = &profit
	first := &chipFallbackTestProvider{name: "eastmoney", item: estimated}
	second := &chipFallbackTestProvider{name: "miaoxiang", item: upstream}

	got, hit, err := chipFallbackService(first, second).ChipDistribution(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("ChipDistribution returned cacheHit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" {
		t.Fatalf("upstream chip metrics must be preferred over estimated Eastmoney metrics, got %+v", got)
	}
}
