# RepairAll 跨模块修复计划与进度

- 仓库：`Kasign/stock_data_provider`
- 当前执行分支：`repair_all`
- 更新日期：2026-12-11
- 当前代码基线：`90a1699ac89e7b3bc4ec232c315f8eab0723c138`（本组修复开始前核对的 `repair_all` HEAD）。本 SHA 包含 Risk 盘口/涨跌停池 Run 前预准备及 Notification 状态迁移诊断增强。Risk 修复验证：Required Checks `48712828774`、Go Test Suite `48712828174`、Quant Module Validation `48712828324`、Integration CI `48713455057` 均 success。Notification 诊断改动验证：Required Checks `48714518961`、Go Test Suite `48714518896`、Integration CI `48714518876` 均 success。上一基线 `753b302c6726626087e952cff45acd35628db04b` 的 Required Checks、Go Test Suite、Integration CI 全部 success。AR-01 安全复用完成；AR-03/04 代码完成；AR-05 保持简单实现。AR-02 真实 Run 待新代码部署复验。
- 本文是跨模块当前状态、执行顺序和验收要求的唯一权威来源；不复制模块内部任务表、Schema 或契约定义。
- 任务口径按项目量级收口为"一条生产闭环 + 一次部署验收 + 一个回归门禁"；下方按日期排列的内容为审计历史，不另立任务线或阶段权重。


## 2026-12-11 完整报告因 News PIT 不可见而卡住

- **状态：实施中；针对性测试已补充，当前 SHA 的 CI 待执行。责任：Server + Researchflow；News PIT 读取规则保持不变。**
- 真实 Run `run_6eec8803991d4d43aae63fbb9c5c0949` 的 5 个 Stage/Attempt 均已终态，但 Run 保持 running。日志显示 Projector 导入 Run News Evidence 时返回 `news.evidence.pit_not_found`。
- 根因：`news.collect_feeds` 在 Run 创建后采集，News Observation 的 `observed_at` 晚于 Run 固定的 `system_as_of`；News PIT 查询正确排除了这些未来于 Run cutoff 的观察。原 Report Materializer 把可选 News Evidence 的 PIT 缺失当成整个投影失败，与“News 缺失允许降级报告”的既定规则冲突。
- 修复：仅对 `ErrEvidencePITNotFound` 跳过对应 News ID，保留其他可见 News；把 `news_evidence_not_pit_visible` 传给 ReportConclusion，明确降级。授权失败、关联完整性错误和基础设施错误仍返回错误。绝不回拨观察时间或放宽 PIT。
- 预期结果：本次 Run 应能在 Quant+Risk 可用的前提下生成降级 RunResult，并正常结束；真实部署复验仍需确认。

## 2026-12-11 启动阻塞修复：Risk Registry 与 Researchflow 模板身份定点对齐

- 真实部署启动日志显示：所有模块迁移成功，启动退出发生在发布 `quant.risk@2.0.0` 时，数据库返回同 Ref+Version 模板不可变冲突；Tushare `quotes` 警告与退出无关。
- 根因：Quant 提交 `043d920d` 将 Risk Output Registry 从 `2.0.0` 升至 `2.0.1`，Researchflow 模板仍声明 `quant.risk@2.0.0`。模板内容绑定 Output Registry 版本，导致同版本指纹变化。
- 定点修正：仅将 `quant.risk` Workflow Template 从 `2.0.0` 升至 `2.0.1`，使其绑定 Quant 已升级的 Risk Output Registry `2.0.1`；RetryPolicy 的执行规则未变化，引用保持 `quant.risk.retry@2.0.0`。`quant.research` 与 `report.research` 分别仍绑定合并 Output Registry `1.8.0` 与 `2.0.0`，其模板定义指纹没有变化，因此保留正式版本 `1.0.0` 和原冻结指纹。保留同 Ref+Version 不可变规则，不覆盖旧记录，也不清理 Run 历史。
- 验收结果：`753b302c6726626087e952cff45acd35628db04b` 的 Required Checks、Go Test Suite、Integration CI 全部通过；其中 quant.research MariaDB/Redis L3、跨模块测试、WebUI 单测和容器构建均成功。真实部署启动和真实 Run 仍待用户环境复验。

## 当前执行状态（2026-12-11）

- **ARCH-008 AR-02 Risk Run 前事实准备补齐（代码已提交，自动验证待执行）**：真实 Run `run_9b7aa9fa539ce2a84166e9a89e984440` 中三个日线 Stage 成功，Risk 因涨跌停池观测时间比 Run `SystemAsOf` 晚约 0.97 秒而失败。源码核对发现 Run 前只准备了交易状态，盘口和涨跌停池仍在 Worker 内采集。现将两类事实预准备接入 `PrepareRunInputs`，在 `CreateRun` 固定 `SystemAsOf` 前持久化；Worker 后续复用快照并按自身身份签发授权。盘口 Run 前准备强制重新获取，避免复用过期盘口；单类准备失败只记录并继续，不阻断 Run。提交 SHA `328c18356db6372d25b38a0c2a730fb5797e9693`，待统一自动化验证与真实 Run 复验。

- **ARCH-008 AR-01 快照复用安全修正（代码完成，自动化验证基本通过）**：源码核验发现 SMA20/Factor/Trend Quant Application 都直接消费 Data Snapshot 的全部 Bars，且 CoverageEvidence 属于创建该 Snapshot 时的查询窗口；宽窗口快照即使覆盖窄请求，也会改变算法样本、TradeDate 和覆盖率。因此 Creator 仅允许同一 Run 内完全相同的证券、StartDate、EndDate、Limit、SystemAsOf、Provider 集合复用；不同窗口保留独立 PIT Snapshot。宽窗口预规划不再作为当前阻塞项，只有真实诊断证明存在重复 Provider 请求且先实现窗口过滤/覆盖重算等价测试，才重新评估。


- **DATA-014 Risk 交易状态事实质量与来源追踪（代码完成，自动化验收通过，待真实 Run）**：真实 Run `run_9428925b072513bee1fcd84044dc1276` 中 Factor/SMA20/Trend 成功，Risk Stage 在 Data Creator 拒绝整体 `quality_status=unknown` 处失败。Tushare `suspend_d` 返回 40203 权限不足；BaoStock `tradestatus=1` 只能证明当日发生过交易，不能排除盘中临停。修复允许整体 `unknown` 且至少一项事实明确 unavailable 的记录生成 `degraded` Payload，保留已核验的风险警示、上市日期和交易日；若非 valid 源记录的事实全部 available，仍拒绝，防止质量升级。Risk 仍不把 `tradestatus=1` 推断为无停牌。来源追踪同时补入 `SuspensionSource`/`SuspensionSourceVersion`；同一 Provider 的不同能力版本可分别记录，完全相同的来源/版本仍拒绝重复。普通 SMA20、Factor、Trend 只消费日线输入，不依赖停牌或退市事实；`quant.research` 中 Risk 是独立可选 Stage，异常只影响自身结果。Risk 当前是可交易性判断，不是综合投资风险：四项必需事实仍为风险警示、停牌、涨跌停和可成交量；停牌未知只影响可交易性结论，不影响其他分析 Stage；退市 unknown 不属于四项必需事实，只有明确退市风险/退市整理事实才进入阻断。`report.research` 仍要求有 Risk 结论，但接受 degraded Risk Stage 输出。代码 SHA `6356f082f65081fa1a22ce5b4b3a12abdc3456bd` 的四组工作流全部 success；真实 Run 尚待部署复验，后续还需确认盘口与涨跌停池事实是否可用。

- **DATA-013 Risk 交易状态失败诊断（代码完成，自动化验证通过）**：Tushare 历史名称与停牌查询失败时，原实现只保留稳定质量原因，丢弃 Provider 详细错误。现增加快照 `quality_diagnostics`，复用现有 PIT metadata 保存有界、脱敏后的失败详情，且参与 revision hash；模型字段使用 `json:"-"`，Repository metadata wrapper 单独持久化，普通 JSON/OpenAPI/HTTP 契约不变。未改变 Provider fallback、`quality_reasons`、`quality_status` 或 Risk fail-closed。Provider/Repository/HTTP 回归测试、gofmt/Test/Race/Vet/CI 均通过（代码 SHA `7bc713e6f9356837d615ec9ffb4b29a2bfb5275a`）；真实 Run 待部署复验。
- **DATA-013 真实 Run 复验（2026-12-10）**：部署后 Run `run_af6c83f3b1812636edeab1a0cf4aa8a5` 状态为 `partial`；`quant.factor`、`quant.sma20`、`quant.trend` 成功，只有 `quant.risk` 失败。MariaDB 记录 `market_data_security_trading_status_versions.id=3` 的 `quality_diagnostics[0]` 已明确给出 Tushare `suspend_d` 错误码 `40203`（接口权限不足）；`risk_warning_status=normal`，`suspension_status=unknown`，`delisting_status=unknown`。当前源码的 `delistingStatusFromHistoricalName` 明确保持 `unknown`，单测也要求不能仅凭普通名称、`*ST` 或“退市整理”名称推断退市状态；因此本轮不把历史名称强行映射为 `normal`，也不修改 Risk fail-closed。后续需找到可按目标交易日及可用时间证明的退市事件来源，或确认 Risk 对该字段的真实必需语义后再定点修改。

- `00a17cad905e6730048d375d0d3ad8a88f3097be` 的自动化验收：Required Checks `48468614745`、Go Test Suite `48468614723`、Integration CI `48468614479`、Live Provider Probe `48468614603` 均 completed/success。Market Data gofmt/Test/Race/Vet、根模块 Test/Race/Vet、MariaDB/Redis 集成、WebUI 单测、Docker 镜像构建均通过。Live Provider Probe 仅证明探测请求成功，不等于真实 Run 数据覆盖或 PIT 消费验收。

- **DATA-012 日线多 Provider 覆盖补齐（自动化验证已通过，待真实 Run）**：`dailyBarsWithCoverageEvidence` 原先在 Data 65% 覆盖底线通过且 bar quality 为 valid 时直接返回，导致后续 Provider 没有机会补齐请求窗口。现改为按 `min(ExpectedTradingDays, RequestedLimit)` 判断完整窗口；覆盖达标但窗口不完整时保留候选并继续 fallback，完整有效候选优先返回；所有来源均不完整时按既有单来源候选比较规则返回最佳候选，不混合来源。新增 7/10→10/10 与 7/10→8/10 两项回归测试。未调整 Data 65% 门槛、Quant 100% 策略或 Risk 门禁。SHA `00a17cad905e6730048d375d0d3ad8a88f3097be` 的 Required Checks、Go Test Suite、Integration CI、Live Provider Probe 均通过；自动化验证已完成，真实部署 Run 尚未验证。

- 当前分支 `repair_all`，DATA-012 代码修改基线为 `00a17cad905e6730048d375d0d3ad8a88f3097be`，文档状态更新提交为 `31fd6133d50babcbf780de19abd859c6b246ed7c`。个人使用按最新逻辑设计，数据库可清空重建，不做旧逻辑兼容。首次提交的 gofmt 问题已修正，最终代码 SHA 的四组自动化工作流全部通过。
- **Quant Result 读取简化（2026-12-10，已完成）**：移除 Quant Result 独立策略版本、策略快照、Owner 发布/撤销 API 和策略管理审计表。Researchflow 仍先完成 Owner GetRun 的 Run 资源归属检查；Quant 读取前验证 Run→Stage Output→result_id 关联，再验证 Manifest/Fingerprint/Payload。保留精简读取诊断，不改 Risk Gate 和 Risk 事实质量门禁。Quant Migration V1 改为最新基线，已有数据库需清空后重建。SHA `f4fb657d2174cc741c00e36894b49ca100dbea12` 的 Quant L3 MariaDB/Redis 结果读取验证通过。
- 完整报告 v2 的 P1-01～P1-09 代码与 WebUI 接线已完成：`run-result-2.0.0`、Research 两层规则结论、结论→证据单向引用、LLM 可选、降级报告、News Feed + 四个 Quant Stage 并行模板、`output_kind` 准入门禁、Server Projector/Research Service 装配、RunResult 授权读取路由和 WebUI 报告视图均已存在。
- Server 生产组合现在会在 News Feed 与 Quant 能力均已装配时创建 Research Service、Run Evidence Materializer 和 Report Projector，并把 Projector 交给 Researchflow Runtime；不再是 Runtime 传入 nil。未配置 News Feed 时，完整报告模板不会注册，Owner 模板清单会返回不可用原因。
- Research Context 的创建/读取、CallerRef/Purpose 可信身份和 Run.SystemAsOf 对齐已接入 Projector；真实完整报告 Run 的授权读取与 PIT 端到端仍待 L3 证明。
- 本轮修正了风险结果语义：有效 `completed/pass`、`rejected/reject`、`failed/unknown` 必须一一对应；有效 reject/unknown 是可报告的风险结论，不等同于 Projector 执行失败。新闻证据缺失、部分 Quant 降级与 LLM 不可用按 v2 规则形成降级报告；无风险结论、无效引用和授权失败仍阻断报告。
- 仍未取得 `report.research` 的真实 L3 完整链证据：真实 Run 经 Worker 执行后生成并持久化 RunResult，再通过 Owner 授权读回。现有 `quant.research` MariaDB/Redis L3 只证明 Quant Run，不等于完整报告 L3。
- P1-11 三档验收状态：①完整报告 L3 Run/持久化/授权读回：`NOT_RUN`；②真实 News Feed 源：`NOT_RUN`；③真实 LLM Gateway 调用：`NOT_RUN`。无 LLM 路径已有单元测试覆盖；不能把它等同于真实 LLM 验收。
- 目标 NAS 部署、WebUI 从创建报告型 Run 到完整报告展示的真实 E2E，以及页面创建报告型任务的独立决策仍未完成。
- 2026-12-09 生产复验确认 DATA-011：复权行情请求的 Provider 全部失败时，原逻辑没有独立执行不复权采集。修复在 `1fe0ae46499e9e5a31aefb1c7e14d7806b9efd59` 增加独立 none 采集路径；`TestAdjustedDailyBarsProviderFailureStillPreparesUnadjustedPITRevision` 已在 MariaDB/Redis Integration CI 通过，MarketData gofmt/Test/Race/Vet、根模块 Test/Race/Vet、Required Checks、Go test suite、Integration CI 均通过。真实部署后产生 none revision 并由 Quant SMA20 成功读取仍待验证。
- 本轮之前的 DATA-010 多 Provider PIT 修复与历史风险事实多源 fallback 是独立工作；本轮不把它们扩展成新任务线。
- **QNT-DIAG-001 复核（2026-12-10）**：源码已确认 Data 与 Quant 的覆盖率门槛不同，不是同一指标的计算冲突。Data 使用 `ceil(min(ExpectedTradingDays, RequestedLimit) × 65%)` 作为最低 bars 数；Quant 从 SMA20/Factor Registry 读取 `MinimumCoverage=1.0`，并用 `min(ExpectedTradingDays, RequestedLimit)` 作分母进行精确比例比较。Data 通过而 Quant 报 `input_coverage_below_policy`，表示样本达到 Data 的准备底线、但未达到 Quant 完整窗口要求；不能据此降低 Quant 门槛。Run 输出中的算法 `sample_count`（如 6/20/61）不等同于输入诊断中的 `observed_bars`，必须以每个 Stage 的 `diagnostic_details.input_quality` 为准。
- **DATA-014 Risk 交易状态事实质量与停牌来源修复（已完成，自动化验证通过）**：整体 unknown 且存在 unavailable 事实时生成 degraded Payload，保留已核验事实；非 valid 记录若事实全部 available 仍拒绝。Tushare `suspend_d` 优先，失败后按 Provider 优先级回退 BaoStock；`tradestatus=0` 只确认全天停牌，`tradestatus=1` 仍为 unknown。Snapshot Manifest 已纳入停牌来源/版本，并允许同一 Provider 的不同能力版本分别记录。普通 SMA20/Factor/Trend 不依赖停牌/退市；Risk 仅对可交易性判断使用这些事实。最终代码 SHA `6356f082f65081fa1a22ce5b4b3a12abdc3456bd` 四组 CI 全部 success，真实部署 Run 待复验。
- 下一步以真实 Run 补证：逐 Stage 保存 `observed_bars`、`expected_trading_days`、`requested_limit`、`expected_sample_bars`、`actual_coverage`、`minimum_coverage`、`coverage_sufficient` 和 `coverage_at_or_above_policy`；Risk 则按 Run/Stage/Attempt/Correlation ID 查服务端底层日志。拿到证据后只修复实际请求窗口、采集或数据源问题，不修改质量门槛。

## 2026-12-09 研究 Run 可观测性（并入既有生产闭环）

本专项对应用户既定三组任务，不另立独立工程：

1. **确认当前断点**：最新真实 Run `run_2fbbe129a94bdced5c0ad01a57d6ee48` 显示 Factor/SMA20/Trend 的 PIT 证据均可用、样本数分别为 6/20/61 且 bar quality 全 valid；阻断原因为 `*_input_coverage_below_policy`。诊断同时出现 Data `coverage_sufficient=true` 与 Quant `coverage_at_or_above_policy=false`，但尚未提供预期交易日分母和 MinimumCoverage 实际值，覆盖率策略根因仍待代码级确认。Risk 只有 `quant_risk_execution_failed`，底层错误未暴露。
2. **数据准备改造**：Stage 参数提取、Run 创建前准备、Data 现有缓存/本地数据/Provider fallback、缺失日期增量补齐和 SystemAsOf 时序已有代码及自动化覆盖；生产 Provider 请求与 PIT 写入仍需真实 Run 复验。本轮不重复实现 Data 路径。
3. **可观测性完善**：WEB-003 已修正 Stage 独立状态与原因展示；本轮 WEB-004 增强每个 Stage 节点的结构化诊断、参数、PIT/质量/覆盖率字段和服务端开始/结束时间展示。当前 WebUI 仍通过 GetRun 聚合生成 Stage 节点，尚未读取完整 Attempt 历史或 Run 创建前 Data 准备事件；这些是后续按现有 Researchflow/Server 职责补齐的步骤，不得在前端伪造。

本轮 WEB-004 代码提交：`4a9935c`（结构化诊断字段展示）、`4c38252`（遵守“仅展示服务端提供的 duration_ms”，不自行推算耗时）。针对性单测已新增；首个 SHA 的 WebUI CI 暴露既有 UI 契约测试要求不得推算耗时，已按契约修正。最终验收以修正后 SHA 的 CI 为准。

**当前退出条件**：Stage 诊断详情在 WebUI 可读且不串步骤；Attempt 及 Data 预准备步骤必须来自后端真实持久化/查询记录；真实 Run 至少一个日线 Stage 成功仍是第一组最终退出条件。WebUI 展示完成不代表分析链路成功。

> 本节为当前唯一权威状态。下方较早日期的内容保留为审计历史，遇到冲突时以本节和当前源码基线为准。

- **News→Research 未消费装配清理（本轮落实）**：删除无生产消费者的 Server Research News 装配；独立 MariaDB 集成测试保留真实 Query→Research Service→Importer 链路，测试构造不作为生产装配证据。


### 2026-12-04 本轮执行记录

- 代码修复提交：`7daa2670`（修复契约脚本与旧测试依赖）、`b5b1cd41`（修正 Data Policy 数据类测试）、`c314e351`（修正 Owner GetRun 可信身份上下文及 News 集成子测试名称）。
- 最新代码基线 `c314e351d86c703169747547d064e425153a9c99`：Required Checks、Go Test Suite、Integration CI 全部通过。
- 当前基线已验证 Researchflow/Research/MarketData 专项格式、测试、Race/Vet；Researchflow WorkerStore；News/Research/Researchflow MariaDB 集成；Quant Research MariaDB/Redis L3；Notification MariaDB 生命周期；根模块 gofmt/Vet/Test；WebUI test/build；Docker Compose。
- Researchflow Worker/Storage 关键 CAS 路径已完成定点审查，审查范围和未关闭项见模块自包含计划及 Researchflow 当前状态文档。

## 1. 项目当前状态

当前阶段仍是联调收尾。旧 Analysis 业务链已从生产代码和 WebUI 主流程退役；Server 仍保留 Root 进程入口、统一路由、Owner Session 和健康/就绪能力。项目尚未达到完整生产研究闭环。

| 范围 | 当前代码状态 | 尚未闭环的事项 |
|---|---|---|
| Platform | 公共 Fault、Request ID、认证、配置/Secret、HTTP Client、Storage、Diagnostics 等基础能力已形成统一承载 | 逐模块核实实际使用情况；目标环境和生产运行证据按具体消费者验收 |
| Server | Root Bootstrap、模块装配、统一 HTTP 入口、Researchflow Run API、Worker 运行时、Research Service 与 Report Projector 已接入 | `report.research` 真实 L3、目标部署环境迁移/恢复和完整 E2E |
| Data | 多 Provider、日线及多数据域、PIT/质量/诊断和真实请求探测机制已实现；BaoStock 补充证券目录来源 | Provider 权限/网络/数据源覆盖和真实 PIT/Freshness 证据仍有缺口；同花顺行业/概念排行需要目标环境验证 |
| News | 新闻模型、正式入库、RSS/Atom Feed 采集及 Researchflow Feed Stage 已接入 | 生产配置下的真实 Feed Run、持续采集和完整 PIT 证据闭环 |
| Quant | SMA20、Factor、Trend、Risk Stage 已进入 Researchflow 生产装配 | Risk 所需真实交易状态/可交易事实及完整规则证据；未注册的 Indicator 能力仍不可当作生产能力 |
| Research | Context、Evidence、Event、Claim、Scenario 与两层规则结论服务已由 Server Projector 组合调用 | 完整报告真实 Run 中的授权读取、PIT 对齐和结论持久化仍待 L3 验证 |
| Researchflow | Run/Stage/Attempt、Worker、Lease/Fencing、Retry/Cancel、Stage Output、Report Projector 与 RunResult 读写契约已接入 | `report.research` 真实 L3 完整报告生成/授权读回、目标环境持续运行验收 |
| LLM | Provider/Capability 配置校验、Secret 注入、固定 DestinationPolicy、ResponsesAdapter 与可选 Report Projector Generate 调用点已接通 | 真实 Gateway/模型调用证据及 Run Deadline/取消传播验收；未配置/失败路径不阻断报告 |
| Notification | Outbox/Inbox/Relay、单 Owner ChannelRef、Bootstrap Worker Facade、Fanout/Delivery/Recovery、WeCom Secret/Adapter、模板装载和 Owner 配置入口已实现 | 本次 SHA 自动化验证、目标部署配置和真实渠道端到端投递验收 |
| WebUI | 主流程已迁移到 Researchflow Run API；旧 Analysis API 调用已清理 | 完整报告展示、服务端 Run 历史列表和真实 E2E 回归 |

以上是跨模块摘要；模块内部任务状态和证据以对应模块文档为准。表中“已接入”不等于真实生产数据、部署或端到端验收通过。

## 2. 本轮代码质量审计发现

以下为 2026-12-04 的审计发现记录，仅作历史证据；后续处理以第 3 节"唯一任务计划"和"明确不做"为准，表中 P2 文件体量类条目不再作为任务：

| 优先级 | 事项 | 代码位置/证据 | 后续处理 |
|---|---|---|---|
| 已完成（代码）/待 L3 | 完整报告 Projector 生产装配 | `internal/server/bootstrap/researchflow_execution_composition.go` 在 News Feed + Quant 能力就绪时构造 Research Service、Evidence Materializer 和 Projector；`researchflow_runtime.go` 将其注入 Runtime | 以 `report.research` 真实 Worker Run 生成 RunResult 并授权读回；见 P1-11 |
| VERIFIED | Quant Risk Decision 评估时点绑定 | `internal/server/bootstrap/quant_risk_stage.go` 将 Run.SystemAsOf 传入 Stage；`internal/quant/application/create_risk.go` 将同一 request.SystemAsOf 同时传给 evaluated_at 与 system_as_of | 已确认不使用墙钟生成 RiskDecision 评估时点；真实 Data 快照的 PIT/覆盖率验收仍按 Quant/Data 卡点单独跟进 |
| P1 | Data Service / Provider Probe 内部职责审查 | `internal/marketdata/service/data.go`、`provider_probe.go`、`provider_probe_jobs.go` | Probe 已拆分请求归一化/任务构建/执行编排；剩余大函数仅按真实变化职责继续拆，不机械拆文件 |
| P2 | Provider 文件体量过大 | `internal/marketdata/provider/eastmoney.go`、`hithink.go` | 按能力拆分同 Package 文件，避免重写 Adapter |
| VERIFIED | Data Bootstrap Provider 专用依赖边界 | `internal/marketdata/bootstrap/module.go`、`egress.go` | Provider 专用 Doer/Dialer 为模块内私有字段；Root 只注入通用 HTTP/TCP Binder，已完成复核 |
| VERIFIED | Server 组合根与模块能力装配边界 | `internal/server/bootstrap/researchflow_execution_composition.go`、`researchflow_runtime.go`；`internal/researchflow/bootstrap/module_capabilities.go`、`module_workflows.go` | Stage/Template/ResourcePolicy/OutputRegistry/Dispatcher 归 News/Quant/Researchflow Bootstrap；Server 保留 Root 连接、Data→Quant 适配和可信身份注入；HEAD a7ea5cb 的 Required Checks/Go Test Suite/Integration CI 通过 |
| VERIFIED | Researchflow Stage Executor 公开契约泄漏 Domain | `internal/researchflow/bootstrap/api.go`、`runtime.go`、`internal/server/bootstrap/researchflow_runtime.go` | 已改为 opaque ModuleStageExecutor；Server 身份装饰只消费公开 Stage Port 和能力声明，不再读取 Domain Stage；HEAD a7ea5cb 的完整自动化检查通过 |
| P2 | Server 组合装配和 Web API 客户端职责偏集中 | `internal/server/bootstrap/**`、`web/src/api.js` | 以变化原因拆分，不为文件行数本身重构 |

## 3. 唯一任务计划

本节是联调收尾阶段唯一权威任务清单。按项目量级只维护一条生产闭环、一次部署验收和一个回归门禁；历史审计编号、阶段权重和百分比快照不再作为任务线。

| 包 | 工作内容 | 退出条件 | 状态 |
|---|---|---|---|
| P0 基线归位 | 以当前 HEAD 回填 CI 证据；合并四项根因计划；关闭无源码证据的 AUDIT ID；删除阶段权重/8% 快照口径 | 单一权威任务清单，文档基线 = 当前 HEAD | DONE（本组收口） |
| ARCH-008 架构、协议与重复逻辑收敛 | 五类协议盘点和 DEC-083 完成；AR-01 安全复用已实现；AR-02 真实 Run 待验收；AR-03/04 代码完成、自动验收中；AR-05 已核实保持现有简单规则 | AR-03/04 当前 SHA 自动验收通过；AR-02 真实 Run 验收 | IN_PROGRESS（当前 SHA 的 Required Checks、Go Test Suite、Integration CI、Quant Module Validation 均 in_progress；Live Provider Probe 前一 SHA 已通过；真实 Run 未验收） |
| P1 完整报告闭环（v2） | 按 [09 v2 实施阶段](../../researchflow/09-完整报告Projector接线设计.md) P1-01～P1-11 执行：①契约 `run-result` **2.0.0**（MAJOR：`conclusion` 必填、`explanation` 可选、`explanation_status` 必填）+ DEC-080/PLAT-002 登记；②Research 提供"新闻结论（依单条新闻、规则、落 Claim）"与"报告结论（依全量、纯规则）"两个接口；③Researchflow 改为结论→证据单向校验、Projector 调用 Research 且 LLM 可空、降级报告、News+Quant 同 Run 并行、模板 `output_kind` 门禁；④Server/Web 装配 Research Service 与 Projector、Run DTO 1.1.0 + 报告读路由、页面展示 | 一条真实 Run 产出含 `conclusion` 的 RunResult 并授权读回；**无 LLM 路径必须通过**；L3 / 真实新闻源 / 真实 LLM 三档验收分别记录，缺档写 `NOT_RUN` | IN_PROGRESS（P1-01～P1-09 代码完成；P1-11 三档均 NOT_RUN，先完成 report.research L3，再做真实 News/LLM 验收；页面创建报告型任务仍待独立决策） |
| P2 真实依赖验收 | LLM Gateway 真实调用；Provider/News Feed 真实 PIT 数据；Notification 部署 smoke（配置 Secret、建渠道/订阅、产生事件、核对 Delivery/Attempt、重启恢复、Unknown 语义） | 每项有真实证据或明确 `NOT_RUN`；无凭据不模拟 | PRODUCTION_PENDING |
| P3 部署与 E2E | 旧 Analysis 表/迁移记录清理、部署冒烟、WebUI 完整报告展示与服务端 Run 历史列表、浏览器端到端 | 退役清单 4 项未勾选项全部闭环 | PRODUCTION_PENDING |
| P4 收尾 | ARCH-008 完成后只保留 AST/import/契约门禁做回归；按需同步文档，不重复开启已完成架构审计 | 无双轨实现，主控与模块文档一致 | PENDING |

### 明确不做

- 全符号消费者矩阵、仓库外消费者补证、A-05 全模块依赖/契约矩阵、Platform 包级矩阵。
- Worker 穷举式故障注入矩阵；现有针对性测试加真实缺陷定点补测已足够。
- 按文件行数拆分 Data 大文件；只在真实职责变化时按变化原因调整。
- 通用模板 CRUD/Filter/多租户与 Run 级 HardRiskGate。
- R3"合格披露来源"不作为 P1 前置：来源时间不可证时保持 `degraded/not_comparable`，不伪造 `available_at`。

### 原任务编号的收口映射

| 原编号 | 收口后处理 |
|---|---|
| P1-0 / AUDIT-002 / AUDIT-003 / AUDIT-005 / AUDIT-007 / A-05 | 主体已完成；剩余补证类目标关闭，防回归交给现有 import/AST 门禁，真实缺陷再定点处理 |
| ARCH-001～007 / AUDIT-006 | 已完成，保留为历史证据，不重新开线；新一轮重复逻辑与协议收敛仅按 ARCH-008 执行 |
| INTEG-001 LLM / INTEG-002 Notification / RF-BLOCK-007 R4 | 并入 P1 完整报告闭环与 P2 真实依赖验收 |
| R1 / R2（四项根因计划） | 已完成，保留为历史证据 |
| R3 合格披露来源 | 不阻塞主线，见"明确不做" |
| HTTP-TEST-001 | 当前自动化已覆盖 Handler 请求链；浏览器 E2E 并入 P3 |

## 3.1 文档治理最终验收

**治理状态：DONE**

2026-11-30 已完成本轮 D0 文档治理。治理范围为当前 `repair_all` 分支的全部 213 份 `doc/**/*.md` 文档；仓库共 221 份 Markdown，另外 8 份为根目录说明、执行规约及 Workbuddy 记忆文件，不属于项目文档树。

最终核验结果：

1. **权威关系**：`doc/README.md` 是唯一文档总入口；项目总览、RepairAll 主控、模块总规划、模块当前状态、PLAT-002、决策记录和任务历史的职责已分开。README 不再复制当前状态或 CI 结果。
2. **模块与架构边界**：已核对 Platform、Server、Data、News、Quant、Research、Researchflow、LLM、Notification、Web 的 README、任务规划、当前状态及关键架构/依赖说明。Server 是唯一组合根和 HTTP 宿主；Researchflow 只负责内部研究执行编排；领域事实与规则归各领域模块。
3. **代码事实与状态证据**：模块当前状态按各自最后相关代码核验基线记录；News 与 Researchflow 的最新相关代码基线为 `45ae1f3d8791c5c6254d8c67ad29ed657ca9ba4b`，其他未受该组代码变更影响的模块保留其已核验基线。代码、自动化测试、真实 Provider/Gateway、部署和 E2E 状态分别表达。
4. **契约一致性**：已核对 PLAT-002、项目级决策、模块契约、Schema/Golden 的权威关系和版本边界。PLAT-002 共 46 条记录（45 项当前有效、1 项 retired）；当前有效项为 38 frozen、4 deferred、2 not_applicable、1 freeze-ready。决策编号已复核无重复。
5. **旧 Analysis 退役**：旧业务 API、旧 Worker/TaskQueue 和 WebUI 旧调用入口已退役；`cmd/analysis-api` 明确保留为 Root Server 进程入口。数据库旧对象清理、目标环境部署和真实 Run 验收仍是运行/部署工作，不再作为文档治理缺陷。
6. **历史材料**：历史决策、旧分支、旧 SHA、旧路由和旧能力快照均按记录时点标注；不再作为当前实施说明。失效的现行规则和重复材料已删除或替换，必要审计证据保留在任务历史。
7. **链接与索引**：已对 213 份项目 Markdown 执行仓库内相对链接目标扫描，修复发现的断链；本次最终变更的 GOV-005 与 RepairAll 主控另行复核，6 处相对链接目标均存在。该检查验证仓库内目标存在性，不包含外部 URL 可用性和锚点标题有效性。
8. **最终差异与 CI**：本次治理提交前的 `544a042efe0f8b58187dd01129a712fdaa01a950` 有 13 项 GitHub Check Runs，全部 completed/success。最终收尾提交的 CI 结果必须按新 SHA 单独记录，不继承该提交的结果。

本轮只完成文档治理，不修改 Go/JS 业务代码、Migration、运行时契约或机器 Schema/Golden。D0 退出；此前标记为 `ON_HOLD_DOCS` 的架构工作解除文档门禁，按主控顺序进入 `READY`，不表示本轮已经开始代码整改。

## 4. 旧 Analysis 退役边界

- 旧 Analysis 业务 API、旧服务端业务链和 WebUI 旧 API 调用已退役。
- `cmd/analysis-api` 是 Root Server 进程启动入口，不能因命名含 Analysis 而删除。
- Researchflow 对外 API 由 Server Router 注册；Researchflow 本身不独立暴露 HTTP 服务。
- 旧 Analysis 退役的逐项证据和剩余部署清理条件只维护在[旧 Analysis 退役执行清单](./旧Analysis退役执行清单.md)。
- 旧 Migration/数据库数据/镜像清理和目标部署验收不能仅凭代码删除判定完成。

## 5. 验收口径

- 每个工作项必须有代码位置、调用链、契约依据、测试和退出条件。
- 单测、Race、Vet、MariaDB 集成、真实 Provider、真实 Gateway、生产部署和完整 E2E 分开验收。
- CI 必须对应精确 SHA；未运行写 `not_run`，无真实条件写 `not_comparable`，不能将 skipped 当作 PASS。
- Quant RiskDecision 是不可被分数、LLM 或结果投影覆盖的领域风险结论；当前 `quant.risk@1.0.0` 未注册为 Run 级 `gate_type=hard_risk`，Run 成功与 RiskDecision 放行是不同语义。未来启用 Run 级硬门禁必须另行完成 Registry、Template 和 fail-closed 终态传播。
- 不做旧逻辑或旧数据兼容；规则改变时更新唯一现行文档。

## 6. 本轮文档治理记录

