package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/config"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
)

func testConfig() config.Config {
	return config.Config{
		RequestTimeout:          10 * time.Second,
		ProviderTimeout:         5 * time.Second,
		CircuitFailureThreshold: 3,
		CircuitCooldown:         30 * time.Second,
		QuoteCacheTTL:           30 * time.Second,
		BarsCacheTTL:            5 * time.Minute,
		DefaultDailyBars:        120,
		MaxDailyBars:            2000,
		Adjustment:              "forward_adjusted",
		ProviderPriority:        []string{"eastmoney"},
		ProviderSettings: map[string]config.ProviderSettings{
			"eastmoney": {Enabled: true, Quote: true, DailyBars: true},
		},
	}
}

func testDependencies() Dependencies {
	return Dependencies{
		cache:  cache.NewDisabled(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestNewBuildsHTTPAndDiagnostics(t *testing.T) {
	module, err := new(testConfig(), testDependencies())
	if err != nil {
		t.Fatalf("new() error = %v", err)
	}
	if module.Application() == nil {
		t.Fatal("Application() returned nil")
	}
	if (*Module)(nil).Application() != nil {
		t.Fatal("nil Module Application() must return nil")
	}
	if module.InProcessHandler() == nil {
		t.Fatal("InProcessHandler() returned nil")
	}
	if module.Diagnostics() == nil {
		t.Fatal("Diagnostics() returned nil")
	}
	if err := module.Diagnostics().Ready(context.Background()); err != nil {
		t.Fatalf("Diagnostics.Ready() error = %v", err)
	}
	if got := module.Diagnostics().ProviderDiagnostics(); len(got) == 0 {
		t.Fatal("ProviderDiagnostics() returned no configured provider")
	}
	summary := module.ProviderSummary()
	if len(summary.All) != 1 || summary.All[0] != "eastmoney" ||
		len(summary.Quotes) != 1 || len(summary.DailyBars) != 1 {
		t.Fatalf("ProviderSummary() = %+v", summary)
	}
	summary.All[0] = "mutated"
	if module.ProviderSummary().All[0] != "eastmoney" {
		t.Fatal("ProviderSummary() must return a defensive copy")
	}
	if err := module.Close(context.Background()); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := module.Close(context.Background()); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

func TestNewWithResourcesRejectsMissingSharedInfrastructure(t *testing.T) {
	if _, err := NewWithResources(testConfig(), nil, nil, testDependencies()); err == nil {
		t.Fatal("NewWithResources() must reject a missing shared MariaDB connection")
	}
}

func TestSchemaStatementsAvailableWithoutStorage(t *testing.T) {
	statements := repository.SchemaStatements()
	if len(statements) != 25 {
		t.Fatalf("MarketData schema statement count = %d, want 25", len(statements))
	}
	var hasSnapshotPayloadKind, hasBuiltInPolicy bool
	for _, statement := range statements {
		hasSnapshotPayloadKind = hasSnapshotPayloadKind || strings.Contains(statement, "payload_kind")
		hasBuiltInPolicy = hasBuiltInPolicy || strings.Contains(statement, "dailybars-v2-access")
		if strings.Contains(strings.ToUpper(statement), "ALTER TABLE") {
			t.Fatalf("current MarketData schema contains historical ALTER statement: %s", statement)
		}
	}
	if !hasSnapshotPayloadKind || !hasBuiltInPolicy {
		t.Fatalf("current MarketData schema missing snapshot payload or built-in policy: payload_kind=%v built_in_policy=%v", hasSnapshotPayloadKind, hasBuiltInPolicy)
	}
}
func TestNewRejectsMissingConfiguredInfrastructure(t *testing.T) {
	cfg := testConfig()
	cfg.MySQLDSN = "market-data-test-dsn"
	if _, err := new(cfg, testDependencies()); err == nil {
		t.Fatal("new() must reject configured MariaDB without an injected Store")
	}

	cfg = testConfig()
	cfg.RedisAddr = "127.0.0.1:6379"
	if _, err := new(cfg, Dependencies{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}); err == nil {
		t.Fatal("new() must reject configured Redis without an injected Cache")
	}
}

func TestNewRejectsUnknownProvider(t *testing.T) {
	cfg := testConfig()
	cfg.ProviderPriority = []string{"unknown-provider"}
	if _, err := new(cfg, testDependencies()); err == nil {
		t.Fatal("new() must reject an unknown configured provider")
	}
}

type typedNilCache struct{}

func (*typedNilCache) Get(context.Context, string) ([]byte, bool, error)        { return nil, false, nil }
func (*typedNilCache) Set(context.Context, string, []byte, time.Duration) error { return nil }
func (*typedNilCache) Ping(context.Context) error                               { return nil }

func TestNewRejectsTypedNilCacheWhenRedisIsConfigured(t *testing.T) {
	cfg := testConfig()
	cfg.RedisAddr = "redis:6379"
	var cacheDependency *typedNilCache
	deps := testDependencies()
	deps.cache = cacheDependency
	if _, err := new(cfg, deps); err == nil {
		t.Fatal("new() must reject a typed nil Cache when Redis is configured")
	}
}

func TestNewReplacesTypedNilCacheWhenRedisIsNotConfigured(t *testing.T) {
	cfg := testConfig()
	var cacheDependency *typedNilCache
	deps := testDependencies()
	deps.cache = cacheDependency
	module, err := new(cfg, deps)
	if err != nil {
		t.Fatalf("new() should replace a typed nil optional Cache with disabled cache: %v", err)
	}
	if err := module.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

// 复合交易状态能力可以从其他已启用的 StockBasicProvider 获取上市日期，
// 不要求上市日期、交易日历与交易状态必须由同一个 Provider 提供。
func TestNewAllowsSecurityTradingStatusWithoutSameProviderStockBasic(t *testing.T) {
	cfg := testConfig()
	cfg.ProviderPriority = []string{"eastmoney", "tushare"}
	cfg.ProviderSettings["tushare"] = config.ProviderSettings{Enabled: true, SecurityTradingStatus: true, TradingCalendar: true}
	cfg.TushareToken = "test-token"

	module, err := new(cfg, testDependencies())
	if err != nil {
		t.Fatalf("security-trading-status must allow stock-basic fallback from another provider: %v", err)
	}
	defer module.Close(context.Background())
	if module.Diagnostics() == nil || module.InProcessHandler() == nil {
		t.Fatal("module diagnostics and HTTP handler must remain available")
	}
}

func TestNewKeepsServiceAvailableWhenProviderCapabilityIsNotImplemented(t *testing.T) {
	cfg := testConfig()
	cfg.ProviderPriority = []string{"tushare"}
	cfg.TushareToken = "test-token"
	cfg.ProviderSettings = map[string]config.ProviderSettings{
		"tushare": {
			Enabled: true, Quote: true, DailyBars: true,
			StockBasic: true, TradingCalendar: true, SecurityTradingStatus: true,
		},
	}

	module, err := new(cfg, testDependencies())
	if err != nil {
		t.Fatalf("unimplemented optional quote capability must not prevent module startup: %v", err)
	}
	defer module.Close(context.Background())

	summary := module.ProviderSummary()
	if len(summary.All) != 1 || summary.All[0] != "tushare" {
		t.Fatalf("enabled Tushare provider must remain registered: %+v", summary)
	}
	if len(summary.Quotes) != 0 {
		t.Fatalf("unimplemented Tushare quote capability must not be advertised as available: %+v", summary.Quotes)
	}
	if module.Diagnostics() == nil || module.InProcessHandler() == nil {
		t.Fatal("module diagnostics and HTTP handler must remain available")
	}
}
