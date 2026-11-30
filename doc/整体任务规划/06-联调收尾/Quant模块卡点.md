# Quant 模块卡点

- 最后核验：2026-11-30
- 代码基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 模块当前状态：[Quant 当前任务状态](../../quant/当前任务状态和进度.md)
- 模块任务范围：[Quant 模块总规划](../../quant/模块总任务规划和进度.md)

## 已形成的代码能力

SMA20、Factor、Trend、Risk Stage 已进入 Server/Researchflow 生产组合装配。SMA20 与首批 Close-only Factor 复用已授权 Close Series Snapshot。RiskDecision 是独立领域风险判断，不等于 Run 状态；当前 `quant.risk` 尚未注册为 `gate_type=hard_risk`，Run 级硬门禁执行仍未启用。未来启用时不得被评分、LLM 或 UI 覆盖。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | Risk 事实输入的交易状态、涨跌停、可交易量及其 PIT 证据仍需完整验证 | Data / Quant / Researchflow | 真实数据、精确 system_as_of、来源版本和授权读取链通过 |
| P1 | Risk 规则目录、版本绑定和生产加载/发布边界需核实 | Quant | 明确权威规则源、缺失规则的 fail-closed 行为和审计证据 |
| P1 | Risk Provider 请求失败仍需区分事实缺失与执行故障 | Data / Quant | 保留原始依赖故障；按 Risk 规则 fail-closed，不伪装为正常结果 |
| P1 | Trend 算法语义、输入对齐和结果解释需闭环 | Quant | 完成 Trend 专项决议及契约/Schema/Golden/生产消费者核验 |
| P2 | Indicator Registry、生产 Facade 和消费者接线需逐项确认 | Quant / Researchflow | 每个能力具备真实输入、强类型结果、Registry、Schema/Golden 和调用方 |
| P2 | 通用 OHLC Decimal 能力受 DATA-CTR-005/007 等 deferred 契约约束 | Data / Quant | 按 PLAT-002 重新进入条件定点复核；不把 Close-only 路径扩张为通用能力 |

## 不可突破的规则

- Risk Gate 的拒绝/阻断不得被分数、LLM、报告 Projector 或 UI 覆盖。
- Run succeeded 不代表 RiskDecision allow。
- 缺少可信交易事实时按规则 fail-closed，不使用猜测值补齐。
- 未注册的 Payload 不得进入结果 Envelope。

## 证据入口

- [Risk 硬门禁](../../quant/09-risk-tradability硬门禁切片与前置.md)
- [Risk 可交易性门禁当前实现与生产边界](../../quant/09-risk-tradability硬门禁切片与前置.md)
- [Price Limit 事实闭环](../../quant/12-price_limit事实闭环方案与前置核实.md)
- [事实快照 as-of 语义](../../quant/18-事实快照as-of读取语义影响分析.md)
- [项目级契约登记簿](../../contract/PLAT-002-项目级契约冻结登记簿.md)
