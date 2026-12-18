# Server 模块卡点

- 最后核验：2026-12-01
- 代码基线：`48a2e80adacb276bd312a6c750b3f13a8f36a20a`
- 模块当前状态：[Server 当前任务状态](../../server/当前任务状态和进度.md)
- 模块任务范围：[Server 模块总规划](../../server/模块总任务规划和进度.md)

## 已形成的能力

Server 是 Root 进程入口、唯一 HTTP Router、Application Composition Root 和共享资源生命周期所有者。Data、News、Quant、Researchflow 等模块已进入 Root 组合；Researchflow HTTP API 由 Server 注册。

旧 Analysis 业务 API、Runner、Worker、任务队列和 WebUI 旧 API 调用已退役。保留的 `cmd/analysis-api` 是 Root Server 启动入口。

Server 组合根对领域模块内部包的直接依赖已全部清零（122 → 0）：各模块通过公开 Port/契约包（`app`/`publicdto`/`stageport`/`stagecontract`/`contract` 与模块 `bootstrap`）以 alias 转发暴露类型、常量、错误与配置 DTO，Server 只依赖公开面；7 份 Researchflow WorkflowTemplate 的装配与 fail-closed preflight 已迁入 `researchflow/bootstrap`，迁移前后经字节级等价验证。`scripts/check-module-deps.sh --strict` 已接入 required-checks 作为 CI 门禁，新增跨模块内部依赖会直接失败。详见[模块自包含与组合根依赖收敛计划](./模块自包含与组合根依赖收敛计划.md)。

## 当前卡点


| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 完整报告型 RunResult Projector 尚未生产装配 | Server / Researchflow | 完整报告 Template 明确 Projector，启动时校验并完成真实结果测试 |
| P1 | Research Context 授权与 PIT 时间一致性尚未形成真实 Run 闭环 | Server / Research / Researchflow | CallerRef/Purpose 从可信 Principal 生成，Context/Run system_as_of 对齐 |
| P1 | LLM Provider 尚无真实 Researchflow 生产调用 | Server / LLM / Researchflow | Researchflow Run Stage 实际调用已装配 Provider，并取得真实 Gateway 响应/能力证据 |
| P1 | Notification Delivery Worker 与 Recipient Directory 未完成生产装配 | Server / Notification | 完成领取、Fanout、发送、回执/Unknown 对账、Retry 和 Recovery |
| P2 | 目标部署环境迁移、备份恢复和真实 Provider 出站尚未验收 | Server / 部署 / Data | Migration enabled/disabled 演练、备份恢复、启动/关闭和真实网络探测通过 |
| P2 | WebUI→Server→Researchflow→领域模块→结果回读的真实 E2E 未完成 | 全模块 | 使用真实配置和数据完成端到端请求并保留可追溯证据 |

## 不可突破的规则

- Researchflow 不直接暴露 HTTP API；Server 是唯一外部入口。
- Server 不复制领域规则或绕过领域 Application Port。
- Run 成功不代表 RiskDecision 放行；LLM/评分不得覆盖 Risk Gate。
- 旧 Analysis 业务代码不恢复；部署清理按退役清单独立验收。

## 证据入口

- [Server 当前状态](../../server/当前任务状态和进度.md)
- [Researchflow HTTP API 契约](../../server/contracts/SRV-CTR-001-researchflow-http-api.md)
- [Owner Session HTTP API 契约](../../server/contracts/SRV-CTR-002-owner-session-http-api.md)
- [旧 Analysis 退役执行清单](./旧Analysis退役执行清单.md)

## 最新续审卡点（2026-12-01）

