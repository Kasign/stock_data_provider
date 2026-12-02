# GOV-005 分支、PR、目录 Owner 与代码聚合治理方案

- 所属治理任务：GOV-005
- 状态：模块开发期分支治理规则；联调收尾期分支约束以根目录 `AGENTS.md` 为准
- 规划分支：`feat/design_doc`
- 适用范围：模块开发期的各 `feat/<module>` 分支、Server 实施分支及 `integration` 聚合分支。
- 本文件只定义治理规则；不自动创建分支、PR，不自动合并代码。
- 阶段关系：当前处于 `repair_all` 联调收尾期，跨模块修复、集成与验收统一在 `repair_all` 执行，按 `AGENTS.md` 与 `doc/整体任务规划/06-联调收尾/README.md`；本文在模块回到各自开发分支时继续有效，不作为联调期切换分支的授权。

## 1. 目标与基本原则

本方案明确开发责任、共享目录 Owner、代码聚合边界和冲突处理方式。

1. 各开发分支只负责自己领域或专项范围内的实现、测试和文档。
2. `integration` 只做代码聚合：接收已完成的分支代码、处理必要合并冲突、维持聚合结果可构建。
3. `integration` 不承担业务功能开发、缺陷专项修复、根服务装配、架构设计或跨模块系统验收。
4. Server 实施分支负责应用组合根和服务端装配，不把业务领域实现迁入 Server。
5. Platform 提供公共技术原语；业务模块和 Server 消费这些能力，不重复建设。
6. 模块独立验收与聚合后的 CI/组合验收分开记录，失败归属回到对应 Owner。
7. 项目级规划、架构和跨模块契约由 `feat/design_doc` 维护；模块专项文档由各模块分支维护。

## 2. 当前分支角色

| 分支 | 职责 | 主要范围 |
|---|---|---|
| `feat/design_doc` | 项目级规划、架构、跨模块契约和治理 | `doc/整体任务规划/**` |
| `integration` | 代码聚合 | 接收完成的开发分支代码；必要时解决聚合冲突 |
| `feat/server` | Server Root 组合根与服务端装配 | `cmd/**`、`internal/server/**`、根 HTTP 路由、Root Migration 汇总、Worker/Relay 生命周期和部署配置 |
| `feat/platform` | 公共平台能力 | `internal/platform/**`、`doc/platform/**` |
| `feat/data` | Data/Provider/API 专项 | Data 领域实现、Provider、Repository、Data API 和迁移 |
| `feat/news` | News 专项 | `internal/news/**`、`doc/news/**` |
| `feat/quant` | Quant 专项 | `internal/quant/**`、`doc/quant/**` |
| `feat/research` | Research 专项 | `internal/research/**`、`doc/research/**` |
| `feat/researchflow` | Researchflow 专项 | `internal/researchflow/**`、`doc/researchflow/**` |
| `feat/llm` | LLM 专项 | `internal/llm/**`、`doc/llm/**` |
| `feat/notification` | Notification 专项 | `internal/notification/**`、`doc/notification/**` |
| `feat/web` | WebUI 专项 | `web/**`、`doc/web/**` |

以上是职责归属，不代表各分支当前任务全部完成。各分支的实施状态、测试结果和专项验收由对应分支记录；本方案不维护各模块 HEAD 快照。

## 3. PR 与代码聚合规则

1. 各开发分支按仓库当前授权流程提交 PR；项目代码聚合目标为 `integration`。
2. PR 的合并对象必须是已完成且经过对应 Owner 自检的变更；未完成的设计草案、临时补丁和未验证的跨模块接口不得仅为解决聚合冲突而合入。
3. `integration` 不作为日常开发分支，不从 integration 分叉新的专项任务，也不在其上直接修复业务缺陷。
4. 聚合时出现冲突，由冲突涉及的文件 Owner 提供正确实现；必要时由 Server/相关模块 Owner 协调后，在对应开发分支形成修复提交，再重新聚合。
5. integration 上的 CI 仅验证聚合结果。失败必须记录失败 SHA、工作流和责任模块；修复回到对应 Owner 分支。
6. 不以 integration CI 绿灯代替模块自身验收，也不以单模块 CI 绿灯代替跨模块组合验收。
7. 本方案不规定 integration 向 main 或其他分支的后续发布流程；该流程按用户另行确认的仓库治理规则执行。

## 4. 目录 Owner 与共享文件

目录职责和当前 Owner 的唯一权威定义见 [GOV-005 模块职责、目录所有权与集成验收规范](./GOV-005模块独立开发与集成治理规范.md) 第 2 节。本文件不复制第二份目录 Owner 表。

