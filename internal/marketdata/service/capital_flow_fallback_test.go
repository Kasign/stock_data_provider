package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

type capitalFlowFallbackTestProvider struct {
	name  string
	item  *model.CapitalFlow
	err   error
	calls int
}

func (p *capitalFlowFallbackTestProvider) Name() string { return p.name }

func (p *capitalFlowFallbackTestProvider) FetchCapitalFlow(context.Context, string) (*model.CapitalFlow, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	if p.item == nil {
		return nil, nil
	}
	out := *p.item
	return &out, nil
}

func capitalFlowServiceForFallbackTest(providers ...provider.CapitalFlowProvider) *DataService {
	svc := NewWithCapabilities(nil, nil, nil, cache.NewDisabled(), nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetCapitalFlowProviders(providers)
	return svc
}

func capitalFlowFallbackItemForTest(source string, quality model.QualityStatus) *model.CapitalFlow {
	main := 120.0
	five := 500.0
	ten := 900.0
	return &model.CapitalFlow{
		Symbol:        "600519.SH",
		ProviderDate:  time.Now().In(marketLocation()).AddDate(0, 0, -1).Format("2006-01-02"),
		MainNetInflow: &main, Inflow5D: &five, Inflow10D: &ten, Observations: 10,
		Source: source, SourceVersion: "test-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: quality, QualityReasons: []string{"test_quality"},
	}
}

func TestCapitalFlowFallsBackWhenSourceVersionIsMissing(t *testing.T) {
	missingVersion := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	missingVersion.SourceVersion = ""
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: missingVersion}
	second := &capitalFlowFallbackTestProvider{name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded)}

	got, hit, err := capitalFlowServiceForFallbackTest(first, second).CapitalFlow(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("CapitalFlow returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || first.calls != 1 || second.calls != 1 {
		t.Fatalf("missing source version must trigger fallback: got=%+v calls=%d/%d", got, first.calls, second.calls)
	}
}

func TestCapitalFlowFallsBackWhenFirstProviderHasNoUsableMetrics(t *testing.T) {
	now := time.Now().UTC()
	today := time.Now().In(marketLocation()).Format("2006-01-02")
	empty := &capitalFlowFallbackTestProvider{
		name: "eastmoney",
		item: &model.CapitalFlow{
			Symbol: "600519.SH", ProviderDate: today, Observations: 10,
			Source: "eastmoney", SourceVersion: "test-v1", FetchedAt: now,
			QualityStatus: model.QualityDegraded, QualityReasons: []string{"provider_amount_metrics_missing"},
		},
	}
	fallback := &capitalFlowFallbackTestProvider{
		name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded),
	}
	svc := capitalFlowServiceForFallbackTest(empty, fallback)

	got, cacheHit, err := svc.CapitalFlow(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("CapitalFlow returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.MainNetInflow == nil || *got.MainNetInflow != 120 {
		t.Fatalf("expected usable fallback capital-flow metrics, got %+v", got)
	}
	if empty.calls != 1 || fallback.calls != 1 {
		t.Fatalf("expected both Providers to be tried, eastmoney=%d miaoxiang=%d", empty.calls, fallback.calls)
	}
}

func TestCapitalFlowFallsBackFromUnknownQualitySnapshot(t *testing.T) {
	unknown := &capitalFlowFallbackTestProvider{
		name: "eastmoney", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityUnknown),
	}
	fallback := &capitalFlowFallbackTestProvider{
		name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded),
	}
	svc := capitalFlowServiceForFallbackTest(unknown, fallback)

	got, cacheHit, err := svc.CapitalFlow(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("CapitalFlow returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.QualityStatus != model.QualityDegraded {
		t.Fatalf("expected a degraded fallback snapshot before unknown metrics, got %+v", got)
	}
	if unknown.calls != 1 || fallback.calls != 1 {
		t.Fatalf("expected both capital-flow providers to be tried, unknown=%d fallback=%d", unknown.calls, fallback.calls)
	}
}

