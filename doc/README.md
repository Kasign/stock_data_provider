# 项目文档索引

本文件是全仓文档的唯一总入口。文档职责、权威来源和更新要求见[文档治理规范](./文档治理规范.md)。

## 项目级文档

- [项目目标与总体架构](./整体任务规划/01-项目总览/整体任务规划总览.md)：项目范围、模块职责、稳定架构和总体路线。
- [整体任务规划索引](./整体任务规划/README.md)：项目级规划文档阅读顺序。
- [跨模块联调主控](./整体任务规划/06-联调收尾/README.md)：当前 `repair_all` 阶段的唯一跨模块任务入口。
- [项目级契约登记簿](./contract/PLAT-002-项目级契约冻结登记簿.md)：CTR 编号、状态、冻结范围和重新进入条件的唯一权威来源。
- [项目级契约决策记录](./contract/decisions/项目级契约决策记录.md)：当前有效跨模块决策。
- [开发部署说明](./开发部署说明.md)：仓库开发、部署和运行说明。
- [WebUI 与数据层接口协作清单](./接口规范/WebUI与数据层接口协作清单.md)：Web 与数据 API 的接口协作资料。

## 模块文档

| 模块 | 文档入口 | 代码范围 |
|---|---|---|
| Platform | [Platform 文档](./platform/README.md) | `internal/platform/**` |
| Server | [Server 文档](./server/README.md) | `internal/server/**` |
| Data / Market Data | [Data 文档](./api/README.md) | `internal/marketdata/**` |
| News | [News 文档](./news/README.md) | `internal/news/**` |
| Quant | [Quant 文档](./quant/README.md) | `internal/quant/**` |
| Research | [Research 文档](./research/README.md) | `internal/research/**` |
| Researchflow | [Researchflow 文档](./researchflow/README.md) | `internal/researchflow/**` |
| LLM | [LLM 文档](./llm/README.md) | `internal/llm/**` |
| Notification | [Notification 文档](./notification/README.md) | `internal/notification/**` |
| WebUI | [Web 文档](./web/README.md) | `web/**` |

## 阅读规则

1. 了解项目时，先读项目总览，再读相关模块 README。
2. 开始跨模块任务时，先读联调主控，再读责任模块卡点和模块当前状态。
3. 开始模块内部任务时，读模块总规划和当前状态；不要从任务历史恢复当前状态。
4. 修改跨模块契约前，先读 PLAT-002 登记簿和项目级决策记录。
5. 历史任务、旧 SHA 和旧 CI 结果只作为当时证据，不代表当前代码状态。

**当前状态不要从多个 README 拼接。** 项目级跨模块状态以联调主控为准；模块当前状态以各模块《当前任务状态和进度.md》为准；任务范围和完成条件以模块总规划为准；契约状态以 PLAT-002 为准。
