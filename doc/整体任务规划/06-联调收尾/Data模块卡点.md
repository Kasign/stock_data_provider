## 2026-12-24 历史时间约束 Review 与修正

- 当前代码基线：`0fac896263bad8f066718a306d837ca53524d9fc`，分支 `repair_all`；Go Test、Race、Vet、CI 尚未执行。
- 已修复：Run 截止时间不再由 Risk 交易日覆盖；日线 PIT 请求窗口超出 cutoff 时截断而非拒绝；Data 各类历史读取不再与应用进程当前时钟重复比较；Risk 交易日期按上海研究日期判断；Quant 各 Stage 与快照不再依赖 Go Location 对象身份。
- 当前仍保留的历史数据准入规则均有业务依据：新闻按发布时间、日线按交易日、财务按披露/来源可用时间、估值按来源更新时间、公司行动/复权因子按来源可用时间。采集/入库/观察时间不作为历史准入条件。
- 后续待处理：逐步将 Data Port 中历史遗留字段名 `SystemObservedAtCutoff` 统一改为 `ResearchCutoffTime`，需要跨模块整体替换并同步契约/测试，不能局部改名；继续复核各领域缺少来源业务时间时的降级/不可用行为。News 和 Quant 的本轮补充时间修正也尚未执行自动化验收。
# Data 模块卡点

- 最后核验：2026-12-17
- 代码基线：生产代码 `c43f063cd28ab0c0ffe6b376c23c21bd1e425e98`，回归测试 `56f3288b3e1b63f413403b852948dc1986041d0d`（Tushare 日线来源可用时间已补，修正后的 CI 待完成）
- 模块当前状态：[Data 当前任务状态](../../api/当前任务状态和进度.md)
- 模块任务范围：[Data 模块总规划](../../api/模块总任务规划和进度.md)

## 已形成的代码能力

Data 已接入 Root Server，具备多 Provider、行情与数据域、标准化、字段校验、Provider Probe、PIT 持久化、Freshness 框架、Snapshot 和统一 Migration Definitions。代码实现、自动化测试与真实 Provider 验收分开判断。

- 日线「先读库、增量补齐」读取策略（2026-12-06）：`service.dailyBarsWithCoverageEvidence` 在缓存未命中后先读库，用交易日历精确判定缺失交易日，仅对缺失区间调用 Provider 补齐并合并落库；库内完整覆盖时直接返回、不打网络。相关实现 `incrementalDailyBarGap` / `tryIncrementalDailyBarsFromStore` / `incrementalFetchAndMerge` / `missingTradingDates`，返回标记 `daily_bars_served_from_mariadb_incremental`。库为空、日历不可用或补齐失败时自动回退到原全量路径，行为向后兼容。

## 2026-12-09 Researchflow 日线预准备接线（待验证）

- Data Module 通过 `GetDailyBarsV2` 暴露 Data-owned Application Port，Root/Quant 只调用该窄接口。
- 当前视图请求不带 PIT cutoff，委托既有 Reader/DataService，复用缓存、MariaDB 增量缺口检查和 Data Provider fallback；PIT Stage 仍走历史版本读取，不由该预准备入口替代。
- 本组代码尚未完成 gofmt、Go Test、Race、Vet、CI 和真实 Run 验收；不能把接口接线视为 DATA-011 真实消费已完成。

## 2026-12-10 Risk 事实来源与快照消费边界

