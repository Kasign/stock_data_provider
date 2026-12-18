# RepairAll 项目整体任务进度

- 仓库：`Kasign/stock_data_provider`
- 分支：`repair_all`
- 用途：个人 A 股研究工具，按根目录 `AGENTS.md` 执行。
- 本文是当前项目整体进度入口；模块细节以各模块当前状态文档为补充。

## 2026-12-18 最新核验结论

- **当前代码验证基线**：分支 `repair_all`，提交 `bfa09671344fd5db3f5c96bb47be560584f87078`。本节记录的 CI 均针对该代码提交；后续仅文档更新不改变代码验证基线。
- **自动化状态**：
  - Required Checks：Run `50211019394` completed/success。
  - Go Test Suite：Run `50211019457` completed/success，包含根模块和 Market Data 的 gofmt、Go Test、Race、Vet，以及其他模块测试。
  - Quant Module Validation：Run `50211019473` completed/success，包含 Quant 单元、MariaDB、不可变结果、Manifest Fuzz、Race、Vet。
  - Integration CI：Run `50211019412` completed/success，包含 Data PIT fallback、Quant 结果/授权审计持久化、News/Research/Researchflow 跨模块、Worker Bootstrap、quant.research MariaDB/Redis L3、WebUI、Compose 和 Docker 构建。
  - 以上只代表 CI 自动化范围通过，不代表真实 Tushare Provider、NAS 部署或真实历史 Run 已验收。
- **本轮 PIT 审计修复**：
  1. DailyBars PIT 仅按来源业务时间 `ProviderTime` 判断历史准入，不再要求 `FetchedAt`、`NormalizedAt`、`SystemObservedAt` 非空；MariaDB 回归覆盖晚采集和本地审计字段缺失。
  2. Fundamentals 将采集入口严格校验与 PIT 历史读取校验分离；PIT 不再要求快照 `FetchedAt`，也不使用分区采集/观察时间作为准入条件。Fundamentals MariaDB PIT 集成通过。
  3. Adjustment Factors 的 PIT 重建仅以来源 `AvailableAt` 决定历史可用性；本地审计字段缺失时保留 nil，不拒绝因子或解引用空指针。
  4. Valuations 将采集入口严格校验与 PIT 校验分离；快照级和单项 `FetchedAt` 不再作为历史准入条件，来源 `ProviderTimestamp` / `ProviderReportDate` 仍严格校验。
  5. Security Trading Status 将采集入口严格校验与 PIT 校验分离；PIT 按来源 `AvailableAt` 判断，缺少本地 `FetchedAt` 不会隐藏来源时间未知的修订。
  6. Quant 日线授权 Payload 升级为 1.4.0；`ProviderTime` 是必需来源业务时间，`FetchedAt`、`NormalizedAt`、`RecordedAt`、`SystemObservedAt` 均作为可选审计字段保留。Data App DTO → Server Adapter → Quant DTO 的传递已补齐。
  7. Quant 在消费授权快照时逐条验证 `ProviderTime <= SystemAsOf`；审计字段晚于 cutoff 或缺失不影响来源时间已证明的历史数据。对应 Builder、Schema、Adapter、Stage 回归及 Quant Fuzz/Race/Vet 全部通过。
