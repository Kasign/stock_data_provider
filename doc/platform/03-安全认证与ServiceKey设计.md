# Bearer 认证与 ServiceCredential 边界

- 最近核验：2026-11-30
- 代码核验分支：`repair_all`
- 代码核验基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 本文范围：Platform Bearer Authenticator、ServiceCredential 和显式路由策略；不定义浏览器登录、Owner Session HTTP API 或领域资源授权。

## 1. 身份与凭证边界

| 身份 | 凭证路径 | 用途 | 责任边界 |
|---|---|---|---|
| anonymous | 无凭证，路由显式允许 | 少数公开存活/引导接口 | Server 按路由策略声明 |
| owner_bearer | `PLATFORM_ADMIN_TOKEN` | 受控运维和明确允许 Owner Bearer 的管理路由 | Platform 验证；Server 定义路由 |
| service_bearer | `PLATFORM_SERVICE_CREDENTIALS` 引用的独立环境 Secret | 服务间调用 | Platform 验证身份/Scope；组合根创建可信 Principal |
| owner_session | HttpOnly Session Cookie | WebUI 浏览器登录 | **不由本文 Bearer Authenticator 处理**；由 Server Session Middleware 按 [SRV-CTR-002](../server/contracts/SRV-CTR-002-owner-session-http-api.md) 验证 |

Owner Bearer、Service Bearer 和 Owner Session 是三条独立认证路径，不互换、不自动继承权限。浏览器只使用 Owner Session；不得向浏览器下发 Owner Bearer、Service Bearer 或 Provider Secret。Owner Session 不继承 `platform:admin` 或 Service Scope。

Web 登录、密码生命周期、Cookie、CSRF、Origin/Host 和 Session 撤销语义只以 [SRV-CTR-002](../server/contracts/SRV-CTR-002-owner-session-http-api.md) 与 [Web 登录与 Session 安全原语](./18-Web登录与Session安全原语设计.md) 为准；本文不复制第二份 Session 设计。

## 2. 配置与凭证格式

- Root Server HTTP 角色通过 `PLATFORM_ADMIN_TOKEN` 提供 Owner Bearer；缺失、空值或格式无效时启动配置失败。
- 服务凭据通过 `PLATFORM_SERVICE_CREDENTIALS` JSON 数组声明 `name`、`token_env`、`scopes`；`token_env` 指向独立环境 Secret，不把 Token 明文写进配置 JSON。
- Worker 角色只加载其所需 ServiceCredential，不因后台执行而装载 Owner HTTP Token。
- Token 长度为 32～256 字节，只允许无填充 URL-safe 字符集 `[A-Za-z0-9_-]`。部署时必须由密码学安全随机源生成至少 256 bit 随机数据；格式检查不证明随机熵。
- Service 名称为 1～64 字节的小写 ASCII 标识符，首字符为小写字母或数字；后续字符允许小写字母、数字、点、下划线和连字符。
- 单个 Authenticator 最多接受 128 个 ServiceCredential；名称、Token 必须唯一。Service 必须配置至少一个受支持 Scope，且不得获得 Owner 专属 `platform:admin`。
- Provider API Key、Token、Cookie 属于 Provider 出站凭据，不得作为 Owner 或 Service 身份凭证。

## 3. Platform Bearer Authenticator 行为

实现位于 `internal/platform/security`：

- 构造时校验凭证配置，将 Token 转为 SHA-256 摘要和不可变身份/Scope 快照；运行期间不监听环境变量、不热加载、不提供单凭证动态撤销。
- 认证时验证单一 `Authorization: Bearer` Header 与 Token 格式；遍历全部已配置摘要并执行固定长度常量时间比较，不在首次匹配时提前返回。
- 认证结果保留 `AuthMethod`，区分 `owner_bearer` 与 `service_bearer`；Principal 和 Scope 快照在 Context 写入/读取时复制，调用方不能通过修改切片篡改授权状态。
- Service Principal 只能由可信 Composition Root 从已配置 ServiceCredential 创建；请求体、Query、自定义 Header 和领域业务输入不得自行声明 Subject/Scope。
- Bearer Router 不解析 Cookie，也不识别 `owner_session`。同一路由若允许 Session 与 Bearer，必须由 Server 显式分流、分别验证身份路径；不得伪造 Authorization Header 复用 Bearer Router。

## 4. 路由策略

- 每条 Bearer 路由必须显式声明 `AnonymousAccess`、`OwnerAccess`、`ServiceAccess` 或 `OwnerOrServiceAccess`；策略缺失或无效时拒绝注册/访问。
- Owner Bearer 只在路由明确允许时访问；不会自动映射成 Service，也不会自动获得领域资源授权。
- Service 必须满足路由声明的全部 Scope；不支持通配符、隐式继承或未经配置的默认授权。
- 未注册路由保持 404；禁止通过根级 ServeMux catch-all 模式接管未匹配路径。
- Owner Session 路由、Data Session/Bearer 双路径以及 Researchflow HTTP 路由由 Server 按对应 HTTP 契约装配；Platform Bearer Router 不负责浏览器 Session。

## 5. 轮换与运维

当前凭证快照模型是一主体一个 Token，不支持同一主体新旧 Token 并存，也不支持运行时热替换或即时单凭证撤销。

- 当前轮换采用维护窗口：排空受保护流量和后台调用，统一更新部署 Secret，重启全部相关进程，逐实例验证新 Token 可用、旧 Token 失效，再恢复流量。
- 多实例部署不得滚动替换成新旧配置混用状态；如果无法逐实例验证，应通过摘流/维护模式保证全部实例完成切换。
- 不建设动态凭证 CRUD API、凭证数据库表、撤销广播或热更新中心。若未来确有无停机轮换需求，应先评审静态配置多 Token 过渡，不预建第二套凭证服务。

## 6. 安全与测试边界

- Secret、Authorization Header、Token 明文和可还原凭证的信息不得写入日志、Fault、Diagnostics 或响应。
- 配置缺失、重复凭证、弱长度/非法字符、未知或重复 Scope、非法 Service 名称、超出数量上限均在启动构造阶段拒绝。
- 测试应覆盖 Owner/Service 身份隔离、Scope 越权、错误/重复 Authorization Header、伪造身份 Header、常量时间比较路径、Principal Scope 不可变性、显式路由策略和日志脱敏。
- Platform 提供认证原语；Server 负责配置加载、路由策略、Session/Bearer 分流和生命周期；领域 Owner 负责资源级授权。
- 当前实现进度只维护在 [Platform 当前状态](./当前任务状态和进度.md)；逐 SHA 验收记录归任务历史，不在本设计中持续追加。
