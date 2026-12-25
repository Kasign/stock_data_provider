# SRV-CTR-002 Owner Session HTTP API 契约

- 契约编号：SRV-CTR-002
- 契约版本：1.3.0
- 状态：freeze-ready（待项目负责人确认冻结）
- 生产方：Root Server（HTTP Handler、Cookie、Session Middleware、路由认证矩阵）
- 消费者：WebUI；部署者
- 依赖：PLAT-CTR-001、PLAT-CTR-002、PLAT-CTR-003 1.1.0、GOV-CTR-004
- 范围：单一 Owner 的浏览器登录态，不定义 Researchflow 业务 API，也不定义领域资源授权策略。

## 1. 目标与硬边界

1. 浏览器只持有 HttpOnly Session Cookie；CSRF Token 只保存在 WebUI 运行时内存。
2. Owner Bearer 仅供受控运维/管理调用，不下发浏览器；Owner Session 不继承 `platform:admin` 或 Service Scope。
3. 所有 Session 请求必须经 Server Session Middleware；不得伪造 Authorization Header 复用 Platform Bearer Router。
4. 每条路由必须显式声明允许的 AuthMethod。未明确允许 `owner_session` 的业务路由不得接受 Session。
5. 登录、首次设置、强制重设、登出、轮换、密码修改均受 Origin/Host 校验；已登录状态变更请求还必须校验 CSRF。
6. GET/HEAD/OPTIONS 不得产生业务状态变更。认证读取可更新 Session idle TTL，但仅在身份/CSRF 检查成功后更新。
7. 本契约不增加注册、多用户、通用匿名密码恢复、OAuth/OIDC 或独立认证服务；首次设置由 `OWNER_PASSWORD_SETUP_ENABLED` 控制（默认 true，首次成功设置后当前进程立即关闭）；强制重设仍由 `OWNER_SESSION_RESET_REQUIRED` 控制。密码登录开关保存在 MariaDB，WebUI 可切换。

## 2. 公共路径与方法

Root Server 同源 API 前缀固定为 `/api/v1/owner`：

| 方法 | 路径 | 用途 | 允许身份 |
|---|---|---|---|
| GET | `/api/v1/owner/setup` | 查询当前应显示首次设置、强制重设或正常登录 | anonymous |
| POST | `/api/v1/owner/setup` | 首次设置或按启动配置强制重设密码，并建立 Session | anonymous（Origin/Host 必须匹配） |
| POST | `/api/v1/owner/session` | 使用 Owner 密码登录并创建 Session | anonymous |
| GET | `/api/v1/owner/session` | 查询当前 Session 状态 | owner_session |
| POST | `/api/v1/owner/session/csrf` | 页面刷新后原子轮换并恢复 CSRF Token | owner_session（Origin/Host 必须匹配；不要求旧 CSRF） |
| DELETE | `/api/v1/owner/session` | 撤销当前 Session 并清除 Cookie | owner_session |
| POST | `/api/v1/owner/session/rotate` | 轮换当前 Session Token 与 CSRF Token | owner_session |
| PUT | `/api/v1/owner/password` | 修改已启用密码登录时的密码 | owner_session |
| POST | `/api/v1/owner/session/anonymous` | 密码登录关闭时创建免密 Owner Session | anonymous（Origin/Host 必须匹配） |
| PUT | `/api/v1/owner/password-login` | 关闭密码登录，或设置新密码后重新开启 | owner_session + CSRF |

首次设置与强制重设通过本契约的同源 HTTP 路由完成；不再提供 `owner-init` 命令、初始化 Secret 文件或手工挂载流程。是否允许首次设置由数据库 Credential 状态和 `OWNER_PASSWORD_SETUP_ENABLED` 启动配置共同决定；该配置默认 true，首次设置成功后当前进程立即关闭初始化入口。若部署者显式关闭且数据库尚无 Credential，状态返回 `setup_blocked`。

## 3. 请求与响应 DTO

### 3.0 首次设置、重设状态与密码设置

