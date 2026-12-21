package application

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/service"
	marketdatatestutil "example.com/stock-analysis-flow/internal/marketdata/testutil"
	"github.com/go-sql-driver/mysql"
)

func TestLiveReaderGetDailyBarsV2PreservesProviderDecimalEvidence(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_PROVIDER_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_PROVIDER_TESTS=1 to run the real Data Application Port probe")
	}
	dsn := strings.TrimSpace(os.Getenv("MARKET_DATA_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not set")
	}
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse MARKET_DATA_TEST_MYSQL_DSN: %v", err)
	}
	if parsed.DBName != "market_data_probe" && !strings.HasSuffix(strings.ToLower(parsed.DBName), "_test") {
		t.Fatalf("unsafe live-probe database %q; expected market_data_probe or a dedicated _test database", parsed.DBName)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	store, db, err := marketdatatestutil.OpenMariaDBStore(ctx, dsn)
	if err != nil {
		t.Fatalf("open and migrate MariaDB for Data reader: %v", err)
	}
	defer db.Close()

	baostockProvider := provider.NewBaostock(baostock.NewClient(baostock.Config{}))
	backend := service.NewWithCapabilities(
		[]provider.NamedProvider{baostockProvider},
		nil,
		[]provider.DailyBarProvider{baostockProvider},
		cache.NewDisabled(),
		store,
		time.Minute,
		time.Minute,
		120,
		2000,
		service.ResilienceConfig{},
		slog.Default(),
	)
	backend.SetTradingCalendarProviders([]provider.TradingCalendarProvider{baostockProvider})
	reader, err := NewReader(backend)
	if err != nil {
		t.Fatalf("create Data Application Reader: %v", err)
	}

	snapshot, err := reader.GetDailyBarsV2(ctx, app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-10-30",
		Limit: 100, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2 real BaoStock request: %v", err)
	}
	if len(snapshot.Bars) == 0 {
		t.Fatal("real BaoStock Application Port returned no daily bars")
	}
	// BaoStock 返回请求区间内逐日交易状态；当前唯一质量缺口是来源未暴露发布时间戳。
	// 历史交易日状态属于稳定事实，且 Reader 已持久化不可变日历引用时，该缺口只作诊断，
	// 不应把完整日期覆盖错误降级。若日历没有引用或存在其他质量问题，服务层仍会降级。
	if snapshot.TradingCalendarRef == nil || snapshot.QualityStatus != app.QualityValid ||
		snapshot.CoverageEvidence.CalendarQualityStatus != app.QualityValid ||
		snapshot.CoverageEvidence.CoverageBasis != "exchange_calendar" {
		t.Fatalf("real V2 snapshot must preserve complete referenced historical calendar quality: %+v", snapshot)
	}
	if !containsReaderString(snapshot.Warnings, "daily_bar_coverage_calendar_snapshot_time_unverified") {
		t.Fatalf("calendar timestamp limitation must remain visible as a warning: %v", snapshot.Warnings)
	}
	if containsReaderString(snapshot.Warnings, "daily_bar_coverage_calendar_quality_unreliable") {
		t.Fatalf("timestamp-only calendar limitation must not be upgraded to an unreliable-calendar warning: %v", snapshot.Warnings)
	}

	var sample app.DailyBar
	for _, bar := range snapshot.Bars {
		if bar.ExactValues != nil {
			sample = bar
			break
		}
	}
	if sample.ExactValues == nil {
		t.Fatalf("real Provider raw decimal evidence did not reach the Application Port: %+v", snapshot.Bars[0])
	}
	if strings.TrimSpace(sample.SourceVersion) == "" || sample.FetchedAt.IsZero() {
		t.Fatalf("real V2 bar must preserve source version and fetched_at: %+v", sample)
	}
	for name, value := range map[string]string{
		"open": sample.ExactValues.Open, "high": sample.ExactValues.High,
		"low": sample.ExactValues.Low, "close": sample.ExactValues.Close,
		"raw_volume": sample.ExactValues.RawVolume,
	} {
		if strings.TrimSpace(value) == "" {
			t.Fatalf("real V2 exact %s is empty: %+v", name, sample.ExactValues)
		}
	}
	for name, evidence := range map[string]*app.DailyBarDecimalEvidence{
		"open": sample.ExactValues.OpenEvidence, "high": sample.ExactValues.HighEvidence,
		"low": sample.ExactValues.LowEvidence, "close": sample.ExactValues.CloseEvidence,
		"raw_volume": sample.ExactValues.RawVolumeEvidence,
	} {
		if evidence == nil || strings.TrimSpace(evidence.SourceToken) == "" ||
			evidence.EvidenceKind != string(model.DailyBarPrecisionEvidenceObservedToken) {
			t.Fatalf("real V2 %s precision evidence is missing or not an observed source token: %+v", name, evidence)
		}
	}

	report, err := json.Marshal(map[string]any{
		"provider": "baostock", "symbol": snapshot.Symbol, "interval": snapshot.Interval,
		"bar_count": len(snapshot.Bars), "quality_status": snapshot.QualityStatus,
		"calendar_ref":            snapshot.TradingCalendarRef,
		"calendar_quality_status": snapshot.CoverageEvidence.CalendarQualityStatus,
		"coverage_sufficient":     snapshot.CoverageEvidence.CoverageSufficient,
		"sample_trade_date":       sample.TradeDate,
		"exact_values":            sample.ExactValues,
		"source_version":          sample.SourceVersion,
	})
	if err != nil {
		t.Fatalf("marshal V2 evidence report: %v", err)
	}
	t.Logf("LIVE_DAILY_BARS_V2_APPLICATION_RESULT %s", report)
}
