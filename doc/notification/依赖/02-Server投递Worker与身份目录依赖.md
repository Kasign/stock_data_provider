# 依赖 02：Server 投递 Worker 与渠道配置

状态：BLOCKED（生产投递 Worker 与配置入口尚未完成）

## 当前模型

- Subscription 只选择 ChannelRef，不包含 RecipientScope/RecipientRef。
- ChannelConfigSnapshot.SecretRef 关联 Platform Secret；Webhook URL/密钥不进入 Notification 数据库。
- 不建设 Recipient Directory/Resolver，不新增 TargetRef 等替代抽象。
- DeliveryPlan/Delivery 固定 ChannelRef + ChannelConfigVersion，历史投递不随渠道配置更新而漂移。
- WeCom Webhook Adapter 已实现，目标 Host 校验已限制在企业微信官方域名。

## 已核实的实际接线缺口

1. **Worker 生命周期**：Notification Bootstrap 已有包内私有 workerFacade 生命周期实现，内部统一管理 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 四个独立周期循环，支持启动立即执行、独立间隔、停止取消和等待退出。它尚未成为模块公开 Facade：当前仍通过包内 workerOperations 回调接收用例，尚未完成 Notification Bootstrap 内部 Application/Storage 生产组合，Server 也未注册组件。
2. **Delivery 事件读取**：已完成。MySQLInboxRepository 实现 application.DeliveryEventReader，按 SourceModule + EventID 读取已接收的不可变 EventEnvelope，DeliveryWorker 在执行前核对 PayloadFingerprint。
3. **Unknown 扫描**：已补齐有界扫描 Port 与 MariaDB 实现。按 DeliveryID 二进制字典序游标分页，每次最多 1000 条；Application ReconcilePage 逐条复用既有一致性快照、Registry 查询和 CAS 对账，并返回下一游标。当前尚未由 Bootstrap Worker 持有游标并周期调用。
4. **模板加载/发布**：Template Registry 只有 Register/Render；Template Repository 有 Create/Get，没有启动时枚举/加载全部版本的能力，也没有初始模板发布入口。
5. **渠道与订阅配置**：ChannelConfig Repository 有 Create/Get；Subscription Repository 有 Create/GetLatest/AppendVersion；当前没有正式配置用例或 Bootstrap 初始配置入口，无法从正式配置流程创建渠道快照和订阅。
6. **SecretRef 解析**：Server 尚未把 ChannelConfigSnapshot.SecretRef 解析成 Adapter 所需的 Platform Secret。Platform 当前可用的敏感配置入口是 config.Env.Secret；接线时应复用现有入口并明确 SecretRef 对应的环境变量键，不另建 Secret Store。
7. **渠道注册**：Server 尚未按持久化 ChannelConfigSnapshot 注册 WeCom Adapter，也没有将精确 ConfigVersion 与 Adapter/Secret 绑定的生产装配路径。

以上是源码确认的缺口，不得用 Fake、空目录、硬编码地址或默认模板冒充生产配置；不得恢复 Recipient 目录或新增 TargetRef。

## Server 需要完成

- Notification Bootstrap 在完成内部生产组合后再提供不透明 Module/Worker Facade；Facade 内部组装 Fanout、Delivery、Lease Recovery、Unknown Reconciliation 能力。
- Server 只注入 Root-owned MariaDB、Platform Config/Secret、受控 HTTP Client、Clock、Diagnostics 等资源，并管理模块生命周期。
- 补齐 Delivery 所需的 Inbox EventReader、Unknown Delivery 有界扫描等模块内 Port/Storage 实现。
- 明确模板初始定义的归属、版本发布和启动加载路径；模板变量只使用事件 Schema 明确允许的字段。
- 明确 ChannelConfig/Subscription 的最小配置入口；不引入多余的目标/接收人抽象。
- 在真实服务环境验证进程崩溃、租约恢复、优雅关闭和多实例并发。

## Notification 责任

提供不透明 Bootstrap Module/Worker Facade、Application Service、Repository/Channel Port、模板渲染能力和 Migration；不在 Notification 内创建 Server Bootstrap、HTTP 路由或通用 Worker 框架。

## 验收证据

Server 生产装配提交、根模块 Go Test/Race/Vet、MariaDB 集成测试、真实服务启动/停止与 Worker 恢复记录。Fake Worker 不能替代 Server 运行验收。


## 2026-12-04 执行记录

- Unknown Delivery 扫描不再是缺失的 Storage Port：application.UnknownDeliveryScanner 与 MySQLDeliveryRepository.ListUnknownDeliveryIDs 已实现。
- 分页由 DeliveryID 稳定游标推进；SQL 仅投影 ID，避免无界加载；调用方必须传入 1–1000 的 limit。
- UnknownDeliveryReconciliationService.ReconcilePage 已增加分页编排和边界测试。
- 剩余工作：Notification Bootstrap 组合四类 Worker；为 Unknown Reconciliation Worker 持有并轮转游标；接入 Server Lifecycle。模板/渠道配置/SecretRef/WeCom 注册仍未完成。
- 本记录不代表 Worker 已启动或生产通知闭环已完成。


### Worker Facade 当前边界（2026-12-04）

- 已完成：统一生命周期外壳、四类周期循环、独立调度间隔、批次限制、Unknown 分页游标持有、取消与等待退出。
- 未完成：将 FanoutDispatcher、DeliveryWorker、LeaseRecoveryService、UnknownDeliveryReconciliationService 及其 Storage Adapter 在 Notification Bootstrap 内部构造；当前 WorkerOperations 仍由调用方提供。
- 未完成：Server Bootstrap 注册 WorkerFacade；真实进程启动/停止、租约恢复和多实例并发验收。
- 该 Facade 是生命周期第一阶段，不得误报为完整生产组合。


### 2026-12-04 游标安全复核补充

- Worker 对 ReconcilePage 返回的下一游标执行 ASCII 二进制序单调性校验；无进展或倒退游标不会覆盖现有游标，也不会因 PageComplete 标记错误地重置扫描位置。
- 新增跨页推进、完成后重置和非法游标保护测试。
- `workerFacade` 当前保持包内私有，直到四类生产用例和 Storage Adapter 在 Notification Bootstrap 内部真实装配完成后，再向 Server 提供窄生命周期契约。
