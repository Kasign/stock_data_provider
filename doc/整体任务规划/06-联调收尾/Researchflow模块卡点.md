# Researchflow 模块卡点

- 最后核验：2026-12-11
- 代码基线：`90a1699ac89e7b3bc4ec232c315f8eab0723c138`
- 模块当前状态：[Researchflow 当前任务状态](../../researchflow/当前任务状态和进度.md)
- 模块任务范围：[Researchflow 模块总规划](../../researchflow/模块总任务规划和进度.md)

## 2026-12-11 完整报告 News PIT 缺失处理

- **状态：实施中；针对性测试已补充，CI 待当前修复 SHA 验证。**
- News Feed Stage 在 Run 创建后执行，Run `system_as_of` 已固定。该 Stage 本轮新采集的 News Observation 晚于 cutoff，不能作为该 Run 的 PIT Evidence。
- Researchflow/Server 报告物化只将 `news.evidence.pit_not_found` 作为可选 News 缺失处理，跳过该条并传递 `news_evidence_not_pit_visible` 降级原因；其他错误仍失败。News 模块原有 PIT 规则不变。
- 保留可见 News、Quant 和 Risk 的真实结果；不伪造时间、不放宽 PIT。完整报告应按既定规则降级生成。

## 已形成的代码能力

Researchflow 已具备 Run/Stage/Attempt 状态机、Worker、Scheduler、Lease/Fencing、Retry/Cancel/Deadline/Recovery、Stage Output Registry、News/Quant Stage 装配。RiskDecision 独立入参和平行校验器已删除，Composer 只从 Quant risk Envelope 投影；RunResult 再次验证 Quant Envelope 并核对投影视图。Server 注册对外 HTTP API；Researchflow 不直接暴露 HTTP 服务。

7 份 WorkflowTemplate（News Search/Feed、Quant SMA20/Factor/Trend/Risk、Quant Research）的构建与 fail-closed preflight 已归本模块 `researchflow/bootstrap` 所有，Server 只保留薄转发；迁移前后经字节级等价验证（reflect.DeepEqual + JSON 字节比对）确认功能不变。`researchflow/bootstrap/api.go` 以 alias 暴露端口类型、错误哨兵、domain DTO 与 Stage Port 适配入口，Server 不再 import 本模块内部包。跨模块依赖严格门禁已生效，详见[模块自包含与组合根依赖收敛计划](./模块自包含与组合根依赖收敛计划.md)。

## 当前卡点

- 当前基线 `83e551d` 的 Required checks、Go test suite、Integration CI 均 success（`47776107371` / `47776107385` / `47776107415`）。该结果仅代表自动化验收通过，完整报告 L3 仍未执行。

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 完整报告真实 Run 尚未通过 | Researchflow / Server / Data / Quant | Projector 已生产装配；仍需目标环境启用 Tushare、准备盘口/涨跌停池 PIT 数据，完成真实 Run、完整 RunResult 生成与授权回读 |
| P1 | Risk 交易状态事实依赖未完成生产配置 | Data / Server | Run 创建前已接入交易状态预采集与历史 PIT 复用；部署环境需启用 Tushare 的 stock_basic、trading_calendar、security_trading_status 并配置 Token |
| P1 | Research Context 的可信授权和 PIT 消费需以真实 Run 验证 | Research / Researchflow / Server | CallerRef/Purpose 来自可信身份；Context.SystemAsOf 与 Run.SystemAsOf 一致，并保留可追溯证据 |
| P1 | Worker 状态迁移、Storage CAS、Attempt fencing 和终态提交仍需持续审查 | Researchflow / Platform | 对关键竞争路径执行 MariaDB 并发/恢复测试，不修改已验证原子边界 |
| P2 | 真实 LLM Provider 生产调用尚未验收 | LLM / Researchflow / Server | 若启用 LLM，取得真实 Provider/Gateway 响应与能力证据；无 LLM 路径仍须独立通过 |
| P2 | 完整真实 Run E2E 未完成 | 全模块 | Data/News 输入、Quant/Research 消费、Result 持久化、Projector 生成及 WebUI 授权回读在目标环境验证 |

## 不可突破的规则

