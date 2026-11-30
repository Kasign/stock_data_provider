# Provider 与数据域能力边界

更新时间：2026-11-30  
代码核验基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`

本文描述当前 Data 模块的 Provider 装配和数据域边界。Provider 的真实权限、网络可用性、数据质量和覆盖率不由静态能力声明推断；真实运行证据以 Provider Runtime Acceptance Log 和当前任务状态为准。

## 1. 代码结构与职责

| 代码位置 | 职责 |
|---|---|
| `internal/marketdata/provider/**` | Provider 协议、原始响应解析和能力 Adapter |
| `internal/marketdata/service/**` | 数据查询、Provider 选择、质量门禁、Probe 和数据域服务 |
| `internal/marketdata/validation/**` | 字段和数据域校验 |
| `internal/marketdata/freshness/**` | 基于可信源端时间和市场上下文的 Freshness 评估 |
| `internal/marketdata/repository/**` | Data 自有持久化、Snapshot、PIT 和 Migration 定义 |
| `internal/marketdata/bootstrap/**` | Data Module 构造、配置、依赖注入和 Handler |
| `configs/marketdata/providers.json` | Provider 默认优先级与能力配置；部署环境可按规则覆盖 |

## 2. Provider 能力的五层判断

| 层次 | 需要确认的事实 |
|---|---|
| 接口 | Provider 是否实现对应 Capability Interface |
| 实现 | Adapter 是否有真实请求、原始字段映射和错误处理 |
| 配置 | 默认优先级、enabled 和能力开关是否启用 |
| 注册 | Bootstrap 是否将能力注入目标 Service |
| 真实验收 | 精确 SHA、请求样本、权限、字段质量、时间语义和运行环境证据 |

任何一层都不能替代其他层。代码有实现不代表配置启用；配置启用不代表权限有效；请求成功不代表字段质量通过。

## 3. Data 与 Root Server 边界

- Data 与 Root Server 位于同一 Go Module、同一进程；Server 是唯一外部 HTTP 入口和组合根。
- Server 构造 Data Module，注入共享 MariaDB/Redis、受控 HTTP/TCP Egress，并注册 Data Handler。
- Data 拥有 Provider、标准化、质量、PIT、Freshness、Repository、Migration 定义和 Application Port。
- 不保留独立 Data HTTP 服务、Data API Key、Remote HTTP Adapter、双 upstream 或回滚兼容实现。
- 浏览器只访问 Root Server；Owner Session/Owner Bearer 的路由认证由 Server/Platform 处理，Data Application 仍独立执行资源级授权。

## 4. 质量与时间边界

- Provider 优先级不代表质量优先级；候选结果必须通过对应能力的契约和质量门禁。
- `invalid` 或契约失败的结果不得成为候选；unknown/degraded/stale 按数据域规则处理。
- QualityStatus 与 Freshness 独立；缺少可信源端时间、时间语义或市场上下文时 Freshness 保持 unknown/not_applicable。
- `fetched_at`、`normalized_at`、`system_observed_at` 不得替代 ProviderTime 或 available_at。
- 历史读取必须遵守业务可用时间与系统观察时间；实时回源不能冒充历史版本。

## 5. 真实运行证据

- Provider 真实请求、字段样本、权限/限流和错误分类见 [Provider Runtime Acceptance Log](../provider-migration/DATA_SOURCE_RUNTIME_ACCEPTANCE_LOG.md)。
- 当前代码阻塞、未完成事项和下一步见 [Data 当前任务状态](../当前任务状态和进度.md)。
- 代码声明、默认配置和真实运行结果必须分开报告；旧 SHA 的通过记录不自动证明当前代码基线通过。
