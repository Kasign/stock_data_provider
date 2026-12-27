package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestSecurityTradingStatusBusinessFingerprintIgnoresProviderMetadata(t *testing.T) {
	first := validSecurityTradingStatusSnapshotForPITTest()
	second := first
	second.Source = "baostock"
	second.SourceVersion = "baostock-v2"
	second.SecurityNameSource = "baostock"
	second.SecurityNameSourceVersion = "name-v2"
	second.RiskWarningSource = "baostock"
	second.RiskWarningSourceVersion = "risk-v2"
	second.ListingDateSource = "baostock"
	second.ListingDateSourceVersion = "listing-v2"
	second.SuspensionSource = "baostock"
	second.SuspensionSourceVersion = "suspension-v2"
	if securityTradingStatusBusinessFingerprint(&first) != securityTradingStatusBusinessFingerprint(&second) {
		t.Fatal("Provider identity and adapter metadata must not make identical status facts conflict")
	}
	second.SecurityName = "conflicting name"
	if securityTradingStatusBusinessFingerprint(&first) == securityTradingStatusBusinessFingerprint(&second) {
		t.Fatal("different business status values must produce different fingerprints")
	}
}

func TestSelectSecurityTradingStatusAsOfDetectsCrossSourceConflict(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	first := validSecurityTradingStatusSnapshotForPITTest()
	first.AvailableAt = &cutoff
	second := first
	second.Source = "baostock"
	second.SourceVersion = "baostock-status-v1"
	second.SecurityNameSource = "baostock"
	second.SecurityNameSourceVersion = "baostock-name-v1"
	second.RiskWarningSource = "baostock"
	second.RiskWarningSourceVersion = "baostock-risk-v1"
	second.ListingDateSource = "baostock"
	second.ListingDateSourceVersion = "baostock-listing-v1"
	second.SuspensionSource = "baostock"
	second.SuspensionSourceVersion = "baostock-suspension-v1"
	second.SecurityName = "conflicting name"
	selected, err := selectSecurityTradingStatusAsOf(
		[]model.SecurityTradingStatusSnapshot{first, second}, first.Symbol, first.TradeDate, cutoff, now,
	)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_conflict") {
		t.Fatalf("equal-priority conflicting Providers must be unavailable: selected=%+v err=%v", selected, err)
	}
}

func TestSelectSecurityTradingStatusAsOfUsesSourceBusinessTimeNotCollectionTime(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	availableAt := cutoff.Add(-time.Minute)
	candidate := validSecurityTradingStatusSnapshotForPITTest()
	candidate.AvailableAt = &availableAt
	candidate.FetchedAt = time.Time{}
	// 本地采集/观察时间缺失时仍按来源 AvailableAt 判断；不能把审计字段变成 PIT 准入条件。
	candidate.SystemObservedAt = nil

	selected, err := selectSecurityTradingStatusAsOf([]model.SecurityTradingStatusSnapshot{candidate}, candidate.Symbol, candidate.TradeDate, cutoff, now)
	if err != nil {
		t.Fatalf("late collection must not reject a source-available historical status: %v", err)
	}
	if selected == nil || selected.AvailableAt == nil || !selected.AvailableAt.Equal(availableAt) || selected.SystemObservedAt != nil {
		t.Fatalf("business availability must be preserved without requiring a local observation timestamp: %+v", selected)
	}
}

func TestSelectSecurityTradingStatusAsOfMarksMissingSourceTimeUnavailable(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	candidate := validSecurityTradingStatusSnapshotForPITTest()
	candidate.AvailableAt = nil
	candidate.SystemObservedAt = &now
	candidate.FetchedAt = now

	selected, err := selectSecurityTradingStatusAsOf([]model.SecurityTradingStatusSnapshot{candidate}, candidate.Symbol, candidate.TradeDate, cutoff, now)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_unknown") {
		t.Fatalf("missing source business time must be explicitly unavailable: selected=%+v err=%v", selected, err)
	}

	// 同一来源另有一条已知旧版本时，不能忽略未知时间的冲突修订并回退到旧状态。
	known := validSecurityTradingStatusSnapshotForPITTest()
	knownAvailableAt := cutoff.Add(-time.Minute)
	known.AvailableAt = &knownAvailableAt
	unknown := known
	unknown.AvailableAt = nil
	unknown.SecurityName = "可能已更正但时间未知"
	selected, err = selectSecurityTradingStatusAsOf(
		[]model.SecurityTradingStatusSnapshot{known, unknown}, known.Symbol, known.TradeDate, cutoff, now,
	)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_unknown_for_selected_source") {
		t.Fatalf("unknown same-source revision must block an older selected status: selected=%+v err=%v", selected, err)
	}

	// 本地采集时间缺失不能把来源可用时间未知的修订降格为可忽略记录。
	invalidUnknown := unknown
	invalidUnknown.FetchedAt = time.Time{}
	selected, err = selectSecurityTradingStatusAsOf(
		[]model.SecurityTradingStatusSnapshot{known, invalidUnknown}, known.Symbol, known.TradeDate, cutoff, now,
	)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_unknown_for_selected_source") {
		t.Fatalf("missing local collection time must not hide an unknown-time source revision: selected=%+v err=%v", selected, err)
	}
}

