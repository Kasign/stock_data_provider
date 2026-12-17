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

type fundamentalsFallbackTestProvider struct {
	name     string
	snapshot *model.FundamentalsSnapshot
	err      error
	calls    int
}

type fundamentalsStatementFallbackTestProvider struct {
	name     string
	sections []model.FundamentalSection
	err      error
	calls    int
}

func (p *fundamentalsStatementFallbackTestProvider) Name() string { return p.name }

func (p *fundamentalsStatementFallbackTestProvider) FetchFundamentalStatements(_ context.Context, symbol string, year, quarter int) ([]model.FundamentalSection, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	return append([]model.FundamentalSection(nil), p.sections...), nil
}

func (p *fundamentalsFallbackTestProvider) Name() string { return p.name }

func (p *fundamentalsFallbackTestProvider) FetchFundamentals(_ context.Context, symbol string, year, quarter int) (*model.FundamentalsSnapshot, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	if p.snapshot == nil {
		return nil, errors.New("test fundamentals snapshot is nil")
	}
	out := *p.snapshot
	out.Symbol = symbol
	out.Year = year
	out.Quarter = quarter
	out.Sections = append([]model.FundamentalSection(nil), p.snapshot.Sections...)
	for index := range out.Sections {
		out.Sections[index].Metrics = append([]model.FundamentalMetric(nil), p.snapshot.Sections[index].Metrics...)
	}
	return &out, nil
}

