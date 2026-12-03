# 依赖 02：Server 投递 Worker 与渠道配置

状态：BLOCKED（Worker 生产装配尚未完成）

## 当前模型

- Subscription 只选择 ChannelRef，不包含 RecipientScope/RecipientRef。
- ChannelConfigSnapshot.SecretRef 指向 Platform Secret；目的地和凭据由 Secret 内容提供。
- 不建设 Recipient Directory/Resolver，不在 Notification 数据库保存 Webhook URL 或凭据。
- DeliveryPlan/Delivery 固定 ChannelRef + ChannelConfigVersion，历史投递不随渠道配置更新而漂移。

## Server 需要完成

- 装配 Notification Bootstrap 提供的不透明 Fanout/Delivery/Lease Recovery/Unknown Reconciliation Worker 生命周期。
- 注入 Root-owned MariaDB、Platform Secret、受控 HTTP Client、Clock、Diagnostics 等资源。
- 注册 WeCom Channel Adapter；明确模板 Renderer 与初始模板发布/加载入口。
- 明确并发、批次、轮询/唤醒、退避、启动与优雅停止。
- 将 Notification Migration 纳入根 Migration 汇总入口。
- 为 Worker 提供统一 Request/Correlation ID、Diagnostics、日志脱敏和审计上下文。
- 在真实服务环境验证进程崩溃、租约恢复、优雅关闭和多实例并发。

## Notification 责任

提供不透明 Bootstrap Module/Worker Facade、Application Service、Repository/Channel Port、模板渲染能力和 Migration；不在 Notification 内创建 Server Bootstrap、HTTP 路由或通用 Worker 框架。

## 验收证据

Server 生产装配提交、根模块 Go 测试、MariaDB 集成测试、真实服务启动/停止与 Worker 恢复记录。Fake Worker 不能替代 Server 运行验收。
