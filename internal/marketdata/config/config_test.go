package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

func setDefaultProviderConfig(t *testing.T) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["eastmoney","tencent"],"adjustment_basis":"forward_adjusted","providers":{"eastmoney":{"enabled":true,"quote":true,"daily_bars":true,"stock_search":true},"tencent":{"enabled":true,"quote":true,"daily_bars":true,"stock_search":true}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
}

func TestLoadForRootAllowsRootInjectedStorage(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "")
	t.Setenv("MARKET_DATA_DB_HOST", "")
	t.Setenv("MARKET_DATA_DB_USER", "")
	t.Setenv("MARKET_DATA_DB_PASSWORD", "")
	t.Setenv("MARKET_DATA_DB_NAME", "")
	t.Setenv("MARKET_DATA_REDIS_ADDR", "")

	cfg, err := LoadForRoot()
	if err != nil {
		t.Fatalf("LoadForRoot() error = %v", err)
	}
	if cfg.MySQLDSN != "" || cfg.RedisAddr != "" {
		t.Fatalf("Root config must not create independent storage settings: MySQLDSN=%q RedisAddr=%q", cfg.MySQLDSN, cfg.RedisAddr)
	}
}

func TestLoadProviderConfigAndEnvironmentOverrides(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["eastmoney","tencent"],"adjustment_basis":"backward_adjusted","providers":{"eastmoney":{"enabled":true,"quote":false,"daily_bars":true},"tencent":{"enabled":true,"quote":true,"daily_bars":false}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_DEFAULT_ADJUSTMENT", "")
	t.Setenv("MARKET_DATA_ADJUSTMENT", "")
	t.Setenv("MARKET_DATA_EASTMONEY_ENABLED", "")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_SEARCH_ENABLED", "")
	t.Setenv("MARKET_DATA_TENCENT_STOCK_SEARCH_ENABLED", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Adjustment != "backward_adjusted" {
		t.Fatalf("adjustment=%s", cfg.Adjustment)
	}
	if cfg.ProviderSettings["eastmoney"].Quote || !cfg.ProviderSettings["eastmoney"].DailyBars {
		t.Fatalf("Eastmoney capabilities not loaded: %+v", cfg.ProviderSettings["eastmoney"])
	}
	if !cfg.ProviderSettings["tencent"].Quote || cfg.ProviderSettings["tencent"].DailyBars {
		t.Fatalf("Tencent capabilities not loaded: %+v", cfg.ProviderSettings["tencent"])
	}
	if !cfg.ProviderSettings["eastmoney"].StockSearch || !cfg.ProviderSettings["tencent"].StockSearch {
		t.Fatal("legacy provider config should inherit default stock-search capabilities when stock_search is omitted")
	}
	t.Setenv("MARKET_DATA_EASTMONEY_QUOTE_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["eastmoney"].Quote {
		t.Fatal("environment override should take precedence over provider config")
	}
}

func TestDefaultProviderCapabilitiesMatchDomesticPolicy(t *testing.T) {
	defaults := defaultProviderFile()
	if !defaults.Providers["baostock"].TradingCalendar || !defaults.Providers["baostock"].Fundamentals {
		t.Fatalf("BaoStock domestic capabilities must match configs/providers.json: %+v", defaults.Providers["baostock"])
	}
	if defaults.Providers["yahoo"].DailyBars {
		t.Fatalf("Yahoo overseas daily bars must stay disabled by default: %+v", defaults.Providers["yahoo"])
	}
	if defaults.Providers["tickflow"].IndexQuotes {
		t.Fatalf("TickFlow index quotes require an API key and must stay disabled by default: %+v", defaults.Providers["tickflow"])
	}
	if !defaults.Providers["netease"].Quote {
		t.Fatalf("NetEase domestic quote capability must match configs/providers.json: %+v", defaults.Providers["netease"])
	}
	if !defaults.Providers["eastmoney"].MarketCapitalFlow {
		t.Fatalf("Eastmoney market-wide capital flow must be enabled by default: %+v", defaults.Providers["eastmoney"])
	}
}

func TestLoadStockSearchCapabilityEnvironmentOverrides(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TENCENT_STOCK_SEARCH_ENABLED", "false")
	t.Setenv("MARKET_DATA_TENCENT_STOCK_SEARCH_URL", "https://smartbox.example.test/s3/")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_SEARCH_ENABLED", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["tencent"].StockSearch {
		t.Fatal("Tencent stock search should be disabled by its independent environment flag")
	}
	if !cfg.ProviderSettings["eastmoney"].StockSearch {
		t.Fatal("Eastmoney stock search should stay enabled independently")
	}
	if cfg.TencentStockSearchURL != "https://smartbox.example.test/s3/" {
		t.Fatalf("Tencent stock-search URL = %q", cfg.TencentStockSearchURL)
	}
}

func TestLoadOrderBookCapabilityEnvironmentOverrides(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_ORDER_BOOK_ENABLED", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["eastmoney"].OrderBook {
		t.Fatal("order-book capability must be independently disableable")
	}

	t.Setenv("MARKET_DATA_EASTMONEY_ORDER_BOOK_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["eastmoney"].OrderBook {
		t.Fatal("environment override must enable the order-book capability")
	}
}

