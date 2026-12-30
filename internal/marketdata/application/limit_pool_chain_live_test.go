package application_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/cache"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
	"example.com/stock-analysis-flow/internal/marketdata/service"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"

	_ "github.com/go-sql-driver/mysql"
)

const (
	liveChainSymbol  = "600519.SH"
	liveChainPurpose = "risk_review"
)

func initializeLiveLimitPoolSchema(ctx context.Context, db *sql.DB) error {
	for i, statement := range repository.SchemaStatements() {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize Data schema statement %d: %w", i+1, err)
		}
	}
	return nil
}

// TestLiveLimitPoolFactsProductionChain 验证真实 Eastmoney 数据在缺少来源业务时间时
// 会被生产快照链路拒绝，不能因历史请求日期或本地采集时间而绕过 PIT。
func TestLiveLimitPoolFactsProductionChain(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_LIMIT_POOL_CHAIN") != "1" {
		t.Skip("set MARKET_DATA_LIVE_LIMIT_POOL_CHAIN=1 to run the real limit-pool production chain")
	}
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open MariaDB handle: %v", err)
	}
	defer db.Close()
	if err := initializeLiveLimitPoolSchema(ctx, db); err != nil {
		t.Fatalf("initialize Data schema: %v", err)
	}
	store, err := repository.OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open Data store: %v", err)
	}
	defer store.Close()
	if err := store.ValidateSchema(ctx); err != nil {
		t.Fatalf("validate Data schema: %v", err)
	}

	now := time.Now().UTC()
	tradeDate := liveChainTradeDate(t, now)
	publishLiveChainLimitPoolPolicy(t, ctx, store, now)

	client := provider.NewEastmoney(20*time.Second, "", "")
	reader := service.NewWithCapabilities(
		[]provider.NamedProvider{client}, nil, nil, cache.NewDisabled(), store,
		time.Second, time.Second, 120, 2000, service.ResilienceConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	reader.SetLimitPoolProviders([]provider.LimitPoolProvider{client})

	owner, err := marketdataapplication.NewDataAuthorizationOwner(store, store)
	if err != nil {
		t.Fatalf("create Data authorization owner: %v", err)
	}
	creator, err := marketdataapplication.NewLimitPoolFactsSnapshotCreator(reader, store, owner)
	if err != nil {
		t.Fatalf("create limit-pool facts Creator: %v", err)
	}

	principalCtx, err := platformsecurity.WithPrincipal(ctx, platformsecurity.Principal{
		Kind:       platformsecurity.IdentityService,
		AuthMethod: platformsecurity.AuthMethodServiceBearer,
		Subject:    "researchflow",
		Scopes:     []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatalf("attach trusted service principal: %v", err)
	}

	// 即使采集发生在研究截止点之后，历史事实也必须有来源业务 available_at。
	// 当前 Eastmoney 响应未暴露该时间，生产链路应明确拒绝，不能用 FetchedAt 或 trade_date 补齐。
	systemAsOf := now.Add(2 * time.Minute).Truncate(time.Second)
	_, err = creator.Create(principalCtx, liveChainSymbol, tradeDate, systemAsOf, liveChainPurpose)
	if err == nil {
		t.Fatal("production chain accepted Eastmoney limit-pool facts without source business available_at")
	}
	if !strings.Contains(err.Error(), "source business available_at is missing or inconsistent with trade_date") {
		t.Fatalf("production chain rejected the data for an unexpected reason: %v", err)
	}
	t.Logf("LIVE_LIMIT_POOL_CHAIN_BLOCKED source=eastmoney trade_date=%s reason=source_business_available_time_unknown", tradeDate)
}

// TestLiveLimitPoolFactsRejectsHistoricalObservationWithoutSourceTime 验证晚采集的历史池
// 也不能仅凭 trade_date 获准进入 PIT；缺少来源业务时间仍必须拒绝。
func TestLiveLimitPoolFactsRejectsHistoricalObservationWithoutSourceTime(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_LIMIT_POOL_CHAIN") != "1" {
		t.Skip("set MARKET_DATA_LIVE_LIMIT_POOL_CHAIN=1 to run the real limit-pool production chain")
	}
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open MariaDB handle: %v", err)
	}
	defer db.Close()
	if err := initializeLiveLimitPoolSchema(ctx, db); err != nil {
		t.Fatalf("initialize Data schema: %v", err)
	}
	store, err := repository.OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open Data store: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	tradeDate := liveChainTradeDate(t, now)
	publishLiveChainLimitPoolPolicy(t, ctx, store, now)

	client := provider.NewEastmoney(20*time.Second, "", "")
	reader := service.NewWithCapabilities(
		[]provider.NamedProvider{client}, nil, nil, cache.NewDisabled(), store,
		time.Second, time.Second, 120, 2000, service.ResilienceConfig{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	reader.SetLimitPoolProviders([]provider.LimitPoolProvider{client})
	owner, err := marketdataapplication.NewDataAuthorizationOwner(store, store)
	if err != nil {
		t.Fatalf("create Data authorization owner: %v", err)
	}
	creator, err := marketdataapplication.NewLimitPoolFactsSnapshotCreator(reader, store, owner)
	if err != nil {
		t.Fatalf("create limit-pool facts Creator: %v", err)
	}

	principalCtx, err := platformsecurity.WithPrincipal(ctx, platformsecurity.Principal{
		Kind:       platformsecurity.IdentityService,
		AuthMethod: platformsecurity.AuthMethodServiceBearer,
		Subject:    "researchflow",
		Scopes:     []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatalf("attach trusted service principal: %v", err)
	}

	// 研究截止时间在交易日收盘之后，但 Eastmoney 未提供来源业务 available_at。
	// 不能因请求的是历史 trade_date 就推断当日收盘时已公开。
	early := now.Add(-time.Minute)
	_, err = creator.Create(principalCtx, liveChainSymbol, tradeDate, early, liveChainPurpose)
	if err == nil {
		t.Fatal("historical limit-pool facts without source business available_at must be rejected")
	}
	if !strings.Contains(err.Error(), "source business available_at is missing or inconsistent with trade_date") {
		t.Fatalf("historical limit-pool facts rejected for an unexpected reason: %v", err)
	}
}

// liveChainTradeDate 返回最近一个已收盘的交易日（不含周末）。收盘前当日池不完整，
// 必须退到上一个工作日，否则 Creator 的收盘约束会拒绝。
func liveChainTradeDate(t *testing.T, now time.Time) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	local := now.In(loc)
	latest := local
	if local.Hour() < 15 || (local.Hour() == 15 && local.Minute() < 30) {
		latest = local.AddDate(0, 0, -1)
	}
	for offset := 0; offset < 10; offset++ {
		day := latest.AddDate(0, 0, -offset)
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		return day.Format("2006-01-02")
	}
	t.Fatal("no weekday trade date within 10 days")
	return ""
}

// publishLiveChainLimitPoolPolicy 发布 limit-pool-facts-access 的当前策略。
// 它是测试专用策略（主体 service:researchflow、用途 risk_review），不改变生产策略；
// 已存在兼容策略时直接复用，避免同一数据库上第二次运行因版本冲突失败。
func publishLiveChainLimitPoolPolicy(t *testing.T, ctx context.Context, store *repository.Store, now time.Time) {
	t.Helper()
	expectedCurrent := ""
	current, err := store.ResolveCurrentDataAuthorizationPolicyByRef(ctx, authorization.LimitPoolFactsPolicyRef)
	switch {
	case err == nil:
		if liveChainPolicyCovers(current.Policy) {
			return
		}
		expectedCurrent = current.Version.PolicyVersion
	case errors.Is(err, marketdataapp.ErrDataAuthorizationPolicyNotPublished):
	default:
		t.Fatalf("resolve current limit-pool access policy: %v", err)
	}

	policy := authorization.DataAccessPolicy{
		Status:          authorization.PolicyApproved,
		AllowedSubjects: []string{"principal:service:researchflow"},
		AllowedPurposes: []string{liveChainPurpose},
		RequiredScopes:  []string{platformsecurity.ScopeDataRead},
		EffectiveAt:     now.Add(-time.Hour).UTC(),
	}
	payload, err := json.Marshal(policy)
	if err != nil {
		t.Fatalf("marshal data access policy: %v", err)
	}
	sum := sha256.Sum256(payload)
	// 版本必须每次不同：同一版本号换载荷会被仓储判为冲突。
	version := "live-chain-" + now.Format("20060102T150405.000000000")
	value := authorization.PolicyVersion{
		PolicyType:    authorization.DataAccessPolicyType,
		PolicyRef:     authorization.LimitPoolFactsPolicyRef,
		PolicyVersion: version,
		Payload:       payload,
		PayloadHash:   hex.EncodeToString(sum[:]),
		CreatedAt:     now,
	}
	audit := marketdataapp.DataAuthorizationPolicyPublicationAudit{
		ActorRef:   "principal:owner",
		RequestID:  "live-limit-pool-chain-" + now.Format("20060102150405"),
		OccurredAt: now,
	}
	if err := store.PublishDataAuthorizationPolicyVersion(ctx, expectedCurrent, value, audit); err != nil {
		t.Fatalf("publish limit-pool access policy: %v", err)
	}
}

// liveChainPolicyCovers 判断已发布的策略是否已满足本用例的访问需求。
func liveChainPolicyCovers(policy authorization.DataAccessPolicy) bool {
	if policy.Status != authorization.PolicyApproved {
		return false
	}
	hasSubject, hasPurpose, hasScope := false, false, false
	for _, subject := range policy.AllowedSubjects {
		if subject == "principal:service:researchflow" {
			hasSubject = true
		}
	}
	for _, purpose := range policy.AllowedPurposes {
		if purpose == liveChainPurpose {
			hasPurpose = true
		}
	}
	for _, scope := range policy.RequiredScopes {
		if scope == platformsecurity.ScopeDataRead {
			hasScope = true
		}
	}
	return hasSubject && hasPurpose && hasScope
}
