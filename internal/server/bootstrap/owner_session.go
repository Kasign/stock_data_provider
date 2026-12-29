package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	stockqaapp "example.com/stock-analysis-flow/internal/stockqa"
	stockqabootstrap "example.com/stock-analysis-flow/internal/stockqa/bootstrap"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	platformfault "example.com/stock-analysis-flow/internal/platform/fault"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
)

// ownerSessionComposition 仅组合依赖，不拥有共享 DB/Redis 的生命周期。
type dataAuthorizationPolicyManager = marketdatacontract.DataAuthorizationPolicyManager

type ownerSessionResetState struct {
	mu           sync.RWMutex
	required     bool
	setupEnabled bool
}

func (s *ownerSessionResetState) Required() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.required
}

func (s *ownerSessionResetState) SetupAllowed() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.setupEnabled
}

func (s *ownerSessionResetState) Complete() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.required = false
	s.setupEnabled = false
	s.mu.Unlock()
}

// ownerSessionCredentialGate prevents previously issued Sessions from being
// accepted while this process is waiting for a configured password reset.
type ownerSessionCredentialGate struct {
	credentials platformsecurity.CredentialStore
	resetState  *ownerSessionResetState
}

func (g ownerSessionCredentialGate) GetOwnerCredential(ctx context.Context) (platformsecurity.OwnerCredential, error) {
	if g.resetState.Required() {
		return platformsecurity.OwnerCredential{}, platformfault.New(platformfault.ClassUnauthenticated, "server.owner_password_reset_required", "Owner password reset is required", nil)
	}
	return g.credentials.GetOwnerCredential(ctx)
}

func (g ownerSessionCredentialGate) InitializeOwnerCredential(ctx context.Context, hash string) (platformsecurity.OwnerCredential, error) {
	return g.credentials.InitializeOwnerCredential(ctx, hash)
}

func (g ownerSessionCredentialGate) UpdateOwnerPassword(ctx context.Context, version uint64, hash string) (platformsecurity.OwnerCredential, error) {
	return g.credentials.UpdateOwnerPassword(ctx, version, hash)
}

type ownerSessionComposition struct {
	lifecycle         *serversecurity.SessionLifecycleService
	credentials       platformsecurity.CredentialStore
	resetState        *ownerSessionResetState
	researchflow      *researchflowOwnerComposition
	authenticator     ownerSessionRequestAuthenticator
	dataPolicyManager dataAuthorizationPolicyManager
	notificationAdmin notificationbootstrap.ConfigurationAdmin
	// newsEvidence is the News-owned read-only Evidence query Port (DEC-PLAT-002-082).
	// It may be nil when the optional cursor signing key ring is not configured,
	// in which case the list route is not registered. newsGetEvidence is assembled
	// independently so the single-item route remains available.
	newsEvidence    newscontract.ResearchEvidenceQuery
	newsGetEvidence newscontract.EvidenceReader
	// questionInterpreter 只负责提取受限意图；证券身份与时间由 PrepareQuestion 再次确认。
	questionInterpreter stockqaapp.QuestionInterpreter
	// securitySearch 复用 Data 的证券目录；不在 StockQA 内维护第二份证券主数据。
	securitySearch stockqaapp.SecuritySearchReader
	// timeSource 使用 Platform 可信时钟，避免浏览器时间影响问股分析时点。
	timeSource stockqaapp.TimeSource
	// quote 和 dailyBars 复用 Data 的只读 Application Port，供问股回答流程读取真实行情。
	// 这里只保存模块应用入口，不复制 Provider、Repository 或缓存逻辑。
	quote     *stockqaapp.QuoteApplication
	dailyBars *stockqaapp.DailyBarsApplication
	// answerGenerator 使用 Root Server 共享 Provider 生成最终回答，不开放工具调用。
	answerGenerator stockqaapp.QuestionAnswerGenerator
	// 会话历史由 StockQA Repository 保存，底层复用 Root Server 的 MariaDB。
	stockqaRepositories *stockqabootstrap.Repositories
	// conversationApplication 负责会话历史用例；HTTP Handler 不直接访问 StockQA Repository。
	conversationApplication *stockqaapp.ConversationApplication
	// questionApplication 将用户提问、受控读取、模型回答和两条消息持久化为一次服务端用例。
	questionApplication *stockqaapp.QuestionApplication
	cookie              platformsecurity.SessionCookieConfig
	// runtimeConfig 只读回显本进程真实装配的 LLM 与通知渠道事实。
	runtimeConfig http.Handler
	// llmProbe 执行一次受控的网关真实调用，用于区分「已装配」与「已连通」。
	llmProbe http.Handler
	// researchflowTemplates 只读回显已注册 Workflow Template 与完整报告可用性。
	researchflowTemplates http.Handler
}