func TestLoadEastmoneyHotRankingEndpointConfiguration(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_HOT_RANKINGS_URL", "https://rank.example.test/current")
	t.Setenv("MARKET_DATA_EASTMONEY_HOT_SURGE_URL", "https://rank.example.test/surge")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("valid Eastmoney hot-ranking endpoints should load: %v", err)
	}
	if cfg.EastmoneyHotRankingsURL != "https://rank.example.test/current" {
		t.Fatalf("popular ranking URL = %q", cfg.EastmoneyHotRankingsURL)
	}
	if cfg.EastmoneyHotSurgeURL != "https://rank.example.test/surge" {
		t.Fatalf("surge ranking URL = %q", cfg.EastmoneyHotSurgeURL)
	}

	t.Setenv("MARKET_DATA_EASTMONEY_HOT_SURGE_URL", "file:///tmp/surge")
	if _, err := Load(); err == nil {
		t.Fatal("non-HTTP(S) Eastmoney hot-ranking endpoint must fail configuration loading")
	}
}

func TestLoadRejectsInvalidStockSearchBoolean(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TENCENT_STOCK_SEARCH_ENABLED", "sometimes")
	if _, err := Load(); err == nil {
		t.Fatal("invalid stock-search capability boolean must fail configuration loading")
	}
}

func TestLoadRejectsInvalidDurationInsteadOfSilentlyDefaulting(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "fast")
	if _, err := Load(); err == nil {
		t.Fatal("invalid duration must fail configuration loading")
	}
}

func TestLoadRejectsInvalidBooleanForProviderCapability(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_BAOSTOCK_FUNDAMENTALS_ENABLED", "sometimes")

	if _, err := Load(); err == nil {
		t.Fatal("invalid provider capability boolean must fail instead of silently using the default")
	}
}

func TestLoadRejectsInvalidSecurityTradingStatusCapabilityBoolean(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED", "sometimes")

	if _, err := Load(); err == nil {
		t.Fatal("invalid security-trading-status capability boolean must fail instead of silently using the default")
	}
}

func TestLoadRejectsPlaceholderSecrets(t *testing.T) {
	setDefaultProviderConfig(t)
	if _, err := Load(); err == nil {
		t.Fatal("placeholder API key must not be accepted")
	}
}

func TestLoadRequiresStorageUnlessExplicitlyDisabledForSmokeTest(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "")
	t.Setenv("MARKET_DATA_REDIS_ADDR", "")
	if _, err := Load(); err == nil {
		t.Fatal("storage must be required by default")
	}
}

