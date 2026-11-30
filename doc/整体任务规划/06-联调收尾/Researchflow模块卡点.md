# Researchflow 模块卡点

- 最后核验：2026-11-30
- 代码基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 模块当前状态：[Researchflow 当前任务状态](../../researchflow/当前任务状态和进度.md)
- 模块任务范围：[Researchflow 模块总规划](../../researchflow/模块总任务规划和进度.md)

## 已形成的代码能力

Researchflow 已具备 Run/Stage/Attempt 状态机、Worker、Scheduler、Lease/Fencing、Retry/Cancel/Deadline/Recovery、Stage Output Registry、News/Quant Stage 装配。Server 注册对外 HTTP API；Researchflow 不直接暴露 HTTP 服务。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 完整报告型 RunResult 尚未由生产 Finalizer 自动生成 | Researchflow / Server / Web | 定义 Template 输出类型；complete-report 必须绑定 Projector 并在注册/启动时校验 |
| P1 | Research Context 的可信授权和 PIT 消费未闭环 | Research / Researchflow / Server | CallerRef/Purpose 来自可信身份；Context.SystemAsOf 与 Run.SystemAsOf 一致 |
| P1 | RiskDecision 唯一来源投影已实现，但仍残留独立 RiskDecision 兼容入参 | Researchflow / Quant | 删除 `ResultCompositionInput.RiskDecision` 和对应测试；RunResult 校验委托 Quant `Decision.Validate`；仅允许 Quant risk Envelope 作为唯一来源 |
| P1 | Worker 状态迁移、Storage CAS、Attempt fencing 和终态提交仍需持续审查 | Researchflow / Platform | 对关键竞争路径执行 MariaDB 并发/恢复测试，不修改已验证原子边界 |
| P2 | 真实 LLM 生产消费者尚未形成 | LLM / Researchflow / Server | 真实 Provider、Gateway 版本/能力证据和 Run Stage 调用链通过 |
| P2 | 完整真实 Run E2E 未完成 | 全模块 | Data/News 输入、Quant/Research 消费、Result 持久化、WebUI 回读在目标环境验证 |

## 不可突破的规则

- Run 成功、RiskDecision allow 和完整报告生成是不同语义。
- 没有 Projector 时不得伪造完整报告。
- 不创建无真实 Provider/Schema/消费者的占位 Stage。
- Run 的 system_as_of 不得被下游刷新。

## 证据入口

- [Researchflow 模块设计](../../researchflow/01-研究流程与状态机设计.md)
- [FLOW-005 Context Assembly](../../researchflow/05-FLOW-005上下文装配实施说明.md)
- [FLOW-006 Result Validation](../../researchflow/06-FLOW-006结果综合与校验实施说明.md)
- [Researchflow 任务历史](../../researchflow/任务历史/)
- [Server Researchflow HTTP API 契约](../../server/contracts/SRV-CTR-001-researchflow-http-api.md)
