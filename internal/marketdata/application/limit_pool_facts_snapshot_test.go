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

type missingLimitPoolSnapshotRepository struct {
	lookups int
}

func (*missingLimitPoolSnapshotRepository) SaveLimitPoolFactsSnapshot(context.Context, app.LimitPoolFactsSnapshot) error {
	return errors.New("unexpected save")
}
func (*missingLimitPoolSnapshotRepository) GetLimitPoolFactsSnapshot(context.Context, string) (app.LimitPoolFactsSnapshot, error) {
	return app.LimitPoolFactsSnapshot{}, snapshotport.ErrLimitPoolFactsSnapshotNotFound
}
func (r *missingLimitPoolSnapshotRepository) GetLatestLimitPoolFactsSnapshotAtOrBefore(context.Context, string, string, string, time.Time) (app.LimitPoolFactsSnapshot, error) {
	r.lookups++
	return app.LimitPoolFactsSnapshot{}, snapshotport.ErrLimitPoolFactsSnapshotNotFound
}

type countingLimitPoolReader struct {
	calls int
}

func (r *countingLimitPoolReader) FetchFullLimitPool(context.Context, string, string) (*model.LimitPoolSnapshot, error) {
	r.calls++
	return nil, errors.New("live provider must not be called for historical PIT")
}

func TestLimitPoolFactsCollectorDoesNotUseLiveProviderWhenHistoricalSnapshotMissing(t *testing.T) {
	repository := &missingLimitPoolSnapshotRepository{}
	reader := &countingLimitPoolReader{}
	collector, err := NewLimitPoolFactsSnapshotCollector(reader, repository)
	if err != nil {
		t.Fatal(err)
	}
	_, err = collector.Persist(
		orderBookPrincipalContext(t), "600519.SH", "2026-12-11",
		time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC), "risk_review",
	)
	var input *app.LimitPoolFactsInputError
	if !errors.As(err, &input) || input.Reason != app.LimitPoolFactsInputSourceUnavailable {
		t.Fatalf("error = %v, want explicit historical input-unavailable classification", err)
	}
	if reader.calls != 0 || repository.lookups != 1 {
		t.Fatalf("missing historical snapshot triggered live fallback: provider_calls=%d lookups=%d", reader.calls, repository.lookups)
	}
}