- ARCH-001/002/004/005 的当前源码证据已在跨模块问题台账 §10 和模块自包含计划第二轮续审记录。Server 不应继续保存 News/Quant 具体 Stage 清单、Adapter、Stage Output 解析和身份白名单。
- 后续 Server 侧职责限定为：提供共享基础设施与可信身份材料；调用 Researchflow/News/Quant 的模块能力装配入口；挂载 HTTP 路由；管理进程生命周期；执行跨模块用例编排和公开错误/DTO 投影。
- 不应将 Data→Quant Snapshot/Facts Adapter 机械搬进 Quant 或 Server：Data 负责事实读取与授权，Quant 负责计算和结果；Root 只负责连接两个稳定 Port。
- API-001 已修复并验证：Root 统一挂载 `/api/v1/owner/data/` 到 Data Policy 内部 mux；修复前四条事实策略 GET/POST 路由均由 Root 返回 404，修复后 Root 回归测试确认进入 Owner Session 认证。最终代码 SHA `48a2e80` 的 Required checks、Go test suite、Integration CI 全部通过。
- API-002（2026-12-05）：新增 `GET /api/v1/owner/runtime-config`，只读回显本进程真实装配的 LLM 配置事实与通知渠道最高版本，供 WebUI 证明 `.env` 配置已生效。端点不返回凭据明文；`secret_configured` 只表示 SecretRef 可解析，不表示网关连通或通知已投递。真实环境读取证据待按目标 SHA 补验。
- API-003（2026-12-05）：新增 `POST /api/v1/owner/runtime-config/llm-probe`。Owner Session + CSRF，进程内单飞（并发返回 429），只回显 `pass`/模型身份/稳定 reason/`checked_at`；probe 语义统一到 `internal/server/llmtransport/probe.go`，CLI 复用同一实现。未配置、能力证据过期、装配失败都返回 200 + 稳定 reason，不把未通过写成服务端错误。
- API-004（2026-12-05）：新增 `GET /api/v1/owner/researchflow/templates`，回显本进程真实注册的模板 `ref/version/output_kind`、`complete_report_available` 与稳定 blocker（`researchflow_capacity_not_configured` / `news_feed_sources_not_configured` / `complete_report_projector_unavailable`）。三个 Owner 端点统一复用 `owner_session_guard.go` 的认证与错误映射。
- 以上三项（API-002/003/004）本地验证：`go build ./...`、`go vet ./...`、`go test ./internal/...` 通过；WebUI `npm test` 678/678。当前 SHA 的 CI 记 `not_run`，真实网关自检与完整报告 Run 需在目标环境补验。

## 已解决卡点（2026-12-01）

- **API-001 / Data Policy 两类事实策略路由未挂入 Root Router：已验证。**
  - Root Router 现在统一挂载 `/api/v1/owner/data/`，具体策略路由仍由 Data Policy Handler 内部 mux 管理。
  - Root 回归测试覆盖 SecurityStatusFacts、OrderBookFacts 的 GET/POST；无 Session 请求进入认证并返回 401。
  - 修复前失败证据：`d4e6519` 四条请求均返回 404。
  - 最终代码 SHA：`48a2e80adacb276bd312a6c750b3f13a8f36a20a`；Required checks、Go test suite、Integration CI 全部 success。


## Stage Capability 设计续作（2026-12-01）

- 当前生产源码基线：`48a2e80adacb276bd312a6c750b3f13a8f36a20a`；当前分支 HEAD 已核对为 `de2c82ad3293fc70f61226cdac2d37f89db0a948`。
- Root 当前确实逐个创建/持有 News Feed 与 Quant 四类 Adapter，并逐项拼装 Executor Registration、Provider/Source Inventory 和 Output Registry 集合；Runtime 再按 Quant Stage Code 注入 Principal。ARCH-001/002/005 继续成立。
- Researchflow Bootstrap 已拥有 News/Quant Workflow Template Builder；模板 DAG/Retry/Propagation 规则不迁往 Server。整改点是 Root 不再逐个决定模板启用、集合发布和 Stage 注册。
- Data→Quant Snapshot/Facts Port 及 Root DTO 转换属于合法跨模块连接，不纳入 Adapter 实现泄漏的机械搬迁。
- 本轮形成 B-01 Stage Capability 设计，尚未冻结接口和实施代码。后续按 News、Quant 两组迁移；Root 只提供共享资源与可信身份材料。
- API-001 已验证，不再作为当前卡点；ARCH-001/002/004/005 继续阻塞模块自包含治理。


## Stage Capability 契约首批实现（2026-12-01）