func TestLoadRejectsUnknownProviderConfigField(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	if err := os.WriteFile(file, []byte(`{"provider_priority":["eastmoney"],"typo":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	if _, err := Load(); err == nil {
		t.Fatal("unknown provider config fields must fail instead of being silently ignored")
	}
}

func TestLoadRejectsRetryValuesOutsideSupportedRange(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "6")
	if _, err := Load(); err == nil {
		t.Fatal("provider retries above 5 must fail configuration loading")
	}
}

func TestLoadRejectsNonIntegerRetryConfiguration(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "twice")
	if _, err := Load(); err == nil {
		t.Fatal("non-integer retry configuration must fail instead of silently using a default")
	}
}

func TestLoadRejectsRequestTimeoutTooShortForProviderRetriesAndFailover(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "25s")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	if _, err := Load(); err == nil {
		t.Fatal("request timeout must cover provider retries and failover rather than starving the fallback provider")
	}
}

func TestLoadDefaultTimeoutCoversDefaultTwoProviderRetryBudget(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	if _, err := Load(); err != nil {
		t.Fatalf("default request timeout should allow both configured providers to be tried: %v", err)
	}
}

func TestLoadDefaultTimeoutCoversFullDefaultProviderChain(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,tickflow,tencent,sina,netease,pytdx")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("default request timeout should cover the complete enabled quote and daily-bar failover chain: %v", err)
	}
	if cfg.RequestTimeout < 5*time.Minute {
		t.Fatalf("default request timeout=%s, want at least 5m for the complete provider chain", cfg.RequestTimeout)
	}
}

func TestLoadDefaultTimeoutCoversBaoStockFailoverBudget(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,tencent,sina")
	t.Setenv("MARKET_DATA_BAOSTOCK_ENABLED", "true")
	t.Setenv("MARKET_DATA_BAOSTOCK_QUOTE_ENABLED", "false")
	t.Setenv("MARKET_DATA_BAOSTOCK_DAILY_BARS_ENABLED", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("default request timeout should cover BaoStock failover budget: %v", err)
	}
	if cfg.RequestTimeout < 3*time.Minute {
		t.Fatalf("default request timeout=%s, want at least 3m for BaoStock-enabled failover", cfg.RequestTimeout)
	}
}

func TestLoadRejectsExplicitMissingProviderConfig(t *testing.T) {
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	if _, err := Load(); err == nil {
		t.Fatal("explicitly configured missing provider file must fail closed")
	}
}

func TestLoadDefaultTimeoutAccountsForSequentialBundleBudget(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "60s")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	if _, err := Load(); err == nil {
		t.Fatal("60s is insufficient for sequential quote + daily-bar failover budgets")
	}
}

func TestLoadRejectsMalformedProviderEndpointURL(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TENCENT_QUOTE_URL", "file:///tmp/quote")
	if _, err := Load(); err == nil {
		t.Fatal("non-http provider endpoint must fail during configuration validation")
	}
}

func TestLoadRejectsMalformedNeteaseQuoteEndpointURL(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_NETEASE_QUOTE_URL", "file:///tmp/netease-quote")

	if _, err := Load(); err == nil {
		t.Fatal("non-http NetEase quote endpoint must fail during configuration validation")
	}
}

func TestLoadRejectsProviderEndpointWithInlineQuery(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_QUOTE_URL", "https://example.test/quote?token=secret")
	if _, err := Load(); err == nil {
		t.Fatal("query parameters embedded in configured endpoint must not be silently replaced")
	}
}

func TestSplitListDoesNotDuplicateProviderNames(t *testing.T) {
	got := splitList("eastmoney, tencent,, EASTMONEY ")
	want := []string{"eastmoney", "tencent", "eastmoney"}
	if len(got) != len(want) {
		t.Fatalf("splitList returned duplicate entries unexpectedly: got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitList[%d]=%q want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}

func TestLoadSinaQuoteOnlyProvider(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["eastmoney","tencent","sina"],"adjustment_basis":"forward_adjusted","providers":{"eastmoney":{"enabled":true,"quote":true,"daily_bars":true},"tencent":{"enabled":true,"quote":true,"daily_bars":true},"sina":{"enabled":true,"quote":true,"daily_bars":false}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "130s")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_SINA_ENABLED", "")
	t.Setenv("MARKET_DATA_SINA_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_SINA_DAILY_BARS_ENABLED", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.ProviderPriority) != 3 || cfg.ProviderPriority[2] != "sina" {
		t.Fatalf("provider priority=%v", cfg.ProviderPriority)
	}
	sina := cfg.ProviderSettings["sina"]
	if !sina.Enabled || !sina.Quote || sina.DailyBars {
		t.Fatalf("Sina must be enabled for quotes only: %+v", sina)
	}
	if cfg.SinaQuoteURL != "https://hq.sinajs.cn/list=" {
		t.Fatalf("unexpected Sina quote URL %q", cfg.SinaQuoteURL)
	}
}

func TestLoadMiaoXiangSupplementIsOptInAndKeyGuarded(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_MX_ENABLED", "")
	t.Setenv("MARKET_DATA_MX_API_KEY", "")
	t.Setenv("MX_APIKEY", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("default config should load with MX disabled: %v", err)
	}
	if cfg.MXEnabled || cfg.MXAPIKey != "" {
		t.Fatalf("MX should be disabled by default: enabled=%t keyPresent=%t", cfg.MXEnabled, cfg.MXAPIKey != "")
	}

	t.Setenv("MARKET_DATA_MX_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("enabling MX without an API key must fail fast")
	}
	t.Setenv("MARKET_DATA_MX_API_KEY", "mx-test-key-12345678")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("MX with explicit key should load: %v", err)
	}
	if !cfg.MXEnabled || cfg.MXAPIKey != "mx-test-key-12345678" {
		t.Fatalf("MX opt-in config not applied: enabled=%t key=%q", cfg.MXEnabled, cfg.MXAPIKey)
	}
	t.Setenv("MARKET_DATA_MX_API_KEY", "replace-with-a-placeholder-key")
	if _, err := Load(); err == nil {
		t.Fatal("MX placeholder key must be rejected")
	}
}

func TestLoadBuildsMySQLDSNFromSeparateServiceSettings(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "")
	t.Setenv("MARKET_DATA_DB_HOST", "Mariadb")
	t.Setenv("MARKET_DATA_DB_PORT", "3306")
	t.Setenv("MARKET_DATA_DB_USER", "stock_analysis_server")
	t.Setenv("MARKET_DATA_DB_PASSWORD", "test-db-password")
	t.Setenv("MARKET_DATA_DB_NAME", "stock_analysis_server")
	t.Setenv("MARKET_DATA_DB_CHARSET", "utf8mb4")
	t.Setenv("MARKET_DATA_DB_TIMEZONE", "UTC")
	t.Setenv("MARKET_DATA_REDIS_ADDR", "Redis:6379")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mysqlDriver.ParseDSN(cfg.MySQLDSN)
	if err != nil {
		t.Fatalf("generated DSN is invalid: %v", err)
	}
	if parsed.User != "stock_analysis_server" || parsed.Passwd != "test-db-password" {
		t.Fatalf("unexpected generated DSN user/password: user=%q passwordPresent=%t", parsed.User, parsed.Passwd != "")
	}
	if !parsed.AllowNativePasswords {
		t.Fatal("generated DSN must preserve the MySQL driver's default native-password authentication support")
	}
	if parsed.Addr != "Mariadb:3306" || parsed.DBName != "stock_analysis_server" {
		t.Fatalf("unexpected generated DSN target: address=%q database=%q", parsed.Addr, parsed.DBName)
	}
	if !parsed.ParseTime || parsed.Loc.String() != "UTC" || !strings.Contains(cfg.MySQLDSN, "charset=utf8mb4") {
		t.Fatalf("unexpected generated DSN options: parseTime=%t location=%q dsn=%q", parsed.ParseTime, parsed.Loc, cfg.MySQLDSN)
	}
}

func TestLoadKeepsLegacyMySQLDSNAsTemporaryFallback(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_DB_HOST", "")
	t.Setenv("MARKET_DATA_DB_PORT", "")
	t.Setenv("MARKET_DATA_DB_USER", "")
	t.Setenv("MARKET_DATA_DB_PASSWORD", "")
	t.Setenv("MARKET_DATA_DB_NAME", "")
	t.Setenv("MARKET_DATA_DB_CHARSET", "")
	t.Setenv("MARKET_DATA_DB_TIMEZONE", "")
	legacy := "legacy_user:legacy_password@tcp(Mariadb:3306)/legacy_db?charset=utf8mb4&parseTime=true&loc=UTC"
	t.Setenv("MARKET_DATA_MYSQL_DSN", legacy)
	t.Setenv("MARKET_DATA_REDIS_ADDR", "Redis:6379")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MySQLDSN != legacy {
		t.Fatalf("legacy DSN fallback mismatch: got %q want legacy DSN", cfg.MySQLDSN)
	}
}

func TestLoadRejectsInvalidMarketDataDBPort(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_DB_HOST", "Mariadb")
	t.Setenv("MARKET_DATA_DB_PORT", "not-a-port")
	t.Setenv("MARKET_DATA_DB_USER", "stock_analysis_server")
	t.Setenv("MARKET_DATA_DB_NAME", "stock_analysis_server")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "")
	if _, err := Load(); err == nil {
		t.Fatal("invalid MARKET_DATA_DB_PORT must be rejected")
	}
}

func TestLoadUsesSharedMarketDataAdjustmentWhenServiceOverrideIsUnset(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_DEFAULT_ADJUSTMENT", "")
	t.Setenv("MARKET_DATA_ADJUSTMENT", "none")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Adjustment != "none" {
		t.Fatalf("adjustment=%q, want shared MARKET_DATA_ADJUSTMENT value none", cfg.Adjustment)
	}
}

func TestLoadBaoStockEnabledByDefaultAndDailyBarsOnly(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,tencent")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "3s")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "30s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "0")
	t.Setenv("MARKET_DATA_BAOSTOCK_ENABLED", "")
	t.Setenv("MARKET_DATA_BAOSTOCK_DAILY_BARS_ENABLED", "")
	t.Setenv("MARKET_DATA_BAOSTOCK_QUOTE_ENABLED", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["baostock"].Enabled || !cfg.ProviderSettings["baostock"].DailyBars || cfg.ProviderSettings["baostock"].Quote {
		t.Fatalf("BaoStock should be enabled as a daily-bar fallback only by default: %+v", cfg.ProviderSettings["baostock"])
	}
	if cfg.BaostockHost != "public-api.baostock.com" || cfg.BaostockPort != 10030 {
		t.Fatalf("unexpected BaoStock endpoint: %s:%d", cfg.BaostockHost, cfg.BaostockPort)
	}

	t.Setenv("MARKET_DATA_BAOSTOCK_ENABLED", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("explicit BaoStock disable should load: %v", err)
	}
	if cfg.ProviderSettings["baostock"].Enabled {
		t.Fatal("explicit environment disable must override default configuration")
	}

	t.Setenv("MARKET_DATA_BAOSTOCK_ENABLED", "true")
	t.Setenv("MARKET_DATA_BAOSTOCK_DAILY_BARS_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("opt-in BaoStock config should load: %v", err)
	}
	if !cfg.ProviderSettings["baostock"].Enabled || !cfg.ProviderSettings["baostock"].DailyBars || cfg.ProviderSettings["baostock"].Quote {
		t.Fatalf("unexpected BaoStock capabilities: %+v", cfg.ProviderSettings["baostock"])
	}

	t.Setenv("MARKET_DATA_BAOSTOCK_QUOTE_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("enabling an unimplemented capability must not reject configuration: %v", err)
	}
	if !cfg.ProviderSettings["baostock"].Quote {
		t.Fatal("BaoStock quote switch must preserve the explicit user setting")
	}
}

func TestLoadRejectsInvalidBaoStockPort(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_BAOSTOCK_PORT", "70000")
	if _, err := Load(); err == nil {
		t.Fatal("invalid BaoStock port must fail configuration loading")
	}
}

func TestLoadYahooFinanceDailyBarsCanBeOptedIn(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,yahoo,tencent,sina")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "4m")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_YAHOO_ENABLED", "true")
	t.Setenv("MARKET_DATA_YAHOO_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_YAHOO_DAILY_BARS_ENABLED", "true")
	t.Setenv("MARKET_DATA_YAHOO_CHART_URL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	yahoo := cfg.ProviderSettings["yahoo"]
	if !yahoo.Enabled || yahoo.Quote || !yahoo.DailyBars {
		t.Fatalf("Yahoo must be enabled for daily bars only: %+v", yahoo)
	}
	if cfg.YahooChartURL != "https://query1.finance.yahoo.com/v8/finance/chart" {
		t.Fatalf("unexpected Yahoo chart endpoint %q", cfg.YahooChartURL)
	}
}

func TestLoadYahooQuoteCanBeOptedInAndDailyBarsCanBeDisabled(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,yahoo,tencent,sina")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "5m")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_YAHOO_ENABLED", "true")
	t.Setenv("MARKET_DATA_YAHOO_QUOTE_ENABLED", "true")
	t.Setenv("MARKET_DATA_YAHOO_DAILY_BARS_ENABLED", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	yahoo := cfg.ProviderSettings["yahoo"]
	if !yahoo.Enabled || !yahoo.Quote || yahoo.DailyBars {
		t.Fatalf("Yahoo quote-only configuration should be accepted: %+v", yahoo)
	}
}

func TestLoadSinaDailyBarsCanBeEnabled(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,yahoo,tencent,sina")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "4m")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_SINA_ENABLED", "true")
	t.Setenv("MARKET_DATA_SINA_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_SINA_DAILY_BARS_ENABLED", "true")
	t.Setenv("MARKET_DATA_SINA_KLINE_URL", "https://example.test/kline")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	sina := cfg.ProviderSettings["sina"]
	if !sina.Enabled || !sina.Quote || !sina.DailyBars {
		t.Fatalf("Sina should expose quote and daily bars when opted in: %+v", sina)
	}
	if cfg.SinaKlineURL != "https://example.test/kline" {
		t.Fatalf("Sina K-line endpoint was not loaded: %q", cfg.SinaKlineURL)
	}
}

func TestLoadNeteaseDailyBarsIsOptInAndEndpointConfigurable(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,yahoo,tencent,sina,netease")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "5m")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_NETEASE_ENABLED", "true")
	t.Setenv("MARKET_DATA_NETEASE_QUOTE_ENABLED", "false")
	t.Setenv("MARKET_DATA_NETEASE_DAILY_BARS_ENABLED", "true")
	t.Setenv("MARKET_DATA_NETEASE_HISTORY_URL", "https://example.test/history")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	netease := cfg.ProviderSettings["netease"]
	if !netease.Enabled || netease.Quote || !netease.DailyBars {
		t.Fatalf("Netease must expose daily bars only when enabled: %+v", netease)
	}
	if cfg.NeteaseHistoryURL != "https://example.test/history" {
		t.Fatalf("unexpected Netease endpoint %q", cfg.NeteaseHistoryURL)
	}
}

func TestLoadNeteaseQuoteCanBeEnabledAndEndpointConfigured(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,baostock,yahoo,tencent,sina,netease")
	t.Setenv("MARKET_DATA_REQUEST_TIMEOUT", "5m")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "12s")
	t.Setenv("MARKET_DATA_PROVIDER_RETRIES", "1")
	t.Setenv("MARKET_DATA_NETEASE_ENABLED", "true")
	t.Setenv("MARKET_DATA_NETEASE_QUOTE_ENABLED", "true")
	t.Setenv("MARKET_DATA_NETEASE_DAILY_BARS_ENABLED", "false")
	t.Setenv("MARKET_DATA_NETEASE_QUOTE_URL", "https://example.test/quote")
	t.Setenv("MARKET_DATA_NETEASE_HISTORY_URL", "https://example.test/history")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	netease := cfg.ProviderSettings["netease"]
	if !netease.Enabled || !netease.Quote || netease.DailyBars {
		t.Fatalf("Netease capabilities not configured as expected: %+v", netease)
	}
	if cfg.NeteaseQuoteURL != "https://example.test/quote" {
		t.Fatalf("unexpected Netease quote endpoint %q", cfg.NeteaseQuoteURL)
	}
}

func TestEastmoneyStockBasicURLAndCapabilityCanBeConfigured(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_BASIC_URL", "https://example.test/f10")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_BASIC_ENABLED", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EastmoneyStockBasicURL != "https://example.test/f10" {
		t.Fatalf("stock-basic URL=%q", cfg.EastmoneyStockBasicURL)
	}
	if cfg.ProviderSettings["eastmoney"].StockBasic {
		t.Fatalf("stock-basic override must disable capability: %+v", cfg.ProviderSettings["eastmoney"])
	}
}

func TestEastmoneyStockBoardsURLAndCapabilityAreConfigurable(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_BOARDS_URL", "https://example.test/slist")
	t.Setenv("MARKET_DATA_EASTMONEY_STOCK_BOARDS_ENABLED", "true")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EastmoneyStockBoardsURL != "https://example.test/slist" {
		t.Fatalf("unexpected stock-boards endpoint %q", cfg.EastmoneyStockBoardsURL)
	}
	if !cfg.ProviderSettings["eastmoney"].StockBoards {
		t.Fatal("stock-boards environment override should enable capability")
	}
}

func TestEastmoneySectorRankingURLAndCapabilityAreConfigurable(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_SECTOR_RANKING_URL", "https://example.test/clist")
	t.Setenv("MARKET_DATA_EASTMONEY_SECTOR_RANKINGS_ENABLED", "true")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EastmoneySectorRankingURL != "https://example.test/clist" {
		t.Fatalf("unexpected sector-ranking endpoint %q", cfg.EastmoneySectorRankingURL)
	}
	if !cfg.ProviderSettings["eastmoney"].SectorRankings {
		t.Fatal("sector-ranking environment override should enable the capability")
	}
}

func TestEastmoneyIndexEndpointAndCapabilityAreConfigurable(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_INDEX_URL", "https://example.test/indices")
	t.Setenv("MARKET_DATA_EASTMONEY_INDEX_QUOTES_ENABLED", "true")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EastmoneyIndexURL != "https://example.test/indices" {
		t.Fatalf("unexpected index endpoint %q", cfg.EastmoneyIndexURL)
	}
	if !cfg.ProviderSettings["eastmoney"].IndexQuotes {
		t.Fatal("index-quote environment override should enable capability")
	}
}

func TestEastmoneyDragonTigerURLAndCapabilityAreConfigurable(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_DRAGON_TIGER_URL", "https://example.test/api/data/v1/get")
	t.Setenv("MARKET_DATA_EASTMONEY_DRAGON_TIGER_ENABLED", "true")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EastmoneyDragonTigerURL != "https://example.test/api/data/v1/get" {
		t.Fatalf("unexpected dragon-tiger endpoint %q", cfg.EastmoneyDragonTigerURL)
	}
	if !cfg.ProviderSettings["eastmoney"].DragonTiger {
		t.Fatal("dragon-tiger override should enable capability")
	}
	t.Setenv("MARKET_DATA_EASTMONEY_DRAGON_TIGER_ENABLED", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["eastmoney"].DragonTiger {
		t.Fatal("dragon-tiger should be disabled explicitly")
	}
}

func TestEastmoneyAnnouncementsDefaultOffAndEndpointConfigurable(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_EASTMONEY_ANNOUNCEMENTS_ENABLED", "")
	t.Setenv("MARKET_DATA_EASTMONEY_ANNOUNCEMENTS_URL", "https://example.test/api/security/ann")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["eastmoney"].Announcements {
		t.Fatal("announcements must remain disabled until target deployment acceptance")
	}
	if cfg.EastmoneyAnnouncementsURL != "https://example.test/api/security/ann" {
		t.Fatalf("unexpected announcement endpoint %q", cfg.EastmoneyAnnouncementsURL)
	}

	t.Setenv("MARKET_DATA_EASTMONEY_ANNOUNCEMENTS_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["eastmoney"].Announcements {
		t.Fatal("explicit opt-in should enable the announcements capability")
	}
	t.Setenv("MARKET_DATA_EASTMONEY_ANNOUNCEMENTS_ENABLED", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["eastmoney"].Announcements {
		t.Fatal("explicit false must disable announcements")
	}
}

func TestBaoStockFundamentalsDefaultAndEnvironmentOverrides(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_BAOSTOCK_FUNDAMENTALS_ENABLED", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["baostock"].Fundamentals {
		t.Fatal("BaoStock fundamentals should follow the domestic provider defaults")
	}
	t.Setenv("MARKET_DATA_BAOSTOCK_FUNDAMENTALS_ENABLED", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["baostock"].Fundamentals {
		t.Fatal("explicit false must disable fundamentals")
	}
	t.Setenv("MARKET_DATA_BAOSTOCK_FUNDAMENTALS_ENABLED", "true")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ProviderSettings["baostock"].Fundamentals {
		t.Fatal("explicit true must enable fundamentals")
	}
}

func TestLoadAcceptsXueqiuInProviderPriority(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["eastmoney","tencent","xueqiu"],"adjustment_basis":"forward_adjusted","providers":{"eastmoney":{"enabled":true,"quote":true,"daily_bars":true},"tencent":{"enabled":true,"quote":true,"daily_bars":true},"xueqiu":{"enabled":false,"hot_rankings":false}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "")
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_XUEQIU_ENABLED", "")
	t.Setenv("MARKET_DATA_XUEQIU_HOT_RANKINGS_ENABLED", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("configured Xueqiu priority should be accepted even when its capability is disabled: %v", err)
	}
	if len(cfg.ProviderPriority) != 3 || cfg.ProviderPriority[2] != "xueqiu" {
		t.Fatalf("provider priority=%v, want [eastmoney tencent xueqiu]", cfg.ProviderPriority)
	}
}

func TestLoadRejectsProviderEndpointWithEmptyQueryOrFragment(t *testing.T) {
	for _, tc := range []struct {
		name string
		url  string
	}{
		{name: "empty query", url: "https://example.test/kline?"},
		{name: "empty fragment", url: "https://example.test/kline#"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setDefaultProviderConfig(t)
			t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
			t.Setenv("MARKET_DATA_TENCENT_KLINE_URL", tc.url)
			if _, err := Load(); err == nil {
				t.Fatalf("endpoint %q must be rejected because it contains a query or fragment delimiter", tc.url)
			}
		})
	}
}

func TestLoadTickFlowIndexQuotesRequiresAPIKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["tickflow"],"adjustment_basis":"forward_adjusted","providers":{"tickflow":{"enabled":true,"quote":false,"daily_bars":true,"index_quotes":true}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TICKFLOW_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")
	t.Setenv("MARKET_DATA_TICKFLOW_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_DAILY_BARS_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED", "")

	want := "MARKET_DATA_TICKFLOW_QUOTE_ENABLED, MARKET_DATA_TICKFLOW_SECTOR_RANKINGS_ENABLED, MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED or MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED=true requires MARKET_DATA_TICKFLOW_API_KEY or TICKFLOW_API_KEY"
	if _, err := Load(); err == nil || err.Error() != want {
		t.Fatalf("TickFlow index quotes without API key must fail configuration validation, got %v", err)
	}
}

func TestLoadTickFlowMarketBreadthRequiresAPIKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := "{\"provider_priority\":[\"tickflow\"],\"adjustment_basis\":\"forward_adjusted\",\"providers\":{\"tickflow\":{\"enabled\":true,\"quote\":false,\"daily_bars\":true,\"index_quotes\":false,\"market_breadth\":true}}}"
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TICKFLOW_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")
	t.Setenv("MARKET_DATA_TICKFLOW_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_DAILY_BARS_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED", "")

	want := "MARKET_DATA_TICKFLOW_QUOTE_ENABLED, MARKET_DATA_TICKFLOW_SECTOR_RANKINGS_ENABLED, MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED or MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED=true requires MARKET_DATA_TICKFLOW_API_KEY or TICKFLOW_API_KEY"
	if _, err := Load(); err == nil || err.Error() != want {
		t.Fatalf("TickFlow market breadth without API key must fail configuration validation, got %v", err)
	}
}

func TestLoadTickFlowSectorRankingsRequiresAPIKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := "{\"provider_priority\":[\"tickflow\"],\"adjustment_basis\":\"forward_adjusted\",\"providers\":{\"tickflow\":{\"enabled\":true,\"quote\":false,\"daily_bars\":true,\"sector_rankings\":true,\"index_quotes\":false,\"market_breadth\":false}}}"
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TICKFLOW_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")
	t.Setenv("MARKET_DATA_TICKFLOW_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_DAILY_BARS_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_SECTOR_RANKINGS_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED", "")

	want := "MARKET_DATA_TICKFLOW_QUOTE_ENABLED, MARKET_DATA_TICKFLOW_SECTOR_RANKINGS_ENABLED, MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED or MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED=true requires MARKET_DATA_TICKFLOW_API_KEY or TICKFLOW_API_KEY"
	if _, err := Load(); err == nil || err.Error() != want {
		t.Fatalf("TickFlow sector rankings without API key must fail configuration validation, got %v", err)
	}
}

func TestLoadDisabledTickFlowDoesNotRequireAPIKeyForStaleCapabilities(t *testing.T) {
	file := filepath.Join(t.TempDir(), "providers.json")
	data := `{"provider_priority":["eastmoney","tickflow"],"adjustment_basis":"forward_adjusted","providers":{"eastmoney":{"enabled":true,"quote":true,"daily_bars":true},"tickflow":{"enabled":false,"quote":false,"daily_bars":false,"index_quotes":true,"market_breadth":true}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "")
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_TICKFLOW_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")
	t.Setenv("MARKET_DATA_TICKFLOW_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_QUOTE_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_DAILY_BARS_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_INDEX_QUOTES_ENABLED", "")
	t.Setenv("MARKET_DATA_TICKFLOW_MARKET_BREADTH_ENABLED", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("disabled TickFlow with stale capability flags must not require credentials: %v", err)
	}
	if cfg.ProviderSettings["tickflow"].Enabled {
		t.Fatal("TickFlow must remain disabled")
	}
	if !cfg.ProviderSettings["tickflow"].IndexQuotes || !cfg.ProviderSettings["tickflow"].MarketBreadth {
		t.Fatalf("test must preserve stale capability flags to cover the regression: %+v", cfg.ProviderSettings["tickflow"])
	}
}

func TestLoadForCollectorNeedsStorageButNotRedis(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_DB_HOST", "")
	t.Setenv("MARKET_DATA_DB_PORT", "")
	t.Setenv("MARKET_DATA_DB_USER", "")
	t.Setenv("MARKET_DATA_DB_PASSWORD", "")
	t.Setenv("MARKET_DATA_DB_NAME", "")
	t.Setenv("MARKET_DATA_REDIS_ADDR", "")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "collector:secret@tcp(127.0.0.1:3306)/market_data?parseTime=true&loc=UTC")
	t.Setenv("MARKET_DATA_PROVIDER_TIMEOUT", "20s")

	cfg, err := LoadForCollector()
	if err != nil {
		t.Fatalf("collector config must not require Redis: %v", err)
	}
	if cfg.MySQLDSN == "" {
		t.Fatal("collector config must keep the configured DSN")
	}
	if cfg.ProviderTimeout != 20*time.Second {
		t.Fatalf("provider timeout = %s, want 20s", cfg.ProviderTimeout)
	}
}

func TestLoadForCollectorFailsWithoutStorage(t *testing.T) {
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "false")
	t.Setenv("MARKET_DATA_DB_HOST", "")
	t.Setenv("MARKET_DATA_DB_USER", "")
	t.Setenv("MARKET_DATA_DB_NAME", "")
	t.Setenv("MARKET_DATA_MYSQL_DSN", "")
	if _, err := LoadForCollector(); err == nil {
		t.Fatal("missing storage configuration must fail instead of degrading silently")
	}
}

// Tushare 是当前唯一实现交易状态能力的 Provider；它的能力开关必须能像其它 20 项
// 能力一样被环境变量覆盖，否则容器部署（镜像不含 configs/、使用编译进二进制的默认
// providers.json）下，即使配置了 TUSHARE_ENABLED=true 与 token，交易状态能力也永远
// 打不开，Researchflow 的 quant.risk 会因 PROVIDER_UNAVAILABLE 恒失败。
func TestTushareSecurityTradingStatusCapabilityHonorsEnvironmentOverride(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "providers.json")
	data := `{"provider_priority":["eastmoney","tushare"],"adjustment_basis":"forward_adjusted","providers":{"eastmoney":{"enabled":true,"daily_bars":true},"tushare":{"enabled":false,"security_trading_status":false}}}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKET_DATA_PROVIDERS_CONFIG", file)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_DEFAULT_ADJUSTMENT", "")
	t.Setenv("MARKET_DATA_ADJUSTMENT", "")
	t.Setenv("MARKET_DATA_TUSHARE_ENABLED", "true")
	t.Setenv("MARKET_DATA_TUSHARE_TOKEN", "test-token")
	t.Setenv("MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	settings := cfg.ProviderSettings["tushare"]
	if !settings.Enabled || !settings.SecurityTradingStatus {
		t.Fatalf("Tushare security-trading-status capability must honor the environment override: %+v", settings)
	}

	// 显式 false 仍必须能关闭该能力。
	t.Setenv("MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderSettings["tushare"].SecurityTradingStatus {
		t.Fatalf("explicit false must disable the capability: %+v", cfg.ProviderSettings["tushare"])
	}
}

// 容器镜像不含 configs/，运行时用的是 defaultProviderFile() 这份硬编码默认值。
// 如果这里不启用 eastmoney 估值，容器部署的 /api/v1/market/valuations 会恒为 503，
// 只改 configs/marketdata/providers.json 不会生效。
func TestDefaultProviderFileEnablesEastmoneyValuations(t *testing.T) {
	file := defaultProviderFile()
	if !file.Providers["eastmoney"].Enabled || !file.Providers["eastmoney"].Valuations {
		t.Fatalf("default eastmoney must enable valuations: %+v", file.Providers["eastmoney"])
	}
}

func TestLoadAllowsTushareQuoteWithoutStaticPermissionProbe(t *testing.T) {
	setDefaultProviderConfig(t)
	t.Setenv("MARKET_DATA_ALLOW_NO_STORAGE", "true")
	t.Setenv("MARKET_DATA_PROVIDER_PRIORITY", "eastmoney,tushare")
	t.Setenv("MARKET_DATA_TUSHARE_ENABLED", "true")
	t.Setenv("MARKET_DATA_TUSHARE_TOKEN", "test-token")
	t.Setenv("MARKET_DATA_TUSHARE_QUOTE_ENABLED", "true")
	t.Setenv("MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED", "true")
	t.Setenv("MARKET_DATA_TUSHARE_STOCK_BASIC_ENABLED", "true")
	t.Setenv("MARKET_DATA_TUSHARE_TRADING_CALENDAR_ENABLED", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Tushare capability configuration must not require a startup permission probe: %v", err)
	}
	if !cfg.ProviderSettings["tushare"].Quote || !cfg.ProviderSettings["tushare"].SecurityTradingStatus {
		t.Fatalf("explicit Tushare capabilities were not preserved: %+v", cfg.ProviderSettings["tushare"])
	}
}
