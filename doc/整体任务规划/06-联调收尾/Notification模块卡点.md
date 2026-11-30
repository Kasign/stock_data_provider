# Notification 模块卡点

- 最后核验：2026-11-30
- 代码基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 模块当前状态：[Notification 当前任务状态](../../notification/当前任务状态和进度.md)
- 模块任务范围：[Notification 模块总规划](../../notification/模块总任务规划和进度.md)

## 已形成的能力

Notification 已实现 Event/Inbox/Subscription、Template/Renderer、Fanout/Dispatcher、Delivery/Retry/Recovery、Repository/Migration 和 Diagnostics。企业微信群机器人 Webhook 曾完成真实连通性 Smoke，并由用户确认收到测试消息。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | Server 生产 Delivery Worker 尚未装配 | Server / Notification | Worker 生命周期、共享资源、并发/停机和恢复行为通过 Root 集成验收 |
| P1 | Recipient Directory 的权威身份来源与授权映射未闭环 | Notification / Server | 明确唯一身份来源、收件人解析和授权边界 |
| P1 | 业务事件、Filter Matcher、模板变量与真实文案来源需确认 | 业务事件生产方 / Notification | 每种事件有正式 Schema、映射决议、模板变量和测试样例 |
| P2 | 完整生产投递生命周期未在目标环境验收 | Notification / 部署 | 真实渠道凭据、受控 Egress、发送回执/Unknown 对账、Retry/Recovery 和诊断通过 |

## 验收边界

- Webhook Smoke 只证明指定测试请求被渠道接受并收到，不代表持续生产投递。
- Outbox→Inbox Relay 成功不代表外部渠道已发送。
- Notification 模块单测/MariaDB 集成不代表 Server Worker 已装配。
- 不使用占位 Recipient Directory、空 Worker 或虚构投递成功状态。

## 证据入口

- [Notification 当前状态](../../notification/当前任务状态和进度.md)
- [Server 投递 Worker 与身份目录依赖](../../notification/依赖/02-Server投递Worker与身份目录依赖.md)
- [真实渠道与凭据依赖](../../notification/依赖/03-真实渠道与凭据依赖.md)
- [Notification 任务历史](../../notification/任务历史/00-历史完整执行记录.md)