- Researchflow 已在 `stageport` 新增模块级 `ModuleCapabilities` 契约及 Validate；覆盖 Stage Registration、Output Registry Descriptor、Resource Inventory 和 Service Identity Requirement。
- 该契约尚未被 News/Quant Bootstrap 工厂或 Server 消费，ARCH-001/002/005 不关闭。
- Root 后续只提供共享基础设施与可信身份材料；Stage Code 清单、资源 inventory 和身份要求由能力 Owner 声明，Researchflow 负责通用 Dispatcher/Registry/Template Catalog 装配。
- Data→Quant Snapshot/Facts Port 仍由 Root 连接，不做机械迁移。


### 2026-12-01 News Stage Capability 首轮迁移

- Server Execution Composition 已从逐个创建 News Search/Feed Stage 改为调用 News Bootstrap 的 `NewResearchflowCapabilities`。
- News 的 Executor、Feed Adapter 和 Feed Policy 数据由 News 内部封装；Server 消费统一 Registration、Output Descriptor 和 Resource Inventory，并在组合 preflight 后调用 News 能力对象发布策略。
- 旧 `news_search_stage.go` / `news_feed_stage.go` 仍在仓库，尚未清理；相关旧测试也尚未迁移。因此这属于生产装配路径迁移，不代表 Server 对 News 内部实现的静态依赖已完全消除。
- 未运行测试和 CI；ARCH-001/005 继续保持未关闭。

### News Bootstrap 第二轮迁移（2026-12-01）

- Server 生产源码中的 news_search_stage.go、news_feed_stage.go、News Search/Feed Workflow Template 转发文件已删除；Feed ingest ID generator 独立保留。
- 旧的 Server 包 Stage 测试辅助实现目前位于 _test.go，不构成生产依赖，但仍是测试职责迁移债务，后续应迁入 News Bootstrap。
- 不能据此宣称 Server 与 News 的所有内部依赖均已消除；需完成测试迁移、静态依赖检查及完整验证后再评估 ARCH-001/005。

### Quant Stage Capability 迁移准备（2026-12-01）

- Quant Bootstrap 已提供四类 Stage 的模块级能力集合工厂，并在能力声明中统一声明 `quant` Principal 与 `data:read` Scope 要求。
- Server 尚未消费 Quant 能力集合，当前四类 Stage Composition、Executor Registration、Output Registry 和 Stage Code 身份判断仍需迁移。Root 保留 Data→Quant DTO 桥接和可信 Service Credential 到 Principal 的解析是合理边界。
- 下一步移除 Server 四类 Stage 的逐项装配与 `isQuantStageCode` / `requiresQuantServiceIdentity` 白名单；Runtime wrapper 应依据模块声明的 ServiceIdentityRequirement 注入 Principal。

### Quant 能力声明消费路径（2026-12-01 第二轮）

- Server Dispatcher 已从 Quant 模块能力声明获取 Executor，Resource Inventory 从声明获取；Runtime 身份门禁改为通用声明驱动，不再识别 Quant Stage Code 列表。
- Server 仍保留 Data→Quant DTO 转换桥及共享 Result Repository/时钟/ID Generator 注入，这是 Root 的跨模块连接职责。
- 仍存在旧 `newQuantSMA20StageComposition`、`newQuantFactorStageComposition`、`newQuantTrendStageComposition`、`newQuantRiskStageComposition` 调用，导致重复构造未实际执行的 Stage Adapter/Executor。下一步清理这四条生产路径以及 Server Stage Executor wrapper；不能将当前状态标记为 Quant 完成解耦。

### Researchflow 能力投影（2026-12-01 第五轮）

- Server 已改用 Researchflow Bootstrap 的通用模块能力投影构建 News/Quant Output Registries 和 Stage Executor Dispatcher。
- Server 仍持有逐 Stage 模板组合字段（quantStage/quantFactorStage/quantTrendStage/quantRiskStage），并逐个调用模板 Builder；ResourcePolicy Registry/Inventory 聚合仍在 Server。此处仍存在业务 Stage 知识，不能标记 Server 组合根收敛完成。
- 下一步继续把模板集合和 ResourcePolicy 聚合移入 Researchflow Bootstrap，再清理 Server 四类 Stage 模板视图与 wrapper。未运行 Go 验证。