`GET /api/v1/owner/setup`

- anonymous，只读返回当前 WebUI 应展示的认证模式；响应不包含 Credential、密码哈希或 Session 材料。
- 数据库尚无 Owner Credential 且 `OWNER_PASSWORD_SETUP_ENABLED=true` 时返回 `{"schema_version":"1.0.0","mode":"setup_required"}`；配置为 false 时返回 `setup_blocked`。
- 已有 Credential 且 `password_login_enabled=false` 时返回 `{"schema_version":"1.0.0","mode":"open"}`；WebUI 应直接创建免密 Session。
- 已有 Credential 且启动配置 `OWNER_SESSION_RESET_REQUIRED=true` 时返回 `{"schema_version":"1.0.0","mode":"reset_required"}`。
- 已有 Credential 且启动配置为 false 时返回 `{"schema_version":"1.0.0","mode":"login"}`。
- 必须设置 `Cache-Control: no-store`。

`POST /api/v1/owner/setup`

请求：

```json
{"new_password":"<new-owner-password>"}
```

- anonymous；必须校验 Host 与 Origin，Origin 必须恰好一个且与配置的 PublicOrigin 完全匹配。
- 仅当数据库尚无 Owner Credential，或本次 Server 进程以 `OWNER_SESSION_RESET_REQUIRED=true` 启动时允许执行。
- 已有 Credential 且当前进程未启用重设时返回 409，不得覆盖现有密码。
- new_password 必须为字符串，至少 8 个 Unicode 字符，UTF-8 编码不超过 1024 字节；不得 Trim 或静默改写。
- 首次设置通过 CredentialStore 的一次性初始化操作写入；重设通过 CredentialVersion CAS 更新。重设成功后 CredentialVersion 递增，所有旧 Session 立即失效。
- 成功返回 HTTP 200，建立 HttpOnly Session Cookie，并返回与登录成功相同的 SessionIssuedResponse（含新的 CSRF Token）。
- 设置成功后，当前进程不再要求重设；若环境变量仍为 true，下一次 Server 启动仍会再次要求重设。部署者可在成功后将环境变量改回 false，避免下次重启再次进入重设流程。
- 此首次设置/重设路由不要求旧 CSRF Token，因为该流程本身用于尚未登录或旧 Session 已失效的状态；必须执行精确 Origin/Host 校验。

- 认证 Cookie 名称由 `OWNER_SESSION_COOKIE_NAME` 配置；默认 Cookie 名称为 `owner_session`，Secure 属性由 `OWNER_SESSION_COOKIE_SECURE` 控制；可由 `OWNER_SESSION_COOKIE_NAME` 覆盖。若显式使用 `__Secure-` 前缀，必须同时启用 Secure。
- CSRF 请求头由 `OWNER_SESSION_CSRF_HEADER` 配置，默认 `X-CSRF-Token`。OpenAPI 展示的是默认 HTTPS 配置；部署覆盖配置时以 Server 实际设置为准。

CSRF 请求头默认是 `X-CSRF-Token`。Server 可通过 `OWNER_SESSION_CSRF_HEADER` 覆盖，但仓库自带 WebUI 固定发送 `X-CSRF-Token`；使用默认 WebUI 时不要修改该配置，只有自定义客户端同步调整请求头时才覆盖。

所有 JSON 请求必须设置 `Content-Type: application/json`；拒绝未知字段和尾随第二个 JSON 值和超出 Server 请求体上限的输入。所有响应使用 UTF-8 JSON，并遵循 PLAT-CTR-001 错误投影。Cookie 通过 Set-Cookie Header 发放/更新/清除，不在 JSON 中返回 Session Token。

### 3.1 登录

`POST /api/v1/owner/session`

请求：

```json
{"password":"<owner-password>"}
```

