# Freshness SLA 与评估契约

更新时间：2026-11-30

Freshness 表示数据相对于其源端更新时间和业务更新节奏是否及时。它与 QualityStatus 独立，不因 Freshness 结果自动升级或降级数据质量。

## 1. 状态语义

| Freshness 状态 | 含义 |
|---|---|
| `fresh` | 存在可信源端时间，且在该数据域 SLA/更新规则范围内 |
| `stale` | 当前处于应更新阶段，但源端时间超出该数据域允许范围 |
| `unknown` | 缺少可信源端时间、时间语义、评估时点或必要市场上下文 |
| `not_applicable` | 非更新阶段、非交易日或已确认停牌，当前不适用实时 SLA |

QualityStatus 仍独立使用 `valid/degraded/stale/invalid/unknown`。请求状态 `loading/empty/error` 不是数据质量或 Freshness 状态。

## 2. 计算边界

核心纯函数位于 `internal/marketdata/freshness`：

- `Policy` 定义数据域 SLA、更新阶段、交易日历要求和停牌策略。
- `Evidence` 提供源端数据时间及其语义。
- `Context` 由调用方显式提供评估时点、市场阶段、交易日历和证券交易状态。
- `Evaluate` 不执行 I/O、不读取系统时钟、不访问 Provider/缓存/数据库；相同输入产生相同结果。

Evaluator 不自行查询行情、交易日历或证券状态，也不推断缺失证据。

## 3. 时间证据规则

1. `provider_time` / `quote_time` 只有在 Provider 契约明确其语义后才可用于对应 Freshness 策略。
2. `fetched_at`、`normalized_at` 和 `system_observed_at` 是本服务时间，不能替代 Provider 源端时间。
3. 只有业务日期、报告日期或自然日而没有精确时刻时，不得推导盘中源端更新时间。
4. 源端时间缺失、语义缺失、位于未来或市场上下文不足时，返回 `unknown`，不补造时间。
5. 历史/静态数据、财务、公告和日 K 必须使用各自业务周期与 PIT 语义，不直接套用实时行情的秒级 SLA。

## 4. 市场上下文

- 午休、收盘后、非交易日不按盘中实时 SLA 简单判 stale。
- 确认停牌时，实时行情可为 `not_applicable`；证券状态未知时不能假设正常交易。
- 交易日历缺失或覆盖不完整时，要求日历的策略返回 `unknown`。
- 集合竞价、连续交易和收盘竞价等更新阶段由 Policy 显式声明。

## 5. Provider Probe 集成

Freshness 已接入统一 Provider Probe 的 `freshness` 检查维度，不另建诊断接口。Probe 的逐项结果必须保留 Freshness 状态、原因、数据域、SLA 和市场阶段等证据。

Probe 跳过、Provider 未配置、权限拒绝、网络失败和真实源端时间缺失应分别表达；Workflow 成功不代表每个 Provider 或数据域均 Fresh。

## 6. 当前策略边界

- Quote、Index 和 Market Breadth 可以使用明确的源端行情时间证据。
- Sector、Fund Flow 等模型若只有报告日期/业务日期而无可信精确源端更新时间，Freshness 保持 `unknown`，不得用采集时间代替。
- 日 K 按最近完成交易日、源端发布时间和观察版本判断，不使用实时 Quote 的短 SLA。
- 财务与公告必须结合 `available_at` 和 `system_observed_at`；缺少首次可用时间时，不得声称严格 PIT 已通过。

## 7. 测试要求

固定时间输入覆盖 SLA 内外、源端时间缺失、采集时间不可替代源端时间、未来时间、交易日历缺失、非交易日、午休、停牌和证券状态未知。Probe 集成测试验证状态与原因映射。真实 Provider Freshness 需另有真实响应和目标环境证据。