func TestCapitalFlowKeepsUnknownCandidateWithMoreMetrics(t *testing.T) {
	partial := capitalFlowFallbackItemForTest("eastmoney", model.QualityUnknown)
	partial.Inflow5D = nil
	partial.Inflow10D = nil
	partial.Observations = 1
	full := capitalFlowFallbackItemForTest("miaoxiang", model.QualityUnknown)
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: partial}
	second := &capitalFlowFallbackTestProvider{name: "miaoxiang", item: full}
	failed := &capitalFlowFallbackTestProvider{name: "third-source", err: errors.New("test source unavailable")}
	svc := capitalFlowServiceForFallbackTest(first, second, failed)

	got, hit, err := svc.CapitalFlow(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("CapitalFlow returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.Inflow5D == nil || got.Inflow10D == nil ||
		got.QualityStatus != model.QualityUnknown {
		t.Fatalf("expected the unknown candidate with more metrics, got %+v", got)
	}
	if first.calls != 1 || second.calls != 1 || failed.calls != 1 {
		t.Fatalf("expected all Providers to be tried, calls=%d/%d/%d", first.calls, second.calls, failed.calls)
	}
}

func TestCapitalFlowReturnsUnknownOnlyAfterFallbackExhaustion(t *testing.T) {
	unknown := &capitalFlowFallbackTestProvider{
		name: "eastmoney", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityUnknown),
	}
	failed := &capitalFlowFallbackTestProvider{name: "miaoxiang", err: errors.New("test source unavailable")}
	svc := capitalFlowServiceForFallbackTest(unknown, failed)

	got, cacheHit, err := svc.CapitalFlow(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("CapitalFlow returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.QualityStatus != model.QualityUnknown {
		t.Fatalf("expected an unknown snapshot after fallback exhaustion, got %+v", got)
	}
	found := false
	for _, reason := range got.QualityReasons {
		if reason == "capital_flow_fallback_exhausted_without_usable_quality" {
			found = true
			break
		}
	}
	if !found || unknown.calls != 1 || failed.calls != 1 {
		t.Fatalf("missing fallback marker or source was not attempted: reasons=%v unknown=%d failed=%d", got.QualityReasons, unknown.calls, failed.calls)
	}
}

func TestCapitalFlowLegacyUnknownCacheDoesNotBlockFallback(t *testing.T) {
	legacy := capitalFlowFallbackItemForTest("eastmoney", model.QualityUnknown)
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	mem := newMemoryCache()
	mem.values["md:capital-flow:eastmoney,miaoxiang:600519.SH"] = encoded
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: legacy}
	fallback := &capitalFlowFallbackTestProvider{
		name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded),
	}
	svc := NewWithCapabilities(nil, nil, nil, mem, nil,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetCapitalFlowProviders([]provider.CapitalFlowProvider{first, fallback})

	got, hit, err := svc.CapitalFlow(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("legacy unknown cache must not short-circuit fallback: hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || fallback.calls != 1 {
		t.Fatalf("expected fallback provider after bypassing unknown cache, got %+v calls=%d", got, fallback.calls)
	}
}

func TestCapitalFlowProvidersDeduplicatesNames(t *testing.T) {
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)}
	duplicate := &capitalFlowFallbackTestProvider{name: "EASTMONEY", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)}
	svc := capitalFlowServiceForFallbackTest(first, duplicate)

	got := svc.CapitalFlowProviders()
	if len(got) != 1 {
		t.Fatalf("expected providers with duplicate names to be deduplicated, got %d", len(got))
	}
}

func TestValidateCapitalFlowSnapshotRequiresProviderDate(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	item.ProviderDate = ""
	if err := validateCapitalFlowSnapshot("600519.SH", item); err == nil || !strings.Contains(err.Error(), "provider date is missing") {
		t.Fatalf("missing provider date must be rejected, got %v", err)
	}
}

func TestValidateCapitalFlowSnapshotRejectsFutureFetchedAt(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	item.FetchedAt = time.Now().Add(10 * time.Minute)
	if err := validateCapitalFlowSnapshot("600519.SH", item); err == nil || !strings.Contains(err.Error(), "fetched_at is in the future") {
		t.Fatalf("future fetched_at must be rejected, got %v", err)
	}
}

