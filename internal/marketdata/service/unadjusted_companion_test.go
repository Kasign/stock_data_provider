package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
)

// 现场问题：展示侧按 forward 采集落库，Quant 的 Close Series 契约固定 none
// 且只读 PIT，于是版本表里永远没有 none revision，量化阶段永久 fail-closed。
// 采集成功后必须补一份不复权 revision。

// 上市前的日期窗口，避免与真实历史行情冲突；symbol 也选一个冷门代码，
// 避免与其它集成测试互相干扰。
const (
	unadjustedCompanionTestSymbol = "603999.SH"
	unadjustedCompanionTestStart  = "1990-01-02"
	unadjustedCompanionTestEnd    = "1990-01-03"
)

func unadjustedTestBars(symbol, version string) []model.DailyBar {
	volume := int64(1000)
	amount := 10000.0
	return []model.DailyBar{
		{Symbol: symbol, TradeDate: unadjustedCompanionTestStart, Period: "1d", Open: 10, High: 10, Low: 10, Close: 10,
			Volume: &volume, VolumeUnit: "shares", Amount: &amount, AmountUnit: "CNY",
			Source: "eastmoney", SourceVersion: version, AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid,
			ExactValues: &model.DailyBarExactValues{Close: "10", CloseEvidence: &model.DailyBarDecimalEvidence{EvidenceKind: model.DailyBarPrecisionEvidenceObservedToken, SourceToken: "10"}}},
		{Symbol: symbol, TradeDate: unadjustedCompanionTestEnd, Period: "1d", Open: 11, High: 11, Low: 11, Close: 11,
			Volume: &volume, VolumeUnit: "shares", Amount: &amount, AmountUnit: "CNY",
			Source: "eastmoney", SourceVersion: version, AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid,
			ExactValues: &model.DailyBarExactValues{Close: "11", CloseEvidence: &model.DailyBarDecimalEvidence{EvidenceKind: model.DailyBarPrecisionEvidenceObservedToken, SourceToken: "11"}}},
	}
}

func TestNormalizeUnadjustedDailyBarsAcceptsCoherentValidSeries(t *testing.T) {
	observedAt := time.Date(2025, 7, 2, 9, 0, 0, 0, time.UTC)
	bars, err := normalizeUnadjustedDailyBars(
		"eastmoney", unadjustedCompanionTestSymbol, unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-v1"),
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, observedAt,
	)
	if err != nil {
		t.Fatalf("coherent valid series must be accepted: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("bars = %d, want 2", len(bars))
	}
	for _, bar := range bars {
		if bar.AdjustmentBasis != model.AdjustmentNone {
			t.Fatalf("companion bar basis = %q, want none", bar.AdjustmentBasis)
		}
		if bar.Source != "eastmoney" || bar.Symbol != unadjustedCompanionTestSymbol {
			t.Fatalf("companion bar identity = %s/%s", bar.Symbol, bar.Source)
		}
		if !bar.FetchedAt.Equal(observedAt) || !bar.NormalizedAt.Equal(observedAt) {
			t.Fatalf("companion bar timestamps = %v/%v, want %v", bar.FetchedAt, bar.NormalizedAt, observedAt)
		}
		if bar.RequestID == "" {
			t.Fatal("companion bar must carry a request id")
		}
	}
}

func TestNormalizeUnadjustedDailyBarsRejectsDegradedBar(t *testing.T) {
	raw := unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-v1")
	raw[1].QualityStatus = model.QualityDegraded
	_, err := normalizeUnadjustedDailyBars(
		"eastmoney", unadjustedCompanionTestSymbol, raw, unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, time.Now().UTC(),
	)
	if err == nil {
		t.Fatal("a degraded bar must reject the whole companion series; PIT must not gain a lower-quality input")
	}
	if !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("degraded series must be rejected by the quality gate, got %v", err)
	}
}

