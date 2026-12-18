# Researchflow 生产 Stage 注册与验收准入

更新时间：2026-11-30  
代码核验分支：`repair_all`  
代码核验基线：`45ae1f3d8791c5c6254d8c67ad29ed657ca9ba4b`

## 1. 注册前置条件

一个 Stage 只有同时满足以下条件才允许进入生产 Template/Registry：
1. 有真实调用方和明确研究场景。
2. Provider/Adapter 已实现并由正确模块 Owner 维护。
3. 输入参数 Schema 和输出 Payload/QualitySummary Schema 已冻结并有 Golden。
4. Output Registry 精确绑定 StageCode、OutputType、SchemaVersion；禁止 fallback。
5. 定义质量状态、失败原因、重试条件和不可比较条件。
6. 资源授权在 Owner Facade 读取时复核。
7. 有可追溯的来源、快照、版本和时间语义。
8. 有 MariaDB Runtime 和适用的真实 Provider/模型验收证据。

## 2. 诊断判定

| 状态 | 判定 |
|---|---|
| pass | 真实输入、授权、Schema、来源与质量规则全部满足 |
| degraded | 结果可用但存在已声明且允许的质量限制；必须保留限制和原因 |
| fail | 必需数据缺失、授权失败、Schema/身份不符、已注册且适用的 Run 级硬风险门禁执行失败或执行失败 |
| not_comparable | 缺少基准、版本、来源或真实数据，无法进行有效比较；不得按 pass 处理 |

skipped 仅表示适用性规则判定不执行，不代表 Provider 可用，也不属于上述诊断通过态。

## 3. 当前注册边界

当前已进入生产组合装配的 Stage：

| 领域 | Stage | 生产边界 |
|---|---|---|
| News | Search Candidates | 正式 Provider/参数/输出契约；候选不自动入库 |
| News | Feed Collection | 真实来源配置驱动的采集与正式入库 |
| Quant | SMA20 | 已授权 Close Series Snapshot 输入 |
| Quant | Factor | 首批 Close-only Decimal Factor 输入与结果 |
| Quant | Trend | 版本化趋势结果 |
| Quant | Risk | Quant RiskDecision；不把业务拒绝等同于 Run 执行失败 |

以上不表示目标部署环境的真实 Provider、完整 PIT 和全量研究能力均已验收。新 Stage 仍必须满足本文件第 1 节全部准入条件，不得因已有 Stage 装配而放宽门禁。

- HardRiskGateRegistry 只登记真正的硬风险 Gate；必须 required 且所有异常传播策略 fail closed。
- Output Registry 的 Validator 必须对应精确冻结 Schema，不允许 unknown discriminator fallback。
- Provider Payload/QualitySummary 不等于独立 Platform Diagnostic Record；DiagnosticRefs 无独立记录时允许为空。

### News Search Payload Validator 一致性

当前 `internal/news/stage/search_candidates_validation.go::ValidatePayloadJSON` 除校验 `missing_fields` 值域外，也显式拒绝重复值；与 Schema 中 `uniqueItems: true` 的约束一致。此前“Validator 未检查重复值”的差异已不再是当前阻塞，不应继续作为未解决问题引用。
## 4. 生产验收记录最小字段

任务编号、分支 HEAD SHA、Provider/模型版本、真实数据来源、输入快照/PIT、Schema/Golden 版本、执行 Run/Stage/Attempt 引用、诊断四态、失败/降级原因、MariaDB 证据、Actions Run 和明确未覆盖范围。
