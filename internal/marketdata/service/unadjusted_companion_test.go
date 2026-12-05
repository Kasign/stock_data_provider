package service

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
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
			Source: "eastmoney", SourceVersion: version, AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
		{Symbol: symbol, TradeDate: unadjustedCompanionTestEnd, Period: "1d", Open: 11, High: 11, Low: 11, Close: 11,
			Volume: &volume, VolumeUnit: "shares", Amount: &amount, AmountUnit: "CNY",
			Source: "eastmoney", SourceVersion: version, AdjustmentBasis: model.AdjustmentNone, QualityStatus: model.QualityValid},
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
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, unadjustedCompanionTestEnd)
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
		unadjustedCompanionTestStart, unadjustedCompanionTestEnd, 120, unadjustedCompanionTestEnd)
	if len(p.seenBases) != 0 {
		t.Fatalf("already covered unadjusted series must not fetch again, got %v", p.seenBases)
	}
}
