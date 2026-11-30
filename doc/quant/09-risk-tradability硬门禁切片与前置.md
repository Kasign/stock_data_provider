# Risk 可交易性规则：当前实现与 Run 级硬门禁边界

- 最后核验：2026-11-30
- 核验分支：`repair_all`
- 适用范围：Quant Risk Facade、Risk Stage、Data 授权事实快照
- 当前代码入口：
  - `internal/quant/risk/tradability.go`
  - `internal/quant/risk/catalog.go`
  - `internal/quant/application/create_risk.go`
  - `internal/quant/stage/risk.go`
  - `internal/server/bootstrap/quant_risk_stage.go`
  - `internal/server/bootstrap/quant_trading_facts_adapter.go`
  - `internal/server/bootstrap/quant_order_book_facts_adapter.go`
  - `internal/server/bootstrap/quant_limit_pool_facts_adapter.go`

本文只描述当前可交易性门禁实现和仍未完成的生产验收，不再引用已退役的旧 Analysis 代码作为现行实现依据。

## 1. 当前实现状态

<code>quant.risk</code> 已进入 Server/Researchflow 生产组合装配，包含：

- Quant Risk Application Service：读取授权事实、执行门禁、持久化 RiskDecision 和 Manifest。
- Risk Stage Adapter：先创建 Data 授权快照，再将快照引用交给 Quant Facade；Quant 不直接访问 Provider 或 Data Repository。
- Server 组合适配器：分别桥接交易状态、盘口和涨跌停池三类 Data 授权快照。
- Output Registry：注册 Risk Stage Output 与 Quality Summary 的 Schema/Validator。
- Workflow Template：注册 `quant.risk@1.0.0`，包含一个必需 Risk Stage。

因此，“Risk Stage 尚未装配”或“没有 Signal 所以 Risk 没有生产调用入口”已不是当前状态，不得继续作为卡点。

## 2. 三类授权事实与门禁输入

Risk 只消费 Data 创建并授权读取的事实快照：

| 事实类别 | Data 来源 | 门禁用途 | 关键限制 |
|---|---|---|---|
| 交易状态 | `security_trading_status_facts` | 风险警示、停牌等状态；同时保留退市和交易日事实 | 只接受授权快照；缺失事实不能视为正常 |
| 涨跌停状态 | `limit_pool` | 判断当日是否触及涨停/跌停 | 只有涨停池、跌停池均完整时，未出现在池中才可判定为 none |
| 可成交量 | `order_book` | 买盘五档挂单量之和 | 只使用真实盘口快照；盘口必须完整且通过时间绑定校验 |

三类事实各有独立 SnapshotRef、AuthorizationRef、Manifest 和 Payload。Server 适配器在转换前重新校验快照指纹、身份、Purpose 和 Payload 类型；Quant 再次校验消费 DTO，不能用调用方传入的数值替代事实。

## 3. 门禁判定规则

当前已发布规则集：

- 规则目录：`qnt-risk-catalog/1.0.0`
- 规则集：`qnt-risk-tradability/1.0.0`
- 规则编码：`tradability_unverified`
- 严重级别：`block`
- 必需规则：`true`

判定语义：

1. 三类门禁事实均可核验，且没有已知阻断事实，才可能得到 `pass`。
2. 事实缺失、涨跌停池不完整或证据不可用时，不能将未知解释为可交易，门禁不放行。
3. 已知风险警示、停牌、退市风险/退市整理、非交易日或触及涨跌停等阻断事实会阻止放行。
4. 规则执行失败、事实结构非法或证据引用无效时，结果不得被转换成 `pass`。
5. 规则集不接受评分、LLM 输出或调用方传入的 Status；决策状态由规则评估和聚合逻辑生成。

规则目录只发布有明确依据的规则。集中度、流动性阈值、波动率和行业暴露等尚无权威规则依据的项目保持 Pending，不由 Quant 自行猜测阈值。

## 4. PIT 与时间绑定

- Risk 决策的 `evaluated_at` 和 `system_as_of` 使用 Researchflow Run 的可信 `SystemAsOf`，不使用墙钟作为决策事实时点。
- 交易状态快照的 `SystemAsOf` 不得晚于评估时点，且证券、交易日必须与 Stage 参数一致。
- 盘口快照必须与证券和评估时点绑定；盘中要求观测时间距评估时点不超过 15 分钟，收盘后要求观测属于指定交易日且不早于当日收盘。
- 涨跌停池快照必须与证券、交易日一致，且快照发布时间不得晚于评估时点。
- 三类事实分别遵循各自时间契约，不要求不同数据类的 `SystemAsOf` 完全相等。

## 5. RiskDecision、Stage 与 Run 的不同语义

必须区分三个状态层次：

- **RiskDecision**：`pass/reject/unknown`，表示可交易性规则评估结论。
- **Risk Stage**：评估完成且成功持久化时，Stage 可以成功并携带 `pass` 或 `reject` 结果；`unknown` 或规则执行失败不能伪装成正常评估输出。
- **Researchflow Run**：由 Workflow 自身的 Stage 传播、终态和 Finalizer 规则决定，不等于 RiskDecision 是否放行。

当前 `quant.risk@1.0.0` 明确设置 `RequiresHardRiskGate=false`。这表示 RiskDecision 是研究结果中的硬规则判断，不会被绑定为 Researchflow Run 的终态硬门禁。不得仅凭 `severity=block` 推断它已经接入 Run 级 HardRiskGateRegistry。

当前模板对 Risk Stage 的拒绝结果采用“评估完成、结果为 reject”的语义；不能把业务拒绝误报成 Stage 执行故障，也不能把 Run 成功解释为允许交易。

## 6. 当前仍需完成的验收

代码接线存在不等于真实事实覆盖已经通过。后续验收应针对以下内容提供精确 SHA 和可复核证据：

1. 目标部署环境中交易状态、涨跌停池和盘口 Provider 的真实可用性、权限、覆盖和质量。
2. Data 三类授权快照的 MariaDB 持久化、授权拒绝、PIT 边界和并发读写集成验收。
3. 盘中盘口 15 分钟时效与收盘后交易日/收盘时点约束的真实样本验证。
4. Risk 的 pass、reject、unknown/失败路径及 Manifest、Payload、Quality Summary 的端到端一致性。
5. 规则目录发布、未发布规则拒绝加载和版本变更的审计证据。
6. Run 级 HardRiskGate 是否需要启用，应作为独立架构决议处理；不得通过修改当前 `RequiresHardRiskGate` 标志暗中改变 Run 终态语义。

## 7. 验收边界

- 单元测试证明规则聚合、事实映射和 DTO 校验的局部行为。
- Server Bootstrap/Stage 测试证明生产装配和调用链。
- MariaDB 集成证明持久化、授权和事务行为。
- 真实 Provider 与目标部署验收证明外部数据可用性及事实覆盖。
- 上述证据互不替代；未执行的验收保持 `not_run`，无可比真实样本保持 `not_comparable`。
