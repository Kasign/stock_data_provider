package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

func TestNilDataServiceValuationsAsOfReturnsUnavailable(t *testing.T) {
	var svc *DataService
	_, err := svc.ValuationsAsOf(context.Background(), []string{"600519.SH"}, time.Now().UTC())
	if !errors.Is(err, ErrValuationsAsOfUnavailable) {
		t.Fatalf("nil DataService must return explicit unavailable error instead of panicking, got %v", err)
	}
}

func TestValuationsAsOfRequiresRevisionStorage(t *testing.T) {
	svc := &DataService{}
	_, err := svc.ValuationsAsOf(context.Background(), []string{"600519.SH"}, time.Now().UTC())
	if !errors.Is(err, ErrValuationsAsOfUnavailable) {
		t.Fatalf("expected explicit unavailable-storage error, got %v", err)
	}
}

func TestValuationsAsOfRejectsInvalidCutoffBeforeStorageAccess(t *testing.T) {
	svc := &DataService{}
	_, err := svc.ValuationsAsOf(context.Background(), []string{"600519.SH"}, time.Time{})
	if err == nil || errors.Is(err, ErrValuationsAsOfUnavailable) {
		t.Fatalf("zero as_of must be rejected before storage lookup, got %v", err)
	}
}

func TestValuationsAsOfDoesNotCompareDatabaseCutoffWithApplicationClock(t *testing.T) {
	svc := &DataService{}
	_, err := svc.ValuationsAsOf(context.Background(), []string{"600519.SH"}, time.Now().UTC().Add(time.Hour))
	if !errors.Is(err, ErrValuationsAsOfUnavailable) {
		t.Fatalf("non-zero research cutoff must proceed to PIT storage lookup without application-clock comparison, got %v", err)
	}
}

func TestValuationSnapshotEligibleAsOfUsesSourceBusinessTimeNotCollectionTime(t *testing.T) {
	asOf := time.Date(2026, 11, 6, 10, 0, 0, 0, marketLocation())
	providerTime := asOf.Add(-time.Minute)
	snapshot := validValuationsForFallbackTest("eastmoney")
	snapshot.FetchedAt = asOf.Add(-20 * time.Second)
	snapshot.Items[0].FetchedAt = asOf.Add(-10 * time.Second)
	snapshot.ProviderTimestamp = &providerTime
	snapshot.ProviderReportDate = asOf.Format("2006-01-02")
	// 即使缺少本地观察时间，只要来源业务时间明确且数据结构有效，仍可用于历史研究。
	snapshot.SystemObservedAt = nil

	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, snapshot, asOf, time.Now().UTC()) {
		t.Fatal("snapshot with all evidence at or before as_of should be eligible")
	}

	// 本地采集时间缺失或异常只能影响审计质量，不能覆盖已证明的来源业务时间。
	auditless := *snapshot
	auditless.FetchedAt = time.Time{}
	auditless.SystemObservedAt = nil
	auditless.Items = append([]model.ValuationItem(nil), snapshot.Items...)
	auditless.Items[0].FetchedAt = time.Time{}
	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, &auditless, asOf, time.Now().UTC()) {
		t.Fatal("missing local collection timestamps must not block source-timed historical valuation")
	}
	futureAudit := time.Now().UTC().Add(24 * time.Hour)
	auditFuture := *snapshot
	auditFuture.FetchedAt = futureAudit
	auditFuture.SystemObservedAt = &futureAudit
	auditFuture.Items = append([]model.ValuationItem(nil), snapshot.Items...)
	auditFuture.Items[0].FetchedAt = futureAudit
	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, &auditFuture, asOf, time.Now().UTC()) {
		t.Fatal("future local audit timestamps must not be used as historical business-time gates")
	}

	tests := []struct {
		name   string
		mutate func(*model.ValuationSnapshot)
	}{

		{name: "provider timestamp after cutoff", mutate: func(value *model.ValuationSnapshot) {
			after := asOf.Add(time.Nanosecond)
			value.ProviderTimestamp = &after
		}},
		{name: "provider report date after cutoff date", mutate: func(value *model.ValuationSnapshot) {
			value.ProviderReportDate = asOf.AddDate(0, 0, 1).Format("2006-01-02")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := *snapshot
			candidate.Items = append([]model.ValuationItem(nil), snapshot.Items...)
			test.mutate(&candidate)
			if valuationSnapshotEligibleAsOf([]string{"600519.SH"}, &candidate, asOf, time.Now().UTC()) {
				t.Fatal("snapshot with source business time after or missing at cutoff must be excluded")
			}
		})
	}
}

