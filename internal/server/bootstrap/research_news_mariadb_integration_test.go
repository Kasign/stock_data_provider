package bootstrap

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	newsplatform "example.com/stock-analysis-flow/internal/news/adapters/platform"
	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	platformauth "example.com/stock-analysis-flow/internal/platform/authorization"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchstorage "example.com/stock-analysis-flow/internal/research/storage"
	servermigration "example.com/stock-analysis-flow/internal/server/migration"
)

// 本文件是 News→Research 跨模块 MariaDB 联调验收（交接文档第 3 节第 3 项的 A 组）。
// 与 research_news_test.go 的空壳 &sql.DB{} 构造测试不同，这里所有依赖都是真实实例：
// 真实 MariaDB、真实双 namespace Migration、News Query、Research Bootstrap Service/Adapter 和冻结 Golden。
// B 组（Research Evidence 成功持久化）先验证无来源时间证据时严格 PIT fail-closed，
// 再通过测试专用 verified Evidence/Decision 夹具验证真实 Facade → Importer →
// research_evidence_records 成功链路。夹具只证明门禁通过后的跨模块行为，不代表
// 生产来源已准入；本文件不回填 published_at/observed_at，不使用 Mock Facade。

const (
	newsResearchDSNEnv    = "SERVER_RELAY_TEST_MYSQL_DSN"
	newsResearchNewsID    = "news_001"
	newsResearchCallerRef = "service:researchflow"
	newsResearchActiveKey = "active-v2"
	newsResearchOldKey    = "previous-v1"
	// 与 internal/research/storage/repository.go 的 pitTimeLayout 保持一致。
	newsResearchPITLayout = "2006-01-02T15:04:05.000000000Z"
)

var newsResearchDatabaseSeq atomic.Uint64

// openNewsResearchMariaDB 复用 Integration CI 已有的 admin DSN，按 relay 集成测试的
// 范式创建独立 database，避免与共用 integration_relay_test 的模块级测试互相污染。
func openNewsResearchMariaDB(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()
	dsn := os.Getenv(newsResearchDSNEnv)
	if dsn == "" {
		t.Skipf("%s 未配置，跳过 News→Research MariaDB 集成测试", newsResearchDSNEnv)
	}
	admin, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开 MariaDB admin 连接失败: %v", err)
	}
	if err := admin.PingContext(ctx); err != nil {
		_ = admin.Close()
		t.Fatalf("连接 MariaDB 失败: %v", err)
	}
	database := fmt.Sprintf("news_research_%d_%d", time.Now().UnixNano(), newsResearchDatabaseSeq.Add(1))
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+database+"`"); err != nil {
		_ = admin.Close()
		t.Fatalf("创建隔离 database %q 失败: %v", database, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+database+"`")
		_ = admin.Close()
	})

	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", newsResearchDSNEnv, err)
	}
	parsed.DBName = database
	connector, err := mysql.NewConnector(parsed)
	if err != nil {
		t.Fatalf("创建隔离 MariaDB connector 失败: %v", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("连接隔离 database 失败: %v", err)
	}

	// 与生产 Bootstrap 一致：两个 namespace 在同一 DB 上共存，表名前缀互不冲突。
	registry := servermigration.NewRegistry()
	if err := registry.Register("news", newsstorage.Migrations()); err != nil {
		t.Fatalf("注册 News Migration 失败: %v", err)
	}
	if err := registry.Register(researchstorage.MigrationNamespace, researchstorage.Migrations()); err != nil {
		t.Fatalf("注册 Research Migration 失败: %v", err)
	}
	if _, err := registry.RunWithReport(ctx, db); err != nil {
		t.Fatalf("应用 News/Research Migration 失败: %v", err)
	}
	return db
}

func loadNewsResearchCursorConfig(t *testing.T) newsconfig.Config {
	t.Helper()
	values := map[string]string{
		newsconfig.EvidenceCursorActiveKeyIDEnv: newsResearchActiveKey,
		newsconfig.EvidenceCursorKeyRingEnv:     `{"active-v2":"0123456789abcdef0123456789abcdef","previous-v1":"abcdef0123456789abcdef0123456789"}`,
	}
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}))
	if err != nil {
		t.Fatalf("加载 News Cursor Key Ring 配置失败: %v", err)
	}
	return cfg
}

// loadNewsResearchGoldenBinding 读取项目级冻结 Golden，绝不手写授权对象。
func loadNewsResearchGoldenBinding(t *testing.T) newsdomain.NewsAuthorizationBinding {
	t.Helper()
	path := filepath.Join("..", "..", "..", "doc", "整体任务规划", "golden", "NEWS-CTR-002-authorization-binding.golden.json")
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 NEWS-CTR-002 Golden 失败: %v", err)
	}
	var fixture struct {
		AuthorizationBinding newsdomain.NewsAuthorizationBinding `json:"authorization_binding"`
	}
	if err := json.Unmarshal(payload, &fixture); err != nil {
		t.Fatalf("解析 NEWS-CTR-002 Golden 失败: %v", err)
	}
	if err := newsdomain.ValidateNewsAuthorizationBinding(fixture.AuthorizationBinding); err != nil {
		t.Fatalf("NEWS-CTR-002 Golden 不合法: %v", err)
	}
	return fixture.AuthorizationBinding
}