模块开发期分支协作时：
- 模块分支只提交其 Owner 目录内的实现、测试和文档。
- 跨模块问题按当前 GOV-005 职责边界协调；需要修改多个模块时，必须同步更新生产方、消费者、契约和测试。
- 根 `cmd/**`、`internal/server/**`、Root Router、Migration Registry、全局配置/部署入口等共享文件由 Server 负责实施；其他模块提交接口、Handler/Registrar、Migration Definition 和测试，不并行修改根组合入口。
- `doc/contract/**` 和 `doc/整体任务规划/**` 是项目级共享文档；修改后必须同步受影响模块文档和项目主控。

## 5. Server、Platform 与模块的装配边界

- 各业务模块拥有自己的 Domain、Application、Repository、Migration Definition 和业务规则。
- Platform 提供 DB/Redis 连接、事务基础组件、HTTP Client、Fault、Request Context、Diagnostics Runner、Clock 和 Secret 等公共技术原语。
- Server 是唯一 Application Composition Root：创建并注入公共资源，装配模块 Facade/Adapter，注册 Root HTTP 路由，汇总 Migration Definitions，并管理 API/Worker/Relay 运行角色和生命周期。
- Server 不拥有业务状态机、领域重试策略、业务幂等或 Outbox 事件语义。
- 模块间同进程调用通过公开 Application Port；不通过 localhost HTTP 绕行，不访问对方 Repository/SQL/私有 Domain。
- Researchflow 拥有 Run/Stage/Attempt 和研究执行 Worker；Notification 拥有 Inbox、Subscription、Delivery、Attempt 和外部渠道投递；Server 负责装配并管理进程生命周期。

## 6. Outbox / Relay / Inbox 所有权

1. 业务生产方（如 Researchflow）拥有自己的领域事件事实、Outbox 表/Repository、终态事务内写入和事件 Payload 语义。
2. Server 拥有 Root Outbox Relay 的组合装配和运行生命周期，负责将生产方已提交的 Outbox 事件可靠转交 Notification Inbox；不在 Server 重写业务事件判定或 Payload 规则。
3. Notification 拥有 Inbox 接收、Schema Registry、Subscription、Fanout、Delivery、Attempt 和外部渠道投递；不扫描或代发其他模块的 Outbox。
4. Platform 提供 DB/HTTP/日志/诊断等技术原语，不提供替代业务 Outbox 的 Task Queue，也不拥有事件投递语义。
5. Outbox → Server Relay → Notification Inbox 只保证本地事件可靠接收/幂等，不等于外部渠道 exactly-once；外部副作用不确定性按 Notification 契约处理。
6. Outbox/Relay/Inbox 的职责变化必须同步更新 Researchflow、Server、Notification 文档和对应契约；不得在生产方、Server、Notification 各自建设平行 Relay。

## 7. Migration、DI 与 HTTP

### 7.1 Migration

- Migration 文件和领域 Schema 由各模块拥有，namespace 唯一。
- 模块提供 Migration 清单或注册函数，不修改根总注册入口。
- Server 汇总模块 Migration，装配 Platform Migration Runner，并负责执行顺序、启动失败处理和运行生命周期。
- integration 只聚合各分支已完成的变更，不维护 Migration 注册逻辑。

### 7.2 DI / Bootstrap

- 模块提供可注入的构造函数和公开依赖接口，不创建跨模块全局单例。
- Server 实施分支负责 Config 聚合、资源构造、依赖装配、启动失败回滚和优雅关闭。
- 各模块构造函数必须可注入 Fake/Stub，便于模块独立测试。

### 7.3 HTTP 路由

- 模块拥有自己的 Application Port 和必要的 Handler/Route Registrar。
- Server 负责根 Router 注册、统一入口中间件、API 版本和 OpenAPI 汇总。
- 模块 HTTP Adapter 不直接访问其他模块 Repository。
- 认证 Secret 只由服务端注入，不进入 WebUI/浏览器。

## 8. 模块独立开发与验收

模块独立开发、L1/L2/L3 状态、契约变更、测试覆盖和状态表达，遵循《GOV-005模块独立开发与集成治理规范》。本文件不重复定义模块内部任务和验收细则。

## 9. 冲突处理

- 不使用 force push 覆盖他人提交；更新 ref 使用 expected SHA/lease。
- 不通过复制其他模块代码解决编译问题。
- 不在模块 PR 中顺手格式化或重构共享目录。
- 冲突按文件 Owner 解决；解决提交落在对应 Owner 分支，再重新执行聚合。
- integration 的 CI 失败只作为定位信息，不改变代码 Owner，不授权在 integration 直接修复。

## 10. GOV-005 执行边界

- 本文件冻结治理职责，不自动授权任何分支创建、PR 创建、合并或发布操作。
- 各分支按用户指令和仓库既定流程操作；不得为执行本方案擅自创建 `feat/research-integration` 或 `feat/analysis`。
- integration 只聚合代码；Server 实施由 `feat/server` 承担。
- 其他模块专项任务和文档维护由对应分支负责。
