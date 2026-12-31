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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchstorage "example.com/stock-analysis-flow/internal/research/storage"
)

// 本文件是 News→Research 跨模块 MariaDB 联调验收（交接文档第 3 节第 3 项的 A 组）。
// 与 research_news_test.go 的空壳 &sql.DB{} 构造测试不同，这里所有依赖都是真实实例：
// 真实 MariaDB、当前 News/Research Schema、News Query、Research Bootstrap Service/Adapter。
// 成功持久化链路先验证无来源时间证据时严格 PIT fail-closed，
// 再通过测试专用 verified Evidence/Decision 夹具验证真实 Facade → Importer →
// research_evidence_records 成功链路。夹具只证明门禁通过后的跨模块行为，不代表
// 生产来源已准入；本文件不回填 published_at/observed_at，不使用 Mock Facade。

const (
	newsResearchDSNEnv    = "SERVER_RELAY_TEST_MYSQL_DSN"
	newsResearchNewsID    = "news_001"
	newsResearchCallerRef = "service:researchflow"
	newsResearchActiveKey = "892cd2c5eae297b70ffccaca95e4f7f4d188476d3b44ba4c8854be06f5dd3ef1"
	newsResearchOldKey    = "b9cb1d5f86b43aaf275d63e2db303d9235fed25f533558fa1ffb974a4aadff4c"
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

	// 与生产 Bootstrap 一致：在同一 DB 上按模块顺序初始化当前完整 Schema。
	for _, module := range []struct {
		name       string
		statements []string
		validate   func(context.Context, *sql.DB) error
	}{
		{name: "News", statements: newsstorage.SchemaStatements(), validate: newsstorage.ValidateSchema},
		{name: "Research", statements: researchstorage.SchemaStatements(), validate: researchstorage.ValidateSchema},
	} {
		for i, statement := range module.statements {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatalf("初始化 %s Schema 语句 %d 失败: %v", module.name, i+1, err)
			}
		}
		if err := module.validate(ctx, db); err != nil {
			t.Fatalf("校验 %s Schema 失败: %v", module.name, err)
		}
	}
	return db
}

