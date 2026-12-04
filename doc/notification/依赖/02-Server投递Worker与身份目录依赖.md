# 依赖 02：Server 投递 Worker 与渠道配置

状态：BLOCKED（生产投递 Worker 与配置入口尚未完成）

## 当前模型

- Subscription 只选择 ChannelRef，不包含 RecipientScope/RecipientRef。
- ChannelConfigSnapshot.SecretRef 关联 Platform Secret；Webhook URL/密钥不进入 Notification 数据库。
- 不建设 Recipient Directory/Resolver，不新增 TargetRef 等替代抽象。
- DeliveryPlan/Delivery 固定 ChannelRef + ChannelConfigVersion，历史投递不随渠道配置更新而漂移。
- WeCom Webhook Adapter 已实现，目标 Host 校验已限制在企业微信官方域名。

## 已核实的实际接线缺口

1. **Worker 生命周期**：Notification Bootstrap 已有包内私有 workerFacade 生命周期实现，内部统一管理 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 四个独立周期循环，支持启动立即执行、独立间隔、停止取消和等待退出。它尚未成为模块公开 Facade：当前仍通过包内 workerOperations 回调接收用例，尚未完成 Notification Bootstrap 内部 Application/Storage 生产组合，Server 也未注册组件。
2. **Delivery 事件读取**：已完成。MySQLInboxRepository 实现 application.DeliveryEventReader，按 SourceModule + EventID 读取已接收的不可变 EventEnvelope，DeliveryWorker 在执行前核对 PayloadFingerprint。
3. **Unknown 扫描**：已补齐有界扫描 Port 与 MariaDB 实现。`notification_deliveries.delivery_id` 使用 `ascii_bin`，V2 索引为 `(status, delivery_id)`；SQL 按相同二进制序执行游标分页，每次最多 1000 条。Application ReconcilePage 逐条复用既有一致性快照、Registry 查询和 CAS 对账，并返回下一游标。私有 workerFacade 已持有游标并校验严格单调推进，但其操作回调尚未连接到真实 ReconcilePage。
4. **模板加载/发布**：Template Registry 已有 `LoadVersionsFromRepository`，MySQL Template Repository 新增 `ListVersionRefsPage`，按 `(template_id, version)` 有界枚举引用；启动时可以分页发现全部模板版本，再交由 Registry 按精确版本校验并原子装载。初始模板发布入口仍缺失。
5. **渠道与订阅配置**：ChannelConfig Repository 有 Create/Get；Subscription Repository 有 Create/GetLatest/AppendVersion；当前没有正式配置用例或 Bootstrap 初始配置入口，无法从正式配置流程创建渠道快照和订阅。
6. **SecretRef 解析**：Server 尚未把 ChannelConfigSnapshot.SecretRef 解析成 Adapter 所需的 `platform/config.Secret`。Platform 当前提供 `config.Env.Secret(key)`，Secret 的格式化、日志和序列化均脱敏；但没有 SecretRef Resolver。生产接线需要在 Root 建立明确的 SecretRef→环境变量键映射，并将 `Env.Secret` 返回值传入 Adapter，不能把 `Secret.Value()` 写入日志或数据库。
7. **渠道注册**：`application.ChannelRegistry.RegisterSnapshot/Resolve` 已支持精确版本绑定；`wecom.New(snapshot, config.Secret, Doer)` 已校验渠道类型、启用状态和官方 Webhook Host。MySQL ChannelConfigRepository 新增 `ListPage`，按 `(channel_ref, config_version)` 有界枚举并逐条校验 Digest。剩余是按每个版本解析 SecretRef、通过 `Resources.BindHTTPDestination` 创建 `qyapi.weixin.qq.com:443` 受控 Doer，并将 Adapter 注册到 ChannelRegistry 的 Bootstrap 组合。

以上是源码确认的缺口，不得用 Fake、空目录、硬编码地址或默认模板冒充生产配置；不得恢复 Recipient 目录或新增 TargetRef。

## Server 需要完成