- **Tushare 三大报表状态**：当前代码已有三张报表多版本 Provider，遍历 report_type 1–12，保留来源日期、版本身份、内容指纹、请求字段原始 JSON 和映射指标；复用 `market_data_fundamental_versions.metadata` 追加持久化，历史读取合并已观察版本后按来源公告日期做 PIT。自动化测试和 MariaDB 历史回读通过；真实 Token、接口权限、实际 report_type=4/9 返回语义尚未验证。
- **Risk 事实链路复核**：交易状态、盘口快照、涨跌停池均按来源业务时间与 Run cutoff 判断；没有把本地采集/入库时间当作来源可用时间，也没有发现用当前实时数据替代历史事实的回退。缺少/超时/未知事实仍保留明确 unavailable/reject/unknown 语义。
- **Researchflow 最终报告复核**：
  - 失败、阻断、超时、取消或排除的 Quant Stage 结果不会被当作权威结果；对应缺失输出在 Quant Steps 中标记 unavailable。
  - Stage 标记成功/降级但缺少对应结果 Envelope 时，完整报告 fail-closed。
  - News Evidence 缺失时保留 unavailable/degraded 说明，不合成新闻事实；缺少授权摘录时不创建 metadata-only Claim。
  - Risk 是完整报告的必需输入；Risk reject/unknown 不可被正向指标或 LLM 覆盖，只有 Risk pass 且数据完整才可能 actionable。
  - LLM 未配置或失败不会阻断确定性报告，也不能改变规则结论。
  - 完整报告不可用时 Finalizer 不写 `result_ref`，Run 从 succeeded 降为 partial，summary 标记 degraded，actionability 设为 blocked。
- **News 当前边界**：CNINFO 公告披露日不能证明当前正文/附件版本首次公开时间；CNINFO 生产资格继续默认不通过版本绑定门禁。合成正向 fixture 只验证下游链路，不代表 CNINFO 真实来源通过。
- **研究时间规则**：目标研究日为 2026-12-11 收盘后，`system_as_of` 固定北京时间 `2026-12-11 23:59:59`。12 月 12 日及以后产生或公开的信息不得进入该研究；12 月 16 日采集的历史数据只有在来源业务时间能够证明不晚于 cutoff 时才可使用。FetchedAt、NormalizedAt、SystemObservedAt、RecordedAt 只保留审计，不得替代来源业务时间。
- **部署与真实验收状态**：尚未证明最新代码已部署到 NAS；尚未使用真实 Tushare Token 验收三大报表，也尚未完成 2026-12-11 真实历史 Run 的正向 News Evidence、Research、Finalizer、Report、LLM 和 WebUI 回读闭环。
- **执行原则**：CI 全部通过后才进入真实 Token 和部署验收；用户下次部署前会清空数据库，按当前模型重建。自动化通过不等于真实部署、真实 Provider 或真实 Run 验收通过。

### 下一步执行顺序

1. 使用真实 Tushare Token 核验三个报表接口权限、report_type 1–12 实际响应、字段/单位/报告期及 report_type=4/9 语义；fixture 不替代源端验证。
2. 用户清空数据库后部署已通过 CI 的代码，核对 Migration、服务启动、Data/News/Researchflow 装配和授权读取。
3. 按 `2026-12-11 23:59:59 +08:00` 创建真实历史 Run，核对每个 Provider 的来源业务时间、版本身份、证据内容和 unavailable 原因。
4. 验收正向 News Evidence → Research Context/Claim → Quant/Risk → Finalizer → Report → LLM → WebUI 回读；LLM 只能解释，不能覆盖事实和 Risk。
5. 只有真实 Run 与报告持久化回读通过后，才将整体状态标记为可用。

## 2026-12-15 当前核验结论