func loadNewsResearchCursorConfig(t *testing.T) newsconfig.Config {
	t.Helper()
	values := map[string]string{
		newsconfig.EvidenceCursorActiveKeyIDEnv: newsResearchActiveKey,
		newsconfig.EvidenceCursorKeyRingEnv:     `{"892cd2c5eae297b70ffccaca95e4f7f4d188476d3b44ba4c8854be06f5dd3ef1":"0123456789abcdef0123456789abcdef","b9cb1d5f86b43aaf275d63e2db303d9235fed25f533558fa1ffb974a4aadff4c":"abcdef0123456789abcdef0123456789"}`,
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

// newsResearchSeedObservation 构造带完整策略版本轨迹的 Observation。
func newsResearchSeedObservation(observedAt, retentionUntil time.Time) newsdomain.Observation {
	candidate := newsdomain.NormalizeCandidate(newsdomain.Candidate{
		SourceItemID: "sec-001",
		Title:        "SEC filing for News/Research integration",
	}, observedAt, "")
	return newsdomain.Observation{
		ID: "news-it-auth-observation", IdempotencyKey: "news-it-auth-observation-key",
		NewsID: newsResearchNewsID, SourceID: "sec-edgar", ProviderCode: "tavily",
		SourcePolicyHash:         newsResearchPolicyHash(newsResearchPolicyPayloads()[newsdomain.NewsPolicyTypeSource]),
		EndpointID:               "sec-edgar-filings",
		EndpointPolicyHash:       newsResearchPolicyHash(newsResearchPolicyPayloads()[newsdomain.NewsPolicyTypeEndpoint]),
		ProviderOutputPolicyRef:  "tavily-output",
		ProviderOutputPolicyHash: newsResearchPolicyHash(newsResearchPolicyPayloads()[newsdomain.NewsPolicyTypeProviderOutput]),
		IdentityStatus:           newsdomain.ObservationNew,
		ObservedAt:               observedAt, RetentionUntil: retentionUntil,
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
		newsdomain.NewsPolicyTypeEndpoint: newsdomain.EndpointPolicy{
			Status: newsdomain.AuthorizationApproved, EvidenceRef: "integration-endpoint-evidence",
		},
		newsdomain.NewsPolicyTypeProviderOutput: newsdomain.ProviderOutputPolicy{
			Status: newsdomain.AuthorizationApproved, AllowedPurposes: purposes,
			AllowedContentKinds: kinds, AllowRequestProcessing: true,
			EvidenceRef: "integration-provider-evidence",
		},
	}
}

func newsResearchPolicyHash(value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return newsdomain.HashNewsPolicyPayload(payload)
}

type newsResearchFixture struct {
	db          *sql.DB
	repo        *newsstorage.MySQLRepository
	query       newscontract.ResearchEvidenceQuery
	reader      newscontract.EvidenceReader
	importer    researchbootstrap.EvidenceImporter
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

// seedPublishedAtForSuccessPath 为测试版本写入明确的来源发布时间，验证 PublishedAt 是历史 PIT 的唯一业务时间。
func (f *newsResearchFixture) seedPublishedAtForSuccessPath(t *testing.T, ctx context.Context) {
	t.Helper()
	// 以本次 Observation 的时间为参照，构造一个早于采集、也早于 Run 截止时间的发布时间。
	publishedAt := f.observation.ObservedAt.Add(-time.Minute).Truncate(time.Second).UTC()
	if publishedAt.IsZero() || publishedAt.After(f.systemAsOf) {
		t.Fatalf("测试新闻发布时间超出 Run 截止时间: published_at=%s system_as_of=%s", publishedAt, f.systemAsOf)
	}
	if _, err := f.db.ExecContext(ctx, "UPDATE news_items SET published_at = ? WHERE news_id = ?", publishedAt, f.version.NewsID); err != nil {
		t.Fatalf("更新测试 News 主体发布时间失败: %v", err)
	}
	if _, err := f.db.ExecContext(ctx, "UPDATE news_item_versions SET published_at = ? WHERE version_id = ? AND news_id = ?", publishedAt, f.version.ID, f.version.NewsID); err != nil {
		t.Fatalf("更新测试 News 版本发布时间失败: %v", err)
	}
	f.version.PublishedAt = &publishedAt
}

// newNewsResearchFixture 用 News 公开 Application / Repository 入口在真实 MariaDB
// 中播种 Evidence 和当前策略版本，不写入任何授权快照。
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
	reader, err := newsmodulebootstrap.NewResearchEvidenceReader(bootstrapRepository)
	if err != nil {
		t.Fatalf("构造 News Evidence Reader 失败: %v", err)
	}
	repositories, err := researchbootstrap.NewRepositories(db)
	if err != nil {
		t.Fatalf("构造 Research 测试 Repository 失败: %v", err)
	}
	researchService, err := researchbootstrap.NewServiceWithClaims(repositories, reader, newsResearchCallerRef)
	if err != nil {
		t.Fatalf("构造 Research 测试 Service 失败: %v", err)
	}
	importer, err := researchbootstrap.NewEvidenceImporter(reader, researchService)
	if err != nil {
		t.Fatalf("构造 Research 测试 Importer 失败: %v", err)
	}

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

	// 当前策略直接写入 News 策略表；Observation 记录采集时载荷哈希。
	publisher, err := newsapp.NewSaveNewsPolicy(repo)
	if err != nil {
		t.Fatalf("构造策略保存器失败: %v", err)
	}
	payloads := newsResearchPolicyPayloads()
	policies := []newsdomain.AuthorizationPolicy{
		{PolicyType: newsdomain.NewsPolicyTypeSource, PolicyRef: observation.SourceID, PayloadHash: observation.SourcePolicyHash},
		{PolicyType: newsdomain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID, PayloadHash: observation.EndpointPolicyHash},
		{PolicyType: newsdomain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef, PayloadHash: observation.ProviderOutputPolicyHash},
	}
	for _, policy := range policies {
		payload, err := json.Marshal(payloads[policy.PolicyType])
		if err != nil {
			t.Fatalf("序列化 %s 策略失败: %v", policy.PolicyType, err)
		}
		if err := publisher.Execute(ctx, policy.PolicyType, policy.PolicyRef, payload); err != nil {
			t.Fatalf("保存 %s/%s 策略失败: %v", policy.PolicyType, policy.PolicyRef, err)
		}
	}
	// 不写入 PublishedAt，以验证无来源时间证据时严格 PIT fail-closed。
	systemAsOf := time.Now().UTC()

	return &newsResearchFixture{
		db: db, repo: repo, query: query, reader: reader, importer: importer,
		observation: observation, version: version, systemAsOf: systemAsOf,
	}
}

// TestNewsResearchIntegrationFixturesAreValid 验证 Observation 中记录的策略哈希
// 与当前策略载荷一致，且策略集合可按用途/内容级别正常评估。
func TestNewsResearchIntegrationFixturesAreValid(t *testing.T) {
	observation := newsResearchSeedObservation(
		time.Now().UTC().Add(-time.Hour), time.Now().UTC().Add(24*time.Hour))
	version := newsdomain.NewsItemVersion{ID: "news-it-auth-version", NewsID: newsResearchNewsID, VersionNo: 1, ObservationID: observation.ID}
	if observation.SourcePolicyHash == "" || observation.EndpointPolicyHash == "" ||
		observation.ProviderOutputPolicyHash == "" || version.ObservationID != observation.ID {
		t.Fatal("Observation 策略哈希或版本关联缺失")
	}
	restricted := newsdomain.RestrictContentLayers(newsResearchSeedContent(), newsdomain.ContentSnippet)
	if restricted.Body == nil || restricted.Body.Kind != newsdomain.ContentSnippet {
		t.Fatalf("播种内容在 snippet 请求下丢失 Body: %+v", restricted)
	}
	bodyLevel, ok := newsdomain.AuthorizationContentLevelForKind(restricted.Body.Kind)
	if !ok || bodyLevel != newsdomain.AuthorizationContentSnippet {
		t.Fatalf("播种 Body 内容级别 = %q (ok=%v), want %q", bodyLevel, ok, newsdomain.AuthorizationContentSnippet)
	}
	payloads := newsResearchPolicyPayloads()
	policies := []newsdomain.AuthorizationPolicy{
		{PolicyType: newsdomain.NewsPolicyTypeSource, PolicyRef: observation.SourceID, PayloadHash: observation.SourcePolicyHash},
		{PolicyType: newsdomain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID, PayloadHash: observation.EndpointPolicyHash},
		{PolicyType: newsdomain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef, PayloadHash: observation.ProviderOutputPolicyHash},
	}
	loaded := make(map[string]newsdomain.NewsPolicyRecord, len(policies))
	for _, policy := range policies {
		payload, err := json.Marshal(payloads[policy.PolicyType])
		if err != nil {
			t.Fatalf("序列化 %s 策略失败: %v", policy.PolicyType, err)
		}
		sum := sha256.Sum256(payload)
		value := newsdomain.NewsPolicyRecord{
			PolicyType: policy.PolicyType, PolicyRef: policy.PolicyRef,
			Payload: payload, PayloadHash: hex.EncodeToString(sum[:]), UpdatedAt: time.Now().UTC(),
		}
		if err := newsdomain.ValidateNewsPolicyRecord(value); err != nil {
			t.Fatalf("%s 当前策略载荷不合法: %v", policy.PolicyType, err)
		}
		loaded[policy.PolicyType+"\x00"+policy.PolicyRef] = value
	}
	current, err := buildCurrentNewsAuthorizationPolicySetForIntegration(observation, loaded)
	if err != nil {
		t.Fatalf("构造当前策略集合失败: %v", err)
	}
	if decision := newsdomain.EvaluateNewsObservationCurrentPolicies(observation, current, current.EvaluatedAt); !decision.Allowed {
		t.Fatalf("Observation 当前策略应允许 research_analysis/snippet: %+v", decision)
	}
}

func buildCurrentNewsAuthorizationPolicySetForIntegration(observation newsdomain.Observation, loaded map[string]newsdomain.NewsPolicyRecord) (newsdomain.CurrentAuthorizationPolicySet, error) {
	policies := make([]newsdomain.CurrentAuthorizationPolicy, 0, len(loaded))
	for _, policy := range loaded {
		var status newsdomain.AuthorizationStatus
		switch policy.PolicyType {
		case newsdomain.NewsPolicyTypeSource:
			var value newsdomain.SourcePolicy
			if err := json.Unmarshal(policy.Payload, &value); err != nil {
				return newsdomain.CurrentAuthorizationPolicySet{}, err
			}
			status = value.Status
		case newsdomain.NewsPolicyTypeEndpoint:
			var value newsdomain.EndpointPolicy
			if err := json.Unmarshal(policy.Payload, &value); err != nil {
				return newsdomain.CurrentAuthorizationPolicySet{}, err
			}
			status = value.Status
		case newsdomain.NewsPolicyTypeProviderOutput:
			var value newsdomain.ProviderOutputPolicy
			if err := json.Unmarshal(policy.Payload, &value); err != nil {
				return newsdomain.CurrentAuthorizationPolicySet{}, err
			}
			status = value.Status
		}
		policies = append(policies, newsdomain.CurrentAuthorizationPolicy{
			PolicyType: policy.PolicyType, PolicyRef: policy.PolicyRef, PayloadHash: policy.PayloadHash,
			Status: status, Allows: true,
		})
	}
	return newsdomain.CurrentAuthorizationPolicySet{EvaluatedAt: time.Now().UTC(), Policies: policies}, nil
}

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

		t.Run("composition_and_schema", func(t *testing.T) {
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

		t.Run("strict_pit_rejects_missing_published_at_before_authorization", func(t *testing.T) {
			record, err := f.query.GetEvidence(ctx, f.getRequest())
			if !errors.Is(err, newsapp.ErrEvidencePITNotFound) {
				t.Fatalf("News Query error = %v, want ErrEvidencePITNotFound when no known published_at exists", err)
			}
			if record.NewsID != "" || record.ContentExcerpt != nil {
				t.Fatalf("strict PIT rejection leaked Evidence DTO: %+v", record)
			}
			_, err = f.importer.ImportEvidence(ctx, researchbootstrap.EvidenceImportRequest{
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
		// 先为测试版本写入明确的来源发布时间，使严格 PIT 有可消费的业务时间；
		// 时间值与内容级别仍以 News 输出为唯一基准，校验落库列/返回值与之严格一致，
		// 从而拦截回填、篡改与静默改写。payload 只校验关键留痕键存在。
		f.seedPublishedAtForSuccessPath(t, ctx)
		t.Run("successful_import_with_published_at", func(t *testing.T) {
			record, err := f.query.GetEvidence(ctx, f.getRequest())
			if err != nil {
				t.Fatalf("B 组授权读取失败: %v", err)
			}
			if record.PublishedAt == nil {
				t.Fatal("strict PIT Query returned a record without published_at")
			}
			// GOV-CTR-002 约束的是「RFC3339Nano UTC / 零偏移 / 以 Z 结尾」的表示，
			// 不是 Go 内部 time.Location 的指针身份；FixedZone("UTC",0) 与
			// RFC3339Nano "+00:00" 解析结果都是合法零偏移 UTC，用 Location()==time.UTC
			// 比较会误报。这里按契约语义判 offset，并检查 UTC 规范化后以 Z 结尾。
			_, offset := record.PublishedAt.Zone()
			formattedUTC := record.PublishedAt.UTC().Format(time.RFC3339Nano)
			if offset != 0 || !strings.HasSuffix(formattedUTC, "Z") || record.PublishedAt.After(f.systemAsOf) {
				t.Fatalf("published_at 不满足严格 PIT 边界: %v (offset=%d, utc=%s)", *record.PublishedAt, offset, formattedUTC)
			}
			// News 返回的实际内容级别必须与请求一致。
			if record.ContentLevel != newsapp.EvidenceContentSnippet {
				t.Fatalf("fixture 实际内容级别 = %q, want %q", record.ContentLevel, newsapp.EvidenceContentSnippet)
			}

			imported, err := f.importer.ImportEvidence(ctx, researchbootstrap.EvidenceImportRequest{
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
			if imported.PublishedAt == nil || !imported.PublishedAt.Equal(*record.PublishedAt) {
				t.Fatalf("Importer 的 published_at 与 News 输出不一致（疑似回填或改写）: record=%v imported=%v",
					record.PublishedAt, imported.PublishedAt)
			}
			var count int
			if err := f.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM research_evidence_records").Scan(&count); err != nil {
				t.Fatalf("B 组统计落库行数失败: %v", err)
			}
			if count != 1 {
				t.Fatalf("B 组落库行数 = %d, want 1", count)
			}

			var evidenceID, systemObservedAt, systemAsOf, fingerprint, payloadSHA, payload, sourceRef, contentLevel string
			var storedPublishedAt, sourceVersion sql.NullString
			// 列与格式依据 internal/research/storage/migrations.go 的
			// research_evidence_records 定义及 repository.go 的 pitTimeLayout。
			if err := f.db.QueryRowContext(ctx, `SELECT evidence_id, source_ref, source_version, published_at,
				system_observed_at, system_as_of, content_fingerprint, payload_sha256, payload, content_level
				FROM research_evidence_records WHERE evidence_id = ?`, imported.EvidenceID).Scan(
				&evidenceID, &sourceRef, &sourceVersion, &storedPublishedAt, &systemObservedAt, &systemAsOf,
				&fingerprint, &payloadSHA, &payload, &contentLevel,
			); err != nil {
				t.Fatalf("B 组读回 Evidence 失败: %v", err)
			}
			if !storedPublishedAt.Valid || storedPublishedAt.String == "" {
				t.Fatal("B 组落库的 published_at 为 NULL（严格 PIT 不允许）")
			}
			parsedPublished, err := time.Parse(newsResearchPITLayout, storedPublishedAt.String)
			if err != nil {
				t.Fatalf("解析落库 published_at 失败: %v", err)
			}
			if !parsedPublished.Equal(*record.PublishedAt) {
				t.Fatalf("落库 published_at = %v, News 输出 = %v（不得回填或改写）", parsedPublished, *record.PublishedAt)
			}
			parsedAsOf, err := time.Parse(newsResearchPITLayout, systemAsOf)
			if err != nil || !parsedAsOf.Equal(f.systemAsOf) {
				t.Fatalf("落库 system_as_of = %q, want %v (err=%v)", systemAsOf, f.systemAsOf, err)
			}
			if systemObservedAt == "" || fingerprint != imported.ContentFingerprint || len(fingerprint) != 64 || len(payloadSHA) != 64 {
				t.Fatalf("落库审计字段异常: observed=%q fp=%q sha=%q", systemObservedAt, fingerprint, payloadSHA)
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
			for _, key := range []string{"published_at", "derived_from_refs", "system_as_of"} {
				if _, ok := storedPayload[key]; !ok {
					t.Fatalf("落库 payload 缺少 %q 留痕", key)
				}
			}
			if evidenceID != imported.EvidenceID {
				t.Fatalf("落库 evidence_id = %q, want %q", evidenceID, imported.EvidenceID)
			}
		})

		t.Run("pit_invisible", func(t *testing.T) {
			currentRecord, err := f.query.GetEvidence(ctx, f.getRequest())
			if err != nil || currentRecord.PublishedAt == nil {
				t.Fatalf("读取已知来源发布时间失败: record=%+v err=%v", currentRecord, err)
			}
			request := f.getRequest()
			// 历史准入只按 PublishedAt 判断；本地 Observation 晚于 cutoff 本身不构成拒绝理由。
			request.SystemAsOf = currentRecord.PublishedAt.Add(-time.Second)
			record, err := f.query.GetEvidence(ctx, request)
			if err == nil {
				t.Fatal("研究截止时间早于来源公开时间时仍返回了 Evidence")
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

		t.Run("list_evidence_page_includes_published_at", func(t *testing.T) {
			page, err := f.query.ListEvidence(ctx, f.listRequest())
			if err != nil {
				t.Fatalf("真实快照分页失败: %v", err)
			}
			if page.SnapshotRef == "" || !page.SystemAsOf.Equal(f.systemAsOf) {
				t.Fatalf("快照页边界异常: %+v", page)
			}
			if len(page.Items) != 1 {
				t.Fatalf("严格 PIT 列表在 PublishedAt 后返回了 %d 条记录，want 1", len(page.Items))
			}
			item := page.Items[0]
			if item.NewsID != newsResearchNewsID || item.VersionID != f.version.ID ||
				item.PublishedAt == nil || item.PublishedAt.After(f.systemAsOf) {
				t.Fatalf("列表记录未保持严格 PIT 绑定: %+v", item)
			}
			if item.PublishedAt.Nanosecond() != 0 {
				t.Fatalf("列表 published_at 必须为整秒: %v", *item.PublishedAt)
			}
		})
	})

	// 当前策略撤销后，真实 MariaDB 读取必须按当前策略拒绝；测试先准备来源发布时间，
	// 确保请求能通过严格 PIT 门禁并进入策略复核。
	t.Run("current_policy_revocation_rejected", func(t *testing.T) {
		f := newNewsResearchFixture(t, ctx)
		f.seedPublishedAtForSuccessPath(t, ctx)
		publisher, err := newsapp.NewSaveNewsPolicy(f.repo)
		if err != nil {
			t.Fatalf("construct policy saver: %v", err)
		}
		payload, err := json.Marshal(newsdomain.SourcePolicy{
			Status:              newsdomain.AuthorizationRevoked,
			AllowedPurposes:     []newsdomain.Purpose{newsdomain.PurposeInternalPersonalResearch},
			AllowedContentKinds: []newsdomain.ContentKind{newsdomain.ContentSnippet},
			EvidenceRef:         "integration-source-evidence",
		})
		if err != nil {
			t.Fatalf("marshal revoked source policy: %v", err)
		}
		if err := publisher.Execute(ctx, newsdomain.NewsPolicyTypeSource, "sec-edgar", payload); err != nil {
			t.Fatalf("save revoked current source policy: %v", err)
		}

		_, err = f.query.GetEvidence(ctx, f.getRequest())
		if !errors.Is(err, newsapp.ErrNewsCurrentPolicyDenied) {
			t.Fatalf("revoked current policy error = %v, want ErrNewsCurrentPolicyDenied", err)
		}
	})
}