### 2026-12-01 ResourcePolicy 组合归属更新

- `researchflow_execution_composition.go` 不再直接创建 Policy Registry、手动聚合 News/Quant Provider/Source inventories，也不再实现 `configuredResourcePolicyResolver`。
- ResourcePolicy definitions、inventory 合并与 Run snapshot resolver 现由 Researchflow Bootstrap 基于模块声明统一构建。
- Server 暂时仍提取 News Feed Source refs 以判断 Feed 模板是否启用，并仍负责模板逐项构造；这属于下一组模板能力迁移，不标记 ARCH-001 关闭。
- Go 验证尚未执行。

### 2026-12-01 Association 与 ResourcePolicy 责任边界

- Server 不再实现 News Feed Payload 的 Evidence ID 解码，也不再维护 Quant 四类 Stage 的输出 Schema/Validator/ResultID 解码表；分别消费 News/Quant Bootstrap 的权威输出契约与解析函数。
- Server 继续负责跨模块 Run↔Evidence/Result 关联证明和读取编排；关联验证不替代 Owner 授权。Quant GetResult / News GetEvidence 既有授权读取链仍保持原顺序。
- ResourcePolicy Inventory 聚合与 Resolver 已迁入 Researchflow Bootstrap；Server 仍逐项准备模板和决定 Feed 模板启用条件，ARCH-001 尚未关闭。

### 2026-12-01 模板集合与 Quant Stage 生产装配迁移

- Server Execution Composition 已改为调用 Researchflow Bootstrap `BuildModuleWorkflowSet`，不再逐项调用 News/Quant Template Builder，也不再构造 Quant Stage Composition/Registry view。
- 四个 `quant_*_stage.go` 和 `quant_research_template.go` 已迁为 `_test.go` 测试辅助文件，生产 Server 不再包含 Quant Stage Executor wrapper 或模板转发代码。Root 保留 Data→Quant Snapshot/Facts DTO bridge、共享 Result Repository/Clock/ID Generator 和可信身份材料。
- Server 只将 Data 的 DailyBars Provider 清单交给 Quant Bootstrap；支持哪些 Provider 由 Quant 自身判断。
- 剩余：测试辅助与行为测试仍在 Server 包，需要迁回责任模块；Persistence/Bootstrap API 边界、LLM/Report/Research Context/Notification 生产闭环和最终 E2E 仍未完成。ARCH-001 暂不关闭，需等待依赖检查与完整验证。

### 2026-12-01 Researchflow Public DTO 与 Persistence Port

- Server Researchflow HTTP Handler 改用 `publicdto.CreateRunRequest` 转换 Domain command，并通过 `publicdto.RunAggregateFromDomain` 投影 Run/Stage/ResultSummary；本地重复 DTO struct 和映射逻辑已移除。
- Server 不再接收 `*application.GetStageOutputForRunStage` 具体类型；Stage Output 读取改为 Researchflow `StageOutputAssociationReader` Port。
- 结果读取响应仍包含 Quant Result 的受限公开投影；完整 RunResult Report Projector 仍未生产装配。未运行 Go 验证。

### 2026-12-01 Result Association 业务规则迁出

- Server 删除 Result Association 的 Quant Stage 规格表、DTO 解码和逐 Stage ResultID 发现循环；相关规则现由 Quant Application `GetResultsForRun` 与 `ResultAssociationVerifier` 负责。
- Server 保留两个窄适配器，将 Researchflow Run/Stage 和 Stage Output Reader 映射为 Quant Application Port。HTTP 读取顺序固定为 Owner Session → Researchflow GetRun 授权 → Quant GetResultsForRun → Quant GetResult 当前授权/关联复核。
- Stage Output 读取适配会传递 Expected Stage/Output/Quality refs，Researchflow Reader 对持久化值做精确比较。
- Server 关联测试保留为 Root adapter 测试辅助；业务行为测试已新增到 Quant Application。未运行 Go 验证。


## 2026-12-02 Root 组合与 OwnerStore 读取边界续审

