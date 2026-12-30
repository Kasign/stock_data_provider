# Platform HTTP、存储与异步执行边界

更新时间：2026-11-30

本文说明 Platform 提供的 HTTP/存储技术原语，以及长任务执行的领域所有权。Platform 不提供业务任务队列或通用工作流引擎。

## 1. 受控 HTTP Client

`internal/platform/httpclient` 负责：

- 复用 Transport 和连接池。
- 连接、响应头及总请求超时。
- 响应体大小限制和错误分类。
- 缓冲式与流式请求/响应。
- 在调用方明确声明幂等和重试预算时执行有限重试。
- 通过受控 Destination/Egress Policy 限制访问范围；不能把任意 URL 作为已授权目标。

领域 Adapter 负责 Provider/模型协议、请求/响应 DTO、业务错误和内容校验。取消和超时必须传播到实际网络请求。

## 2. 存储原语

`internal/platform/storage` 负责共享 SQL/Redis 资源生命周期、Ping 和通用存储错误分类。

- MariaDB 是领域持久化事实源；Redis 仅用于明确允许丢失或可重建的短期状态。
- 每个领域模块拥有自己的 Repository、当前完整 Schema Statements、保留策略和领域事务。
- Platform 不拥有领域表，不创建万能 Repository，不把领域 SQL 放入公共包。
- Server Bootstrap 创建共享连接池并装配模块；模块不得重复创建共享 DB/Redis 连接池。
- 当前 Schema 初始化、物理 Schema 校验和领域存储可用性必须分别验收；不维护 Migration 版本、历史记录、checksum 或迁移锁。

## 3. 异步执行所有权

- Platform 不提供通用 Task Queue、DAG、Workflow Template、Run/Stage/Attempt 或业务任务状态机。
- Researchflow 拥有研究 Run/Stage/Attempt、Template、Scheduler、Worker、Lease/Fencing、Retry/Cancel、Deadline、Recovery 和结果传播。
- Notification 拥有 Inbox/Fanout/Delivery/Attempt 与渠道投递状态机。
- News/Data/Research 等模块拥有各自领域的采集、清理和维护任务语义。
- Server 只负责装配 Worker/Relay、注入共享资源、启动/停止、Drain 和优雅关闭。
- Platform 提供这些模块所需的底层 Storage、Clock、HTTP Client、Fault 和 Diagnostics 原语。

旧 `internal/platform/taskqueue` 是已退役的 Analysis 专属实现，不是当前 Platform 公共能力，不得恢复或扩展。

## 4. 关闭与故障处理

- 请求取消必须传递到 HTTP Client/DB 调用；超时与取消不能被包装成成功或空结果。
- Worker 停止不等于任务已完成；领域状态机负责确认 Attempt 停止、fencing 和终态提交。
- Redis 不可用时，不能把依赖 Redis 的 Session/限流操作降级为放行。
- Schema 初始化部分失败必须停止启动；不尝试自动恢复历史 Migration。个人数据库可清理重建后重新初始化。
- Server 按依赖逆序释放资源；后台 Worker/Relay 必须先停止接收新任务并完成约定的 Drain。