func TestCapitalFlowPreservesProviderVerifiedQualityAndHistory(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityValid)
	today := time.Now().In(marketLocation()).AddDate(0, 0, -1).Format("2006-01-02")
	previous := time.Now().In(marketLocation()).AddDate(0, 0, -2).Format("2006-01-02")
	latest, prior := 120.0, 90.0
	item.ProviderDate = today
	item.History = []model.CapitalFlowObservation{
		{TradeDate: today, MainNetInflow: &latest},
		{TradeDate: previous, MainNetInflow: &prior},
	}
	item.Observations = 10
	provider := &capitalFlowFallbackTestProvider{name: "eastmoney", item: item}
	got, cacheHit, err := capitalFlowServiceForFallbackTest(provider).CapitalFlow(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("CapitalFlow returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.QualityStatus != model.QualityValid || len(got.History) != 2 ||
		got.History[0].TradeDate != today || got.History[1].TradeDate != previous {
		t.Fatalf("verified provider quality and history must be preserved, got %+v", got)
	}
}

func TestValidateCapitalFlowRejectsUnorderedHistory(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	amount := 100.0
	item.History = []model.CapitalFlowObservation{
		{TradeDate: item.ProviderDate, MainNetInflow: &amount},
		{TradeDate: item.ProviderDate, MainNetInflow: &amount},
	}
	if err := validateCapitalFlowSnapshot("600519.SH", item); err == nil {
		t.Fatal("duplicate history dates must be rejected")
	}
}

func TestValidateCapitalFlowAcceptsUsableHistoryWithoutSummaryAggregates(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	amount := 88.0
	item.Observations = 1
	item.MainNetInflow = nil
	item.Inflow5D = nil
	item.Inflow10D = nil
	item.History = []model.CapitalFlowObservation{{TradeDate: item.ProviderDate, MainNetInflow: &amount}}
	if err := validateCapitalFlowSnapshot("600519.SH", item); err != nil {
		t.Fatalf("usable daily history should remain available without summary aggregates: %v", err)
	}
}

func TestCapitalFlowRetainsUsableHistoryWhenLatestSummaryIsMissing(t *testing.T) {
	item := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	today := time.Now().In(marketLocation()).AddDate(0, 0, -1).Format("2006-01-02")
	previous := time.Now().In(marketLocation()).AddDate(0, 0, -2).Format("2006-01-02")
	prior := 90.0
	item.ProviderDate = today
	item.MainNetInflow = nil
	item.Inflow5D = nil
	item.Inflow10D = nil
	item.Observations = 2
	item.History = []model.CapitalFlowObservation{
		{TradeDate: today},
		{TradeDate: previous, MainNetInflow: &prior},
	}
	provider := &capitalFlowFallbackTestProvider{name: "eastmoney", item: item}
	got, cacheHit, err := capitalFlowServiceForFallbackTest(provider).CapitalFlow(context.Background(), "600519.SH")
	if err != nil || cacheHit {
		t.Fatalf("CapitalFlow returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || len(got.History) != 2 || got.History[1].MainNetInflow == nil ||
		*got.History[1].MainNetInflow != prior || got.MainNetInflow != nil {
		t.Fatalf("usable partial history should survive a missing latest summary: %+v", got)
	}
}

func TestCapitalFlowPrefersValidOverDegraded(t *testing.T) {
	degraded := &capitalFlowFallbackTestProvider{name: "eastmoney", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)}
	valid := &capitalFlowFallbackTestProvider{name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityValid)}

	got, hit, err := capitalFlowServiceForFallbackTest(degraded, valid).CapitalFlow(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("CapitalFlow returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.QualityStatus != model.QualityValid {
		t.Fatalf("valid fallback must win over an earlier degraded result, got %+v", got)
	}
	if degraded.calls != 1 || valid.calls != 1 {
		t.Fatalf("degraded candidate must not stop fallback, calls=%d/%d", degraded.calls, valid.calls)
	}
}

func TestCapitalFlowSelectsMoreCompleteDegradedCandidate(t *testing.T) {
	partialItem := capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)
	partialItem.Inflow5D, partialItem.Inflow10D = nil, nil
	partialItem.Observations = 1
	fullItem := capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded)
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: partialItem}
	second := &capitalFlowFallbackTestProvider{name: "miaoxiang", item: fullItem}

	got, hit, err := capitalFlowServiceForFallbackTest(first, second).CapitalFlow(context.Background(), "600519.SH")
	if err != nil || hit {
		t.Fatalf("CapitalFlow returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "miaoxiang" || got.Inflow5D == nil || got.Inflow10D == nil {
		t.Fatalf("more complete degraded candidate should win after fallback exhaustion, got %+v", got)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("both degraded sources should be evaluated, calls=%d/%d", first.calls, second.calls)
	}
}

func TestCapitalFlowCacheIsScopedToProviderChain(t *testing.T) {
	mem := newMemoryCache()
	first := &capitalFlowFallbackTestProvider{name: "eastmoney", item: capitalFlowFallbackItemForTest("eastmoney", model.QualityDegraded)}
	second := &capitalFlowFallbackTestProvider{name: "miaoxiang", item: capitalFlowFallbackItemForTest("miaoxiang", model.QualityDegraded)}
	svc := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetCapitalFlowProviders([]provider.CapitalFlowProvider{first, second})
	if _, hit, err := svc.CapitalFlow(context.Background(), "600519.SH"); err != nil || hit {
		t.Fatalf("initial chain lookup hit=%v err=%v", hit, err)
	}

	changedChain := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	changedChain.SetCapitalFlowProviders([]provider.CapitalFlowProvider{first})
	if _, hit, err := changedChain.CapitalFlow(context.Background(), "600519.SH"); err != nil || hit {
		t.Fatalf("changed provider chain must not reuse the previous chain cache: hit=%v err=%v", hit, err)
	}
	if first.calls != 2 {
		t.Fatalf("changed provider chain should fetch again, eastmoney calls=%d", first.calls)
	}
}