- Notification Bootstrap 在完成内部生产组合后再提供不透明 Module/Worker Facade；Facade 内部组装 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 能力。
- Server 只注入 Root-owned MariaDB、Platform Config/Secret、受控 HTTP Client、Clock、Diagnostics 等资源，并管理模块生命周期。
- 补齐 Delivery 所需的 Inbox EventReader、Unknown Delivery 有界扫描等模块内 Port/Storage 实现。
- 明确模板初始定义的归属、版本发布和启动加载路径；模板变量只使用事件 Schema 明确允许的字段。
- 明确 ChannelConfig/Subscription 的最小配置入口；不引入多余的目标/接收人抽象。
- 在真实服务环境验证进程崩溃、租约恢复、优雅关闭和多实例并发。

## Notification 责任

提供不透明 Bootstrap Module/Worker Facade、Application Service、Repository/Channel Port、模板渲染能力和 Migration；不在 Notification 内创建 Server Bootstrap、HTTP 路由或通用 Worker 框架。

## 验收证据

Server 生产装配提交、根模块 Go Test/Race/Vet、MariaDB 集成测试、真实服务启动/停止与 Worker 恢复记录。Fake Worker 不能替代 Server 运行验收。


## 2026-12-04 执行记录

- Unknown Delivery 扫描不再是缺失的 Storage Port：application.UnknownDeliveryScanner 与 MySQLDeliveryRepository.ListUnknownDeliveryIDs 已实现。
- 分页由 DeliveryID 稳定游标推进；SQL 仅投影 ID，避免无界加载；调用方必须传入 1–1000 的 limit。
- UnknownDeliveryReconciliationService.ReconcilePage 已增加分页编排和边界测试。
- 剩余工作：Notification Bootstrap 组合四类 Worker；为 Unknown Reconciliation Worker 持有并轮转游标；接入 Server Lifecycle。模板/渠道配置/SecretRef/WeCom 注册仍未完成。
- 本记录不代表 Worker 已启动或生产通知闭环已完成。


### Worker Facade 当前边界（2026-12-04）

- 已完成：统一生命周期外壳、四类周期循环、独立调度间隔、批次限制、Unknown 分页游标持有、取消与等待退出。
- 未完成：将 FanoutDispatcher、DeliveryWorker、LeaseRecoveryService、UnknownDeliveryReconciliationService 及其 Storage Adapter 在 Notification Bootstrap 内部构造；当前 WorkerOperations 仍由调用方提供。
- 未完成：Server Bootstrap 注册 WorkerFacade；真实进程启动/停止、租约恢复和多实例并发验收。
- 该 Facade 是生命周期第一阶段，不得误报为完整生产组合。


### 2026-12-04 游标安全复核补充

- Worker 对 ReconcilePage 返回的下一游标执行 ASCII 二进制序单调性校验；无进展或倒退游标不会覆盖现有游标，也不会因 PageComplete 标记错误地重置扫描位置。
- 新增跨页推进、完成后重置和非法游标保护测试。
- `workerFacade` 当前保持包内私有，直到四类生产用例和 Storage Adapter 在 Notification Bootstrap 内部真实装配完成后，再向 Server 提供窄生命周期契约。


### 2026-12-04 生产组合依赖核验（HEAD `f02baaf`）

- Fanout 组合所需现有构造器：`NewMySQLFanoutWorkItemRepository`、`NewMySQLSubscriptionRepository`、`NewMySQLDeliveryPlanRepository`、`NewDeliveryPlanWriter`、`NewMySQLFanoutChannelConfigSelector`、`NewMySQLFanoutTemplateVersionSelector`、`NewProductionFanoutPlanFactory`、`NewFanoutDispatcher`。Filter Matcher 当前无生产实现；空 Filters 可工作，非空 Filters 必须 fail closed，不能做宽松匹配。
- Delivery 组合所需现有构造器：`NewMySQLDeliveryRepository`、`NewMySQLDeliveryAttemptRepository`、`NewMySQLInboxRepository`（复用 Fanout WorkItem Writer）、`NewDeliveryPreflight`、`NewDeliveryPreflightCompletionService`、`NewDeliveryCompletionService`、`NewDeliveryExecutionService`、`NewDeliveryWorker`。`template.Registry` 已实现 `application.TemplateRenderer`。
- Recovery/Unknown 组合可复用 `MySQLDeliveryRepository` 的过期租约扫描、Recovery CAS、Unknown ID 扫描和 Reconcile CAS；另需 `NewMySQLDeliveryConsistencySnapshotReader`、`NewUnknownDeliveryReconciliationService`。随机 ID/重试熵必须由 Bootstrap 提供安全实现。
- `platform/time.SystemClock` 可满足 Application Clock；MariaDB UTC Clock 用于跨实例/数据库权威时间决策时需按现有接口选择，不能混用本机时间替代数据库租约判断。
- 当前真正阻断生产装配的不是缺少单次 Use Case，而是：Channel Config 版本枚举与 SecretRef Resolver、Template 版本枚举/启动装载、Worker 参数配置、Filter Matcher（仅当启用过滤条件时）、Bootstrap 内部组合及 Server Lifecycle 注册。
- `b413ee6` 的 MariaDB CI 曾因迁移集成测试仍断言仅有 V1 而失败；已在 `2afde7f` 更新为 V1+V2 顺序与幂等断言。`f02baaf` 的新 SHA CI 仍待完成，不能提前标记通过。


