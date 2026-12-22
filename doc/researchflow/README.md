# Researchflow 模块文档索引
执行分支和修改纪律以仓库根目录 `AGENTS.md` 为准；本 README 不定义模块分支策略。


- [分析记录持久化与模块交互协议统一方案](../整体任务规划/06-联调收尾/分析记录持久化与模块交互协议统一方案.md)：跨浏览器历史、策略版本、问股会话及模块调用边界的统一实施基线。
## 唯一任务入口

- [模块总任务规划和进度](./模块总任务规划和进度.md)：模块目标、职责、任务范围和完成条件
- [当前任务状态和进度](./当前任务状态和进度.md)：当前实现状态、代码核验基线、阻塞和下一步的唯一入口
- [任务历史](./任务历史/)：按 FLOW 编号记录已完成任务及其验收证据

## 任务历史

- [FLOW-001 Run/Stage/Attempt 与公开契约](./任务历史/01-FLOW-001-公开契约.md)
- [FLOW-002 Workflow Template/Registry](./任务历史/02-FLOW-002-Template与Registry.md)
- [FLOW-003 状态机/Deadline/Cancel](./任务历史/03-FLOW-003-状态机与Deadline.md)
- [FLOW-004 Scheduler/Worker/Lease/Output](./任务历史/04-FLOW-004-Worker与StageOutput.md)
- [FLOW-005 Context Assembly/Tool Policy](./任务历史/05-FLOW-005-ContextAssembly.md)
- [FLOW-006 Result Composer/Validator](./任务历史/06-FLOW-006-ResultValidation.md)
- [FLOW-007 Storage/Outbox](./任务历史/07-FLOW-007-Storage与Outbox.md)
- [FLOW-008 Diagnostics](./任务历史/08-FLOW-008-Diagnostics.md)
- [FLOW-009 Application Facade](./任务历史/09-FLOW-009-ApplicationFacade.md)
- [FLOW-010 Legacy Flow 迁移](./任务历史/10-FLOW-010-Legacy迁移.md)

## 依赖

- [模块依赖关系](./依赖/01-模块依赖关系.md)
- [Application Port 接入契约](./依赖/02-ApplicationPort接入契约.md)
- [生产 Stage 注册与验收准入](./依赖/03-生产Stage注册与验收.md)

## 设计与契约

- [研究流程与状态机设计](./01-研究流程与状态机设计.md)
- [FLOW-005 Context Assembly](./05-FLOW-005上下文装配实施说明.md)
- [FLOW-006 Result Validation](./06-FLOW-006结果综合与校验实施说明.md)
- [Stage Provider Envelope 与 Output Registry](./07-Stage-Provider-Envelope与Output-Registry实施记录.md)
- [Stage Output 不可变资源与 Worker 原子提交](./08-Stage-Output不可变资源与Worker原子提交设计.md)
- [完整报告生产闭环设计与实施计划 v2](./09-完整报告Projector接线设计.md)：P1-01～P1-11 的现行设计与实施阶段（LLM 可选、两层结论归 Research、结论→证据单向、降级报告、News+Quant 同 Run）。
- `schema/`、`golden/`：机器契约和固定样例。

## 历史决策与实现记录

- [CONTRACT-006/007 最终决议（2026-11-06 历史决策）](./03-CONTRACT-006与007最终决议.md)：保留状态机、竞态、deadline 和 Outbox 的原始决策；实现状态不再以本文为准。
- [Application Port 与运行时契约补充（历史实现记录）](./04-ApplicationPort与运行时契约落地补充.md)：保留各 FLOW 阶段的实施证据；当前完成度以模块当前状态为准。

## 维护规则

1. 总体任务只在模块总规划维护；当前执行状态只在当前任务文件维护。
2. 历史任务按 FLOW 编号归档；历史记录只提供当时的实施与验收证据，不代表当前状态。
3. 项目级契约编号、状态和冻结范围只以 `doc/contract/PLAT-002-项目级契约冻结登记簿.md` 为准；跨模块语义决策只以 `doc/contract/decisions/` 为准。`doc/整体任务规划/` 不再维护第二份契约状态或定义。
4. Server 生产装配以当前 Server/Integration 代码和精确 SHA 验收证据为准。
5. 不创建没有真实 Provider、Schema 和消费者的占位 Stage。
