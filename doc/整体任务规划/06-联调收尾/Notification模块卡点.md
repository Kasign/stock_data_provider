# Notification 模块卡点

- 最后核验：2026-12-04
- 当前分支：`repair_all`
- 当前代码状态：[Notification 当前任务状态](../../notification/当前任务状态和进度.md)
- 稳定架构边界：[Server 与 Notification 依赖](../../notification/依赖/02-Server投递Worker与身份目录依赖.md)
- 配置接口：[Notification 配置管理 HTTP 接口](../../notification/07-配置管理HTTP接口.md)

## 当前判断

Notification 核心生产代码链已接入 Root Server：生产者 Outbox Relay、Inbox、Fanout、Delivery、Lease Recovery、Unknown Reconciliation、WeCom Adapter、模板加载、Owner 配置入口和 Worker Lifecycle 均已具备实现。

不再把 Recipient Directory、Subscription 列表、通用模板管理、Filters 匹配器或更多渠道作为当前阻塞。

## 真实剩余卡点

| 优先级 | 卡点 | 责任方 | 完成条件 |
|---|---|---|---|
| P1 | 部署环境没有完成 ChannelConfig/Subscription 实际配置 | 部署 / Owner | 通过 Owner Session 创建启用的 WeCom ChannelConfig 和 Subscription；SecretRef 指向部署环境的 `NOTIFICATION_WECOM_PRIMARY` |
| P1 | 完整生产投递链路尚未验收 | Server / Notification / 部署 | 真实业务事件从 Outbox 经 Inbox、Fanout、Delivery 到达目标企业微信群；核对 MariaDB Delivery/Attempt 状态 |
| P1 | Worker 重启与租约恢复尚未在目标环境验收 | Server / 部署 | 停止/重启 Worker 后过期租约恢复，未确认结果不被误判为成功或盲目重发 |
| P2 | WeCom 不支持可靠 Lookup/幂等 | 渠道能力边界 | 保留 Unknown 语义；无外部证据时不伪造送达结论 |

## 已完成的代码和自动化验收

- Notification Bootstrap 内部组合 Fanout、Delivery、Lease Recovery、Unknown Reconciliation。
- Server 非 API 角色注册 Worker Lifecycle；HTTP 出口限制到 `qyapi.weixin.qq.com:443`，禁止重定向和自动重试。
- SecretRef 采用 `env://ENV_KEY`，由 Platform Secret Resolver 解析。
- Fanout 创建 Plan 和初始 Delivery 使用同一 MariaDB 事务。
- Owner Session 管理 API 支持渠道读取/发布版本、Subscription 创建/按 ID 查询/追加版本。
- Required Checks、Go Test Suite 和 Notification MariaDB lifecycle integration 在已验收基线上通过；最新提交的 CI 状态以模块当前任务文档为准。
- 旧 WeCom Live Smoke 曾由用户确认收到消息，但仅证明 Adapter 直连能力，不代表完整生产 Delivery 链路。

## 不再作为卡点的事项

- Recipient Directory / Recipient Resolver / TargetRef：不建设。
- Subscription 列表 API：个人 MVP 不需要。
- 通用模板 CRUD：当前三个内置模板足以验收。
- 非空 Filters：暂不支持，必须 fail closed。
- 更多渠道 Adapter：先完成 WeCom 生产验收。

## 执行要求

真实生产验收必须使用部署环境中的实际 MariaDB、Owner Session、Worker 和受控企业微信群。不得以 Fake Adapter、单测、Webhook Live Smoke 或 Outbox→Inbox Relay 单独通过替代完整链路证据。