### 2026-12-04 配置版本启动枚举能力

- `MySQLChannelConfigRepository.ListPage`：按 ChannelRef ASCII 二进制序和 ConfigVersion 分页，单页 1–1000 条，读取完整快照并重新校验 Domain 结构及 Digest；游标复合键与主键顺序一致。
- `MySQLTemplateRepository.ListVersionRefsPage`：按 TemplateID ASCII 二进制序和 Version 分页，单页 1–1000 条；只枚举版本引用，模板正文仍由 Registry 对精确版本读取、校验和编译。
- 两个分页接口均采用 limit+1 判断是否完成，返回稳定复合游标；非法半游标会 fail closed。MariaDB 集成测试覆盖跨页、版本递增、跨 ChannelRef 和非法游标。
- 这两项只补齐启动枚举能力，不等于 SecretRef 已解析、WeCom Adapter 已注册或模板已发布。当前 HEAD `df82479` 的 CI 尚未返回结果。


### 2026-12-04 Bootstrap 渠道注册与 Server SecretRef 解析

- Notification Bootstrap 新增包内私有 `newChannelRegistry`：分页读取全部持久化渠道版本，逐条校验顺序与配置结构；启用的 WeCom 版本必须成功解析 SecretRef 并构造 Adapter，启用但未知的渠道类型会使启动失败；禁用版本不会注册为可发送 Adapter。
- Server 新增 `notificationEnvSecretResolver`，只接受 `env://ENV_KEY` 格式的 SecretRef，并通过 `platform/config.Env.Secret` 返回脱敏 Secret。环境变量键仅允许大写字母、数字和下划线；未配置或格式不符均 fail closed。
- 当前还未由 Server Worker 生产组合调用 `newChannelRegistry`；Root 受控 HTTP Client 绑定、Worker Application/Storage 构造及 Lifecycle 注册仍待完成。
- `593e704` 的 Go Test Suite/Required Checks 尚未返回最终结果；`37d81f7` 暴露的 gofmt 问题已在后续提交修正。


### 2026-12-04 Bootstrap API 门禁反馈

- `593e704` 的 Required Checks 拦截了未接入包外消费者的导出函数 `NewChannelRegistry`，属于正确的 API 泄漏门禁，不是测试配置问题。
- 已在 `9043535` / `b2621a0` 将其收回为 Bootstrap 包内私有 `newChannelRegistry`，保留内部测试；未放宽门禁，也未伪造调用者。
- 最新代码基线 `b2621a0` 的 Required Checks、Go Test Suite、Integration CI 正在重新执行，尚未验收。


### 2026-12-04 Fanout→Delivery 队列断点复核