- BaoStock 日线 `tradestatus=0/1` 只有交易日粒度：0 可确认全天停牌；1 只说明当日发生过交易，不能证明盘中没有临停，因此不得映射成无停牌。
- Tushare `suspend_d` 优先；失败后按 Data Provider 优先级回退 BaoStock。退市 unknown 保留为 unavailable，不推断 normal；它不是普通行情分析或 Risk 四项必需门禁事实。
- DATA-014 允许整体 unknown 且存在 unavailable 事实的源记录生成 degraded Payload，逐项保留已知事实；invalid 继续拒绝，非 valid 但事实全部 available 仍拒绝，避免质量升级。
- 交易状态快照 Manifest 现纳入 `SuspensionSource`/`SuspensionSourceVersion`。同一 Provider 的不同能力接口版本可以分别记录，重复的相同 Provider/版本仍拒绝。修复 SHA `6356f082f65081fa1a22ce5b4b3a12abdc3456bd` 的 Required Checks、Go Test Suite、Integration CI、Live Provider Probe 全部 success。
- 普通日线分析不依赖停牌/退市状态；这些事实仅供 Quant Risk 的可交易性判断使用。Risk 仍要求停牌事实才能确认可交易性，未知不能判 normal，但不会阻断 SMA20、Factor、Trend 的独立执行。

## 2026-12-10 日线 Provider 覆盖补齐（DATA-012，自动化验证通过，待真实 Run）

- 代码证据：`dailyBarsWithCoverageEvidence` 原先把 `coverageOK`（Data 65% 最低覆盖）且 bar quality valid 当作可立即返回条件，没有再判断是否满足请求窗口。
- 修改方向：完整窗口目标按 `min(ExpectedTradingDays, RequestedLimit)` 计算；覆盖底线通过但窗口未完整时继续尝试后续 Provider，保留最佳候选；完整有效 Provider 结果优先返回。禁止跨 Provider 拼接。
- 回归测试：首 Provider 7/10、后续 Provider 10/10 时应返回后者；所有来源不完整时应返回较完整的单一 Provider 候选。
- Data 65% 最低覆盖、Quant 100% 策略和 Risk fail-closed 均保持不变。SHA `00a17cad905e6730048d375d0d3ad8a88f3097be` 的 Required Checks、Go Test Suite、Integration CI、Live Provider Probe 全部通过；Market Data Test/Race/Vet 与 MariaDB/PIT 集成通过。真实 Run 仍待验证。

## 2026-12-10 Risk 交易状态诊断补全（DATA-013，代码完成，自动化验证通过）

- 真实 Run `run_77751f1211ed06fd559ec4a08aca139f` 的 Risk 失败已定位到交易状态事实来源记录 `quality_status=unknown`；其中历史名称和停牌状态均不可用。
- 源码已确认 Tushare 历史名称 fallback 汇总了主 Provider 与 fallback Provider 的错误，但 `FetchSecurityTradingStatus` 没有保留 `nameErr` / `suspensionErr` 详情，导致持久化记录只有稳定质量原因，无法区分权限、空结果、网络或数据校验失败。
- 本次修复只增加内部 `quality_diagnostics`：模型字段使用 `json:"-"`，Repository metadata wrapper 写入现有 PIT metadata 并参与 revision hash；错误文本脱敏并限长。普通模型 JSON、OpenAPI 和 HTTP 契约均不暴露诊断详情。未增加表、Provider fallback 或新诊断框架。
- `unknown` 继续不可用；不将 BaoStock `tradestatus=1` 推断成无盘中停牌，不放宽 Risk 门禁。
- 自动化验证通过（代码 SHA `7bc713e6f9356837d615ec9ffb4b29a2bfb5275a`）：Required Checks、Go Test Suite、Integration CI、Live Provider Probe 全部 success；Market Data 与根模块 Test/Race/Vet 通过。
- 真实 Run 复验：`run_af6c83f3b1812636edeab1a0cf4aa8a5` 为 `partial`，Factor/SMA20/Trend 成功，Risk 失败。MariaDB 记录 id=3 的诊断确认 Tushare `suspend_d` 返回错误码 `40203`（权限不足）；风险警示状态为 normal，停牌与退市状态为 unknown。
- 退市状态当前 unknown 是源码的保守设计：`delistingStatusFromHistoricalName` 固定返回 unknown，现有单测明确禁止仅凭名称推断退市事件。本轮不将普通名称映射为 normal，不放宽 Risk 门禁。Tushare `stock_basic` 的 list_status/delist_date 是当前证券目录字段，不能直接替代目标历史时点可用的退市事件证据。
- 当前实际阻塞：停牌事实受 `suspend_d` 权限限制；退市状态缺少已接入且满足 PIT 的事件证据。两者是不同问题。

