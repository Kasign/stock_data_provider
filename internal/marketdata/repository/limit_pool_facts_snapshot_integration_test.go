package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

func repositoryLimitPoolFactsPayload(
	t *testing.T, sourceAt, fetchedAt time.Time,
) app.LimitPoolFactsPayload {
	t.Helper()
	up := &model.LimitPoolSnapshot{
		PoolType: "up", TradeDate: "2026-11-27", Total: 0, HasData: true,
		Source: "eastmoney", ProviderTimestamp: &sourceAt, FetchedAt: fetchedAt,
		QualityStatus: model.QualityValid,
	}
	down := &model.LimitPoolSnapshot{
		PoolType: "down", TradeDate: "2026-11-27", Total: 0, HasData: true,
		Source: "eastmoney", ProviderTimestamp: &sourceAt, FetchedAt: fetchedAt,
		QualityStatus: model.QualityValid,
	}
	payload, err := app.BuildLimitPoolFactsPayload(up, down, "600036.SH")
	if err != nil {
		t.Fatalf("build limit-pool payload: %v", err)
	}
	return payload
}

func repositoryLimitPoolFactsSnapshot(
	t *testing.T, sourceAt, fetchedAt, systemAsOf time.Time, purpose string,
) app.LimitPoolFactsSnapshot {
	t.Helper()
	payload := repositoryLimitPoolFactsPayload(t, sourceAt, fetchedAt)
	sources := []app.DailyBarsCloseSeriesSource{{SourceRef: "eastmoney"}}
	snapshot, err := app.BuildLimitPoolFactsSnapshot(
		payload, sources, "service:quant", purpose, systemAsOf,
	)
	if err != nil {
		t.Fatalf("build limit-pool snapshot: %v", err)
	}
	return snapshot
}