- password 必须为字符串，UTF-8 编码后长度 1～1024 字节；不得 Trim 或静默改写密码。
- 登录必须校验 Host 与 Origin，Origin 必须恰好一个且与配置的 PublicOrigin 完全匹配（scheme/host 不区分大小写比较）；不接受缺失、重复、null 或不匹配 Origin。
- 登录由 Server 从 RemoteAddr 取得来源 IP；仅在显式可信代理配置下解析转发链，不默认信任 X-Forwarded-For。
- 成功：HTTP 200，发放 HttpOnly Session Cookie；JSON：
  ```json
  {"schema_version":"1.0.0","authenticated":true,"csrf_token":"<csrf-token>","expires_at":"<RFC3339Nano UTC>"}
  ```
- 失败凭证统一返回 401，不泄露 Owner Credential 是否存在；限流拒绝按 PLAT-CTR-001 的稳定错误投影返回 429，并提供 Retry-After（若可确定）。
- 登录成功后立即提供 CSRF Token，避免首次状态变更必须额外猜测接口。

### 3.2 当前 Session 状态

`GET /api/v1/owner/session`

- 只接受 owner_session；必须完成 Cookie、Session、CredentialVersion 校验。
- 返回 HTTP 200：`{"schema_version":"1.0.0","authenticated":true,"expires_at":"<RFC3339Nano UTC>"}`。
- 不返回 CSRF Token；不得返回 Session Token、摘要或 CredentialVersion。
- 未认证/过期返回 401。

### 3.3 登出

`DELETE /api/v1/owner/session`

- 必须通过 owner_session、Origin/Host 和 CSRF 校验。
- 成功撤销当前 Session，返回 HTTP 204，并以相同 Cookie Name/Path/Domain/Secure/SameSite 属性清除 Cookie。
- 即使审计写入失败，也必须尽力清除浏览器 Cookie；响应按既有 SessionLifecycleService 的安全审计失败策略映射，不得恢复已撤销 Session。

### 3.4 Session 轮换

`POST /api/v1/owner/session/rotate`

- 必须通过 owner_session、Origin/Host 和当前 CSRF 校验。
- 成功原子撤销旧 Token 并创建新 Token；保留 created_at、credential_version、absolute_expires_at；更新 CSRF Token。
- 返回 HTTP 200，JSON 与登录成功响应相同，并发放新 Cookie。
- 旧 Cookie/CSRF Token 自轮换成功后立即失效；冲突或过期返回 401，不允许降级沿用旧 Session。

### 3.5 修改密码

`PUT /api/v1/owner/password`

请求：

```json
{"current_password":"<current-password>","new_password":"<new-password>"}
```

- 必须通过 owner_session、Origin/Host 和 CSRF 校验。
- current_password 必须为字符串，UTF-8 编码后长度 1～1024 字节；new_password 至少 8 个 Unicode 字符且 UTF-8 编码不超过 1024 字节；不得 Trim 或静默改写。
- 成功时使用 CredentialVersion CAS 更新密码并递增版本，使所有既有 Session 失效；当前 Session 也必须失效并清除 Cookie。
- 返回 HTTP 204。当前密码错误返回 401；新密码或输入不符合规则返回 400；并发版本冲突返回 409。
- 不返回密码哈希、CredentialVersion 或任何 Token。

### 3.6 密码登录开关与免密访问

`POST /api/v1/owner/session/anonymous`

- 仅当数据库中的 `password_login_enabled=false` 时允许调用；严格校验 Host 与 Origin。
- 成功创建普通 Owner Session，仍使用 HttpOnly Cookie、CSRF Token、CredentialVersion 和现有 Owner API 授权链；不会绕过业务 API 的 Session 校验。

`PUT /api/v1/owner/password-login`

请求：
```json
{"enabled":false}
```
或：
```json
{"enabled":true,"new_password":"<new-owner-password>"}
```