- Run 成功、RiskDecision allow 和完整报告生成是不同语义。
- 没有 Projector 时不得伪造完整报告。
- 不创建无真实 Provider/Schema/消费者的占位 Stage。
- Run 的 system_as_of 不得被下游刷新。

## 证据入口

- [Researchflow 模块设计](../../researchflow/01-研究流程与状态机设计.md)
- [FLOW-005 Context Assembly](../../researchflow/05-FLOW-005上下文装配实施说明.md)
- [FLOW-006 Result Validation](../../researchflow/06-FLOW-006结果综合与校验实施说明.md)
- [Researchflow 任务历史](../../researchflow/任务历史/)
- [Server Researchflow HTTP API 契约](../../server/contracts/SRV-CTR-001-researchflow-http-api.md)


## Template 所有权整改进度

- Researchflow Bootstrap 已拥有 News Search/Feed、Quant SMA20/Factor/Trend/Risk、Quant Research 的 WorkflowTemplate builder、Schema/Applicability preflight、Retry/Propagation 和 Output Registry 绑定。
- Server Execution Composition 消费 Researchflow 的统一 WorkflowSet、Output Registry Set 和 ResourcePolicy Resolver；Server 不再逐个构造模板规则。
- 2026-12-02 已将 Server 中 11 个模板规则测试函数迁入本模块，保留 News Search/Feed、Quant 单 Stage 和 Quant Research 的独立断言；增加 WorkflowSet 级组合契约测试。
- Server 的模板前置别名文件、News 模板测试辅助文件、Quant 模板转发函数/常量和 Quant Research 模板测试辅助文件已删除。Server 只保留 Root 组合、授权顺序、跨模块关联和真实集成测试。
- 模块测试归属迁移已完成；本轮最新 SHA 的 CI 尚未全部结束，不提前标记验收通过。

### ResourcePolicy inventory 聚合迁移

- Researchflow Bootstrap 新增模块 ResourcePolicy 投影入口，聚合并校验模块声明的 Provider Code、Source/Endpoint refs，创建唯一 Registry/Resolver。
- Server 的手工 inventory map 与 `configuredResourcePolicyResolver` 已删除；Run ResourcePolicy snapshot 仍由原有 Registry 规则生成，未放宽空资源、未声明 Policy 或无效引用的 fail-closed 行为。
- 模板集合仍由 Server 逐项调用 Builder；后续继续迁移。
- 本轮 Go 验证尚未运行。

### 2026-12-01 ResourcePolicy 与 Association 迁移

- ResourcePolicy Registry/Resolver 现由 Researchflow Bootstrap 基于模块 ResourceInventory 统一构建，Server 手工 inventory map 与 Resolver 实现已移除。
- News/Quant Stage Output Association 的领域解码分别迁回 News/Quant Bootstrap；Researchflow 仍负责 Output 持久化、校验和读取 Port，Server 负责 Run 关联编排与 Owner 授权顺序。
- 模板集合已由 Researchflow Bootstrap 统一构建/发布；PersistenceStore 仅作为内部私有组合接口，Root 通过窄能力视图访问；StageOutputReader 返回 StageOutputAssociationReader Port。ARCH-001/004/003 仍按各自证据单独审查，不因这几项完成而关闭。

### 2026-12-01 ModuleWorkflowSet 统一模板装配

- 新增 `BuildModuleWorkflowSet`：Researchflow Bootstrap 统一消费模块能力声明，构建 News Search/Feed、Quant 四类单 Stage 与 Quant Research 模板，并构建相应 Output Registry Set。
- 模板 Schema/Applicability preflight、Feed 启用条件、Quant 单 Stage Registry 绑定及 Quant Research 合并 Registry 版本归 Researchflow Bootstrap；Server 不再逐 Stage 装配。
- `BuildModuleResourcePolicies` 与 `BuildModuleWorkflowSet` 由同一组模块声明驱动，避免资源 inventory 和模板启用条件两套清单漂移。
- 新增测试覆盖七份模板、Registry 版本集合和未配置 Feed/Quant 的省略行为；未运行 Go 验证。
- Persistence Facade 与 StageOutputReader 类型泄漏已复审修正；公开 API alias 面、完整报告 Projector 仍是独立待办。