- **当前代码基线**：分支 `repair_all`，核验起点 HEAD `f613789cb5e514d4cec08e44f9b67a7216a57099`；本轮修复提交后以新提交 SHA 为准。
- **最近自动化基线**：HEAD `f613789cb5e514d4cec08e44f9b67a7216a57099` 的 Required Checks、Go Test Suite、Integration CI 均 completed/success。该结果只覆盖自动化测试和构建，不代表目标 NAS 部署或真实 Run 已验收。
- **Researchflow 参数 Schema**：9 份当前参数 Schema 已统一由 `internal/researchflow/bootstrap/schema/*.schema.json` 作为运行时嵌入源；`doc/researchflow/schema/` 是生成文档副本，并由测试校验字节一致。此结论只针对这 9 份 Researchflow 参数 Schema，不代表全仓所有 Schema 已统一。
- **News Search 取消处理**：复核发现请求取消与最后一个 Provider 结果同时就绪时，select 可能先消费结果并漏传取消状态。本轮修复为结果收齐后仍检查 `ctx.Err()`，并增加重复回归测试。
- **RiskDecision 边界**：Quant RiskDecision 仍是风险结论唯一来源，不允许 score/LLM 覆盖。当前 `report.research` 未启用 Run 级 `hard_risk` gate；因此不能把“风险结论不可覆盖”描述成“Risk reject 必然阻止 Run/报告成功”。
- **真实验收缺口**：正向 News Evidence → Research Context/Claim → Quant/Risk → Finalizer → Report → WebUI 回读的真实部署闭环仍未证明。无新闻降级报告 L3 和 CI 通过不能替代该验收。
- **文档口径**：下方较早日期和旧 SHA 的记录保留为历史记录；与本节冲突时，以本节及各模块最新状态入口为准。


## 2026-12-14 跨模块续修进展

- **WebUI 分析入口**：股票详情页直接发起分析时，先等待研究页的默认交易日读取完成再提交；保留用户已选的历史分析日期，不把交易日写死。浏览器验收覆盖了股票详情研究入口。
- **Run / Stage 展示**：Run 汇总不再根据多个 Stage reason code 拼接不存在的错误详情；失败原因仍由真实 Stage 及其 reason code 展示。失败 Run 的浏览器夹具同步为终态 Stage，避免 Run 已终态但 Stage 仍 pending 的矛盾数据。
- **选股页**：修复本地筛选结果缺少格式化函数依赖的问题；批量加入自选所需的自选股渲染能力通过组合根注入，不再跨模块裸引用。快照失效和批量添加失败均提供具体原因。
- **浏览器验收**：修复测试中的旧分区导航和股票资料入口路径。当前 Chromium smoke 已通过 Run Flow、股票研究、数据质量、选股交互、行情分页生命周期及跨标签页验收。
- **自动化基线**：HEAD `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859` 的 WebUI checks、WebUI browser smoke、Integration CI、Required checks 均 completed/success；包含 gofmt、go vet、Go tests、News/Research/Researchflow 跨模块测试、Worker Bootstrap MariaDB/Redis 集成、Quant/Research L3 集成及 WebUI 构建。
- **报告边界**：真实 MariaDB/Redis 的 `report.research` 无新闻降级报告已验证 Stage 输出、Report Projector、持久化和授权读回；它只证明无目标新闻时不伪造 Evidence 并明确降级。正向 News Evidence 被完整报告 Run 消费的真库闭环仍未验收。
- **未完成验收**：尚未将当前 HEAD 部署到目标 NAS，尚未用真实 Provider 执行新的完整股票 Run，也未核对真实 LLM 生成的 Markdown 报告。自动化通过不等于部署和真实数据闭环。


## 2026-12-14 跨模块续修进展

- **当前代码基线**：分支 `repair_all`，HEAD `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859`。当前 SHA 的 WebUI checks、WebUI browser smoke、Integration CI、Required checks 均 completed/success。
- **Researchflow / Report**：真实 MariaDB/Redis L3 集成已验证 `report.research` 无新闻场景：CreateRun 冻结空 News 输入；不伪造 Evidence/Claim；Run 明确降级；报告完成持久化并通过授权读回。该结果只证明“无新闻时正确降级”，不代表正向 News Evidence 已进入完整报告。
- **Run 汇总与诊断**：Run 汇总不再合成 API 未提供的失败详情；各 Stage 的真实状态和 reason codes 保留。终态 Run 的浏览器测试夹具已修正为所有 Stage 都处于终态。
- **WebUI 浏览器验收**：Run Flow 交互、失败/降级/恢复、Stock Research 交互和资料数据质量、Data Center Provider 探测、本地选股筛选/CSV/批量加入自选股、全市场分页生命周期均通过。验收期间修复了股票详情直接发起分析时的交易日异步竞态，以及选股模块缺失的格式化和自选股渲染依赖。
- **LLM**：报告调用为非流式 `Generate`，Server 默认单次超时 60 分钟；Gateway 仓库部署配置为 3600 秒。未发现通用超时 Header 契约，不添加猜测 Header；失败日志已增加安全错误分类。真实 Gateway 请求和部署环境覆盖值仍待验证。
- **未完成验收**：正向 News Evidence → Report 的 MariaDB/Redis L3 闭环、最新 Server 部署后的真实 Run、真实 Provider 数据、LLM Gateway 实际请求和 Markdown 报告价值仍未验收。自动化通过不等于真实部署可用。