- 必须是当前有效 Owner Session，且通过 Origin/Host 与 CSRF 校验。
- enabled=false：关闭密码登录，不删除密码凭据，不撤销现有 Session；此后任何能访问网页的人都可以创建免密 Owner Session 并使用 Owner 功能。
- enabled=true：必须同时提供新密码（至少 8 个 Unicode 字符，UTF-8 不超过 1024 字节）；不验证旧密码，直接更新密码并递增 CredentialVersion，旧 Session 全部失效，当前浏览器收到新的 Session Cookie 和 CSRF Token。
- 若当前 `password_login_enabled=true`，该接口返回 409，不得用“重新开启”路径替换现有密码；已启用状态下修改密码必须调用 `PUT /api/v1/owner/password` 并验证 current_password。
- 关闭后重新开启始终重新设置密码，不尝试恢复旧密码。
- 密码登录开关持久化在 MariaDB，服务重启后保持；登录接口在开关关闭时拒绝密码登录。

## 4. Cookie、CSRF 与 Origin/Host

1. Session Cookie 固定 HttpOnly、SameSite=Lax、无 Domain、Path 固定为 `/api`，覆盖 Owner Session 与所有 Root Data/业务 API；HTTPS 公网必须 Secure。
2. Cookie Max-Age/Expires 不得超过 Session 剩余 idle/absolute TTL 中较早者。
3. CSRF Header 固定为 `X-CSRF-Token`；必须恰好一个非空值。Token 由 Platform CSPRNG 生成并与 Session 绑定。
4. 已登录 Session 的所有非安全方法必须由 Platform `CSRFSafeSessionStore` 在原子 Touch 操作中比较 CSRF Digest；错误/缺失 CSRF 不得刷新 idle TTL。首次设置/强制重设是尚未建立新 Session 的例外，只要求精确 Origin/Host 校验。
5. Session 请求必须校验 Host 与配置 PublicOrigin；非安全方法必须有恰好一个匹配 Origin。登录也执行同等 Origin/Host 校验以防 Login CSRF。
6. GET/HEAD/OPTIONS 不得执行任何业务状态变更。CSRF Token 恢复属于凭证状态变更，必须使用专用 POST 端点，不得借 GET 执行。
7. `POST /api/v1/owner/session/csrf` 是唯一 CSRF 恢复例外：只接受有效 owner_session Cookie，必须严格校验恰好一个匹配的 Origin 和 Host，并通过 Platform 原子操作确认 Session 有效、替换 CSRF Digest。该端点不要求旧 CSRF Header（因为页面刷新后 Token 已丢失），但不得执行其他业务状态变更；其防跨站依据是强制 Origin/Host 校验与同源部署。返回 `{"schema_version":"1.0.0","csrf_token":"<csrf-token>"}`。新登录和 Session 轮换响应直接返回新 CSRF Token；页面刷新后 WebUI 使用此端点恢复内存 Token。该端点不得 Touch 后才验证 CSRF。

## 5. 错误、审计与隐私

- 所有错误使用 PLAT-CTR-001 ErrorEnvelope，不序列化内部 Fault。
- 401：缺失/无效/过期 Session 或密码验证失败；403：Origin/Host/CSRF 拒绝；409：Credential CAS/Session 轮换冲突；413：请求体超限；429：登录限流；503：必要安全依赖不可用。
- 登录失败不得区分账号不存在与密码错误。
- 安全审计覆盖登录成功/失败/限流、Session 创建/轮换/撤销、退出、密码修改、首次设置和强制重设。
- 日志、错误和审计不得包含密码、密码哈希、Session/CSRF Token、摘要、Cookie、Authorization Header、原始 IP 或完整请求体。
- 安全审计 Writer 失败按 SessionLifecycleService 已定义策略 fail closed；撤销已经发生时不得回滚撤销。

## 6. 首次设置与重设运维

