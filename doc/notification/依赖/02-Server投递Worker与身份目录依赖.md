# Notification 与 Server Worker / 配置依赖

更新时间：2026-12-04

## 模块职责

### Notification

Notification 独占以下职责：

- 事件 Inbox、校验和去重。
- Subscription 与 ChannelConfig 领域规则及不可变版本。
- Fanout、Delivery、Lease Recovery、Unknown Reconciliation。
- DeliveryPlan/Delivery/Attempt 持久化与状态一致性。
- 模板版本、渲染、渠道 Adapter。
- 自有 MariaDB Migration。
- Bootstrap 生产组合和不透明 Worker Lifecycle。

Notification 不负责 Server HTTP 路由、Owner Session 认证、通用 HTTP Client、Secret 存储或 Server 进程生命周期框架。

### Root Server

Server 负责：

- 提供 MariaDB、Clock、Logger、Platform Secret Resolver 和受限 HTTP Doer。
- 汇总 Research、Researchflow、Quant 的事件 Payload Schema。
- 在 Owner Session 下挂载 Notification 配置管理路由。
- 在非 API 角色中创建并注册 Notification Worker Lifecycle。
- 控制进程启动、优雅停止和共享资源关闭顺序。

Server 不直接导入 Notification Application、Domain、Storage 或具体 Adapter。

## 生产运行依赖

```
Research / Researchflow / Quant Outbox
              |
              v
       Server Relay
              |
              v
 Notification EventReceiver
              |
              v
      Inbox + Fanout WorkItem
              |
              v
       Fanout Dispatcher
              |
              v
 DeliveryPlan + queued Delivery
              |
              v
        Delivery Worker
              |
              v
      Preflight + Template
              |
              v
       WeCom Adapter
              |
              v
   qyapi.weixin.qq.com:443

Lease Recovery ------> expired Delivery leases
Unknown Reconciliation -> bounded Unknown Delivery scan
```

Fanout 创建 Plan 和初始 Delivery 使用同一 MariaDB 事务。Delivery Worker 从 Delivery 表领取，不能只写 Plan 而不物化 Delivery。

## Worker Bootstrap

Server 只调用 Notification Bootstrap 的 `NewWorkerRuntime`，得到窄生命周期接口：

- `Name()`
- `Start(ctx)`
- `Stop(ctx)`

Bootstrap 内部创建 MariaDB Repositories、Application Services、模板 Registry、Channel Registry 和四类 Worker 操作。Worker 的轮询间隔、批次、租约、重试、Delivery Deadline、模板/渠道历史版本上限由 Server 配置传入。

四类 Worker：

| Worker | 职责 |
|---|---|
| Fanout | 将 Inbox Event 和有效 Subscription 转成 Delivery Plan/Delivery |
| Delivery | 领取待发送 Delivery，渲染模板并调用精确版本 Adapter |
| Lease Recovery | 恢复已过期的 Delivery 租约 |
| Unknown Reconciliation | 对有界 Unknown 集合执行渠道查询/对账；无可靠查询能力时保留 Unknown |

Worker 使用独立调度间隔和批次限制；Unknown 使用稳定游标分页。取消后等待各循环退出。

## 渠道和 Secret

- ChannelConfig 以 `channel_ref + config_version` 作为不可变身份。
- SecretRef 仅支持 `env://ENV_KEY`，由 Server 通过 Platform Secret Resolver 解析。
- Secret 明文不进入数据库、日志或 API 响应。
- WeCom HTTP 出口由 Platform HTTP Client 绑定，只允许 `qyapi.weixin.qq.com:443`，禁止重定向和自动重试。
- 新渠道版本由 `liveChannelResolver` 按精确版本惰性加载；历史 Delivery 不得自动切换到最新版本。
- 当前只有 WeCom Group Bot Adapter。未知启用渠道类型 fail closed。

## 模板和订阅

- Bootstrap 幂等发布三个内置 version-1 模板，冲突 Digest 会阻止启动。
- 所有持久化模板版本按有界分页加载并验证 Digest/编译。
- Subscription 只能引用生产者注册的 EventType。
- OwnerRef 当前固定为单 Owner `owner`。
- 非空 Filters 暂不支持，创建/追加和 Fanout 均必须 fail closed。
- 当前没有模板管理 API、Subscription 列表 API；它们不是个人使用 MVP 的阻塞项。

## 配置管理 HTTP

路由由 Server 挂在 Owner Session 下，复用 Host/Origin/CSRF 与 Session 认证：

- `GET /api/v1/owner/notification/channels/{channel_ref}`
- `POST /api/v1/owner/notification/channels/{channel_ref}/versions`
- `POST /api/v1/owner/notification/subscriptions`
- `GET /api/v1/owner/notification/subscriptions/{subscription_id}`
- `PUT /api/v1/owner/notification/subscriptions/{subscription_id}/versions`

写操作采用 `expected_current_version` CAS。Owner 身份、创建时间等不可变字段由 Server/Application 管理，不接受客户端覆盖。

## 仍需实地验收

- 实际 Owner Session 创建 ChannelConfig 和 Subscription。
- 实际生产者事件经 Inbox/Fanout/Delivery 到达 WeCom。
- MariaDB Delivery/Attempt/状态事件一致性。
- Worker 重启后的租约恢复和 Unknown 游标推进。
- WeCom 超时/响应不确定时保持 Unknown，不伪造成功或自动重发。

WeCom 群机器人不支持可靠送达查询与幂等；无法从 Provider 查询的 Unknown 结果应保留不确定状态。Live Smoke 不能替代整条生产链路验收。

## 当前范围裁剪

不增加 Recipient/Target 目录、Subscription 列表 API、通用模板 CRUD、Filters 匹配器、更多 Adapter 或通用 Worker 框架，除非实际使用提出明确需求。
