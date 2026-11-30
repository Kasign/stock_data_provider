# 旧 Analysis 退役执行清单

- 更新时间：2026-11-30
- 执行分支：`repair_all`
- 本文定位：旧 Analysis 业务链退役后的当前状态、剩余部署操作和验收条件。代码事实以当前分支为准；不再保留删除前的阶段计划、旧阻塞判断或重复实施日志。

## 1. 当前结论

<badge>不适用</badge>
旧 Analysis **业务链代码侧已退役**，但部署数据清理和目标环境验收尚未完成。

| 范围 | 当前状态 | 证据/边界 |
|---|---|---|
| WebUI | 已迁移到 Researchflow Run API | 旧 Analysis API helper、旧任务状态与展示命名已清理 |
| Server 路由 | 旧 `/api/v1/analysis/**` 路由已删除 | `internal/server/bootstrap/router.go` 只注册当前 Health、Owner、Data 和 Researchflow 路由 |
| Server 业务链 | 旧 Runner、Task Queue、Analysis Collector、旧 Worker 装配已删除 | `internal/server/bootstrap/bootstrap.go` 仅装配当前模块及 Root Server 生命周期 |
| 旧领域与存储代码 | 已删除 | 当前树不存在 `internal/analysis/**`、`internal/service/**`、`internal/platform/taskqueue/**` 等旧目录 |
| Root Server 启动入口 | 保留 | `cmd/analysis-api/main.go` 调用 `internal/server/bootstrap.Run`，它是 Root Server 进程入口，不是旧 Analysis 业务服务 |
| Researchflow HTTP | 由 Server 对外暴露 | `internal/server/bootstrap/router.go` 注册 Handler；`internal/server/bootstrap/researchflow_http.go` 实现 HTTP 认证与 DTO 投影；`internal/researchflow/**` 不独立监听或暴露 HTTP |
| 数据库旧表与 Migration History | 待部署环境核验/清理 | 旧数据不迁移、不兼容；清理前备份并确认实际表、外键和 namespace 记录 |
| 部署冒烟与真实 Run | 待目标环境执行 | 代码 CI 不能替代部署配置、真实 PIT 数据和浏览器端到端验收 |

## 2. 退役边界

### 已删除的旧业务能力

- 旧 Analysis HTTP API、Runner、Task Queue、Worker 和领域业务链。
- 旧 Analysis DataCollector 及旧服务端存储适配。
- WebUI 旧 Analysis API 请求 helper、Task/Event 状态模型及旧展示层命名。
- 仅供上述旧业务链使用的旧 Migration 注册和配置。

### 明确保留的能力

- `cmd/analysis-api`：Root Server 可执行程序入口，名称历史沿用；不得仅因目录名包含 analysis 而删除。
- Root Server 的 Bootstrap、统一 HTTP Router、Owner Session/CSRF、Health/Ready、Diagnostics、平台公共能力。
- Data、News、Quant、Research、Researchflow 等现行模块。
- Researchflow Run API：由 Server 注册并负责外部 HTTP、认证和传输 DTO；Researchflow 只负责内部 Application 与执行编排。

### 结果能力边界

当前结果读取是受授权的领域结果投影，不等于完整研究报告。页面不得把 Run/Stage 聚合或有限领域结果标记为完整报告。完整报告 Projector/输出契约属于 RepairAll 后续工作，不是恢复旧 Analysis 链的理由。

## 3. 剩余部署操作

以下操作由部署环境负责人执行；仓库代码侧不再保留旧链兼容逻辑。

1. **备份数据库**：在停服窗口备份目标 MariaDB 数据库。
2. **核验旧对象**：只读检查旧表 `analysis_runs`、`analysis_stage_events`、`analysis_snapshots`、`analysis_tasks` 是否存在，以及 `platform_schema_migrations` 中是否存在 `namespace='analysis'` 记录。
3. **清理旧对象**：仅对实际存在且确认属于旧 Analysis 的表、迁移记录执行清理；检查外键依赖和实际库名。不要将示例 SQL 未经核对直接用于生产库。
4. **部署当前版本**：部署从 `repair_all` 当前目标提交构建的镜像，确认 Server Migration 完成且容器正常启动。
5. **部署冒烟**：验证 `/healthz`、Owner Session、Researchflow Run 创建/查询/取消、结果授权读取和 WebUI 请求；验证浏览器 Network 不再出现 `/api/v1/analysis/**`。
6. **记录证据**：记录部署镜像/代码 SHA、数据库清理结果、Run Ref、关键响应、浏览器验收和问题日志。

详细部署配置与命令以[Researchflow 部署启用与数据预采集操作清单](./Researchflow部署启用与数据预采集操作清单.md)为操作入口。该 runbook 中与当前代码不一致的配置或命令必须先按当前 `.env.example`、Compose 和 Server 配置核对，不得照搬过期日期或旧 SHA。

## 4. 验收退出条件

- [x] 旧 Analysis 业务代码、旧路由、旧 WebUI 请求入口已从当前代码删除。
- [x] `cmd/analysis-api` 被确认是 Root Server 入口并保留。
- [x] Researchflow 外部 HTTP 入口归 Server，Researchflow 不独立暴露 HTTP。
- [ ] 目标数据库旧表和 `analysis` Migration namespace 已核验并按需清理。
- [ ] 目标环境部署当前版本并通过 Health/Ready 与 Owner Session 验证。
- [ ] 真实 PIT 数据准备后，Researchflow Run 创建、执行、结果读取和取消通过部署验收。
- [ ] WebUI 浏览器端到端验收通过，确认无旧 Analysis 请求。

只有部署侧未完成项全部有证据后，才能将旧 Analysis 退役整体标记为 DONE。代码删除完成不等于数据库清理和部署验收完成。

## 5. 相关权威文档

- 跨模块当前状态、任务顺序和验收口径：[RepairAll 跨模块修复计划与进度](./RepairAll跨模块修复计划与进度.md)
- WebUI/Server 退役结果与调用边界：[WebUI 旧 Analysis API → Researchflow 迁移盘点](./WebUI旧Analysis到Researchflow迁移盘点.md)
- 部署启用、PIT 预采集和冒烟步骤：[Researchflow 部署启用与数据预采集操作清单](./Researchflow部署启用与数据预采集操作清单.md)
- 外部 HTTP 契约：[SRV-CTR-001 Researchflow HTTP API](../../../server/contracts/SRV-CTR-001-researchflow-http-api.md)