### 2026-12-01 Persistence 与 Public DTO 边界调整

- 新增 `application.StageOutputAssociationReader` 读取 Port，Bootstrap `Persistence.StageOutputReader()` 返回 Port，不再泄漏 `*GetStageOutputForRunStage` 具体 Application Use Case。
- `publicdto` 新增 Run Aggregate 投影和 CreateRunRequest 输入 DTO；Server HTTP 不再自建 Run/Stage/ResultSummary DTO 或直接反序列化 Domain command。
- `persistenceStore` 是 Researchflow Bootstrap 内部私有组合接口；Root 通过 Persistence 独立访问器获得各消费者能力视图，无需按单方法拆分。
- 完整 Report Projector、Research Context、LLM 真实消费者、Notification Worker、完整 E2E 仍未完成。

### 2026-12-01 Stage Output 关联读取 Port 加强

- `StageOutputAssociationReader` 继续作为 Researchflow Application Port；新增可选的 ExpectedStageRef、ExpectedOutputRef、ExpectedQualitySummaryRef 三重 pinning。
- 当调用方提供期望引用时，Reader 必须与当前 Run 持久化 Stage 的三项引用完全一致，否则返回 integrity failure，不访问资源存储。
- Quant Result Association 使用此能力防止 Owner GetRun 与 Stage Output 读取之间的引用漂移；News Evidence 读取仍使用相同 Port 的基础契约。
- 新增精确引用测试，未执行验证。


## 2026-12-02 Stage Output 与模板集合边界核验

- Researchflow `OwnerStore` 保持最小授权存储视图，不包含底层 `GetStageOutputResource`；`Persistence.StageOutputReader()` 继续返回经 Run/Stage/Attempt/Output 引用验证的 `StageOutputAssociationReader`。
- Server 集成测试需要断言原始不可变资源元数据时，改为在测试中独立构造 Researchflow Storage Reader；该测试辅助不进入生产 Composition，也不扩大 OwnerStore。
- `BuildModuleWorkflowSet`、`BuildModuleOutputRegistries`、`BuildModuleResourcePolicies` 已存在于 Researchflow Bootstrap，Server Execution Composition 已消费统一集合。旧文档中“模板集合仍未迁入”的记录已过时。
- Persistence Facade 窄能力视图复审已完成；完整报告 Projector、Worker 并发/恢复审计和完整生产 E2E 仍未完成。


## 2026-12-02 Runtime 与 Persistence 读取边界复审

- OwnerStore 不包含底层 Stage Output Resource Reader；Production Association 继续走 `StageOutputAssociationReader`，集成测试原始资源检查由独立测试 Storage Reader 完成。
- Worker Runtime 不要求 OwnerStore 或 NewsCapabilities；仅要求 RuntimeStore、Clock、IDs、Executor、Output Registry 与容量。Server 测试现以仅提供 RuntimeStore 的组合验证此边界。
- `BuildModuleResourcePolicies`、`BuildModuleOutputRegistries`、`BuildModuleWorkflowSet` 已由 Server 生产组合消费；模板集合迁移不再列为未实现。Persistence Store Facade 已复审通过；完整报告 Projector、Research Context、LLM/Notification 生产调用与完整 E2E 仍未完成。


### 2026-12-02 Researchflow 测试职责复核结果

- News/Quant Stage Executor 行为测试已分别迁回业务模块 Bootstrap。
- News/Quant/Quant Research WorkflowTemplate 规则测试已迁入 Researchflow Bootstrap，Server 不再保留模板 builder 转发、模板身份别名或模板规则测试辅助层。
- Server 仍保留真实 Root 能力组合、Dispatcher 路由、授权顺序、跨模块 Result/Evidence Association 和 MariaDB/Redis 集成测试；这些测试验证的是组合根和跨模块行为，不应迁入单一业务模块。
- Persistence Facade 已复审：`persistenceStore` 是 Bootstrap 内部私有接口；Root 只分别获得 RuntimeStore、OwnerStore、OutboxStore、TemplatePublisher、DatabaseClock、StageOutputAssociationReader。AttemptReader 留在内部，不需要再按单方法拆分。
- 仍未完成：完整 Report Projector、Research Context、LLM/Notification 真实生产消费者、Worker 并发/恢复深度审计和完整生产 E2E。


