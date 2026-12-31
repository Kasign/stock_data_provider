# Server 文档索引
执行分支和修改纪律以仓库根目录 `AGENTS.md` 为准；本 README 不定义模块分支策略。


- [分析记录持久化与模块交互协议统一方案](../整体任务规划/06-联调收尾/分析记录持久化与模块交互协议统一方案.md)：跨浏览器历史、策略版本、问股会话及模块调用边界的统一实施基线。
## 唯一任务入口

- [模块总任务规划和进度](./模块总任务规划和进度.md)
- [当前任务状态和进度](./当前任务状态和进度.md)
- [任务历史](./任务历史/各个子任务完成状态.md)
- [依赖与跨模块准入](./依赖/README.md)

## 设计与契约

- [Researchflow Run HTTP API 契约（SRV-CTR-001）](./contracts/SRV-CTR-001-researchflow-http-api.md)
- [Researchflow OpenAPI](./openapi/researchflow.openapi.yaml)
- [Owner Session HTTP API 契约（SRV-CTR-002）](./contracts/SRV-CTR-002-owner-session-http-api.md)
- [Quant 策略 Owner API 契约（SRV-CTR-003）](./contracts/SRV-CTR-003-quant-strategy-owner-api.md) / [OpenAPI](./openapi/quant-strategy.openapi.yaml)
- [StockQA 会话与问股 Owner API 契约（SRV-CTR-004）](./contracts/SRV-CTR-004-stockqa-conversation-owner-api.md) / [OpenAPI](./openapi/stockqa.openapi.yaml)
- [Data Owner 策略管理 HTTP API 历史提案（已取代）](./contracts/Data-Owner策略管理HTTP接口提案.md)；[未登记 OpenAPI 草案](./openapi/data-owner-policy.openapi.yaml) 仅描述现有实现，不占用 SRV-CTR-003。
- [LLM 网关配置与真实验收手册](./LLM网关配置与真实验收手册.md)
- [历史架构、Bootstrap、Migration 与 Integration 决议](./任务历史/各个子任务完成状态.md)
- 项目级契约：doc/contract/ 与 doc/整体任务规划/。

## 维护规则

1. 模块总任务规划维护目标、职责、任务范围和完成条件；当前任务状态文档维护实现状态、代码核验基线、阻塞和下一步。
2. README 只做索引；历史规划与 Review 归入任务历史。
3. 跨模块依赖和准入条件统一登记在依赖目录，不在当前任务文档临时扩展任务。
4. Server 只负责组合装配，不实现领域规则或复制 Platform 原语。
5. 跨模块联调任务和进度以项目级 RepairAll 主控为准；历史分支说明不代表当前执行分支。