func TestSelectSecurityTradingStatusAsOfRejectsSourceTimeAfterCutoff(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	candidate := validSecurityTradingStatusSnapshotForPITTest()
	availableAt := cutoff.Add(time.Second)
	candidate.AvailableAt = &availableAt
	candidate.SystemObservedAt = &now
	candidate.FetchedAt = now

	selected, err := selectSecurityTradingStatusAsOf([]model.SecurityTradingStatusSnapshot{candidate}, candidate.Symbol, candidate.TradeDate, cutoff, now)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_after_research_cutoff") {
		t.Fatalf("source time after cutoff must be unavailable: selected=%+v err=%v", selected, err)
	}
}

func validSecurityTradingStatusSnapshotForPITTest() model.SecurityTradingStatusSnapshot {
	return model.SecurityTradingStatusSnapshot{
		Symbol: "600519.SH", TradeDate: "2026-12-11",
		RiskWarningStatus: model.RiskWarningNormal, DelistingStatus: model.DelistingStatusUnknown,
		SecurityName: "贵州茅台", NameEffectiveFrom: "2020-01-01",
		SecurityNameSource: "tushare", SecurityNameSourceVersion: "name-v1",
		RiskWarningSource: "tushare", RiskWarningSourceVersion: "risk-v1",
		ListingDateSource: "tushare", ListingDateSourceVersion: "listing-v1",
		TradingDayKnown: true, IsTradingDay: true,
		SuspensionStatus: model.SuspensionStatusNoEvent,
		SuspensionSource: "tushare", SuspensionSourceVersion: "suspend-v1",
		Source: "tushare", SourceVersion: "status-v1",
		FetchedAt:     time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC),
		QualityStatus: model.QualityDegraded,
	}
}

func TestSelectSecurityTradingStatusAsOfRejectsConflictingSameTimeRevisions(t *testing.T) {
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.FixedZone("CST", 8*60*60)).UTC()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	availableAt := cutoff.Add(-time.Minute)
	first := validSecurityTradingStatusSnapshotForPITTest()
	first.AvailableAt = &availableAt
	first.SystemObservedAt = &now
	second := first
	second.SecurityName = "贵州茅台修订"
	laterObservedAt := now.Add(time.Second)
	second.SystemObservedAt = &laterObservedAt

	selected, err := selectSecurityTradingStatusAsOf([]model.SecurityTradingStatusSnapshot{first, second}, first.Symbol, first.TradeDate, cutoff, now)
	if selected != nil || !errors.Is(err, ErrSecurityTradingStatusAsOfNotFound) ||
		!strings.Contains(err.Error(), "source_business_available_time_conflict") {
		t.Fatalf("same-time conflicting revisions must be unavailable: selected=%+v err=%v", selected, err)
	}
}

func TestSecurityTradingStatusAsOfRequiresLocalRevisionStorage(t *testing.T) {
	svc := &DataService{}
	asOf := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	_, err := svc.SecurityTradingStatusAsOf(context.Background(), "600519.SH", "2026-10-27", asOf)
	if !errors.Is(err, ErrSecurityTradingStatusAsOfUnavailable) {
		t.Fatalf("expected explicit PIT storage unavailable error, got %v", err)
	}
}

func TestSecurityTradingStatusAsOfDoesNotCompareDatabaseCutoffWithApplicationClock(t *testing.T) {
	svc := &DataService{}
	// 截止时间来自 Run 创建时的数据库时钟，不再与 Data 进程时钟重复比较。
	_, err := svc.SecurityTradingStatusAsOf(context.Background(), "600519.SH", "2026-10-27", time.Now().UTC().Add(time.Hour))
	if !errors.Is(err, ErrSecurityTradingStatusAsOfUnavailable) {
		t.Fatalf("non-zero research cutoff must proceed to PIT storage lookup, got %v", err)
	}
}

func TestSecurityTradingStatusAsOfRejectsFutureTradeDate(t *testing.T) {
	svc := &DataService{}
	futureDate := time.Now().In(marketLocation()).AddDate(0, 0, 1).Format("2006-01-02")
	asOf := time.Now().UTC().Add(-time.Minute)
	_, err := svc.SecurityTradingStatusAsOf(context.Background(), "600519.SH", futureDate, asOf)
	if err == nil || errors.Is(err, ErrSecurityTradingStatusAsOfUnavailable) {
		t.Fatalf("future trade date must be rejected before storage lookup, got %v", err)
	}
}