// prepareQuestion 将 Owner Session 收到的原始问题交给 StockQA 现有准备用例。
//
// 这里不自行解析证券或时间：解释器只提取线索，最终证券身份由 Data 目录确认，
// 分析时点由 Platform 时钟固定，完整规则仍集中在 stockqa.PrepareQuestion。
func (c *ownerSessionComposition) prepareQuestion(ctx context.Context, rawQuestion string) (stockqaapp.PreparedQuestion, error) {
	if c == nil {
		return stockqaapp.PreparedQuestion{
			Status:  stockqaapp.PreparationFailed,
			Message: "问股服务暂不可用",
		}, errors.New("Owner Session 问股组合未装配")
	}
	return stockqaapp.PrepareQuestion(
		ctx,
		stockqaapp.Question{Text: rawQuestion},
		c.questionInterpreter,
		c.securitySearch,
		c.timeSource,
	)
}

// readPreparedQuestion 只按 PrepareQuestion 生成的计划读取已接通的 Data 数据域。
//
// 澄清、暂不支持和失败状态会直接返回，不会触发行情 Provider；General 也不会读取项目数据。
func (c *ownerSessionComposition) readPreparedQuestion(
	ctx context.Context,
	prepared stockqaapp.PreparedQuestion,
) (stockqaapp.QuestionDataResult, error) {
	if c == nil {
		return stockqaapp.QuestionDataResult{}, errors.New("Owner Session 问股组合未装配")
	}
	return stockqaapp.ReadPreparedQuestion(ctx, prepared, c.quote, c.dailyBars)
}

// newOwnerSessionComposition 将 Platform 安全存储和 Server 审计适配器组合为 Owner Session 用例。
func newOwnerSessionComposition(
	shared *serverresources.Resources,
	cfg serverconfig.OwnerSession,
) (*ownerSessionComposition, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if shared == nil || shared.DB == nil || shared.Redis == nil {
		return nil, errors.New("Owner Session requires the shared MariaDB and Redis resources")
	}

	credentials, err := platformsecurity.NewSQLCredentialStore(shared.DB)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Credential Store 失败: %w", err)
	}
	sessions, err := platformsecurity.NewRedisSessionStore(shared.Redis, cfg.RedisKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Session Store 失败: %w", err)
	}
	rateLimiter, err := platformsecurity.NewRedisLoginRateLimiter(shared.Redis, cfg.RedisKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Login Rate Limiter 失败: %w", err)
	}
	hasher, err := platformsecurity.NewArgon2idHasher(cfg.Argon2id)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Password Hasher 失败: %w", err)
	}
	audit, err := serversecurity.NewSQLSecurityAuditWriter(shared.DB)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Security Audit Writer 失败: %w", err)
	}

	lifecycle, err := serversecurity.NewSessionLifecycleService(
		serversecurity.SessionLifecycleDependencies{
			Credentials: credentials,
			Sessions:    sessions,
			RateLimiter: rateLimiter,
			Hasher:      hasher,
			Audit:       audit,
		},
		serversecurity.SessionLifecycleConfig{
			Cookie:          cfg.Cookie,
			IdleTTL:         cfg.IdleTTL,
			AbsoluteTTL:     cfg.AbsoluteTTL,
			RateLimitPolicy: cfg.RateLimitPolicy,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Session Lifecycle Service 失败: %w", err)
	}
	resetState := &ownerSessionResetState{required: cfg.ResetRequired, setupEnabled: cfg.SetupEnabled}
	sessionCredentials := ownerSessionCredentialGate{credentials: credentials, resetState: resetState}
	authenticator, err := serversecurity.NewSessionAuthenticator(
		sessions, sessionCredentials, serversecurity.SessionAuthenticatorConfig{
			Cookie:       cfg.Cookie,
			PublicOrigin: cfg.PublicOrigin,
			CSRFHeader:   cfg.CSRFHeader,
			IdleTTL:      cfg.IdleTTL,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("创建 Owner Session Authenticator 失败: %w", err)
	}
	// 会话历史必须写入服务端 MariaDB，不能依赖浏览器本地存储。
	stockqaRepositories, err := stockqabootstrap.NewRepositories(shared.DB)
	if err != nil {
		return nil, fmt.Errorf("创建 StockQA 会话 Repository 失败: %w", err)
	}
	conversationApplication, err := stockqaapp.NewConversationApplication(stockqaRepositories.Conversations)
	if err != nil {
		return nil, fmt.Errorf("创建 StockQA 会话应用失败: %w", err)
	}
	return &ownerSessionComposition{
		lifecycle: lifecycle, credentials: credentials, resetState: resetState,
		authenticator: authenticator, cookie: cfg.Cookie,
		stockqaRepositories:     stockqaRepositories,
		conversationApplication: conversationApplication,
	}, nil
}