## 2026-12-10 DATA-014：退市质量语义与 BaoStock 停牌后备（已完成，待真实 Run）

- 退市 unknown 保留为 unavailable，不推断 normal；它不是 Risk 四项必需交易门禁事实，只有明确退市风险/退市整理事实才进入 BlockingFacts。
- Tushare `suspend_d` 优先；失败后按已启用 Provider 优先级回退 BaoStock。`tradestatus=0` 只确认全天停牌；`tradestatus=1` 仍为 unknown，不推断无盘中停牌。
- 整体 unknown 且存在 unavailable 事实时生成 degraded Payload，保留其他已核验事实；非 valid 记录若事实全部 available 仍拒绝。Snapshot Manifest 纳入停牌来源与版本，同一 Provider 的不同能力版本可以分别记录。
- 普通日线分析不依赖停牌/退市状态；这些事实只影响 Quant 可交易性判断。最终代码 SHA `6356f082f65081fa1a22ce5b4b3a12abdc3456bd` 的 Required Checks、Go Test Suite、Integration CI、Live Provider Probe 全部 success；真实部署 Run 待复验。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | DATA-013：Risk 交易状态失败详情已补入内部 PIT metadata，自动化验证通过，待真实 Run 复验 | Data / 部署 | 部署后从 PIT metadata 读出真实 Provider 失败原因，并据此决定是否修复来源 |
| P1 | 复权行情 Provider 全部失败时，独立不复权 PIT 采集路径已实现；MariaDB 回归与当前 SHA CI 已通过，待真实 Run 验证（DATA-011） | Data / 部署 | 部署当前版本后真实请求产生 none revision，随后 Quant SMA20 成功读取 |
| P1 | Provider 权限、限流、网络/WAF 与数据覆盖仍依赖目标环境 | Data / 部署 | 按 Provider×Capability 执行真实请求，保留响应、时间、质量和失败原因 |
| P1 | Fundamentals 的首次可用时间/披露时间证据不足 | Data / News 来源 | 取得可核验源端时间语义；不能用抓取时间代替 available_at |
| P1 | Freshness 必须按数据域使用可信源端时间或明确业务日历 | Data | 缺证据时保持 unknown/not_applicable；真实样本通过后才更新状态 |
| P1 | Hithink 复权 reference anchor、CorporateAction 精确值和 Decimal 重建仍需定点核验 | Data / Quant | 对齐同一证券、交易日、复权模式、参考日和来源版本的真实样本 |
| P2 | 同花顺行业/概念排行批量快照尚需目标环境验证 | Data / 部署 | 目标环境配置启用并完成真实快照、分页和覆盖验收 |
| P2 | Quant/Researchflow 需要的数据快照只按已冻结契约和真实消费者扩展 | Data / Quant / Researchflow | 明确字段来源、单位、PIT、授权和调用点，不提前扩展 DTO |

## 不再作为当前卡点的事项

- 采集口径与 Quant 读口径不一致（DATA-007）已修复：日线采集成功落库后补落一份 `none` revision，Quant 的 `adjustment=none` 冻结契约不变；版本表按 `adjustment_basis` 并存。遗留 DATA-008（`ErrDailyBarsAsOfNotFound` 一词三义）未修，是后续「Quant 走 forward」演进的前置项。
- 旧 Data 独立服务、Data API Key、Remote HTTP Adapter 和双 upstream 已退役，不做兼容。
- 旧 Python Bridge 已退役；Go/Python 运行时兼容不是当前目标。历史对账报告仅作历史样本，不作为当前阻塞。
- Data Migration Definitions 已由 Root Server 统一注册；Migration 状态与物理 Schema Readiness 分开验收。

## 证据入口