- Server Execution Composition 当前从 News/Quant 模块能力声明构建 Researchflow 统一 WorkflowSet、Output Registry、ResourcePolicy 和 Stage Executor Dispatcher；不再逐 Stage 构造 Quant Adapter/Executor，也不逐项调用模板 Builder。
- News Evidence 与 Quant Result 关联的领域解码/契约由 News/Quant 模块提供；Server 仅提供已授权 Run/Stage 适配、跨模块读取 Port 适配和 HTTP 结果投影。
- 修复集成测试错误调用 OwnerStore 的方式：测试专用 Storage Reader 直接检查不可变持久化资源，生产 OwnerStore 不增加底层存储方法。
- Quant 关联适配器通过 `quant/contract` 使用公开错误契约，避免 Server 直接依赖 Quant Application 包。
- 新 SHA `79aa239cf4b736eee06878c944b296edf3a77b2f` 的完整验证仍在运行；ARCH-001/002/004/005 均暂不关闭。


## 2026-12-02 Worker Runtime 组合根边界复审

- `newResearchflowRuntimeComponent` 不再要求 `OwnerStore` 或 NewsCapabilities；Worker 进程不应因为没有 Owner HTTP 用例或 News 模块能力对象而无法创建通用 Runtime。
- News Search MariaDB 集成测试现只向 Runtime 注入 `RuntimeStore`、Clock、IDs、Executor、Output Registry；Owner Run Repository 不再混入 Worker Runtime 构造。
- Server 生产组合继续消费 News/Quant 能力声明和 Researchflow WorkflowSet；测试中的 News/Quant Stage Executor 包装仍需迁回模块测试，保留真实 Root 组合和跨模块 E2E 测试。
- 当前 HEAD `c4e329d86fec655d1283ad4f891e418715088c38` 的 gofmt、模块依赖边界、Go Vet 已通过；全量验证未完成。


### 2026-12-02 Server 模板测试归属迁移完成

- News Search/Feed、Quant SMA20/Factor/Trend/Risk、Quant Research 的 11 个模板规则测试函数已迁入 Researchflow Bootstrap；模板身份常量改由模块公开 Bootstrap API 提供。
- Server 的模板前置别名文件、News 模板测试辅助文件、Quant 模板转发函数/常量和 Quant Research 模板测试辅助文件已清理。全量扫描 Server Bootstrap 33 个生产 Go 文件、52 个测试 Go 文件，未发现旧模板前置别名残留引用。
- Server 保留 Root 能力装配、Dispatcher 路由、Owner 授权顺序、News/Quant Result/Evidence Association 适配以及 MariaDB/Redis 真实跨模块集成测试；不再承担 WorkflowTemplate/Schema/Applicability 规则断言。
- Persistence Facade 已复审：Server 分别消费 OwnerStore、RuntimeStore、OutboxStore、TemplatePublisher、DatabaseClock 和 StageOutputAssociationReader；没有把 Researchflow 私有 persistenceStore 暴露到 Root。
- 代码验收 SHA `5b953dd` 的 13 项 CI 检查已全部通过；ARCH-001/002/004/005 继续保持开放。


## 2026-12-02 Researchflow Bootstrap API 与 Server 测试辅助复审

- 修正第一轮 API 消费者误判：Server Runtime 使用 Bootstrap `StageExecutionRequest/Result`，Server Relay 使用 Bootstrap Outbox API；这些是实际生产依赖。
- Server HTTP 已通过 `publicdto` 投影 JSON，但 GetRun 仍返回 Domain `Run/Stage`，关联适配器仍依赖这些模型；Read DTO 收敛继续归 ARCH-003/006。
- Server Bootstrap 测试目录仍存在 `news_search_stage_helpers_test.go`、`news_feed_stage_helpers_test.go`、`quant_*_stage_helpers_test.go` 等 test-only Stage Composition/Executor 包装。News Search 单测和 MariaDB 集成测试仍调用旧 test-only composition；这不代表生产 Root 仍逐 Stage 装配，但也不能把 Server 测试辅助全部描述为已清零。
- 49 项测试迁移的统计保持有效；下一步逐项审查残留 helper 的调用者，将模块 Stage 行为断言迁回 News/Quant，将真实 Root 装配和跨模块验证保留在 Server。


