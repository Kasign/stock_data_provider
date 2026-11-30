# 06-联调收尾

本目录是 `repair_all` 阶段跨模块 Review、修复和集成验收的唯一任务入口。

## 权威文件

- [RepairAll 跨模块修复计划与进度](./RepairAll跨模块修复计划与进度.md)：唯一跨模块当前主控，维护总体状态、优先级、执行顺序和端到端验收。
- [Data 模块卡点](./Data模块卡点.md)
- [News 模块卡点](./News模块卡点.md)
- [Quant 模块卡点](./Quant模块卡点.md)
- [Research 模块卡点](./Research模块卡点.md)
- [Researchflow 模块卡点](./Researchflow模块卡点.md)
- [LLM 模块卡点](./LLM模块卡点.md)
- [Platform 模块卡点](./Platform模块卡点.md)
- [Server 模块卡点](./Server模块卡点.md)
- [Notification 模块卡点](./Notification模块卡点.md)
- [旧 Analysis 退役执行清单](./旧Analysis退役执行清单.md)：只维护旧 Analysis 退役事项及退出条件。
- [WebUI 旧 Analysis 到 Researchflow 迁移盘点](./WebUI旧Analysis到Researchflow迁移盘点.md)：维护迁移能力映射和退役证据。

## 文档职责

1. 本目录主控只维护跨模块任务状态、优先级、执行顺序、关键阻塞和端到端验收。
2. 模块卡点只维护对应模块的问题、代码证据、依赖、责任和解锁条件；不得另立跨模块总计划。
3. 模块任务范围和完成条件以对应模块《模块总任务规划和进度.md》为准；模块当前实现状态、当前任务和阻塞以对应《当前任务状态和进度.md》为准。
4. 契约定义、Schema、Golden 不在本目录复制，以 `doc/contract/` 和模块契约为准。
5. 仍有审计价值的任务过程与验收证据归入责任模块任务历史；本目录不维护重复的历史主控副本。
6. WebUI 不单设联调卡点；跨模块 WebUI 验收统一进入主控计划。

## 执行与验收规则

- 每轮开始先核对 `repair_all` 当前 HEAD；不得沿用过期 SHA。
- 先核对真实调用链和代码，再更新任务状态；不得仅根据旧卡点继续开发。
- 区分代码已实现、已装配、自动化验证通过、真实依赖验证通过、生产部署验收通过。
- CI 结果必须绑定精确 SHA；旧 SHA 的成功记录不得描述为当前 HEAD 通过。
- 完成或解除卡点时，同步更新本主控和责任模块卡点，避免状态分叉。
- 不修改其他分支；中文 Conventional Commit；遵守仓库根目录 `AGENTS.md`。
- 文档治理遵守[全项目文档治理规范](../../文档治理规范.md)。

## 端到端目标

以 WebUI 发起一次真实 A 股研究 Run 为主线，核验任务创建、Server 调度、Data/News 输入、Quant 计算、Research/Researchflow 编排、LLM 分析、风险决策、结果与证据持久化、WebUI 回读展示，以及启用时的 Notification 投递。任何环节缺少真实消费者、数据或部署证据时，必须明确标记未完成。
