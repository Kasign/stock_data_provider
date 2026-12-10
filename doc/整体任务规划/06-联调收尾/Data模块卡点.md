# Data 模块卡点

- 最后核验：2026-12-10
- 代码基线：`5c1b7ff9e337fc10dad8fac122f22c356aa32146`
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

- BaoStock 日线 `tradestatus=0/1` 的粒度是交易日：0 表示全天停牌，1 表示当日发生过交易。1 不能证明当日盘中从未停牌，因此不能直接将它作为完整的 `suspension_status=no_suspension_event` 事实。
- DATA-014 已接入字段级停牌后备：Tushare `suspend_d` 失败后调用 BaoStock；`tradestatus=0` 只确认全天停牌，`tradestatus=1` 仍为 unknown。来源与版本写入快照，Risk 四项硬门禁不变。
- 真实 Run `run_9428925b072513bee1fcd84044dc1276`：Tushare 40203 权限不足，BaoStock 返回 `tradestatus=1`；`risk_warning_status=normal`、上市日期和交易日已知，停牌/退市 unknown。Data Creator 拒绝整体 quality unknown，导致 Quant 没有拿到包含已知事实及 unavailable 项的授权 Payload。
- 修复方向：整体 quality unknown 但存在明确 unavailable 事实时，构建 quality degraded Payload，逐项保留可用事实；Risk 仍把停牌 unavailable 作为缺失事实阻断。若整体 unknown 却无任何 unavailable 项可解释，继续拒绝。不得将 `tradestatus=1` 当作无停牌。
- BaoStock `isST` 是独立的历史风险警示能力，不等于停牌状态能力；不得因已有 ST fallback 而推断停牌事实也已覆盖。



- BaoStock 日线 `tradestatus=0/1` 的粒度是交易日：0 表示全天停牌，1 表示当日发生过交易。1 不能证明当日盘中从未停牌，因此不能直接将它作为完整的 `suspension_status=normal` 事实。
- DATA-014 接入字段级停牌后备：Tushare `suspend_d` 失败后调用 BaoStock；`tradestatus=0` 只确认全天停牌，`tradestatus=1` 仍为 unknown，不得映射为无盘中停牌。来源与版本写入快照，Risk 继续 fail-closed。
- BaoStock `isST` 是独立的历史风险警示能力，不等于停牌状态能力；不得因已有 ST fallback 而推断停牌事实也已覆盖。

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

## 2026-12-10 DATA-014：退市质量语义与 BaoStock 停牌后备（实施中）

- 退市状态 unknown 仍然保留，不推断为 normal；但它不是 Quant 四项必需交易门禁事实，不能单独把整体快照设为 quality unknown。快照质量仍由风险警示、停牌、交易日和上市状态等实际需要的事实决定；明确退市风险/退市整理事实仍可进入 BlockingFacts。
- 新增字段级 `HistoricalSuspensionProvider`，不重写整份 SecurityTradingStatusProvider。Tushare `suspend_d` 优先；请求失败或数据不合格时按已启用 Provider 优先级回退。
- BaoStock 只用精确证券/日期的日线 `tradestatus=0` 确认全天停牌；`tradestatus=1`、空行、缺失字段或身份/日期不匹配均返回错误，不能作为 `no_suspension_event`。
- 快照保存停牌事实来源与版本；fallback 来源标记为 `baostock`。Risk 门禁四项必需事实不变，不降低任何门槛。
- 已新增 BaoStock 正负语义测试、Tushare 权限错误回退测试和退市 unknown 不单独降级质量的回归断言。当前待提交/CI/真实 Run 验收。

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