// makeAllowedBinding 把 Golden 的 conditional 决策改成 allowed，并用公共
// GOV-CTR-006 JCS 实现重算指纹。绝不硬编码或跳过指纹校验。
func makeAllowedBinding(t *testing.T, golden newsdomain.NewsAuthorizationBinding) newsdomain.NewsAuthorizationBinding {
	t.Helper()
	binding := golden
	binding.AuthorizationRef.Decision = newsdomain.AuthorizationDecisionAllowed
	binding.AuthorizationRef.Conditions = []string{} // 必须是非 nil 空切片
	expiry := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	binding.AuthorizationRef.ExpiresAt = newsdomain.NullableDateTime{Present: true, Value: &expiry}
	refJSON, err := json.Marshal(binding.AuthorizationRef)
	if err != nil {
		t.Fatalf("序列化 AuthorizationRef 失败: %v", err)
	}
	snapshotJSON, err := json.Marshal(binding.PolicySnapshot)
	if err != nil {
		t.Fatalf("序列化 PolicySnapshot 失败: %v", err)
	}
	fingerprint, err := platformauth.Fingerprint(refJSON, snapshotJSON)
	if err != nil {
		t.Fatalf("重算 GOV-CTR-006 决策指纹失败: %v", err)
	}
	binding.AuthorizationRef.DecisionFingerprint = fingerprint
	return binding
}

// newsResearchSeedContent 返回与冻结 NEWS-CTR-002 授权快照
// content_level="snippet" 匹配的内容层。必须包含 snippet 级 Body：
// 只播 SourceSummary 时 actualEvidenceContentLevel 退化为 "summary"，
// 而 Research AddEvidence 的二次授权复核用实际级别查快照，会找不到
// "snippet" 快照并 fail-closed。fixture 与自检共用此函数，避免漂移。
func newsResearchSeedContent() newsdomain.ContentLayers {
	return newsdomain.ContentLayers{
		SourceSummary:       "SEC filing source summary",
		SourceSummaryOrigin: newsdomain.ContentOriginFeedSummary,
		Body: &newsdomain.ContentPayload{
			Origin: newsdomain.ContentOriginFeedBody,
			Format: newsdomain.ContentFormatPlainText,
			Kind:   newsdomain.ContentSnippet,
			Text:   "SEC filing snippet for News/Research integration",
		},
	}
}

// newsResearchSeedObservation 构造与 NEWS-CTR-002 Golden 策略轨迹完全匹配的
// Observation。单独抽出以便无 DB 的自检测试也能验证这段最易出错的字段映射。
func newsResearchSeedObservation(observedAt, retentionUntil time.Time) newsdomain.Observation {
	candidate := newsdomain.NormalizeCandidate(newsdomain.Candidate{
		SourceItemID: "sec-001",
		Title:        "SEC filing for News/Research integration",
	}, observedAt, "")
	return newsdomain.Observation{
		ID: "news-it-auth-observation", IdempotencyKey: "news-it-auth-observation-key",
		NewsID: newsResearchNewsID, SourceID: "sec-edgar", ProviderCode: "tavily",
		SourcePolicyVersionID: "2.1.0",
		EndpointID:            "sec-edgar-filings", EndpointPolicyVersionID: "1.0.0",
		ProviderOutputPolicyRef: "tavily-output", ProviderOutputPolicyVersionID: "3.0.0",
		IdentityStatus: newsdomain.ObservationNew,
		ObservedAt:     observedAt, RetentionUntil: retentionUntil,
		Candidate: candidate,
	}
}

// newsResearchPolicyPayloads 返回与 Golden PolicySnapshot 三类策略对应的当前策略载荷。
func newsResearchPolicyPayloads() map[string]any {
	purposes := []newsdomain.Purpose{newsdomain.PurposeInternalPersonalResearch}
	kinds := []newsdomain.ContentKind{newsdomain.ContentSnippet}
	return map[string]any{
		newsdomain.NewsPolicyTypeSource: newsdomain.SourcePolicy{
			Status: newsdomain.AuthorizationApproved, AllowedPurposes: purposes,
			AllowedContentKinds: kinds, EvidenceRef: "integration-source-evidence",
		},
		newsdomain.NewsPolicyTypeEndpoint: newsdomain.EndpointPolicy{},
		newsdomain.NewsPolicyTypeProviderOutput: newsdomain.ProviderOutputPolicy{
			Status: newsdomain.AuthorizationApproved, AllowedPurposes: purposes,
			AllowedContentKinds: kinds, AllowRequestProcessing: true,
			EvidenceRef: "integration-provider-evidence",
		},
	}
}

type newsResearchFixture struct {
	db          *sql.DB
	repo        *newsstorage.MySQLRepository
	query       newscontract.ResearchEvidenceQuery
	importer    *researchnews.Importer
	binding     newsdomain.NewsAuthorizationBinding
	observation newsdomain.Observation
	version     newsdomain.NewsItemVersion
	systemAsOf  time.Time
}

func (f *newsResearchFixture) getRequest() newsapp.GetEvidenceRequest {
	return newsapp.GetEvidenceRequest{
		CallerRef:             newsResearchCallerRef,
		PurposeCode:           newsapp.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: newsapp.EvidenceContentSnippet,
		SystemAsOf:            f.systemAsOf,
		NewsID:                newsResearchNewsID,
		VersionID:             f.version.ID,
	}
}