### 2026-12-02 Bootstrap API 第二轮消费者复审

- Server Runtime 和 Server Relay 对 Researchflow Bootstrap 的真实消费者已补入 AUDIT-002 矩阵；第一轮关于 StageExecutionRequest/Result 未被生产使用的判断已纠正。
- Server HTTP 使用 publicdto 投影 JSON，但 Application GetRun 仍返回 Domain Run/Stage；稳定 Application Read DTO 尚未完成，ARCH-003/006 继续开放。
- Server 测试目录仍有 test-only News/Quant Stage Composition/Executor helper；模块侧 49 项测试迁移不等于这些辅助层已全部迁走。后续按调用者逐项迁移，不删除覆盖。


### 2026-12-02 Server 残留 Stage 测试辅助迁移

- Server 已删除 News/Quant test-only Stage Composition/Executor helper。News Search 的 shared HTTP Client 依赖测试归 News Bootstrap；News Search 输出 Registry 精确校验测试归 Researchflow Bootstrap。
- News Search MariaDB Runtime 集成测试现通过 News Bootstrap Executor + Stage Port 能力声明 + Researchflow Bootstrap WorkflowSet/Dispatcher 构建，不再测试 Server 私有 Stage 组合。
- Quant 通用 Dispatcher 路由测试已归 Researchflow Execution；Server 仅保留跨模块 Result Association 断言。


## ARCH-003/006 Application Read Model 最终验收（2026-12-02）

- Application CreateRunCommand 是唯一公开创建命令；Domain 转换为私有 `createRunDomain`。Create/Get/Cancel 跨层结果使用 Application Run/Stage/ResultSummary Snapshot。
- Storage 内部映射 Domain→Application Read Model；Scheduler、StageOutput Reader、GetRunResult 使用不向 Server 暴露的 DomainRunReader。
- Server HTTP Handler、Quant Result Association、News Evidence Association 使用 Application Read Model；Bootstrap Domain Run/Stage/Status/ResultSummary/CreateRunCommand alias 已删除。
- publicdto Domain Run/Stage/ResultSummary 投影函数已删除；Run 聚合 DTO 只从 Application Read Model 生成。
- 冻结 Golden JSON、显式 null/空数组/UTC/集合隔离、HTTP 错误映射和 Server 集成测试均已覆盖。
- 最终代码 SHA：`b8e6175de373154b5065f5d7b14351f08e905f87`；Required checks、Go test suite、Integration CI 全部 success。
- **ARCH-003/006 已关闭。** AUDIT-002 仍开放，继续审查 StageOutputRegistry 和其他 Bootstrap 导出项。

## 2026-12-02 Stage Execution Port Domain 边界整改

- Researchflow Bootstrap 已移除 Application StageExecutor、StageExecutionRequest、StageExecutionResult 的公开 alias。
- Runtime 的 Executor 输入改为 opaque `*ModuleStageExecutor`；内部 Application Dispatcher 和 Domain 请求/结果不再通过 Bootstrap RuntimeDependencies 暴露给 Server。
- `BuildModuleStageExecutorDispatcher` 在 Researchflow Bootstrap 内部完成公开 Stage Port 到 Application Dispatcher 的适配；Researchflow 仍拥有 Domain 状态机与执行结果映射。
- 对应测试已调整为从 Bootstrap 包内部验证 Dispatcher；Server 不再调用或实现 Application StageExecutor。
- 仍需继续复审 StageOutputRegistryResolver、Owner Services、Outbox 等其他 Bootstrap 导出项；本项代码 SHA `46d32b2ff278918938af60678837f46019fc6c15`，实现已完成，测试/CI 待执行。

## 2026-12-02 Owner Services 与模板发布 API 收敛

- OwnerServices 返回 CreateRun/GetRun/CancelRun 最小 UseCase 接口，不再向 Server 暴露具体 Application Service 指针。
- OwnerServicesDependencies 通过 opaque Persistence 取得内部 TemplateRegistry 与 OwnerStore。
- TemplatePublisher 已变为 Bootstrap 私有接口；Server 通过 Persistence.PublishWorkflowSet 发布 Researchflow 自有 WorkflowSet，不接触 WorkflowTemplate 类型。
- 后续仍需审查 StageOutputRegistryResolver、RuntimeStore、OutboxStore 等公开 API；代码 SHA `d2266d8a74b8a4c555154cfdfaa497bd7d825ab7`，测试/CI 待验收。