- 核验分支：`repair_all`
- 当时核验 HEAD：`44ba90290e7c20ae1b1a278e33f65b83a07494aa`（历史记录，不代表当前 HEAD）。
- 当时业务代码核验基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`；后续文档治理未修改业务代码，该基线仍用于模块状态文档。
- 当时该 SHA 的 GitHub Check Runs 为 13 项 completed/success；此结果只属于该 SHA，不代表当前文档提交或真实 Provider、Gateway、生产部署验收。
- 本轮只修改文档治理文件，不修改 Go/JS 业务代码、数据库 Migration、Schema 或 Golden。
- 后续模块当前状态文档必须逐个对照当前代码和真实 CI 更新；不能把本表摘要直接复制成每个模块的独立任务状态。


### 2026-11-30 文档治理续作

- 工作分支：`repair_all`；未切换分支。
- 更新范围：Research、LLM、Notification、WebUI、News、Platform 的模块任务规划与 README。
- 处理原则：模块总规划只定义目标、职责、任务范围、依赖和完成条件；当前任务状态文件是实现状态、核验基线、阻塞和下一步的唯一权威来源。
- 清理结果：移除 LLM/Notification/Web README 中将模块总规划称为当前状态权威的冲突表述；Research README 统一描述当前状态文档职责；News 规划不再混入整段已完成任务执行日志；Platform 规划不再把消费者 A2/A3 进度混为 Platform 本地任务。
- 已更新提交：`e349e75`、`079b9d2`、`e373aec`、`1c40bde`、`8f688a5`、`fc1fb62`、`0326f04`、`1b0e994`、`2bc72b8`、`9be4d72`、`8dd1800`。
- 本轮尚未完成：全量专项文档冲突审计、全仓反向链接检查、重复/失效文件清理和最终 CI。


### 2026-11-30 文档治理续作（二）

- 工作分支：`repair_all`；开始前通过 GitHub Branch API 核对分支 HEAD 为 `a946e7c131b943521d963003976af2aac1f51c9c`。
- 本轮变更：
  - 将 2026-11-06 的“后续功能模块拆分与授权链复审计划”替换为历史归档说明。该文件不再描述候选模块或待决架构。
  - 将 2026-11-18 的“全项目文档盘点与治理执行记录”替换为历史快照说明，不再保留旧分支 HEAD/CI 表作为当前治理入口。
  - 将跨模块契约新旧编号表明确为历史映射，不再称为临时迁移工作台账；当前编号和状态只以 PLAT-002 登记簿为准。
  - 同步修订契约治理规范，移除依赖旧分支全量迁移检索的临时删除门槛。
- 本轮提交：`0603a60`、`e764b73`、`771d395`、`adea183`。
- 本轮未修改代码、Schema、Golden 或现行契约字段/状态。
- 未运行完整 CI；本轮属于 Markdown 文档治理，验收状态为 `not_run`。


### 2026-11-30 文档治理续作（三）

- 继续在 `repair_all` 分支修改，未切换分支。
- 将历史跨模块契约目录第 3.2 节从“临时迁移工作台账”修正为历史编号映射，明确当前编号/状态以 PLAT-002 登记簿为准。
- 将跨模块 Golden 矩阵标注为设计参考，要求按当前契约版本重新核验，不再把旧测试场景直接视为当前强制验收或已实现能力。
- 将契约治理规范的 `feat/design_doc` 改为历史维护归属，当前联调执行规则引用根目录 AGENTS.md。
- 本轮提交：`8fc87ac`、`b25d27e`、`fb0c78c`。
- 本轮仍仅修改 Markdown；未修改 Schema、Golden、代码和契约状态；完整 CI 未运行，验收为 `not_run`。


- 本轮链接抽查：本轮修改的 7 份文档共检查相对链接 42 处；指向文件/目录的目标均存在。目录链接在 GitHub Tree 中以目录节点核验。全仓 276 份 Markdown 的反向引用与语义冲突审计尚未完成。


### 2026-11-30 文档治理续作（四）：Server / Researchflow

- 工作分支：`repair_all`；开始前核对 HEAD 为 `c2357c1001dff868ea0c75669d8553a9d9dd0a72`，本轮未切换分支。
- 真实边界核验：`internal/server/bootstrap/router.go` 注册 Researchflow HTTP Handler；`internal/server/bootstrap/researchflow_http.go` 实现 HTTP 认证和传输投影；`internal/researchflow/**` 负责内部 Run/Stage/Attempt Application。确认 Researchflow 不独立暴露 HTTP API，Server 是唯一 HTTP 宿主。
- README 修正：
  - Server README 将模块总规划与当前状态文档职责分开，移除重复的 SRV-008 索引，并明确联调阶段分支规则以根目录 AGENTS.md 为准。
  - Researchflow README 移除“模块总规划是唯一总体任务状态权威”的冲突表述，明确当前状态文件是实现状态唯一入口。
- 契约修正：SRV-CTR-001 原第 1 节只列三条基础 Run 路由，未把第 9.2 节新增的结果读取路由纳入整体描述；现明确基础三条与条件注册的 additive 结果读取路由关系。请求 Schema 1.1.0 和模板参数 Schema 的适用范围同步澄清；结果读取只描述当前代码实际装配的 Quant Run 关联读取链，不再把旧策略版本管理写成读取前置，也不把 News GetEvidence 写成已装配能力。
- 直接删除确认过期/重复文件：
  - Server、Researchflow 各两份 2026-11-30 当前状态/模块规划历史快照；这些快照记录旧时间、旧 SHA 和旧状态，与现行唯一状态文件重复。
  - 已被正式 SRV-CTR-001 契约取代的早期最小 HTTP API 提案。
  - 已完整迁入 FLOW 编号历史记录的 Researchflow 旧任务拆分兼容索引。
- 保留仍具历史审计价值的按 FLOW 编号任务记录、Server 子任务执行记录、契约 Schema/Golden 和实施设计文档；没有把机器契约或有效验收证据当作普通重复文档删除。
- 本轮变更仅涉及 Markdown 文档；未修改 Go 代码、Schema 或 Golden。SRV-CTR-001 文档文字同步了已存在的 1.1.0 additive 路由/Schema 决议，没有改变机器契约字段。提交 `c130e1e` 曾触发 13 项 Check，但其聚合 required-checks 已 cancelled，部分专项仍处于 in_progress，不能作为通过证据；随后仅文档更新的当前 HEAD 尚无关联 Check Run。当前验收不标记通过。
- 本轮后续仍需继续审计 Server/Researchflow 专项设计文档与全仓反向引用；不能把本轮局部清理描述为全仓文档审计完成。


### 前序文档清理阶段记录（2026-11-30；不代表全量语义审计完成）

- 按用户确认的规则，过期文档直接删除，不再改写为“历史归档说明”；仅保留仍有真实验收、部署操作或关键技术决策价值的历史材料。
- Data：重写模块 README、数据质量与状态契约、Data HTTP 路由索引和文档维护规则；删除旧 Data 总规划兼容索引、旧 Analysis OpenAPI 和重复状态/规划快照。
- Quant：补齐 14～18 号专项设计索引，修正 README 中任务状态权威口径。
- Platform：删除旧分支协作快照、过期跨分支审查、旧接入差距/任务矩阵和过期契约差异记录；README 只保留现行公共原语设计入口。
- LLM：删除旧任务拆分兼容入口，README 只保留总规划、当前状态、任务历史、架构和依赖。
- Web：重写真实 API/配置边界，清除旧 Analysis API、独立 Analysis Base、Bearer 浏览器调用等退役说明。
- 项目级治理：删除旧 Integration 交接/验收快照、旧 GOV-004 NO-GO Review、旧契约目录/编号映射/Golden 矩阵、旧五模块 Review 和旧分支修复计划；当前契约状态统一由 PLAT-002 维护。
- 旧 Analysis 退役执行清单和 WebUI 迁移盘点仍保留：前者包含停服清表、Migration 清理和部署冒烟操作条件，后者保留迁移证据；两者不再描述旧链仍在生产运行。
- 本轮只修改文档，不修改 Go/JS、Migration、Schema、Golden 或运行时契约。所有 CI 结果按精确 SHA 查询，不将文档变更等同代码验收。


### 上一轮链接抽查记录（2026-11-30 历史结果；不代表当前 D0 完成）

> 本节只记录上一轮在当时 214 份 Markdown 文件范围内完成的链接检查与局部复核。214 是当时统计，不是当前文件数量；该检查未覆盖本轮后续修改，也未完成全仓语义冲突、反向引用和架构事实审计。不得据此将当前 D0 标记为 DONE。

- 全仓 `doc/` 当前共 214 份 Markdown；逐份检查 Markdown 相对链接，并对删除后修正的链接进行复核，文件/目录目标全部存在。另对本轮最终修改的 15 份文档再次核对相对链接，初次发现的 PLAT-002 Data 架构引用层级错误已修正并复核。删除文档后发现的历史任务链接、旧 Integration 交接链接和目录层级错误均已修复。
- 当前入口与状态权威统一为：项目级 RepairAll 主控、模块总任务规划、模块当前状态、PLAT-002 契约登记簿；任务历史只保留当时证据，不再充当当前任务入口。
- 直接删除的失效材料包括：重复状态/规划快照、旧 Analysis OpenAPI、Python Provider 对账/兼容计划、旧 Data 总规划兼容索引、旧 Web/Data 跨端协作快照、旧 Platform 分支评审/差距矩阵、旧 Integration 交接与验收快照、旧 Server 数据库 Schema/M3-M4 核验快照、旧跨模块契约目录/编号映射/Golden 矩阵及旧五模块 Review。
- 保留的历史材料限于仍有审计价值的真实运行记录、模块任务验收证据、Migration/部署操作清单、有效领域决议和关键实现说明；不再保留过期文档的“归档说明”替代文件。
- WebUI 12 个平级一级 Tab、Server 唯一 HTTP 宿主、Researchflow 内部编排、Data 与 Root Server 同进程、旧 Analysis 业务链退役等现行边界已在对应模块文档统一。
- 本轮只修改 Markdown；未修改 Go/JS、数据库 Migration、Schema、Golden、API 运行时实现或业务数据。Required checks 必须按最终文档提交的精确 SHA 单独核验；文档检查不替代真实 Provider、MariaDB 部署、Gateway、通知渠道和生产 E2E 验收。
- 补充修正：根目录 README 的三个失效文档入口改为当前有效路径；PLAT-002 登记簿将维护分支更新为 `repair_all`，并将 DATA-CTR-003 引用改为当前 Data Provider 架构文档；Data/Server/Researchflow 当前状态文件删除过期的文档提交 SHA 与旧 CI 快照。

### 2026-11-30 文档治理补充：旧 Analysis 退役文档状态冲突清理

- 按根目录 `AGENTS.md`，在 `repair_all` 当前 HEAD `1648cf1b7f186dfdc8100b98509c7023a1a1af98` 开始本组；未切换分支。
- 复核真实代码：当前树不存在 `internal/analysis/**`、`internal/service/**`、`internal/platform/taskqueue/**`；`internal/server/bootstrap/router.go` 不再注册旧 Analysis 路由；`cmd/analysis-api/main.go` 仍调用 `bootstrap.Run`，因此必须保留为 Root Server 入口。
- 发现并修正旧 Analysis 退役清单中仍标记“阶段 1 当前卡点”、阶段 4 代码删除未完成、旧因子/策略/风险链仍需替换等与当前代码相矛盾的旧判断；删除重复的历史施工流水和过期阶段表。
- 将 WebUI 迁移盘点改为最终迁移结果与调用边界，清除迁移前“旧 API 仍在调用/旧路由仍注册/旧 Collector 仍存在”等过时现状描述。
- 保留部署数据库清理、真实 PIT、目标环境冒烟和完整报告能力等仍真实存在的未完成事项；明确代码退役不等于部署验收完成。
- 本组只修改 Markdown；不修改 Go/JS、Migration、Schema、Golden 或运行时契约。链接和最终 diff 在提交前复核；本组 CI 状态按最终提交 SHA 查询，未查询前为 `not_run`。


- 文档治理修正提交：`22dccb6`（重写旧 Analysis 退役清单）、`914f31a`（将 WebUI 迁移盘点收敛为最终迁移结果）、`6c1a38c`（记录本轮治理证据）；随后提交 `f374827`、`6925c06` 修正相对链接和仓库文档中的误用标记。
- 本轮只修改上述治理文档及本主控记录；未修改运行时代码、Migration、Schema、Golden。当前提交的 Required Checks 尚未核验，状态为 `not_run`。

- 部署 runbook 同步提交：`5340a22`、`1955704`。移除固定的 2026-11-27 交易日和旧代码 SHA 示例；旧 Analysis URL 不再作为探针；改为当前 Researchflow 受保护 POST 路由探测；数据库清理先只读核验，不再提供未经核对即可执行的 DROP/DELETE。

### 2026-11-30 模块文档与代码一致性审计续作：Data / Quant / Researchflow

- 工作分支：`repair_all`；本组开始前 HEAD：`9fbc00ca98fa6e8f84357f02e886afaa2eb6f98f`；未切换分支。
- Data 核对：
  - 真实代码入口为 `internal/marketdata/**`；Root Server 通过 `internal/marketdata/bootstrap.Module` 构造 Data，模块向内部消费者提供 Application Port，并提供由 Server 承载的 InProcess Handler。
  - 修正 Data README 中重复的 Provider Fallback/数据质量契约入口；维护规则中的“Go/Python 对账”调整为当前明确的 Go 测试验收口径。
  - 修正 Data 当前状态清单缺失的第 4 项编号，未改变代码状态和真实 Provider 阻塞结论。
- Quant 核对：
  - `internal/quant/application/create_risk.go`、`internal/quant/stage/risk.go`、`internal/server/bootstrap/quant_risk_stage.go` 已形成 Risk Facade、Stage Adapter 和 Server 生产装配。
  - `quant.risk` 通过交易状态、盘口、涨跌停池三类 Data 授权事实快照执行评估；Server 适配器在转换前复核 Snapshot 身份/指纹，Quant 再验证消费 DTO。
  - 当前模板 `quant.risk@1.0.0` 的 `RequiresHardRiskGate=false`；RiskDecision 的 pass/reject 与 Stage/Run 状态是不同语义，不能把普通 `severity=block` 解释为 Run 级 HardRiskGate 已注册。
  - 重写 `09-risk-tradability`，删除对已退役 `internal/analysis/**`、`internal/service/**` 的现行代码引用，更新事实来源、PIT 绑定、状态语义和未完成验收边界。
  - 删除过期且与现行 09 文档重复的 `11-Risk门禁Stage装配与拒绝路径影响分析.md`；其中稳定决策依据仍由项目级 DEC-PLAT-002-062 和现行实现文档承载，README 索引同步移除。
- Researchflow 核对：
  - `internal/researchflow/**` 负责内部 Run/Stage/Attempt、Worker、状态机和 Stage Output；HTTP 暴露由 Server 负责。
  - Stage Output 设计文档原有“当前没有业务 Entry/没有生产 Stage”的早期阶段描述与当前生产 Stage 装配不一致；重写为通用持久化机制说明，并将业务 Stage 清单指向模块当前状态文档。
  - RunResult Projector 仍为独立未闭环事项；Stage Output 原子提交能力不能被解释为完整报告已生成。
- LLM / Notification / Server：
  - 抽查当前状态与任务规划后，维持“LLM Adapter/Server 配置装配不等于 Researchflow 真实模型消费者”“Notification Outbox/Inbox/Relay 不等于生产 Delivery Worker 和 Recipient Directory 已闭环”的现行口径。
  - Server 当前状态与 Researchflow 文档对唯一 HTTP 宿主、Root 组合装配边界一致；本组未修改这三模块文档。
- 本组提交：`0520213`、`a9a4b5f`、`6873c58`、`60352f2`、`d25e133`、`1b51611`。仅修改 Markdown 并删除一份过期 Markdown；未修改 Go/JS、Migration、Schema、Golden、API 运行时契约或业务数据。
- 本组未运行代码测试、`git diff --check` 或完整 CI；验收状态为 `not_run`。提交后分支 HEAD 为 `1b516114aed76e719e3ea382ce8278ee9bc84996`。文档链接与最终提交检查需在本组结束时复核。

### 2026-11-30 模块文档与代码一致性审计续作：LLM / Notification / Server

- LLM 代码核对：
  - `internal/server/config/process.go` 在进程配置加载阶段调用 `LoadLLM`；`internal/server/config/llm.go` 负责严格配置、能力证据、SecretRef 和目标策略校验。
  - `internal/server/llmtransport/transport.go` 通过 Platform 绑定目标构造 Responses Adapter；`researchflow_execution_composition.go` 在配置启用时构造并保存 Provider/Model/Capability。
  - 当前组合中未发现 `ModelRequest` 或 `Generate` 调用；因此“配置与 Adapter 已装配”成立，“Researchflow 真实模型生成消费者已接通”不成立。LLM 当前状态文档的结论准确，本轮不改。
- Notification 代码核对：
  - Notification Application 已有 RecipientDirectory Port、Delivery Execution/Completion、Fanout 和 Recovery 能力。
  - Server Bootstrap 已构造 Notification EventReceiver，并装配 Research→Notification 与 Researchflow→Notification Outbox Relay。
  - Server Bootstrap 当前未装配 RecipientDirectory 具体实现、Fanout/Delivery Worker 和完整渠道投递生命周期；因此当前状态文档将 Outbox/Inbox/Relay 与生产 Delivery 闭环分开描述是准确的，本轮不改。
- Server 核对：`bootstrap.Run` 负责 Root Server 组合装配；Researchflow HTTP Handler 由 Server 注册。LLM 配置校验在进程配置阶段执行，LLM Adapter 构造发生在 Researchflow Composition；这不等于模型调用已发生。
- 本组没有发现需要修改 LLM、Notification、Server 模块文档的事实冲突；未为“凑修改量”调整正确内容。
- 对本轮 6 份修改文档的相对链接复核：共检查 56 个 Markdown 链接，未发现失效目标。分支 compare 确认相对本组起始 HEAD 仅有 7 个文档提交，包含 6 份 Markdown 修改和 1 份过期 Quant 文档删除；无代码、Migration、Schema、Golden 或 API 实现变更。
- 精确 SHA `16b1df782a2f347d9b00da40031c179f241e56c5` 的 Check Runs 查询结果为 13 项：聚合 `required-checks` queued，其余专项检查 in_progress；查询时尚无完成结论，不能标记 PASS。该 SHA 后续如有文档提交，必须对最终 SHA 重新核验。

### 2026-11-30 模块文档与代码一致性审计续作：Research / News / Platform / Web / 项目级文档

- 本组开始时远端 `repair_all` HEAD：`f2960106ab6827d2040b40059b801c724ca1a307`；未切换分支。
- Research：
  - Research 当前状态与真实代码边界一致：Context/Evidence Domain/Application/Repository 已存在，但可信 CallerRef/Purpose、Run.SystemAsOf、News Evidence 当前授权/PIT 和 Researchflow 每次 Run 消费尚未形成生产闭环。
  - 未为没有生产消费者的 Context/LLM 适配器宣称完成；FLOW-005 设计记录中的生产 Tokenizer、Owner Adapter 和 Run PIT 绑定仍按待接入处理。
- Researchflow：
  - 重写 FLOW-006 当前实现说明：Quant Risk Envelope 自动投影、Quant Decision.Validate 权威校验、RunResultFromComposed 和 Schema/Golden 已存在；完整生产 Projector/真实 Owner Facade/LLM 调用仍未闭环。
  - 审计发现 `ResultCompositionInput.RiskDecision` 仍能在没有 Quant risk Envelope 时单独提供风险结论；单测仍覆盖该路径。该路径违反“不兼容旧逻辑”执行规则，已在 Researchflow 当前状态、模块卡点和四项根因计划中登记为 R1 未关闭代码债。
  - 同步修订 DEC-PLAT-002-065 记录：原先保留的兼容入参不再视为允许的当前接口，必须删除；RunResult 二次校验需委托 Quant 权威校验。
  - 修复 FLOW-005 文档中的字面 `\\n` 换行转义。
- News：
  - 核对 Evidence Query DTO/Facade/Repository：当前实际支持 news_ids、source_refs、published_at_from/to；canonical_symbols、quality_statuses、business_time_from/to 虽存在于 DTO/Schema，但非空时 Repository 明确拒绝。
  - 当前 Evidence Query 的 business_quality_status/quality_status 为 unknown，relation_status 为 not_provided、relation_refs 为空；News 不拥有证券/行业/转载关系。
  - 重写 News 内部 API 契约，明确实际过滤能力、严格 available_at PIT、授权/快照/分页边界和真实错误码；在 News 当前状态中登记 Schema/运行时过滤不一致，后续按新 MAJOR 收敛，不伪装支持。
- Platform：
  - `internal/server/llmtransport` 已将 Platform BoundDoer.OpenStream 接入 LLM Responses Adapter；更新 Platform 流式传输文档为“A2 代码接入已实现，真实 Gateway SSE/部署验收待完成”。非流式 Gateway Probe 不作为 SSE 通过证据。
- Web：
  - 更新跨模块依赖门禁：SRV-CTR-001 已 frozen 且 Handler/Router/Web API helper 已接入；SRV-CTR-002 仍 freeze-ready；Research/News/Quant/LLM/Notification 不因此产生 Web 直连 API。
  - 修正 Web 架构中已退役的 Data API Key/localStorage 兼容描述，明确浏览器只使用 Root Server Owner Session，不恢复旧 Key 运行路径。
- 项目级文档：
  - 检查 doc 总索引、治理规范、项目总览、整体规划索引和 06-联调 README；唯一权威来源关系一致。
  - 修复部署说明中的字面换行转义。
  - 核心项目入口、各模块 README 与本轮修改文件的相对链接检查未发现失效目标；这不是全仓 214 份 Markdown 的逐篇语义审计。
- 本组仅修改 Markdown、更新决策记录并删除一份已过期重复 Quant 分析文档；未修改 Go、JS、Migration、Schema、Golden 或运行时 API 契约文件。已确认的代码债已明确登记，但本轮未执行代码修复。
- 本组测试/CI 状态：文档修改不运行 Go 测试；之前 SHA 的 13 项 Check Runs 不能覆盖本组后续提交。需对最终 SHA 单独查询；没有结果时记录 `not_run`，不沿用历史 PASS。


### 2026-11-30 Researchflow R1 / News Evidence Query 收敛（代码与CI验收完成）

- 本组起始 HEAD：`94e5e3bd423dd71b94054196e8700f61a4d5584d`；执行期间始终只更新 `repair_all`，未切换分支。
- 最终代码核验 SHA：`45ae1f3d8791c5c6254d8c67ad29ed657ca9ba4b`；该 SHA 的 13 项 GitHub Check Runs 全部 completed/success。
- Researchflow R1：
  - 删除 `ResultCompositionInput.RiskDecision` 独立入参、Researchflow 平行 `ValidateRiskDecision` 校验器及旧测试路径。
  - Composer 只从唯一 Quant `result_type=risk` Envelope 投影风险结论；先构建全部 Quant Result/Snapshot 引用集合，再执行引用闭环，拒绝多个 risk Envelope。
  - 风险 Payload 交由 Quant `risk.Decision.Validate` 校验，并要求 Payload.SystemAsOf 与 Envelope.SystemAsOf 一致。
  - RunResult 再执行 Quant Registry 精确校验，要求风险结果可用，并重新投影与 Composed RiskDecision 比对；无 Envelope、多个 Envelope、无效/不可用 Payload 和被篡改投影均 fail-closed。
  - TDD 红灯证据：SHA `5ccbce1b0cc1ee49912381b32aaa219bd676182a` 的 Researchflow module check 在 `TestResultCompositionInputHasNoStandaloneRiskDecision` 失败，证明旧字段仍存在；修复后 Researchflow module tests/race/vet 通过。
- News Evidence Query：
  - ListEvidenceRequest 发布 2.0.0 MAJOR；当前 DTO 只保留 Repository 已实现的 `news_ids`、`source_refs`、`published_at_from/to`。
  - 删除未实现的 `canonical_symbols`、`quality_statuses`、`business_time_from/to`；同步更新 Repository、Cursor filters fingerprint 和 MariaDB 集成测试。
  - 新增 2.0.0 Schema/Golden，拒绝已删除字段；1.0.0 Schema/Golden 保持冻结不变。Cursor 指纹只绑定当前四项过滤，旧指纹 Cursor fail-closed。
  - DEC-PLAT-002-078、PLAT-002 登记簿 0.2.71、News API 契约和版本变更记录已同步。
- 过程中的失败及修复：
  - vet 揭示 Cursor fingerprint 仍引用已删除字段，已同步收敛；
  - MariaDB Repository 集成测试仍试图构造已退役字段，已删除过期断言；
  - 新 Schema Golden 测试发现 `published_at_to` 正则缺少秒字段，已修正；
  - RunResult 测试断言未计入新风险 Envelope，已更新 QuantResultRefs、Limitations 和不可用结果断言。
- 最终 SHA 验收：Required checks、Root Go test suite、Integration CI、Researchflow module format/tests/race/vet、WorkerStore、News/Research/Researchflow/Notification/Market-data MariaDB 集成及 Docker Compose/Image 校验共 13 项全部 success。
- 变更范围仅限 Researchflow resultvalidation、News Evidence Query/Storage/Cursor、相关测试、NEWS-CTR-001 Schema/Golden 和必要文档；未修改其他业务模块、Migration 或旧数据兼容逻辑。
- 通过 GitHub compare patch 检查本组新增行无尾随空白；本轮没有本地工作树，`git diff --check` 命令本身记为 `not_run`，不冒充已执行。


### 2026-11-30 文档优先门禁恢复

- 用户明确要求先完成文档治理，再处理架构问题。本阶段不修改 Go/JS 业务代码、Migration、Schema 或运行时契约。
- 将 D0 从 DONE 更正为 IN_PROGRESS：此前完成的目录清理和链接检查不等于全仓语义一致性审计完成。
- 根目录 README 已统一指向 `AGENTS.md` 与 `doc/README.md`，避免根目录维护第二套零散文档入口。
- 修正 Researchflow 架构说明：Researchflow 自有 Worker/Scheduler/Lease/Fencing 等工作流执行机制；Platform 只提供公共技术原语，不提供通用 Task Runner。将目标研究阶段与当前已装配生产 Stage 分开描述。
- 修正 Server/Researchflow 当前状态和 PLAT-002 登记簿中结果读取路由的条件注册语义；明确该路由只返回授权领域结果投影，不是完整 RunResult 报告。
- Researchflow 完整报告、Risk PIT、Worker 原子提交边界和 Data 大型文件/Bootstrap 架构整改均标记为 `ON_HOLD_DOCS`。D0 完成前不得启动这些架构代码整改。
- 本组只修改 Markdown；未修改 Go/JS、Migration、Schema、Golden 或运行时 API。文档链接、反向引用、最终差异和最终 SHA 的验收仍待完成；CI 在最终文档提交后统一核验。


### 2026-11-30 文档语义审计补充：Researchflow / Quant / Server

- Researchflow 依赖文档仍保留 11 月 18 日的旧状态：把 `news.search_candidates` 写成唯一生产 Stage，并称 Data/Research/Quant/LLM 均未有生产 Stage。该内容与当前 Server Bootstrap 和 Researchflow 当前状态冲突。
- 已将 Researchflow 三份依赖文档更新到当前代码基线 `45ae1f3d8791c5c6254d8c67ad29ed657ca9ba4b`：统一记录 News Search、News Feed Collection、Quant SMA20、Factor、Trend、Risk 的当前装配边界；区分 Research Context/LLM 尚未闭环的生产消费者。
- 同一组文档曾把 News Search 的 `missing_fields` 重复项校验列为未解决差异。核对当前 `internal/news/stage/search_candidates_validation.go` 后确认代码已拒绝重复值，与 Schema `uniqueItems: true` 一致；已从当前阻塞清单移除该过期问题。
- Quant 跨模块依赖文档曾称 Quant Application 只有 GetResult、没有 Indicator/Factor 计算 Facade，与当前 SMA20/Factor/Trend/Risk Stage 生产装配事实不一致。已更新现有生产能力与尚未解锁的通用 OHLC Decimal/新增计算能力边界，代码核验基线为 `2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`。
- Server Data Owner 策略管理提案遗漏当前已注册的 Order Book Facts 路由。核对 `router.go` 与 `data_policy_http.go` 后，已补充该路由，并明确领域代码虽登记 Limit Pool Policy Ref，但当前 HTTP Handler 尚未注册对应路由；SRV-CTR-003 仍是 DRAFT，不宣称已冻结。
- 本组只修改 Markdown；未修改 Go/JS、Migration、Schema、Golden 或运行时契约。D0 仍为 IN_PROGRESS；全仓其余专项文档、反向引用和最终链接审查尚未结束，架构代码整改继续保持暂停。


### 2026-11-30 文档语义审计补充：Platform / Quant / LLM / 项目契约

- Platform 安全设计文档原有多处“Server A2 尚未接入”“首次设置依赖一次性部署 Secret”“不提供 HTTP 强制重设”等描述，已被 SRV-CTR-002 1.2.0 和当前实现取代。已重写 `doc/platform/18-Web登录与Session安全原语设计.md`，当前只保留 Platform 原语、Server Session 中间件、同源设置/强制重设、Cookie/CSRF 和部署验收边界；历史逐 SHA CI 记录不再堆积在架构说明中。
- Platform/Server/Researchflow 的执行所有权已统一：Platform 不提供旧 Analysis HTTP API 或业务 TaskQueue；Researchflow 拥有 Run/Stage/Attempt、Scheduler、Worker、Lease/Fencing、Retry/Deadline/Recovery；Server 是唯一 HTTP 宿主和 Composition Root。同步修正 DEC-PLAT-002-005。
- DEC-PLAT-002-017 已从“等待 Server/Web 集成”的旧状态改为当前 Owner Session 安全决策，按 SRV-CTR-002 1.2.0 对齐首次设置、显式强制重设开关、Cookie Path=/api、CSRF 恢复和身份隔离；实现进度回归各模块当前状态文档。
- DEC-PLAT-002-023 原先把 `Stage.output_ref` 描述成 Quant ResultRef，和 Researchflow Stage Output Storage 实际资源身份冲突。已修正为：Stage.output_ref 指向 Researchflow 不可变 Stage Output 资源；其中的 `result_id` 才是 Quant Result Manifest 身份，二者不得混用。
- Researchflow Stage Output 实施记录曾保留“当前没有任何业务 Entry”的早期状态，已更新为当前 6 组 Registry：News Search 1.0.0、SMA20 1.1.0、News Feed 1.2.0、Factor 1.3.0、Trend 1.4.0、Risk 1.9.0。
- Risk 文档原先把 RiskDecision 直接称为 Run 硬门禁结果。已核对 `quant.risk` Template 的 `RequiresHardRiskGate=false` 与 Server HardRiskGateRegistry 未启用事实；现行文档统一区分 RiskDecision 领域判断与 Run 级 `gate_type=hard_risk` 门禁，明确当前 Run 级门禁尚未启用。
- LLM 文档曾称 Server 尚未构造 Provider Adapter；已核对 `researchflow_execution_composition.go`，Server 已完成配置/Secret/DestinationPolicy/ResponsesAdapter 构造并保存到 Execution Composition，真正缺口是 Researchflow 尚无 ModelRequest/Generate 调用点。同步更新 LLM、Server 和跨模块卡点文档。
- SRV-CTR-002 实际版本为 1.2.0，PLAT-002 曾登记为 1.1.0；已对齐登记簿。PLAT-002 统计曾把第 3 节 deferred 重入索引重复计入，后续已按第 2 节总表纠正为 46 条记录（45 项有效、1 项 retired），最终状态统计见本文件后续补充记录。
- Quant 阶段 2.2/2.3 影响分析中保留的“零生产调用”“仅三条 Run 路由”“旧 Analysis API 仍存在”等表述属于当时调查原貌，已在文首明确标注历史 SHA/日期范围，并从 Quant 当前设计索引移入“历史影响分析”栏目；修复其对迁移盘点和主控文档的错误相对引用。
- 本轮还修正 Quant 卡点中已删除的 Risk Stage 设计文档链接，改指向现行 Risk 可交易性规则与 Run 级硬门禁边界文档。
- 本组只修改 Markdown；未修改 Go/JS、Migration、Schema、Golden 或运行时契约。D0 继续 IN_PROGRESS；完整反向引用与全仓剩余专项文档核对尚未结束，所有架构代码整改保持暂停。


### 2026-11-30 补充核验：Quant Risk 评估时点

- 复核原“Risk Service 使用系统 UTC 墙钟”的审计记录后，确认该结论不符合当前代码：`quant_risk_stage.go` 将 `request.SystemAsOf` 传入 Risk Stage；`create_risk.go` 调用 `EvaluateTradabilityDecision` 时将同一 Run.SystemAsOf 同时用于 `evaluated_at` 与 `system_as_of`。
- 已将该项从待整改问题改为 VERIFIED，不再把它列为架构缺陷。真实交易状态/盘口/涨跌停池快照的 PIT、覆盖率和目标环境证据仍未全部完成，保留为单独的数据验收事项。


### 2026-11-30 文档治理补充：契约决策与跨模块状态核对

- 项目级决策记录发现真实重复编号：原 DEC-PLAT-002-054 同时用于 UTC 时间边界与 Data 并入 Root Server。保留时间决策为 DEC-054，将 Data Owner Session/独立服务退役决议迁为 DEC-079，并更新 PLAT-002 的 DATA-CTR-006、SRV-CTR-002 引用；DEC-041 的旧 Data X-API-Key 远程兼容决议标记为 superseded。当前决策编号已检查为 64 条、无重复。
- PLAT-002 总表与第 3 节延期项索引会重复出现 4 个 deferred ID；这不是重复 CTR。按第 2 节总表实际核算为 46 条记录：45 项当前有效（38 frozen、4 deferred、2 not_applicable、1 freeze-ready）和 1 项 retired。已同步修正登记簿顶部统计与 contract README，并明确第 3 节只是 deferred 重入条件索引。
- DEC-064 原决策背景仍写“Server HTTP 没有结果读取消费者、只有三条路由”，已标注为 2026-11-27 历史背景，并补充当前 1.1.0 条件注册 /results 的语义：只读授权 Quant 领域结果，不是完整 RunResult 报告。
- 完整报告资源的跨模块事实已统一：FLOW-CTR-005 内部 Run Schema 的 optional result_ref 不等于 Server HTTP DTO 字段；Server Run DTO 仍只投影 result_summary_ref。已同步到 PLAT-002、Server/Researchflow/Web 当前状态和四项根因计划。
- 进一步核实 Quant Risk 评估时点：Risk Stage 将 Run.SystemAsOf 传给 Quant，CreateRiskService 用该值同时生成 evaluated_at/system_as_of；原“使用系统 UTC 墙钟”的问题已改为 VERIFIED。仍待验收的是真实事实快照 PIT/覆盖率，不再重复登记评估时点缺陷。
- 更新 Web 架构文档基线为 repair_all @ 2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5，删除不再可信的 feat/web 文件数/行数快照；Market Data 架构决议删除旧 M1-M6 进度快照，进度回归模块状态文档。
- LLM Gateway 手册已区分独立 llm-gateway-check 的真实 Generate 探测与 Researchflow Run Stage 真实消费者；前者不启动 Root Server，也不代表后者已接通。
- 文档链接抽查确认新增/修改的关键链接目标存在，包括 SRV-CTR-001/002、旧 Analysis 退役与 WebUI 迁移盘点、Risk 当前边界、模块状态和主控文档。该抽查不替代全仓反向引用检查。
- D0 仍为 IN_PROGRESS；架构代码整改保持 ON_HOLD_DOCS。当前本轮修改均为 Markdown，未修改 Go/JS、Migration、Schema、Golden 或运行时契约。


### 2026-11-30 文档治理补充：Data 身份契约与规则版本

- GOV-005 的 Data 目录所有权原仍允许未来以 Remote HTTP Adapter 承载远程部署，与已接受的单体架构冲突。已改为 Data 只作为 Root Server 进程内模块；不保留独立 Listener、Remote Adapter、Data API Key、双 upstream 或回滚兼容路径。未来若出现外部 Data 服务需求，必须另行评审，不作为默认架构选项。
- GOV-CTR-006 原 Data Principal 映射和 Contract Test 仍以 API Key/Remote Adapter 为输入。已改为 Root HTTP 的 Owner Session/受控 Owner Bearer，或可信进程内 Service Principal；删除旧 Data API Key 认证路径表述，并同步更新 DATA-CTR-008 的决策引用。
- 项目级契约决策记录中原 DEC-041 的 Data API Key 远程兼容规则已标记 superseded；Data 身份迁移决议统一为 DEC-079。GOV-005、GOV-CTR-006、PLAT-002 与 Data/Server 架构说明现在采用同一边界。
- PLAT-002 总表第 2 节为 46 条记录（45 项有效 + 1 项 retired）；第 3 节是 4 项 deferred 的重入条件索引，不能重复计入 CTR 数量。当前有效状态为 38 frozen、4 deferred、2 not_applicable、1 freeze-ready。登记簿版本已从 0.2.71 升为 0.2.72，并同步 contract README。
- 当前已检查 PLAT-002 第 2 节 CTR ID 无重复、项目级决策 ID 无重复；DEC-054 仅保留 UTC 时间决策，Data 身份决议为 DEC-079。
- D0 仍为 IN_PROGRESS；以上均为文档修正，没有改动 Data/Server/Platform 运行时代码。架构代码整改继续保持 ON_HOLD_DOCS。


### 2026-11-30 文档治理补充：模块索引与历史实施记录分层

- Quant README 已将 12～18 号阶段影响分析统一移入“历史影响分析与实施记录”；其中 12 号的 Step 1a 待实施状态已明确为历史，17/18 号不再与当前 Risk/AsOf 规则并列。修复已退役的 Quant 11 号 Risk 文档引用，当前卡点只指向 09 号现行边界文档。
- Researchflow 的 03 号早期 FLOW-006/007 决议和 04 号 Application Port 逐步落地补充，含旧 Analysis 路由、`http_routes=false`、旧待办等历史状态，已加历史边界并从当前设计索引移入历史记录；稳定状态机规则仍以当前设计/项目决议为准。
- LLM 的 2026-11-05 Gateway 静态协议盘点与早期 JSON/SSE Fixture 清单已标注历史快照并移入历史索引；Provider Port 契约改为引用 PLAT-002，Adapter/Platform 文档更新为当前 Schema/Golden/自动化测试已实现、真实 Gateway E2E 与 Researchflow 消费者仍未验收。
- Notification 的 2026-11-12 Fixture/L2 验收清单已标注为历史 SHA 快照并从当前领域设计索引移出；当前投递 Worker、真实渠道和 MariaDB 组合状态仍以 Notification/Server 当前状态与依赖卡点为准。
- Data Provider Runtime Acceptance Log 已明确为截至 2026-11-12 的真实请求证据账本，不再把旧 SHA/CI 说成当前状态；Market Data 模块化单体迁移文档更新到当前代码核验基线 2b578，并将旧迁移 SHA/CI 保留为历史验收证据。
- Research Context/Evidence 字段语义文档的 2026-11-18 状态改为历史快照；Research 架构与当前任务状态明确分开，当前 Server CallerRef、Context Owner Authorizer、真实 Evidence PIT 和实体主数据阻塞以 Research 当前状态为准。
- D0 仍为 IN_PROGRESS；本轮继续只改文档与索引，没有修改 Go/JS、Migration、Schema、Golden 或运行时契约。架构代码整改保持 ON_HOLD_DOCS。


### 2026-11-30 文档治理补充：索引链接与旧路径核查

- 已逐一复核各模块 README 的导航职责和关键目标文件；Data README 发现 Freshness SLA、Provider Fallback 两个 Markdown 链接目标含未编码空格，已改为 `%20`，并对该 README 的全部文件链接目标执行存在性核验，无缺失。
- Quant、Researchflow、LLM、Notification 的历史分析/验收文档已从当前设计索引移入历史栏目；其 README 仍保留可追溯入口，历史状态不再冒充当前实现状态。
- 对当前权威入口、模块当前状态、模块卡点、契约登记簿和主要架构文档执行旧路径扫描，未发现指向已退役契约状态清单、Quant 11 号 Risk 文档、Platform 17 号文档或旧 Analysis API 的现行引用。历史决策正文中保留的旧行为只在明确标注历史/已取代的范围内保留。
- 本轮可验证的链接与反向引用范围以模块 README、当前权威文档和已修改文件为主；GitHub 代码搜索只覆盖默认分支，不能据此宣称已完成整个 repair_all 分支全部历史 Markdown 的全量反向引用扫描。因此 D0 仍保持 IN_PROGRESS，不提前启动架构代码整改。


### 2026-11-30 文档语义审计补充：模块依赖、Research Context、Owner API 与历史材料

- 本轮继续核对 Data、Quant、Research、Researchflow、Server、Platform、LLM、Notification、Web、News 的 README、模块总规划、当前状态、架构、依赖和说明文档；没有把 README 的描述直接当作代码事实。
- Data 跨模块依赖文档仍保留旧 `feat/data` 同步判断、旧 SHA 和历史 Integration CI Run，已按当前 Root Server 模块化单体架构重写。现行口径明确 Data 与 Root Server 同进程、Server 是唯一 HTTP/Composition Root、Platform 提供公共原语、Data 拥有领域事实与 Migration Definitions；DATA-CTR-005/007 的 deferred 边界保留。
- DATA-CTR-005/007 解阻方案头部曾将旧 SHA 和 `IN_PROGRESS_DESIGN_REVIEW` 作为当前状态，已改为历史问题发现基线；当前状态只引用 Data 当前状态与 PLAT-002。旧问题发现内容已逐段标记历史，避免把已实现的 Close Series Snapshot/Calendar 能力重复登记为缺口。
- Research Context 存在重要契约缺口：`Quant-Research公开DTO字段级契约.md` 明确是设计输入，不是冻结 Schema；PLAT-002 的 FLOW-CTR-003 只冻结 Run Execution Context/`system_as_of` 传播，且明确 ResearchContext 独立 Schema/Port 字段映射尚无单一权威定义。已在 Research 架构与 Context/Evidence 消费说明中明确该边界，禁止把设计稿当作已发布接口。
- LLM 消费者依赖文档曾称 Server Provider 装配仍未完成，与当前 `researchflow_execution_composition.go` 不符。已对齐：Server 已构造并注入 ResponsesAdapter；真实缺口是 Researchflow ModelRequest/Generate 消费者、Run 上下文/Deadline/取消传播和真实 Gateway 验收。
- Server Owner 策略管理提案是 DRAFT，但当前代码已注册 DailyBars、Security Status Facts、Order Book Facts 三类策略路由；Limit Pool Facts 路由尚未注册，且多数据类 OpenAPI/Schema/Golden 尚未齐备。已将 README 和提案状态改为“部分路由已有实现、完整契约未冻结”，不再描述为完全未实施。
- SRV-CTR-001 基础 Run API 仍为 1.0.0，授权领域结果读取为 additive 1.1.0；已同步契约文档头和 OpenAPI info.version。SRV-CTR-002 1.2.0 仍为 freeze-ready，已同步 Owner Session OpenAPI info.version=1.2.0，DTO Schema 自身版本保持独立。
- Notification 原始 00 执行记录仍保留大量有审计价值的历史测试/失败细节，但其中“当前进度”措辞会与当前状态冲突；已改为截至 2026-11-18 的历史快照，并明确当前状态唯一入口。
- Quant 总体设计曾继续引用当前仓库已不存在的 `go-core/**`、`services/market-data/**`、`python_bridge/**` 和 `internal/analysis/**` 旧资产盘点。逐项尝试核对后确认这些文件路径在当前树均不存在，已删除过期迁移盘点章节；同时将首批 Factor 名称修正为真实注册的 `ma20_distance`、`momentum_5d`、`momentum_20d`。
- Risk 语义继续统一：Quant RiskDecision 的 reject 是不可被评分/LLM/UI 改写的领域结论；当前 `quant.risk@1.0.0` 的 `RequiresHardRiskGate=false)，Run 级 `gate_type=hard_risk` 尚未注册。已同步项目总览、Web 任务规划/架构、Quant 设计、Researchflow 状态/状态机和主控。
- Server/Researchflow 当前状态文档中的 CI 证据曾将业务代码核验 SHA 与后续文档提交 SHA 混写；已修正为分别记录代码基线、上一轮实际验收 SHA 和后续 D0 文档提交未验收状态，避免把旧 SHA 的 PASS 移植为当前文档 HEAD 的验收结论。
- 本组只修改 Markdown/YAML 文档描述；未修改 Go/JS、Migration、Schema/Golden 或运行时 API。D0 仍为 IN_PROGRESS：全仓剩余专项文档的逐项语义核对、全量正反向引用检查和最终差异验收尚未完成；架构代码整改继续 ON_HOLD_DOCS。


### 2026-11-30 文档语义审计补充：SRV-CTR-001 / SRV-CTR-002

- 对照 `internal/server/bootstrap/researchflow_execution_composition.go` 与各 Workflow Template Builder，发现 SRV-CTR-001 的请求示例仍使用已退役模板引用 `news.search`，首期说明仍称 News Search 是唯一已注册模板。已将示例切换到当前 `news.search_candidates` + Request Schema 1.1.0，并按实际 Composition 条件记录 News Search、News Feed、Quant 单 Stage 与 `quant.research` 组合模板；明确模板集合随部署前置条件变化。
- SRV-CTR-001 结果读取段曾声称 Server 未构造 News `GetEvidence` 读取器。当前 Composition 已构造内部 News Evidence Reader，但公开 `/results` DTO 仍只投影 Quant `GetResult`；现已准确区分内部读取依赖与 HTTP 对外响应范围。
- SRV-CTR-002 路由认证矩阵仍称旧 Analysis/兼容管理路由继续存在，与当前 Router 不注册旧 Analysis 路由的事实冲突；已改为明确无兼容、回退或重新注册路径。
- 核验范围：当前 Server Composition、News Search/Feed Template Builder、Quant SMA20/Factor/Trend/Risk 与组合 Template Builder、Owner Session Router。仅修改契约文档和本主控记录；未修改 Go、Schema、Golden 或运行时接口。
- D0 仍为 IN_PROGRESS；仍需继续完成其余专项文档语义核对、全仓链接/反向引用检查和最终验收。本组不启动架构代码整改。


### 2026-11-30 文档语义审计补充：Platform Bearer 与 Data 迁移历史边界

- 对照 `internal/platform/security/security.go`、`internal/server/config/security.go` 和当前 SRV-CTR-002，确认旧 Platform 安全设计文档将 Owner Bearer 当作唯一 Owner 身份，并混入旧后台任务身份、旧 Web Session 初始化流程及过期 Cookie/CSRF 设计。已将 `doc/platform/03-安全认证与ServiceKey设计.md` 收敛为 Bearer Authenticator/ServiceCredential 专项；明确 Owner Session 由 Server 独立认证链处理，并链接 SRV-CTR-002 与现行 Platform Session 设计。
- 同步更新 Platform 架构表中的身份认证口径：浏览器 Owner Session、运维 Owner Bearer、服务间 Service Bearer 三条路径分离。
- Market Data 迁移记录仍把旧 `/api/v1/analysis/*` 路由列为当前路由，并在 M3 写“向 Analysis 注入 Application”，同时将 Go/Python parity 留作当前阻塞。已将该文档明确改为截至 2026-11-19 的历史迁移记录；旧路由仅作为历史快照标注已退役，当前 Data/PIT/Provider 进度统一回到模块当前状态文档。
- Data README 将该迁移文件从一般迁移入口改标为历史记录；当前模块实现和架构决议仍分别由 Data 当前状态及 Market Data 最终架构决议维护。
- 本组只修改 Markdown；未修改 Go、Schema、Golden、Migration 或运行时契约。D0 仍为 IN_PROGRESS，后续继续检查其余专项设计文档与全仓链接/反向引用。


### 2026-11-30 文档语义审计补充：时间服务历史与 Quant/Research 设计边界

- Platform 时间服务文档的第 6 节仍把 Server 统一 Service 注入、LLM Clock 适配和部署 NTP 诊断作为无时点的“后续任务”，容易与当前状态文档冲突。已明确该段属于时间服务切片的历史实施记录；当前待办只以模块状态/RepairAll 主控为准，保留 UTC、IANA 时区、MariaDB 权威时钟和单调时钟等稳定规则。
- Research Context/Evidence 说明中的 RSC-004 小节仍把 2026-11-09 的旧 Data 分支和 `internal/analysis/app/ports.go` 调查写成无历史边界的当前依赖核查；已明确标注历史时点，防止被误认为当前依赖或旧 Analysis 恢复依据。
- Quant 总体设计包含 Market/Industry/Strategy/Backtest/Evaluation 等目标子系统，容易被误读为已实现能力；已在文首声明这是目标领域设计，当前生产能力只以 Quant/Server 当前状态和真实代码为准。
- 本组只修改 Markdown；未修改 Go、Schema、Golden、Migration 或运行时契约。D0 仍为 IN_PROGRESS，继续完成剩余文档语义核对和链接/反向引用检查。


### 2026-11-30 文档治理补充：全仓 Markdown 相对链接扫描

- 基于 `repair_all` 当前 Git Tree 的 213 份 Markdown 文件，对文档内联 Markdown 相对链接逐份解析并核对目标文件/目录是否存在；发现 1 处断链：GOV-005 模块治理规范误用 `../../../contract/`，目标应为 `../../contract/`。
- 已修正该链接。其余已扫描 Markdown 内联相对链接目标均存在；此前检查的 16 份模块 README、模块当前状态、模块卡点、契约入口和本轮修改文档也均未发现其他缺失目标。
- 本扫描验证仓库内相对链接目标存在性，不验证外部 URL 可访问性，也不验证锚点标题是否存在；没有在本组移动/删除文件。旧文件反向引用问题通过全量现存 Markdown 链接扫描体现为缺失目标检查。
- D0 仍为 IN_PROGRESS：语义审计还需覆盖剩余专项文档；最终差异与精确 HEAD 的 CI 尚未验收。


### 2026-11-30 文档治理最终收口

- 核验分支：`repair_all`；收口前 HEAD：`544a042efe0f8b58187dd01129a712fdaa01a950`。
- 当前文档树：`doc/` 下 213 份 Markdown；全仓共 221 份 Markdown（其余 8 份为根级/工作记忆文件）。
- 本轮完成项目入口、模块 README/总规划/当前状态、关键架构与依赖、项目级契约/决策、Server API 契约、旧 Analysis 退役清单及历史材料边界复核。
- 之前对全仓 213 份项目 Markdown 的相对链接扫描已修复唯一断链；最终变更的 2 份主控/治理文档再次检查 6 处相对链接，目标全部存在。
- 代码问题状态已更新为事实：RiskDecision 平行兼容入口与 News Evidence 查询过滤不一致均已在 `45ae1f3d8791c5c6254d8c67ad29ed657ca9ba4b` 修复，不再列为待办。
- 收口前 SHA `544a042efe0f8b58187dd01129a712fdaa01a950` 的 GitHub Actions 13 项 Check Runs 全部 completed/success；本次收口提交生成的新 SHA 需独立检查 CI。
- 本轮只修改 Markdown，不修改业务代码、Migration、Schema、Golden 或运行时契约。D0 状态：`DONE`。


## 2026-11-30 Server 模块治理记录

- 审计基线：`4a03e5733dad3eb39daa36523a731d284493a7ed`；治理后最新基线：`e9005ebbb19d085470ba7bbea3879517e5bc923a`。
- 已完成第一组边界收敛：新增 News、Quant、Research、Researchflow、Notification 模块 Bootstrap 契约；Server 通过契约注册模块 Migration，News/Quant/Research/Researchflow Schema 校验也由模块 Bootstrap 暴露。
- 本组提交：`91cdd0a9`（模块契约骨架）及 `c0392171`（Root 调用模块契约）。两次提交作为一个逻辑工作组审查。
- 尚未完成 Server 实现细节解耦：Researchflow Stage/Registry/Repository 装配、Data Provider Egress、模块 Repository 构造仍存在直接依赖。
- 本组未修改领域规则、Migration SQL、Schema、Golden 或业务行为；本地 Go 测试未执行；格式修复及冗余依赖清理后的最新 SHA `e9005ebbb19d085470ba7bbea3879517e5bc923a` 尚未取得 Check Runs 结果；前一 SHA 的 `required-checks` 因冗余 import 失败，已修复并重新提交，状态不得记为通过。


### 2026-11-30 Server 治理：Data 共享资源适配归属

- 起始分支/HEAD：`repair_all` / `3ed73d4b7c4a59f76599e26696310a41f2b83731`。
- 已通过 GitHub Objects API 在当前分支创建代码提交：`8c1b8a95c799902a22b6653b5cff6d33cba39902`。
- Data Bootstrap 新增 `NewWithResources`，内部创建借用 Root DB/Redis 的 Data Repository Store 与 Cache Adapter；Server 不再直接依赖 Data 的 `repository`、`cache` 包构造适配器。
- 生命周期所有权未改变：Root 继续持有并关闭共享 DB/Redis，Data Module 仅借用。
- 新增缺少共享 MariaDB 时的 Bootstrap 拒绝测试。尚未执行本地测试；提交 SHA 的 GitHub Actions 尚待触发/确认。
- 下一组仍需处理 Server 逐个了解 Provider、URL、能力开关和专用 Egress 字段的问题；TCP 出口安全能力需先核对 Platform 现有抽象，再作跨模块改造。


### 2026-11-30 Server 治理：Data Provider Egress 装配收敛

- 代码提交：`b4923348220d5120f9417648dee6d8cb8e79a927`；随后修复提交：`ff488c99d9ae3074ff1511f797888705c12e9735`。
- Data Bootstrap 通过通用 `BindHTTPDestination` / `BindTCPDestinations` 回调请求 Root 受控出口，并在模块内部根据 Provider 配置、能力开关和端点 URL 创建专用执行器。
- Server 不再逐个维护 Eastmoney、Hithink、Tencent、Sina、Yahoo、NetEase、Tushare、TickFlow、Pytdx、BaoStock、Xueqiu 等 Provider 的启用判断、URL 选择和能力组合。
- Platform HTTP Client 的目标地址校验仍由 Root 资源提供；TCP DNS/IP 公网校验实现暂时仍留在 Server 的 Data 装配代码中，下一步需抽取为 Platform 通用 TCP 出口能力。
- Data Bootstrap 的 Dependencies 仍保留 Provider 专用执行器字段，虽然 Root 不再设置这些字段；下一步应将它们收敛为模块内部私有装配类型，避免暴露过宽的模块契约。
- 本批尚未取得精确 HEAD 的 GitHub Actions 验收结果；不得将上一批 `059b3203` 的 Required checks 通过结果视为本批通过。


### 第三组：Platform 通用 TCP 受控出口

- 新增 `internal/platform/tcpclient`，统一提供 TCP 目的地址精确白名单、端口校验、DNS 逐连接解析、所有解析结果公网 IP 校验、连接超时和 TCP 网络类型限制。
- `server/resources.Resources` 统一创建并持有 Platform TCP Client，提供通用 `BindTCPDestinations` 绑定入口，并在资源关闭后拒绝新绑定。
- Data 负责 Pytdx 默认端口和 BaoStock 端点格式等 Provider 配置语义；实际 DNS/IP 安全校验已由 Platform TCP Client 执行。
- Server 的 Data Egress 文件现只装配通用 HTTP/TCP binder，不再实现 Provider URL 选择、TCP DNS/IP 校验或 Provider 能力判断。
- Data Bootstrap 的 Provider 专用 HTTP/TCP 执行器字段已改为私有字段；Root 仅提供通用 binder。
- 新增 Platform TCP Client 的策略、DNS 混合公网/私网拒绝、目标 IP 固定和网络类型测试；新增 Resources TCP binder 生命周期测试及 Data generic binder 测试。
- 当前代码提交：`2c20078f7b67e45db4f3fa6c9df7a206092c238c`。本地 gofmt/go test 未执行，精确 SHA 的 GitHub Actions 结果待确认。


### 2026-11-30 Server 边界治理验收记录

- 当前代码基线：`cece73c1872808b8a4fca09b6e10bcad6e970fb8`（`repair_all`）。
- Data 共享 Repository/Cache Adapter 构造已收回 Data Bootstrap；Root 只传共享 DB/Redis。
- Provider 专用端点、能力开关、HTTP/TCP Adapter 装配已收回 Data Bootstrap；Provider 专用 Dependencies 字段已私有化。
- Platform 新增通用 TCP Client；DNS 解析、IP 公网校验、TCP 目的地址 allowlist 和连接超时由 Platform 负责。Server 只绑定通用 HTTP/TCP 出口。
- 资源所有权保持：Root 创建/关闭共享 DB、Redis、HTTP Client、TCP Client；Data 借用 DB/Redis，不关闭 Root 资源。
- GitHub Actions 对代码基线 `cece73c` 的 Required checks、Go test suite、Integration CI、Live provider probe 均为 success；Required checks 中 gofmt、go vet、go test、Web check/test、Python contract test 均通过。
- `.github/workflows/required-checks.yml` 增加 gofmt 失败时输出格式差异，提升 CI 诊断信息。
- Server 对 News、Quant、Researchflow 的实现依赖泄漏仍未完成治理。已确认重点集中在 `researchflow_execution_composition.go`、News/Quant Stage 装配和 Server 直接构造各模块 Repository/Adapter；下一组应先收敛 Researchflow、News、Quant 的模块 Bootstrap/Application 契约，不通过简单搬文件制造假解耦。


### 2026-11-30 Researchflow Runtime 生命周期边界收敛

- Researchflow Bootstrap 接管 Worker、WorkerPool、Scheduler、Deadline/Cancellation/Expired Attempt 扫描器、Run Finalization 组件及周期扫描/启停等待。
- Server 仍负责 Root Composition：提供共享 Repository、Clock、ID Generator、Stage Executor、Output Registry，并注册 Runtime Lifecycle。
- Quant service identity 仍由 Server 在 Stage Executor 边界注入；Provider 能力预检仍使用 Server 已装配的 Provider 信息。Researchflow Bootstrap 不依赖 Server Config、Platform Principal 或 Quant Stage 类型。
- Researchflow Bootstrap 暴露的是进程内 Runtime 契约，不暴露 HTTP API；HTTP 路由仍由 Server 注册。
- Runtime 单元测试迁入 Researchflow Bootstrap；Server 保留 Quant service identity 注入测试。
- 本组 CI 状态在最终提交 SHA 上单独核验；未取得结果前标记为 not_run。


### Researchflow Persistence 构造边界收敛

- Researchflow Bootstrap 新增 Persistence Factory，负责创建 MySQL Run Repository、Template Registry、Database Clock 和 Stage Output association reader。
- Server Execution Composition 通过模块公开 Application Port 使用上述能力，不再导入 Researchflow Storage 创建具体对象。
- Researchflow Notification Outbox Relay 复用 Execution Composition 的同一个 Run Repository，不再额外创建第二个实例。
- 本组目标是消除 Server 对 Researchflow Storage 的直接依赖和重复 Repository 装配；News/Quant Repository 与 Stage 适配器尚未收敛。
- 测试和 CI 状态以本组最终提交 SHA 为准。


### News Repository Bootstrap 边界收敛

- News Bootstrap 新增 Repository Port，封装 News MySQL Repository 创建；Server 不再导入 News Storage 包。
- Feed Collection、News Evidence、Researchflow Evidence、Research News、Retention 和 Diagnostics 共用同一个 News Repository 实例。
- Research News Composition 移除自身重复创建的 News Repository，避免重复 SQL Adapter 实例。
- 该批只收敛 Repository 所有权和实例复用；News Application Service/Stage Adapter 与 Quant Application/Repository/Stage 仍在后续治理范围。
- 验收结果按该组最终提交 SHA 记录。


### Quant Repository 与授权读取装配边界收敛

- Quant Bootstrap 新增 ResultRepository Port/Factory，统一创建一个 MySQL Result Repository，四个 Quant Stage 共用该实例。
- Quant Bootstrap 负责装配精简 Result Reader、必要的 Access Auditor 和 GetResult Application Service；不再装配 Result Access Policy Store。
- Server 只传入 Researchflow Run↔Result Association Verifier、可信 Worker Principal Resolver 和共享 DB；不再直接创建 Quant Storage Adapter。
- 本次不改变 Quant 授权、审计、结果内容寻址和 Stage Output 语义；Quant Stage Adapter、Registry、Template 与 Data Snapshot 适配仍在 Server 组合，后续继续收敛。
- 本组测试和 CI 状态按最终提交 SHA 记录。


### 2026-11-30 News 保留期 Worker 生命周期归属

- 将 Server 中的 News Observation/Evidence Snapshot 清理 Worker 移入 internal/news/bootstrap。
- News Bootstrap 负责 Cleaner 构造、周期调度、日志和 Start/Stop；Server 只传递配置并将 Worker 注册到 Root Lifecycle。
- News Repository 仍由 News Bootstrap 创建，Worker 与 Feed/Evidence/Diagnostics 共用同一 Repository 实例；共享 DB 仍由 Root 持有和关闭。
- 新增 Bootstrap 构造参数校验测试。该组代码提交后的 CI 尚待精确 SHA 验收。


### News Feed 策略发布边界收敛

- 将 Feed Source、Endpoint、Provider Output Policy 的持久化载荷构造、重复策略版本冲突检测、确定性排序和 CAS 发布从 Server 收回 News Bootstrap。
- Server 仍控制发布时机：只有完整 Researchflow Workflow/ResourcePolicy 内存装配校验通过后才触发 News Bootstrap 发布；News 不依赖 Researchflow。
- 新增 News Bootstrap 单元测试，覆盖重复策略去重、稳定排序、首次发布 expected-current 为空及同一策略引用版本冲突拒绝。
- 本组未改变策略内容、CAS 规则、Feed Stage 输出、Workflow Template 或运行时行为；CI 以本组最终 SHA 单独验收。


### News Feed 应用装配边界收敛

- 将 Feed Source/Provider/Availability Catalog、受控 Platform Endpoint Transport、Collect/Ingest Application Use Case、Availability Qualify/Record/Review Use Case 和 News Feed Stage Adapter 的装配从 Server 收回 News Bootstrap。
- 新增 `NewFeedStage`；News Bootstrap 仅依赖 News、Platform HTTP Client 和 News Repository，不依赖 Researchflow。Ingest ID Generator 由 Root 注入，避免 News 反向依赖 Researchflow ID 实现。
- Server 保留 Researchflow Stage Executor，负责 ResourcePolicy 校验、News 输出到 Attempt/Stage 状态映射；Server 继续负责 Workflow Template、Output Registry 和整体装配/发布顺序。
- Feed Source 注册转换测试迁入 News Bootstrap；本组完整 CI 以最终 SHA 单独验收。


### News Feed Catalog 复用与 Diagnostics 依赖收敛

- Feed Source 注册转换和 Static Source Catalog 创建统一由 News Bootstrap 的 `NewFeedSourceCatalog` 提供；Feed Collection 与 Server 组合的 Source Endpoint/Collection Policy Diagnostics 共用同一构造规则。
- Server 移除对 `internal/news/adapters/source` 的直接依赖；仍负责将 News Diagnostics Check 加入 Server Diagnostics Service，并注入当前策略读取 Port。
- 当前 `required-checks` 曾因 Go vet 报告 `bootstrap.go` 残留调用已迁移的 `newsFeedRegistrations` 失败；已改为调用 News Bootstrap 公共 Factory。随后一次检查中 gofmt 已通过，Go vet 尚待本次修复后的 SHA 复验。


### News Feed 应用装配收敛验收（2026-11-30）

- 最终代码基线：`c35af745b8f97e4881d5766690e60b2efb78b2ed`。
- News Bootstrap 接管 Feed Source/Provider/Availability Catalog、Platform Endpoint Transport、Collect/Ingest、Availability Qualify/Record/Review 和 Feed Stage Adapter 装配。
- `NewFeedSourceCatalog` 统一提供 Feed Collection 与 Server Diagnostics 使用的 Source Catalog；Server 不再直接依赖 News Source Adapter。
- G1 配置绑定、G3/G4/G5 Availability 装配和 Source Catalog 测试已迁入 News Bootstrap；Server 保留 Researchflow Stage Executor、Output Registry、Workflow Template 和跨模块组合职责。
- Required checks 与 News MariaDB/Feed 相关集成已 success；全量专项检查仍待最终汇总。


### News Search 应用装配边界收敛

- News Bootstrap 新增 `NewSearchProviderSet`，负责读取 News Provider 配置并创建 Provider Inventory；Provider endpoint 与 Platform HTTP Client 的绑定仍在 News Provider Adapter 内完成，HTTP Client 生命周期仍由 Root 持有。
- News Bootstrap 新增 `NewSearchCandidatesAdapter`，统一装配 News Search Application Use Case 与 Stage Adapter。Server 仅根据 Researchflow ResourcePolicy 快照筛选当前 Run 获准的 Provider，再调用 News Bootstrap 创建适配器。
- ResourcePolicy 快照验证、Provider allowlist、历史 Run 所授权 Provider 已从当前配置移除时的显式 skipped Outcome，以及 Search 结果到 Attempt/Stage 状态的映射继续留在 Server Researchflow Stage Executor；News 不依赖 Researchflow。
- 新增 News Bootstrap 构造边界测试。CI 以本组提交 SHA 单独验收。


### News Search 模板预检复用 Researchflow 共享校验器

- News Search Stage Composition 不再单独创建参数 Schema Validator，也不再持有 Applicability Evaluator；两者均属于 Researchflow 模板/Run 执行契约的通用依赖。
- Researchflow Composition 在模板预检前创建唯一的共享参数 Schema Validator，并将该实例与共享 Applicability Evaluator 传给 News Search 模板构造。模板发布预检与 CreateRun 参数校验因此使用同一 Schema Registry/Validator 实例。
- News Search 参数 Schema 定义和具体 Applicability 规则仍由 Server 的 Researchflow 契约注册表实现；News 模块不依赖 Researchflow，规则 ref/version 和校验语义不变。
- 针对性测试覆盖模板缺少共享 Validator/Evaluator 时 fail-closed，以及正常模板预检；完整 CI 状态以本组提交 SHA 为准。


### News Search 请求取消与超时传播修复

- 修复前，News Application 已将请求取消/超时标记为上下文失败，但 Server Search Stage Executor 将其当作普通 Search 失败映射为 StageFailed，未通知 Researchflow Worker。
- Search Executor 现于 Adapter 返回后优先检查 ctx.Err()；取消或超时直接向 Worker 返回上下文错误，不生成普通业务失败状态。已完成 Provider 的诊断数据仍由 News Application 保留在其结果模型中，但取消中的 Stage 不将其伪装为完成的 ProviderResult。
- 回归测试 TestNewsSearchStageExecutorPropagatesRequestCancellation 验证请求取消必须传播为 context.Canceled。与 News Feed Executor 的取消处理保持一致。
- 本次 CI 以修复提交 SHA 验收；取消测试先于实现提交，作为修复前失败用例。


### Quant 模板统一复用 Researchflow 参数 Schema Validator

- Quant SMA20、Factor、Trend、Risk Stage Composition 不再分别创建 Researchflow 参数 Schema Validator；四个模板预检统一使用 Researchflow Execution Composition 创建的同一个共享 Validator 实例。
- 各 Quant Applicability Evaluator 仍按对应模板显式注入，规则实现与版本不变；Stage Composition 只保留引用，不再拥有 Validator 的创建权。
- 本次不改变 Quant 算法、Data 授权快照、Result 持久化、ResourcePolicy、Stage Output 或模板字段；只消除重复的通用契约校验器实例和分散装配入口。


### Quant Application 与 Stage Adapter 装配归属收敛

- Quant Bootstrap 新增 SMA20、Factor、Trend、Risk Stage Adapter 工厂；由 Quant 模块内部创建 Production Registry、Application Service 和 Stage Adapter。
- Server 继续创建 Data→Quant 的跨模块 Snapshot/Facts DTO Adapter，并注入 Quant Bootstrap；Risk 决策 ID 由 Server 提供 Researchflow ID Generator 适配器。
- Server 继续负责 Researchflow Stage Executor、Attempt/Stage 状态映射、ResourcePolicy、Workflow Template 和 Researchflow Stage Output Registry，不将工作流编排迁入 Quant。
- 本次不改变算法、授权读取、PIT、结果持久化、Stage Output 和风险决策语义。新增 Bootstrap 依赖缺失测试；CI 以本组最终 SHA 为准。


### Research Repository 与 Outbox 装配归属收敛

- Research Bootstrap 新增 `NewRepositories`，负责创建 Context、Evidence、Claim Repository；Server 通过公开 Application Repository Port 注入 Evidence Authorizer 与 Context Authorizer，再由 Research Bootstrap 创建带 Claims 的 Research Application Service。
- Research Bootstrap 新增 `NewOutboxService`，负责创建 Research Outbox SQL Repository 与 Application Service；Server 仅将 Outbox Service 接入既有 Notification Relay。
- Server 不再直接导入 `internal/research/storage` 创建 Research Repository/Outbox SQL Adapter；Research 不依赖 News、Notification 或 Server。
- 不改变 Research 授权、PIT、Outbox Lease/Fencing 和 Notification 投递语义；新增 Bootstrap 缺失依赖测试，完整 CI 以最终 SHA 验收。


### Notification Inbox 接收链装配归属收敛

- Notification Bootstrap 新增 `NewEventReceiver`，负责创建事务内 Fanout Writer、Inbox Repository、Event Schema Registry 和 EventReceiver。
- Server 继续提供 Root-owned MariaDB、Schema 文件系统、事件资源限制和 Platform Clock，并将 EventReceiver 接入 Research/Researchflow Outbox Relay；不再直接创建 Notification Storage Adapter 或 Schema Registry。
- Inbox 与 Fanout 同事务、Schema 校验、事件幂等和接收时间语义不变；新增 Bootstrap 缺失依赖测试，CI 以最终 SHA 验收。


### 2026-12-01 Server 组合根治理：News Evidence Application 装配归属

- 起始分支/HEAD：`repair_all` / `ea8ec077b9b92212a2006d917c2a787962c1b613`。
- News Bootstrap 新增 `NewResearchEvidenceReader`，将 News Platform Fingerprint Verifier、Evidence 授权检查器和 GetEvidence Application Service 的创建收回 News 模块。
- Server Execution Composition 仅传入共享 News Repository；Researchflow Run↔Evidence 关联校验仍留在 Researchflow 消费边界，不让 News 依赖 Researchflow。
- 新增缺失 Repository 的 Bootstrap 拒绝测试；未改变授权、PIT、原子读取或跨模块关联语义。
- 本组代码与文档通过 Git Objects API 一次性提交；本地 gofmt/go test/go vet 未执行，GitHub Actions 尚未取得精确 SHA 结果，验收状态为 `not_run`。
- 下一步继续收敛 Researchflow/News/Quant Stage Adapter 与 Template/Registry 装配，先逐个核实 Adapter 的业务所有权，不将纯粹的 Attempt/Stage 状态映射搬进领域模块。


### 2026-12-01 Researchflow Owner Application 装配归属收敛

- 起始分支/HEAD：`repair_all` / `1155b348c0489d3f9fe465c488be01f64bc8e627`。
- 核实 Server 原先直接创建 Researchflow CreateRun、GetRun、CancelRun Application Service，越过了 Researchflow 模块 Bootstrap 边界。
- Researchflow Bootstrap 新增 `NewOwnerServices`，在模块内创建三个 Owner Run Application Service；Server 只提供可信 RequestIdentity、Root 资源及模块公开 Port。
- Owner Session Principal 验证仍由 Server 实现；Researchflow 仍拥有 Run 业务规则和授权流程，依赖方向不变。
- 新增 Bootstrap 缺失依赖拒绝测试；本地测试/Vet/Race/CI 未执行，验收状态为 `not_run`。
- 下一步继续核查 Researchflow Context Assembly 和 RunResult Projector 的生产接线，以及 Notification 缺失的 Worker/Directory 真实依赖；不通过空实现或伪造数据补齐闭环。


### 2026-12-01 News Evidence Query 装配归属收敛

- 起始 HEAD：`e235a9d71f8d5cc29956434c5250f563ca90d2d9`。
- 核实 `internal/server/bootstrap/research_news.go` 原先直接创建 News Platform Authorization Verifier、GetEvidence、Snapshot Factory、Cursor Codec、Snapshot Page Reader、ListEvidence 和 EvidenceQueryFacade，越过 News 模块 Application 装配边界。
- News Bootstrap 新增 `NewResearchEvidenceQuery`，完整装配 News 自有授权查询和快照分页链；Server 仅传入同一 News Repository 与配置好的 Cursor Key Ring。
- Snapshot ID 随机生成归 News Bootstrap；Root 仍拥有配置读取与 Platform Secret 生命周期。Research 的 News Authorizer/Importer 继续作为 Research 消费方 Adapter，由 Server 组合。
- 新增 Bootstrap 缺失 Repository 拒绝测试；本地 Go 测试/Vet/Race/CI 未执行，验收状态为 `not_run`。

### 2026-12-01 架构闭环专项核验：Researchflow 与 Notification

**Researchflow Adapter 归属**

- contextassembly/research_adapter.go 依赖 Research Application DTO，属于消费方 Researchflow；resultvalidation 消费 Research/Quant/LLM，toolpolicy/llm_adapter.go 消费 LLM，diagnostics/adapter.go 消费 Platform Diagnostics。当前检查到的依赖方向符合消费者拥有转换逻辑的原则，没有发现这些文件反向依赖 Server 或被消费模块实现细节。
- 但 Context Assembly 目前只是可调用的内部能力，没有接入真实 Run 生产调用链；接口/转换器存在不等于 Context 已被生产使用。

**RunResult**

- RunFinalizer 支持可选 Projector，但 researchflow/bootstrap/runtime.go 构造 Normal Finalizer 时仍传 nil。
- resultvalidation.RunResultFromComposed 负责验证和投影，不是从 Owner Facade 读取来源数据的 Projector。生产 Projector 尚未实现/装配，完整报告链路仍未闭环。

**Notification**

- 当前代码存在 FanoutDispatcher、DeliveryExecutionService 和 RecipientDirectory Port，但没有生产 Fanout/Delivery Worker 生命周期实现。
- 全仓代码树没有 RecipientDirectory 具体实现；现有测试使用 Stub。Server Bootstrap 只装配 EventReceiver，Research/Researchflow Outbox Relay 只证明事件送达 Inbox。
- 真实目录来源、授权策略版本、Worker 配置和启停/租约恢复验收仍是阻塞项。不能把 Webhook Live Smoke 或 Outbox→Inbox Relay 当作 Delivery Worker 验收。

**Server 装配边界**

- 本轮已将 News Evidence Reader/Query 和 Researchflow Owner Create/Get/Cancel Application Service 装配分别收回 News/Researchflow Bootstrap。
- Research/News 消费方 Adapter 仍由 Server 作为 Root 连接；News/Quant Stage Adapter Factory 已由各模块 Bootstrap 提供。接下来重点检查 Server 是否仍直接创建其他模块内部 Application Service，以及 Output Registry/Workflow Template 的所有权是否与模块契约一致。

### 2026-12-01 Researchflow Runtime 启动上下文修复

- 核实 `newResearchflowRuntimeComponent` 原先在调用 `researchflowbootstrap.NewRuntime` 时使用 `context.Background()`，丢失 Root Server 的启动取消信号。
- 现将 Root 启动上下文显式传入 Runtime 装配，并在上下文为空或已取消时提前拒绝；新增取消上下文测试。
- 修改文件：`internal/server/bootstrap/researchflow_runtime.go`、`internal/server/bootstrap/bootstrap.go`、`internal/server/bootstrap/researchflow_runtime_test.go`。
- 代码提交：`7bec810c3a1cce4a0dd622842355c9121df7f12e`、`d306b3dfaeb66ea9d12aa18a83919de3eea2b097`、`2108629485c24242e616684d620a94950629e4e3`（GitHub Contents API 逐文件提交）。
- 本地 Go 测试、Vet、Race 和 GitHub Actions 尚未执行，验收状态为 `not_run`。


### 2026-12-01 Quant Risk Stage 服务身份门禁覆盖

- 代码核验发现 Quant Risk Stage 已被创建并进入 Stage Dispatcher，但 `researchflowComposition` 未保存其 Composition 指针；Runtime 的服务身份预检只判断 SMA20、Factor、Trend。
- Risk Executor 本身会要求 Quant Principal，并且其 Facts/OrderBook/LimitPool 适配器消费 Data PIT 读取，因此启动装配也必须将 Risk 视为需要 Quant Data-read 身份的 Stage。
- 已将 `quantRiskStage` 纳入 Execution Composition，并将四类 Quant Stage 的身份要求收敛为统一判断函数；新增 nil/无 Stage/四种单 Stage 覆盖测试。
- 修改文件：`internal/server/bootstrap/researchflow_execution_composition.go`、`internal/server/bootstrap/researchflow_runtime.go`、`internal/server/bootstrap/researchflow_runtime_test.go`。
- 相关提交：`e12ce6b16cb5d9e06b1f31a2946cb0bbd7794651`、`c8fdd6bc067d5ff6d298d8fc9562854634c43979`、`7951e8bde7a4b517d66ba974d78a0ab4baef2e07`。
- 本地 Go 测试、Vet、Race 和 GitHub Actions 尚未执行，验收状态为 `not_run`。


### 2026-12-01 Server / Researchflow 模板所有权边界发现

- GOV-005 明确 Researchflow 拥有 Workflow Template；但当前 `researchflow_template_prerequisites.go` 及 News/Quant Stage Composition 中仍由 Server 定义模板、参数 Schema 和 Applicability 规则。
- 这不是单纯的 Root 依赖注入：模板阶段、参数约束、Retry/Propagation 和 Applicability 都是工作流语义，长期由 Server 持有会使 Composition Root 承担业务定义。
- 后续整改方向：Researchflow 提供模块内模板定义/预检入口；Server 只传入实际装配的 Stage 能力、Output Registry 和资源快照，并负责发布。迁移时保留既有模板 Ref/Version、Schema Fingerprint、Stage/Retry/Propagation 语义和契约测试，不创建平行模板。


### 2026-12-01 Researchflow 参数契约所有权迁移

- 将 Server Bootstrap 中的参数 Schema Registry、冻结 Schema 定义和 News/Quant Applicability Evaluator 实现迁入 `internal/researchflow/bootstrap/template_prerequisites.go`。
- 将原参数契约测试迁入 `internal/researchflow/bootstrap/template_prerequisites_test.go`，继续验证模块 Schema 与文档/Golden 一致；Schema Ref、Version 和规则语义不变。
- Server 原文件收敛为薄类型别名和构造转发，不再持有参数契约实现。
- 修改/新增/删除：`internal/researchflow/bootstrap/template_prerequisites.go`、`internal/researchflow/bootstrap/template_prerequisites_test.go`、`internal/server/bootstrap/researchflow_template_prerequisites.go`、原 Server 参数契约测试文件删除。
- 相关提交：`e31684cfeb928fa761868a91d7fa7ac503968731`、`0d0109c78cfa442e941c82387a9cade77e40eb79`、`13ecbd881439a5f773c4e8e88d6256e5c309660b`、`bc5056a49d69f890c1e3d46c3923cfd43b535d46`、`3d58f22342df164ffc59f841f1c36ddad3582bf4`。
- 本地 Go 测试、Vet、Race 和 GitHub Actions 尚未执行，验收状态为 `not_run`。
- 未完成项：具体 WorkflowTemplate DAG builder 仍由 Server Stage Composition 构建，下一步继续迁入 Researchflow；Server 保留跨模块资源装配和模板发布。


### 2026-12-01 Researchflow 参数校验入口切换

- Server Execution Composition 现直接调用 `researchflowbootstrap.NewParameterSchemaValidator()`，模块校验器不再由 Server 本地构造函数提供。
- Server 文件仅保留既有 Stage builder 所需的薄类型别名/转发；Schema 内容、Registry、Applicability 实现和对应测试已归 Researchflow Bootstrap。
- 本组代码提交：`e31684cfeb928fa761868a91d7fa7ac503968731`、`0d0109c78cfa442e941c82387a9cade77e40eb79`、`13ecbd881439a5f773c4e8e88d6256e5c309660b`、`bc5056a49d69f890c1e3d46c3923cfd43b535d46`、`3d58f22342df164ffc59f841f1c36ddad3582bf4`、`d4c7aa73943e7e83de84c69be75ccc5a5f7fcb8f`。
- 目前只迁移参数契约与 Applicability 规则；WorkflowTemplate DAG/Retry/Propagation builder 仍分布于 Server Stage Composition，尚未完成最终归属整改。
- Go 测试、Vet、Race 和 GitHub Actions 未执行，验收状态为 `not_run`。


### 2026-12-01 Research Context Authorizer 所有权修复

- 核实 `internal/server/bootstrap/research_context_authorizer.go` 承载了 Research Context 的 Purpose 白名单、News SourceOwner 限制、Evidence 逐条读取、SystemAsOf 一致性和授权复核规则，Server 组合根越界承载 Research 业务授权。
- 将该实现及原有行为测试迁入 `internal/research/application`；Research Bootstrap 的 `NewServiceWithClaims` 现接收可信 CallerRef，并在模块内部创建 Context Authorizer。
- Server 只提供可信 CallerRef 与 News Evidence Authorizer，Research 不依赖 Server 或 News。
- 本组尚未执行 Go 测试、Vet、Race 和 CI，验收状态为 `not_run`。


### 2026-12-01 Researchflow Stage Dispatcher 所有权收敛

- 将 Server 中的 `researchflowStageDispatcher` 移入 `internal/researchflow/execution`；Researchflow 拥有 News/Quant Stage Code 路由。
- Server 只提供具名强类型 Executor 依赖，仍负责跨模块实例装配；不再维护 Stage Code 到执行器的业务分派规则。
- 新增 Dispatcher 路由测试，覆盖当前六个 Stage Code 与未知 Stage。Stage 执行结果映射、Output Registry 和 Template 仍在 Server，列为下一步继续整改项。
- 本组尚未执行 Go 测试、Vet、Race 和 CI，验收状态为 `not_run`。


### 2026-12-01 News Stage 消费适配归属收敛

- News Search/Feed 的 Researchflow StageExecutor 适配实现和 Output Registry 构建归入 `internal/news/bootstrap`；News Bootstrap 实现 Researchflow Application 的公开 StageExecutor Port。
- Researchflow Dispatcher 改为消费模块提供的注册描述，不再 import News/Quant Stage Code；Server 只负责创建 ProviderSet/Feed Adapter 并传递注册描述。
- Provider allowlist、Feed Source Endpoint 快照、状态/ReasonCode、重试/降级和输出 Schema 语义不变。
- 本组尚未执行 Go 测试、Vet、Race 和 CI，验收状态为 `not_run`。


### 2026-12-01 Quant Stage 消费适配归属收敛

- Quant SMA20/Factor/Trend/Risk 的 Researchflow StageExecutor 适配实现和 Quant Input ReasonCode 投影归入 `internal/quant/bootstrap`；Quant Bootstrap 实现 Researchflow Application 的公开 StageExecutor Port。
- Researchflow Dispatcher 只消费模块提供的注册描述，不再 import News/Quant Stage Code；Server 负责 Data→Quant Snapshot/Facts Adapter、Quant Stage Adapter、Risk Decision ID 和注册描述装配。
- 参数、ResourcePolicy、授权错误、适用性、Attempt/Stage 状态和输出投影语义不变。
- Quant Output Registry 与 Workflow Template 定义仍未迁移，列为下一步整改。尚未执行 Go 测试、Vet、Race 和 CI，验收状态为 `not_run`。


### 2026-12-01 Researchflow Quant 结果验证依赖方向修复

- 删除 `internal/researchflow/resultvalidation/quant.go` 对 `internal/quant/result` 的直接依赖；`NewQuantPayloadRegistry` 改为接收 Owner 提供的 Payload Validator 注册项。
- Researchflow 只负责通用 Envelope/PIT/质量策略；Quant Payload 严格结构校验仍由 Quant Owner 的 Validator 实现提供，不复制 Quant 业务规则。
- 删除仅用于 Quant 具体类型转换且没有生产消费者的 `FromQuantEnvelope` helper；RunResult Projector 尚未接入生产 Run 链路，不额外创建空适配器。
- 本组测试、Vet、Race 和 CI 尚未执行，验收状态为 `not_run`。


### 2026-12-01 Quant Stage Output Registry 所有权收敛

- 将 Quant SMA20/Factor/Trend/Risk 的 Registry Version、Payload/Quality Schema Ref、Stage discriminator 与 Validator 构建迁入 `internal/quant/bootstrap/researchflow_output_registry.go`。
- Server Stage Composition 和既有测试改为调用 Quant Bootstrap 的 Registry Factory；Server 不再定义 Quant 单 Stage Output 契约。
- Quant Research 的四 Stage 合并 Registry 仍在 Server，与 Template Builder 一并列入下一切片；未改变现有版本号和 Schema/Golden 语义。
- 本组 Go 测试、Vet、Race 和 CI 尚未执行，验收状态为 `not_run`。


## 3.2 全模块职责与契约解耦治理（历史记录）

本节记录 2026-12-01 起的 A/B/C/D 审查设计与过程。**阶段权重、8%/13% 进度快照和 A/B/C/D 子任务表已停用，不再作为当前任务线或完成度口径**；当前任务只按本文第 3 节"唯一任务计划"执行。详见[全模块职责与契约解耦治理计划](./模块自包含与组合根依赖收敛计划.md)中的历史审计证据。

### 当时已确认的问题（均已完成整改）

1. `internal/server/bootstrap/researchflow_execution_composition.go` 曾直接创建并持有 News Search/Feed、Quant SMA20/Factor/Trend/Risk Composition，读取/合并 Provider 清单，分别构建 Template，合并 Output Registry，并按具体 Stage Code 注册 Executor。
2. `internal/server/bootstrap/researchflow_runtime.go` 曾按 SMA20/Factor/Trend/Risk Stage Code 判断 Quant 身份要求，Server 维护了生产模块业务分类。
3. `internal/researchflow/bootstrap/news_search_template.go` 曾直接引用 News Stage Contract；`quant_risk_template.go` 等 Researchflow Bootstrap 文件包含 Quant 专用 Template 及 Quant Stage Identity。
4. `scripts/check-module-deps.sh` 只检查 import 路径；Import 门禁通过不能证明职责、注册、身份和模板语义已经解耦。

上述问题现已由模块自包含整改和现有 import/AST 门禁关闭；防回归继续由门禁承担，不再单列 A-05、Platform 包级矩阵或全符号消费者补证任务。


### 首轮模块边界审查补充记录（基线 e853be1）

- Data：Data Bootstrap 内部创建 Store/Cache/Provider/Service；Root 只提供共享资源与通用 Egress Binder。当前未发现需要把 Data Provider 实现搬到 Server 的证据。
- News：Search ProviderSet、Feed Source Catalog 和 Stage Adapter 已由 News Bootstrap 装配；但 Server 仍读取 Provider inventory 并持有 News Stage Composition。
- Quant：Application Service、Stage Adapter 和 Output Descriptor 已由 Quant Bootstrap 提供；但 Server 仍逐个创建四类 Quant Stage 并合并其 Registry/Template/Executor。
- Research：Repository 与 Context Authorizer 由 Research 拥有；Researchflow 依赖 Research Application Port/DTO 是允许的消费者方向。真实 Context Run 消费链仍未闭环。
- Researchflow：通用执行机制归属正确，但 `bootstrap/api.go` 通过 alias 暴露较多内部类型，公开面需要按实际消费者收敛。
- LLM：Responses Provider/协议归 LLM；Root 注入受控传输与 Secret 是合理组合。真实 ModelRequest/Generate 调用点尚未接入。
- Notification：EventReceiver、RecipientDirectory Port、Delivery Application 能力归 Notification；未发现生产 Delivery/Fanout Worker 和 RecipientDirectory 实现，属于生产闭环缺失。Server Relay 的事件字段/状态校验需与生产方事件契约进一步对照。
- Platform：抽样未发现领域业务越权证据，仍待完整依赖和公共 API 审查。
- WebUI：当前明确消费 quant.research 用例契约，不能仅因使用 Quant 模板名称就判定越界；需继续核对服务端校验是否在浏览器重复实现。

**边界判断纠偏**：Root 在数据库启动时调用模块自己的 `ValidateSchema` 属于组合根生命周期编排，不属于 Root 接管 Schema 规则；Researchflow 模板引用 News/Quant 的公开 Stage Contract 属于可能必要的契约协作，是否越界取决于是否泄漏内部实现；Data→Quant 的输入适配由 Root 连接也不应机械迁移到某一领域模块。


### Notification 事件契约重复定义核验补充（基线 e853be1）

已确认以下三处不是同一权威类型的引用，而是各自定义了传输结构/规则：

1. Notification：`internal/notification/domain/event.go` 的 `EventEnvelope`，并由 `doc/notification/schema/notification-event-envelope-1.0.0.schema.json` 和 Payload Schema 校验。
2. Research：`internal/research/application/application.go` 的 `NotificationEventEnvelope`，字段形状与 Notification Envelope 对应。
3. Researchflow→Notification：`internal/server/relay/researchflow_notification.go` 自定义 Envelope/Payload/Fingerprint 结构，并在 Server 校验 Researchflow 终态、终止原因、ResultSummary 引用和时间关系。

这项列为已确认契约边界问题。后续应由 Notification 提供公开 Envelope 契约，生产模块各自负责 Payload 语义，Server Relay 仅承担传输连接和 Outbox 交付；不得把 Notification Domain 内部类型直接暴露给其他模块。

同时确认：Notification 目前已有 DeliveryExecutionService、Fanout Dispatcher、RecipientDirectory Port 和相关存储，但本轮代码树未发现生产 Worker 生命周期实现及 RecipientDirectory 具体实现。这是生产能力缺口，独立于上述契约重复问题。


### 文档记录提交与基线区分

- 本轮代码审查基线仍为 `e853be1c4409abcc6c5efc56016b85bbea557712`；其后的提交均为文档记录，不包含生产代码修改。
- 本轮文档计划/进度更新提交：`b34f0a8392de176d25a07281cb7dd75c5227966b`、`da53793fcc6d099f080bc99abc0f673791e250b6`、`e16012278f24a5655eb68994632857ab36453617`、`a194452c7a3d9261fc91421f5266a8b77e68116a`。
- 模块状态同步提交：Server `35d5b115482c1c342252e14b2390cff5035de5e8`、Researchflow `3819edd4449137e083d0621e0342081b8ebd2398`、Research `8ecde97efe20681428d60913b09de4629809d5ea`、Notification `56d98b24548c521c8eec21f197e47663ac5c50db`。
- 当前分支最新 HEAD：`56d98b24548c521c8eec21f197e47663ac5c50db`。
- 当前文档更新未运行 Go Build/Test/Race/Vet 或 required-checks；状态均为 `not_run`。不引用历史 SHA 的 CI 结果作为本次验收。



### 2026-12-01 跨模块边界审查续记（二）

- 本轮开始前核对 `repair_all` HEAD：`9bf7981dfa24ff15502cab7b4b763be7bb48bb32`；重新读取根目录 `AGENTS.md`。本轮未修改生产代码。
- **Notification 边界纠正**：`application.RecipientDirectory` 是 Notification 定义的 Port，`DirectoryRecipientResolver` 负责调用它并验证授权结果；未发现真实生产 Adapter。FanoutDispatcher.RunOnce 与 DeliveryExecutionService.Execute 是单次应用用例，代码注释明确 Worker 扫描/Claim/循环由上层管理。故问题不是 Notification 缺少 Dispatcher/ExecutionService，而是 Server 侧尚未完成 Worker 生命周期、RecipientDirectory 适配和端到端投递装配。`notification/bootstrap.NewEventReceiver` 内部封装 Schema Registry/Inbox/Fanout 存储创建，Server 注入基础资源，是合格的模块自包含示例。
- **LLM 边界**：LLM Provider/Responses 协议由 `internal/llm` 拥有；Server 构造 Provider Adapter 并注入 Execution Composition 是组合根职责。Researchflow 有 `toolpolicy/llm_adapter.go`，但尚未证实生产 Stage 路径实际调用 Provider.Generate；Provider 已注入不等于已消费。
- **Researchflow 公共 API**：`bootstrap/api.go` 将 Application 端口、Domain Run/Stage/ResultSummary、StageOutput Registry、ResourcePolicy Registry、Template 等类型大量 alias 导出。此做法避免跨模块直接 import 内部包，但部分导出仍将内部实体/实现结构固化为公共契约。必须先建立消费者清单，再决定哪些保留、哪些改为窄 DTO/接口。
- **Server 组合越界**：`researchflow_execution_composition.go` 逐个创建 News/Quant Stage、读取 News Provider Inventory、合并 Quant Provider Codes、构建各业务 Template/Output Registry；`researchflow_runtime.go` 维护 Quant Stage Code 白名单并据此注入 Quant Principal。Root 对具体 Stage 名称和身份分类的认知属于已确认边界问题。目标是模块级能力集合和公开能力元数据，不是把 Server 代码原样搬入 Researchflow。
- **正面边界**：Researchflow 对外 HTTP 由 Server 注册；Researchflow 自有 Run/Stage/Attempt 和通用执行机制。Researchflow 模板引用 News/Quant 公开 Stage Contract 是允许的；Root 调用模块自己的 ValidateSchema 也是合法生命周期编排。
- **审查未完成范围**：Data/News/Quant/Research/Platform/WebUI 全量依赖矩阵、LLM真实调用链、Notification具体 Worker/Recipient Adapter、错误/身份/DTO跨界检查仍待核验。不能将本轮抽样结果称为全仓审查完成。
- 该历史时点的 CI 结论均 `not_run`，不继承其他 SHA 的结果；进度百分比口径已停用。



### 2026-12-01 跨模块边界审查续记（三）：Data / News / Quant / Research / Platform / WebUI

- 核验分支：`repair_all`；本轮开始基线 `f1c3bd097b4a7a52c2c70a7b206cdb01f50b3283`。重新读取根目录 AGENTS.md；没有切换分支，没有修改生产代码。
- Data：公开 `marketdata/app` Port 不暴露 Provider/Repository/Cache/HTTP；Bootstrap 内部拥有 Provider、Service、Storage、Cache、Snapshot Creator/Reader。Root 只注入共享资源和通用受控 Egress Binder。未确认 Data 边界违规。
- News：News Bootstrap 负责 ProviderSet、Feed Catalog、Stage Adapter，并消费 Researchflow 通用 `stageport`；News 领域 Outcome 映射由 News 维护。News Stage Contract 暴露的 Adapter/Output 别名可能超出实际消费者需要，待核消费者。
- Quant：Quant Bootstrap 负责 Application Service、Production Registry、Stage Adapter 和 Output Descriptor；Data Reader 与 Researchflow Stage Port 均是公开契约。未发现 Quant 直接依赖 Data Provider/Repository。Quant Stage Contract 额外导出多个 Adapter/DTO/Snapshot Creator 别名，待核消费者。
- Research：Application Port 使用 Research 自己的 DTO，不暴露 Domain Entity/Repository；Research 自有 News Adapter 消费 News Evidence Query Port 并负责跨域映射与授权/PIT 复核，方向合理。
- Platform：抽样 Fault/Diagnostics/Security/HTTP Client 未发现领域规则越权或领域反向依赖证据；全量 Import 矩阵尚未完成。
- WebUI：Run/Stage 状态适配是表现层职责；请求构造器硬编码 Quant Stage 参数、Factor 枚举和 Limit 范围，与服务端模板规则存在潜在重复维护风险。需逐项比对服务端权威 Schema，区分纯 UX 快速校验与重复业务规则。
- 重要边界判断：Quant/News/Research 中的跨模块 Adapter 不等于越界；GOV-005 明确要求通过公开 Application Port 集成，不能把所有适配器搬到 Server。需要处理的是 Root 知道过多具体业务实现、契约公共面过宽和业务规则重复，而不是消灭必要依赖。
- 本轮未修改生产代码；Go Build/Test/Race/Vet/required-checks 均 `not_run`。
- A-03 更新为 PARTIAL（Data/News/Quant/Research 已完成第一轮职责抽样，但完整 import/call-site 矩阵未完成）；A-04 仍为 PARTIAL；A-05 尚未开始。
- 总体进度调整为 **10%**，仅计入审查工作，不代表代码整改进度。


### 2026-12-01 全模块边界源码复核续记（repair_all @ d1260d754c76c203d135c6e426feb441c8d32382）

- 本轮通过分支比较确认当前 `repair_all` 与基线 `d1260d754c76c203d135c6e426feb441c8d32382` 完全一致；重新读取 AGENTS.md。只核验源码和文档，没有修改生产代码。
- 复核 `internal/server/bootstrap/researchflow_execution_composition.go`：Server 仍逐个创建 News Search/Feed、Quant SMA20/Factor/Trend/Risk Stage Composition，读取/合并 Provider Codes，逐个构建 Template，合并 Output Registry，并由 Root 按具体 Stage Code 构造 Executor Registration。既有“Dispatcher 已迁入 Researchflow”不代表 Root 已摆脱业务 Stage 清单；该项仍是 P0 边界问题。
- 复核 `internal/researchflow/bootstrap/api.go`：仍通过 alias 向消费者暴露 Run/Stage/ResultSummary/CreateRunCommand、Registry、ResourcePolicy、WorkflowTemplate、Applicability 和 Outbox 等多类别型。公开面偏宽的判断保持，但必须先完成消费者矩阵，不直接删除。
- 复核 `internal/researchflow/toolpolicy/llm_adapter.go`：当前文件只做 Tool Call→Intent 转换、Schema 校验和 ToolDefinitions 投影，不调用 Provider.Generate。Server 注入 Provider 不等于生产调用链已接通；LLM 真实消费仍为待核验/未闭环。
- 复核 `internal/server/relay/researchflow_notification.go`：Server Relay 仍持有 Notification Envelope/Fingerprint 结构和 Researchflow 终态 Payload 规则。后续按 Notification Envelope Owner、Researchflow Payload Owner、Server 传输/交付 Owner 拆分，不将业务 Payload 规则塞入 Notification。
- 该历史时点未修改生产代码，Go Build/Test/Race/Vet/required-checks 均为 `not_run`；进度百分比口径已停用。完整核验清单见[全模块职责与契约解耦治理计划](./模块自包含与组合根依赖收敛计划.md)。


### 2026-12-01 多项源码审查与消费者矩阵续记（repair_all @ e08d6ca5494ab97de98429ce0a844c21486f6b0f）

- 已核对 Researchflow Bootstrap alias 的关键生产消费者：HTTP Handler 直接使用 Domain Run/Stage/ResultSummary/CreateRunCommand；结果读取路径使用 CreateRunResult、Stage 状态和 Domain Stage 列表；Execution Composition 使用 Registry、ResourcePolicyStore、WorkflowTemplate、ApplicabilityEvaluator 和 Stage Executor 注册类型。由此确认问题不只是“alias 数量多”，而是 Server 的 HTTP/API 和组合逻辑直接绑定 Domain/Registry/Template 实现结构。
- Researchflow 已有 `internal/researchflow/publicdto` 版本化 DTO 和 Domain→DTO 映射，但当前 Server HTTP Handler 仍自行定义响应结构并直接消费 Bootstrap 暴露的 Domain alias。下一步应优先核对 JSON Schema 与字段语义，再统一 DTO 映射，不能再增加第三套并行响应类型。
- News/Quant StageContract 消费者：News Feed Adapter alias 被 Server `news_feed_stage.go` 直接持有；Quant SMA20/Factor/Trend/Risk Adapter alias 分别被 Server 对应 Stage Composition 直接持有。这些是实现类型泄漏，不是稳定 Stage Contract。Stage Code、Output Type、Schema Version/Ref 和权威 Validator 被 Researchflow 模板消费，属于必要契约，不应删除。
- LLM 真实链路核验：LLM ResponsesAdapter 有 Generate 实现，但 Researchflow RuntimeDependencies 没有 Provider 依赖，StageExecutionRequest 也没有 Model Request Port；ToolPolicy 仅做 Schema/Intent/ToolDefinitions 转换。Server 创建的 Provider/Model/CapabilityState 没有进入 Runtime 执行链。当前 Researchflow LLM 生产调用未接通，属于功能闭环缺失。
- Notification：Server Bootstrap 只装配 EventReceiver 和 Research/Researchflow Outbox Relay；未发现 Fanout/Delivery Worker 或 RecipientDirectory 生产 Adapter。Notification Worker/身份目录依赖文档仍为 BLOCKED，源码与文档一致。
- WebUI：与 `quant-research-parameters-1.0.0.schema.json` 比较，symbol/date 格式、Factor enum、三个 Limit 最小值 20/6/61 与 max 1000 当前一致，未发现值漂移。重复 UX 校验可保留，但服务端 Schema 是唯一权威；未来可考虑发布/生成客户端 Schema。
- 当前 A-02/A-03/A-04 仍为 PARTIAL，A-05 调整为 IN_PROGRESS；总体进度 **12%（仅审查进度）**。未修改生产代码；Go Build/Test/Race/Vet/required-checks 均 `not_run`。

### 2026-12-01 Owner Run 授权生命周期与路由续审（repair_all @ b44d429a0369ab316342c3c2bb861f84a5f8a165）

- 本轮开始核对分支最新 HEAD：`b44d429a0369ab316342c3c2bb861f84a5f8a165`；确认仍在 `repair_all`。重新读取根目录 `AGENTS.md` 与 06-联调收尾唯一入口 README。本轮仅审计并更新治理文档，未修改生产代码。
- **AUDIT-008 已排除**：检查 Researchflow Storage 全部生产 Go 文件及 Migration，未发现幂等归属记录的 DELETE/TRUNCATE、清理 Worker、TTL 或保留期删除。V1 Migration 的归属外键没有级联删除，且 Run Repository 没有 Run 删除操作。当前应用不存在自动清理导致 Run 仍在但 Owner 关联消失的路径；无需增加额外授权表或复杂 ACL。
- **HTTP 资源入口已枚举**：Researchflow 只注册 CreateRun、GetRun、CancelRun、Run Results 四类路由；没有独立 Stage/Attempt/Stage Output/RunResult HTTP 读取接口。全部路由先经 Owner Session 认证；Get/Cancel 走 Researchflow Application 授权；Results 先 GetRun 完成 Run 资源归属检查，再由 Quant 验证 Run/Stage Output 关联并读取结果。
- 内部 `GetStageOutputForRunStage`、`AttemptReader`、`StageOutputResourceReader` 属于模块内部查询能力，不是 HTTP 入口。不能将内部 Storage Reader 误判为可绕过授权的对外接口。
- 额外发现：Researchflow `GetRunResultService` 是内部完整 RunResult 查询用例，但当前 Server 路由未暴露它；当前 `/results` 实际是 Quant 领域结果读取。该用例的预期消费者需在 A-02 消费者矩阵继续核实，暂不删除，也不视为授权漏洞。
- 本轮没有生产代码变更。Go Build/Test/Race/Vet/required-checks 均 `not_run`。总体进度维持 **12%（仅审查进度）**；A-02 的 HTTP 路由授权入口核验有进展，但 Bootstrap alias 全量消费者矩阵仍未完成。
### 2026-12-01 Researchflow HTTP DTO 与 publicdto 对照续审（repair_all @ f2b133e68e2faf1cdeda7abc41a346d728e19f14）

- 已对照 `internal/researchflow/publicdto/dto.go`、Run/Stage/ResultSummary Schema、Golden、Domain 类型和 `researchflow_http.go`。
- Run/Stage 的 publicdto 字段与 Server 自建响应字段基本一一对应；publicdto 还包含 ResultSummary 的深拷贝/集合规范化。Server 当前仍直接序列化 Domain ResultSummary，并通过 Bootstrap alias 消费 Domain Run/Stage/Command。
- 不将潜在 nil 集合差异直接定性为现有生产缺陷：`state.buildTerminalSummary` 已显式初始化所有 ResultSummary 集合；但 Server Handler 测试没有对完整响应做 Schema 校验，而 publicdto 自己已有 Schema/Golden 测试。迁移前需要补 Handler 兼容性测试，确保现有 HTTP JSON 不发生无意变化。
- 下一步方案方向：Researchflow 提供稳定的 Application/Bootstrap Read DTO，Server 不再消费 Domain Run/Stage；Server 只处理 HTTP 封装。写入 `CreateRunCommand` 单独评估，不与读取 DTO 混合处理。
- A-02/ARCH-003/ARCH-006 仍未完成整改。本轮仅审计和文档记录，未修改生产代码、未运行测试；Go Build/Test/Race/Vet/required-checks 均 `not_run`。总体进度维持 **12%（仅审查进度）**。

### 2026-12-01 Researchflow Bootstrap / StageContract 消费者矩阵续审（repair_all @ 725efba60cdd1e3114f9fc855f6fc637b3d18203）

本轮开始前核对分支仍为 repair_all，HEAD 为 725efba60cdd1e3114f9fc855f6fc637b3d18203；已重新读取 AGENTS.md、06-联调收尾 README、主控、台账和专项计划。仅审计并更新文档，未改生产代码。

#### A-02 Researchflow Bootstrap API：已确认的生产消费者

- RunStatus/StageStatus/ResultSummary/Run/Stage/CreateRunCommand：Server HTTP Handler 用于请求解码、响应投影和状态映射；CreateRunResult 被结果关联读取和 HTTP Run Results 授权链消费。Domain 类型 alias 仍使 Server 传输层直接耦合 Domain。
- RequestIdentity/DatabaseClock/IDGenerator：Owner Services 与 Execution Composition 的可信身份、数据库时钟和 ID 生成依赖；Clock/ID 是合理的 Root 提供资源，身份接口应继续保持模块定义的稳定 Port。
- StageExecutor/StageExecutionRequest/StageExecutionResult/StageExecutorRegistration：News/Quant Stage Executor 与 Server 注册表消费。执行请求/结果当前仍暴露 Researchflow Application 结构类型；Server 通过逐个 Stage Code 注册具体 Executor。
- ResourcePolicyResolver/ResourcePolicySnapshot/ResourcePolicyStore：Server 构造 Resource Policy Registry、合并 Provider Inventory，并实现 Resolver。Registry 实现类型与 Resolver Port 应区分；Root 可以提供资源清单，但不应维护各模块 Provider/Stage 清单。
- Registry/StageOutputRegistry/StageOutputRegistryResolver：Server 持有 News/Quant Registry、合并 Registry Set 并向 Runtime 注入 Resolver。Registry/StageOutputRegistry 是同一实现的两个 alias 名称，存在重复公开命名；Root 仍掌握具体 Registry 组合步骤。
- ParameterSchemaStore/ApplicabilityEvaluator/WorkflowTemplate：Server 装配并注入模板前置依赖，调用 Researchflow Bootstrap 的 News/Quant 专用 Template Builder。Template 规则实现已归 Researchflow；但 Root 决定具体模板清单、装配时机和哪些 Stage 完整后发布。模板归属不应迁出 Researchflow，Root 应只选择模块提供的能力集合。
- StageOutputExpectation/StageOutputResource：Server 的 News Evidence 与 Quant Result Association Verifier 使用，用于读取和校验 Run Stage Output。跨模块读取需求合理，但关联发现与 Stage-specific Output 解码规则当前仍留在 Server。
- CancelRunService/CreateRunService/GetRunService：由 Researchflow Bootstrap 的 NewOwnerServices 构造，Server 持有并用于 HTTP 请求。该装配方向正确。
- OutboxMessage/OutboxStore/OutboxDispatcher/OutboxDispatcherConfig/OutboxDispatchResult：由 internal/server/relay/researchflow_notification.go 的 Relay 消费；NewOutboxDispatcher 由 Relay 调用，Outbox Publisher 由 Server Relay 实现。此为真实跨模块 Outbox Port，不应误删。
- StageSucceeded/StageDegraded 与 ErrStageOutputIntegrity：Server 结果/证据关联校验使用；HTTP 错误映射使用认证、授权、Command、幂等和 Run 状态相关错误哨兵。稳定错误契约有真实消费者。
- PersistenceStore（定义于 bootstrap/persistence.go，非 api.go alias）：当前把 RuntimeStore、RunRepository、RunAccessAuthorizer、RunCancellationStore、StageOutputResourceReader、AttemptReader、OutboxStore 合并成一个复合接口；Server 同时将同一对象传给 Owner Services、Runtime 和 Notification Relay。该复合面过宽，下一步应按真实消费者分拆窄能力或由 Researchflow Module Facade 负责装配，避免 Root 直接持有整个 Repository 的全部内部 Port。
- Persistence.StageOutputReader() 当前返回具体的 *application.GetStageOutputForRunStage。Server 将它用于结果/证据关联读取；跨模块公开返回值应收敛为窄 Reader Port，而不是具体 Use Case 类型。
- TemplatePublisher 仍是 Root 发布模板的公开 Port；由于 Workflow Template 归 Researchflow，后续应评估由 Researchflow Bootstrap 接管校验完成后的发布，但 Server 保留启动生命周期编排。

#### A-02 已确认的组合根业务细节泄漏

- researchflow_execution_composition.go 逐个构造 News/Quant Stage，合并 Provider Inventory，构造 ResourcePolicy Registry，决定六类 Template 的启用条件，合并 Output Registry，并按 Stage Code 构建 Executor Registration。
- researchflow_runtime.go 维护四个 Quant Stage Code 的身份注入白名单；并逐个对 SMA20/Factor/Trend 检查 Eastmoney DailyBars Provider。Quant 身份需求和 Provider 能力预检应由模块能力描述提供，Root 只提供已验证的 Principal/共享资源。
- Server 中的 News/Quant 专用 Template Builder 多为 Researchflow Bootstrap 的薄转发；不要把这些转发本身误判为模板规则实现。真实问题是 Root 仍掌握 Stage 清单和组合条件，而不是 Researchflow 拥有专用 Template。
- internal/server/relay/researchflow_notification.go 消费 Researchflow Outbox Port，但同时解析并验证 terminal Payload 的 Status、TerminationReason、ResultSummaryRef、SystemAsOf、FinishedAt 等 Researchflow 领域语义。该校验逻辑应归 Researchflow 事件生产方；Relay 保留 Envelope/传输、Lease 和 EventReceiver 投递职责。此问题与 Outbox Port 本身分开治理。

#### A-03 News/Quant StageContract：已确认消费者

- News FeedCollectionAdapter 被 Server news_feed_stage.go 直接持有；FeedCollectionOutput 被 Server news_evidence_association.go 解码。两者是 News Stage 实现/数据 DTO，不应作为 Root 的长期模块装配契约；应由 News Bootstrap 提供自包含 Stage Capability，并由 News/Researchflow 公开 Output 解析/关联能力。
- News Search/Feed 的 Stage Code、Output Type、Schema Version、Schema Ref 与 Validator 被 Researchflow Bootstrap 模板及 Server Evidence Association 使用。这些是稳定的跨模块契约，应保留在 News 的权威定义处。
- Quant SMA20Adapter/FactorAdapter/TrendAdapter/RiskAdapter 被 Server 四个 Quant Stage Composition 直接持有，属于实现类型泄漏。
- Quant SMA20Output/FactorOutput/TrendOutput/RiskOutput 被 Server quant_result_association.go 用于从已校验 Stage Output 中解析 ResultID；它们是有实际消费者的公开输出 DTO。关联解析规则可考虑收回 Quant Bootstrap 提供的能力，Server 不应重复掌握四类 Stage 的解析细节。
- Quant Stage Code、Output Type、Schema Version、Provider Code 与 Payload/Quality Validator 被 Researchflow 模板、Quant Bootstrap Registry、Server Runtime/Association 使用；它们是稳定 Stage Contract，不能与 Adapter 类型一起删除。
- **纠正前述初步判断**：Quant SnapshotCreateRequest/SnapshotReferences/DailyBarsCloseSeriesSnapshotCreator 有真实生产消费者。Server 的 quant_data_snapshot_adapter.go 使用 SnapshotCreateRequest、SnapshotReferences、SMA20PurposeCode；Quant Bootstrap 的 stage_adapters.go 使用 DailyBarsCloseSeriesSnapshotCreator。它们是 Data→Quant 的稳定输入 Port，不得移除或机械迁移。
- News PayloadValidator、Quant PayloadValidator 均为各自包内独立命名函数类型；是否需要对外公开也应结合 Descriptor 的实际签名确认，暂不改动。

#### 当前状态与后续

- A-02：继续 PARTIAL。已明确 Outbox 不是无用导出；重点剩余是 Persistence 复合接口、StageOutputReader 具体实现返回、Stage/Provider 清单与身份分类从 Root 收回模块能力描述。
- A-03：继续 PARTIAL。Adapter/Output DTO 的真实消费者已明确；Snapshot Creator 等剩余导出待最终全仓引用核验。
- A-05 仍未启动，Platform/Server 全量依赖矩阵未完成；总体进度维持 12%（仅审查进度）。
- 本轮未修改生产代码，未运行 Build/Test/Race/Vet/CI，均为 not_run。


### 2026-12-01 Platform 生产依赖方向全量核查（repair_all @ 7f44d64890511f48ef865aee2c87b348ed1d8853）

- 检查范围：internal/platform 下全部 25 个生产 Go 文件（不含测试文件），逐文件读取 import。
- 未发现任何 Platform 包导入 Data、News、Quant、Research、Researchflow、LLM、Notification、Server 或 WebUI 等上层/领域模块。
- 跨包依赖仅在 Platform 内部：Diagnostics→Fault/Time；HTTP Client→Fault/Observability；Security→Fault/Storage/Config；Storage→Fault。Config、Fault、Observability、TCP Client、Time 等基础包未依赖其它项目内部模块。
- AUDIT-001（Platform 生产依赖方向）标记为已排除。此结论仅覆盖生产 Import 方向，不代表 AUDIT-005 的 Platform 对外 API、错误语义、身份跨界和真实消费者矩阵已完成。
- A-04 仍为 PARTIAL；AUDIT-005 继续核对 Platform 公共 API/错误/身份契约。总体进度仍按 12% 统计，避免把单项 Import 审查误算成整体整改进度。
- 本轮仅审计和文档更新，未修改生产代码，未运行 Build/Test/Race/Vet/CI，均为 not_run。


### 2026-12-01 Server HTTP Router 与 Data Policy 路由挂载审查（repair_all @ fc1e359150aa6bfdec95b461a253ff2bf0d3d072）

- 枚举 Server 对外 HTTP 入口：Health/Readiness/Diagnostics、Market Data、Owner Session、Data Authorization Policy、Researchflow Run API。旧 Analysis 路由已退役，router_test.go 对 /api/v1/analysis/runs 和 /api/v1/analysis/runs/{id} 均断言 404；根路径 legacyHandler 是 Platform Router 的 Data/Health 路由集合，不是旧 Analysis Handler。
- 确认 API-001：data_policy_http.go 的 newDataPolicyHTTPHandlerWithDependencies 注册了 daily-bars、security-status-facts、order-book-facts 三组策略接口；但 router.go 只将 /api/v1/owner/data/daily-bars-access-policy 及其子路径挂载到该 Handler。security-status-facts-access-policy 和 order-book-facts-access-policy 是 sibling 路径，不匹配 daily-bars 前缀，Root Router 没有其它挂载点。
- data_policy_http_test.go 已直接测试 security-status-facts 和 order-book-facts Handler 路由，但这些测试绕过 newHTTPHandler；router_test.go 没有 Owner Session 已启用时的 Data Policy sibling 路由集成覆盖。因此 Handler 单测通过不能证明生产 HTTP 入口可达。
- 影响：Owner Session 已启用时，交易状态事实和盘口事实授权策略接口会在 Root Router 返回 404，无法通过预期 API 管理这些数据类的独立授权策略。当前属于 Server 路由装配缺陷，不是 Data/Quant 授权业务规则缺陷。
- 修复建议：在 router.go 为 security-status-facts-access-policy 与 order-book-facts-access-policy 显式挂载 exact 与 trailing-slash 路径（或使用受限的 /api/v1/owner/data/ 前缀并由内部 mux 负责 404）；补 Root Router 集成测试，验证无 Session 时命中路由后返回 401、有效 Owner Session 可分别进入对应 policy manager。不得把两种数据类回落到日线策略。
- 本轮没有修改生产代码。由于当前执行环境无法访问 GitHub clone，未能本地运行测试；该修复前失败证据待 Router 集成测试在可运行环境执行。Build/Test/Race/Vet/CI 均 not_run。

### 2026-12-01 继续审查进度（当前文档提交基线 5c4b34fc1fe9a697e3af18205f47710bc3a21603）

- A-02 Researchflow Bootstrap：新增确认 PersistenceStore 复合接口过宽、StageOutputReader 返回内部 Use Case 具体类型、Registry 双 alias 重复暴露；Outbox 和通用 Executor Port 保留。完整消费者矩阵仍未完成。
- API-001 Data Policy sibling 路由：根因已确认，尚未增加 Root Router 回归测试或修改挂载。测试环境无法本地运行，不能声称取得修复前失败证据。
- AUDIT-008 Owner Run 归属清理：已排除，不进入生产整改。
- 本轮没有生产代码改动；Go Test/Build/Race/Vet/CI 均未运行。
- 总体进度仍为 12%（审计与方案准备阶段），不得把审计完成率误写成可部署完成率。


### 2026-12-01 当前节点续审与任务推进（repair_all @ 9abfc9fba8edd100d2d1c35446f4eb0449dbf3bb）

- 已重新核对 AGENTS.md、06-联调收尾 README 和最新分支 HEAD。当前分支 repair_all，HEAD 9abfc9fba8edd100d2d1c35446f4eb0449dbf3bb；本轮未发现新生产提交。
- API-001 复核仍为已确认 P1：Root Router 仅挂载日线 Data Policy 路由，交易状态事实与盘口事实两个 sibling 路由仍未挂载。测试需要支持 CurrentFor/PublishFor 并记录 PolicyRef 的 Manager，验证无 Session 401 与有效 Owner Session 命中正确策略类型。由于本执行环境无法运行仓库测试，本轮未补写或提交未验证测试，也未修改 Router。
- A-02 有实质进展：PersistenceStore 的实际消费者可分为 Runtime、Owner Services、Outbox Relay、StageOutput Association 四组；StageOutputReader 返回内部 Use Case 类型的问题再次由当前源码确认。后续接口方案按这四组收敛，不按单方法过度拆分。
- A-03 有实质进展：明确 News/Quant StageContract 中应保留稳定 Stage Identity/Schema/Validator 和 Quant Snapshot Port；应从 Root 退回生产模块的是 Feed/Quant Adapter 实现类型及 Stage-specific Output 解码/提取规则。Output DTO 在消费者迁移后再决定是否公开。
- GetRunResultService 已读取其实现，确认其具有独立的完整 RunResult 授权读取语义；但尚未完成全仓生产引用扫描，不得删除或标记无用。
- 本轮只完成源码审计和文档更新，未修改生产代码。Go Build/Test/Race/Vet/required-checks 均 not_run。API-001 修复前失败证据仍缺失，不能标记实施或验证完成。
- 总体进度仍为 **12%（审计与方案准备）**；A-02/A-03 保持 PARTIAL，A-05 IN_PROGRESS。该比例不代表生产架构整改或可部署程度。
### 2026-12-01 多项源码续审进度（源码基线 9abfc9fba8edd100d2d1c35446f4eb0449dbf3bb）

- 本轮继续核对 News/Quant Bootstrap、Researchflow Persistence/Runtime/Owner/Outbox、Server Execution Composition/Runtime/Result Association 和模板入口，新增完成组合根业务清单、身份注入、Stage Output 关联解析与 Persistence 消费者边界的源码复核。
- ARCH-001：进一步确认 Server 持有具体 Stage 清单，并决定 Provider/Source inventory、Registry Set、模板启用条件和 Executor Registration；仍为已确认，未实施。
- ARCH-002：进一步确认 Runtime 按 Quant Stage Code switch 注入 Service Principal，按具体 SMA20/Factor/Trend Stage 做 Provider preflight；应改为 Stage Capability 声明身份与资源要求，未实施。
- ARCH-004：进一步确认 Server Result/Evidence Association 持有 Stage allowlist、Schema/Validator 和 Output DTO 解码/身份提取；Run 级授权顺序必须保留，Stage-specific Parser 应回到 News/Quant，未实施。
- ARCH-005：进一步确认 News Feed、Quant 四类 Adapter 仍被 Server composition 持有；现有 News/Quant Bootstrap Executor 仍需 Root 注入具体 Adapter/Factory，尚未形成模块自包含 Stage Capability，未实施。
- AUDIT-002：PersistenceStore 对 Root 过宽；真实消费者可分 Runtime、Owner、Outbox、StageOutput 四组。RuntimeStore 内部的多种生命周期 Store 能力是合理组合，不应过度拆分；AttemptReader 应留在 StageOutputReader 内部组装。
- 未决：GetRunResultService 全仓生产引用扫描、PayloadValidator 全仓消费者扫描、Outbox Store 与 DatabaseClock 的实际类型断言关系。未据此删除任何导出。
- API-001 仍为已确认 P1，未补未运行测试、未修改代码。由于无法在当前执行环境运行仓库测试，AGENTS 要求的修复前失败证据未取得。
- 本轮生产代码改动 0；Build/Test/Race/Vet/required-checks 均 not_run。总体进度仍为 **12%（审计/方案阶段）**，没有把审计推进折算为可部署完成率。
- 补充核实 Outbox：当前 MySQLRunRepository 明确实现 DatabaseClock，且作为 OutboxStore 的动态实现传入 Relay，现有 Dispatcher 重试时的 Clock 类型断言有真实生产实现支撑，不计为当前缺陷；未来收敛 Persistence Facade 时应显式表达该共同要求。

### 2026-12-01 跨模块修复执行记录：API-001

- 责任模块：Server；问题编号：API-001；状态：已验证。
- 修复前 Root 集成测试在 `d4e6519` 明确复现四条事实策略路由 404。
- `7d888bf` 将 Root Data Policy 路由挂载统一为 `/api/v1/owner/data/`，由内部 mux 负责具体路由和未知路径拒绝。
- `a1c2882` 为 POST 测试补充合法 Origin；`48a2e80` 修正 News Feed 集成测试，使断言符合 Stage Port 的失败结果协议。
- 代码 SHA `48a2e80adacb276bd312a6c750b3f13a8f36a20a` 的 Required checks、Go test suite、Integration CI 全部 completed/success。
- 本轮关闭一个可复现的 P1 路由缺陷；不提高 P1-0 总体完成状态。ARCH-001/002/004/005 与 Researchflow Persistence/API 边界仍是主线。
- 当前总体进度：**13%**。A-02/A-03/A-04 仍为 PARTIAL，A-05 IN_PROGRESS；P1-0 继续 IN_PROGRESS。该比例只反映本轮增加一个已验证修复，不代表可部署或完整研究闭环。


### 2026-12-01 Stage Capability 主线续作

- 本轮开始核对：`repair_all @ de2c82ad3293fc70f61226cdac2d37f89db0a948`；生产源码基线为 `48a2e80adacb276bd312a6c750b3f13a8f36a20a`。
- 重新读取 AGENTS.md 和本目录 README；未切换分支。当前执行环境通过 GitHub API 操作，无法提供本地 `git status`、`origin/repair_all` 跟踪引用或本地 `git diff --check` 证据；本轮只做文档与契约设计，不宣称本地命令已执行。
- 完成 News Feed/Search、Quant 四类 Stage、Researchflow Stage Port、Output Registry、ResourcePolicy 及 Server Runtime 的定点生产调用链核对。
- 纠正边界：Researchflow 已拥有 Template Builder 与 DAG/Retry/Propagation 规则；Root 的问题是逐项调用模板构造、维护模板/Registry/Executor 集合与可用性判断，不是 Template 实现代码仍归 Server。
- B-01 已形成能力集合设计：复用现有 Registration/Output Descriptor/ResourcePolicy Snapshot，新增设计重点是模块级能力集合、资源清单与可信身份要求；不创建平行 Executor 或 Registry。
- 明确合法边界：Data→Quant Snapshot/Facts Port 和 Root 的显式 DTO 转换继续保留；News Feed/Quant Stage Adapter 实现 alias 及 Stage-specific Output Parser 是迁移对象；Run Owner 授权先行必须保留。
- 当前状态：B-01 IN_PROGRESS；C-01A/C-01B 尚未开始；生产代码修改 0；测试/CI not_run。本轮总体进度仍为 13%，不因文档设计推进折算生产完成率。


### 2026-12-01 Stage Capability 通用契约实现记录

- 当前执行分支 `repair_all`，最新 HEAD：`8ceeff497886f2a2adf424f25b8b668c56d9b0a8`。
- 新增 `internal/researchflow/stageport/capabilities.go` 与 `capabilities_test.go`，复用既有 Stage Port，声明模块 Stage、输出 Registry、资源 inventory 和服务身份要求。
- Validate 规则覆盖 StageCode 唯一、Executor 非空、Output Registry Version 唯一、输出条目引用已注册 Stage、Payload/Quality Validator 完整、ResourcePolicy inventory 引用一致、资源类型和重复值校验、PrincipalRef/Scope 完整。
- 空 Provider inventory 允许声明但不产生可用资源；Feed Source/Endpoint inventory 必须非空。既有 ResourcePolicy 在 Run 创建/执行阶段继续执行最终校验和失败关闭。
- 测试先行：`7d34fe0` 的 gofmt 问题已修正；`8326a50` 的 Required checks 暴露 gofmt 对齐问题并修正；实现前 Go vet 的真实失败为 `ModuleCapabilities` undefined。实现后 `8ceeff4` Required checks success；Go test suite/Integration CI 在只差 gofmt 对齐的 `8326a50` success，最终 SHA 的专项工作流独立复验待后续整体改造完成后统一执行。
- 本轮没有修改 News/Quant/Server Stage 生产装配；B-01 仍 IN_PROGRESS，C-01A/C-01B 未开始；总体进度仍为 13%。


### 2026-12-01 News Stage Capability 首轮实施（当前代码节点 ee99329 / 986a657）

- `internal/news/bootstrap/researchflow_capabilities.go` 新增 News 统一 Researchflow 能力出口：内部组装 Search ProviderSet、Search Executor、可选 Feed Stage/Executor；统一返回 Stage Registration、Output Registry Descriptor 与 Provider/Source Endpoint Resource Inventory。
- Feed Adapter、Feed Source Policy、Provider Output Policy 由 News 能力对象私有持有；Server 不再从 News Bootstrap 取得 Feed Adapter，也不再自行创建 Search/Feed Executor。
- Server `researchflow_execution_composition.go` 已切换为消费 News 能力声明，按声明构建 News Output Registry、资源策略 inventory、Researchflow Stage Executor Registration 和 News 模板；Feed Policy 发布通过 News 能力对象完成，保留原先在组合 preflight 后发布的顺序。
- Run ResourcePolicy Snapshot 校验、历史 Run 对已删除 Provider 的 skipped 行为、Feed Source/Endpoint 资源引用和策略版本 CAS 发布逻辑未改写。
- 当前仍未完成：删除 Server 中已失去生产调用的新旧 News Stage Composition 源文件/测试；确认所有 News Stage 身份要求是否需要声明；补能力集合构造、Server 组合和 Feed 策略发布测试；本轮尚未运行 gofmt、Build/Test/Race/Vet/CI。
- 因旧 Server Stage Composition 代码仍留在仓库且测试未验，本轮不关闭 ARCH-001/005；ARCH-002/004 不受本轮影响。

### 2026-12-01 News Bootstrap 第二轮：移除 Server 生产装配残留

- 当前分支：repair_all；本轮基线 HEAD：5f9b76fee82d3e7274a41bbd54b3e8826a56cf3b。
- 删除 Server 生产源码中的 News Search/Feed Stage Composition、Executor wrapper 和 Workflow Template 转发文件。对应的旧测试辅助实现暂时收敛到 _test.go，不再进入 Server 生产构建；保留现有 Stage 行为测试，避免以删测试方式掩盖行为回归。
- newsFeedIngestID 从 Feed Composition 文件拆到独立的 news_feed_ingest_id.go。该 ID generator 是 Root 提供的共享身份/资源生成依赖，News Bootstrap 接收函数注入；Server 不再负责 Feed Adapter 构造。
- 新增 News Bootstrap 能力集合测试，覆盖 Feed 未配置时仅声明 Search、Feed 配置时 Search/Feed registration 与资源清单、Output Registry 版本，以及 Declaration 防御性拷贝和必需依赖校验。
- 本轮不把旧 Server 测试辅助文件视为最终状态：后续应将其余 Search/Feed Stage 行为测试迁入 internal/news/bootstrap，Server 包只保留真实 Root 装配/集成测试。
- 本轮代码尚未运行 gofmt、Build、Test、Race、Vet 或 CI；不得标记通过。ARCH-001/005 仍未关闭，ARCH-002/004 尚未处理。

### 2026-12-01 Quant Stage Capability 模块内组装首轮

- Quant Bootstrap 新增 ResearchflowCapabilities 工厂：内部组装 SMA20、Factor、Trend、Risk 四类 Stage Adapter 与 Executor，声明四类 Output Registry Descriptor、DailyBars Provider Resource Inventory 和统一 `quant` / `data:read` 服务身份要求。
- 工厂接收 Root 提供的 Data Snapshot/Facts Port、Quant Result Repository、时钟和 Risk Decision ID Generator；不依赖 Data Bootstrap 或 Platform Principal 具体类型。Data→Quant DTO 转换桥仍由 Root 持有，符合既定跨模块连接边界。
- 没有受支持的 Quant DailyBars Provider 时不产生 Quant 能力，避免出现只有 Risk 或半套 Quant Stage 的装配。
- 当前只完成 Quant Bootstrap 能力集合本身及初始测试；Server 仍在逐个创建 Quant Stage，尚未消费新能力声明，身份 allowlist 尚未迁出。下一步将 Server 的四类 Stage 组装改为创建并消费 Quant 能力集合，再把 Runtime 身份注入改为读取声明，不再按 Stage Code switch。
- 测试/Build/Race/Vet/CI 尚未运行；ARCH-002/005 不关闭。

### 2026-12-01 Quant Server 消费路径迁移第二轮

- Server Researchflow composition 已开始消费 Quant Bootstrap 的 `ResearchflowCapabilities`：通过 Root 持有的 Data→Quant DTO 桥、Quant Result Repository、时钟和 Decision ID Generator 注入依赖；Dispatcher 的 Quant Executor registrations 改为读取模块能力声明，不再由 Server 逐个指定 Stage Executor。
- Quant DailyBars Provider ResourceInventory 改为读取 Quant 能力声明；Quant Result 读取由 Quant Bootstrap 直接使用其私有 Result Repository，并在读取前验证 Run/Stage Output 关联。
- Runtime 的服务身份处理改为读取 `StageCapability.ServiceIdentity`，按声明的 PrincipalRef/RequiredScopes 做启动前校验和执行时可信 Principal 注入。已移除 Runtime 中按 Quant Stage Code 判断的身份白名单函数。
- 仍未完成：Server 目前仍调用四个 `newQuant*StageComposition` 来重复构造 Adapter/Executor，并使用它们持有的 Output Registry/模板元数据；下一步必须删除这套重复生产装配，只保留 Data DTO 桥和模板所需描述符/Registry。需同时核对 Risk Stage 是否误用 DailyBars inventory 作为依赖约束。
- 本轮仅完成代码修改与文档记录；未运行 gofmt、Build、Test、Race、Vet 或 CI。ARCH-002/005 不关闭。

### 2026-12-01 Quant 重复 Stage 装配清理第三轮

- 四个 `newQuant*StageComposition` 已收敛为模板所需的 Output Registry/元数据视图，不再在 Server 内创建 Quant Stage Adapter 或 Executor；真正执行的四类 Adapter/Executor 由 Quant Bootstrap 能力集合提供，Dispatcher 已使用该能力集合。
- 修复 News Bootstrap 迁移后 Owner Composition 仍引用旧 `execution.newsStage` 的残留，Owner 组合现在持有 News `ResearchflowCapabilities`。
- Server 仍逐个建立四个模板元数据视图，并分别构建 Output Registry；下一步应直接消费 Quant capability 声明的 OutputRegistry descriptors，集中构建 Registry Set 和模板集合，随后删除四个 Server Stage Composition 源文件及其生产 Executor wrapper（保留/迁移必要行为测试）。
- 未执行 gofmt、Build、Test、Race、Vet 或 CI；本轮提交不代表通过验证。

### 2026-12-01 Quant Output Registry 声明消费第四轮

- Server 不再从 Quant 的静态 Stage Descriptor 函数分别构建 Registry。现在从 `quantCapabilities.Declaration().OutputRegistries` 统一创建 Registry，并按 descriptor 内的 Stage Code 绑定给模板视图。
- 四个 `newQuant*StageComposition` 已进一步降为轻量模板视图构造，不再创建 Adapter、Executor 或 Output Registry；实际执行器与输出契约来源统一到 Quant Bootstrap 能力声明。
- 仍需将四个模板视图与模板组装迁入 Researchflow Bootstrap 的统一模板集合，并删除 Server 侧 Stage 专用 wrapper/重复模板元数据。当前未执行 Go 格式化和测试验证。

### 2026-12-01 Researchflow 能力声明投影收敛第五轮

- 新增 Researchflow Bootstrap `BuildModuleOutputRegistries`：校验模块能力声明、按 OutputRegistry descriptor 构建 Registry，并按 Stage Code 建立映射；同一 descriptor 多 Stage 共享同一 Registry，返回 Registry 列表为防御性拷贝。
- 新增 `BuildModuleStageExecutorDispatcher`：统一校验模块声明、适配 Stage Port Executor 并构建 Dispatcher。Server 不再手写遍历 News/Quant Stage registrations。
- Server News/Quant Output Registry 的构建改为消费统一 Bootstrap 投影入口；News Registry 不再假设 `OutputRegistries[0]` 就是唯一有效结构。Quant Stage Registry 查找失败会 fail-closed 返回错误。
- 当前尚未完成模板集合迁移：Server 仍逐个准备 Quant Stage 模板视图并调用单模板 Builder；ResourcePolicy inventories 仍由 Server 拼装。下一步将这两项继续迁入 Researchflow Bootstrap，但必须保持 News Feed 发布时机、各模板版本与现有策略语义不变。
- 新增能力投影单元测试，覆盖多模块/多 Stage Registry 共享、重复 Stage 所有权拒绝、Dispatcher 实际执行与非法声明 fail-closed。未执行 gofmt/Build/Test/Race/Vet/CI。

### 2026-12-01 ResourcePolicy 组装迁移进展

- Researchflow Bootstrap 新增 `BuildModuleResourcePolicies`，从 News/Quant `ModuleCapabilities.ResourceInventories` 聚合 Provider 与 Source/Endpoint inventory，并统一创建 ResourcePolicy Registry/Resolver。
- Server 已移除自行维护的 `providerInventories`、`sourceEndpointInventories` 和 `configuredResourcePolicyResolver`，改为传递模块能力声明给 Researchflow Bootstrap。Server 仍为模板 preflight 提供 Researchflow Registry，但不再自己解释各模块资源清单并拼接 Resolver。
- 新增单测覆盖多模块 inventory 聚合、Source/Endpoint 快照、未声明 Policy 拒绝、重复 Policy 所有权拒绝及 Context 取消。
- 模板集合迁移、Stage Output Association 迁回模块、Persistence Facade/公开 API 收敛及真实端到端闭环仍未完成。本轮未运行 gofmt、Build、Test、Race、Vet 或 CI。

### 2026-12-01 News/Quant Stage Output 关联解析归属迁移

- Quant Bootstrap 新增 `ResultAssociationOutputEntries` 与 `ExtractResultID`：四类 Quant Stage 的输出契约和 ResultID 解码由 Quant 自身声明/解析。
- News Bootstrap 新增 `EvidenceAssociationOutputEntries` 与 `ExtractEvidenceIDs`：只有 `news.collect_feeds` 被声明为 Evidence-bearing Stage，且只从成功 Source Outcome 提取 NewsID。
- Server Association 不再维护四类 Quant Stage 的 Schema/Validator/DTO 解码函数，也不再维护 News Feed 的 Stage 输出契约和 Payload 解码；改为消费模块 Bootstrap 的输出声明和解析入口。Server 仍负责 Run↔Stage 关联证明与跨模块读取编排。
- Run Owner 授权先行顺序未改变：Quant GetResult 在 Owner GetRun 之后验证 Run/Stage Output 关联并读取结果；不再存在独立 Quant 策略版本复核。News GetEvidence 保持其自身模块读取规则。
- 新增模块侧 Parser/Descriptor 测试并迁移 Server 关联规格测试。未运行 gofmt、Build、Test、Race、Vet 或 CI。

### 2026-12-01 Researchflow Workflow Set 收敛实施

- 新增 `researchflow/bootstrap.BuildModuleWorkflowSet`：从 News/Quant `ModuleCapabilities` 构建完整 WorkflowTemplate 集合与 Output Registry Set。News Search/Feed、Quant SMA20/Factor/Trend/Risk、Quant Research 的启用条件和 Registry 绑定均由 Researchflow Bootstrap 统一完成。
- Server Execution Composition 不再逐个构建 News/Quant 模板、不再维护 Quant Stage composition 视图，也不再手动组装 Output Registry Set；只提供模块能力声明、ResourcePolicy Registry 和跨模块 Data→Quant DTO bridge。
- Server 的四类 Quant Stage composition/Executor wrapper 源文件已转为 `_test.go` 测试辅助文件；生产代码不再包含逐 Stage Adapter/Executor 装配。测试仍有一部分留在 Server 包，后续应迁入 Quant Bootstrap/Researchflow Bootstrap，不能把测试职责迁移视为完成。
- Data→Quant Provider 支持筛选改由 Quant Bootstrap 执行；Server 只提供 Data 当前 DailyBars Provider 清单，不再复制 Quant Provider allowlist。
- 新增 ModuleWorkflowSet 集成单测，覆盖七份模板、六个 Output Registry 版本和 Feed/Quant 未配置时的模板省略。未运行 gofmt、Build、Test、Race、Vet 或 CI。

### 2026-12-01 Researchflow Persistence/Public DTO 边界

- `StageOutputReader()` 不再向 Server 暴露 `*application.GetStageOutputForRunStage` 具体 Use Case，新增 Researchflow Application `StageOutputAssociationReader` Port，并通过 Bootstrap alias 暴露接口；Quant/News 关联读取消费同一 Port。
- 新增 `publicdto.RunAggregateFromDomain` 与 `CreateRunRequest`，Run/Stage/ResultSummary 响应映射和 CreateRun 请求映射由 Researchflow Public DTO 负责。Server Handler 不再定义/拼装 Run/Stage/ResultSummary 的本地 DTO。
- 新增 DTO 映射与隔离测试。`PersistenceStore` 仍是较宽的复合 Port，需结合完整消费者矩阵再拆分，不以单纯减少接口方法数为目标。
- 本轮尚未运行 gofmt/Build/Test/Race/Vet/CI；ARCH-003 进入实现后待验收状态。

### 2026-12-01 Quant Result Association/Application 收口

- 新增 Quant Application `ResultAssociationVerifier` 与 `GetResultsForRun`。Quant Application 统一负责从已授权 Run Stage 集合发现 ResultID、筛选成功/降级 Stage、读取并校验精确 Stage Output、提取 ResultID、逐个调用受信任 Quant Result Reader。
- Quant Bootstrap 仅从四类 Stage Output Descriptor 构建 `ResultOutputContract` 和 DTO ResultID extractor；不再由 Server 维护 Quant Stage 列表或 Payload 解析。
- Server 仅保留跨模块适配器：Researchflow Run/Stage → Quant `RunStageSet`，Researchflow StageOutput Reader → Quant `StageOutputAssociationReader`。HTTP RunResult 用例先调用 Owner 授权 `GetRun`，再把已授权 Stage 集合交给 Quant `GetResultsForRun`。
- Researchflow Stage Output Reader 新增 ExpectedStageRef/ExpectedOutputRef/ExpectedQualitySummaryRef 精确引用 pinning，防止 GetRun 与 Output 读取之间 Stage 引用变化导致关联错读。
- 新增 Quant Application 关联发现/授权读测试、Researchflow 精确引用 pinning 测试和 Server Owner 授权先行测试。未运行 gofmt、Build、Test、Race、Vet 或 CI。


### 2026-12-02 Researchflow 能力集合与结果关联收尾

- 本轮核对分支：`repair_all`；开始 HEAD：`aaee7ac382011fd4d10d591c2813849e6cca8a2d`。
- 已提交：`a1afcac2c002067a4b661c0173478fea4bdcef1d`（修复 News 未使用导入、将集成测试的原始 Stage Output 检查改为测试专用 Storage Reader，不扩张 OwnerStore）；`0d43084c1b844356ba03fe8e90c106a80356eec2`（Quant 先验证完整 Stage 集合，再读取任何 Stage Output）；`f7fec55b34d63228a128bc6698549dafc605ee7a`（修正适配器导入）；`79aa239cf4b736eee06878c944b296edf3a77b2f`（通过 Quant 公共 contract 暴露存储记录完整性错误，避免 Server 直接依赖 Quant Application）。
- 最新 CI 对 `a1afcac` 曾确认 gofmt、模块依赖边界和 Go Vet 通过；Root Go Test 暴露 Quant Association 测试的结构完整性缺陷。修复后 `0d43084` 的一次 Required Checks 因 Server 直接导入 Quant Application 触发模块依赖门禁；已改为通过 `quant/contract` 暴露错误，不保留跨模块内部依赖。
- `79aa239` 的 Required Checks、Go Test Suite、Integration CI、Quant module validation 已触发；截至本记录写入时仍在运行/排队，不能标记通过。
- 已根据 `a1afcac` 对应 CI 的 `go mod tidy -diff` 输出，整理 `go.sum` 中四组版本记录顺序；没有变更依赖版本。最终是否与 Go 1.23 tidy 输出一致，以新 SHA 的依赖诊断结果为准。
- 当前已确认的代码边界：Researchflow `OwnerStore` 不暴露底层 StageOutputResourceReader；生产关联读取继续走 `StageOutputAssociationReader`。集成测试需要检查不可变原始资源时，独立构造测试专用 Storage Reader，不将存储能力重新加入 Root OwnerStore。
- 当前未关闭：ARCH-001/002/004/005；模板集合生产统一装配已在 Researchflow Bootstrap 实现并由 Server 消费，但 Server 包内残留测试辅助/行为测试仍需按实际责任迁移审查；Persistence Facade、完整报告 Projector、Research Context、LLM/Notification 生产消费者和完整 E2E 仍未完成。


### 2026-12-02 关联完整性与 Worker Runtime 续修

- 后续提交：`b52cb2295a78c1e264248ea5b2713bff230aea92` 修复 Quant Run Stage Adapter 覆盖原始 Stage.RunRef 的问题；此前该映射把聚合 RunRef 写入每个 Stage DTO，导致跨 Run Stage 的真实归属异常被掩盖。现在保留持久化 Stage.RunRef，由 Quant Application 在读取任何 Output 前完成整组结构校验。
- `c741652e666c66a41fec6f0fe2baac76d2c37aa5` / `8596f46648c9c71a06a3039d9da9e603322f8b7c` 移除 Worker Runtime 对 OwnerStore 和 NewsCapabilities 的无关依赖。Runtime 只验证自身执行所需 RuntimeStore、Clock、IDs、Executor、Output Registry 和容量；Owner Application 的 Store/News 能力不应成为 Worker Runtime 的构造门槛。
- `48db63e4ce19fd60a8b017899072d877e3421b83`、`ae431c2153d744afe0526a7ee547c114e00d09c4`、`c4e329d86fec655d1283ad4f891e418715088c38` 将 News MariaDB Runtime 测试夹具调整为只注入 RuntimeStore，不注入 OwnerStore，并修正 gofmt。
- 当前代码 HEAD：`c4e329d86fec655d1283ad4f891e418715088c38`。该 SHA 的 Required checks 已通过 gofmt、模块依赖边界检查、Go Vet；Go Test 正在执行。Go test suite 与 Integration CI 正在执行，尚未取得最终结果。
- 前序 SHA `31d17ac8161d6572e65f52779e4171b5c41b68cb` 的依赖漂移诊断通过；此前 `go mod tidy -diff` 指出的四组 go.sum 记录排序已调整，未变更依赖版本。
- 本轮未关闭 ARCH-001/002/004/005。Server 包内 News/Quant Stage 行为测试辅助仍存在，必须迁回责任模块或证明属于 Root 组合集成测试；不得直接删除以降低覆盖。


### 2026-12-02 最新 HEAD 全量 CI 验收与测试职责迁移盘点

- 验收代码 SHA：`eed82022c8848181bfc7f46a2abe5e94492cbcc4`（分支 `repair_all`）。
- Required checks Run `46797828712`：completed/success。gofmt、模块依赖边界、Go Vet、Go Test、Web Check/Test、Python Contract Test 全部通过。
- Go test suite Run `46797828740`：completed/success。Root Go module 的测试、Race、Vet 均通过；Researchflow 生命周期 MariaDB/Race、Data MariaDB/PIT、News MariaDB/Feed/Server 组合、Research MariaDB、Notification MariaDB/Race、Researchflow module tests/Race/Vet、Research module tests/Race/Vet、WorkerStore tests/Race/Vet、Market Data tests/Race/Vet、Compose 校验和 Docker 镜像构建均通过；News root module dependency drift 诊断通过。
- Integration CI Run `46797828735`：completed/success。完整集成检查通过，包含 Root gofmt/Vet/Go Test、Quant MariaDB 结果与访问审计、News/Research/Researchflow 跨模块测试、Worker Bootstrap MariaDB/Redis、Quant Research L3 MariaDB/Redis、Compose、WebUI 单测和镜像构建。
- 以上结论只对应 SHA `eed8202`。这次 CI 证明当前代码基线通过已有自动化验收，不等同于 ARCH-001/002/004/005 全部关闭，也不代表尚未迁移的测试职责已经合理。
- Server 测试职责盘点（测试文件仍在 `internal/server/bootstrap`）：
  - News Search：`news_search_stage_test.go` 有 9 个测试，覆盖 Provider inventory 稳定性、Output Registry/共享 HTTP Client 配置、Run Provider allowlist、Provider 被移除后的显式 skipped outcome、ResourcePolicy fail-closed、empty/partial/retryable/permanent failure 状态映射、取消传播、输出契约校验和 Stage Code 拒绝。其大部分是 News Stage Executor 行为测试，应迁入 News Bootstrap；Root 只保留能力集合装配和真实 Root 调用链测试。
  - News Feed：`news_feed_stage_test.go` 有 3 个测试，覆盖成功、部分失败可重试、未显式配置时不启用。Executor/状态映射应迁入 News Bootstrap；配置是否使能力进入 Root WorkflowSet 的测试可保留在模块能力测试或 Root 组合测试，避免重复。
  - Quant Factor：9 个测试；Quant Risk：10 个测试；Quant SMA20：5 个测试；Quant Trend：7 个测试。参数严格性、ResourcePolicy、Adapter 输入、状态映射、输出契约和 Data 授权错误映射均属于 Quant Bootstrap/Stage 行为，应迁入 Quant 模块测试。模板 DAG/Propagation/Registry 规则属于 Researchflow Bootstrap，已有模块模板测试优先复用；Server 只保留能力集合进入 Root 的组合验证。
  - News Evidence Association 与 Quant Result Association 的 Server 测试需要逐项区分：Run/Stage 到模块关联 Port 的适配、Owner 授权顺序和 Root 跨模块调用属于 Server 集成测试；Stage Output DTO 解析、ResultID/NewsID 提取和支持的 Stage 清单属于 News/Quant 模块测试。不得把两类测试整体搬走或整体删除。
- 当前迁移结论：模块侧已存在能力集合/Stage Executor 基础测试，但并未覆盖上述 Server Stage 测试的全部行为断言；不能将现有模块测试数量视为已完成等价迁移。下一步以测试函数和断言为粒度迁移，迁移通过后再删除对应 Server 行为测试及 test helper。
- ARCH-001/002/004/005 保持待最终复审状态；不以 CI 通过替代架构职责审查。


### 2026-12-02 News/Quant Stage 行为测试迁移进展（续）

- 当前代码 HEAD：8101acf7885620f9ef1105f4828bd85e73c236f6。
- 已按测试职责将业务行为测试迁入模块 Bootstrap，保留原断言并切换到 Researchflow Stage Port：
  - News Search：6 个 Executor 行为测试迁入 internal/news/bootstrap/search_stage_behavior_test.go；Root 侧保留 3 个组合/输出契约测试。
  - News Feed：3 个执行行为测试迁入 internal/news/bootstrap/feed_stage_behavior_test.go。
  - Quant Factor：5 个 Stage Executor 行为测试迁入 internal/quant/bootstrap/factor_stage_behavior_test.go。
  - Quant SMA20：4 个 Stage Executor 行为测试迁入 internal/quant/bootstrap/sma20_stage_behavior_test.go。
  - Quant Trend：4 个 Stage Executor 行为测试迁入 internal/quant/bootstrap/trend_stage_behavior_test.go。
  - Quant Risk：5 个 Stage Executor 行为测试迁入 internal/quant/bootstrap/risk_stage_behavior_test.go。
- 迁移后 Server 测试仅保留模板/Schema/Dispatcher/Registry/跨模块组合及结果关联等测试；其中模板参数 Schema 与 Workflow 规则仍需要进一步判断是否应该迁入 Researchflow Bootstrap，不能简单以“Server 组合测试”全部保留。
- 当前自动化状态：HEAD 8101acf 的 Required checks、Go test suite、Integration CI、Quant module validation 已触发/排队；尚未取得该 HEAD 的最终通过结果。此前的失败主要是迁移文件 gofmt 格式问题，已按日志逐项修正；以本 HEAD 后续结果为准。
- 下一步：先验证本 HEAD 的编译、行为测试和集成测试；再把 Server 中剩余的模板/Schema/Registry 断言逐项分流到 Researchflow 模块测试或 Root 组合测试，继续保留真实 Root 集成覆盖。
- ARCH-001/002/004/005 不因测试迁移或 CI 通过自动关闭。


### 2026-12-02 Researchflow 参数契约测试归属迁移

- 本轮起点：`45f3360190560328c0193d3a429cd0c6954658bc`；记录时最新 HEAD：`8137066c49665c330b0ddb82e5c0a989eb6279d4`。
- 已修复 Quant Risk 测试缺失 `strings` 导入，以及 Quant SMA20 测试缺失 Researchflow Application 导入导致的编译失败。修复提交：`45f3360`。
- 将 Quant Factor、Quant Trend、Quant Risk 三组参数 Schema 严格性、Golden/文档一致性和 Applicability 版本测试迁入 `internal/researchflow/bootstrap/quant_parameter_schema_test.go`。迁移后由 Researchflow Bootstrap 的公开 `NewParameterSchemaValidator`、`ResearchflowApplicabilityEvaluator` 和权威 Schema 常量直接测试，不再通过 Server 私有别名间接验证。
- 迁移保留原有有效参数、非法参数、Schema snapshot fingerprint、文档字节一致性、Golden 验证和未知 Applicability 版本拒绝断言。Server 中对应 3 个参数测试已移除。
- 本轮累计迁移的业务 Stage 行为测试 31 项，加上参数 Schema/Applicability 契约测试 3 项，共 34 项测试函数已迁入责任模块；这不代表 Server 模板构造/Root 装配测试已全部完成迁移。
- 当前仍需处理：Quant Factor/Trend/Risk/SMA20 单模板冻结断言和 quant.research 合并模板/Registry 断言的归属；需将 Researchflow 模板规则测试归入 Researchflow Bootstrap，保留 Server 的能力集合进入 Root、Dispatcher 路由和跨模块真实调用测试。Server alias 文件需在生产与测试引用全部消失后再评估删除。
- 最新 HEAD `8137066` 的 Required checks、Go test suite、Integration CI 已触发，当前均在运行/排队；不能标记通过。之前 SHA 的失败需与最新 SHA 结果区分。
- ARCH-001/002/004/005 继续保持开放，测试迁移和单次 CI 通过均不自动关闭架构问题。


### 2026-12-02 Researchflow 模板契约测试补强与最新状态

- 当前分支：`repair_all`；本节记录 HEAD：`2175b18d371ac9d66ac995d4cb5794984800eef3`。
- 参数 Schema/Applicability 测试迁移已完成：Quant Factor、Trend、Risk 三项测试函数迁入 Researchflow Bootstrap，旧 Server 对应测试函数已移除，保留非法参数拒绝、Schema fingerprint、Golden/文档一致性和未知 Applicability 版本拒绝断言。
- Researchflow Bootstrap 新增 Quant 模板冻结契约测试，直接以模块能力声明构造 WorkflowSet，并验证 SMA20/Factor/Trend/Risk 单 Stage 模板及 quant.research 合并模板的身份、参数 Schema、Output Registry 版本、Stage Code、Applicability、Retry、Propagation 和 Risk Gate 属性。既有 Server 模板测试尚未全部迁出，后续仍需按断言粒度拆分 Root 装配测试与 Researchflow 规则测试。
- 中间 SHA 曾因迁移测试的 gofmt 格式失败；已按 CI diff 修正 Schema 测试格式、Server 测试多余空行及 WorkflowSet 测试结构字段对齐。上述中间 SHA 的失败不能视为最新 HEAD 的最终结论。
- 最新 HEAD `2175b18` 的 Required checks、Go test suite、Integration CI 已重新触发，尚未取得最终结果；不得提前标记通过。
- 当前累计迁移 34 项测试函数：31 项 News/Quant Stage 行为测试，3 项 Quant 参数 Schema/Applicability 契约测试。新增的 WorkflowSet 模板契约测试归 Researchflow Bootstrap。
- ARCH-001/002/004/005 仍保持开放。News/Quant/Quant Research 模板测试归属迁移、旧模板前置别名清理和 Persistence Facade 复审已完成；下一步继续剩余架构问题复审，再执行最终全仓验收。


### 2026-12-02 中间检查点说明

此前记录的“累计 38 项测试函数迁移”及“Server 模板测试待迁移”属于本轮中间状态，已由下方最终收尾记录覆盖。后续又完成 11 项模板规则测试迁移、旧别名和辅助层清理，以及 Persistence Facade 复审；最终累计为 49 项测试函数迁移。请以紧随其后的收尾记录为当前状态依据。

## 2026-12-02 News/Quant 模板测试归属迁移与 Persistence Facade 复审

- 本轮代码审查基线：`1e7b5b710591da48e2193a78d4e0cabea56f1f64`；工作分支仍为 `repair_all`。
- `249d615` 的 Required Checks、Go test suite、Integration CI 共 13 项均已通过；本轮后续代码提交的 CI 正在运行，不能沿用旧 SHA 的通过结果作为本轮验收。
- **累计完成 49 项测试函数迁移**（此前 38 项 + 本轮 11 项模板规则测试）：News Search 3 项、News Feed 2 项、Quant SMA20/Factor/Trend/Risk 各 1 项、Quant Research 2 项。迁入 Researchflow Bootstrap 后保留独立失败定位，并增加 WorkflowSet 级跨模板契约测试。
- Server 删除旧模板前置别名文件、News 模板测试辅助文件、Quant 模板转发函数/常量和 Quant Research 模板测试辅助文件。Tavily、MariaDB/Redis 等真实 Root 集成测试改为使用 Researchflow Bootstrap 的公开模板身份常量。
- 已扫描 Server Bootstrap 的 33 个生产 Go 文件和 52 个测试 Go 文件；旧模板前置别名无剩余引用。Server 继续保留 Root 能力装配、Dispatcher 路由、跨模块授权/关联及真实集成测试。
- **Persistence Facade 复审结论：当前边界合格，无需继续机械拆分。** Researchflow Bootstrap 内部的 `persistenceStore` 是私有组合接口；对 Root 暴露的 `Persistence` 通过独立方法返回 `RuntimeStore`、`OwnerStore`、`OutboxStore`、`TemplatePublisher`、`DatabaseClock` 和 `StageOutputAssociationReader`。Server Composition 将这些能力分别保存为窄类型；底层仍复用同一个 MySQLRunRepository，不复制 SQL/事务逻辑。AttemptReader 仅作为 Stage Output Reader 的内部组装依赖，不通过 Root Facade 暴露。
- 新增 Persistence Facade 方法签名和 nil receiver 测试。该部分复审通过；AUDIT-002 仍因其他公开 alias/消费者矩阵未全部完成而保持进行中。
- ARCH-001/002/004/005 均保持开放；本轮测试迁移和 Facade 复审不构成关闭这些架构问题的证据。
- 当前代码验收 SHA `5b953dd` 的 13 项 CI 检查已全部通过；全仓最终验收仍未完成。


### 2026-12-02 AUDIT-002 第一轮消费者核验

- 已复核当前分支 HEAD：`885cd488e5c99135084bd8853789eaf9a5f59805`，与上一轮一致。
- 继续审计 Researchflow Bootstrap 公开 API alias：确认 Run/Stage/Owner Service/Stage Output Reader/Resource Policy Resolver 等多项导出仍被 Server 生产组合使用；不能批量删除。
- 识别两组重复 alias 候选（Stage Output Registry、Resource Policy Registry），但全仓引用矩阵尚未完成，暂不修改导出。
- 本轮未修改生产代码；审计范围、已确认消费者和限制详见[模块自包含与组合根依赖收敛计划](./模块自包含与组合根依赖收敛计划.md)及[跨模块问题台账](./跨模块问题台账.md)的 AUDIT-002 续记。
- 当前 P1-0 仍进行中；AUDIT-002 未关闭，ARCH-001/002/004/005 继续保持开放。


### 2026-12-02 AUDIT-002 第二轮 Review 与 Bootstrap API 收敛

- Review 基线：分支 `repair_all`，HEAD `125a75524d62ea6e56dbf07ce9b0f8c2bca7526b`。与已通过 13/13 CI 的代码 SHA `5b953ddacd9c2a23b455ea246bea46018cf86a07` 相比，之间仅有文档提交；本轮代码变更前的生产代码仍对应该已验证基线。
- 修正第一轮误判：`internal/server/bootstrap/researchflow_runtime.go` 的 `principalStageExecutor` 通过 Bootstrap 包使用 `StageExecutor`、`StageExecutionRequest`、`StageExecutionResult`；`internal/server/relay/researchflow_notification.go` 通过 Bootstrap 包使用 `OutboxMessage`、`OutboxStore`、`OutboxDispatcher`、`OutboxDispatcherConfig`、`OutboxDispatchResult`，并调用 `NewOutboxDispatcher`。这些均为真实生产消费者，保留。Runtime 中原本对同一 Bootstrap 包使用两个 import alias，本轮统一为 `researchflowbootstrap`。
- `researchflow_http.go` 已使用 `publicdto.CreateRunRequest` 和 `publicdto.RunAggregateFromDomain`，但 Handler 的投影入口仍接收 Bootstrap 暴露的 Domain `Run/Stage`；Owner GetRun 仍返回 `CreateRunResult`。所以 HTTP wire DTO 已迁移，不代表 Application Read Model 已解耦；ARCH-003/006 继续开放。
- 本轮收敛确认无 Server/Relay 调用方的重复/闲置导出：删除 `Registry` 重复 alias（测试辅助统一使用 `StageOutputRegistry`）、`ResourcePolicyStore/PolicyRegistry`、`StageExecutorRegistration` 及其无调用方 Dispatcher 转发构造器、无调用方的 Registry Set/Resource Policy Registry 构造转发器，以及无消费者的 Policy 错误和资源 ref 常量转发。保留实际生产使用的能力 Port、错误哨兵、Outbox API 和当前 Domain Read Model 过渡类型。
- `AdaptStagePortExecutor`、`ResourcePolicySnapshotToPort`、`BuildStageOutputRegistry`、`ParameterSchemaStore`、`ResourcePolicySnapshot` 仍被 Server 的测试辅助代码引用，暂不删除。该测试辅助代码是独立的测试归属债务，不属于生产 Root 装配。
- 另发现 Server 包仍有 News/Quant test-only Stage Composition/Executor helper；`news_search_stage_test.go` 与 `news_search_stage_mariadb_integration_test.go` 仍调用旧 News 测试组合辅助。需继续区分模块行为测试与真正 Root/跨模块集成测试，不能因 49 项测试迁移完成就认定 Server 测试辅助全部清零。
- 本轮修改范围：Researchflow Bootstrap API、Server Runtime import alias、两个 Server test helper 的重复类型名、主控/台账/专项计划和 Server/Researchflow 模块卡点。针对性 Go 测试与 CI 需在本组代码改动完成后统一执行；提交前未把旧 SHA CI 结果冒充新 SHA 结果。


### 2026-12-02 AUDIT-002 API 清理后的内部调用修正

- 新 SHA `b6186415df3c69298bae7cb54833ac57db965785` 的首次 CI 发现：Bootstrap API 中删除的 `StageExecutorRegistration`、`NewStageExecutorDispatcher`、`NewStageOutputRegistrySet` 还被 Bootstrap 包自身的 `module_capabilities.go` / `module_workflows.go` 使用。该调用方不是跨模块消费者，但删除导出前未将内部调用改为直接依赖权威 Owner 包，属于本轮审计遗漏。
- 已将 Module Capabilities 内部调用改为 `application.StageExecutorRegistration` 与 `execution.NewStageExecutorDispatcher`；WorkflowSet 内部调用改为 `application.NewStageOutputRegistrySet`，并在调用处显式转换 Port slice。公开 Bootstrap façade 不再承担本模块内部转发。
- 首次 CI 同时指出 `api.go` 注释缩进/空行不符合 gofmt，已修正。首次 CI 的失败 SHA 不作为验收结果；修复提交后重新运行完整检查。


### 2026-12-02 AUDIT-002 剩余测试常量引用修正

- 修复 CI 暴露的最后一个已知 Bootstrap 常量引用：News Feed MariaDB 集成测试仅为读取模块声明中的 PolicyRef 使用 `researchflowbootstrap.NewsFeedConfiguredSourcesRef`，现改用权威 Stage Port 常量 `stageport.NewsFeedConfiguredSourcesRef`，并移除不再需要的 Bootstrap import。
- 该引用属于测试代码，不构成生产消费者；资源 ref 的权威定义继续归属 Stage Port/业务模块契约。


### 2026-12-02 AUDIT-002 第三轮：清理残留 Server Stage 测试辅助

- 删除 Server Bootstrap 中已无调用方的旧 Stage Composition/Executor 测试辅助：News Feed helper、News Search helper/旧组合测试、Quant SMA20/Factor/Trend/Risk Stage helper。News Search provider inventory 提取函数独立保留在 `news_search_provider_codes_test.go`，供真实 Tavily 集成测试使用。
- 将“配置 Search Provider 时必须使用 Server 共享 HTTP Client”的断言移入 News Bootstrap capabilities 测试；将 News Search Stage 输出必须通过 Researchflow Output Registry 精确校验的断言移入 Researchflow Bootstrap 集成测试。原 Server 旧测试文件删除，不丢失这两项核心断言。
- News Search MariaDB/Researchflow Runtime 集成测试不再调用 Server test-only Stage Composition；改为使用 News Bootstrap 的 `NewNewsSearchStageExecutor`、Stage Port 能力声明，以及 Researchflow Bootstrap 的 ResourcePolicy/WorkflowSet/Executor Dispatcher 构建链。
- Quant Factor/Risk/Trend 的通用 Dispatcher 路由测试从 Server 删除；Researchflow Execution 的 Dispatcher 测试作为统一所有者。Quant 结果关联所需的 Stage Adapter Stub 和 Risk Association Spec 测试保留在 Server。
- 进一步收敛 Bootstrap API：删除仅被旧测试 helper 使用的 `ParameterSchemaStore`、`ResourcePolicySnapshot`、`ResourcePolicySnapshotToPort`；删除仅供 Bootstrap 内部转发的 `AdaptStagePortExecutor`、`BuildStageOutputRegistry`，模块内部直接调用 `application` 权威实现。保留 `StageOutputRegistry`，因为它仍是 `ModuleOutputRegistries` 的返回类型组成部分。
- 本轮没有改动真实 Root 生产装配；保留 News/Quant 结果关联、真实 Tavily、MariaDB/Redis、Owner/Worker 和跨模块集成测试。AUDIT-002 继续处理 Domain Read Model 与剩余公开类型边界；ARCH-003/006 不关闭。


### 2026-12-02 测试迁移后的 gofmt 修正

- 新增 News/Researchflow 测试和 News Search MariaDB 组装代码首次 CI 仅报告 gofmt 问题：多余空行、Stage Port import 排序、import block 后缺少空行。已按 gofmt 输出逐项修正；未发现新的逻辑/编译错误证据，仍以修复后 CI 为准。


### 2026-12-02 News Registry 测试重复项清理

- CI Go vet 发现 Server 的 `news_feed_registry_test.go` 仍依赖已删除的 News Stage helper/常量。复核后确认它的两项断言已由 Researchflow Bootstrap 的 `TestBuildModuleWorkflowSetBuildsNewsAndQuantTemplatesFromDeclarations`、`TestBuildNewsSearchWorkflowTemplateUsesNewVersionForCombinedRegistry` 和 Quant Combined Registry 测试覆盖。
- 删除该 Server 重复测试文件，不再保留第二份 News/Quant Registry 版本规则测试。


### 2026-12-02 News Feed MariaDB 测试剩余常量引用修正

- CI Go vet 继续发现 `news_feed_stage_mariadb_integration_test.go` 引用旧 helper 提供的 `newsSearchStageOutputRegistryVersion`。已改为直接引用 News Bootstrap 权威常量 `newsmodulebootstrap.NewsSearchStageOutputRegistryVersion`，不恢复旧 helper。


### 2026-12-02 News Feed Registry Version 最后一处引用修正

- 新一轮 CI 发现 News Feed MariaDB 测试还引用旧 helper 中的 `newsFeedStageOutputRegistryVersion`。已改为 News Bootstrap 权威常量 `newsmodulebootstrap.NewsFeedStageOutputRegistryVersion`。


### 2026-12-02 News Search MariaDB 测试常量引用补正

- CI 继续发现 `news_search_stage_mariadb_integration_test.go` 的 Workflow Template 仍引用旧 helper 常量；已改用 News Bootstrap 的 `newsmodulebootstrap.NewsSearchStageOutputRegistryVersion`。


### 2026-12-02 Quant Contract Executor 迁移至模块 Bootstrap

- 复核并修正 Quant Contract 测试对已删除 Server helper 的依赖。Risk/Trend/Factor 测试现在分别调用 Quant Bootstrap 的 `NewQuantRiskStageExecutor`、`NewQuantTrendStageExecutor`、`NewQuantFactorStageExecutor`，再通过 Researchflow Application 的权威 Stage Port Adapter 适配。
- 保留 Quant→Researchflow Output Registry/Association 契约测试，不恢复 Server 私有 Stage Executor 包装。


### 2026-12-02 AUDIT-002 第四轮：收回 Output Registry 内部构造 API

- 复审发现 `StageOutputRegistry` alias 与 `ModuleOutputRegistries` / `BuildModuleOutputRegistries` 仅服务 Researchflow Bootstrap 内部 WorkflowSet 构造及同包测试；Server 生产组合根只需要 `BuildModuleWorkflowSet` 返回的 `StageOutputRegistryResolver`，不需要访问具体 Registry 实现或单独构造 Registry 集合。
- 已将 `ModuleOutputRegistries`、`BuildModuleOutputRegistries`、`ForStage`、`Registries` 收为 Bootstrap 包内私有实现；具体类型别名改为私有 `stageOutputRegistry`，并从 `api.go` 删除公开 `StageOutputRegistry` alias。
- WorkflowSet 仍在 Bootstrap 内部使用真实 `stageoutput.Registry` 完成模板预检和集合构建；对 Server 的稳定输出仍是 Application 的 `StageOutputRegistryResolver`，没有改变模板规则或 Registry 校验行为。
- AUDIT-002 继续开放。下一重点仍是 ARCH-003/006：Application Run/Stage Read Model 与 CreateRun Command 不应通过 Bootstrap alias 将 Domain 类型暴露给 Server；本轮未改这些返回契约。


### 2026-12-02 AUDIT-002 后续：Domain Read Model 迁移方案复审

- 已确认剩余 Domain alias 的根因不是 Server import 路径，而是 Application Use Case 自身返回 `domain.Run` / `[]domain.Stage`，并接收 Domain `CreateRunCommand`；Bootstrap alias 将这一内部类型泄漏给 Server。
- 下一项将按“Application Command/Read Model → Storage Adapter 内部映射 → publicdto 投影 → Server 仅消费 Application Model”的顺序处理。必须先建立 HTTP Handler 与现有 Schema/Golden 的等价性测试，再迁移 Create/Get/Cancel 服务签名。
- 本轮未开始这项大范围接口迁移，ARCH-003/006 保持开放；不以已有 publicdto 映射存在为由提前关闭。


### 2026-12-02 AUDIT-002 第五轮：WorkflowSet 模板实现封装

- 将 `ModuleWorkflowSet` 改为不暴露模板实现字段的 opaque Bootstrap 能力集合；`Templates`、`ParameterSchemas`、`Applicability` 改为私有字段。
- 新增 `OutputRegistries()`，仅暴露 Runtime 必需的 Application Registry Resolver；新增 `Publish(ctx, TemplatePublisher)`，由 Researchflow Bootstrap 内部发布模板。
- `NewOwnerServices` 改为接收整个 `ModuleWorkflowSet`，不再由 Server 拆开传递 ParameterSchemaValidator / Applicability；Server Execution Composition 不再保存模板 slice、Schema Validator、Applicability 的具体类型。
- 从 Bootstrap API 删除 `WorkflowTemplate`、`ParameterSchemaValidator`、`ApplicabilityEvaluator` 三个内部模板类型 alias。Server 仍持有模板 Registry Publisher（持久化读写端口）和 opaque WorkflowSet，不再了解模板定义结构。
- 这次变更只调整组合接口，不改变模板内容、Applicability 规则、Parameter Schema、Registry 版本或发布顺序；CI 验证以当前最新代码 SHA 为准。


### 2026-12-02 WorkflowSet 诊断元数据边界补正

- 进一步扫描发现 Server 启动日志仍直接遍历 `workflowTemplates` 读取模板内部字段；这说明仅删除 Composition 字段还不够。
- 已由 `ModuleWorkflowSet.TemplateSummaries()` 提供模板 ref/version/output-registry-version/resource-policy-ref 的只读诊断投影，Server 启动日志改为消费摘要 DTO，不再读取模板定义对象。
- 增加 WorkflowSet 模板摘要与内部模板身份字段一致性测试；模板内容仍只由 Researchflow Bootstrap 持有。


### 2026-12-02 ARCH-003/006 Application Read Model 边界验收完成

- 起始代码基线：`c9f1e50b343e86e34a0baefde9e32f32f21cd5ae`；本轮验收代码 SHA：`b8e6175de373154b5065f5d7b14351f08e905f87`，始终在 `repair_all` 分支操作，未切换分支、合并、rebase、强推或重置历史。
- Application：CreateRunService.CreateRun 只接收 Application CreateRunCommand；Domain 命令转换由私有 `createRunDomain` 承担。Create/Get/Cancel 用例对外返回 Application Run/Stage/ResultSummary Snapshot。
- Storage：Repository 对外结果在 Researchflow Storage 内部映射 Domain→Application Read Model；Scheduler、StageOutput、RunResult 等内部领域流程通过不对 Server 暴露的 DomainRunReader 读取 Domain 聚合。
- Server/Bootstrap：Create/Get/Cancel Handler、Quant Result Association、News Evidence Association 使用 Application Read Model；Bootstrap 的 Domain Run/Stage/Status/ResultSummary/CreateRunCommand alias 已删除。
- publicdto：RunAggregateFromDomain、RunFromDomain、StageFromDomain、ResultSummaryFromDomain 已删除；Run 聚合 HTTP DTO 只从 Application Read Model 生成。AttemptFromDomain 仅保留给独立 Attempt DTO。
- 契约测试：Application 投影与冻结 Run/Stage/ResultSummary Golden 做 JSON 语义对照；覆盖显式 null、空数组、UTC、集合复制隔离、HTTP 响应字段边界，以及未认证、无权访问、参数错误、幂等冲突、状态冲突、资源不存在等错误映射。Server 真实集成测试已迁移到 Application CreateRunCommand。
- CI：当前代码 SHA 的 Required checks、Go test suite、Integration CI 均为 success；包含 Go Race/Vet、Researchflow/Research/Market Data 测试、MariaDB/Redis 生命周期、Worker Bootstrap、Quant Research L3、WebUI 测试和镜像构建。
- **ARCH-003、ARCH-006：已完成并关闭。** AUDIT-002 继续进行，剩余重点是 StageOutputRegistry 与其他 Bootstrap 导出项的消费者边界；ARCH-001/002/004/005 保持开放，未因本轮局部收敛而关闭。


### 2026-12-02 ARCH-003/006 关闭后的 HTTP 端点测试补强

- 当前分支 HEAD：`fdb92ca335853a639e6e32870f72a259a57512b5`；生产代码验收基线：`b8e6175de373154b5065f5d7b14351f08e905f87`。HEAD 与代码基线之间的提交仅修改治理文档。
- 已复核 `internal/server/bootstrap/researchflow_http_test.go`：现有测试覆盖 Owner Session 认证函数、Application Read Model→publicdto 响应投影和错误码映射，但没有通过 `newResearchflowHTTPHandler` 返回的正式 Handler/mux 发起 Create/Get/Cancel HTTP 请求。
- `news_researchflow_tavily_live_integration_test.go` 与 multiworker Live 测试验证 Application/Storage/Worker 真实链，不经过 HTTP 路由，不能替代端点级请求链测试。
- 因此 ARCH-003/006 的 Application/Domain 边界验收保持关闭；另立 Server 验证项 **HTTP-TEST-001**，补充正式路由的请求解码、Owner Session、Use Case 调用、成功响应 JSON 和关键错误行为，不把这项测试缺口混写为 Domain 泄漏。
- CI 证据：代码 SHA `b8e6175` 的 Required checks 和 Integration CI 均 success；文档 HEAD `fdb92ca` 的 Required checks 与 Integration CI 也均 success。后者是文档提交验收，不改变代码测试覆盖事实。
- 本轮仅完成源码/测试/CI 复核与任务归档，未修改生产代码或测试代码，未执行本地 Go 测试。HTTP-TEST-001 保持已确认、待实施。


### 2026-12-02 HTTP-TEST-001 端点测试实施进展

- 最新代码已在 `internal/server/bootstrap/researchflow_http_test.go` 增加正式 `newResearchflowHTTPHandler` + `ServeHTTP` 路由测试，覆盖 Create/Get/Cancel 三条路由调用 Application Use Case Port、成功 JSON 响应字段、空 Stage 数组、显式 null、CreateRun 严格 JSON 解码、Application 错误映射及 Bearer/Session 混用拒绝。
- 另增加 CancelRun 非空 Body 拒绝测试，确保请求体错误不会触达 CancelRun Use Case。
- 当前路由测试使用 Application Use Case Stub，验证 Server HTTP Handler→Application Port 的边界和 wire contract；Application Use Case 的业务规则仍由 Researchflow Application 单测与 MariaDB 集成测试负责，不在 HTTP 测试中重复实现。
- 认证测试的路由辅助使用 `fakeSessionRequestAuthenticator` 注入 Owner Session Principal；真实 Session Lifecycle/CSRF 的验证仍由 Owner Session 专项测试负责。尚未建立从真实登录、Cookie/CSRF 到 Researchflow Handler 的单一完整 Root HTTP E2E。
- 代码修复：Server 原直接导入 `researchflow/application` 定义 HTTP Use Case Port，触发模块依赖门禁；已将 `CreateRunCommand`、`CreateRunResult`、`CancelRunResult` 纳入 Researchflow Bootstrap 稳定 API，Server 改为只依赖 Bootstrap。没有放宽依赖门禁。
- 依赖门禁曾因该直接 import 失败，随后 gofmt 又因 Bootstrap alias 对齐失败；均已按 CI 指向修复。当前最新代码 SHA `02e8d81506412c72e61afcd16d3fec54a725c097` 的完整 Required checks / Go test suite / Integration CI 尚待最终结果，HTTP-TEST-001 保持实施中，不提前标记已验证。

## 2026-12-02 Stage Execution Port 边界整改记录

- 代码提交：`46d32b2ff278918938af60678837f46019fc6c15`。
- Researchflow Bootstrap 不再导出 Application StageExecutor、StageExecutionRequest、StageExecutionResult alias；Runtime 接收 opaque ModuleStageExecutor。
- Server Runtime 根据模块能力声明中的 ServiceIdentityRequirement 装饰公开 Stage Port Executor，不读取 Researchflow Domain。
- 已调整 News Search/Feed 集成测试，使其通过能力声明和公开 Stage Port 构建/验证执行链。
- 本轮尚未执行本地 Go test/Vet/Race；整体修改完成后集中检查 GitHub CI。

## 2026-12-02 Researchflow Bootstrap API 第二轮收敛

- 代码提交：`d2266d8a74b8a4c555154cfdfaa497bd7d825ab7`。
- OwnerServices 从具体 Application Service 指针改为 Create/Get/Cancel 三个最小 UseCase 接口。
- OwnerServicesDependencies 通过 opaque Persistence 取得内部 TemplateRegistry 和 OwnerStore，Root 不再传递 Application TemplateRegistry。
- TemplatePublisher 变为 Researchflow Bootstrap 私有接口；模板发布统一通过 Persistence.PublishWorkflowSet，Server 不再持有 WorkflowTemplate 类型。
- AUDIT-002 仍为进行中：StageOutputRegistryResolver、RuntimeStore、OutboxStore 等其他公开 alias 尚未完成消费者矩阵和必要性复审。

## 2026-12-02 Runtime Persistence 与 Output Registry 契约收敛

- 代码提交：`023538bbd8247275a8cdc0234d7e0fa2f2ce4bfd`。
- RuntimeDependencies 改为接收 opaque Persistence 与 ModuleWorkflowSet；内部 RuntimeStore 和 StageOutputRegistryResolver 不再跨 Bootstrap 暴露。
- 删除 Persistence.RuntimeStore()、ModuleWorkflowSet.OutputRegistries() 和 Bootstrap StageOutputRegistryResolver alias。
- Server Composition 不再持有 RuntimeStore/OutputRegistryResolver；Researchflow Bootstrap 内部完成 Worker、Scheduler、Scanner、Finalizer 的依赖装配。
- AUDIT-002 仍进行中：OwnerStore、StageOutputReader、OutboxStore 和其他 API 仍需按真实消费者边界复核。

## 2026-12-02 OwnerStore 与 ResourcePolicy Resolver 边界收敛

- 代码提交：`879dd8406834704327f6412f2836f363a4bdb8a1`。
- OwnerStore 改为 Bootstrap 私有接口；Server 只取得窄 RunReader，不再持有 Create/Cancel/Authorization 等完整持久化能力。
- ResourcePolicyResolver 和 ResourcePolicy Registry 不再从 Bootstrap API 暴露；BuildModuleWorkflowSet 接收 opaque ModuleResourcePolicies，并在 Researchflow 内部持有 Resolver。
- OwnerServices 从 ModuleWorkflowSet 内部取得策略解析能力，Server 不再负责把策略 Resolver 传入业务 Service。
- AUDIT-002 仍进行中：StageOutputReader、OutboxStore 等剩余跨模块 Port 仍需确认是否为最小必要契约。

### 2026-12-02 AUDIT-002 Outbox 消费边界复核
- Server Relay 仍通过 `Persistence.OutboxStore()`取得 Application OutboxStore，并在 Server Relay 包内创建 Application OutboxDispatcher；`OutboxMessage`、Dispatcher 配置和结果仍经 Bootstrap alias 暴露。
- 这是 Researchflow Outbox 生命周期/重试调度实现泄漏到 Server。下一项应由 Researchflow Persistence 内部构建 Dispatcher，Server 只组合 Notification Publisher、接收最小 Dispatch Port 并管理 Relay 生命周期。
- 本轮发现 `persistence_test.go` 的 nil receiver 测试缺少 `if`，导致 Go 语法错误；已恢复原意并保留所有断言。测试/CI 尚未运行。

### 2026-12-02 AUDIT-002 Outbox 执行边界整改
- Server 不再持有 Researchflow OutboxStore，也不再创建 Application OutboxDispatcher。
- Researchflow Persistence 内部构建 Dispatcher；跨模块只暴露稳定 OutboxMessage DTO、Publisher Port 和 DispatchBatch Port。
- Server Relay 保留 Notification Publisher 适配与生命周期管理；Claim/Lease/Retry/Acknowledge 继续由 Researchflow Application/Bootstrap 管理。
- Relay 单测改为 Dispatch Port Stub；MariaDB 集成测试继续走真实 Persistence/Dispatcher。
- 测试/CI 待执行，不标记为已验证。

### 2026-12-02 AUDIT-002 Stage Output 公开契约收敛
- `StageOutputExpectation`、`StageOutputResource`、`StageOutputAssociationReader` 从 Application alias 改为 Researchflow Bootstrap 自有 DTO/Port。
- Bootstrap Persistence 在内部调用 Application Reader，向 Server 只返回资源身份字段与内容；Run/Stage/Attempt 关联校验、Schema 校验、引用 pinning 仍全部由 Researchflow Application 完成。
- Server News/Quant Adapter 只依赖 Bootstrap 稳定契约，不接触 Application Stage Output 类型。
- 测试/CI 待执行。

### 2026-12-02 AUDIT-002 Bootstrap 基础 Port 自有化
- RequestIdentity、DatabaseClock、IDGenerator、RunReader 从 Application alias 改为 Researchflow Bootstrap 自有接口；Application 实现仍通过 Go 接口结构兼容在 Bootstrap 内部接入。
- 移除未发现消费者的 CreateRunService/GetRunService/CancelRunService 具体 Service aliases。
- Run/Stage/ResultSummary 的稳定 Application Read DTO 和 Create/Cancel 命令结果 DTO 暂保留为 Bootstrap 的公开 Application DTO aliases；它们不是 Domain Entity/Storage 类型，后续如消费者边界继续变化再评估是否需要 DTO 映射。
- 测试/CI 待执行。

### 2026-12-02 AUDIT-002 RuntimeDependencies 基础 Port 修正
- 复核发现 RuntimeDependencies 仍把 Clock/IDs 字段声明为 Application DatabaseClock/IDGenerator，尽管 OwnerServices 与 Persistence 已改用 Bootstrap 自有 Port。
- 已将 RuntimeDependencies.Clock/IDs 改为 Bootstrap 自有 DatabaseClock/IDGenerator；Researchflow Bootstrap 内部仍将这些结构兼容接口传入 Application Worker/Scheduler/Finalizer。
- Server 不再通过 RuntimeDependencies 签名间接依赖 Application Port 包。测试/CI 待执行。

### 2026-12-02 AUDIT-002 当前状态校正
- 本轮已收回 Outbox Store/Dispatcher、StageOutput Reader 和 Runtime/Owner 基础 Port；旧段落中“OutboxStore、StageOutputReader 尚未收敛”的结论为整改前快照，不再代表当前代码。
- Bootstrap 仍保留明确的 Application 用例 DTO alias（CreateRunCommand/Result、CancelRunResult、RunReadModel/Run/Stage Snapshot）；后续只核对真实消费者和导出辅助 API，不为追求零 Application import 机械复制 DTO。
- Go test/Vet/Race/Required checks/Integration CI 尚未执行；本轮所有代码改动均为实现已提交、验证 not_run。

### 2026-12-02 Notification Envelope Fingerprint 规则归属修正
- Server Relay 不再自建 Notification Envelope/FingerprintInput DTO，也不再重复实现 JCS fingerprint 计算。
- Relay 现在构造 Notification Domain 的 EventEnvelope，并调用其 CalculatePayloadFingerprint；Envelope 字段、规范化和指纹算法由 Notification 统一维护。
- Researchflow Outbox 原始 Payload SHA-256 完整性检查和 Researchflow 终态 Payload 业务校验仍留待下一子项迁回 Researchflow Owner；Notification Payload Schema Owner 仍待整改。测试/CI 未运行。

### 2026-12-02 P1-03 Researchflow Terminal Payload Owner 收敛
- Researchflow Application 新增 ValidateTerminalOutboxMessage，负责 Outbox 原始 Payload SHA-256、Run/SourceEvent 引用一致性、终态 Status、TerminationReason、ResultSummaryRef、SystemAsOf/FinishedAt 和 Outbox CreatedAt 业务校验；Bootstrap 只映射稳定 TerminalOutboxPayload DTO。
- Server Relay 不再定义 Researchflow Terminal Payload DTO，也不再持有上述 Researchflow 业务规则；Relay 只调用 Researchflow 校验契约，再将已校验 Payload 交给 Notification Domain Envelope。
- 新增 Bootstrap 单元测试覆盖四种终态、身份不一致、非法状态、缺失 Summary、不支持的终止原因、时间关系、Payload 篡改和未知字段。
- Notification Payload Schema Owner 仍未收敛：Notification Registry 继续静态维护 Researchflow/Quant/Research 的 Payload Schema 文件和 sourceModule 清单，后续需要改为生产模块提供 Schema Descriptor，Notification 只负责注册/校验。
- 测试/CI 待执行。

### 2026-12-02 Terminal Payload 业务规则层级校正
- 终态 Outbox Payload 业务校验实际由 Researchflow Application 实现；Bootstrap 只负责公开 DTO 与 Application DTO 的映射，不在组合层实现业务规则。
- Server Relay 通过 Bootstrap ValidateTerminalOutboxMessage 调用 Application 校验；测试分为 Application 规则测试与 Bootstrap DTO 映射测试。


### 2026-12-02 CONTRACT-001 Payload Schema Owner 实施

- Notification Schema Registry 不再静态维护 Researchflow/Quant/Research 的事件清单或业务 Schema 文件；改为接收通用 PayloadSchema 描述符并负责编译、digest 不可变性、来源模块匹配和验证。
- Researchflow、Quant、Research 分别在自身 Bootstrap 中内嵌并发布 Schema Descriptor；Server Root 聚合注入，不实现业务 Payload 定义。
- 旧 Notification 目录下的三份业务 Schema 副本已删除；Envelope Schema 继续由 Notification 持有。
- 本轮实现与测试代码基线：`74a115ee3705397ac780b802c479093315e16219`；文档与各模块状态已同步。Notification 单测不导入业务模块，Server Bootstrap 负责验证三个生产模块的全部 6 份 Golden 事件。Required checks/Go test suite/Integration CI 正在执行，待结果完成后再关闭 CONTRACT-001。


## 2026-12-02 CI 失败修复与复验

- `2f57a6d` 对应 Required checks 失败：`go vet` 报告 Relay 测试旧 DTO 类型引用、News Search MariaDB 集成测试 `runRefs` 未定义；Researchflow 模块测试报告 Bootstrap 终态 DTO 使用 Go 默认字段名，无法通过 Application 严格 JSON 解码。
- 已按契约修复：Bootstrap DTO 增加 `source_event_ref` 等 snake_case JSON tags；Relay 测试只使用 Researchflow Bootstrap 公共 DTO；集成测试构造完整 RunRef 集合，覆盖当前测试创建的 9 个 Outbox 终态 Run。
- 修复提交：`17270f6`、`594e8d1`、`7b7128a`。当前状态为修复已提交、复验待新 SHA CI；没有将 `2f57a6d` 的失败标为通过。

### 2026-12-02 CI 复验第二轮修正

- `f8486c5` 的 `go vet` 仍失败：集成测试原本已定义 `runRefs`，上一轮修复错误地重复声明。现已保留原有 9 项 Run 引用集合，删除后续重复定义，提交 `ec0f99d`。
- 以 `ec0f99d` 之后的 CI 为准；之前两个 SHA 的失败均作为修复过程证据，不得描述为通过。


### 2026-12-03 News Diagnostics 契约边界调整

News 诊断能力已由 News Bootstrap 对外提供，Server 不再直接消费 News Diagnostics Repository Port 或诊断函数。News Contract 的诊断 Probe alias/interface 已删除，避免 Server 因诊断实现细节依赖 News Diagnostics/Application Port。新增 Bootstrap Facade 测试，尚未执行。News Repository 的 Application Port 组合仍待后续独立收敛。


### News Repository 不透明句柄边界（本轮）

- News Bootstrap 对外返回不透明的 `*bootstrap.Repository`；底层 Application 持久化 Port 组合只保留在 News Bootstrap 内部。
- Server 只创建、传递该句柄，不再通过 News Contract 持有 `Repository` / `RetentionRepository` 复合接口。
- Evidence Reader/Query、Researchflow Feed 能力与策略发布、诊断检查、Retention Worker 均改为由 News Bootstrap 使用句柄装配内部 Application 用例。
- Retention 单元测试保留窄接口替身，通过 Bootstrap 包内私有构造函数测试，不向跨模块 Contract 重新暴露内部 Port。
- 当前代码改动尚待完整 Go 测试与全仓消费者扫描验证；Integration CI 门禁问题按当前安排暂缓。


### 2026-12-03 News Repository 不透明句柄复核补充（基线 7e497237fa9435a203aabe9484fa351828267b73）

- 已复核 News 顶层 Contract：当前只依赖 News Config 与 Evidence Contract，不再导入 `news/app`；不再公开 Repository、RetentionRepository、DiagnosticsRepository 或诊断 Probe。
- 已复核 News Bootstrap 生产入口：Application 持久化 Port 组合收在私有 `repositoryPorts` 与不透明 `*Repository` 内；Evidence Reader/Query、Researchflow Capabilities、Feed 诊断、Storage 诊断和 Retention Worker 由 Bootstrap 内部装配。
- 已复核 Server 组合入口：传递 `*newsmodulebootstrap.Repository` 并调用 News Bootstrap Facade；未见 Server 读取句柄内部字段或直接构造 News Application Repository Port。
- 已修正 `internal/news/bootstrap/repository.go` 的 gofmt 排版并补充句柄边界注释；修正 `internal/news/contract/contract.go` import 块缩进。
- 扫描限制：本轮取得完整 Git Tree（1305 个 Go 文件），但当前 GitHub 搜索未返回可用代码命中，批量逐 Blob 全仓扫描受工具调用上限阻断。因此不能据此宣称所有模块/测试均无直接引用；跨模块生产入口的定点复核结果如上，全仓消费者矩阵仍需通过可执行的仓库级检索补证。
- 本轮未运行 Go test、gofmt 校验命令、Vet、Race 或 CI；代码与文档提交不代表测试通过。Integration CI 门禁继续按当前安排暂缓。


### 2026-12-03 AUDIT-002：Researchflow Bootstrap API 消费者复核（基线 a47d2cce3bb4ccfea5b41b7e987d9415f7233139）

- 已读取 `internal/researchflow/bootstrap/api.go`、`owner.go`、Application DTO 定义、Server Owner Composition、Researchflow HTTP Handler、结果读取服务及 publicdto 投影实现。
- DTO 消费关系：`CreateRunCommand` 由 Server HTTP 请求映射后传入 CreateRun UseCase；`CreateRunResult` 是 Create/Get Run UseCase 的返回值；`CancelRunResult` 是 Cancel Run UseCase 的返回值；`RunReadModel` 用于 Server HTTP 成功响应投影；`StageSnapshot` 是 RunReadModel 的 Stage 集合元素，并由 Server 结果关联适配读取必要身份/输出引用字段。它们均是跨模块用例输入输出/读取 DTO，不是 Domain Entity 或 Storage Model，当前没有证据支持机械删除。
- 错误哨兵消费者：Server HTTP Handler 显式映射 Unauthenticated、RunAccessDenied、InvalidCommand、IdempotencyConflict、RunVersionConflict、RunCancellationDenied、RunAlreadyTerminal、RunCancellationUnavailable；结果读取服务引用 StageOutputIntegrity。错误值由 Researchflow Application 创建，Bootstrap alias 保持 errors.Is 身份，Server 只消费 Bootstrap 名称，符合稳定错误契约的当前设计。
- Researchflow Bootstrap 仍在 `api.go` 通过 alias 公开 Application DTO/错误哨兵；这是当前明确的兼容边界，不代表 Server 直接 import Application。Application 的内部 Service 构造仍由 Researchflow Bootstrap `NewOwnerServices` 完成。
- 结论：AUDIT-002 本子项的定点消费者复核通过，保留上述 DTO 与错误哨兵；不做无消费者假设、不复制 DTO、不删除必要的 API alias。全仓级引用扫描仍受当前工具调用限制，不能把定点复核描述成完整仓库静态扫描。Go test/Vet/Race/CI 未运行。


### 2026-12-03 AUDIT-003/007：News / Quant Stage Contract 定点消费者矩阵（基线 baa95d5e337d78467dcfca5e2d38c015fb9eeb7e）

| 契约范围 | 已确认消费者 | 当前判断 |
| --- | --- | --- |
| News Stage Code | Researchflow Bootstrap `module_workflows.go` | 必要稳定身份契约；用于模板 DAG 与声明匹配 |
| News Feed Adapter / Output alias | 本轮读取的 Researchflow 模板构建与 Server Composition 未使用这些别名；News Bootstrap 内部直接使用 `news/stage` 实现 | 可能是多余公开面，但尚无全仓引用扫描证据，暂不删除 |
| Quant 四类 Stage Code | Researchflow Bootstrap `module_workflows.go` | 必要稳定身份契约；用于 SMA20/Factor/Trend/Risk 模板构建 |
| Quant SnapshotCreateRequest / SnapshotReferences | Server 的 Data→Quant 四类快照桥接适配器 | 必要跨模块输入/输出 Port DTO |
| Quant DailyBarsCloseSeriesSnapshotCreator / TradingFactsSnapshotCreator / OrderBookSnapshotCreator / LimitPoolSnapshotCreator | Server Data→Quant Adapter 实现；Quant Bootstrap 接收并在内部创建 Stage Adapter | 必要的 Quant-owned 生产输入 Port；不得删除或改由 Server 实现 Quant 业务规则 |
| Quant SMA20/Factor/Trend/Risk Adapter 与 Output aliases | 本轮读取的 Researchflow Builder 和 Server Composition 未使用这些公开别名；Quant Bootstrap 内部直接使用 Quant Stage 实现 | 候选收窄项；需要全仓引用矩阵确认后再删除 |
| Quant OutputType / SchemaVersion / Purpose / Provider 常量 | Quant Bootstrap 与 Stage Output Descriptor 负责声明；Researchflow Builder 从 ModuleCapabilities Descriptor 读取输出元数据，且直接消费 Stage Code | 不应仅凭当前局部读取删除；需进一步确认是否存在外部配置/测试消费者 |

- News Bootstrap 在模块内部创建 Search/Feed Executor 和 Feed Adapter，只向 Root 返回 `ModuleCapabilities` 声明；Server 不持有 FeedCollectionAdapter。
- Quant Bootstrap 在模块内部创建 SMA20/Factor/Trend/Risk Adapter 与 Executor，只向 Root 返回 `ModuleCapabilities` 声明；Server 不持有 Quant Stage Adapter/Executor。
- Researchflow Builder 读取 News/Quant Stage 身份常量来组装模板；这是模板 Owner 的必要契约依赖，不是对生产模块内部实现的依赖。
- 当前结论：Stage Adapter/Executor 的生产所有权已在 News/Quant Bootstrap；必要 Snapshot Creator Port 保留；Feed/Output/Adapter 公开 alias 是否多余仍待全仓消费者证据，AUDIT-003/007 不关闭。
- 本轮还观察到 Server 的 Quant Data bridge 直接引用 `marketdata/app` DTO（例如 DailyBarsQuery 与若干 Snapshot 类型），该点归入后续 AUDIT-006 Server 依赖方向审查，不在本项擅自改写。
- 未运行 Go test/Vet/Race/CI；Integration CI 门禁继续暂缓。


### 2026-12-03 AUDIT-006：Server 跨模块类型与错误边界整改（基线 e5b6221f530d60b75acaf82f4f72e0ce1c2c7e9f）

- Data→Quant 快照桥接不再由 Server 直接引用 `marketdata/app` DTO：Data Contract 增加 DailyBars Query、AdjustmentBasis、Snapshot DTO 与 AdjustmentNone 稳定别名；Data Bootstrap 的 Snapshot 入口改用 Contract 类型；Server 四类 Quant Data Adapter 统一依赖 `marketdata/contract`。
- Researchflow→Quant 结果读取不再由 Server 直接引用 `quant/result`：Quant Contract 增加 ResultEnvelope 与 ErrUnsupportedPayload 稳定契约；Server Composition、HTTP、结果读取与 Worker 结果适配改用 `quant/contract`。
- Server HTTP 不再直接识别 `database/sql.ErrNoRows`：Researchflow Application 定义 `ErrRunNotFound`，Storage 在读取 Run 的 SQL no-row 时映射为模块错误，Bootstrap 暴露稳定别名，Server HTTP 只映射该模块错误。
- 新增 Application 单测验证 GetRun 保留 ErrRunNotFound 错误身份。当前相关代码提交：`1d414b632343b6f7154b24bdbeeab50c750c4a2d`、`d2b3a4be53a31a79ea86d2aae2c559d402e31cd1`、`e5b6221f530d60b75acaf82f4f72e0ce1c2c7e9f`。
- 仍需继续复核：Data Bootstrap 的 `Module.Application()` 是否存在跨模块消费者、其他 Server HTTP/Policy 入口是否直接引用模块 Application/Storage 错误、Quant ResultEnvelope 是否还需进一步缩窄投影。当前仅完成已定位路径的整改，不代表 Server 全部边界审计完成。
- 未运行 Go test/Vet/Race/CI；代码提交不代表验证通过。Integration CI 门禁继续暂缓。


### 2026-12-03 AUDIT-006 补充：错误映射测试与依赖边界复核（基线 9436a05050d5c6c08a73d3ddc87cb47b293a4d0e）

- Server Researchflow HTTP 测试中的“Run 不存在”场景已从注入 `sql.ErrNoRows` 改为注入 `researchflowbootstrap.ErrRunNotFound`，移除 HTTP 测试对 `database/sql` 的依赖；提交 `9436a05050d5c6c08a73d3ddc87cb47b293a4d0e`。
- 定点检查 Server Data→Quant 四类 Adapter：不再 import `marketdata/app`；定点检查 Researchflow Result HTTP/Composition/Reader/Worker 生产文件：不再 import `quant/result`。Quant 的 `apperrors` 包注释明确定位为跨模块公开错误分类 DTO，本轮保留。
- 定点检查 Root Bootstrap 和 MarketData Composition：当前读取的 Server 生产装配文件未调用 `marketdata.Module.Application()`；该方法仍是 Data Bootstrap 的公开 Application Port 出口，是否保留仍需完整消费者矩阵确认，不据此局部结果直接删除。
- 代码变更尚未执行本地 Go 测试、Vet、Race 或 CI。当前分支 HEAD 为本记录基线；架构审查继续推进，Integration CI 门禁按安排暂缓。


### 2026-12-03 AUDIT-006：Research Application 与 Outbox 边界收敛（基线 e543883dc41dadf97c1f249a8b6cb276f63c4881）

- Server 的 News→Research 组合不再直接 import `research/application` 或持有 `*application.Service`；Research Bootstrap 新增稳定 `Service` 接口，NewServiceWithClaims 返回该接口，Server 只把接口交给 Research News Importer。
- Research Bootstrap 的 `Repositories` 改为不透明句柄，底层 Context/Evidence/Claim Repository Port 字段私有化，Server 不再接触这些 Application Repository Port。
- Research Outbox 对 Server Relay 暴露 `NotificationEventEnvelope` 与 `OutboxDispatchPort`；NewOutboxService 不再返回 `*application.OutboxService`。Server Relay 及其单测改为使用 Research Bootstrap DTO，生产 Relay 不再 import `research/application`。
- 相关代码提交：`3e0e4cfd39aedea99169c7ac62e7ace981b8cceb`、`e543883dc41dadf97c1f249a8b6cb276f63c4881`。Research Relay 的端到端集成测试仍允许在测试代码中直接构造 Application Service；这不构成生产 Server 依赖。
- AUDIT-006 仍需继续检查其他 Server 生产文件的模块内部依赖、公开错误映射和授权边界；未运行 Go test/Vet/Race/CI，Integration CI 门禁继续暂缓。


### 2026-12-03 AUDIT-006：Data Bootstrap 公开依赖类型收敛（基线 e3f851164cf5b95bc140a4adca946c697d8b269d）

- Data Bootstrap 的 `Module.Application()` 现在返回 Data Contract 的 `MarketDataReader` 名称，不再在公开签名中暴露 `marketdata/app`。
- Data Bootstrap 的 `NewWithResources` 使用 `marketdatacontract.Config`；公开 egress binder 使用 `marketdatacontract.HTTPDoer` / `DialContextFunc`；Store/Cache 由 Bootstrap 内部构造和持有，Dependencies 的 Store/Cache 字段已私有化。
- Data Bootstrap 单测同步迁移私有 Cache 字段。Server 的 MarketData Composition 仍只设置 Root-owned Logger 与 Egress binder，不依赖 Store/Cache 内部字段。
- 相关代码提交：`e3f851164cf5b95bc140a4adca946c697d8b269d`。当前仍未运行测试；需要在统一架构收尾阶段执行定向 Go Test、Vet、Race 与 CI。


### 2026-12-03 AUDIT-006：Research Outbox 与 Data Module 公开入口补充（基线 57ef37dafcd48d568de60b69058e9dedf68892cd）

- Research Bootstrap 的 Outbox 服务现在通过 `OutboxDispatchPort` 和 `NotificationEventEnvelope` 暴露；Server Relay 与常规 Relay 单测不再依赖 `research/application`。Research Bootstrap 的 Repository 句柄与 Service 接口已完成不透明化/接口化。
- Data Bootstrap 的公开 Dependencies 不再暴露 Provider HTTPDoer、Transport DialContextFunc、Repository Store 或 Cache 实现类型；改用 Data Contract 的 Egress Port，Store/Cache 仅由模块内部持有。Module.Application 的公开返回类型也改为 Data Contract 别名。
- 当前已定点检查 Server Bootstrap/Relay 生产代码的依赖清单，已发现并整改的 Application 内部依赖包括 MarketData、Quant Result、Research Application；尚未完成所有 Server 子目录和测试文件的全仓依赖扫描，不能据此宣称 AUDIT-006 关闭。
- 当前代码累计提交包含：`3e0e4cfd39aedea99169c7ac62e7ace981b8cceb`、`e543883dc41dadf97c1f249a8b6cb276f63c4881`、`e3f851164cf5b95bc140a4adca946c697d8b269d`、`57ef37dafcd48d568de60b69058e9dedf68892cd`。
- 本轮没有运行 Go test/Vet/Race/CI；后续统一执行验证，Integration CI 门禁仍暂缓。


### 2026-12-03 ARCH-004：Quant Result Association 代码边界复审

- Quant Bootstrap 从自身 Stage Output Descriptor 构建 ResultOutputContract catalog；ResultID 仅按 Quant Stage Code 对应的强类型 Output DTO 提取，不做通用 JSON 字段猜测。
- Quant Application 在读取 Output 前先校验传入的完整 Stage 集合；仅处理 succeeded/degraded 的 Quant Result-bearing Stage，并要求 RunRef、StageRef、OutputRef、QualitySummaryRef 完整且一致。
- Stage Output 读取请求固定 StageCode、OutputType、SchemaVersion、PayloadSchemaRef、QualitySummarySchemaRef，以及持久化 StageRef/OutputRef/QualitySummaryRef；返回资源还要复核 Ref、RunRef、StageRef、Kind、AttemptRef 和内容。
- GetResultsForRun 只从 Server 已通过 Researchflow GetRun 资源级授权后提供的 Stage 集合发现结果；随后通过 Quant GetResult 执行当前 Quant 授权复核、强类型 Payload 解码、Manifest 绑定和访问审计。Server 不解析 Stage Payload 中的 ResultID。
- Server HTTP 投影保留显式 result_type 白名单；indicator/factor/trend 可投影强类型 Payload，risk 保留元数据但不输出 RiskDecision 原始 Payload，未登记类型拒绝。
- 已有测试覆盖精确 Output 引用、重复 Stage、跨 Run、缺失 OutputRef、只读取成功关联 Quant Stage、授权失败不得触达结果读取、Risk Payload 禁止外露及公开响应 Schema。当前代码审查未发现需要修改的职责边界问题。
- 结论：ARCH-004 代码职责与契约边界复审通过；真实 MariaDB Run 的端到端验收仍待执行。本轮未运行 Go test/Vet/Race/CI，不能将代码审查通过等同于运行时验收通过。


### 2026-12-03 AUDIT-002 续：Researchflow Bootstrap 导出面与 Server 生产消费者定点复核

- 当前代码基线：`50b98b0eea34888b7e456eb4573afac8caaa6d62`。
- 定点检查 Bootstrap 的 Runtime、Persistence、Owner、Outbox、Stage Output、Module Workflow/Capability API；Server 的 Researchflow Composition、Execution Composition、Runtime、HTTP 与 Root 装配文件。
- Server 生产装配/HTTP 路径直接依赖 Researchflow Bootstrap 稳定入口与 StagePort 声明契约，没有直接依赖 Researchflow Application、Domain、Execution、StageOutput Registry 或 Template 内部包。
- Bootstrap 的 Persistence、ModuleWorkflowSet、ModuleStageExecutor、ModuleResourcePolicies 均为不透明句柄；Owner UseCase、RunReader、Clock、StageOutput Reader、Outbox Publisher/DispatchPort 使用 Bootstrap 自有接口/DTO。Application DTO alias 与错误哨兵 alias 是当前跨模块用例契约，暂不复制或删除。
- 本子项定点复核通过，但未完成全部导出符号的全仓消费者矩阵，尤其其他业务模块与所有测试文件；不宣称全仓零绕行。
- 未执行 gofmt、Go Test、Vet、Race、CI。Integration CI 继续暂缓。
- 后续：继续审查 Bootstrap 导出 API 的非 Server 消费者及潜在冗余公开符号；随后补齐全仓生产/测试 import 矩阵，再统一执行验证。


### 2026-12-03 AUDIT-006 续：Server 生产依赖扫描阶段结果

- 基线：`6b9c73770be4ef8c235879eb5664e54df057bbb5`。
- 已枚举 Server 目录 55 个非测试 Go 文件，读取前 20 个文件的依赖清单；覆盖 Root/Database Composition、MarketData、News Evidence、Owner Session、Quant Data Adapter 与 Quant Policy HTTP。
- 已检查文件未发现直接绕过 Researchflow Bootstrap 依赖 Application/Domain/Execution/StageOutput/Template，也未发现 Server 直接依赖 MarketData Application、News Config 或 Quant Result 实现包。
- Quant Policy HTTP 对 `quant/apperrors` 的依赖经定义核对属于模块明确提供的公开错误分类/策略 DTO 包，不是 Server 直接依赖 `quant/application`；该 API 与 Quant Contract 的类型聚合是否需要统一，留待完整消费者核对。
- 剩余 35 个 Server 生产文件和所有 Server 测试文件尚未扫描。未运行 Go Test/Vet/Race/CI；Integration CI 继续暂缓。
- 本阶段提交：`2bc0c201e81c3f91cb19d46c1712b3b2b3163c09`。


### 2026-12-03：Researchflow 实际执行能力接线复核（基线 4189e1b1dd1794c648d732540bf8044300bb6e5d）

本轮确认两项仍属于集成未完成，而非代码已可用：

1. **LLM**：Server 已构造 Responses Provider，但 Provider/Model/Capabilities 仅保存在 `researchflowComposition`，没有进入 Researchflow Runtime 或 Stage Executor。后续需定义由哪个业务 Stage 持有模型调用规则、Researchflow 提供何种最小执行 Port，以及模型策略/超时/错误/审计如何闭环。
2. **Research Context**：Research 已有 Evidence Context 授权实现与 Bootstrap Service，但当前检查的 Researchflow RuntimeDependencies 和 StagePort 请求没有 Context 读取/授权依赖。需先明确 Context 是 Run 统一输入还是指定 Stage 按需读取，再定义 Research-owned Port 与 PIT/授权契约。

执行原则：不让 Server 理解 Research Context 内部结构；不把 LLM Provider 作为无业务归属的通用能力随意注入所有 Stage；先冻结模块 Owner、最小契约和失败语义，再实施接线。当前未改动业务代码，未运行 Go Test/Vet/Race/CI。


### 2026-12-03：Notification 生产投递链审查与 Bootstrap 边界整改（基线 6bc6d4de8949b0c9f65b0cba2c001367d504952a）

已完成：
- Notification EventReceiver 不再把 Application 具体类型透过 Bootstrap/errors 暴露给 Server；改为 Bootstrap 自有最小接口、Clock Port、错误哨兵和内部结果适配。Server 改为消费 Notification Bootstrap 接口。
- 新增测试覆盖 Bootstrap 接收器适配结果，代码提交见跨模块问题台账。

仍未完成：
- Inbox 事务可创建 FanoutWorkItem，但 Notification Bootstrap 尚未组装 FanoutDispatcher 和 DeliveryExecution Worker；Server 只装配 Outbox Relay，不存在已确认的生产 Fanout/Delivery 消费生命周期。
- RecipientDirectory 的生产数据来源与配置 Owner 尚未明确。未明确前不能使用空目录或 Fake 冒充可用能力。

后续按 Notification 模块 Owner 组装完整接收→Fanout→Delivery 链；Root Server 只负责依赖注入和生命周期。当前未运行 Go Test/Vet/Race/CI。


### 2026-12-03：Notification 生产装配前置条件核验（续）

进一步核实后，Notification 并非缺少 Fanout/Delivery 核心 Application 实现：FanoutDispatcher、ProductionFanoutPlanFactory、DeliveryExecutionService、租约恢复、Unknown 对账及主要 MySQL Repository/Selector 均已存在。当前未完成的是将它们组合为生产能力，以及 Worker 的运行生命周期。

生产接线前必须补齐三个真实来源：
1. **RecipientDirectory**：提供接收人/目标引用的权威目录与当前授权判断。不能把 Owner Session 凭据误当成接收人地址。
2. **Channel Config/Secret**：Channel Snapshot 有持久化 Repository，WeCom Adapter 有实现，但未发现 Server 生产 Adapter 注册；必须确定 Secret 的可信配置来源，并通过 Platform Secret 与策略 HTTP 注入。
3. **Template 发布**：Repository/Registry 已有，但缺少生产 Renderer 装配和模板版本创建/发布/初始数据入口。

完成上述契约后，Notification Bootstrap 应封装 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 的不透明 Worker Facade；Server 只负责外部依赖注入、配置和生命周期。当前不要注入 Fake 或硬编码收件人来伪装生产可用。

本轮无代码变更、未运行 Go Test/Vet/Race/CI。

### 2026-12-03：Notification 目标模型纠偏（覆盖此前 TargetRef 建议）

复核 WeCom Adapter 后，撤销此前“在 ChannelConfigSnapshot 新增 TargetRef”的建议：该字段不应新增。

- ChannelConfigSnapshot 已有 SecretRef；WeCom Adapter 构造时由 Bootstrap/组合层注入对应 Platform Secret，Secret 内保存 Webhook 地址，Adapter 发送时直接使用该 Secret。实际通知目的地因此已经由 Channel Config + Secret 确定。
- Subscription 只需选择 ChannelRef 与事件/模板规则，不应再选择 RecipientScope/RecipientRef。
- Fanout 与 Delivery 只需固定 ChannelRef + ChannelConfigVersion；DeliveryPreflight 校验同一不可变配置版本、启用状态和渠道 Adapter 可用性，不再查询 RecipientDirectory/RecipientResolver。
- RecipientTarget、RecipientDirectory、RecipientResolver、RecipientScope、RecipientRef、AuthorizationPolicyVersions/AuthorizationRefs 属于多余的接收人目录/授权抽象，应随模型整体移除；不得以 TargetRef/AdapterTargetRef 等新名字重建同一层。
- DeliveryPlan/Delivery 的幂等身份与指纹改为基于事件、订阅版本、ChannelRef/ConfigVersion、模板版本等业务身份，不再含 recipient 维度。对应 SQL 唯一键、JSON 快照、Repository 映射、测试夹具需同步调整。
- SecretRef 只保存 Platform Secret 的不透明引用；Webhook 地址与密钥不得写入 Notification 数据库或 Delivery 快照。

该结论覆盖本文件此前关于新增 TargetRef 的建议。实现必须按 Domain→Application→Storage/Schema→Tests 成组修改，不能只删除 Port。当前仅完成设计纠偏，尚未修改业务代码或运行测试。


### 2026-12-04：移除无生产消费者的 News→Research Server 装配

- 删除 `internal/server/bootstrap/research_news.go` 与其仅验证装配的单元测试；Server 不再因 Evidence Cursor Key Ring 配置而构造 Research Repository、Service、Authorizer 或 Importer。
- 将 MariaDB 集成测试改为显式构造 News Query、Research Bootstrap Service 和 Research News Adapter Importer，仅用于验证真实 PIT 拒绝与 Evidence 成功落库；保留原有完整断言。
- 本次未新增 Research Bootstrap 预留 Importer API，未改变业务规则。代码基线：`7e9854a60fca9489054ded34c8fbeb53478e3f7c`；本次尚未运行 gofmt、Go Test、Vet、Race 或 CI。


### 2026-12-04 HEAD 源码复核补充（c2c1076）

- 已核对 repair_all HEAD：`c2c10762bd341f78f5ad1862cb5fbad0d2989cbe`。相对上一轮基准 `e2f0fef0` 前进 8 个提交、无落后提交；新增提交包括 Server 依赖边界记录、测试/门禁修复、Data Provider Probe 三步拆分。当前 HEAD 的代码复核不能继承 `c314e351` 的 CI 结果。
- **完整报告 Projector 仍未生产装配**：`internal/researchflow/bootstrap/runtime.go` 创建 `RunFinalizer` 时第四个参数仍为 `nil`；`RunFinalizer.Finalize` 只有在 Projector 非 nil 时才生成 `RunResult`。因此普通终态聚合只会持久化 ResultSummary/Outbox/Run 状态，不会产出完整报告资源。
- RunResult 的既有持久化契约并非空壳：`resultvalidation.RunResultFromComposed` 要求 Run/SystemAsOf、Research Context、Evidence、Claims、Quant 结果、可用 RiskDecision 和带模型响应身份的非权威 LLM Explanation。不能仅把一个 Projector 接口接入 Runtime 就宣称报告闭环。
- **Research Context 生产消费前置条件未满足**：Researchflow `contextassembly` 目前提供候选选择、Context DTO 映射和模型输入序列化/Tokenizer 预算工具；代码注释明确这些辅助函数不负责授权、读取内容、创建 Context 或调用 LLM。Research Application 已有带 CallerRef/Purpose 的 GetContext 和 Research-owned ContextAuthorizer；Research Bootstrap 可装配 Service，但当前 Server `researchflowComposition` 未持有 Research Service，也没有把它交给真实 Run 消费者。
- **LLM 仍是已装配未调用**：Server Composition 保存 Provider/Model/Capability；当前 Run Runtime 未将 Provider 传入 Researchflow Finalizer/报告消费者。模型输入组合工具不调用 Generate。不得为现有确定性 News/Quant Stage 强行增加 LLM 调用。
- 由上述依赖关系，完整报告的安全实施链必须先建立真实 Run 的 Research Context 创建/授权 PIT 读取与 Evidence/Claim 供给，再建立可恢复、可审计的 LLM Generate 调用及响应持久化，最后装配 Projector 并强制报告型 Template 的输出要求。不能先用空数据或 Mock 让 Projector 看似接通。
- 本次只完成源码证据复核和文档状态同步；未修改业务代码，未运行 gofmt/Go Test/Vet/Race/CI。Worker 状态机/Storage 并发恢复边界仍需按专项矩阵继续审计。


### 2026-12-04 Worker 状态机与 PIT 边界补充（HEAD 6155b12）

- Worker 重试规则发现一处实现/注释不一致：`stage_parameters_missing` 被定义为不可重试，但 `CalculateRetryAt` 原先只检查 Template allowlist。若错误地把该码加入 allowlist，结构性 Run 参数快照错误会进入重试。已在 `e4bfc42f` 加入不可覆盖的禁止重试规则，并增加单码/混合码回归测试。
- RunResult Finalizer 原先只校验投影的 SchemaVersion 与 RunRef，没有校验 payload 的 `system_as_of`。Projector 即使返回同一 RunRef 但使用另一 PIT 时点的报告也可能通过 Application 边界。已在 `6155b12e` 增加与可信 Run.SystemAsOf 的 UTC RFC3339Nano 精确绑定校验，并增加错误 PIT 回归测试。
- Storage 静态复核：ClaimAttempt 采用 CapacityGuard→Run→Stage→Attempt 锁序并校验 Attempt 连续性/租约/并发上限；RenewAttemptLease 与 CommitAttemptResult 使用 Run→Stage→Attempt 锁序、数据库时钟和 fencing token；Commit 同事务写 StageOutput、Attempt、Stage；FinalizeRun 锁 Run→Stages→Attempts，并同事务写 ResultSummary、RunResult（若有）、Outbox 和 Run 终态。当前未发现锁序反转，但尚未完成 MariaDB 多 Worker 并发、过期租约回收、取消/Deadline 竞争的专项集成验证。
- 两个代码提交的 Go Test/Vet/Race 均未运行；当前 HEAD 的完整 CI 也未运行。不能把新增测试描述为通过。


### 2026-12-04 P1-0 Data/Platform/Server 出站边界复核补充

- Data Provider Egress 的模块归属已收敛：Provider 端点选择、能力开关、专用 HTTP/TCP Adapter 均由 Data Bootstrap 根据 Data 配置生成；Server 只提供通用 HTTP/TCP Destination Binder，不维护 Provider 清单或业务能力判断。
- TCP DNS 解析、逐连接 IP 校验、公网地址限制、目的地址白名单和连接超时已由 Platform `tcpclient` 承担；Root Resources 负责创建/关闭共享 Client。Data 只负责 Pytdx/BaoStock 的端点格式与配置语义。
- Data Bootstrap Dependencies 的 Provider 专用 Doer/Dialer 字段均为非导出字段，Root 无法逐个设置；对外注入点仅为通用 Binder。此项不再作为 Data/Server API 泄漏阻塞。
- Server 状态文档中 2026-11-30 第一组 Egress 记录里的两条“TCP 校验仍在 Server”“Dependencies 仍待私有化”是第三组实施前的历史描述，已被后续第三组记录覆盖；当前不应重复列为未完成任务。
- Notification 不需要 RecipientDirectory/RecipientResolver/TargetRef。当前剩余项是目标环境 ChannelConfig/Secret 配置、真实 WeCom 投递及重启/Unknown 恢复验收；Server 状态文档中的旧 Recipient Directory 阻塞描述已过时。
- Data Provider Probe 已拆出独立文件，但本轮只确认了文件/职责拆分，没有证明大函数内部职责已完全拆解；后续仍按 Data 规划审查，不把移动文件当作逻辑解耦完成。


### 2026-12-04 本轮代码修复与集中验收（HEAD a7ea5cb）

- Data Provider Probe 拆分后，CI 暴露请求归一化的 `probeSymbol/selectedMarket` 未传递、`stock_universe` 任务追加残留旧局部函数、未使用 import 和 gofmt 字段对齐问题；已修复并提交 `8df16ce5`、`7c6b65ec`、`b56bb798`。没有改变 Provider 能力、请求范围或数据语义。
- Researchflow Worker 重试策略增加 `stage_parameters_missing` 不可覆盖禁止重试规则，提交 `e4bfc42f`；RunResult Finalizer 增加 SystemAsOf 绑定校验，提交 `6155b12e`；配置 Projector 却返回 nil 投影时拒绝终结，提交 `c043e50f`/`a7ea5cb6`。
- 精确 SHA `a7ea5cb65835f56b0732902011ac205481b14fd7`：Required Checks run `47304051894`、Go Test Suite run `47304051952`、Integration CI run `47304052071` 均 completed/success。根模块 Test/Race/Vet、MarketData Test/Race/Vet、Research/Researchflow 专项 Race/Vet、WorkerStore、News/Research/Researchflow/Notification/MariaDB 生命周期、Compose 校验和完整集成检查通过。
- Live Provider Probe 的成功只代表该 Workflow 成功；逐 Provider × capability 的 skipped/failed/not_comparable 仍需按 Probe 结果逐项解释，不把 Workflow success 解释为所有 Provider 能力通过。
- 本轮没有伪造 Research Context/LLM/完整报告实现。真实 Run Context 仍缺生产创建与授权 PIT 读取消费者；LLM Provider 仍没有真实 Generate 调用；因此 Projector 生产实现继续被这些数据依赖阻塞。


### 2026-12-04 AUDIT-006：Server 生产 Go 文件依赖扫描完成（HEAD 7e364b2a）

- 按当前 HEAD 的 Git Tree 枚举 `internal/server` 下全部 **57 个非测试 Go 文件**，逐文件读取 import；本轮覆盖 Bootstrap、Config、Diagnostics、Health、LLM Transport、Migration、Relay、Resources、Runtime、Security。
- 未发现 Server 生产文件直接导入业务模块的 `application`、`domain`、`storage`、`execution`、`stageoutput`、`template` 等内部实现包；也未发现绕过模块 Bootstrap/Contract/StagePort 的生产依赖。
- 已识别并按职责分类的跨模块入口：各模块 Bootstrap/Contract/公开错误契约、Researchflow StagePort/PublicDTO、Platform 基础能力、共享 `adapters/storage/mysqlredis`；Server LLM Transport 是 Provider Port 的 Root 适配器。未将这些合法组合依赖误判为业务实现泄漏。
- 本轮结论仅覆盖 **生产 Go import 方向**，不等同于对所有导出方法调用、结构体字段语义、测试 fixture 或仓库外消费者的完整证明；AUDIT-006 的生产 import 扫描子项完成，完整验收仍需结合依赖门禁与全仓测试。
- 本轮未修改业务代码；当前 HEAD 的 Required Checks、Go Test Suite、Integration CI 已全部 completed/success（run：47305742741、47305742818、47305742723）。


### 2026-12-05 WebUI 就绪依赖键对齐（WEB-001）

- 部署反馈系统状态内 MariaDB / Redis 就绪状态不可读取。源码证据：Root `/api/readyz` 的 `dependencies` 以 Diagnostics Check ID（`server.storage.mariadb`、`server.storage.redis`）为键（`internal/server/health/handler.go`、`internal/server/diagnostics/storage_checks.go`），WebUI 原先读取短名 `mariadb`、`redis`（`web/src/data-center.js`），浏览器 fixture 也使用短名从而掩盖错配。
- 修复归 WebUI：消费 Root 已注册的 Check ID，不修改 Server 响应形态，也不为 WebUI 增加 Server 私有别名。另一层运行约束是 `/api/readyz` 需要 Owner Session；未登录或 Origin 不匹配时“不可读取”是预期 fail-closed，不是数据库故障证据。
- 新增单测先复现修复前失败；修复后 WebUI `npm test` 661/661 与 `npm run check` 通过。`data-center-probe-browser.mjs` 的 fixture 和正向断言同步更新，但本地 Playwright 不可用，浏览器脚本与当前 SHA 的 GitHub Actions 均记为 `not_run`。
- 调用链影响仅限系统状态的数据中心依赖展示；MariaDB/Redis 自身就绪检查、认证策略和错误语义未变化。


### 2026-12-05 WebUI 运行配置生效状态回显（API-002）

- 问题：`.env` 已配置 `SERVER_LLM_PROVIDER_JSON` / `SERVER_LLM_CAPABILITY_JSON` 与 `NOTIFICATION_WECOM_PRIMARY`，但 WebUI 无任何标识证明配置已生效。源码证据：`settings-ai-section` 全部为 disabled 占位；通知页只有手工输入 `channel_ref` 的查询框，且不展示 SecretRef 是否可解析；Root 没有暴露进程配置事实的只读端点。
- 修复（Server）：新增 `GET /api/v1/owner/runtime-config`，Owner Session 认证，只读回显 LLM 装配事实与通知渠道最高版本。LLM 仅返回 `provider_id`/`protocol`/`base_url` 主机名/`default_model`/`allowed_models`/`api_key_configured`/能力证据有效期与是否过期；通知返回 `worker_assembled` 与 `channel_ref`/`channel_kind`/`config_version`/`enabled`/`secret_ref`/`secret_configured`，用于区分「渠道存在」「凭据就绪」与「本进程会投递」。不返回凭据明文，不把「已配置」写成「已连通」或「已投递」。
- 修复（Notification）：`ConfigurationAdmin` 增加有界 `ListLatestChannels` 只读枚举，基于既有 `ListPage` 取每个渠道最高版本，设置版本扫描与渠道数量上限，不新增表、不复制 Storage SQL 到 Server。
- 修复（WebUI）：设置页「AI 模型与问股」「通知渠道」顶部新增「服务端运行配置」区块，进入设置页时随 Owner Session 自动读取，也可手动重新读取；渠道列表逐条显示启用状态与凭据是否就绪；`.env` 凭据不会自动创建渠道的边界写入页面说明。
- 验证：`go test ./internal/server/bootstrap/... ./internal/notification/bootstrap/...` 通过（含新增 4 个端点测试）；WebUI `npm test` 666/666、`npm run check` 通过。本机工作区没有 `.env`（仅 `.env.example`），未执行真实部署环境读取；当前 SHA 的 GitHub Actions CI 记为 `not_run`，需在目标环境用 Owner Session 调用该端点补验。


### 2026-12-05 LLM 能力可达性：网关自检端点 + 完整报告入口（API-003 / API-004）

- 问题：上一轮 `runtime-config` 只能证明「已装配」。LLM 的两个真实缺口是：① 真实网关调用验证只在 `make llm-gateway-check`，页面无从自检；② 唯一消费 LLM 的 `report.research` 在 WebUI 不可达，且未配置新闻源时该模板根本不注册，页面无法区分「模板未注册」与「LLM 未配置」。
- 修复（Server）：把 probe 语义提取到 `internal/server/llmtransport/probe.go`（`BuildProbeRequest` / `EvaluateProbe` / 稳定 reason code），`cmd/llm-gateway-check` 与新增端点共用同一实现，删除 CLI 内的重复实现与重复测试。新增 `POST /api/v1/owner/runtime-config/llm-probe`：Owner Session + CSRF，进程内单飞（并发返回 429），只返回 `pass`/模型身份/`reason`/`checked_at`，不回显凭据、endpoint 或原始错误。新增 `GET /api/v1/owner/researchflow/templates`：回显已注册模板 `ref/version/output_kind`、`complete_report_available` 与稳定 blocker（`researchflow_capacity_not_configured` / `news_feed_sources_not_configured` / `complete_report_projector_unavailable`）。三个 Owner 端点统一复用 `owner_session_guard.go` 的认证与错误映射，去掉重复实现。
- 修复（Researchflow）：`WorkflowTemplateSummary` 增加 `OutputKind`，模板清单来自本进程真实注册结果，不由前端猜测。
- 修复（WebUI）：设置页新增「执行网关自检」按钮与脱敏结果区（结论/实际模型/响应 ID/时间）；研究任务创建表单新增「输出类型」，按模板清单启用或禁用「完整报告」，不可用时显示具体 blocker 文案；`researchflow-flow.js` 抽出共享参数构造，新增 `buildReportResearchCommand`（补 `news.collect_feeds: {}`）与 `projectTemplateCatalog`。
- 验证：`go build ./...`、`go vet ./...` 通过；`go test ./internal/...` 全绿（新增 8 个 probe 测试、7 个自检 handler 测试、4 个模板清单 handler 测试）；WebUI `npm test` 678/678、`npm run check` 通过。当前 SHA 的 GitHub Actions CI 记 `not_run`；真实网关自检与完整报告 Run 需在目标环境补验。


### 2026-12-05 QNT-FAIL-001：Quant Stage 失败可诊断化与输入原因精确化

- 问题：四个 Quant Stage 同时返回 `quant_*_execution_failed` 时，Executor 的兜底分支丢弃底层 error，既无法区分「PIT 日线缺失 / 日历降级 / 覆盖不足 / 基础设施故障」，也没有任何服务端日志可供归因。
- 修复：Data 新增 `CloseSeriesInputError` 公开分类并在 `BuildDailyBarsCloseSeriesInput` 按缺口返回；Quant Stage 把它映射为既有 `InputNotApplicableError`，SMA20/Factor/Trend 由此投影为 `quant_*_input_pit_unavailable`、`quant_*_input_calendar_quality_invalid`、`quant_*_input_coverage_insufficient`、`quant_*_input_bars_below_minimum`、`quant_*_input_quality_invalid`；四个 Executor 统一经 `quantStageFailed()` 记录 `stage_code/reason_code/run_ref/stage_ref/attempt_ref/correlation_id/error`。
- 边界：fail-closed 门禁、reason code 枚举、Stage 输出契约均未变化；非输入原因仍为 `execution_failed`；risk 事实快照失败本轮只补日志。
- 验证：新增分类/映射/日志三组测试，变异验证可复现失败；`go test ./internal/quant/... ./internal/marketdata/... ./internal/server/...` 全绿；`./scripts/check-module-deps.sh --strict` 仍仅报既有 1 处 `researchflow_templates_http.go` 违规（本轮未触碰）；CI 记 `not_run`。
- 环境复验口径：重新部署后发起一次分析，若仍失败，WebUI 应显示具体 `quant_*_input_*` 码；服务端 `docker logs` 应出现 `Quant Stage execution failed` 及底层 error。若显示 `input_calendar_quality_invalid` 或 `input_coverage_insufficient`，按日历覆盖/行情落库补齐数据，不改代码。


### 2026-12-05 QNT-FAIL-002：PIT 读取阶段输入缺口分类（已修复，待环境复验）

- 现场证据：QNT-FAIL-001 部署后复测，日志已带出底层 error：sma20/factor/trend 均为 `read PIT daily bars for Snapshot: no coherent daily-bar revisions … stored bars do not contain a source-coherent normalized series`；risk 为 `read PIT trading status for Snapshot: no usable security-trading-status revision …`。同窗口 Provider 报 `netease quote request: destination DNS resolution failed`。
- 结论：缺口发生在 PIT 读取（早于 Builder），上一轮 Builder 分类未被触达；真实上游原因是行情采集 DNS 失败导致没有任何 PIT revision 落库，fail-closed 行为正确。
- 修复：`marketdata/app` 下沉 PIT 缺口哨兵（`ErrDailyBarsPITNotFound` / `ErrTradingStatusPITNotFound`），`service` 两个公开哨兵改为别名；`application` 新增日线/交易状态读错误分类，分别产出 `CloseSeriesInputError{pit_unavailable}` 与新增的 `TradingFactsInputError{pit_unavailable}`；Quant 新增 `ReasonInputTradingFactsUnavailable` → `quant_*_input_trading_facts_unavailable`，Risk Stage 与 Risk Executor 接入映射。
- 边界：存储故障、参数错误、DNS 故障保持 `execution_failed` 并保留日志；order-book / limit-pool 无现场证据不做分类；门禁未放宽。
- 验证：新增 application 分类、service 哨兵同一性、quant stage 映射、quant bootstrap risk 映射四组测试；两次变异验证均先红后绿；`gofmt`/`go build ./...`/`go vet ./...`/`go test ./internal/...` 全绿；CI 记 `not_run`。
- 待办（环境）：修复 netease Provider 的 DNS 解析或切换可用 Provider，并重新采集落库；否则分析仍会以 `quant_*_input_pit_unavailable` 失败（这正是期望的精确提示）。


### 2026-12-05 NOTIF-LOG-001：通知 Worker 失败日志丢失错误内容且每秒刷屏（已修复，待 CI）

- 现场证据：server 日志在 `13:11:00`–`13:12:27` 期间每秒出现一条 `level=WARN msg="Notification Worker 执行失败" worker=delivery error_type=*errors.errorString`，无 error 内容、无退避，与 Quant 失败同窗口，实际淹没了排查信息。
- 根因：`internal/notification/bootstrap/worker.go` 的 `runAndLog` 只记录 `error_type`（`fmt.Sprintf("%T", err)`），丢弃 `err.Error()`；且每个 tick 失败都无条件 `Warn`，没有节流；`runUnknownPage` 的两处日志同样如此。
- 修复：失败日志改为记录真实 `error` 文本；按 worker 维护连续失败状态，同一错误在 `workerFailureLogInterval`（1 分钟）内只输出一次并带 `consecutive_failures`，错误内容变化立即输出，恢复成功后清空状态；`unknown_reconciliation` 复用同一路径；`context.Canceled` 仍不计为失败。
- 边界：只改日志内容与节流，不改 Worker 调度间隔、重试语义、租约与状态机；不吞掉任何非取消错误，首条与错误变化仍然必报。
- 验证：先写测试复现现场形态（同一错误 5 次 → 5 条 WARN、无 error 文本），修复后：同错误 5 次仅 1 条、超窗口再报并带累计次数、错误变化立即输出、按 worker 独立节流、取消不记录；`go test ./internal/notification/...` 与 `go test ./internal/...` 全绿；CI 记 `not_run`。


### 2026-12-05 WEB-002 / DATA-006：失败原因可读性与日线采集参数（已修复，待环境复验）

- 现场：复测后四个 Stage 已显示精确原因码，但 WebUI 把码表截断到 120 字符（止于 `quant_tr`）；同窗口日线采集日志显示 `hithink/tickflow/pytdx` 收到空 `start date`，`sina/netease` 因复权口径不支持被跳过，`eastmoney` 网络失败，`baostock` 数据质量失败。
- 修复（WebUI）：`format.js` 新增 `sanitizeFailureCode()`（清理控制字符、上限 512、超限显式省略），研究页与最近任务列表统一使用，取消整行截断，错误码区允许换行，同步更新 CSS 内容版本号。
- 修复（Data）：空 `start` 按 `limit*3+10` 自然日派生，仅作用于 Provider 调用，缓存 key/过滤/覆盖率仍用原始请求；PIT 缺口拆成「无 revision / 只有其它复权口径 / 元数据不合格 / 来源不一致」四类并带计数。
- 验证：`npm test` 682/682、`npm run check` 通过；`go build ./...`、`go vet ./...`、`go test ./internal/...` 全绿；WebUI 上限回退与 Data 派生回退两次变异均先红后绿；CI 记 `not_run`。
- 仍开放：`notification` delivery worker 每秒撞 `invalid delivery transition` —— deadline 已过的 `queued` 记录在状态机里没有合法终结路径（`queued` 只允许 `sending/skipped/blocked`），需要单独一组改领域状态机，本轮只保留带错误文本的节流日志。容器 DNS 待办；采集口径决策见下节 DATA-007。

### 2026-12-05 DATA-007：补齐采集侧的 none revision，解除 Quant PIT 永久缺口（已修复，待 CI）

- 现场：四个 Stage 稳定报 `quant_*_input_pit_unavailable` / `quant_risk_input_trading_facts_unavailable`，PIT 诊断显示版本表里只有 `forward_adjusted`。采集在跑、Quant 在跑，但两侧读的不是同一份口径。
- 决策：按「采集侧补落 none、Quant 冻结契约不动」实施。反向方案要改 `create_sma.go:256`、`close_series_snapshot_validation.go:50/106` 三处冻结契约校验，并把复权因子 PIT 纳入 Snapshot 证据链，回归面过大。
- 修复（Data）：`dailyBarsWithCoverageEvidence` 落库后调用 `persistUnadjustedCompanion`，用同一 Provider 补抓一次 `none`；仅在 PIT 最新 none 落后于本次 forward 最后一根时补采，避免每个行情请求都多打一次 Provider。伴随序列要求来源版本一致且全部 `valid`，否则整批丢弃；失败只记日志，不影响主请求、不参与熔断。
- 接口影响：无对外契约变化，前端展示仍为 `forward_adjusted`；版本表按 `adjustment_basis` 并存，不覆盖既有 forward 数据。
- 验证：4 项纯单测 + 1 项 MariaDB 集成测试（首次落 none、已覆盖不重复抓取），并在 `go-test.yml` 的 market-data 集成 job 增加 step；去掉质量门禁的变异使目标用例变红；`gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 与门禁 `--strict` 全通过；CI 记 `not_run`。
- 遗留：DATA-008（哨兵一词三义）未修，是后续「Quant 走 forward」演进的前置项；Quant 当前用不复权价，除权日跳空会传导到 SMA/Factor/Trend。

### 2026-12-06 TEMPLATE-001：quant.research 模板升版至 2.0.0（已验证）

- 触发：部署后服务启动退出，`Researchflow workflow template version is immutable: quant.research@1.0.0`。
- 结论：上一组把 `on_blocked` 改为 `partial` 属执行语义变更，模板 fingerprint 随之变化，但版本号未升；
  Registry 的 insert-only 发布语义正确工作了，问题在版本管理，不在 Registry。
- 改动范围：
  - `internal/researchflow/bootstrap/quant_research_template.go`：版本常量 `1.0.0` → `2.0.0`，注释写明版本与定义绑定规则与本次升版理由。
  - `web/src/researchflow-flow.js`：`QUANT_RESEARCH_TEMPLATE.version` 与头部契约说明同步 2.0.0。
  - 测试同步：`researchflow_templates_http_test.go`、`quant_research_mariadb_redis_integration_test.go`、
    `runtime_test.go`（原 `2.0.0` 作"不匹配"样本，改为 `2.1.0`）、`publicdto/dto_test.go`、
    `reportprojector/projector_test.go`、`web/tests/{researchflow-flow,api,researchflow-create-browser}`；
    `api.test.mjs` 改为引用 `QUANT_RESEARCH_TEMPLATE.version`，避免再次写死。
  - 新增 `internal/researchflow/bootstrap/quant_research_template_fingerprint_test.go`。
  - 文档：SRV-CTR-001 模板清单、`Researchflow部署启用与数据预采集操作清单`、`模块自包含与组合根依赖收敛计划`。
- 验证：`gofmt -l internal/` 无输出；`go build ./...`、`go vet ./...`、`go test ./internal/...` 全绿；
  `npm test` 693/693、`npm run check` 通过；`./scripts/check-module-deps.sh --strict` 违规 0；
  变异验证：`on_blocked` 改回 `fail`（等价于旧 1.0.0 定义）而不升版本 → 指纹测试红，恢复后绿。
- 集成测试漏改与补丁：`74a0a84e6` 的 Integration CI 在 `TestQuantResearchMariaDBRedisL3` 失败
  （第二次 CreateRun 仍请求 1.0.0）；该项是跨行写法的 `TemplateVersion`，上一提交只替换了同行形式。
  `6cdb95b14` 补齐后 Integration CI success。
- CI 证据：`6cdb95b14` 的 Required checks、Go test suite、Integration CI 全 success；
  `WebUI browser smoke` 未触发（无 Web 改动）。`74a0a84e6` 上 browser smoke 的失败是 12-03 起既有
  screening CSSOM 基线（`selected-count` 70.2344→71.5781px），与本项无关。
- 遗留：无新增代码遗留；交易状态 PIT 常规采集缺口（导致 Risk 交易事实质量为 unknown）与 `asOfDate` 取 UTC 当天属于独立事项，按各自台账跟踪。


### 2026-12-09 WEB-005 / Researchflow Attempt 历史可观测性（实施中）

- 已核实现有持久化事实：Researchflow 已有 `researchflow_attempts`、`GetAttempt` 和 Stage Output 完整性校验；缺口是按 Run 读取全部 Attempt 的只读查询、Application 授权用例、Server 路由与 WebUI 展示，不需要新增 Attempt 状态模型。
- Storage 新增 `ListAttemptsForRun`，通过 `researchflow_stages.run_ref` 限定 Run，按 Stage/Attempt 顺序读取。查询不选择 lease_owner、lease_expires_at、fencing_token。
- Application 新增 `GetRunAttemptsService`，复用已授权的 `GetRun` 用例，校验 Attempt 必须属于该 Run 的 Stage；拒绝重复引用、非法状态和时间倒置。
- Server 新增 Owner Session 保护的 `GET /api/v1/researchflow/runs/{run_ref}/attempts`；公开 DTO 仅含 Attempt/Run/Stage 引用、编号、状态、开始结束时间、Fault 与 Output 引用。
- WebUI 在 Run 轮询中独立读取 Attempt 历史，并按 Stage 展示；Attempt 查询失败不会阻断 Run/Stage 状态刷新。空数组展示“暂无 Attempt 记录”，读取失败单独提示。
- 已增加 Application 授权/Stage 归属测试、公开 DTO 内部字段隔离测试、HTTP 路由测试和 MariaDB 生命周期集成断言。
- 当前代码提交：`cf3be39`、`ff96ae4`、`a0202ea`、`e995490`、`e886140`、`d0f7d9c`、`62f3a14`。前序 CI 已暴露 WebUI 源码契约测试未同步与 Go 文件 gofmt 问题；修复提交已推送，最新 SHA 的 Required Checks、WebUI checks、Integration CI 尚待结论。不得将本项标记为已验证。
- 下一步：先完成当前 SHA 的 CI 修复和验证，再确认前端浏览器实际显示；随后回到总纲，补 Run 创建前 Data 预准备的持久化诊断与授权读取。


### 2026-12-10 Quant 覆盖率与 Risk 失败诊断复核（调查中）

- 复核基线：`repair_all` HEAD `e2e199180d2cb71669981b1e4f400613c3886f23`。
- 最新用户 Run `run_2fbbe129a94bdced5c0ad01a57d6ee48` 中，SMA20、Factor、Trend 均已具备 PIT evidence、valid Snapshot、valid Calendar 和 valid bar；Data 的 `coverage_sufficient=true`，但 Quant 的 `coverage_at_or_above_policy=false`。不能把两者视为同一个门槛。
- 源码确认：`internal/quant/registry/production.go` 与 `production_factor.go` 的生产 `MinimumCoverage` 均为 1；`close_series_snapshot_validation.go` 用 `min(ExpectedTradingDays, RequestedLimit)` 作为 Quant 覆盖率分母，再以精确有理数比较。此规则暂不调整，不能通过降低阈值制造 Stage 成功。
- `InputQualityFacts` 已记录 `requested_limit`、`expected_sample_bars`、`actual_coverage`、`minimum_coverage`；WebUI 的 `task-event-format.js` 已支持展示这些字段。当前用户提供的 Run 摘要未包含这些字段的实际值，因此还不能确认请求上限是否与 Stage limit 一致，也不能判断覆盖率 false 的直接原因。下一步需要该 Run 完整的 `diagnostic_details[].input_quality`。
- Risk 的 `quant_risk_execution_failed` 是未知底层错误的通用投影。Quant Executor 的 `quantStageFailed` 已将原始 error 写入服务端结构化日志，包含 run_ref、stage_ref、attempt_ref、correlation_id；当前 Stage DiagnosticRefs 不包含内部错误文本。应先用上述关联字段核对同一 Run 的服务端日志，再决定是否需要额外面向 Owner 的安全诊断字段，不直接把原始数据库/网络错误暴露给 WebUI。
- 本轮仅完成源码核查与结论记录；未修改门禁、未伪造 Stage 成功、未运行测试或 CI。状态：调查中。


## 2026-12-11 News 入库成功但 Availability Evidence 失败

- **状态：代码修改完成，针对性测试待执行；责任：News。**
- Run `run_81604679d8d228649b2ae053d534fd73` 的 News Feed 已采集 9 条中证网公告，失败码为 `availability_evidence_record_failed`。根因处理不是放宽 PIT，而是修正 News Stage 对入库后附加证据失败的处理：旧逻辑清空已入库计数和 News IDs，造成结果与实际持久化可能不一致。
- 新逻辑保留成功入库的 News，Availability 资格识别、Evidence 记录或 Review 失败均记录为 Warning（包含错误码和原始错误详情），不阻断 News 入库及后续研究使用。可用性时间证据缺失仍不生成 available_at，也不改变 PIT 规则。
- 本轮自动化与真实部署验收状态待补充。