## 2026-12-02 Server Stage 测试辅助清理

- 已删除旧 News Feed/News Search/Quant Stage Composition/Executor helper 文件；Server 不再保留这些重复模块 Stage 装配代码。
- News Search MariaDB 集成测试改为使用 News Bootstrap Executor、Stage Port 能力声明和 Researchflow Bootstrap WorkflowSet/Dispatcher 构建链。
- News Search 共享 HTTP Client 依赖测试与输出 Registry 精确校验测试已迁至对应模块 Bootstrap；Tavily live tests 所需 Provider inventory helper 单独保留。
- Quant Factor/Risk/Trend 通用 Dispatcher 路由测试迁出 Server，归 Researchflow Execution；Server 保留结果关联适配器和规格表测试。

## 2026-12-02 News Registry 重复测试清理

- 删除 `news_feed_registry_test.go`。其 News/Quant Registry 版本唯一性和 Search/Feed 共用 Registry 版本断言已由 Researchflow Bootstrap 的 WorkflowSet、News Template 和 Quant Combined Registry 测试覆盖。


## 2026-12-02 Researchflow Run HTTP 端点测试（HTTP-TEST-001）

- 已新增正式 `newResearchflowHTTPHandler` + `ServeHTTP` 路由测试，覆盖 Create/Get/Cancel 的 Application Port 调用、成功响应 JSON、空 Stage 数组、显式 null、CreateRun 严格 JSON 解码、关键 Application 错误映射和 Bearer/Session 混用拒绝。
- 已新增 CancelRun 非空 Body 拒绝测试，验证非法请求不会触达 CancelRun Use Case。
- 当前 HTTP 测试使用 Application Use Case Stub 和 `fakeSessionRequestAuthenticator`；它验证真实 Handler/mux 的 HTTP 路由契约，但不代替真实 Session Lifecycle/Cookie/CSRF 的 Root HTTP E2E。Owner Session 的底层认证行为由其专项测试覆盖。
- Server 生产代码不得直接 import `researchflow/application`；Run Command/Result 契约由 Researchflow Bootstrap 暴露，Server 只消费 Bootstrap 稳定接口。
- ARCH-003/006 的 Application/Domain 边界验收保持关闭；HTTP-TEST-001 仍为实施中，待最新代码 SHA 的 Required checks、Go test suite、Integration CI 全部通过后再评估关闭。

## 2026-12-02 Stage Runtime 身份注入与公开契约整改

- Server 不再持有 Application StageExecutor 类型，也不再读取 `request.Stage.Code`。
- Runtime 从组合对象取得模块能力声明，按 `StageCapability.ServiceIdentity` 对公开 `stageport.Executor` 做通用包装；只使用公开 `StageCode`、Principal 和 Scope 契约。
- 装饰器绑定注册 StageCode；请求与注册不一致、身份主体/认证方式不正确或缺少任一声明 Scope 时 fail-closed。
- Researchflow Bootstrap 以 opaque `ModuleStageExecutor` 作为 Runtime Executor 句柄；Server 无法调用内部执行方法或构造内部 Application 请求/结果。
- News Search/Feed 集成测试已改为使用模块能力声明/公开 Stage Port，避免依赖 Server 私有 Dispatcher 字段。
- 代码 SHA `46d32b2ff278918938af60678837f46019fc6c15`；实现已完成，测试/CI 待整体修改完成后集中验收。

## 2026-12-02 Researchflow Bootstrap Owner API 收敛

- Server 不再传入 Application TemplateRegistry/OwnerStore 以构造 OwnerServices；改为传入 opaque Researchflow Persistence。
- Server 只消费 CreateRun/GetRun/CancelRun 最小 UseCase 接口，不接触具体 Application Service 指针。
- 模板发布通过 Persistence.PublishWorkflowSet 完成；Root 不再持有 TemplatePublisher 或 WorkflowTemplate 类型。
- 代码 SHA `d2266d8a74b8a4c555154cfdfaa497bd7d825ab7`；测试/CI 待验收。

## 2026-12-02 Runtime 依赖装配收回 Researchflow Bootstrap

