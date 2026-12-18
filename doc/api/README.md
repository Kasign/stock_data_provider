# Data 模块文档索引
执行分支和修改纪律以仓库根目录 `AGENTS.md` 为准；本 README 不定义模块分支策略。

本目录维护 Market Data 的任务范围、当前状态、数据质量规则、Provider 证据和迁移记录。Data 与 Root Server 同进程运行；Server 是唯一对外 HTTP 入口。

## 任务入口

- [模块总任务规划和进度](./模块总任务规划和进度.md)：Data 职责、任务范围和完成条件。
- [当前任务状态和进度](./当前任务状态和进度.md)：当前实现状态、核验基线、阻塞和下一步的唯一权威来源。
- [任务历史](./任务历史/各个子任务完成状态.md)：历史任务、提交、测试、真实样本和验收证据。
- [跨模块依赖与责任边界](./依赖/01-跨模块依赖与责任边界.md)。

## 架构与质量规则

- [Provider 与数据域能力边界](./架构/01-Provider与数据域能力边界.md)：当前代码结构与运行证据边界。
- [数据质量与诊断架构索引](./架构/02-数据质量与诊断架构索引.md)。
- [Freshness SLA 与评估契约](./quality/Freshness%20SLA与评估契约.md)。
- [Provider Fallback 质量选择规则](./quality/Provider%20fallback质量选择规则.md)：跨 Provider 候选比较和回退语义。
- [数据质量与状态契约](./contracts/数据质量与状态契约.md)：缺失值、质量状态、时间和 PIT 规则。
- [数据 HTTP API 清单](./contracts/数据层API清单.md)：仅作路由索引；机器接口定义以模块 OpenAPI 为准。

## 真实数据与工程迁移证据

- [Provider 真实环境验收证据账本（截至 2026-11-12）](./provider-migration/DATA_SOURCE_RUNTIME_ACCEPTANCE_LOG.md)。
- [阶段五统一验收计划](./acceptance/国内A股数据层阶段五统一验收计划.md)。
- [Market Data 模块化单体迁移历史记录（截至 2026-11-19）](./migration/MarketData模块化单体迁移计划与进度.md)。

## 维护规则

1. 模块总规划只定义任务范围和完成条件；当前状态文件是实现状态唯一入口。
2. 数据字段和质量规则只维护在对应契约/质量文档；OpenAPI 和 Schema 是机器接口权威。
3. Provider 真实数据验收、MariaDB 集成、Go 测试和部署验收分别记录，不相互替代。
4. 旧 Data 独立服务、Data API Key 和旧 Analysis 业务链不作为当前架构或兼容目标。
5. 历史记录只作为记录时点的证据，不复用旧 SHA/CI 结论判断当前状态。
