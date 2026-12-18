# Research 模块卡点

- 最后核验：2026-11-30
- 代码基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 模块当前状态：[Research 当前任务状态](../../research/当前任务状态和进度.md)
- 模块任务范围：[Research 模块总规划](../../research/模块总任务规划和进度.md)

## 已形成的代码能力

Research 已具备 Context、Evidence、Event、Claim、Hypothesis、Scenario 等领域模型，以及 Repository、授权和部分 Diagnostics 能力。Research 不独立对外暴露 HTTP API。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | Server/Researchflow 真实 Context 消费链尚未完成 | Server / Research / Researchflow | Server 注入可信 CallerRef/Purpose，Research Owner Authorizer 执行资源级授权 |
| P1 | Context.SystemAsOf 必须与 Run.SystemAsOf 精确对齐 | Research / Researchflow | 同一 Run 的创建、读取和下游消费保留一致 PIT 时点及来源引用 |
| P1 | News Evidence 的 available_at、授权和内容版本证据仍需闭环 | News / Research | 真实来源语义、授权决策、内容版本和 PIT 读取可复核 |
| P2 | Security/Industry 稳定实体引用依赖 Data 主数据契约 | Data / Research | Data 提供稳定身份、来源和版本语义后再接入 |
| P2 | 新闻结论与报告结论两个规则接口尚未实现，结论归属需从 Researchflow 收回 Research | Research / Researchflow | **P1-02 已完成**：`BuildNewsConclusion`（落 Claim）、`BuildReportConclusion`（纯规则）、`PITMode` 与降级 PIT 校验已实现并通过模块测试；待 P1-04 Projector 接入 |

## 规则

- Research 不直接访问 News 内部 Repository/SQL。
- Research 不重算 Quant 指标，不拥有 Researchflow 状态机。
- 未验证来源时间和授权的内容不得提升为可信 PIT Evidence。
- 领域模型/Repository 存在不等于生产 Run 已消费。

## 证据入口

- [Research 领域模型与证据体系](../../research/架构/01-研究领域模型与证据体系.md)
- [Context 与 Evidence 字段语义及授权链](../../research/说明/01-Context与Evidence字段语义及授权链.md)
- [Research 任务历史](../../research/任务历史/各个子任务完成状态.md)