- [Provider 真实运行记录](../../api/provider-migration/DATA_SOURCE_RUNTIME_ACCEPTANCE_LOG.md)
- [Data PIT/质量契约](../../api/contracts/数据质量与状态契约.md)
- [Freshness 契约](../../api/quality/Freshness SLA与评估契约.md)
- [Market Data 模块化单体迁移决议](../04-架构方案/Market%20Data并入Root%20Server模块化单体调整方案.md)


## 2026-12-17 历史 PIT 修订与验收补充

- 当前核验基线：`repair_all @ 20a5afca6cb2ad03ebe2d193e8340c938c7cd803`；Required Checks、Go Test Suite、Integration CI、Live Provider Probe 均通过。
- 日线、估值、交易状态的历史版本选择均以来源业务时间为准；采集/归一化/系统观察/入库时间只作审计。
- Tushare `daily` 交易日数据的官方更新窗口为 15:00–17:00；适配器现在在窗口结束后将当日 17:00（北京时间）作为保守 `ProviderTime` 上界，支持事后采集的 Tushare 原始日线进入严格 PIT。窗口结束前不声称当日数据可用。BaoStock 日线仍未取得可核验更新时间契约；Tushare `adj_factor` 仍缺来源 AvailableAt，因此这次不开放复权 PIT。
- Hithink 估值 `data.timestamp` 的官方契约已核实为响应所用估值指标元数据的最大有效时间；适配器映射到 `ProviderTimestamp`，`ValuationsAsOf` 用其作为整份五指标快照的保守可用时间上界。未提供的 `ProviderReportDate` 仍保持缺失并使质量降级；其他估值 Provider 仍须独立核实时间戳语义。
- SecurityTradingStatus Repository 遇到损坏的修订 Metadata 时直接返回错误；回归已纳入 `TestMariaDBRevisionPersistenceAndPointInTimeQueries`，MariaDB PIT 集成通过。
- 涨跌停池的来源业务 ObservedAt、本地 SystemObservedAt 和预采集 SystemAsOf 分离；预采集快照绑定 Run 时再使用 Run cutoff。Quant Close Series Snapshot 契约已与 Data 1.2.0 对齐。
- 仍不能关闭的来源缺口：财报更正版本的源端更新时间、估值时间戳逐 Provider 语义、SecurityTradingStatus AvailableAt、历史 OrderBook 事后查询和 Eastmoney LimitPool 数据就绪时间。
- 真实 NAS 部署和 2026-12-11 真实 Run 未完成；不得把自动化通过描述为历史研究验收通过。


### 2026-12-17 Tushare 日线来源时间补齐

- 原 Tushare `FetchDailyBars` 未填 `ProviderTime`，严格 PIT 会排除该来源的所有日线版本，即使其历史业务日期早于研究 cutoff。
- 依据 Tushare 官方 `daily` 更新时间窗口（15:00–17:00），仅在窗口结束后记录当日 17:00 北京时间为来源可用时间上界；不使用任何本地采集或入库时间推导该值。
- Provider 回归覆盖 17:00 前不可用、17:00 后写入时间上界。代码提交：`f7e018c`、`999cf15`、`0727ffc`、`c3f7c6a`。最新 SHA CI 待完成。
- 适用范围是 Tushare 原始日线；复权因子、BaoStock 日线和其他无可靠来源时间的数据继续 fail-closed。

### 2026-12-17 Hithink 估值时间语义核验

- Hithink 官方 `docs/api/a-share/valuations-snapshot.md` 明确 `data.timestamp` 是本次响应所用上游指标元数据中的最大有效时间，且五项估值指标更新时间可能不同。
- 当前 Provider 已映射为 `ProviderTimestamp`，Data PIT 以该最大时间作为整份快照的保守可用上界；不将其伪装成报告日期。来源缺少独立报告日期时仍为 degraded。
- 官方契约：https://github.com/Hithink-Tech-Org/Financial-API/blob/main/docs/api/a-share/valuations-snapshot.md
