package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

func TestLimitPoolTradeDateClosedRequiresPostCloseSystemAsOf(t *testing.T) {
	// 15:00 Asia/Shanghai == 07:00 UTC.
	if limitPoolTradeDateClosed("2026-11-27", time.Date(2026, 11, 27, 6, 59, 59, 0, time.UTC)) {
		t.Fatal("system_as_of before the close must not be accepted")
	}
	if !limitPoolTradeDateClosed("2026-11-27", time.Date(2026, 11, 27, 7, 0, 0, 0, time.UTC)) {
		t.Fatal("system_as_of at the close must be accepted")
	}
	if !limitPoolTradeDateClosed("2026-11-27", time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("system_as_of after the close must be accepted")
	}
	if limitPoolTradeDateClosed("not-a-date", time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("invalid trade_date must not be treated as closed")
	}
}

func TestNewLimitPoolFactsSnapshotCreatorRequiresDependencies(t *testing.T) {
	if _, err := NewLimitPoolFactsSnapshotCreator(nil, nil, nil); err == nil {
		t.Fatal("nil dependencies must be rejected")
	}
}

type historicalLimitPoolSnapshotRepository struct {
	lookups int
	saved   *app.LimitPoolFactsSnapshot
}

func (r *historicalLimitPoolSnapshotRepository) SaveLimitPoolFactsSnapshot(_ context.Context, snapshot app.LimitPoolFactsSnapshot) error {
	copy := snapshot
	r.saved = &copy
	return nil
}
func (*historicalLimitPoolSnapshotRepository) GetLimitPoolFactsSnapshot(context.Context, string) (app.LimitPoolFactsSnapshot, error) {
	return app.LimitPoolFactsSnapshot{}, snapshotport.ErrLimitPoolFactsSnapshotNotFound
}
func (r *historicalLimitPoolSnapshotRepository) GetReusableLimitPoolFactsSnapshotAtOrBefore(context.Context, string, string, string, time.Time) (app.LimitPoolFactsSnapshot, error) {
	r.lookups++
	if r.saved != nil {
		return *r.saved, nil
	}
	return app.LimitPoolFactsSnapshot{}, snapshotport.ErrLimitPoolFactsSnapshotNotFound
}

type historicalLimitPoolReader struct {
	calls             int
	providerTimestamp *time.Time
}

func (r *historicalLimitPoolReader) FetchFullLimitPool(_ context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error) {
	r.calls++
	fetchedAt := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	return &model.LimitPoolSnapshot{
		PoolType: poolType, TradeDate: tradeDate, Total: 0, HasData: true,
		Source: "hithink", ProviderTimestamp: r.providerTimestamp,
		FetchedAt: fetchedAt, QualityStatus: model.QualityValid,
	}, nil
}