- 复核 `MySQLDeliveryPlanRepository.CreateOrGet`：当前只向 `notification_delivery_plans` 写入不可变计划，并在唯一键冲突时读取、比较原计划；没有创建 `notification_deliveries`。
- Delivery Worker 的 `DeliveryClaimer` 是 `MySQLDeliveryRepository.ClaimDue`，只扫描 `notification_deliveries`。V1 Schema 中 Delivery 表通过外键引用 Plan，但不存在触发器或自动物化逻辑。
- 因此当前 Fanout 成功创建的 Plan 不会自然进入 Delivery Worker 的待发送队列；即使四类 Worker 生命周期接通，Fanout→Delivery 仍会断开。这是生产闭环的实质阻断，不是单纯缺少 Worker 调度。
- `DeliveryRecord` 初始化必须满足：`status=queued`、`version=1`、`attempt_count=0`、正数 `max_attempts`、UTC `created_at/updated_at/deadline_at`，且 Deadline 晚于创建时间。初始版本不应伪造 version=1 状态事件；后续状态变更才按 version 递增追加事件。
- 已按该边界实现：Application `DeliveryPlanWriter` 必须持有显式 `DeliveryInitialization{MaxAttempts, DeadlineAfter}`；Storage `MySQLDeliveryPlanRepository.CreateOrGet` 在同一 MariaDB 事务内插入 Plan 与初始 queued Delivery（version=1、attempt_count=0、数据库 UTC 创建时间和 Deadline），不伪造 version=1 初始状态事件。重复计划只验证不可变身份和已物化 Delivery 存在，不重置状态、不覆盖旧 MaxAttempts/Deadline；策略配置变更只影响新 Delivery。事务提交结果不确定返回 `ErrPersistenceOutcomeUnknown`，Fanout 不盲目重试。
- 初始化策略已作为 Application 契约显式传入，当前测试值为 MaxAttempts=3、DeadlineAfter=30m；Server 生产配置入口尚未接入。MariaDB 集成测试已调整为验收 Plan 创建即产生 queued Delivery，并验证重复 Plan 不覆盖历史初始化策略。


### 2026-12-04 Fanout→Delivery 原子物化实现

- Application `DeliveryInitialization` 明确 `MaxAttempts` 与 `DeadlineAfter`，范围为 1–100 次、1 秒–30 天；`DeliveryPlanWriter` 构造时强制校验，Fanout 不再只写入孤立 Plan。
- `MySQLDeliveryPlanRepository.CreateOrGet` 改为事务写入 Plan 和初始 Delivery。初始 Delivery 使用数据库 `UTC_TIMESTAMP(6)`，状态 queued、version=1、attempt_count=0；deadline 由显式 TTL 计算。初始 version=1 不插入伪造 StateEvent，Consistency Snapshot 的初始状态仍为空事件历史。
- 相同计划重放时读取并验证已有 Delivery 的不可变身份；不要求当前初始化策略与历史策略相同，也不修改已存在 Delivery 的状态、次数或 Deadline。Plan 存在但 Delivery 缺失时 fail closed。
- 计划/Delivery 任一写入失败均回滚同一事务；Commit 错误返回 `ErrPersistenceOutcomeUnknown`，沿用 Fanout 已有“不盲目重试”保护。
- 已更新 Application 单元测试和 MariaDB 集成测试；`173ece2` 对应的 Go Test Suite、Integration CI、Required Checks 正在执行，尚未取得结果。


### 2026-12-04 Worker 生产组合接线状态

- Notification Bootstrap 的 `NewWorkerRuntime` 已在模块内部完成 Application/Storage 装配：Fanout WorkItem、Subscription、DeliveryPlan、Delivery、Attempt、Inbox Event Reader、Consistency Snapshot、Lease Recovery Scanner、Unknown Scanner 均使用真实 MariaDB Repository。
- Template Registry 启动时通过 `ListVersionRefsPage` 有界读取版本引用，再调用 `LoadVersionsFromRepository` 精确读取、验证 Digest 并编译所有版本；总数上限由 Server 配置。
- Channel Registry 启动时读取所有配置版本；启用 WeCom 版本必须通过 `SecretRef` Resolver 和受控 `WeComDoer` 注册；禁用版本不注册 Adapter，未知启用类型 fail closed。渠道配置版本总量同样有上限。
- Server 非 API 角色使用 `env://ENV_KEY` Secret Resolver，并通过 Platform HTTP Client 绑定 WeCom 唯一主机 `qyapi.weixin.qq.com:443`，禁止重定向和自动重试，再注册 Notification Worker Lifecycle。
- 调度参数由 `server/config.NotificationWorkers` 管理，Server 不接触 Application 的 RetryPolicy 结构；默认策略和环境变量项见 `internal/server/config/notification_workers.go`。
- Fanout 非空订阅 Filters 当前 fail closed，因为还没有正式的生产过滤匹配器；不得用恒 true 或 no-op matcher 代替。
- Unknown 完成页必须返回空续扫游标，避免空尾页不能重置 Facade cursor；已增加回归测试。
- 尚未实现：初始模板发布、ChannelConfig/Subscription 配置入口、真实渠道端到端验收。启动时数据库内没有模板或渠道配置时可正常构造 Registry，但实际有待投递订阅必须具有有效配置版本和模板版本。