## 一、项目整体结论

项目处于跨模块联调收尾阶段，尚未达到可验收、稳定可用状态。

目前已有大量模块代码、接口、自动化测试和局部集成能力；但不能将模块测试通过等同于真实 Run 可用。当前最主要的缺口不是继续增加模块或抽象，而是把现有生产能力接到同一条 Run 链路，并在真实部署中验证。

当前三个最高优先级问题：

1. **Run 完整闭环**：至少一个日线分析 Stage 独立成功，Run 正常终态，报告保存且 WebUI 可读。
2. **Research / LLM 内容闭环**：报告 Projector 已按 Run 关联的 News Evidence 做精确 VersionID、当前授权和 PIT 复核；摘录只在内存中传入，不写入 Research 长期存储。模型输入包含 Evidence 摘录/来源与 PIT 元数据、Quant Payload、Research Claim 和确定性结论。无新闻报告 L3 已通过；正向 News Evidence 报告 L3 和真实 Gateway 验收仍未完成。Tokenizer/精确 Token 预算明确不做；LLM 调用恢复/响应复用暂缓。
3. **正向证据与真实验收**：补齐正向 News Evidence 完整报告 L3，再部署最新代码执行真实 Run；不能把无新闻降级报告测试或 CI 通过当成正向证据闭环。

## 二、整体任务状态

| 主线 | 当前状态 | 说明 |
|---|---|---|
| 1. 个人使用规则与治理简化 | 主要完成 | `AGENTS.md` 已明确个人使用标准；避免企业级权限、审批、兼容和重复文档流程。 |
| 2. 架构与模块职责收敛 | 部分完成 | 已完成多轮 Bootstrap、Port、Adapter、Stage 能力边界调整；仍有 Server 对模板/Stage 组合的部分认知及公开接口收窄工作。 |
| 3. Data 行情数据链路 | 部分完成 | 本地/缓存复用、缺失日线准备、PIT 快照和 Provider 处理已有实现；真实数据缺口补齐、覆盖率和部署后读取仍需 Run 验证。 |
| 4. News 采集与 Evidence | 部分完成 | CNINFO PDF 正文摘录、授权摘要入库和规范 URL 身份已接入；无新闻时的降级报告已通过 L3，正向 News Evidence 报告闭环待验证。 |
| 5. Quant 指标与 Risk | 部分完成 | SMA20/Factor/Trend 的独立执行和日线快照复用已有代码及自动化覆盖；Risk 三类事实预准备已补，仍需真实 Run 验证结果和缺失原因。 |
| 6. Research Evidence / Context | 代码已补齐，待验证 | 报告投影阶段按 Run 关联和精确版本再次读取 News 摘录，复核授权/PIT/来源/时间/指纹；内容只作为临时输入，不落 Research 存储。 |
| 7. Researchflow Run / Stage / Worker | 部分完成 | Run 生命周期、独立 Stage、诊断和完整报告 Projector 已生产装配；无新闻报告 L3 已通过，正向 News Evidence 报告、真实部署和故障恢复仍待验证。 |
| 8. LLM 报告生成 | 超时链已核验，真实调用待验证 | 非流式 Generate 使用 60 分钟 Context Deadline；Gateway 仓库配置为 3600 秒；失败日志已补。真实 Gateway 和部署环境覆盖值仍待验证。 |
| 9. 报告持久化与 WebUI 回读 | 部分完成 | 无新闻降级报告已通过 MariaDB/Redis 持久化和授权读回；正向新闻证据报告及部署后 WebUI 真实读取仍待验证。 |
| 10. Notification | 非主链，部分完成 | Outbox Relay/接收能力已有；Fanout/Delivery Worker 与 RecipientDirectory 生产装配未闭环，不应阻断分析报告。 |
| 11. 部署与整体验收 | CI 已通过，部署未验收 | 当前 SHA 的 WebUI checks、browser smoke、Integration CI、Required checks 均通过；真实 Provider、生产部署、LLM Gateway 和真实 Run 仍需验收。 |

