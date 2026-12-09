# Data 模块卡点

- 最后核验：2026-12-09
- 代码基线：`1cc7642b8c0f251983a8f62720f57cc9a7e640ba`
- 模块当前状态：[Data 当前任务状态](../../api/当前任务状态和进度.md)
- 模块任务范围：[Data 模块总规划](../../api/模块总任务规划和进度.md)

## 已形成的代码能力

Data 已接入 Root Server，具备多 Provider、行情与数据域、标准化、字段校验、Provider Probe、PIT 持久化、Freshness 框架、Snapshot 和统一 Migration Definitions。代码实现、自动化测试与真实 Provider 验收分开判断。

- 日线「先读库、增量补齐」读取策略（2026-12-06）：`service.dailyBarsWithCoverageEvidence` 在缓存未命中后先读库，用交易日历精确判定缺失交易日，仅对缺失区间调用 Provider 补齐并合并落库；库内完整覆盖时直接返回、不打网络。相关实现 `incrementalDailyBarGap` / `tryIncrementalDailyBarsFromStore` / `incrementalFetchAndMerge` / `missingTradingDates`，返回标记 `daily_bars_served_from_mariadb_incremental`。库为空、日历不可用或补齐失败时自动回退到原全量路径，行为向后兼容。

## 2026-12-09 Researchflow 日线预准备接线（待验证）

- Data Module 通过 `GetDailyBarsV2` 暴露 Data-owned Application Port，Root/Quant 只调用该窄接口。
- 当前视图请求不带 PIT cutoff，委托既有 Reader/DataService，复用缓存、MariaDB 增量缺口检查和 Data Provider fallback；PIT Stage 仍走历史版本读取，不由该预准备入口替代。
- 本组代码尚未完成 gofmt、Go Test、Race、Vet、CI 和真实 Run 验收；不能把接口接线视为 DATA-011 真实消费已完成。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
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
