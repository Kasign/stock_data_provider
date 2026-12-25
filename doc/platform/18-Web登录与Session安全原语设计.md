# Web Owner 登录与 Session 安全边界

- 最近核验：2026-11-30
- 代码核验分支：`repair_all`
- Platform 代码核验基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- HTTP 契约： [SRV-CTR-002 1.3.0](../server/contracts/SRV-CTR-002-owner-session-http-api.md)，当前状态 `freeze-ready`，待项目负责人正式冻结
- 本文性质：Platform 公共安全原语与 Server/Web 职责边界；不维护 API 字段、路由清单或当前任务进度

## 1. 设计结论

采用单一 Owner + Web Session Cookie 的浏览器认证模型。

- 浏览器只持有 HttpOnly Session Cookie；CSRF Token 只保存在 WebUI 运行时内存。
- Owner Bearer 只用于受控运维；Service Bearer 只用于服务间调用；Data/News/Quant 等 Provider 凭据只由 Server 或受控 Adapter 持有。
- 三类凭据不得互换，不向浏览器下发 Owner Bearer、Service Bearer 或 Provider Secret。
- Owner Session 只证明单一 Owner 的登录身份，不自动获得 Data、News、Quant、Research 等领域资源的读取权限；资源 Owner 仍须执行独立授权。
- 不建设注册、多用户、组织/租户、OAuth/OIDC、通用 IAM 或独立认证微服务。

具体 HTTP 路径、DTO、认证矩阵、Cookie、CSRF、Origin/Host 和错误语义只以 SRV-CTR-002 为准；本文不复制第二份 API 契约。

## 2. Platform 与 Server 的职责边界

| 能力 | Platform | Server | Web / 部署 |
|---|---|---|---|
| Credential | Argon2id、CredentialStore、MariaDB 存储原语 | 首次设置、强制重设、密码修改、CredentialVersion 校验 | 密码交互；部署者控制重设开关 |
| Session | Token 生成/摘要、Redis SessionStore、原子 Touch/Rotate/Revoke | 登录签发、Cookie 解析/续期、Session Middleware、登出 | 使用 HttpOnly Cookie，不读取 Token |
| Cookie | 创建/清除辅助 | Cookie 名称、Path、Secure、公开 Origin、可信代理配置 | 同源请求 |
| CSRF | Token 生成、摘要、校验原语 | Token 发放/恢复、状态变更路由接入、Origin/Host/Method 校验 | 运行时内存保存 Token，通过 Header 回传 |
| Login RateLimit | Redis 原子双维度计数与退避 | 账号/IP 策略、可信来源识别、HTTP 响应映射 | 无 |
| Security Audit | 事件 Schema、字段约束、脱敏和 Writer 接口 | 产生事件、选择持久化后端、失败策略和查询权限 | 运维保留与恢复流程 |

Platform 的 Bearer Authenticator/Router 仍只处理 Bearer 身份，不解析 Cookie，也不识别 `owner_session`。Server 使用独立 Session 认证链和路由矩阵，不伪造 Authorization Header 复用 Bearer Router。若同一路由同时接受 Bearer 与 Session，必须分别验证身份来源并执行各自授权规则。

Server 是唯一对外 HTTP 宿主。Nginx 仅反向代理，不是认证边界；直连 Server 与经可信代理访问必须执行相同的应用认证。

## 3. Credential 生命周期

- MariaDB 是 Owner Credential 的权威事实源，保存 Argon2id encoded hash、固定 Owner subject、credential_version 和必要时间字段；不保存明文密码。
- 首次设置：仅当数据库尚无 Owner Credential 且 `OWNER_PASSWORD_SETUP_ENABLED=true` 时，通过 SRV-CTR-002 定义的同源设置流程开放；默认 true，首次成功设置后当前进程关闭初始化入口。
- 强制重设：仅当 Server 以 `OWNER_SESSION_RESET_REQUIRED=true` 启动时开放；重设成功后当前进程恢复正常登录流程。
- 首次设置和强制重设都通过 Owner HTTP 页面完成；不使用 `owner-init` 命令、初始化 Secret 文件或手工挂载流程。
- 是否要求密码登录保存在 Owner Credential 同一 MariaDB 记录中。关闭后 WebUI 通过匿名入口签发标准 Owner Session，所有 Owner API 仍执行 Cookie/CSRF/Origin/Host 校验；但任何能访问网页的人均可使用 Owner 功能。
- 重新开启密码登录必须设置新密码，不验证旧密码；通过 CredentialVersion CAS 更新，成功后递增版本，使所有旧 Session 失效。普通修改密码仍验证当前密码。
- 新密码至少 8 个 Unicode 字符，UTF-8 不超过 1024 字节；既有密码验证不强制新增长度规则。
- Argon2id 参数不得未经目标部署硬件基准直接视为生产最优值；参数由 Server 显式配置，密码、哈希和验证输入不得进入日志、Fault 或诊断。

