# Notification 模块卡点

- 最后核验：2026-12-02
- 代码基线：`04500a6cec99c995d58b62ed7c0447207d72a19d`（事件 Schema Owner 实现，验证待执行）
- 模块当前状态：[Notification 当前任务状态](../../notification/当前任务状态和进度.md)
- 模块任务范围：[Notification 模块总规划](../../notification/模块总任务规划和进度.md)

## 已形成的能力

Notification 已实现 Event/Inbox/Subscription、Template/Renderer、Fanout/Dispatcher、Delivery/Retry/Recovery、Repository/Migration 和 Diagnostics。企业微信群机器人 Webhook 曾完成真实连通性 Smoke，并由用户确认收到测试消息。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | Server 生产 Delivery Worker 尚未装配 | Server / Notification | Worker 生命周期、共享资源、并发/停机和恢复行为通过 Root 集成验收 |
| P1 | Recipient Directory 的权威身份来源与授权映射未闭环 | Notification / Server | 明确唯一身份来源、收件人解析和授权边界 |
| P1 | 业务事件、Filter Matcher、模板变量与真实文案来源需确认 | 业务事件生产方 / Notification | 每种事件有正式 Schema、映射决议、模板变量和测试样例；Schema Owner 已归还生产模块，映射与模板仍待确认 |
| P2 | 完整生产投递生命周期未在目标环境验收 | Notification / 部署 | 真实渠道凭据、受控 Egress、发送回执/Unknown 对账、Retry/Recovery 和诊断通过 |

## 已实施的跨模块契约整改

- Notification Registry 不再硬编码 Researchflow/Quant/Research 的事件类型、版本、来源模块和 Payload Schema 文件名。
- 三个生产模块各自在 Bootstrap 内嵌并发布自己的 Payload Schema Descriptor；Server 只收集并注入。
- 通用 Descriptor 类型位于 Platform 的 eventcontract 包，避免 Notification 与业务模块相互依赖。
- 本轮代码基线 04500a6cec99c995d58b62ed7c0447207d72a19d；Go 测试、Vet、Race 和 CI 尚未执行，不能标记已验证。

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


### 2026-12-02 CI 反馈修复

- 前一验证基线 `2f57a6d` 的 Required checks 失败；具体错误及修复提交已记录在跨模块问题台账。
- 当前实现仍未验证完成，需以 `7b7128a` 后触发的完整 CI 结果为准。