### 2026-12-04 Notification Worker 与初始模板当前状态

- Server 已在非 API 角色创建并注册 Notification Worker Lifecycle；Notification Bootstrap 内部组合 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 的真实 Application/Storage 依赖。
- Server 通过 Platform HTTP Client 创建 WeCom 专用 BoundDoer，Allowlist 固定 `qyapi.weixin.qq.com:443`，`AllowRedirects=false`、`Idempotent=false`。因此渠道请求不自动跟随重定向，也不会被通用 HTTP 层自动重放。
- SecretRef Resolver 使用 `env://ENV_KEY`；密钥值只通过 Platform Secret 传入 Adapter，不记录、不写入 Notification 表。
- Worker 启动会幂等发布 3 个基础模板版本，再按有界分页加载数据库内所有模板版本。已有相同 ID/version 但 Digest 不同会拒绝启动。
- 渠道配置版本与模板版本启动加载都有最大历史总量，避免无限扫描；默认总量上限均为 10000。
- 默认调度参数及环境变量定义见 `internal/server/config/notification_workers.go`。默认 Delivery MaxAttempts=3、Deadline=24h、单次尝试超时30s、租约2m。
- Unknown 完成页（包括空尾页）返回空 NextCursor，以便 Worker Facade 清空扫描位置。
- 剩余工作转为：ChannelConfig/Subscription 管理入口、真实 WeCom 发送/查询闭环验收。非空订阅 Filters 目前拒绝，不会默认放行。


### 2026-12-04 Owner 配置管理入口

- Notification Application `ConfigurationAdmin` 管理不可变 ChannelConfig/Subscription 版本；Server 只通过 Notification Bootstrap `NewConfigurationAdmin` 获得窄接口，不直接构造 Notification Storage Repository。
- 渠道发布采用 `expected_current_version`：首次为 0，后续必须与当前最高版本一致；新版本号由 Application 计算。相同版本相同内容允许重放，不同内容或陈旧版本冲突。
- Subscription 创建时 OwnerRef 固定为当前 Owner；修改通过 `expected_current_version` 追加版本，OwnerRef 和 CreatedAt 不可变。读取返回最新版本。
- HTTP 管理路由位于 `/api/v1/owner/notification/`，复用 Owner Session Host/Origin/CSRF 校验；不接受 Authorization Bearer 与 Session Cookie 混用。
- Worker `liveChannelResolver` 在首次需要某个精确 ChannelConfig 版本时从 MySQL 加载并验证 Digest，再解析该版本 SecretRef、构造 Adapter 并注册。新发布配置无需重启 Worker；不会将历史 Delivery 静默切换到最新渠道版本。
- 当前 Subscription Filters 无正式匹配器，非空过滤配置继续 fail closed。


### 2026-12-04 配置管理入口补充验收

- 新增渠道当前版本读取 `GET /api/v1/owner/notification/channels/{channel_ref}`。
- 当前完整管理路由：渠道读取/发布版本；Subscription 创建、按 ID 读取、CAS 追加版本。
- Owner Session 组合根装配 Notification Bootstrap 配置管理入口；Server 不直接依赖 Notification Application/Domain。未装配时仅不注册 Notification 管理路由，不影响其他 Owner Session 功能。
- Worker 的动态渠道解析器同时供 Delivery Preflight 与 Unknown Reconciliation 使用；后者通过精确版本快照和精确 Adapter 查询，不因新版本发布而回退到当前最新配置。
- SHA `c2360f2733590202c7b4993d7b4e80cd0ee9cc66` Required Checks、Go Test Suite、Integration CI 均通过；Notification MariaDB Lifecycle Integration 通过。