func TestValuationSnapshotEligibleAsOfUsesLatestMetricTimestampAsConservativeBound(t *testing.T) {
	asOf := time.Date(2026, 11, 6, 10, 0, 0, 0, marketLocation())
	snapshot := validValuationsForFallbackTest("hithink")
	providerTime := asOf.Add(-time.Minute)
	snapshot.ProviderTimestamp = &providerTime
	snapshot.ProviderReportDate = ""
	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, snapshot, asOf, time.Now().UTC()) {
		t.Fatal("latest timestamp across valuation metrics must conservatively bound all component update times")
	}
}

func TestValuationSourceUnknownAvailabilityBlocksSameSourceFallback(t *testing.T) {
	asOf := time.Date(2026, 11, 6, 10, 0, 0, 0, marketLocation())
	now := time.Now().UTC()
	known := validValuationsForFallbackTest("eastmoney")
	known.ProviderTimestamp = timePointerForValuationPITTest(asOf.Add(-time.Minute))
	known.ProviderReportDate = asOf.Format("2006-01-02")
	unknown := validValuationsForFallbackTest("eastmoney")
	unknown.ProviderTimestamp = nil
	unknown.ProviderReportDate = ""
	unknown.QualityStatus = model.QualityDegraded

	if validateValuationSnapshotAt([]string{"600519.SH"}, unknown, now) != nil {
		t.Fatal("unknown-time revision fixture must otherwise be structurally valid")
	}
	if !valuationSourceHasUnknownAvailabilityRevision(
		[]model.ValuationSnapshot{*known, *unknown}, "eastmoney", []string{"600519.SH"}, now,
	) {
		t.Fatal("a same-source revision without business-time evidence must block fallback to a known older revision")
	}
	if valuationSourceHasUnknownAvailabilityRevision(
		[]model.ValuationSnapshot{*known}, "eastmoney", []string{"600519.SH"}, now,
	) {
		t.Fatal("a source with only known-time revisions must remain eligible")
	}
}

func timePointerForValuationPITTest(value time.Time) *time.Time { return &value }

func TestValuationSnapshotEligibleAsOfAllowsLateCollectionAndRejectsDateOnlyIntraday(t *testing.T) {
	asOf := time.Date(2026, 11, 6, 10, 0, 0, 0, marketLocation())
	snapshot := validValuationsForFallbackTest("eastmoney")
	observedAt := asOf.Add(time.Hour)
	snapshot.SystemObservedAt = &observedAt
	snapshot.FetchedAt = observedAt
	snapshot.Items[0].FetchedAt = observedAt
	providerTime := asOf.Add(-time.Minute)
	snapshot.ProviderTimestamp = &providerTime
	snapshot.ProviderReportDate = asOf.Format("2006-01-02")
	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, snapshot, asOf, time.Now().UTC()) {
		t.Fatal("verified latest metric timestamp before cutoff must make late-collected valuation data eligible")
	}

	// 报告日期晚于来源更新时间时，不能仅凭较早时间戳把后续报告内容带入历史研究。
	inconsistent := *snapshot
	beforeReportDate := asOf.Add(-24 * time.Hour)
	inconsistent.ProviderTimestamp = &beforeReportDate
	if valuationSnapshotEligibleAsOf([]string{"600519.SH"}, &inconsistent, asOf, time.Now().UTC()) {
		t.Fatal("provider timestamp before provider report date must be rejected")
	}

	snapshot.ProviderTimestamp = nil
	if valuationSnapshotEligibleAsOf([]string{"600519.SH"}, snapshot, asOf, time.Now().UTC()) {
		t.Fatal("date-only same-day valuation must be unavailable for an intraday cutoff")
	}
	eodCutoff := time.Date(2026, 11, 6, 23, 59, 59, 0, marketLocation())
	if !valuationSnapshotEligibleAsOf([]string{"600519.SH"}, snapshot, eodCutoff, time.Now().UTC()) {
		t.Fatal("date-only valuation on the research date must be usable at the explicit end-of-day cutoff")
	}
}