## 2026-12-02 Runtime Persistence 与 Output Registry 边界收敛

- RuntimeDependencies 已改为接收 opaque Persistence/ModuleWorkflowSet；内部 runtimeStore 与 StageOutputRegistryResolver 不再由 Server 组装或持有。
- Researchflow Bootstrap 内部完成 Runtime Store、Output Registry Resolver 到 Worker/Scheduler/Scanner/Finalizer 的装配。
- 删除 RuntimeStore()、OutputRegistries() 两个跨边界方法和 StageOutputRegistryResolver 公共 alias。
- 仍需继续审查 OwnerStore、StageOutputReader、OutboxStore 等剩余公开持久化视图；代码 SHA `023538bbd8247275a8cdc0234d7e0fa2f2ce4bfd`，测试/CI 待验收。

## 2026-12-02 OwnerStore 与 ResourcePolicy Resolver 收敛

- OwnerStore 已改为 Bootstrap 私有接口；Server 只通过 Persistence.RunReader() 读取 Run Snapshot。
- ResourcePolicy Registry/Resolver 已收回 Researchflow Bootstrap；ModuleWorkflowSet 私有持有 Resolver，OwnerServices 从 WorkflowSet 内部取得策略能力。
- Bootstrap API 不再导出 ResourcePolicyResolver alias；代码 SHA `879dd8406834704327f6412f2836f363a4bdb8a1`，测试/CI 待验收。

### 2026-12-02 Outbox API 复核
- `Persistence.OutboxStore()` 与 Bootstrap `Outbox*` aliases 仍让 Server Relay 直接创建/持有 Application Dispatcher。
- Outbox Claim、Lease、Retry、Acknowledge 属于 Researchflow 执行管理；后续应收回 Researchflow Bootstrap，Server 只负责接入 Notification EventReceiver 与托管 Relay 生命周期。
- nil receiver 测试语法错误已修复，Go test/CI 未运行。

### 2026-12-02 Outbox Dispatcher 所有权收敛
- Application OutboxStore/OutboxDispatcher 已收回 Researchflow Bootstrap 内部；Persistence 不再暴露 OutboxStore accessor。
- `Persistence.NewOutboxDispatcher` 负责将内部 Store、Application Dispatcher 与稳定 Publisher DTO 连接起来。
- Server 只消费 `OutboxDispatchPort` 并管理 Relay 生命周期；Outbox Claim、Lease、Retry、Acknowledge 不再由 Server 组合。
- MariaDB 集成测试改为通过 Researchflow Persistence 构建 Dispatcher；Go test/CI 待执行。

### 2026-12-02 Stage Output Reader API 收敛
- StageOutput Reader 的公开 DTO/Port 已迁入 Researchflow Bootstrap；Server 不再通过 alias 依赖 Application StageOutputExpectation/Resource/AssociationReader。
- Application 内部继续负责 Run/Stage/Attempt、Payload/Quality Schema 和引用 pinning；Bootstrap 只做 DTO 映射，不复制业务校验规则。
- 代码实现已提交待验收。

### 2026-12-02 Bootstrap 基础 Port 收敛
- OwnerServicesDependencies 的 Identity/Clock/IDs 改用 Researchflow Bootstrap 自有 Port；Persistence.RunReader/DatabaseClock 也返回 Bootstrap Port。
- API 删除未使用的具体 Application Service alias；稳定 Run/Stage/ResultSummary DTO alias 暂保留。
- 该改动只收窄接口定义位置，不改变认证、数据库时钟、ID 生成和 Run 读取行为。

### 2026-12-02 RuntimeDependencies Application Port 泄漏修正
- RuntimeDependencies 不再在公开字段签名中使用 Application DatabaseClock/IDGenerator；改用 Researchflow Bootstrap 自有 Port。
- Runtime 内部调用 Application Worker/Scheduler 时进行结构接口传递，不将 Application Port 类型暴露给 Server。