func fundamentalsFallbackService(providers ...provider.FundamentalsProvider) *DataService {
	svc := NewWithCapabilities(nil, nil, nil, cache.NewDisabled(), nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetFundamentalsProviders(providers)
	return svc
}

func unknownFundamentalsFallbackSnapshot(source string) *model.FundamentalsSnapshot {
	item := validFundamentalsSnapshotForTest()
	item.Source = source
	setFundamentalsUnknownQuality(item)
	return item
}


func TestFundamentalsAttachesTushareStatementsToSelectedBaostockSnapshot(t *testing.T) {
	const sourceVersion = "tushare-fundamentals-statements-multiversion-v2"
	periodDate := fundamentalPeriodEnd(2026, 2)
	makeStatementSection := func(category, reportType string, metricKey string, value float64) model.FundamentalSection {
		metric := model.FundamentalMetric{Key: metricKey, Name: metricKey, Value: value, Unit: "CNY", SourceField: metricKey}
		publicationDate := "2026-08-30"
		version := model.FundamentalStatementVersion{
			ReportType: reportType, AnnouncementDate: "2026-08-29", ActualAnnouncementDate: publicationDate,
			PublicationDate: publicationDate, VersionKey: category + "|" + periodDate + "|" + reportType + "|20260829|20260830",
			ContentHash: strings.Repeat("a", 64), Metrics: []model.FundamentalMetric{metric}, QualityStatus: model.QualityValid,
		}
		return model.FundamentalSection{
			Source: "tushare", SourceVersion: sourceVersion, Category: category, ReportDate: periodDate,
			PublicationDate: publicationDate, ReportType: reportType, PreferredReportType: reportType,
			AnnouncementDate: "2026-08-29", ActualAnnouncementDate: publicationDate,
			VersionKey: version.VersionKey, HasData: true, Metrics: []model.FundamentalMetric{metric},
			Versions: []model.FundamentalStatementVersion{version}, QualityStatus: model.QualityValid,
		}
	}
	statements := &fundamentalsStatementFallbackTestProvider{
		name: "tushare",
		sections: []model.FundamentalSection{
			makeStatementSection("income_statement", "2", "total_revenue", 100),
			makeStatementSection("balance_sheet", "1", "total_assets", 200),
			makeStatementSection("cash_flow_statement", "2", "n_cashflow_act", 300),
		},
	}
	baseSnapshot := validFundamentalsSnapshotForTest()
	baseSnapshot.Source = "baostock"
	base := &fundamentalsFallbackTestProvider{name: "baostock", snapshot: baseSnapshot}
	mem := newMemoryCache()
	svc := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetFundamentalsProviders([]provider.FundamentalsProvider{base})
	svc.SetFundamentalStatementProviders([]provider.FundamentalStatementsProvider{statements})

	got, hit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || hit {
		t.Fatalf("Fundamentals returned cacheHit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "baostock" || got.QualityStatus != model.QualityValid || len(got.Sections) != 9 {
		t.Fatalf("selected base snapshot should retain its source and include three statement sections: %+v", got)
	}
	for _, section := range got.Sections {
		if isFundamentalStatementCategory(section.Category) {
			if section.Source != "tushare" || section.SourceVersion != sourceVersion || len(section.Versions) != 1 {
				t.Fatalf("statement section must retain Tushare provenance and version: %+v", section)
			}
			if section.FetchedAt == nil || section.SystemObservedAt == nil ||
				section.SystemObservedAt.Before(*section.FetchedAt) {
				t.Fatalf("statement section must retain ordered local fetch/observation times: %+v", section)
			}
		}
	}
	if statements.calls != 1 {
		t.Fatalf("expected one independent Tushare statement collection, got %d", statements.calls)
	}

	cached, cacheHit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || !cacheHit || cached == nil || statements.calls != 1 {
		t.Fatalf("cached statement attempt should not re-fetch the Provider: hit=%v calls=%d err=%v", cacheHit, statements.calls, err)
	}
}


func TestFundamentalsInvalidOptionalStatementProviderDoesNotBlockBaseSnapshot(t *testing.T) {
	baseSnapshot := validFundamentalsSnapshotForTest()
	baseSnapshot.Source = "baostock"
	base := &fundamentalsFallbackTestProvider{name: "baostock", snapshot: baseSnapshot}
	invalidSections := []model.FundamentalSection{
		{Source: "wrong-provider", SourceVersion: "wrong-v1", Category: "income_statement", ReportDate: fundamentalPeriodEnd(2026, 2)},
		{Source: "tushare", SourceVersion: "tushare-fundamentals-statements-multiversion-v2", Category: "balance_sheet", ReportDate: fundamentalPeriodEnd(2026, 2)},
		{Source: "tushare", SourceVersion: "tushare-fundamentals-statements-multiversion-v2", Category: "cash_flow_statement", ReportDate: fundamentalPeriodEnd(2026, 2)},
	}
	statements := &fundamentalsStatementFallbackTestProvider{name: "tushare", sections: invalidSections}
	svc := NewWithCapabilities(nil, nil, nil, nil, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetFundamentalsProviders([]provider.FundamentalsProvider{base})
	svc.SetFundamentalStatementProviders([]provider.FundamentalStatementsProvider{statements})

	got, _, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil {
		t.Fatalf("invalid optional statement evidence must not block the valid base snapshot: %v", err)
	}
	if got == nil || !got.HasData || got.Source != "baostock" || got.QualityStatus != model.QualityDegraded || len(got.Sections) != 6 {
		t.Fatalf("base metrics should remain available with degraded statement diagnostics: %+v", got)
	}
	foundInvalidResponseReason := false
	for _, reason := range got.QualityReasons {
		if reason == "fundamental_statements_provider_invalid_response:tushare:invalid_source_attribution" {
			foundInvalidResponseReason = true
			break
		}
	}
	if !foundInvalidResponseReason {
		t.Fatalf("invalid optional provider response should be diagnosed: %+v", got.QualityReasons)
	}
}

func TestFundamentalsFallsBackFromUnknownQualityMetricsToUsableProvider(t *testing.T) {
	unknown := &fundamentalsFallbackTestProvider{
		name: "baostock", snapshot: unknownFundamentalsFallbackSnapshot("baostock"),
	}
	usableSnapshot := validFundamentalsSnapshotForTest()
	usableSnapshot.Source = "tushare"
	usable := &fundamentalsFallbackTestProvider{name: "tushare", snapshot: usableSnapshot}
	svc := fundamentalsFallbackService(unknown, usable)

	got, cacheHit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || cacheHit {
		t.Fatalf("Fundamentals returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.Source != "tushare" || got.QualityStatus != model.QualityValid {
		t.Fatalf("expected point-in-time usable provider after unknown-quality metrics, got %+v", got)
	}
	if unknown.calls != 1 || usable.calls != 1 {
		t.Fatalf("expected both providers to be tried, baostock=%d tushare=%d", unknown.calls, usable.calls)
	}
}

func TestFundamentalsPrefersLaterValidProviderOverDegradedPrimary(t *testing.T) {
	degraded := validFundamentalsSnapshotForTest()
	degraded.Source = "baostock"
	degraded.QualityStatus = model.QualityDegraded
	degraded.QualityReasons = []string{"test_publication_evidence_incomplete"}
	for i := range degraded.Sections {
		degraded.Sections[i].QualityStatus = model.QualityDegraded
		degraded.Sections[i].QualityReasons = []string{"test_publication_evidence_incomplete"}
	}
	valid := validFundamentalsSnapshotForTest()
	valid.Source = "tushare"
	first := &fundamentalsFallbackTestProvider{name: "baostock", snapshot: degraded}
	second := &fundamentalsFallbackTestProvider{name: "tushare", snapshot: valid}

	got, hit, err := fundamentalsFallbackService(first, second).Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || hit {
		t.Fatalf("Fundamentals returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "tushare" || got.QualityStatus != model.QualityValid {
		t.Fatalf("expected later valid provider over degraded primary, got %+v", got)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("expected both providers to be tried, calls=%d/%d", first.calls, second.calls)
	}
}

func TestFundamentalsKeepsUnknownCandidateWithMoreMetricCoverage(t *testing.T) {
	more := unknownFundamentalsFallbackSnapshot("baostock")
	less := unknownFundamentalsFallbackSnapshot("tushare")
	for index := range less.Sections {
		if index >= 2 {
			less.Sections[index].HasData = false
			less.Sections[index].Metrics = []model.FundamentalMetric{}
			less.Sections[index].QualityReasons = []string{"test_section_metrics_unavailable"}
		}
	}
	less.HasData = true
	failed := &fundamentalsFallbackTestProvider{name: "third-source", err: errors.New("test source unavailable")}
	first := &fundamentalsFallbackTestProvider{name: "baostock", snapshot: more}
	second := &fundamentalsFallbackTestProvider{name: "tushare", snapshot: less}
	svc := fundamentalsFallbackService(first, second, failed)

	got, hit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || hit {
		t.Fatalf("Fundamentals returned hit=%v err=%v", hit, err)
	}
	if got == nil || got.Source != "baostock" || got.QualityStatus != model.QualityUnknown {
		t.Fatalf("expected the fuller unknown fundamentals snapshot, got %+v", got)
	}
	metricCount := 0
	for _, section := range got.Sections {
		metricCount += len(section.Metrics)
	}
	if metricCount != 6 || first.calls != 1 || second.calls != 1 || failed.calls != 1 {
		t.Fatalf("expected six metrics from the best candidate and all Providers tried, metrics=%d calls=%d/%d/%d", metricCount, first.calls, second.calls, failed.calls)
	}
}

func TestFundamentalsUnknownQualityMetricsAreReturnedOnlyAfterFallbackExhaustion(t *testing.T) {
	unknown := &fundamentalsFallbackTestProvider{
		name: "baostock", snapshot: unknownFundamentalsFallbackSnapshot("baostock"),
	}
	failed := &fundamentalsFallbackTestProvider{name: "tushare", err: errors.New("test endpoint unavailable")}
	svc := fundamentalsFallbackService(unknown, failed)

	got, cacheHit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || cacheHit {
		t.Fatalf("Fundamentals returned cacheHit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.QualityStatus != model.QualityUnknown || !got.HasData {
		t.Fatalf("expected unknown-quality metrics only after fallback exhaustion, got %+v", got)
	}
	found := false
	for _, reason := range got.QualityReasons {
		if reason == "fundamentals_fallback_exhausted_without_usable_quality" {
			found = true
		}
	}
	if !found || unknown.calls != 1 || failed.calls != 1 {
		t.Fatalf("missing fallback exhaustion marker or incomplete provider fallback: reasons=%v unknown=%d failed=%d", got.QualityReasons, unknown.calls, failed.calls)
	}
}

func TestFundamentalsOldUnknownMetricsCacheDoesNotBlockProviderFallback(t *testing.T) {
	legacy := unknownFundamentalsFallbackSnapshot("baostock")
	legacy.FetchedAt = time.Now().UTC()
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	mem := newMemoryCache()
	mem.values["md:v1:fundamentals:600519.SH:2026:2"] = encoded
	usableSnapshot := validFundamentalsSnapshotForTest()
	usableSnapshot.Source = "tushare"
	usable := &fundamentalsFallbackTestProvider{name: "tushare", snapshot: usableSnapshot}
	other := &fundamentalsFallbackTestProvider{name: "baostock", snapshot: legacy}
	svc := NewWithCapabilities(nil, nil, nil, mem, nil, time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil)
	svc.SetFundamentalsProviders([]provider.FundamentalsProvider{other, usable})

	got, cacheHit, err := svc.Fundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil || cacheHit {
		t.Fatalf("legacy unknown metrics cache must not short-circuit fallback: hit=%v err=%v", cacheHit, err)
	}
	if got == nil || got.Source != "tushare" || got.QualityStatus != model.QualityValid || usable.calls != 1 {
		t.Fatalf("expected usable provider after bypassing old unknown cache: %+v calls=%d", got, usable.calls)
	}
}
