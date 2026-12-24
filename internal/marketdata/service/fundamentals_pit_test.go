package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

func TestFundamentalsAsOfRequiresRevisionStorage(t *testing.T) {
	svc := &DataService{}
	_, err := svc.FundamentalsAsOf(nil, "600519.SH", 2025, 4, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, ErrFundamentalsAsOfUnavailable) {
		t.Fatalf("expected explicit unavailable-storage error, got %v", err)
	}
}

func TestFundamentalsAsOfDoesNotCompareDatabaseCutoffWithApplicationClock(t *testing.T) {
	svc := &DataService{}
	asOf := time.Now().UTC().Add(time.Hour)
	_, err := svc.FundamentalsAsOf(context.Background(), "600519.SH", 2025, 4, asOf)
	if !errors.Is(err, ErrFundamentalsAsOfUnavailable) {
		t.Fatalf("non-zero research cutoff must proceed to PIT storage lookup without application-clock comparison, got %v", err)
	}
}

func TestFundamentalsSectionRevisionTimeUnknownOverridesPublicationDate(t *testing.T) {
	section := model.FundamentalSection{
		PublicationDate: "2026-12-11", HasData: true,
		QualityReasons: []string{"source_revision_time_unknown"},
	}
	if !fundamentalsSectionRevisionTimeUnknown(section) {
		t.Fatal("source revision-time uncertainty must block PIT even when publication_date exists")
	}
}

func TestFilterFundamentalsSnapshotAsOfExcludesUnprovenPublications(t *testing.T) {
	asOf := time.Date(2026, 8, 20, 10, 0, 0, 0, time.UTC)
	snapshot := &model.FundamentalsSnapshot{
		Symbol: "600519.SH", Year: 2025, Quarter: 4, HasData: true, QualityStatus: model.QualityDegraded,
		Sections: []model.FundamentalSection{
			{Category: "profitability", PublicationDate: "2026-08-19", HasData: true, QualityStatus: model.QualityDegraded,
				Metrics: []model.FundamentalMetric{{Key: "roe", Name: "净资产收益率", Value: 0.12, Unit: "ratio", SourceField: "roe"}}},
			{Category: "growth", PublicationDate: "2026-08-20", HasData: true, QualityStatus: model.QualityDegraded,
				Metrics: []model.FundamentalMetric{{Key: "growth", Name: "营收增长率", Value: 0.08, Unit: "ratio", SourceField: "growth"}}},
			{Category: "cash_flow", PublicationDate: "", HasData: true, QualityStatus: model.QualityDegraded,
				Metrics: []model.FundamentalMetric{{Key: "cash", Name: "现金流", Value: 1, Unit: "CNY", SourceField: "cash"}}},
		},
	}
	filtered, usable := filterFundamentalsSnapshotAsOf(snapshot, asOf)
	if !usable || filtered == nil {
		t.Fatal("previously published section should keep partial PIT result usable")
	}
	if !filtered.Sections[0].HasData || len(filtered.Sections[0].Metrics) != 1 {
		t.Fatal("section published before as_of should remain available")
	}
	if filtered.Sections[1].HasData || len(filtered.Sections[1].Metrics) != 0 {
		t.Fatal("same-day disclosure must be excluded for an intraday cutoff without publication time")
	}
	if filtered.Sections[2].HasData || len(filtered.Sections[2].Metrics) != 0 {
		t.Fatal("undated disclosure must be excluded from strict PIT")
	}
	if filtered.QualityStatus != model.QualityDegraded {
		t.Fatalf("excluded sections must make PIT quality degraded, got %s", filtered.QualityStatus)
	}
}

func TestFilterFundamentalsSnapshotAsOfIncludesDateOnlyPublicationAtEndOfDay(t *testing.T) {
	asOf := time.Date(2026, 12, 11, 23, 59, 59, 0, marketLocation())
	snapshot := &model.FundamentalsSnapshot{
		Symbol: "600519.SH", Year: 2026, Quarter: 4, HasData: true, QualityStatus: model.QualityValid,
		Sections: []model.FundamentalSection{{
			Category: "profitability", PublicationDate: "2026-12-11", HasData: true, QualityStatus: model.QualityValid,
			Metrics: []model.FundamentalMetric{{Key: "roe", Name: "净资产收益率", Value: 0.12, Unit: "ratio", SourceField: "roe"}},
		}},
	}
	filtered, usable := filterFundamentalsSnapshotAsOf(snapshot, asOf)
	if !usable || filtered == nil || !filtered.Sections[0].HasData || len(filtered.Sections[0].Metrics) != 1 {
		t.Fatalf("date-only publication on the research date must be usable at end-of-day cutoff: filtered=%+v usable=%v", filtered, usable)
	}
}

