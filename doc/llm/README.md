# LLM 模块文档索引
执行分支和修改纪律以仓库根目录 `AGENTS.md` 为准；本 README 不定义模块分支策略。


## 唯一任务入口

- [模块总任务规划和进度](./模块总任务规划和进度.md)：模块目标、职责、任务范围和完成条件。
- [当前任务状态和进度](./当前任务状态和进度.md)：当前实现状态、代码核验基线、阻塞和下一步。
- [任务历史](./任务历史/01-LLM-001至008历史执行记录.md)：协议调查、Adapter、Fixture 和历史验收证据。

## 架构

- [模型适配与工具边界](./架构/01-模型适配与工具边界.md)。
- [Provider Port 与 DTO 字段契约](./架构/02-ProviderPort与DTO字段契约.md)。
- [Adapter 与 Platform 接入边界](./架构/03-Adapter与Platform接入边界.md)。

## 依赖

- [Platform 公共能力依赖](./依赖/01-Platform公共能力依赖.md)。
- [Server 生产装配依赖](./依赖/02-Server生产装配依赖.md)。
- [Researchflow 消费者依赖](./依赖/03-Researchflow消费者依赖.md)。

## 机器契约

- `schema/`：版本化机器契约 Schema；当前 ProviderConfig 契约为 [2.0.0](./schema/provider-config-2.0.0.schema.json)，不再定义 Provider 本地请求超时；1.0.0 Schema 仅保留历史记录，当前配置严格拒绝旧字段。

## 历史协议调查与 Fixture 记录

- [Gateway 协议盘点（2026-11-05 历史静态调查）](./说明/01-Gateway协议盘点.md)：保留 Gateway 源码与协议行为的调查依据，不代表当前模型能力已验证。
- [JSON 与 SSE 契约 Fixture 清单（2026-11-05～11-06 历史记录）](./说明/02-JSON与SSE契约Fixture清单.md)：保留早期 Fixture 设计与分阶段实现证据；当前测试状态以模块当前状态为准。

## 维护规则

1. 总规划定义任务范围、依赖和完成条件；当前状态文件是实现状态唯一权威来源。
2. 历史文档保留当时提交、测试和验收证据，不代表当前能力。
3. 架构文档描述稳定职责；协议说明和 Fixture 清单不得将 Mock 结果写成真实 Gateway 验收。
4. Platform 公共能力和 Server 生产装配由对应模块维护，LLM 只记录依赖与消费方式。