func TestNormalizeUnadjustedDailyBarsRejectsMixedSourceVersion(t *testing.T) {
	raw := unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-v1")
	raw[1].SourceVersion = "eastmoney-v2"
	if _, err := normalizeUnadjustedDailyBars(
		"eastmoney", unadjustedCompanionTestSymbol, raw, unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, time.Now().UTC(),
	); err == nil {
		t.Fatal("mixed source_version must be rejected")
	}
}

func TestNormalizeUnadjustedDailyBarsRejectsAdjustedBasis(t *testing.T) {
	raw := unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-v1")
	raw[0].AdjustmentBasis = model.AdjustmentForward
	if _, err := normalizeUnadjustedDailyBars(
		"eastmoney", unadjustedCompanionTestSymbol, raw, unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, time.Now().UTC(),
	); err == nil {
		t.Fatal("a forward-adjusted bar must not be stored as the unadjusted companion")
	}
}

// basisSwitchBarProvider 记录调用口径，用于证明伴随采集确实发起了 none 抓取，
// 而不是把 forward 数据当成 none 落库。
type basisSwitchBarProvider struct {
	name       string
	unadjusted []model.DailyBar
	adjusted   []model.DailyBar
	forwardErr error
	seenBases  []model.AdjustmentBasis
}

func (p *basisSwitchBarProvider) Name() string { return p.name }

func (p *basisSwitchBarProvider) FetchDailyBars(
	_ context.Context, _ string, _, _ string, _ int, basis model.AdjustmentBasis,
) ([]model.DailyBar, error) {
	p.seenBases = append(p.seenBases, basis)
	if basis == model.AdjustmentNone {
		return p.unadjusted, nil
	}
	if p.forwardErr != nil {
		return nil, p.forwardErr
	}
	return p.adjusted, nil
}

