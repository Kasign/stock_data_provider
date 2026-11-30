# WebUI 旧 Analysis API → Researchflow 迁移结果

- 仓库：`Kasign/stock_data_provider`
- 当前核验分支：`repair_all`
- 更新日期：2026-11-30
- 本文定位：记录旧 Analysis 到 Researchflow 的最终迁移边界与可验证结果，不再保留迁移前盘点、过时阻塞清单或旧实现说明作为当前状态。

## 1. 当前结论

WebUI 主流程已迁移到 Root Server 的 Researchflow Run API；旧 Analysis 业务链与浏览器请求入口已从当前代码删除。部署数据库清理、目标环境真实 PIT 数据准备和部署 E2E 尚待执行，不能把代码侧删除等同于整个部署退役完成。

## 2. 当前调用边界

```
WebUI
  │ Owner Session / CSRF
  ▼
Root Server Router
  │ 认证、HTTP DTO、结果读取授权
  ▼
Researchflow Application / Worker
  │ 内部 Run、Stage、Attempt 编排
  ├── Data Owner
  ├── News Owner
  ├── Quant Owner
  └── Research / LLM 等已装配能力
```

- Server 是唯一外部 HTTP 宿主，Researchflow 不独立启动 HTTP Listener，也不直接暴露外部 API。
- `internal/server/bootstrap/router.go` 注册 Researchflow Handler。
- `internal/server/bootstrap/researchflow_http.go` 负责 Owner Session 认证后的 HTTP 请求处理和传输 DTO 投影。
- `internal/researchflow/**` 负责内部 Run/Stage/Attempt Application、Worker 与编排。
- WebUI 使用 SRV-CTR-001 契约，不访问模块 Repository，不使用旧 Analysis API 或旧 Bearer 浏览器调用链。

## 3. 旧链退役结果

| 旧实现/入口 | 当前结果 |
|---|---|
| `/api/v1/analysis/**` 服务端路由 | 已删除 |
| `internal/analysis/**`、`internal/service/**` | 已删除 |
| `internal/platform/httpapi/**`、`internal/platform/taskqueue/**` | 已删除 |
| 旧 Analysis Collector、Runner、Worker 装配 | 已删除 |
| WebUI Analysis API helper 与旧请求路径 | 已删除 |
| 旧 Task/Event 状态、本地任务引用和展示层命名 | 已迁移/清理 |
| `cmd/analysis-api` | 保留，是 Root Server 启动入口，不属于旧业务链 |
| Owner Session、Health/Ready、Platform 公共能力 | 保留 |
| Data DailyBars V2 与授权 Snapshot 读取能力 | 保留，属于现行 Data/Quant 链 |

当前分支树核验：不存在 `internal/analysis/**`、`internal/service/**`、`internal/platform/taskqueue/**` 目录；仍存在的 `cmd/analysis-api/main.go` 直接调用 `bootstrap.Run`。Router 中没有旧 Analysis 路由注册，Researchflow 路由由 Server 根据 Owner Session 与执行组合是否装配进行条件注册。

## 4. API 与结果语义

当前对外 API 由 [SRV-CTR-001](../../../server/contracts/SRV-CTR-001-researchflow-http-api.md) 定义，核心操作为：

- 创建 Run：`POST /api/v1/researchflow/runs`
- 查询 Run：`GET /api/v1/researchflow/runs/{run_ref}`
- 取消 Run：`POST /api/v1/researchflow/runs/{run_ref}/cancel`
- 读取授权领域结果：`GET /api/v1/researchflow/runs/{run_ref}/results`（仅在对应结果读取依赖装配时注册）

Researchflow Run/Stage 状态和当前授权领域结果不是旧版完整 RunResult 的等价替代。WebUI 必须如实呈现当前返回内容，不得伪造 Attempt、事件流、旧报告字段或完整报告。完整报告输出契约与 Projector 装配仍属于独立后续任务。

## 5. 未完成的部署侧工作

1. 在目标数据库停服窗口核验并按需清理旧 Analysis 表及 `platform_schema_migrations` 中的 `analysis` namespace 记录。
2. 部署当前 `repair_all` 版本，启用所需 Researchflow 容量与服务凭据。
3. 准备真实 PIT 输入数据，执行真实 Run、授权结果读取和取消验收。
4. 完成 Owner Session、Health/Ready、WebUI 浏览器端到端和无旧请求检查。

执行步骤统一见[旧 Analysis 退役执行清单](./旧Analysis退役执行清单.md)及[Researchflow 部署启用与数据预采集操作清单](./Researchflow部署启用与数据预采集操作清单.md)。

## 6. 验收证据边界

旧 Analysis 代码删除和 WebUI 迁移的历史提交、逐组测试与 CI 结果属于当时对应 SHA 的证据，不代表当前分支 HEAD 的 CI 结果，也不代表目标部署环境验收通过。需要核验 CI 时，必须查询当前待验收精确 SHA；需要核验部署时，必须记录真实部署环境结果。