## 三、当前主链任务拆解

### A. 数据准备与 Quant Stage

- Run 创建前按各 Stage 参数准备日线数据，优先复用本地和缓存，只补缺失区间。
- 预准备错误只影响对应 Stage；取消和 Deadline 正常传播。
- 每个 Stage 按自身 PIT、日期范围和 Limit 创建/读取快照；仅完全相同的请求允许复用，不用宽窗口快照冒充窄窗口算法输入。
- SMA20 优先作为第一个真实成功 Stage；随后确认 Factor、Trend。
- Risk 单独准备交易状态、盘口、涨跌停池事实；必要事实缺失必须形成明确 MissingFacts / reject，不伪造事实，也不阻断无关日线 Stage。

**状态：代码有进展，真实 Run 尚未完成验收。**

### B. News 采集与授权读取

- 采集成功入库后，即使可用性证据写入失败，也必须保留真实入库结果和诊断，不能把已写入记录清零。
- 授权依据统一使用 Observation 记录的 Source、Endpoint、Provider 策略版本。
- Evidence 读取在事务内锁定当前策略、核对 Observation 策略版本并复核用途/内容级别，再读取正文。
- 移除授权快照 DAO、写入/读取入口、Research 授权引用字段及对应表；保留策略版本表和分页用 `news_evidence_snapshots`。

**状态：授权快照退役后的主体代码迁移已通过当前 CI；无新闻降级报告 L3 已通过。正向 News Evidence 报告 L3 仍未完成。**

### C. Research 与报告生成

- Researchflow Run 应创建本次研究 Context，并绑定 Run 的 `SystemAsOf`。
- Research 消费 News Evidence 时重新执行 PIT 和当前授权校验。
- 将 Quant 结果、可用 News Evidence、正反向证据和限制条件交给报告综合层。
- LLM 只负责解释和文字综合，不得成为行情事实、指标计算、数据质量或 Risk 的权威来源。
- 报告投影必须由生产 Runtime 装配；失败时保留可诊断状态，不能伪造完整报告。

**状态：Run 终态 Projector 已装配；无新闻报告已通过 MariaDB/Redis L3 持久化和授权读回。正向 News Evidence 报告内容链和真实部署仍待验证。**

### D. 报告与 WebUI

- Run 正常结束后持久化完整报告及来源引用。
- Server 查询接口返回持久化结果，不从前端推导或补造结果。
- WebUI 显示真实 Run、Stage、诊断、Risk、报告正文和限制说明。
- 验证刷新页面、重新查询后结果仍一致。

**状态：浏览器 Smoke 已通过；无新闻报告 L3 的持久化/授权读回已通过。真实部署后的正向报告和 WebUI 回读仍未完成。**

## 四、架构与重复逻辑收敛

按实际消费者和故障点定点处理，不再进行无目标的全仓抽象重构。