- Server Runtime Composition 不再持有 Researchflow RuntimeStore 或 StageOutputRegistryResolver。
- Server 仅向 Researchflow NewRuntime 传递 opaque Persistence、ModuleWorkflowSet、Clock、IDs 和 opaque ModuleStageExecutor；内部 Store/Output Registry Resolver 由 Researchflow Bootstrap 读取和装配。
- 代码 SHA `023538bbd8247275a8cdc0234d7e0fa2f2ce4bfd`；测试/CI 待验收。

## 2026-12-02 Server 持久化与策略依赖继续收窄

- Server 的 Run Stage Reader 只依赖窄 RunReader，不再持有完整 OwnerStore。
- Server Composition 不再持有 ResourcePolicyResolver/Registry；ResourcePolicyResolver 随 ModuleResourcePolicies/ModuleWorkflowSet 留在 Researchflow Bootstrap 内部。
- 代码 SHA `879dd8406834704327f6412f2836f363a4bdb8a1`；测试/CI 待验收。

### 2026-12-02 Researchflow Outbox 组合边界
- Server Bootstrap 将 `Persistence.OutboxStore()` 传入 Server Relay；Relay 再通过 Bootstrap 暴露的 Application OutboxDispatcher 构造函数负责 Outbox 执行调度。
- 该边界应收回 Researchflow：Server 负责 Notification Publisher 适配和生命周期注册，Researchflow Bootstrap 负责 Outbox Store、Dispatcher、Claim/Retry/Acknowledge。
- 当前仍未整改；nil receiver 测试语法错误已修复，验证待执行。

### 2026-12-02 Outbox 执行实现收回 Researchflow
- Server Bootstrap 将 Researchflow Persistence 传给 Relay 组合，不再调用 `Persistence.OutboxStore()`。
- Researchflow Persistence 内部构建 Application OutboxDispatcher；Server Relay 只依赖稳定 Dispatch Port 与 OutboxMessage DTO。
- Server 仍负责 Notification EventReceiver 适配、Publisher 接入及 Relay 生命周期，不维护 Outbox Claim/Retry/Acknowledge。
- 验证待执行。

### 2026-12-02 Stage Output 公开 DTO 收敛
- Server News/Quant Association Adapter 使用 Researchflow Bootstrap 自有 StageOutputExpectation/Resource/Reader 契约。
- Application 的完整 StageOutputResource 内部元数据与关联读取实现不再暴露给 Server；Root 只读取 Adapter 所需字段。
- 验证待执行。

### 2026-12-02 AUDIT-002 当前 Root 依赖面校正
- Server 不再消费 OutboxStore、Application OutboxDispatcher、Application StageOutput Reader 或 Application Clock/ID/Identity Port；Root 只消费 Bootstrap 稳定 DTO/Port。
- Relay 生命周期仍由 Server 托管；Outbox Claim/Lease/Retry/Acknowledge 与 StageOutput 关联完整性仍由 Researchflow 内部负责。
- 当前代码实现待 Go test/Vet/Race/Required checks/Integration CI 验收。

### 2026-12-02 Notification Envelope 规则去重
- Server Relay 已改用 Notification Domain `EventEnvelope` 和 `CalculatePayloadFingerprint()`；删除 Server 自建 Envelope/FingerprintInput DTO 及重复 JCS 计算。
- 后续继续将 Researchflow Terminal Payload 验证迁回 Researchflow Bootstrap，并明确 Notification 只负责通用 Envelope 接收与投递，不拥有 Researchflow/Quant/Research 的业务 Payload Schema。

### 2026-12-02 Relay 业务规则继续收敛
- Server Relay 不再定义 Researchflow Terminal Payload DTO，也不再实现 Run 终态、终止原因、ResultSummary 引用和时间一致性校验；这些规则由 Researchflow Application 实现，Bootstrap 只负责 DTO 映射。
- Relay 调用 Researchflow Bootstrap ValidateTerminalOutboxMessage；通用 Envelope/Fingerprint 由 Notification Domain 提供。
- Notification Registry 的跨模块 Payload Schema 所有权仍待整改。
