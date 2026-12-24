# 项目级契约入口

- 当前阶段：`L1_contracts_frozen`
- 当前状态：PLAT-002 总表 46 条记录，其中 45 项当前有效 CTR、1 项 `retired`。当前有效项状态：38 项 `frozen`、4 项 `deferred`、2 项 `not_applicable`、1 项 `freeze-ready`；`freeze-ready` 不等于 `frozen`。第 3 节是 4 项 deferred 的重新进入条件索引，不是第二份 CTR 总表。
- 冻结基线：`origin/integration @ b6dfc85ba214fe16268c8cba780641a8bfe15086`（固定 L1 契约定义审计时点，不是当前代码分支 HEAD）。
- 登记簿版本：`0.2.72-frozen`。

## 权威来源

| 内容 | 唯一权威来源 |
|---|---|
| 项目级 CTR 编号、状态、冻结范围、重新进入条件 | [PLAT-002 项目级契约冻结登记簿](./PLAT-002-项目级契约冻结登记簿.md) |
| 当前有效的项目级语义决策 | [项目级契约决策记录](./decisions/项目级契约决策记录.md) |
| GOV-CTR-001～004 公共规则 | [rules/](./rules/) |
| PLAT-CTR-001～007 Platform 公共技术契约 | [rules/](./rules/) |
| Root Server Researchflow Run API | [SRV-CTR-001](../server/contracts/SRV-CTR-001-researchflow-http-api.md) |
| Root Server Owner Session、CSRF、Origin/Host 与 Data 路由认证 | [SRV-CTR-002](../server/contracts/SRV-CTR-002-owner-session-http-api.md) |
| Server 模块内 Quant 策略管理 HTTP API | [SRV-CTR-003](../server/contracts/SRV-CTR-003-quant-strategy-owner-api.md) |
| Server 模块内 StockQA 会话/问股 HTTP API | [SRV-CTR-004](../server/contracts/SRV-CTR-004-stockqa-conversation-owner-api.md) |
| Data 资源级授权 | Data 专项授权契约及 PLAT-002 中对应 CTR |
| GOV-CTR-006 AuthorizationRef/PolicySnapshot | [GOV-CTR-006 权威说明](../整体任务规划/02-契约治理/GOV-CTR-006-AuthorizationRef机器契约与Golden.md) |
| 领域 DTO、Application Port、状态机、Schema、Golden | 对应生产模块专项文档和机器契约文件 |
| 契约版本和变更规则 | [契约版本与变更规则](./契约版本与变更记录.md) |

## 使用规则

1. 开发前先查登记簿，确认依赖 CTR 的当前状态和生产方。
2. `frozen` 项按其权威定义实现；实现差异不自动改变契约语义。
3. `deferred` 项不得作为已发布接口使用，只在登记簿重新进入条件满足后定点复核。
4. `not_applicable` 项属于模块内部约定，不纳入项目级跨模块契约。
5. 字段语义以对应生产方专项契约为准；项目级决策用于消除跨模块冲突。
6. L1 冻结不代表 L2 实现符合性或 L3 真实集成验收通过。

## 当前有效文件

- [项目级契约冻结登记簿](./PLAT-002-项目级契约冻结登记簿.md)。
- [当前有效决策](./decisions/项目级契约决策记录.md)。
- [公共规则](./rules/)。
- [Schema](./schema/)。
- [Golden 样例](./golden/)。
- [版本与变更规则](./契约版本与变更记录.md)。

本目录只维护当前有效契约定义、状态和变更规则，不维护重复任务矩阵或当前任务快照。