## 4. Session 与 Redis

- Session Token 使用 CSPRNG 生成；服务端只保存 Token 摘要，不保存原始 Token。
- Session 记录绑定固定 Owner subject、credential_version、创建时间、idle/absolute 过期时间和 CSRF digest。
- Redis SessionStore 复用 Platform Storage 已创建的 Redis Client；不创建第二套连接池。
- Touch、Rotate、Revoke 和 TTL 更新必须原子执行；Rotate 并发竞争只允许一个旧 Token 成功。
- Session 同时受 idle TTL 与 absolute TTL 限制；滑动续期不能延长 absolute TTL。Cookie 生命周期不得超过 Session 剩余有效期。
- MariaDB credential_version 是撤销旧 Session 的权威版本；Redis 或 MariaDB 权威校验故障时受保护请求 fail closed。
- Redis 数据丢失时 Session 视为失效，用户重新登录；不回退内存 Session、Bearer 或匿名模式。

## 5. Cookie、CSRF 与请求来源

- Cookie 固定 HttpOnly、SameSite=Lax、Path=/api、无 Domain；HTTPS 部署必须 Secure。
- Cookie 清除必须使用相同 Name/Path/Domain/Secure/SameSite 属性。
- 已登录 Session 的所有非安全方法必须校验 Session 绑定 CSRF Token；校验与 Session Touch 使用 Platform 原子操作，错误或缺失 CSRF 不得刷新 idle TTL。
- 页面刷新后 CSRF Token 丢失时，WebUI 使用 SRV-CTR-002 定义的 `POST /api/v1/owner/session/csrf` 恢复；不通过 GET 执行凭证状态变更。
- 登录、首次设置和强制重设必须严格校验 Origin/Host；已登录状态变更请求还须校验 CSRF。
- 可信代理头只接受显式配置的代理来源；不得无条件信任 `X-Forwarded-For` 或 `X-Forwarded-Proto`。
- GET/HEAD/OPTIONS 不执行业务状态变更。SameSite=Lax 是纵深防御，不能替代 CSRF Token 与 Origin/Host 校验。

## 6. 登录限流与安全审计

- 登录限流按账号标识和来源 IP 双维度执行；Platform 只提供原子计数/退避，Server 负责可信来源识别、阈值策略和 HTTP 响应。
- Redis 限流操作失败时登录 fail closed；不使用永久账号锁定，避免被攻击者利用造成拒绝服务。
- Platform 提供受限 SecurityAuditEvent 和 Writer 原语；Server 产生登录成功/失败、限流、Session 创建/轮换/撤销、密码修改/重设等事件。
- 审计不得包含密码、哈希、Session/CSRF Token、Authorization Header 或完整敏感请求体。
- 审计持久化后端、保留周期、查询权限和关键写入失败策略由 Server 明确配置；不得静默吞掉关键安全事件。

## 7. 当前实现与未完成验收

- Platform L1：PLAT-015～019 的 Credential、Session、CSRF、RateLimit、Security Audit 公共原语已实现；Platform 当前状态见[模块当前任务状态](./当前任务状态和进度.md)。
- Server A2：Owner Session 路由、独立 Session 认证链、Cookie/CSRF/Origin/Host 和 CredentialVersion 相关实现已进入当前 Root Server；接口与版本以 SRV-CTR-002 1.3.0 为准。
- Web A2：浏览器使用同源 HttpOnly Session Cookie，CSRF Token 只保存在运行时内存；Web 当前状态见[Web 当前任务状态](../web/当前任务状态和进度.md)。
- 契约状态：SRV-CTR-002 1.3.0 为 `freeze-ready`，正式冻结仍待项目负责人确认。
- 部署 A3：目标环境 HTTPS/Secure Cookie、可信代理、Secret 注入、Redis 故障/数据丢失、强制重设和恢复流程仍须在实际部署环境验收。
- 自动化测试通过不等于目标部署通过；旧 SHA 的 CI 记录只作为历史证据，不代表当前部署验收。

## 8. 维护规则

1. Platform 只维护通用安全原语，不实现 Owner 登录页面、HTTP 业务路由或业务认证流程。
2. Server 负责认证装配、路由策略、Cookie/CSRF/Origin/Host 和 CredentialVersion 校验。
3. Web 不保存高权限 Token，不把 CSRF Token 写入 localStorage。
4. 任何路径、DTO、认证矩阵或 Cookie/CSRF 语义变更，先更新 SRV-CTR-002 和对应 Schema/Golden，再同步本设计摘要。
5. 实现进度只维护在 Platform、Server、Web 当前状态文档；历史 SHA/CI 记录归入任务历史，不在本文持续追加。