// TestPersistUnadjustedCompanionWritesNoneRevision 需要真实存储：只有版本表
// 才能证明「PIT 里确实多了一份 none revision」，内存替身无法验证落库语义。
func TestPersistUnadjustedCompanionWritesNoneRevision(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()
	cleanup := func() {
		if _, err := db.ExecContext(context.Background(),
			`DELETE FROM market_data_daily_bar_versions WHERE symbol=?`, unadjustedCompanionTestSymbol); err != nil {
			t.Logf("cleanup revisions: %v", err)
		}
		if _, err := db.ExecContext(context.Background(),
			`DELETE FROM market_data_daily_bars WHERE symbol=?`, unadjustedCompanionTestSymbol); err != nil {
			t.Logf("cleanup bars: %v", err)
		}
	}
	cleanup()
	defer cleanup()

	p := &basisSwitchBarProvider{
		name:       "eastmoney",
		unadjusted: unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-test-unadjusted"),
		adjusted:   unadjustedTestBars(unadjustedCompanionTestSymbol, "eastmoney-test-adjusted"),
	}
	svc := &DataService{
		store:  store,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// 首次：PIT 里没有 none revision，必须发起一次 none 抓取并落库。
	svc.persistUnadjustedCompanion(ctx, p, unadjustedCompanionTestSymbol,
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 2, unadjustedCompanionTestEnd)
	if len(p.seenBases) != 1 || p.seenBases[0] != model.AdjustmentNone {
		t.Fatalf("provider calls = %v, want exactly one unadjusted fetch", p.seenBases)
	}
	stored, err := store.ListBarsAsOf(ctx, unadjustedCompanionTestSymbol, "",
		unadjustedCompanionTestEnd, model.AdjustmentNone, time.Now().UTC(), 0)
	if err != nil {
		t.Fatalf("read stored unadjusted revisions: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored unadjusted revisions = %d, want 2", len(stored))
	}
	for _, bar := range stored {
		if bar.SourceVersion != "eastmoney-test-unadjusted" {
			t.Fatalf("stored companion source_version = %q", bar.SourceVersion)
		}
	}

	// 第二次：none 已覆盖到最新交易日，不得再打一次 Provider。
	p.seenBases = nil
	svc.persistUnadjustedCompanion(ctx, p, unadjustedCompanionTestSymbol,
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 2, unadjustedCompanionTestEnd)
	if len(p.seenBases) != 0 {
		t.Fatalf("already covered unadjusted series must not fetch again, got %v", p.seenBases)
	}
}

// TestSelectUnadjustedCompanionSeriesSkipsStaleProvider 复现线上缺口：主采集
// 命中的 Provider 只给出落后于最新交易日的 none 序列。这种序列一旦落库，Quant
// 依旧读不到窗口内的数据，而且下一轮还会重复补采，永远补不上。
func TestSelectUnadjustedCompanionSeriesSkipsStaleProvider(t *testing.T) {
	stale := unadjustedTestBars(unadjustedCompanionTestSymbol, "pytdx-stale")[:1]
	for index := range stale {
		stale[index].Source = "pytdx"
	}
	fresh := unadjustedTestBars(unadjustedCompanionTestSymbol, "sina-fresh")
	for index := range fresh {
		fresh[index].Source = "sina"
	}
	primary := &basisSwitchBarProvider{name: "pytdx", unadjusted: stale}
	secondary := &basisSwitchBarProvider{name: "sina", unadjusted: fresh}
	svc := &DataService{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	accepted, source, detail := svc.selectUnadjustedCompanionSeries(
		context.Background(), []provider.DailyBarProvider{primary, secondary},
		unadjustedCompanionTestSymbol, unadjustedCompanionTestStart, unadjustedCompanionTestEnd,
		2, unadjustedCompanionTestEnd, time.Now().UTC(),
	)
	if detail != "" {
		t.Fatalf("a fresh fallback exists, selection must not report a gap: %s", detail)
	}
	if source != "sina" {
		t.Fatalf("selected provider = %q, want the fresh fallback", source)
	}
	if len(accepted) != 2 {
		t.Fatalf("selected bars = %d, want the fresh 2-bar series", len(accepted))
	}
	if accepted[len(accepted)-1].TradeDate != unadjustedCompanionTestEnd {
		t.Fatalf("selected last trade date = %s, want %s", accepted[len(accepted)-1].TradeDate, unadjustedCompanionTestEnd)
	}
	if len(primary.seenBases) != 1 || len(secondary.seenBases) != 1 {
		t.Fatalf("attempts = primary %v / fallback %v, want one each", primary.seenBases, secondary.seenBases)
	}
}

// TestSelectUnadjustedCompanionSeriesRefusesAllStale 覆盖全部候选都落后于最新
// 交易日的情形：宁可不落库让 Quant 继续 fail-closed，也不能把陈旧序列写进 PIT。
func TestSelectUnadjustedCompanionSeriesRefusesAllStale(t *testing.T) {
	staleBars := func(source string) []model.DailyBar {
		bars := unadjustedTestBars(unadjustedCompanionTestSymbol, source+"-stale")[:1]
		for index := range bars {
			bars[index].Source = source
		}
		return bars
	}
	primary := &basisSwitchBarProvider{name: "pytdx", unadjusted: staleBars("pytdx")}
	secondary := &basisSwitchBarProvider{name: "sina", unadjusted: staleBars("sina")}
	svc := &DataService{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	accepted, source, detail := svc.selectUnadjustedCompanionSeries(
		context.Background(), []provider.DailyBarProvider{primary, secondary},
		unadjustedCompanionTestSymbol, unadjustedCompanionTestStart, unadjustedCompanionTestEnd,
		2, unadjustedCompanionTestEnd, time.Now().UTC(),
	)
	if accepted != nil || source != "" {
		t.Fatalf("stale-only candidates must not be selected, got %d bar(s) from %q", len(accepted), source)
	}
	if !strings.Contains(detail, "lags required") {
		t.Fatalf("gap detail = %q, want the lagging coverage spelled out", detail)
	}
	for _, name := range []string{"pytdx", "sina"} {
		if !strings.Contains(detail, name) {
			t.Fatalf("gap detail = %q, want %s reported", detail, name)
		}
	}
}

// TestSelectUnadjustedCompanionSeriesTakesFirstCoveringCandidate 保证候选按顺序
// 短路：主 Provider 已经覆盖时不得再打后续 Provider，避免每次采集成倍放大请求。
func TestSelectUnadjustedCompanionSeriesTakesFirstCoveringCandidate(t *testing.T) {
	fresh := unadjustedTestBars(unadjustedCompanionTestSymbol, "pytdx-fresh")
	for index := range fresh {
		fresh[index].Source = "pytdx"
	}
	primary := &basisSwitchBarProvider{name: "pytdx", unadjusted: fresh}
	fallback := &basisSwitchBarProvider{name: "sina", unadjusted: fresh}
	svc := &DataService{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	_, source, detail := svc.selectUnadjustedCompanionSeries(
		context.Background(), []provider.DailyBarProvider{primary, fallback},
		unadjustedCompanionTestSymbol, unadjustedCompanionTestStart, unadjustedCompanionTestEnd,
		2, unadjustedCompanionTestEnd, time.Now().UTC(),
	)
	if detail != "" || source != "pytdx" {
		t.Fatalf("selection = %q (%s), want the primary that already covers the window", source, detail)
	}
	if len(fallback.seenBases) != 0 {
		t.Fatalf("fallback must not be queried once the primary covers the window, got %v", fallback.seenBases)
	}
}

func TestUnadjustedCompanionCandidatesPrefersPrimaryAndDeduplicates(t *testing.T) {
	primary := &basisSwitchBarProvider{name: "pytdx"}
	other := &basisSwitchBarProvider{name: "sina"}
	sameName := &basisSwitchBarProvider{name: "pytdx"}
	svc := &DataService{barProviders: []provider.DailyBarProvider{other, sameName, nil}}
	candidates := svc.unadjustedCompanionCandidates(primary)
	if len(candidates) != 2 {
		t.Fatalf("candidates = %d, want primary plus one distinct fallback", len(candidates))
	}
	if candidates[0] != primary || candidates[1] != other {
		t.Fatalf("candidate order = [%s %s], want primary first then sina", candidates[0].Name(), candidates[1].Name())
	}
}

// TestAdjustedDailyBarsReadAlsoPreparesUnadjustedPITRevision 验证：
// 即使展示侧直接从 MariaDB 读到复权行情，也必须补齐 Quant 使用的不复权 PIT revision。
func TestAdjustedDailyBarsReadAlsoPreparesUnadjustedPITRevision(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	const symbol = "603998.SH"
	cleanup := func() {
		if _, err := db.ExecContext(context.Background(), `DELETE FROM market_data_daily_bar_versions WHERE symbol=?`, symbol); err != nil {
			t.Logf("cleanup revisions: %v", err)
		}
		if _, err := db.ExecContext(context.Background(), `DELETE FROM market_data_daily_bars WHERE symbol=?`, symbol); err != nil {
			t.Logf("cleanup bars: %v", err)
		}
	}
	cleanup()
	defer cleanup()

	observedAt := time.Now().UTC().Add(-time.Minute)
	adjusted := unadjustedTestBars(symbol, "eastmoney-test-adjusted")
	for index := range adjusted {
		adjusted[index].AdjustmentBasis = model.AdjustmentForward
		adjusted[index].AdjustmentMethod = "eastmoney_fqt_1"
		adjusted[index].AdjustmentRefDate = unadjustedCompanionTestEnd
		adjusted[index].FetchedAt = observedAt
		adjusted[index].NormalizedAt = observedAt
		adjusted[index].NormalizationVer = normalize.Version
	}
	if err := store.UpsertBars(ctx, adjusted); err != nil {
		t.Fatalf("seed adjusted daily bars: %v", err)
	}

	barProvider := &basisSwitchBarProvider{
		name:       "eastmoney",
		unadjusted: unadjustedTestBars(symbol, "eastmoney-test-unadjusted"),
	}
	svc := NewWithCapabilities(
		nil, nil, []provider.DailyBarProvider{barProvider},
		cache.NewDisabled(), store,
		time.Second, time.Minute, 10, 100,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 3, CircuitCooldown: time.Second},
		nil,
	)

	bars, _, _, err := svc.DailyBars(ctx, symbol, unadjustedCompanionTestStart,
		unadjustedCompanionTestEnd, 2, model.AdjustmentForward)
	if err != nil {
		t.Fatalf("read adjusted daily bars: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("adjusted daily bars = %d, want 2", len(bars))
	}
	if len(barProvider.seenBases) == 0 || barProvider.seenBases[len(barProvider.seenBases)-1] != model.AdjustmentNone {
		t.Fatalf("provider bases = %v, want unadjusted companion capture", barProvider.seenBases)
	}
	stored, err := store.ListBarsAsOf(ctx, symbol, unadjustedCompanionTestStart,
		unadjustedCompanionTestEnd, model.AdjustmentNone, time.Now().UTC(), 2)
	if err != nil {
		t.Fatalf("read unadjusted PIT revisions: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("unadjusted PIT revisions = %d, want 2", len(stored))
	}
}

// 当所有 Provider 都无法提供展示侧 forward 数据时，Data 仍必须独立尝试 none
// 采集；否则行情请求失败会连带让 Quant 永远没有 PIT 输入。
func TestAdjustedDailyBarsProviderFailureStillPreparesUnadjustedPITRevision(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB: %v", err)
	}
	defer db.Close()

	const symbol = "603997.SH"
	cleanup := func() {
		if _, err := db.ExecContext(context.Background(), `DELETE FROM market_data_daily_bar_versions WHERE symbol=?`, symbol); err != nil {
			t.Logf("cleanup revisions: %v", err)
		}
		if _, err := db.ExecContext(context.Background(), `DELETE FROM market_data_daily_bars WHERE symbol=?`, symbol); err != nil {
			t.Logf("cleanup bars: %v", err)
		}
	}
	cleanup()
	defer cleanup()

	noneBars := unadjustedTestBars(symbol, "netease-test-unadjusted")
	for index := range noneBars {
		noneBars[index].Source = "netease"
	}
	barProvider := &basisSwitchBarProvider{
		name:       "netease",
		unadjusted: noneBars,
		forwardErr: errors.New("forward adjustment unavailable"),
	}
	clock := fixedClock{at: time.Now().UTC()}
	calendarProvider := &rangeTradingCalendarProvider{now: clock.at}
	svc := NewWithCapabilitiesAndClock(nil, nil, []provider.DailyBarProvider{barProvider},
		cache.NewDisabled(), store, time.Second, time.Minute, 10, 100,
		ResilienceConfig{}, nil, clock)
	svc.SetTradingCalendarProviders([]provider.TradingCalendarProvider{calendarProvider})

	_, _, _, requestErr := svc.DailyBars(ctx, symbol,
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 2, model.AdjustmentForward)
	if requestErr == nil {
		t.Fatal("forward request must retain its provider failure")
	}
	if len(barProvider.seenBases) != 2 ||
		barProvider.seenBases[0] != model.AdjustmentForward ||
		barProvider.seenBases[1] != model.AdjustmentNone {
		t.Fatalf("provider adjustment calls = %v, want forward failure followed by independent none capture", barProvider.seenBases)
	}

	stored, err := store.ListBarsAsOf(ctx, symbol, unadjustedCompanionTestStart,
		unadjustedCompanionTestEnd, model.AdjustmentNone, time.Now().UTC(), 2)
	if err != nil {
		t.Fatalf("read unadjusted PIT revisions: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("unadjusted PIT revisions = %d, want 2", len(stored))
	}
	for _, bar := range stored {
		if bar.Source != "netease" || bar.AdjustmentBasis != model.AdjustmentNone {
			t.Fatalf("stored unadjusted revision has wrong identity: source=%q basis=%q", bar.Source, bar.AdjustmentBasis)
		}
	}
}