func TestValuationsAsOfReadsHistoricalRevisionFromMariaDBWithoutProviderFallback(t *testing.T) {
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

	firstProviderTime := time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC)
	initial := validValuationsForFallbackTest("eastmoney")
	initial.ProviderTimestamp = &firstProviderTime
	// 仅有报告日期的估值按日期粒度进行 PIT；不同日期才能区分先后修订。
	initial.ProviderReportDate = "2026-12-10"
	source := &valuationFallbackTestProvider{name: "eastmoney", snapshot: initial}
	svc := NewWithCapabilities(
		nil, nil, nil, cache.NewDisabled(), store,
		time.Second, time.Second, 120, 2000, ResilienceConfig{}, nil,
	)
	svc.SetValuationProviders([]provider.ValuationProvider{source})

	first, hit, err := svc.Valuations(ctx, []string{"600519.SH"})
	if err != nil || hit {
		t.Fatalf("first Valuations hit=%v err=%v", hit, err)
	}
	if first.QualityStatus != model.QualityDegraded {
		t.Fatalf("fixture must retain degraded quality, got %s", first.QualityStatus)
	}
	firstValue := *first.Items[0].PETTM
	firstAsOf := time.Date(2026, 12, 10, 23, 59, 59, 0, marketLocation())

	time.Sleep(5 * time.Millisecond)
	revised := validValuationsForFallbackTest("eastmoney")
	secondProviderTime := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	revised.ProviderTimestamp = &secondProviderTime
	revised.ProviderReportDate = "2026-12-11"
	changed := firstValue + 1
	revised.Items[0].PETTM = &changed
	source.snapshot = revised
	latest, hit, err := svc.Valuations(ctx, []string{"600519.SH"})
	if err != nil || hit {
		t.Fatalf("revised Valuations hit=%v err=%v", hit, err)
	}
	if latest.Items[0].PETTM == nil || *latest.Items[0].PETTM != changed {
		t.Fatalf("live revised snapshot must expose the updated metric %v, got %+v", changed, latest.Items[0].PETTM)
	}
	latestAsOf := time.Date(2026, 12, 11, 23, 59, 59, 0, marketLocation())

	beforeFirst, err := svc.ValuationsAsOf(ctx, []string{"600519.SH"}, firstAsOf.Add(-time.Second))
	if !errors.Is(err, ErrValuationsAsOfNotFound) || beforeFirst != nil {
		t.Fatalf("as_of before first observation must be not-found, snapshot=%+v err=%v", beforeFirst, err)
	}
	historical, err := svc.ValuationsAsOf(ctx, []string{"600519.SH"}, firstAsOf)
	if err != nil {
		t.Fatalf("read first valuation revision: %v", err)
	}
	if historical.Items[0].PETTM == nil || *historical.Items[0].PETTM != firstValue {
		t.Fatalf("historical as_of must restore first observed value %v, got %+v", firstValue, historical.Items[0].PETTM)
	}
	if historical.SystemObservedAt == nil || !historical.SystemObservedAt.After(firstAsOf) {
		t.Fatalf("late collection time must be preserved as audit metadata: %+v", historical.SystemObservedAt)
	}
	if historical.QualityStatus != model.QualityDegraded {
		t.Fatalf("PIT read must preserve degraded source quality, got %s", historical.QualityStatus)
	}

	current, err := svc.ValuationsAsOf(ctx, []string{"600519.SH"}, latestAsOf)
	if err != nil {
		t.Fatalf("read latest valuation revision: %v", err)
	}
	if current.Items[0].PETTM == nil || *current.Items[0].PETTM != changed {
		t.Fatalf("latest as_of must return revised value %v, got %+v", changed, current.Items[0].PETTM)
	}

	// 同一来源时间下出现不同估值内容时，不能按 recorded_at 推断哪份修订先后。
	ambiguousRevision := validValuationsForFallbackTest("eastmoney")
	ambiguousRevision.ProviderTimestamp = &secondProviderTime
	ambiguousRevision.ProviderReportDate = "2026-12-11"
	ambiguousValue := changed + 1
	ambiguousRevision.Items[0].PETTM = &ambiguousValue
	source.snapshot = ambiguousRevision
	if _, hit, err := svc.Valuations(ctx, []string{"600519.SH"}); err != nil || hit {
		t.Fatalf("save same-time conflicting valuation revision hit=%v err=%v", hit, err)
	}
	ambiguous, err := svc.ValuationsAsOf(ctx, []string{"600519.SH"}, latestAsOf)
	if !errors.Is(err, ErrValuationsAsOfAmbiguous) || ambiguous != nil {
		t.Fatalf("same-time conflicting valuation versions must be unavailable, snapshot=%+v err=%v", ambiguous, err)
	}
	if source.calls != 3 {
		t.Fatalf("PIT reads must not call live Provider; total provider calls=%d", source.calls)
	}

	// 已公开的估值事实即使缺少快照和单项采集时间，也应可按来源时间读取。
	auditless := validValuationsForFallbackTest("eastmoney")
	auditless.RequestedSymbols = []string{"000001.SZ"}
	auditless.Items[0].Symbol = "000001.SZ"
	auditless.Items[0].Code = "000001"
	auditless.ProviderTimestamp = &firstProviderTime
	auditless.ProviderReportDate = "2026-12-10"
	if err := store.SaveValuations(ctx, auditless); err != nil {
		t.Fatalf("save auditless valuation fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE market_data_valuation_versions
SET metadata=JSON_REMOVE(metadata, '$.fetched_at', '$.system_observed_at', '$.items[0].fetched_at')
WHERE source=? AND JSON_UNQUOTE(JSON_EXTRACT(metadata, '$.requested_symbols[0]'))=?`,
		auditless.Source, "000001.SZ"); err != nil {
		t.Fatalf("remove local audit timestamps from valuation fixture: %v", err)
	}
	auditlessResult, err := svc.ValuationsAsOf(ctx, []string{"000001.SZ"}, firstAsOf)
	if err != nil {
		t.Fatalf("PIT rejected source-timed valuation because local audit timestamps are absent: %v", err)
	}
	if !auditlessResult.FetchedAt.IsZero() || auditlessResult.SystemObservedAt != nil ||
		!auditlessResult.Items[0].FetchedAt.IsZero() || auditlessResult.RecordedAt == nil {
		t.Fatalf("valuation PIT must preserve available database audit metadata without requiring local fetch timestamps: %+v", auditlessResult)
	}
}

func TestValuationBusinessFingerprintIgnoresAdapterAndAuditMetadata(t *testing.T) {
	first := validValuationsForFallbackTest("eastmoney")
	second := *first
	second.Items = append([]model.ValuationItem(nil), first.Items...)
	second.Source = "baostock"
	second.SourceVersion = "adapter-v2"
	second.FetchedAt = first.FetchedAt.Add(time.Hour)
	second.SystemObservedAt = &second.FetchedAt
	second.Items[0].Source = "baostock"
	second.Items[0].SourceVersion = "adapter-v2"
	second.Items[0].FetchedAt = second.FetchedAt
	if valuationBusinessFingerprint(first) != valuationBusinessFingerprint(&second) {
		t.Fatal("adapter and collection metadata must not create a different valuation business fingerprint")
	}
	changed := *second.Items[0].PETTM + 1
	second.Items[0].PETTM = &changed
	if valuationBusinessFingerprint(first) == valuationBusinessFingerprint(&second) {
		t.Fatal("different valuation metrics must produce different business fingerprints")
	}
}