func storedLimitPoolFactsSnapshotForTest(
	t *testing.T, providerObservedAt, collectedAt time.Time,
) app.LimitPoolFactsSnapshot {
	t.Helper()
	reader := &historicalLimitPoolReader{providerTimestamp: &providerObservedAt}
	up, err := reader.FetchFullLimitPool(context.Background(), "up", "2026-12-11")
	if err != nil {
		t.Fatal(err)
	}
	down, err := reader.FetchFullLimitPool(context.Background(), "down", "2026-12-11")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := app.BuildLimitPoolFactsPayload(up, down, "600519.SH")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := app.BuildLimitPoolFactsSnapshot(
		payload, []app.DailyBarsCloseSeriesSource{{SourceRef: "hithink"}},
		"principal:service:quant", "risk_review", collectedAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestLimitPoolFactsCollectorReusesLateCollectedHistoricalSnapshot(t *testing.T) {
	providerObservedAt := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	collectedAt := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	snapshot := storedLimitPoolFactsSnapshotForTest(t, providerObservedAt, collectedAt)
	repository := &historicalLimitPoolSnapshotRepository{saved: &snapshot}
	reader := &historicalLimitPoolReader{providerTimestamp: &providerObservedAt}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	ref, err := collector.Persist(orderBookPrincipalContext(t), "600519.SH", "2026-12-11", cutoff, "risk_review")
	if err != nil {
		t.Fatalf("late-collected historical source facts must be reusable: %v", err)
	}
	if ref == snapshot.Manifest.SnapshotRef || reader.calls != 0 || repository.saved == nil {
		t.Fatalf("rebound ref=%q reader calls=%d saved=%v, want cutoff-bound snapshot and no Provider request", ref, reader.calls, repository.saved != nil)
	}
	if repository.saved.Manifest.SystemAsOf != cutoff.Format(time.RFC3339Nano) ||
		!repository.saved.Payload.SystemObservedAt.After(cutoff) ||
		!repository.saved.Payload.ObservedAt.Before(cutoff) {
		t.Fatalf("rebound snapshot must bind Run cutoff and retain late collection audit: %+v", repository.saved)
	}
}

func TestLimitPoolFactsCollectorRejectsReusedSourceAvailableAtAfterCutoff(t *testing.T) {
	providerObservedAt := time.Date(2026, 12, 11, 7, 0, 1, 0, time.UTC)
	collectedAt := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	snapshot := storedLimitPoolFactsSnapshotForTest(t, providerObservedAt, collectedAt)
	repository := &historicalLimitPoolSnapshotRepository{saved: &snapshot}
	reader := &historicalLimitPoolReader{providerTimestamp: &providerObservedAt}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	_, err = collector.Persist(orderBookPrincipalContext(t), "600519.SH", "2026-12-11", cutoff, "risk_review")
	var input *app.LimitPoolFactsInputError
	if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceUnavailable {
		t.Fatalf("reused source available_at after cutoff error=%v, want source_unavailable", err)
	}
	if reader.calls != 0 || repository.saved == nil ||
		repository.saved.Manifest.SnapshotRef != snapshot.Manifest.SnapshotRef {
		t.Fatalf("future source data must be rejected without reuse or replacement: reader calls=%d saved=%v", reader.calls, repository.saved != nil)
	}
}

func TestLimitPoolFactsCollectorAcceptsLaterCollectionOfHistoricalTradeDate(t *testing.T) {
	repository := &historicalLimitPoolSnapshotRepository{}
	providerObservedAt := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	reader := &historicalLimitPoolReader{providerTimestamp: &providerObservedAt}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	_, err = collector.Persist(orderBookPrincipalContext(t), "600519.SH", "2026-12-11", cutoff, "risk_review")
	if err != nil {
		t.Fatalf("later collection for the requested historical trade_date must be accepted: %v", err)
	}
	if reader.calls != 2 || repository.lookups != 1 || repository.saved == nil {
		t.Fatalf("expected two historical pool queries and one saved snapshot: calls=%d lookups=%d saved=%v", reader.calls, repository.lookups, repository.saved != nil)
	}
	wantBusinessClose := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	if repository.saved.Payload.TradeDate != "2026-12-11" ||
		!repository.saved.Payload.ObservedAt.Equal(wantBusinessClose) ||
		!repository.saved.Payload.SystemObservedAt.After(cutoff) {
		t.Fatalf("snapshot must preserve trade-date business time separately from later observation time: %+v", repository.saved.Payload)
	}
	if repository.saved.Manifest.SystemAsOf != cutoff.Format(time.RFC3339Nano) {
		t.Fatalf("manifest research cutoff = %s, want %s", repository.saved.Manifest.SystemAsOf, cutoff.Format(time.RFC3339Nano))
	}
}

func TestLimitPoolFactsCollectorRejectsMissingSourceAvailableTime(t *testing.T) {
	repository := &historicalLimitPoolSnapshotRepository{}
	reader := &historicalLimitPoolReader{}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	_, err = collector.Persist(orderBookPrincipalContext(t), "600519.SH", "2026-12-11", cutoff, "risk_review")
	var input *app.LimitPoolFactsInputError
	if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceUnavailable {
		t.Fatalf("missing source available_at error=%v, want source_unavailable", err)
	}
	if repository.saved != nil {
		t.Fatal("facts without source data-ready time must not be persisted as historical PIT evidence")
	}
}

func TestLimitPoolFactsCollectorRejectsProviderDataReadyAfterCutoff(t *testing.T) {
	repository := &historicalLimitPoolSnapshotRepository{}
	providerObservedAt := time.Date(2026, 12, 11, 7, 0, 1, 0, time.UTC)
	reader := &historicalLimitPoolReader{providerTimestamp: &providerObservedAt}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	_, err = collector.Persist(orderBookPrincipalContext(t), "600519.SH", "2026-12-11", cutoff, "risk_review")
	var input *app.LimitPoolFactsInputError
	if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceUnavailable {
		t.Fatalf("source data-ready time after cutoff error=%v, want source_unavailable", err)
	}
	if repository.saved != nil {
		t.Fatal("source data not ready by cutoff must not be persisted as historical evidence")
	}
}