### 2026-12-02 AUDIT-002 当前公开面复核校正
- OutboxStore/Dispatcher、StageOutputReader、OwnerStore、ResourcePolicyResolver、RuntimeStore 和 Application 基础 Port 均已收回 Researchflow Bootstrap 内部或改为 Bootstrap 自有契约。
- Bootstrap 对外保留 Run 用例 DTO 和错误契约；下一轮继续核对这些 DTO 的真实消费者，以及模板 builder/Schema/Applicability helper 的导出范围。
- 当前所有新改动均未执行 Go test/Vet/Race/CI，状态为待验收。

### 2026-12-02 Terminal Outbox Payload 规则归还 Researchflow
- Researchflow Application 新增 ValidateTerminalOutboxMessage，拥有终态事件字段、Run/Outbox 身份绑定、终态状态、取消/Deadline 原因、SummaryRef 和时间一致性校验；Bootstrap 只提供稳定 DTO 映射。
- Server Relay 只消费已验证 Payload，并使用 Notification Domain EventEnvelope 生成通用事件封套。
- Notification Payload Schema Registry 所有权仍待调整。

### 2026-12-02 Terminal Payload 校验归属层级
- TerminalOutboxPayload 规则实现位于 Researchflow Application；Bootstrap 的 ValidateTerminalOutboxMessage 只做跨模块 DTO 映射。
- Application 测试覆盖终态状态、身份绑定、SummaryRef、终止原因、时间关系、原始 Payload Fingerprint、未知字段与篡改。

### 2026-12-06 quant.research 模板定义变更未升版本导致启动发布冲突
- 现场：服务启动在 Migration 完成后立即退出，`publish Researchflow workflow template "quant.research": ... version is immutable: quant.research@1.0.0`。
- 根因：`68edf53fb` 把四个 Stage 的 `on_blocked` 由 `fail` 改为 `partial`。`template.Fingerprint` 序列化全部执行语义字段，定义变了但 `quantResearchWorkflowTemplateVersion` 仍是 `1.0.0`；`MySQLTemplateRegistry.Publish` 是 insert-only，同 Ref+Version 不同 fingerprint 返回 `ErrWorkflowTemplateConflict`，启动装配 fail-closed。
- 修复：版本升至 `2.0.0`（Run 终态集合新增 partial，属消费方可见的不兼容变更，升主版本）；前端 `QUANT_RESEARCH_TEMPLATE.version` 与注释、Go/前端测试、SRV-CTR-001、部署预采集清单、组合根收敛计划同步到 2.0.0。`report.research` 仍 fail-closed，不跟随。
- 防复发：新增 `TestQuantResearchTemplateFingerprintBindsToItsVersion`，把 `quant.research@2.0.0` 的定义指纹冻结在测试里。改模板定义未升版本、或只升版本未更新指纹都会失败；CI 的干净库首次插入必成功，捕捉不到此类冲突，必须靠该测试。
- 当时运维口径：保留 `quant.research@1.0.0` 旧行、发布 2.0.0。该建议仅适用于当时需要保留历史 Run 的阶段，现已被 2026-12-09 的正式基线重置决议取代。\n- **当前口径（2026-12-09）：** 不兼容旧模板/旧 Run；部署前按[模板版本基线重置](../../../researchflow/模板版本基线重置.md)清理 Researchflow 业务数据表，再以 `quant.research@1.0.0`、`report.research@1.0.0` 作为唯一正式模板基线。保留 Migration 记录与 `researchflow_capacity_guard` 单例行，不清空其他模块数据。
- 验证：`gofmt` 干净、`go build ./...`、`go vet ./...`、`go test ./internal/...` 全绿；`npm test` 693/693、`npm run check` 通过；门禁 `--strict` 违规 0；变异（把 `on_blocked` 改回 fail 而不升版本）令指纹测试先红后绿。
- CI 证据：`74a0a84e6` 的 Required checks / WebUI checks / Go test suite 通过，Integration CI 因集成测试仍用 1.0.0 失败；`6cdb95b14` 补齐跨行写法的 `TemplateVersion` 后 Required checks / Go test suite / Integration CI 全 success。browser smoke 未在该 SHA 触发（无 Web 改动）。
