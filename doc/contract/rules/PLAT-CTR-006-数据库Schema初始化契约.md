# PLAT-CTR-006 数据库 Schema 初始化契约

- 契约编号：PLAT-CTR-006
- 契约版本：3.0.0
- 状态：frozen
- Platform 责任：SQL/Redis 连接创建、连接池参数校验、Ping、连接生命周期辅助和通用存储错误分类
- 领域责任：Repository、当前完整数据库 Schema、必要初始数据和领域数据保留策略
- Server 责任：按固定顺序初始化所有模块 Schema，校验最终物理结构，再创建 Repository、Worker 与 HTTP 资源
- 唯一连接生命周期 API：internal/platform/storage
- 唯一数据库初始化入口：internal/server/bootstrap/bootstrapDatabase

## 1. 目标与边界

数据库只维护当前代码所需的完整结构，不维护 Schema 历史版本。

- 每个领域模块拥有自己的 Repository 和当前完整 Schema。
- 各模块通过 SchemaStatements() []string 暴露当前建表和必要种子语句。
- Server 是唯一组合根，负责按固定顺序执行所有模块 Schema，并在启动阶段验证关键物理结构。
- Platform 只负责 SQL/Redis 连接生命周期，不提供 Migration Runner、Registry、历史记录、checksum 或 advisory lock。
- MariaDB 是业务事实、任务状态、凭据元数据和必要审计记录的持久化事实源；Redis 只承载缓存和短期辅助状态。

本契约不定义通用 Repository、ORM、Unit of Work、跨数据库抽象或分布式 Schema 编排。

## 2. 当前 Schema 规则

- Schema 必须描述当前完整结构，不按历史版本拆分。
- 建表语句使用 CREATE TABLE IF NOT EXISTS，服务重启时可安全重复执行。
- 必要初始数据必须采用幂等插入，不能因重复启动而重复创建记录或导致启动失败。
- 不在 Schema 初始化中使用 ALTER TABLE 作为历史升级步骤；新增列、索引和约束直接合并到当前 CREATE TABLE 定义。
- 不定义 Migration{Version, Description, Statements}，不为 Schema 记录技术版本号。
- 不建立 platform_schema_migrations，不记录 applied/running/failed、checksum、失败语句序号或历史版本。
- 不使用 migration advisory lock；Schema 初始化由单个 Server 启动流程顺序执行。

## 3. 启动初始化与校验

Server 启动顺序：

1. 创建 MariaDB SQL 连接并完成 Ping。
2. 按固定模块顺序执行所有 SchemaStatements()。
3. 执行各模块已有的物理 Schema 校验，确认关键表、列和索引存在。
4. 只有初始化与校验成功后，才创建 Redis、Repository、HTTP Client、Worker 和 HTTP Handler。
5. 任一关键 Schema 初始化或物理校验失败，停止启动并返回包含模块名和语句序号的错误。

MariaDB DDL 可能隐式提交，不假设多个建表语句可整体回滚。初始化失败时停止后续步骤；不自动尝试历史版本恢复或旧结构转换。

## 4. 数据库重建与兼容边界

- 项目按个人使用工具维护，数据库结构变化允许清空数据库并按当前 Schema 重建。
- 不维护旧表结构兼容，不自动补列、不自动重命名、不执行旧数据转换，也不保留旧 Schema 读取路径。
- 需要保留的业务历史数据必须由领域 Repository 明确建模为业务记录；不能依赖 Migration History 保存。
- 该规则只删除内部数据库结构的技术版本，不删除有业务意义的资源历史记录、外部数据源版本、授权策略版本或并发 CAS 版本。策略目录只保留当前定义；Run 可冻结当次完整策略定义快照，但不维护策略版本号或历史策略版本。
- API 路径、OpenAPI 和 JSON Schema 按 GOV-CTR-004 只维护当前结构，不保留版本兼容分支或旧版 Schema。业务资源、外部来源和授权策略的真实版本身份按各自领域契约保留。

## 5. SQL/Redis 连接生命周期

internal/platform/storage 继续提供：

- SQLConfig、DefaultSQLConfig、OpenSQL、PingSQL
- OpenRedis、PingRedis

连接池参数、Ping 超时、资源所有权和关闭顺序继续按 Platform 连接生命周期规则执行。Platform 不创建领域 Repository，也不执行领域 CRUD。

## 6. 故障处理

- Schema SQL 执行失败：停止启动，返回模块名、语句序号和底层错误作为进程内 Cause。
- 物理 Schema 校验失败：停止启动，不将应用标记为 Ready。
- 不因非关键业务数据缺失阻断整个 Schema 初始化；必要种子数据仅限模块运行确实依赖的最小初始记录。
- 不记录迁移失败状态；需要排查时以实际数据库结构和启动错误为准。
- 旧库结构与当前 Schema 不一致时，按个人项目约定清空重建，不提供自动兼容转换。

## 7. 版本与兼容

- 契约版本：3.0.0。
- 3.0.0 是破坏性变更：删除 Migration 输入模型、执行 Runner、Registry、History、checksum、锁和自动兼容升级；Server 改为直接初始化当前完整 Schema。
- 数据库不提供旧结构自动迁移。切换时由部署者确认数据库可清空并按当前 Schema 重建。
- HTTP API 与 JSON Schema 只保留当前定义，不维护版本兼容分支；真实业务资源和外部来源版本按对应领域契约保留。