func TestFilterFundamentalsSnapshotAsOfUsesExactAvailableAt(t *testing.T) {
	asOf := time.Date(2026, 8, 20, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	before := time.Date(2026, 8, 20, 9, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	after := time.Date(2026, 8, 20, 10, 0, 1, 0, time.FixedZone("CST", 8*60*60)).UTC()
	snapshot := &model.FundamentalsSnapshot{
		Symbol: "600519.SH", Year: 2025, Quarter: 4, HasData: true, QualityStatus: model.QualityDegraded,
		Sections: []model.FundamentalSection{
			{Category: "profitability", ReportDate: "2025-12-31", PublicationDate: "2026-08-20", AvailableAt: &before, HasData: true, QualityStatus: model.QualityDegraded,
				Metrics: []model.FundamentalMetric{{Key: "roe", Name: "净资产收益率", Value: 0.12, Unit: "ratio", SourceField: "roe"}}},
			{Category: "growth", ReportDate: "2025-12-31", PublicationDate: "2026-08-20", AvailableAt: &after, HasData: true, QualityStatus: model.QualityDegraded,
				Metrics: []model.FundamentalMetric{{Key: "growth", Name: "营收增长率", Value: 0.08, Unit: "ratio", SourceField: "growth"}}},
		},
	}
	filtered, usable := filterFundamentalsSnapshotAsOf(snapshot, asOf)
	if !usable || filtered == nil {
		t.Fatal("section available before as_of should keep the PIT result usable")
	}
	if !filtered.Sections[0].HasData || len(filtered.Sections[0].Metrics) != 1 {
		t.Fatal("same-day section available before as_of should remain available")
	}
	if filtered.Sections[1].HasData || len(filtered.Sections[1].Metrics) != 0 {
		t.Fatal("same-day section available after as_of must be excluded")
	}
}

func TestFilterFundamentalsSnapshotAsOfSelectsStatementVersionByPublicationDate(t *testing.T) {
	asOf := time.Date(2026, 12, 11, 23, 59, 59, 0, marketLocation())
	metric := func(value float64) []model.FundamentalMetric {
		return []model.FundamentalMetric{{Key: "total_revenue", Name: "营业总收入", Value: value, Unit: "CNY", SourceField: "total_revenue"}}
	}
	snapshot := &model.FundamentalsSnapshot{
		Symbol: "600519.SH", Year: 2026, Quarter: 3, HasData: true, QualityStatus: model.QualityValid,
		Sections: []model.FundamentalSection{{
			Category: "income_statement", ReportDate: "2026-09-30", HasData: true,
			PreferredReportType: "2", ReportType: "2", PublicationDate: "2026-12-12",
			Metrics:       metric(3),
			QualityStatus: model.QualityValid,
			Versions: []model.FundamentalStatementVersion{
				{ReportType: "2", PublicationDate: "2026-12-10", VersionKey: "income|2|20261210", ContentHash: strings.Repeat("a", 64), Metrics: metric(1), QualityStatus: model.QualityValid},
				{ReportType: "2", PublicationDate: "2026-12-12", VersionKey: "income|2|20261212", ContentHash: strings.Repeat("b", 64), Metrics: metric(3), QualityStatus: model.QualityValid},
				{ReportType: "5", PublicationDate: "2026-12-10", VersionKey: "income|5|20261210", ContentHash: strings.Repeat("c", 64), Metrics: metric(0.9), QualityStatus: model.QualityValid},
			},
		}},
	}
	filtered, usable := filterFundamentalsSnapshotAsOf(snapshot, asOf)
	if !usable || filtered == nil {
		t.Fatal("published statement versions should remain usable at the end-of-day cutoff")
	}
	section := filtered.Sections[0]
	if !section.HasData || section.ReportType != "2" || section.PublicationDate != "2026-12-10" ||
		len(section.Metrics) != 1 || section.Metrics[0].Value != 1 {
		t.Fatalf("PIT must select the preferred report type's latest version not later than cutoff: %+v", section)
	}
	if len(section.Versions) != 2 {
		t.Fatalf("cutoff must retain both eligible report types and exclude the later version, got %d versions", len(section.Versions))
	}
	if filtered.QualityStatus != model.QualityValid {
		t.Fatalf("a later source revision is a normal PIT exclusion and must not degrade the earlier valid result: %s", filtered.QualityStatus)
	}

	intraday := time.Date(2026, 12, 11, 14, 0, 0, 0, marketLocation())
	snapshot.Sections[0].Versions = append(snapshot.Sections[0].Versions, model.FundamentalStatementVersion{
		ReportType: "2", PublicationDate: "2026-12-11", VersionKey: "income|2|20261211",
		ContentHash: strings.Repeat("d", 64), Metrics: metric(2), QualityStatus: model.QualityValid,
	})
	intradayFiltered, intradayUsable := filterFundamentalsSnapshotAsOf(snapshot, intraday)
	if !intradayUsable || intradayFiltered.Sections[0].Metrics[0].Value != 1 {
		t.Fatalf("date-only same-day report version must not enter an intraday cutoff: %+v", intradayFiltered)
	}
}

func TestMergeFundamentalStatementVersionsPreservesPreviouslyObservedRows(t *testing.T) {
	makeSnapshot := func(publicationDate, versionKey, hash string, value float64) model.FundamentalsSnapshot {
		categories := []string{"profitability", "operating", "growth", "solvency", "cash_flow", "dupont"}
		sections := make([]model.FundamentalSection, 0, 7)
		for _, category := range categories {
			sections = append(sections, model.FundamentalSection{
				Category: category, Metrics: []model.FundamentalMetric{}, QualityStatus: model.QualityUnknown,
			})
		}
		metric := model.FundamentalMetric{Key: "total_revenue", Name: "营业总收入", Value: value, Unit: "CNY", SourceField: "total_revenue"}
		version := model.FundamentalStatementVersion{
			ReportType: "2", AnnouncementDate: publicationDate, ActualAnnouncementDate: publicationDate,
			PublicationDate: publicationDate, VersionKey: versionKey, ContentHash: hash,
			Metrics: []model.FundamentalMetric{metric}, QualityStatus: model.QualityValid,
		}
		sections = append(sections, model.FundamentalSection{
			Category: "income_statement", ReportDate: "2026-09-30", PublicationDate: publicationDate,
			ReportType: "2", PreferredReportType: "2", AnnouncementDate: publicationDate,
			ActualAnnouncementDate: publicationDate, VersionKey: versionKey,
			HasData: true, Metrics: []model.FundamentalMetric{metric}, Versions: []model.FundamentalStatementVersion{version},
			QualityStatus: model.QualityValid,
		})
		return model.FundamentalsSnapshot{
			Symbol: "600519.SH", Year: 2026, Quarter: 3, HasData: true, Sections: sections,
			Source: "tushare", SourceVersion: "tushare-fundamentals-statements-multiversion-v2",
			FetchedAt: time.Now().UTC(), QualityStatus: model.QualityDegraded,
		}
	}
	first := makeSnapshot("2026-10-30", "income|2|20261030", strings.Repeat("a", 64), 1)
	second := makeSnapshot("2026-11-15", "income|2|20261115", strings.Repeat("b", 64), 2)
	snapshots := []model.FundamentalsSnapshot{first, second}
	conflicts := mergeFundamentalStatementVersions(snapshots, "600519.SH", 2026, 3, time.Now().UTC())
	if len(conflicts) != 0 {
		t.Fatalf("different announcement dates should be preserved as separate source versions, got conflicts=%v", conflicts)
	}
	for index := range snapshots {
		for _, section := range snapshots[index].Sections {
			if section.Category == "income_statement" && len(section.Versions) != 2 {
				t.Fatalf("snapshot %d did not receive the complete persisted version set: %+v", index, section.Versions)
			}
		}
	}

	conflicting := makeSnapshot("2026-10-30", "income|2|20261030", strings.Repeat("c", 64), 3)
	conflictSnapshots := []model.FundamentalsSnapshot{first, conflicting}
	conflicts = mergeFundamentalStatementVersions(conflictSnapshots, "600519.SH", 2026, 3, time.Now().UTC())
	if !conflicts["tushare\x00tushare-fundamentals-statements-multiversion-v2\x00income_statement"] {
		t.Fatalf("same source version identity with different content must be reported as ambiguous: %v", conflicts)
	}
}

func TestFundamentalsAsOfReadsHistoricalRevisionFromMariaDB(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	const symbol = "600519.SH"
	const year, quarter = 2025, 4
	const source = "fundamentals-pit-integration"
	publicationDate := "2026-03-20"
	firstAvailableAt := time.Date(2026, 3, 20, 15, 0, 0, 0, marketLocation())
	secondAvailableAt := time.Date(2026, 3, 20, 16, 0, 0, 0, marketLocation())

	makeSnapshot := func(value float64, availableAt time.Time) *model.FundamentalsSnapshot {
		categories := []string{"profitability", "operating", "growth", "solvency", "cash_flow", "dupont"}
		sections := make([]model.FundamentalSection, 0, len(categories))
		for _, category := range categories {
			section := model.FundamentalSection{
				Category: category, ReportDate: "2025-12-31",
				HasData: false, Metrics: []model.FundamentalMetric{},
				QualityStatus: model.QualityUnknown,
			}
			if category == "profitability" {
				section.PublicationDate = publicationDate
				section.AvailableAt = &availableAt
				section.HasData = true
				section.QualityStatus = model.QualityDegraded
				section.Metrics = []model.FundamentalMetric{{
					Key: "roe", Name: "净资产收益率", Value: value,
					Unit: "ratio", SourceField: "roe",
				}}
			}
			sections = append(sections, section)
		}
		return &model.FundamentalsSnapshot{
			Symbol: symbol, Year: year, Quarter: quarter, HasData: true,
			Sections: sections, Source: source, SourceVersion: "integration-v1",
			FetchedAt: time.Now().UTC(), QualityStatus: model.QualityDegraded,
		}
	}

	if err := store.SaveFundamentals(ctx, makeSnapshot(0.12, firstAvailableAt)); err != nil {
		t.Fatalf("save first fundamentals revision: %v", err)
	}
	firstAsOf := firstAvailableAt.Add(30 * time.Minute).UTC()

	// 同一报告期、同一来源出现修订后，较早 as_of 必须仍返回当时已观察的版本。
	time.Sleep(3 * time.Millisecond)
	if err := store.SaveFundamentals(ctx, makeSnapshot(0.15, secondAvailableAt)); err != nil {
		t.Fatalf("save revised fundamentals snapshot: %v", err)
	}
	latestAsOf := secondAvailableAt.Add(time.Minute).UTC()

	service := &DataService{store: store}
	historical, err := service.FundamentalsAsOf(ctx, symbol, year, quarter, firstAsOf)
	if err != nil {
		t.Fatalf("read historical fundamentals revision: %v", err)
	}
	if historical.Sections[0].Metrics[0].Value != 0.12 {
		t.Fatalf("historical as_of must restore first observed value 0.12, got %+v", historical.Sections[0])
	}
	if historical.SystemObservedAt == nil || !historical.SystemObservedAt.After(firstAsOf) {
		t.Fatalf("late collection time must be retained as audit metadata without blocking historical read: %+v", historical.SystemObservedAt)
	}

	latest, err := service.FundamentalsAsOf(ctx, symbol, year, quarter, latestAsOf)
	if err != nil {
		t.Fatalf("read latest fundamentals revision: %v", err)
	}
	if latest.Sections[0].Metrics[0].Value != 0.15 {
		t.Fatalf("latest as_of must return revised value 0.15, got %+v", latest.Sections[0])
	}

	// 两个不同内容版本拥有相同来源业务时间时，不能按 recorded_at 猜测哪一个是历史版本。
	if err := store.SaveFundamentals(ctx, makeSnapshot(0.16, secondAvailableAt)); err != nil {
		t.Fatalf("save ambiguous same-time fundamentals revision: %v", err)
	}
	ambiguous, err := service.FundamentalsAsOf(ctx, symbol, year, quarter, latestAsOf)
	if !errors.Is(err, ErrFundamentalsAsOfAmbiguous) || ambiguous != nil {
		t.Fatalf("same-time conflicting source revisions must be unavailable, snapshot=%+v err=%v", ambiguous, err)
	}

	// 同一来源出现有数据但完全缺少来源可用时间的后续修订时，不能回退到旧版本。
	const unknownSource = "fundamentals-pit-unknown"
	const unknownSymbol = "000001.SZ"
	knownRevision := makeSnapshot(0.12, firstAvailableAt)
	knownRevision.Symbol = unknownSymbol
	knownRevision.Source = unknownSource
	knownRevision.SourceVersion = "known-v1"
	if err := store.SaveFundamentals(ctx, knownRevision); err != nil {
		t.Fatalf("save known fundamentals revision: %v", err)
	}
	knownCutoff := firstAvailableAt.Add(30 * time.Minute)
	knownHistorical, err := service.FundamentalsAsOf(ctx, unknownSymbol, year, quarter, knownCutoff)
	if err != nil || knownHistorical.Sections[0].Metrics[0].Value != 0.12 {
		t.Fatalf("known historical revision should be available before the unknown revision is added, snapshot=%+v err=%v", knownHistorical, err)
	}
	unknownRevision := makeSnapshot(0.18, secondAvailableAt)
	unknownRevision.Symbol = unknownSymbol
	unknownRevision.Source = unknownSource
	unknownRevision.SourceVersion = "unknown-v2"
	unknownRevision.Sections[0].PublicationDate = ""
	unknownRevision.Sections[0].AvailableAt = nil
	unknownRevision.Sections[0].QualityStatus = model.QualityDegraded
	unknownRevision.QualityStatus = model.QualityDegraded
	unknownRevision.FetchedAt = time.Now().UTC()
	if err := store.SaveFundamentals(ctx, unknownRevision); err != nil {
		t.Fatalf("save fundamentals revision with unknown business time: %v", err)
	}
	unknownCutoff := secondAvailableAt.Add(time.Hour)
	unavailable, err := service.FundamentalsAsOf(ctx, unknownSymbol, year, quarter, unknownCutoff)
	if !errors.Is(err, ErrFundamentalsAsOfAmbiguous) || unavailable != nil {
		t.Fatalf("unknown-time revision from selected source must block fallback to an older revision, snapshot=%+v err=%v", unavailable, err)
	}

	// BaoStock 的 pubDate 只标识财报发布日期；接口对同一报告期只返回最新修正口径，
	// 即使 pubDate 早于 cutoff，也不能证明当前内容版本当时已经公开。
	const latestOnlySource = "baostock"
	const latestOnlySymbol = "000003.SZ"
	latestOnlyRevision := makeSnapshot(0.21, firstAvailableAt)
	latestOnlyRevision.Symbol = latestOnlySymbol
	latestOnlyRevision.Source = latestOnlySource
	latestOnlyRevision.SourceVersion = "baostock-quarterly-financial-v1"
	latestOnlyRevision.Sections[0].AvailableAt = nil
	latestOnlyRevision.Sections[0].QualityStatus = model.QualityDegraded
	latestOnlyRevision.Sections[0].QualityReasons = []string{"source_revision_time_unknown"}
	latestOnlyRevision.QualityStatus = model.QualityDegraded
	if err := store.SaveFundamentals(ctx, latestOnlyRevision); err != nil {
		t.Fatalf("save latest-only BaoStock financial revision: %v", err)
	}
	latestOnlyCutoff := secondAvailableAt.Add(24 * time.Hour)
	latestOnly, err := service.FundamentalsAsOf(ctx, latestOnlySymbol, year, quarter, latestOnlyCutoff)
	if !errors.Is(err, ErrFundamentalsAsOfAmbiguous) || latestOnly != nil {
		t.Fatalf("BaoStock latest-only corrected content must not be admitted by pubDate alone, snapshot=%+v err=%v", latestOnly, err)
	}

	// 未知时间只屏蔽对应分区；同一修订中有明确来源时间的其他分区仍可使用。
	const partialSource = "fundamentals-pit-partial"
	const partialSymbol = "000002.SZ"
	partialKnown := makeSnapshot(0.11, firstAvailableAt)
	partialKnown.Symbol = partialSymbol
	partialKnown.Source = partialSource
	partialKnown.SourceVersion = "partial-known-v1"
	if err := store.SaveFundamentals(ctx, partialKnown); err != nil {
		t.Fatalf("save partial known fundamentals revision: %v", err)
	}
	partialRevision := makeSnapshot(0.19, secondAvailableAt)
	partialRevision.Symbol = partialSymbol
	partialRevision.Source = partialSource
	partialRevision.SourceVersion = "partial-unknown-v2"
	partialRevision.Sections[0].PublicationDate = ""
	partialRevision.Sections[0].AvailableAt = nil
	partialRevision.Sections[0].QualityStatus = model.QualityDegraded
	partialRevision.QualityStatus = model.QualityDegraded
	for index := range partialRevision.Sections {
		if partialRevision.Sections[index].Category == "growth" {
			partialRevision.Sections[index].PublicationDate = "2026-03-20"
			partialRevision.Sections[index].AvailableAt = &secondAvailableAt
			partialRevision.Sections[index].HasData = true
			partialRevision.Sections[index].QualityStatus = model.QualityDegraded
			partialRevision.Sections[index].Metrics = []model.FundamentalMetric{{
				Key: "revenue_growth", Name: "营收增长率", Value: 0.08, Unit: "ratio", SourceField: "revenue_growth",
			}}
		}
	}
	if err := store.SaveFundamentals(ctx, partialRevision); err != nil {
		t.Fatalf("save partial fundamentals revision: %v", err)
	}
	partial, err := service.FundamentalsAsOf(ctx, partialSymbol, year, quarter, unknownCutoff)
	if err != nil {
		t.Fatalf("known financial section should remain usable after another section is excluded: %v", err)
	}
	var profitabilityAvailable, growthAvailable bool
	for _, section := range partial.Sections {
		switch section.Category {
		case "profitability":
			profitabilityAvailable = section.HasData && len(section.Metrics) > 0
		case "growth":
			growthAvailable = section.HasData && len(section.Metrics) == 1 && section.Metrics[0].Value == 0.08
		}
	}
	if profitabilityAvailable || !growthAvailable {
		t.Fatalf("unknown-time profitability must not fall back to the older revision while dated growth remains usable: %+v", partial.Sections)
	}

	// 移除快照本地采集时间后，仍应按财务分区的来源业务时间完成历史读取。
	auditless := makeSnapshot(0.13, firstAvailableAt)
	auditless.Symbol = "000004.SZ"
	if err := store.SaveFundamentals(ctx, auditless); err != nil {
		t.Fatalf("save auditless fundamentals fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE market_data_fundamental_versions
SET metadata=JSON_REMOVE(metadata, '$.fetched_at', '$.system_observed_at')
WHERE symbol=? AND report_year=? AND report_quarter=? AND source=?`,
		auditless.Symbol, year, quarter, source); err != nil {
		t.Fatalf("remove local audit timestamps from fundamentals fixture: %v", err)
	}
	auditlessResult, err := service.FundamentalsAsOf(ctx, auditless.Symbol, year, quarter, firstAvailableAt.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("PIT rejected published fundamentals because local audit timestamps are absent: %v", err)
	}
	if !auditlessResult.FetchedAt.IsZero() || auditlessResult.SystemObservedAt != nil ||
		auditlessResult.RecordedAt == nil || auditlessResult.Sections[0].Metrics[0].Value != 0.13 {
		t.Fatalf("PIT should preserve available audit fields without requiring them for business eligibility: %+v", auditlessResult)
	}
}

func TestFundamentalsBusinessFingerprintIgnoresProviderProvenance(t *testing.T) {
	metric := model.FundamentalMetric{Key: "roe", Name: "净资产收益率", Value: 0.12, Unit: "ratio", SourceField: "roe"}
	base := &model.FundamentalsSnapshot{
		Source: "baostock", SourceVersion: "baostock-v1",
		Sections: []model.FundamentalSection{{
			Source: "baostock", SourceVersion: "baostock-v1",
			Category: "profitability", ReportDate: "2026-06-30", PublicationDate: "2026-08-30",
			HasData: true, Metrics: []model.FundamentalMetric{metric}, QualityStatus: model.QualityValid,
		}},
	}
	otherProvider := &model.FundamentalsSnapshot{
		Source: "tushare", SourceVersion: "tushare-v2",
		Sections: []model.FundamentalSection{{
			Source: "tushare", SourceVersion: "tushare-v2",
			Category: "profitability", ReportDate: "2026-06-30", PublicationDate: "2026-08-30",
			HasData: true, Metrics: []model.FundamentalMetric{metric}, QualityStatus: model.QualityValid,
		}},
	}
	if fundamentalsBusinessFingerprint(base.Sections) != fundamentalsBusinessFingerprint(otherProvider.Sections) {
		t.Fatal("provider provenance must not turn identical business facts into an ambiguous business fingerprint")
	}
}

func TestFundamentalsAsOfMergesPersistedStatementVersionsFromMariaDB(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	const symbol = "600519.SH"
	const year, quarter = 2025, 4
	makeSnapshot := func(publicationDate string, value float64) *model.FundamentalsSnapshot {
		categories := []string{"profitability", "operating", "growth", "solvency", "cash_flow", "dupont"}
		sections := make([]model.FundamentalSection, 0, 7)
		for _, category := range categories {
			sections = append(sections, model.FundamentalSection{
				Category: category, Metrics: []model.FundamentalMetric{}, QualityStatus: model.QualityUnknown,
			})
		}
		metric := model.FundamentalMetric{Key: "total_revenue", Name: "营业总收入", Value: value, Unit: "CNY", SourceField: "total_revenue"}
		versionKey := "income_statement|2025-12-31|2|" + publicationDate
		contentHash := strings.Repeat("a", 64)
		if publicationDate == "2026-03-25" {
			contentHash = strings.Repeat("b", 64)
		}
		version := model.FundamentalStatementVersion{
			ReportType: "2", AnnouncementDate: publicationDate, ActualAnnouncementDate: publicationDate,
			PublicationDate: publicationDate, VersionKey: versionKey, ContentHash: contentHash,
			Metrics: []model.FundamentalMetric{metric}, QualityStatus: model.QualityValid,
		}
		sectionFetchedAt := time.Now().UTC()
		sectionObservedAt := time.Now().UTC()
		sections = append(sections, model.FundamentalSection{
			Source: "tushare", SourceVersion: "tushare-fundamentals-statements-multiversion-v2",
			FetchedAt: &sectionFetchedAt, SystemObservedAt: &sectionObservedAt,
			Category: "income_statement", ReportDate: "2025-12-31", PublicationDate: publicationDate,
			ReportType: "2", PreferredReportType: "2", AnnouncementDate: publicationDate,
			ActualAnnouncementDate: publicationDate, VersionKey: versionKey,
			HasData: true, Metrics: []model.FundamentalMetric{metric}, Versions: []model.FundamentalStatementVersion{version},
			QualityStatus: model.QualityValid,
		})
		return &model.FundamentalsSnapshot{
			Symbol: symbol, Year: year, Quarter: quarter, HasData: true, Sections: sections,
			Source: "baostock", SourceVersion: "fixture-fundamentals-v1",
			FetchedAt: time.Now().UTC(), QualityStatus: model.QualityDegraded,
		}
	}
	if err := store.SaveFundamentals(ctx, makeSnapshot("2026-03-20", 0.12)); err != nil {
		t.Fatalf("save first statement version: %v", err)
	}
	if err := store.SaveFundamentals(ctx, makeSnapshot("2026-03-25", 0.18)); err != nil {
		t.Fatalf("save revised statement version: %v", err)
	}

	service := &DataService{store: store}
	beforeRevision := time.Date(2026, 3, 22, 23, 59, 59, 0, marketLocation())
	historical, err := service.FundamentalsAsOf(ctx, symbol, year, quarter, beforeRevision)
	if err != nil {
		t.Fatalf("read historical statement version: %v", err)
	}
	latestStatement := func(snapshot *model.FundamentalsSnapshot) *model.FundamentalSection {
		for index := range snapshot.Sections {
			if snapshot.Sections[index].Category == "income_statement" {
				return &snapshot.Sections[index]
			}
		}
		return nil
	}
	oldSection := latestStatement(historical)
	if oldSection == nil || len(oldSection.Metrics) != 1 || oldSection.Metrics[0].Value != 0.12 {
		t.Fatalf("historical cutoff must restore the first published statement values, got %+v", oldSection)
	}
	if oldSection.PublicationDate != "2026-03-20" || len(oldSection.Versions) != 1 {
		t.Fatalf("historical result must exclude the later revision but retain its own source version, got %+v", oldSection)
	}

	latestCutoff := time.Date(2026, 3, 27, 23, 59, 59, 0, marketLocation())
	latest, err := service.FundamentalsAsOf(ctx, symbol, year, quarter, latestCutoff)
	if err != nil {
		t.Fatalf("read latest statement version: %v", err)
	}
	latestSection := latestStatement(latest)
	if latestSection == nil || len(latestSection.Metrics) != 1 || latestSection.Metrics[0].Value != 0.18 ||
		latestSection.PublicationDate != "2026-03-25" || len(latestSection.Versions) != 2 {
		t.Fatalf("later snapshot must merge and preserve both persisted statement versions: %+v", latestSection)
	}

	unknownSnapshot := makeSnapshot("2026-03-20", 0.12)
	unknownSnapshot.Symbol = "000001.SZ"
	unknownSnapshot.Sections[6].QualityStatus = model.QualityDegraded
	unknownSnapshot.Sections[6].Versions = append(unknownSnapshot.Sections[6].Versions, model.FundamentalStatementVersion{
		ReportType: "2", VersionKey: "income_statement|2025-12-31|2|unknown",
		ContentHash: strings.Repeat("c", 64), Metrics: []model.FundamentalMetric{{
			Key: "total_revenue", Name: "营业总收入", Value: 0.2, Unit: "CNY", SourceField: "total_revenue",
		}},
		QualityStatus: model.QualityUnknown, QualityReasons: []string{"statement_publication_date_missing"},
	})
	if err := store.SaveFundamentals(ctx, unknownSnapshot); err != nil {
		t.Fatalf("save statement version with unknown publication date: %v", err)
	}
	unknownCutoff := time.Date(2026, 3, 27, 23, 59, 59, 0, marketLocation())
	unavailable, err := service.FundamentalsAsOf(ctx, "000001.SZ", year, quarter, unknownCutoff)
	if !errors.Is(err, ErrFundamentalsAsOfAmbiguous) || unavailable != nil {
		t.Fatalf("unknown-time statement version must block fallback to an older dated version: snapshot=%+v err=%v", unavailable, err)
	}
}

func TestFundamentalsBusinessFingerprintIgnoresQualityMetadata(t *testing.T) {
	first := []model.FundamentalSection{
		{
			Category: "profitability", ReportDate: "2025-12-31", PublicationDate: "2026-03-20",
			HasData: true, QualityStatus: model.QualityValid,
			Metrics: []model.FundamentalMetric{
				{Key: "roe", Value: 0.12, Unit: "ratio", Name: "ROE", SourceField: "roe"},
				{Key: "roa", Value: 0.08, Unit: "ratio", Name: "ROA", SourceField: "roa"},
			},
		},
		{
			Category: "solvency", ReportDate: "2025-12-31", PublicationDate: "2026-03-20",
			HasData: true, QualityStatus: model.QualityValid,
			Metrics: []model.FundamentalMetric{
				{Key: "debt_ratio", Value: 0.31, Unit: "ratio", Name: "Debt Ratio", SourceField: "debtRatio"},
			},
		},
	}
	second := append([]model.FundamentalSection(nil), first...)
	for index := range second {
		second[index].Metrics = append([]model.FundamentalMetric(nil), first[index].Metrics...)
		second[index].QualityStatus = model.QualityDegraded
		second[index].QualityReasons = []string{"provider_partial"}
		for metricIndex := range second[index].Metrics {
			second[index].Metrics[metricIndex].Name = "provider display name"
			second[index].Metrics[metricIndex].SourceField = "provider_specific_field"
		}
	}
	second[0], second[1] = second[1], second[0]
	for index := range second {
		for left, right := 0, len(second[index].Metrics)-1; left < right; left, right = left+1, right-1 {
			second[index].Metrics[left], second[index].Metrics[right] = second[index].Metrics[right], second[index].Metrics[left]
		}
	}
	if fundamentalsBusinessFingerprint(first) != fundamentalsBusinessFingerprint(second) {
		t.Fatal("quality, provider labels, and input ordering must not turn identical financial facts into conflicting revisions")
	}
	second[1].Metrics[0].Value = 0.13
	if fundamentalsBusinessFingerprint(first) == fundamentalsBusinessFingerprint(second) {
		t.Fatal("different financial metric values must produce different business fingerprints")
	}
}

func TestFundamentalsAsOfNilReceiverReturnsUnavailable(t *testing.T) {
	var svc *DataService
	_, err := svc.FundamentalsAsOf(
		context.Background(),
		"600519.SH",
		2025,
		4,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	)
	if !errors.Is(err, ErrFundamentalsAsOfUnavailable) {
		t.Fatalf("expected explicit unavailable error for nil receiver, got %v", err)
	}
}