1. 首次部署时将 `OWNER_SESSION_RESET_REQUIRED=false`。当数据库尚无 Owner Credential，WebUI 自动显示首次设置密码页面。
2. 部署者在 WebUI 输入并确认密码；Root Server 使用配置的 Argon2id Hasher 保存密码并自动建立 Owner Session。
3. 忘记密码时，将 `OWNER_SESSION_RESET_REQUIRED=true` 并重启 Server；WebUI 自动进入重设流程。重设成功后当前进程恢复正常登录。
4. 如果不希望下一次重启再次重设，部署者在重设成功后将环境变量改回 false，并按部署流程重启。
5. 首次设置和重设都使用同一 Owner Credential Store、Argon2id Hasher、审计与 Session 实现；不创建新表，不使用默认密码，不需要生成或挂载初始化 Secret 文件。
6. `OWNER_SESSION_RESET_REQUIRED=true` 时，Server 必须拒绝旧密码登录，并拒绝旧 Session 访问受保护接口；不能只依赖 WebUI 隐藏登录表单。

## 7. 路由认证矩阵

- 本契约十个浏览器接口按表中身份执行；CSRF Token 恢复端点为 `POST /api/v1/owner/session/csrf`，身份为 owner_session，且是唯一不要求旧 CSRF Header 的状态端点。
- Root Data 路由在启用 Owner Session 时显式接受两种身份：owner_session 或 owner_bearer；二者是互斥认证方式，单个请求同时携带 Session Cookie 与 Authorization Header 必须拒绝。
- Data 路由范围：`/api/v1/quotes/{symbol}`、`/api/v1/bars/{symbol}/daily`、`/api/v1/bundles/{symbol}`、`/api/v1/data-sources/**`、`/api/v1/market/**`、`/api/v1/stocks/**`。
- owner_session 请求必须由现有 SessionAuthenticator 校验 Cookie、Origin/Host；POST/PUT/PATCH/DELETE 等非安全方法还必须通过原子 CSRF 校验。Provider Probe POST 不例外。
- owner_bearer 请求由 Platform OwnerAccess 策略校验，只供受控运维调用，不下发浏览器。
- owner_session 只证明 Owner 浏览器会话，不自动授予 platform:admin、Service Scope 或任何 Data 领域资源授权；Data 领域授权继续按 DATA-CTR-008 执行。
- `/healthz` 保持 anonymous；`/readyz`、`/diagnostics` 保持 owner_bearer，除非各自独立契约明确改变。
- 旧 Analysis HTTP 路由已从当前 Server Router 删除；本契约不为其保留兼容、回退或重新注册路径。
- Researchflow 新业务路由由 SRV-CTR-001 定义；需要 WebUI 浏览器访问的用户用例必须明确声明 owner_session，并由领域 Owner 继续执行资源级授权。Server 不得把 owner_session 映射成 owner_bearer。
- 未登记的路由默认拒绝，不允许匿名兜底或隐式 Owner 双认证。

## 8. Schema、Golden 与版本

- 为每个 JSON 请求/响应建立独立 Schema/Golden，统一放在 `doc/server/schema/SRV-CTR-002/` 与 `doc/server/golden/SRV-CTR-002/`。
- OpenAPI 权威文件为 `doc/server/openapi/owner-session.openapi.yaml`；它只描述本契约路由，不合并/复用已退役旧 Analysis API Schema。
- DTO schema_version 固定 1.0.0；本次 1.3.0 新增免密 Session 与密码登录开关 DTO，并扩展 setup 状态，不改变既有 Session DTO Schema。
- 任何路径、方法、字段、认证矩阵、Cookie/CSRF/Origin 语义或错误语义的非兼容变化必须升级 SRV-CTR-002 主版本并评估 WebUI 迁移。
- 当前定义不等于实现已完成；实现符合性必须通过 Schema/Golden、HTTP 集成测试、真实 MariaDB/Redis、Nginx 同源部署验收。

## 9. 明确不在本契约范围

- Researchflow CreateRun/Run/Stage/Event、分页、Cursor、取消和事件流；归 SRV-CTR-001。
- Data、News、Research、Quant 的资源授权规则；归各领域 Owner 与 GOV-CTR-006。
- 多用户、注册、邮箱验证、OAuth/OIDC、未受启动配置约束的通用匿名密码恢复。
- Owner Bearer 的运维凭证轮换策略；继续遵循 PLAT-CTR-003。