- AR-01：Quant 日线快照仅对完全相同请求复用，自动化已补，真实 Run 待验证。
- AR-02：Risk 事实采集失败不提前终止其他事实准备；缺失事实进入明确 Risk 结果，代码已调整，真实 Run 待验证。
- AR-03：普通涨跌停池与 Risk 全量事实池共享 Provider 遍历/诊断步骤，同时保留普通查询与全量事实的校验差异；代码已调整，待当前 SHA 验证。
- AR-04：Data→Quant 事实快照 Adapter 仅抽取真正相同的公共步骤，Payload 映射保持显式；代码已调整，待当前 SHA 验证。
- AR-05：Run 预准备按证券合并日期范围并累加正数 Limit，当前未发现值得增加复杂算法的缺陷，保持现状。
- Server/Researchflow/News/Quant 的模块能力和 Bootstrap 边界继续按真实消费者收敛；不为零依赖而复制 DTO 或引入第二套 Registry。

## 五、当前执行顺序

1. 补齐正向 News Evidence 完整报告 L3：使用确定性本地搜索 Provider fixture，验证新闻关联、Evidence/Claim/NewsConclusion 引用和报告持久化；保留当前无新闻降级 L3。
2. 完成已同意的架构收敛剩余项：AUDIT-002 公开 API/alias 的实际消费者核验、Server 组合根对领域 Stage 细节的认知收敛、Notification Envelope 单一契约归属；只处理有源码证据的重复/越界项，不做全仓形式化扫描。
3. 以 SMA20 为第一目标执行真实 Run，检查本地/缓存/缺失区间补齐、PIT、Stage 输出、诊断和独立失败隔离；随后复验 Factor/Trend。
4. 验证 Risk 三类事实读取、MissingFacts 和 Decision；不得绕过 Risk 必要事实和风险门槛。
5. **已提交代码，待验证**：报告投影阶段重新读取 Run 关联的 News 摘录，使用精确 VersionID 和当前授权/PIT，校验来源、指纹、内容级别、SystemAsOf、观察/发布时间和可用时间；摘录只在内存中传递，不写 Research 存储。
6. **部分完成**：LLM 输入已改为结构化 JSON，包含 News 摘录及元数据、Quant 实际 Payload、Research Claim、确定性结论和 Run/PIT 身份；输入字节数限制为 8 MiB。Tokenizer/精确 Token 预算明确不做；Finalizer 重试时的 LLM 请求/响应复用暂缓。
7. 无新闻报告的持久化和授权读回已通过 L3；正向 News Evidence 报告 L3 通过后，再做真实 Gateway、Server 查询和部署后 WebUI 回读。
8. 完成旧 Analysis 数据库对象清理、部署冒烟和浏览器无旧 API 请求验收。
9. Notification Worker/RecipientDirectory 生产投递作为独立可选支线，不能阻断分析主链。

## 六、验收口径

- 代码已修改：只说明实现变更已提交。
- 自动化测试/CI 通过：只说明对应自动化范围通过。
- 部署成功：只说明服务可启动和基础依赖可用。
- 真实 Run 成功：必须看到实际 Provider 数据、Stage 结果、Risk 结果和 Run 终态。
- 报告验收：必须从持久化查询接口读取，并在 WebUI 展示；不能用测试夹具或前端模拟数据代替。
- 未实际执行的测试、部署、Provider 请求和 Run，一律标记未验证。

## 七、当前基线

- 本次整体进度核对起点：`054d1e53ed388ea316591e5e6121552451fe1018`；随后修复 CI 暴露的 Server 旧测试字段、News 缺失表清单和两个测试断言。
- 本轮 Research Evidence/LLM 输入修复提交：`346ce65c`、`e620a063`、`151dd9b7`、`73da0144`、`f038c36b`、`c4fda8a0`。修复内容仅在报告投影阶段临时传递已授权 News 摘录，不改变 Research Evidence 持久化模型。
- 历史记录：该段记录的代码基线为 `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859`，不代表当前 HEAD；当前状态见本文顶部 2026-12-15 核验结论。
- 真实 Gateway、部署和真实 Run：尚未验收。