func TestMariaDBLimitPoolFactsSnapshotRoundTripAndSourceDataReadyTimeReuse(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer store.Close()
	if err := applyMigrationsForTest(ctx, store); err != nil {
		t.Fatalf("migrate Data schema: %v", err)
	}

	providerAvailableAt := time.Date(2026, 11, 27, 7, 0, 0, 0, time.UTC)
	fetchedAt := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	systemAsOf := fetchedAt.Add(time.Minute)
	researchCutoff := providerAvailableAt.Add(2 * time.Minute)
	snapshot := repositoryLimitPoolFactsSnapshot(t, providerAvailableAt, fetchedAt, systemAsOf, "risk_review")
	if err := store.SaveLimitPoolFactsSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("save immutable limit-pool facts snapshot: %v", err)
	}
	loaded, err := store.GetLimitPoolFactsSnapshot(ctx, snapshot.Manifest.SnapshotRef)
	if err != nil {
		t.Fatalf("read back limit-pool facts snapshot: %v", err)
	}
	if loaded.Manifest.SnapshotRef != snapshot.Manifest.SnapshotRef ||
		loaded.Payload.TradeDate != "2026-11-27" || loaded.Payload.Symbol != "600036.SH" {
		t.Fatalf("round trip mismatch: %+v", loaded.Manifest)
	}
	if err := loaded.Verify(); err != nil {
		t.Fatalf("round-tripped snapshot failed verification: %v", err)
	}

	reused, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", researchCutoff,
	)
	if err != nil {
		t.Fatalf("source data-ready-time reuse lookup failed: %v", err)
	}
	reusedSystemAsOf, reusedTimeErr := time.Parse(time.RFC3339Nano, reused.Manifest.SystemAsOf)
	if reused.Manifest.SnapshotRef != snapshot.Manifest.SnapshotRef ||
		reusedTimeErr != nil || !reusedSystemAsOf.After(researchCutoff) {
		t.Fatalf("reuse lookup must accept later collection when source data was ready before cutoff: %+v", reused.Manifest)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-26", "risk_review", researchCutoff,
	); !errors.Is(err, snapshotport.ErrLimitPoolFactsSnapshotNotFound) {
		t.Fatalf("different trade_date must not be reused, got %v", err)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", providerAvailableAt.Add(-time.Second),
	); !errors.Is(err, snapshotport.ErrLimitPoolFactsSnapshotNotFound) {
		t.Fatalf("source data-ready time after cutoff must not be reused, got %v", err)
	}

	// 同一来源数据就绪时刻的重复采集可去重；FetchedAt/SystemObservedAt 不决定版本。
	lateCollected := repositoryLimitPoolFactsSnapshot(
		t, providerAvailableAt, fetchedAt.Add(24*time.Hour),
		systemAsOf.Add(24*time.Hour), "research_analysis",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, lateCollected); err != nil {
		t.Fatalf("save late-collected historical snapshot: %v", err)
	}
	lateReused, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "research_analysis", researchCutoff,
	)
	lateSystemAsOf, lateTimeErr := time.Parse(time.RFC3339Nano, lateReused.Manifest.SystemAsOf)
	if err != nil || lateReused.Manifest.SnapshotRef != lateCollected.Manifest.SnapshotRef ||
		lateTimeErr != nil || !lateSystemAsOf.After(researchCutoff) {
		t.Fatalf("late-collected historical snapshot=%+v err=%v, want eligible source-ready time with later local collection", lateReused.Manifest, err)
	}

	secondSnapshot := repositoryLimitPoolFactsSnapshot(
		t, providerAvailableAt, fetchedAt.Add(2*time.Hour),
		systemAsOf.Add(2*time.Hour), "risk_review",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, secondSnapshot); err != nil {
		t.Fatalf("save duplicate historical snapshot: %v", err)
	}
	between, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", researchCutoff,
	)
	betweenFingerprint, fingerprintErr := limitPoolFactsBusinessFingerprint(between)
	expectedFingerprint, expectedFingerprintErr := limitPoolFactsBusinessFingerprint(snapshot)
	if err != nil || fingerprintErr != nil || expectedFingerprintErr != nil ||
		betweenFingerprint != expectedFingerprint || !between.Payload.ObservedAt.Equal(providerAvailableAt) {
		t.Fatalf("same source-time duplicate reuse=%+v err=%v fingerprint_err=%v expected_fingerprint_err=%v",
			between, err, fingerprintErr, expectedFingerprintErr)
	}

	// 来源数据就绪时间更晚的版本只对更晚 cutoff 可见；早期 cutoff 仍选择早期版本。
	laterAvailableAt := providerAvailableAt.Add(30 * time.Minute)
	laterFetchedAt := fetchedAt.Add(30 * time.Minute)
	laterSystemAsOf := laterFetchedAt.Add(time.Minute)
	laterSnapshot := repositoryLimitPoolFactsSnapshot(
		t, laterAvailableAt, laterFetchedAt, laterSystemAsOf, "risk_review",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, laterSnapshot); err != nil {
		t.Fatalf("save later source revision: %v", err)
	}
	beforeLater, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", researchCutoff,
	)
	if err != nil || !beforeLater.Payload.ObservedAt.Equal(providerAvailableAt) {
		t.Fatalf("earlier research cutoff selected %+v err=%v, want source time %s", beforeLater.Payload, err, providerAvailableAt)
	}
	latest, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", laterAvailableAt.Add(time.Minute),
	)
	if err != nil || latest.Manifest.SnapshotRef != laterSnapshot.Manifest.SnapshotRef {
		t.Fatalf("later research cutoff selected %+v err=%v, want later source revision %s", latest.Manifest, err, laterSnapshot.Manifest.SnapshotRef)
	}

	// 同一来源数据就绪时刻内容冲突时必须不可用；更早 cutoff 不受影响。
	conflictingPayload := laterSnapshot.Payload
	conflictingPayload.UpPoolTotal++
	conflictingSnapshot, err := app.BuildLimitPoolFactsSnapshot(
		conflictingPayload, []app.DailyBarsCloseSeriesSource{{SourceRef: "eastmoney"}},
		"service:quant", "risk_review", laterSystemAsOf.Add(time.Minute),
	)
	if err != nil {
		t.Fatalf("build conflicting limit-pool snapshot: %v", err)
	}
	if err := store.SaveLimitPoolFactsSnapshot(ctx, conflictingSnapshot); err != nil {
		t.Fatalf("save conflicting limit-pool snapshot: %v", err)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", researchCutoff,
	); err != nil {
		t.Fatalf("early cutoff must ignore later source revision conflict: %v", err)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", laterAvailableAt.Add(2*time.Minute),
	); !errors.Is(err, ErrLimitPoolFactsSnapshotConflict) {
		t.Fatalf("same-time conflicting source contents must be unavailable, got %v", err)
	}

	// 跨数据类隔离：同一张共享表按 payload_kind 分流，order_book 读取不得看到 limit_pool。
	if _, err := store.GetOrderBookFactsSnapshot(ctx, snapshot.Manifest.SnapshotRef); !errors.Is(err, ErrOrderBookFactsSnapshotNotFound) {
		t.Fatalf("order-book read of a limit-pool snapshot must fail closed, got %v", err)
	}
}