func (f *newsResearchFixture) listRequest() newsapp.ListEvidenceRequest {
	return newsapp.ListEvidenceRequest{
		CallerRef:             newsResearchCallerRef,
		PurposeCode:           newsapp.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: newsapp.EvidenceContentSnippet,
		SystemAsOf:            f.systemAsOf,
		Filters:               &newsapp.EvidenceQueryFilters{},
		PageSize:              10,
	}
}

// seedVerifiedAvailabilityForSuccessPath 仅为 B 组成功链路写入一个测试专用、
// 已审核的 availability Evidence/Decision。它不注册真实来源，不声称生产环境已有
// 合格字段；断言仍以 News Facade 实际返回的 available_at 为唯一基准。
func (f *newsResearchFixture) seedVerifiedAvailabilityForSuccessPath(t *testing.T, ctx context.Context) {
	t.Helper()
	decisionAt := f.systemAsOf.Add(-time.Second).UTC()
	recordedAt := decisionAt.Add(-time.Microsecond).UTC()
	observedAt := f.observation.ObservedAt.UTC()
	candidateAt := observedAt.Add(-time.Minute).Truncate(time.Second).UTC()
	if !observedAt.Before(recordedAt) || !candidateAt.Before(observedAt) ||
		!recordedAt.Before(decisionAt) || !decisionAt.After(f.version.ObservedAt) {
		t.Fatalf("invalid availability fixture timeline: candidate=%s observed=%s recorded=%s decision=%s as_of=%s",
			candidateAt, observedAt, recordedAt, decisionAt, f.systemAsOf)
	}
	evidenceID := f.version.ID + "-availability-evidence"
	if _, err := f.db.ExecContext(ctx, `INSERT INTO news_version_availability_evidence
		(evidence_id, news_id, version_id, observation_id, field_path, raw_value,
		 source_timezone_or_offset, source_precision, parse_status, parse_reason_code,
		 candidate_available_at_utc, parser_version, evidence_ref, observed_at, recorded_at,
		 retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'parsed', '', ?, ?, ?, ?, ?, ?)`,
		evidenceID, f.version.NewsID, f.version.ID, f.observation.ID,
		"publisher.first_available_at", candidateAt.Format(time.RFC3339),
		"Z", "second", candidateAt, "bootstrap-integration-parser/1",
		"evidence://news-research-integration/success-path/available-at",
		observedAt, recordedAt, f.observation.RetentionUntil.UTC(),
	); err != nil {
		t.Fatalf("insert B 组 availability Evidence 夹具失败: %v", err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version, recorded_at)
		VALUES (?, ?, 1, 'verified', ?, JSON_ARRAY(?), ?, ?, ?)`,
		evidenceID+"-decision", f.version.ID, evidenceID, evidenceID,
		"availability.integration_success_path_verified", "bootstrap-integration-review/1", decisionAt,
	); err != nil {
		t.Fatalf("insert B 组 availability Decision 夹具失败: %v", err)
	}
}

// newNewsResearchFixture 用 News 公开 Application / Repository 入口在真实 MariaDB
// 中播种一条可被 EvidenceQueryFacade 成功读取的 Evidence。播种顺序与字段约束来自
// NEWS-CTR-002 Golden、ValidateNewsAuthorizationBindingForEvidence 和
// validEvidencePITRecord；不修改任何模块领域代码，也不使用 Mock Facade。
func newNewsResearchFixture(t *testing.T, ctx context.Context) *newsResearchFixture {
	t.Helper()
	db := openNewsResearchMariaDB(t, ctx)
	repo, err := newsstorage.NewMySQLRepository(db)
	if err != nil {
		t.Fatalf("构造 News MySQL Repository 失败: %v", err)
	}
	bootstrapRepository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatalf("构造 News Bootstrap Repository 失败: %v", err)
	}
	cursorConfig := loadNewsResearchCursorConfig(t)
	activeKeyID, keyRing, configured := cursorConfig.EvidenceCursorKeyRing()
	if !configured {
		t.Fatal("News Evidence cursor Key Ring 未配置")
	}
	query, err := newsmodulebootstrap.NewResearchEvidenceQuery(bootstrapRepository, activeKeyID, keyRing)
	if err != nil {
		t.Fatalf("在真实 MariaDB 上构造 News Evidence Query 失败: %v", err)
	}
	repositories, err := researchbootstrap.NewRepositories(db)
	if err != nil {
		t.Fatalf("构造 Research 测试 Repository 失败: %v", err)
	}
	researchService, err := researchbootstrap.NewServiceWithClaims(repositories, query, newsResearchCallerRef)
	if err != nil {
		t.Fatalf("构造 Research 测试 Service 失败: %v", err)
	}
	importer, err := researchnews.NewImporter(query, researchService)
	if err != nil {
		t.Fatalf("构造 Research 测试 Importer 失败: %v", err)
	}
	binding := makeAllowedBinding(t, loadNewsResearchGoldenBinding(t))

	// 在一个统一事务中播种主体、来源身份、Observation 和初始内容版本。
	observedAt := time.Now().UTC().Add(-time.Hour)
	retentionUntil := time.Now().UTC().Add(24 * time.Hour)
	observation := newsResearchSeedObservation(observedAt, retentionUntil)
	candidate := observation.Candidate
	content := newsResearchSeedContent()
	fingerprint := newsdomain.BuildVersionFingerprint(candidate, content)
	item := newsdomain.NewsItem{
		ID: newsResearchNewsID, Title: candidate.Title, PublisherName: candidate.PublisherName,
		PublisherDomain: candidate.PublisherDomain, Author: candidate.Author,
		PublishedAt: candidate.PublishedAt, Content: content, ContentFingerprint: fingerprint,
		CreatedAt: observedAt, UpdatedAt: observedAt,
	}
	version := newsdomain.NewsItemVersion{
		ID: "news-it-auth-version", NewsID: newsResearchNewsID, VersionNo: 1,
		Fingerprint: fingerprint, Title: candidate.Title, PublisherName: candidate.PublisherName,
		PublisherDomain: candidate.PublisherDomain, Author: candidate.Author,
		PublishedAt: candidate.PublishedAt, Content: content, ObservedAt: observedAt,
		ObservationID: observation.ID,
	}
	credentials, err := newsdomain.BuildIdentityCredentials(observation.SourceID, candidate.SourceItemID)
	if err != nil {
		t.Fatalf("构造来源原生身份失败: %v", err)
	}
	for index := range credentials {
		credentials[index].NewsID = newsResearchNewsID
		credentials[index].ObservedAt = observedAt
	}
	if err := repo.WithinIdentityTransaction(ctx, func(tx newsapp.IdentityTransaction) error {
		if err := tx.CreateNewsItem(ctx, item); err != nil {
			return err
		}
		if len(credentials) > 0 {
			if err := tx.SaveIdentityCredentials(ctx, credentials); err != nil {
				return err
			}
		}
		if _, err := tx.AppendObservation(ctx, observation); err != nil {
			return err
		}
		return tx.AppendNewsItemVersion(ctx, version)
	}); err != nil {
		t.Fatalf("在同一事务播种 News 主体/身份/Observation/版本失败: %v", err)
	}

	// 当前策略指针必须与 Golden PolicySnapshot 的 (type, ref, version) 完全一致。
	publisher, err := newsapp.NewPublishNewsPolicyVersion(repo)
	if err != nil {
		t.Fatalf("构造策略发布器失败: %v", err)
	}
	payloads := newsResearchPolicyPayloads()
	for _, policy := range binding.PolicySnapshot.Policies {
		payload, err := json.Marshal(payloads[policy.PolicyType])
		if err != nil {
			t.Fatalf("序列化 %s 策略失败: %v", policy.PolicyType, err)
		}
		if err := publisher.Execute(ctx, policy.PolicyType, policy.PolicyRef, policy.PolicyVersion, payload); err != nil {
			t.Fatalf("发布 %s/%s/%s 策略失败: %v", policy.PolicyType, policy.PolicyRef, policy.PolicyVersion, err)
		}
	}

	// 授权快照是版本级审计记录，不要求绕过严格 PIT 读取来创建。
	// 本 fixture 故意不写入 available_at Evidence/Decision，以验证无来源时间证据时
	// News Query 和 Research Importer 都在真实 MariaDB 上 fail closed。
	systemAsOf := time.Now().UTC()
	if err := repo.AppendAuthorizationSnapshot(ctx, binding, observation, version); err != nil {
		t.Fatalf("写入 NEWS-CTR-002 授权快照失败（检查 Observation 策略轨迹字段）: %v", err)
	}

	return &newsResearchFixture{
		db: db, repo: repo, query: query, importer: importer, binding: binding,
		observation: observation, version: version, systemAsOf: systemAsOf,
	}
}

// TestNewsResearchIntegrationFixturesAreValid 在没有 MariaDB 的环境下真实验证
// 最容易导致 CI 首次运行失败的纯逻辑前置条件：Golden 决策改写、GOV-CTR-006 JCS
// 指纹重算、三类策略载荷合法性，以及播种 Observation 与冻结契约的字段匹配。
// 这些断言不依赖数据库，但覆盖了跨模块播种的主要约束校验点。
func TestNewsResearchIntegrationFixturesAreValid(t *testing.T) {
	binding := makeAllowedBinding(t, loadNewsResearchGoldenBinding(t))
	if err := newsdomain.ValidateNewsAuthorizationBinding(binding); err != nil {
		t.Fatalf("改写后的授权绑定不合法: %v", err)
	}
	refJSON, err := json.Marshal(binding.AuthorizationRef)
	if err != nil {
		t.Fatalf("序列化 AuthorizationRef 失败: %v", err)
	}
	snapshotJSON, err := json.Marshal(binding.PolicySnapshot)
	if err != nil {
		t.Fatalf("序列化 PolicySnapshot 失败: %v", err)
	}
	if err := platformauth.VerifyFingerprint(refJSON, snapshotJSON); err != nil {
		t.Fatalf("重算后的 GOV-CTR-006 指纹未通过公共 Verifier: %v", err)
	}
	if use := newsdomain.EvaluateNewsAuthorizationUse(binding, time.Now().UTC()); !use.Allowed {
		t.Fatalf("改写后的授权快照仍不可用: %+v", use)
	}

	observation := newsResearchSeedObservation(
		time.Now().UTC().Add(-time.Hour), time.Now().UTC().Add(24*time.Hour))
	version := newsdomain.NewsItemVersion{
		ID: "news-it-auth-version", NewsID: newsResearchNewsID, VersionNo: 1,
		ObservationID: observation.ID,
	}
	if err := newsdomain.ValidateNewsAuthorizationBindingForEvidence(binding, observation, version); err != nil {
		t.Fatalf("播种 Observation/Version 与冻结授权绑定不匹配: %v", err)
	}

	// 内容级别必须与冻结授权快照一致：Research AddEvidence 的二次授权复核
	// 用「实际内容级别」查 news_authorization_snapshots.content_level。
	// 该自检不依赖 DB，可在本地直接发现 fixture 内容层退化。
	restricted := newsdomain.RestrictContentLayers(newsResearchSeedContent(), newsdomain.ContentSnippet)
	if restricted.Body == nil || restricted.Body.Kind != newsdomain.ContentSnippet {
		t.Fatalf("播种内容在 snippet 请求下丢失 Body: %+v", restricted)
	}
	bodyLevel, ok := newsdomain.AuthorizationContentLevelForKind(restricted.Body.Kind)
	if !ok || bodyLevel != newsdomain.AuthorizationContentSnippet {
		t.Fatalf("播种 Body 的授权内容级别 = %q (ok=%v), want %q",
			bodyLevel, ok, newsdomain.AuthorizationContentSnippet)
	}

	payloads := newsResearchPolicyPayloads()
	for _, policy := range binding.PolicySnapshot.Policies {
		payload, err := json.Marshal(payloads[policy.PolicyType])
		if err != nil {
			t.Fatalf("序列化 %s 策略失败: %v", policy.PolicyType, err)
		}
		sum := sha256.Sum256(payload)
		value := newsdomain.NewsPolicyVersion{
			PolicyType: policy.PolicyType, PolicyRef: policy.PolicyRef,
			PolicyVersion: policy.PolicyVersion, Payload: payload,
			PayloadHash: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC(),
		}
		if err := newsdomain.ValidateNewsPolicyVersion(value); err != nil {
			t.Fatalf("%s 当前策略载荷不合法: %v", policy.PolicyType, err)
		}
	}
}

// TestNewsEvidenceCursorKeyRotation 不依赖 MariaDB，用真实 EvidenceCursorCodec
// 验证 15 分钟 TTL、旧 Key 轮换期间验签、签名篡改与旧 Key 提前移除的拒绝行为。
func TestNewsEvidenceCursorKeyRotation(t *testing.T) {
	cfg := loadNewsResearchCursorConfig(t)
	activeKeyID, keyRing, configured := cfg.EvidenceCursorKeyRing()
	if !configured || activeKeyID != newsResearchActiveKey {
		t.Fatalf("Key Ring 配置异常: configured=%v active=%q", configured, activeKeyID)
	}
	previousCodec, err := newsapp.NewEvidenceCursorCodec(newsResearchOldKey, keyRing)
	if err != nil {
		t.Fatalf("用旧 Key 构造 Codec 失败: %v", err)
	}
	activeCodec, err := newsapp.NewEvidenceCursorCodec(newsResearchActiveKey, keyRing)
	if err != nil {
		t.Fatalf("用当前 Key 构造 Codec 失败: %v", err)
	}

	issuedAt := time.Now().UTC()
	request := newsapp.ListEvidenceRequest{
		CallerRef: newsResearchCallerRef, PurposeCode: newsapp.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: newsapp.EvidenceContentSnippet,
		SystemAsOf:            issuedAt.Add(-time.Minute),
		Filters:               &newsapp.EvidenceQueryFilters{},
		PageSize:              10,
	}
	last := newsapp.ResearchEvidenceRecord{
		NewsID: newsResearchNewsID, VersionID: "news-it-auth-version",
		SystemObservedAt: request.SystemAsOf, SystemAsOf: request.SystemAsOf,
	}
	token, err := previousCodec.EncodeNextCursor(request, "snapshot_ref_001", last, issuedAt)
	if err != nil {
		t.Fatalf("用轮换前 Key 签发续页游标失败: %v", err)
	}
	now := issuedAt.Add(time.Second)

	// 轮换后 active Key 已切换，但 Key Ring 保留旧 Key，旧游标仍应可验签。
	position, err := activeCodec.DecodeCursor(token, request, now)
	if err != nil {
		t.Fatalf("旧 Key 签发的游标在轮换期间无法验签: %v", err)
	}
	if position.SnapshotRef != "snapshot_ref_001" || position.LastNewsID != newsResearchNewsID {
		t.Fatalf("解码出的续页位置异常: %+v", position)
	}
	if !position.ExpiresAt.Equal(issuedAt.Add(15 * time.Minute)) {
		t.Fatalf("游标 TTL = %v, want 15 分钟", position.ExpiresAt.Sub(issuedAt))
	}

	// 篡改签名必须被拒绝。
	parts := strings.Split(token, ".")
	if len(parts) != 2 || len(parts[1]) == 0 {
		t.Fatalf("游标格式异常: %q", token)
	}
	signature := []byte(parts[1])
	if signature[0] == 'A' {
		signature[0] = 'B'
	} else {
		signature[0] = 'A'
	}
	tampered := parts[0] + "." + string(signature)
	if _, err := activeCodec.DecodeCursor(tampered, request, now); !errors.Is(err, newsapp.ErrEvidenceCursorInvalid) {
		t.Fatalf("篡改签名的游标错误 = %v, want ErrEvidenceCursorInvalid", err)
	}

	// 超过 15 分钟 TTL 必须过期，不得继续用于续页。
	if _, err := activeCodec.DecodeCursor(token, request, issuedAt.Add(16*time.Minute)); !errors.Is(err, newsapp.ErrEvidenceCursorExpired) {
		t.Fatalf("过期游标错误 = %v, want ErrEvidenceCursorExpired", err)
	}

	// 轮换窗口内若提前移除旧 Key，旧游标必须 fail-closed 拒绝。
	withoutOldKey, err := newsapp.NewEvidenceCursorCodec(newsResearchActiveKey,
		map[string]platformconfig.Secret{newsResearchActiveKey: keyRing[newsResearchActiveKey]})
	if err != nil {
		t.Fatalf("构造仅含当前 Key 的 Codec 失败: %v", err)
	}
	if _, err := withoutOldKey.DecodeCursor(token, request, now); !errors.Is(err, newsapp.ErrEvidenceCursorInvalid) {
		t.Fatalf("旧 Key 提前移除后的错误 = %v, want ErrEvidenceCursorInvalid", err)
	}
}

// TestNewsResearchMariaDBIntegration 是 A 组跨模块端到端验收。
// 破坏性用例（追加篡改快照、切换策略指针）各自使用独立 fixture，避免相互污染。
func TestNewsResearchMariaDBIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	t.Run("read_chain_and_fail_closed_import", func(t *testing.T) {
		f := newNewsResearchFixture(t, ctx)

		t.Run("facades_and_schema", func(t *testing.T) {
			if f.query == nil || f.importer == nil {
				t.Fatal("真实组合根未构造出全部生产依赖")
			}
			missing, err := f.repo.MissingSchemaTables(ctx)
			if err != nil || len(missing) != 0 {
				t.Fatalf("News Schema 自检失败: missing=%v err=%v", missing, err)
			}
			var tables int
			if err := f.db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME IN ('news_item_versions', 'research_evidence_records')",
			).Scan(&tables); err != nil {
				t.Fatalf("检查双 namespace 表失败: %v", err)
			}
			if tables != 2 {
				t.Fatalf("双 namespace 迁移后目标表数量 = %d, want 2", tables)
			}
		})

		t.Run("strict_pit_rejects_missing_available_at_before_authorization", func(t *testing.T) {
			record, err := f.query.GetEvidence(ctx, f.getRequest())
			if !errors.Is(err, newsapp.ErrEvidencePITNotFound) {
				t.Fatalf("News Query error = %v, want ErrEvidencePITNotFound when no verified available_at exists", err)
			}
			if record.NewsID != "" || record.ContentExcerpt != nil {
				t.Fatalf("strict PIT rejection leaked Evidence DTO: %+v", record)
			}
			_, err = f.importer.ImportEvidence(ctx, researchnews.ImportRequest{
				CallerRef: newsResearchCallerRef, PurposeCode: "research_analysis",
				RequestedContentLevel: "snippet", SystemAsOf: f.systemAsOf,
				NewsID: newsResearchNewsID, VersionID: f.version.ID,
			})
			if !errors.Is(err, newsapp.ErrEvidencePITNotFound) {
				t.Fatalf("Importer error = %v, want propagated strict PIT rejection", err)
			}
			var persisted int
			if err := f.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM research_evidence_records").Scan(&persisted); err != nil {
				t.Fatalf("read Research Evidence table: %v", err)
			}
			if persisted != 0 {
				t.Fatalf("strict PIT rejection persisted %d Research Evidence rows, want 0", persisted)
			}
		})

		// B 组：真实 Facade → Importer → research_evidence_records 成功落库。
		// 先写入测试专用 verified Decision 夹具，使严格 PIT 有可消费的已审核时间证据；
		// 时间值与内容级别仍以 News 输出为唯一基准，校验落库列/返回值与之严格一致，
		// 从而拦截回填、篡改与静默改写。payload 只校验关键留痕键存在。
		f.seedVerifiedAvailabilityForSuccessPath(t, ctx)
		t.Run("successful_import_with_verified_available_at", func(t *testing.T) {
			record, err := f.query.GetEvidence(ctx, f.getRequest())
			if err != nil {
				t.Fatalf("B 组授权读取失败: %v", err)
			}
			if record.AvailableAt == nil {
				t.Fatal("strict PIT Query returned a record without available_at")
			}
			// GOV-CTR-002 约束的是「RFC3339Nano UTC / 零偏移 / 以 Z 结尾」的表示，
			// 不是 Go 内部 time.Location 的指针身份；FixedZone("UTC",0) 与
			// RFC3339Nano "+00:00" 解析结果都是合法零偏移 UTC，用 Location()==time.UTC
			// 比较会误报。这里按契约语义判 offset，并检查 UTC 规范化后以 Z 结尾。
			_, offset := record.AvailableAt.Zone()
			formattedUTC := record.AvailableAt.UTC().Format(time.RFC3339Nano)
			if offset != 0 || !strings.HasSuffix(formattedUTC, "Z") || record.AvailableAt.After(f.systemAsOf) {
				t.Fatalf("available_at 不满足严格 PIT 边界: %v (offset=%d, utc=%s)", *record.AvailableAt, offset, formattedUTC)
			}
			// Golden 授权快照的 content_level 为 "snippet"；Research AddEvidence 的
			// 二次授权复核用实际内容级别查快照，二者不一致会 fail-closed。
			if record.ContentLevel != newsapp.EvidenceContentSnippet {
				t.Fatalf("fixture 实际内容级别 = %q, want %q（与冻结授权快照一致）", record.ContentLevel, newsapp.EvidenceContentSnippet)
			}

			imported, err := f.importer.ImportEvidence(ctx, researchnews.ImportRequest{
				CallerRef: newsResearchCallerRef, PurposeCode: "research_analysis",
				RequestedContentLevel: "snippet", SystemAsOf: f.systemAsOf,
				NewsID: newsResearchNewsID, VersionID: f.version.ID,
			})
			if err != nil {
				t.Fatalf("B 组成功导入失败（依次检查 News 当前授权复核、严格 PIT、Research 落库）: %v", err)
			}
			if imported.EvidenceID == "" || imported.ContentFingerprint == "" {
				t.Fatalf("Importer 返回结果缺少 EvidenceID / ContentFingerprint: %+v", imported)
			}
			if imported.AvailableAt == nil || !imported.AvailableAt.Equal(*record.AvailableAt) {
				t.Fatalf("Importer 的 available_at 与 News 输出不一致（疑似回填或改写）: record=%v imported=%v",
					record.AvailableAt, imported.AvailableAt)
			}
			if imported.AuthorizationRef == "" || imported.AuthorizationRef != record.AuthorizationRef {
				t.Fatalf("AuthorizationRef 留痕不一致: record=%q imported=%q", record.AuthorizationRef, imported.AuthorizationRef)
			}

			var count int
			if err := f.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM research_evidence_records").Scan(&count); err != nil {
				t.Fatalf("B 组统计落库行数失败: %v", err)
			}
			if count != 1 {
				t.Fatalf("B 组落库行数 = %d, want 1", count)
			}

			var evidenceID, systemObservedAt, systemAsOf, authRef, fingerprint, payloadSHA, payload, sourceRef, contentLevel string
			var storedAvailableAt, sourceVersion sql.NullString
			// 列与格式依据 internal/research/storage/migrations.go 的
			// research_evidence_records 定义及 repository.go 的 pitTimeLayout。
			if err := f.db.QueryRowContext(ctx, `SELECT evidence_id, source_ref, source_version, available_at,
				system_observed_at, system_as_of, authorization_ref, content_fingerprint, payload_sha256, payload, content_level
				FROM research_evidence_records WHERE evidence_id = ?`, imported.EvidenceID).Scan(
				&evidenceID, &sourceRef, &sourceVersion, &storedAvailableAt, &systemObservedAt, &systemAsOf,
				&authRef, &fingerprint, &payloadSHA, &payload, &contentLevel,
			); err != nil {
				t.Fatalf("B 组读回 Evidence 失败: %v", err)
			}
			if !storedAvailableAt.Valid || storedAvailableAt.String == "" {
				t.Fatal("B 组落库的 available_at 为 NULL（严格 PIT 不允许）")
			}
			parsedAvailable, err := time.Parse(newsResearchPITLayout, storedAvailableAt.String)
			if err != nil {
				t.Fatalf("解析落库 available_at 失败: %v", err)
			}
			if !parsedAvailable.Equal(*record.AvailableAt) {
				t.Fatalf("落库 available_at = %v, News 输出 = %v（不得回填或改写）", parsedAvailable, *record.AvailableAt)
			}
			parsedAsOf, err := time.Parse(newsResearchPITLayout, systemAsOf)
			if err != nil || !parsedAsOf.Equal(f.systemAsOf) {
				t.Fatalf("落库 system_as_of = %q, want %v (err=%v)", systemAsOf, f.systemAsOf, err)
			}
			if systemObservedAt == "" || authRef != record.AuthorizationRef ||
				fingerprint != imported.ContentFingerprint || len(fingerprint) != 64 || len(payloadSHA) != 64 {
				t.Fatalf("落库审计字段异常: observed=%q auth=%q fp=%q sha=%q", systemObservedAt, authRef, fingerprint, payloadSHA)
			}
			// content_level 来自 string(value.ContentLevel) = string(record.ContentLevel)，
			// 是「实际内容级别」而非请求级别，不能硬编码成请求值。
			if sourceRef != record.SourceRef || !sourceVersion.Valid || sourceVersion.String != record.VersionID ||
				contentLevel != string(record.ContentLevel) {
				t.Fatalf("落库来源/内容级别异常: source_ref=%q version=%v level=%q want_level=%q",
					sourceRef, sourceVersion, contentLevel, record.ContentLevel)
			}
			var storedPayload map[string]json.RawMessage
			if err := json.Unmarshal([]byte(payload), &storedPayload); err != nil {
				t.Fatalf("解析落库 payload 失败: %v", err)
			}
			for _, key := range []string{"available_at", "derived_from_refs", "authorization_ref", "system_as_of"} {
				if _, ok := storedPayload[key]; !ok {
					t.Fatalf("落库 payload 缺少 %q 留痕", key)
				}
			}
			if evidenceID != imported.EvidenceID {
				t.Fatalf("落库 evidence_id = %q, want %q", evidenceID, imported.EvidenceID)
			}
		})

		t.Run("pit_invisible", func(t *testing.T) {
			request := f.getRequest()
			request.SystemAsOf = f.observation.ObservedAt.Add(-time.Second)
			record, err := f.query.GetEvidence(ctx, request)
			if err == nil {
				t.Fatal("SystemAsOf 早于版本观察时间时仍返回了 Evidence")
			}
			if record.NewsID != "" || record.ContentExcerpt != nil {
				t.Fatalf("PIT 不可见时泄露了内容 DTO: %+v", record)
			}
			t.Logf("PIT 不可见返回错误: %v", err)
		})

		t.Run("context_cancelled", func(t *testing.T) {
			canceled, cancelCall := context.WithCancel(ctx)
			cancelCall()
			record, err := f.query.GetEvidence(canceled, f.getRequest())
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("取消上下文后的错误 = %v, want context.Canceled", err)
			}
			if record.NewsID != "" {
				t.Fatalf("取消上下文后仍返回了内容 DTO: %+v", record)
			}
		})

		t.Run("list_evidence_page_includes_verified_available_at", func(t *testing.T) {
			page, err := f.query.ListEvidence(ctx, f.listRequest())
			if err != nil {
				t.Fatalf("真实快照分页失败: %v", err)
			}
			if page.SnapshotRef == "" || !page.SystemAsOf.Equal(f.systemAsOf) {
				t.Fatalf("快照页边界异常: %+v", page)
			}
			if len(page.Items) != 1 {
				t.Fatalf("严格 PIT 列表在 verified available_at 后返回了 %d 条记录，want 1", len(page.Items))
			}
			item := page.Items[0]
			if item.NewsID != newsResearchNewsID || item.VersionID != f.version.ID ||
				item.AvailableAt == nil || item.AvailableAt.After(f.systemAsOf) {
				t.Fatalf("列表记录未保持严格 PIT 绑定: %+v", item)
			}
			if item.AvailableAt.Nanosecond() != 0 {
				t.Fatalf("列表 available_at 必须为整秒: %v", *item.AvailableAt)
			}
		})
	})

	// Fingerprint verification is independent from PIT selection and is exercised
	// against the real Platform verifier with the same version-bound authorization data.
	t.Run("fingerprint_tamper_rejected", func(t *testing.T) {
		f := newNewsResearchFixture(t, ctx)
		tampered := f.binding
		tampered.AuthorizationRef.AuthorizationRef += "-tampered"
		tampered.AuthorizationRef.DecidedAt = time.Now().UTC().Format(time.RFC3339Nano)
		expiry := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
		tampered.AuthorizationRef.ExpiresAt = newsdomain.NullableDateTime{Present: true, Value: &expiry}
		tampered.AuthorizationRef.DecisionFingerprint = strings.Repeat("0", 64)

		authorization, err := newsapp.NewEvaluateNewsEvidenceReadAuthorization(
			newsplatform.NewAuthorizationFingerprintVerifier(), f.repo,
		)
		if err != nil {
			t.Fatalf("construct authorization evaluator: %v", err)
		}
		err = authorization.Execute(ctx, tampered, f.observation, f.version,
			f.binding.CallerRef, string(f.binding.PurposeCode), f.binding.RequestedContentLevel)
		if !errors.Is(err, newsapp.ErrNewsAuthorizationFingerprintInvalid) {
			t.Fatalf("tampered fingerprint error = %v, want ErrNewsAuthorizationFingerprintInvalid", err)
		}
	})

	// Current-policy resolution is also tested against the real MariaDB repository,
	// without requiring an available_at record to pass the earlier strict PIT gate.
	t.Run("current_policy_version_change_rejected", func(t *testing.T) {
		f := newNewsResearchFixture(t, ctx)
		publisher, err := newsapp.NewPublishNewsPolicyVersion(f.repo)
		if err != nil {
			t.Fatalf("construct policy publisher: %v", err)
		}
		payload, err := json.Marshal(newsdomain.SourcePolicy{
			Status:              newsdomain.AuthorizationApproved,
			AllowedPurposes:     []newsdomain.Purpose{newsdomain.PurposeInternalPersonalResearch},
			AllowedContentKinds: []newsdomain.ContentKind{newsdomain.ContentSnippet},
			EvidenceRef:         "integration-source-evidence",
		})
		if err != nil {
			t.Fatalf("marshal replacement source policy: %v", err)
		}
		if err := publisher.Execute(ctx, newsdomain.NewsPolicyTypeSource, "sec-edgar", "2.2.0", payload); err != nil {
			t.Fatalf("publish replacement current source policy: %v", err)
		}

		authorization, err := newsapp.NewEvaluateNewsEvidenceReadAuthorization(
			newsplatform.NewAuthorizationFingerprintVerifier(), f.repo,
		)
		if err != nil {
			t.Fatalf("construct authorization evaluator: %v", err)
		}
		err = authorization.Execute(ctx, f.binding, f.observation, f.version,
			f.binding.CallerRef, string(f.binding.PurposeCode), f.binding.RequestedContentLevel)
		if !errors.Is(err, newsapp.ErrNewsCurrentPolicyUnavailable) {
			t.Fatalf("changed current policy version error = %v, want ErrNewsCurrentPolicyUnavailable", err)
		}
	})
}
