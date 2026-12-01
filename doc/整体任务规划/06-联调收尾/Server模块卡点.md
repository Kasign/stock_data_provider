# Server 模块卡点

- 最后核验：2026-12-01
- 代码基线：`fc1e359150aa6bfdec95b461a253ff2bf0d3d072`
- 模块当前状态：[Server 当前任务状态](../../server/当前任务状态和进度.md)
- 模块任务范围：[Server 模块总规划](../../server/模块总任务规划和进度.md)

## 已形成的能力

Server 是 Root 进程入口、唯一 HTTP Router、Application Composition Root 和共享资源生命周期所有者。Data、News、Quant、Researchflow 等模块已进入 Root 组合；Researchflow HTTP API 由 Server 注册。

旧 Analysis 业务 API、Runner、Worker、任务队列和 WebUI 旧 API 调用已退役。保留的 `cmd/analysis-api` 是 Root Server 启动入口。

Server 组合根对领域模块内部包的直接依赖已全部清零（122 → 0）：各模块通过公开 Port/契约包（`app`/`publicdto`/`stageport`/`stagecontract`/`contract` 与模块 `bootstrap`）以 alias 转发暴露类型、常量、错误与配置 DTO，Server 只依赖公开面；7 份 Researchflow WorkflowTemplate 的装配与 fail-closed preflight 已迁入 `researchflow/bootstrap`，迁移前后经字节级等价验证。`scripts/check-module-deps.sh --strict` 已接入 required-checks 作为 CI 门禁，新增跨模块内部依赖会直接失败。详见[模块自包含与组合根依赖收敛计划](./模块自包含与组合根依赖收敛计划.md)。

## 当前卡点

- **P1 / API-001：Data Policy 两类事实策略接口未挂入 Root Router。** Handler 注册了 security-status-facts 与 order-book-facts 路由，但 Root 仅挂载 daily-bars-access-policy；需补 Router 集成测试并显式挂载 sibling 路由。证据见跨模块问题台账 API-001。

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 完整报告型 RunResult Projector 尚未生产装配 | Server / Researchflow | 完整报告 Template 明确 Projector，启动时校验并完成真实结果测试 |
| P1 | Research Context 授权与 PIT 时间一致性尚未形成真实 Run 闭环 | Server / Research / Researchflow | CallerRef/Purpose 从可信 Principal 生成，Context/Run system_as_of 对齐 |
| P1 | LLM Provider 尚无真实 Researchflow 生产调用 | Server / LLM / Researchflow | Researchflow Run Stage 实际调用已装配 Provider，并取得真实 Gateway 响应/能力证据 |
| P1 | Notification Delivery Worker 与 Recipient Directory 未完成生产装配 | Server / Notification | 完成领取、Fanout、发送、回执/Unknown 对账、Retry 和 Recovery |
| P2 | 目标部署环境迁移、备份恢复和真实 Provider 出站尚未验收 | Server / 部署 / Data | Migration enabled/disabled 演练、备份恢复、启动/关闭和真实网络探测通过 |
| P2 | WebUI→Server→Researchflow→领域模块→结果回读的真实 E2E 未完成 | 全模块 | 使用真实配置和数据完成端到端请求并保留可追溯证据 |

## 不可突破的规则

- Researchflow 不直接暴露 HTTP API；Server 是唯一外部入口。
- Server 不复制领域规则或绕过领域 Application Port。
- Run 成功不代表 RiskDecision 放行；LLM/评分不得覆盖 Risk Gate。
- 旧 Analysis 业务代码不恢复；部署清理按退役清单独立验收。

## 证据入口

- [Server 当前状态](../../server/当前任务状态和进度.md)
- [Researchflow HTTP API 契约](../../server/contracts/SRV-CTR-001-researchflow-http-api.md)
- [Owner Session HTTP API 契约](../../server/contracts/SRV-CTR-002-owner-session-http-api.md)
- [旧 Analysis 退役执行清单](./旧Analysis退役执行清单.md)

## 最新续审卡点（2026-12-01）

- ARCH-001/002/004/005 的当前源码证据已在跨模块问题台账 §10 和模块自包含计划第二轮续审记录。Server 不应继续保存 News/Quant 具体 Stage 清单、Adapter、Stage Output 解析和身份白名单。
- 后续 Server 侧职责限定为：提供共享基础设施与可信身份材料；调用 Researchflow/News/Quant 的模块能力装配入口；挂载 HTTP 路由；管理进程生命周期；执行跨模块用例编排和公开错误/DTO 投影。
- 不应将 Data→Quant Snapshot/Facts Adapter 机械搬进 Quant 或 Server：Data 负责事实读取与授权，Quant 负责计算和结果；Root 只负责连接两个稳定 Port。
- API-001 仍需先补 Root Router 回归测试并取得失败证据，再挂载交易状态事实与盘口事实策略路由。当前没有测试执行证据，未进入生产修复。