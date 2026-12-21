package bootstrap

import (
	"context"
	"errors"
	"sync"
	"time"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

const (
	quantRunSnapshotCacheTTL = 3 * time.Hour
	quantRunSnapshotCacheMax = 256
)

type quantRunRefContextKey struct{}

func withQuantRunRef(ctx context.Context, runRef string) context.Context {
	if ctx == nil || runRef == "" {
		return ctx
	}
	return context.WithValue(ctx, quantRunRefContextKey{}, runRef)
}

type cachedDailyBarsSnapshot struct {
	request quantcontract.SnapshotCreateRequest
	refs    quantcontract.SnapshotReferences
}

type quantRunSnapshotCache struct {
	mu        sync.Mutex
	lastUsed  time.Time
	snapshots []cachedDailyBarsSnapshot
}

// runScopedDailyBarsSnapshotCreator 只在同一 Researchflow Run 内复用请求完全相同的 PIT 快照。
// Quant Application 直接消费快照中的全部 Bars；日期范围或 Limit 不同就不能共享，否则会改变算法输入。
type runScopedDailyBarsSnapshotCreator struct {
	base quantcontract.DailyBarsCloseSeriesSnapshotCreator

	mu   sync.Mutex
	runs map[string]*quantRunSnapshotCache
	now  func() time.Time
}

func newRunScopedDailyBarsSnapshotCreator(
	base quantcontract.DailyBarsCloseSeriesSnapshotCreator,
	now func() time.Time,
) *runScopedDailyBarsSnapshotCreator {
	if now == nil {
		now = time.Now
	}
	return &runScopedDailyBarsSnapshotCreator{
		base: base,
		runs: make(map[string]*quantRunSnapshotCache),
		now:  now,
	}
}

func (creator *runScopedDailyBarsSnapshotCreator) CreateDailyBarsCloseSeriesSnapshot(
	ctx context.Context,
	request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	if creator == nil || creator.base == nil || ctx == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant Run-scoped DailyBars Snapshot Creator is unavailable")
	}
	runRef, _ := ctx.Value(quantRunRefContextKey{}).(string)
	if runRef == "" {
		return creator.base.CreateDailyBarsCloseSeriesSnapshot(ctx, request)
	}

	now := creator.now().UTC()
	cache := creator.cacheForRun(runRef, now)
	if cache == nil {
		return creator.base.CreateDailyBarsCloseSeriesSnapshot(ctx, request)
	}

	// 每个 Run 单独串行化快照创建：同一 Run 的并发 Stage 不会同时创建相同快照；
	// 不同 Run 使用不同锁，不互相阻塞。
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, item := range cache.snapshots {
		if dailyBarsSnapshotRequestsEqual(item.request, request) {
			return item.refs, nil
		}
	}

	refs, err := creator.base.CreateDailyBarsCloseSeriesSnapshot(ctx, request)
	if err != nil {
		return quantcontract.SnapshotReferences{}, err
	}
	if refs.SnapshotRef == "" || refs.AuthorizationRef == "" {
		return refs, nil
	}
	request.AllowedProviderCodes = append([]string(nil), request.AllowedProviderCodes...)
	cache.snapshots = append(cache.snapshots, cachedDailyBarsSnapshot{request: request, refs: refs})
	return refs, nil
}

func (creator *runScopedDailyBarsSnapshotCreator) cacheForRun(
	runRef string,
	now time.Time,
) *quantRunSnapshotCache {
	creator.mu.Lock()
	defer creator.mu.Unlock()

	for key, cache := range creator.runs {
		if now.Sub(cache.lastUsed) >= quantRunSnapshotCacheTTL {
			delete(creator.runs, key)
		}
	}
	if cache := creator.runs[runRef]; cache != nil {
		cache.lastUsed = now
		return cache
	}
	if len(creator.runs) >= quantRunSnapshotCacheMax {
		return nil
	}
	cache := &quantRunSnapshotCache{lastUsed: now}
	creator.runs[runRef] = cache
	return cache
}

func dailyBarsSnapshotRequestsEqual(
	cached quantcontract.SnapshotCreateRequest,
	requested quantcontract.SnapshotCreateRequest,
) bool {
	if cached.Symbol != requested.Symbol ||
		cached.StartDate != requested.StartDate ||
		cached.EndDate != requested.EndDate ||
		cached.Limit != requested.Limit ||
		!cached.SystemAsOf.Equal(requested.SystemAsOf) ||
		len(cached.AllowedProviderCodes) != len(requested.AllowedProviderCodes) {
		return false
	}
	for index := range cached.AllowedProviderCodes {
		if cached.AllowedProviderCodes[index] != requested.AllowedProviderCodes[index] {
			return false
		}
	}
	return true
}

var _ quantcontract.DailyBarsCloseSeriesSnapshotCreator = (*runScopedDailyBarsSnapshotCreator)(nil)
