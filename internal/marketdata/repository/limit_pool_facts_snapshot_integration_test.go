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

func TestMariaDBLimitPoolFactsSnapshotRoundTripAndSourceTimeReuse(t *testing.T) {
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

	sourceAt := time.Date(2026, 11, 27, 7, 0, 0, 0, time.UTC)
	fetchedAt := sourceAt.Add(time.Minute)
	systemAsOf := fetchedAt.Add(time.Minute)
	snapshot := repositoryLimitPoolFactsSnapshot(t, sourceAt, fetchedAt, systemAsOf, "risk_review")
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
		ctx, "600036.SH", "2026-11-27", "risk_review", systemAsOf,
	)
	if err != nil {
		t.Fatalf("source-time reuse lookup failed: %v", err)
	}
	if reused.Manifest.SnapshotRef != snapshot.Manifest.SnapshotRef {
		t.Fatalf("reuse lookup returned %s, want %s", reused.Manifest.SnapshotRef, snapshot.Manifest.SnapshotRef)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-26", "risk_review", systemAsOf,
	); !errors.Is(err, snapshotport.ErrLimitPoolFactsSnapshotNotFound) {
		t.Fatalf("different trade_date must not be reused, got %v", err)
	}

	// 本地采集时间晚于研究截止点，但来源事实时间在截止点内，仍允许复用。
	lateCollected := repositoryLimitPoolFactsSnapshot(
		t, sourceAt, fetchedAt.Add(2*time.Hour), systemAsOf.Add(2*time.Hour), "late_collection",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, lateCollected); err != nil {
		t.Fatalf("save late-collected historical snapshot: %v", err)
	}
	lateReused, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "late_collection", systemAsOf,
	)
	if err != nil || lateReused.Manifest.SnapshotRef != lateCollected.Manifest.SnapshotRef ||
		!lateReused.Manifest.SystemAsOf.After(systemAsOf) {
		t.Fatalf("late-collected historical snapshot=%+v err=%v, want source-time eligible snapshot despite later system_as_of", lateReused.Manifest, err)
	}

	// 同一来源时刻、同一业务内容的重复采集可去重，不按 created_at 或 SystemObservedAt 选择。
	secondSnapshot := repositoryLimitPoolFactsSnapshot(
		t, sourceAt, fetchedAt.Add(3*time.Minute), systemAsOf.Add(4*time.Minute), "risk_review",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, secondSnapshot); err != nil {
		t.Fatalf("save duplicate historical snapshot: %v", err)
	}
	between, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", systemAsOf,
	)
	betweenFingerprint, fingerprintErr := limitPoolFactsBusinessFingerprint(between)
	expectedFingerprint, expectedFingerprintErr := limitPoolFactsBusinessFingerprint(snapshot)
	if err != nil || fingerprintErr != nil || expectedFingerprintErr != nil ||
		betweenFingerprint != expectedFingerprint || !between.Payload.ObservedAt.Equal(sourceAt) {
		t.Fatalf("same source-time duplicate reuse=%+v err=%v fingerprint_err=%v expected_fingerprint_err=%v",
			between, err, fingerprintErr, expectedFingerprintErr)
	}

	// 来源业务时刻更晚的版本只对更晚 cutoff 可见；早期 cutoff 仍选择早期来源版本。
	laterSourceAt := sourceAt.Add(30 * time.Minute)
	laterFetchedAt := laterSourceAt.Add(time.Minute)
	laterSystemAsOf := laterFetchedAt.Add(time.Minute)
	laterSnapshot := repositoryLimitPoolFactsSnapshot(
		t, laterSourceAt, laterFetchedAt, laterSystemAsOf, "risk_review",
	)
	if err := store.SaveLimitPoolFactsSnapshot(ctx, laterSnapshot); err != nil {
		t.Fatalf("save later source revision: %v", err)
	}
	beforeLater, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", systemAsOf,
	)
	if err != nil || !beforeLater.Payload.ObservedAt.Equal(sourceAt) {
		t.Fatalf("earlier research cutoff selected %+v err=%v, want source time %s", beforeLater.Payload, err, sourceAt)
	}
	latest, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", laterSystemAsOf,
	)
	if err != nil || latest.Manifest.SnapshotRef != laterSnapshot.Manifest.SnapshotRef {
		t.Fatalf("later research cutoff selected %+v err=%v, want later source revision %s", latest.Manifest, err, laterSnapshot.Manifest.SnapshotRef)
	}

	// 同一来源时刻内容冲突时必须不可用；早于该来源时刻的 cutoff 不受影响。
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
		ctx, "600036.SH", "2026-11-27", "risk_review", systemAsOf,
	); err != nil {
		t.Fatalf("early cutoff must ignore later source conflict: %v", err)
	}
	if _, err := store.GetReusableLimitPoolFactsSnapshotAtOrBefore(
		ctx, "600036.SH", "2026-11-27", "risk_review", laterSystemAsOf.Add(2*time.Minute),
	); !errors.Is(err, ErrLimitPoolFactsSnapshotConflict) {
		t.Fatalf("same-time conflicting source contents must be unavailable, got %v", err)
	}

	// 跨数据类隔离：同一张共享表按 payload_kind 分流，order_book 读取不得看到 limit_pool。
	if _, err := store.GetOrderBookFactsSnapshot(ctx, snapshot.Manifest.SnapshotRef); !errors.Is(err, ErrOrderBookFactsSnapshotNotFound) {
		t.Fatalf("order-book read of a limit-pool snapshot must fail closed, got %v", err)
	}
}
