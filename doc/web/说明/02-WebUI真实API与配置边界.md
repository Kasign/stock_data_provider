# WebUI 真实 API 与配置边界

更新时间：2026-11-30

本文只记录 WebUI 当前请求封装和 Root Server 边界。机器接口契约与真实路由分别以 Server OpenAPI、Data OpenAPI 和 Handler 注册为准。

## 1. 入口与请求客户端

- WebUI 通过同源请求访问 Root Server；请求客户端位于 `web/src/api.js`。
- 业务请求使用 `credentials: "same-origin"`，Owner Session Cookie 由浏览器管理。
- CSRF Token 仅保存在 WebUI 模块运行时内存，状态变更请求按契约发送 `X-CSRF-Token`。
- 浏览器不保存 Owner Bearer、Data API Key 或 Provider Secret。
- `loadSettings/saveSettings/clearSettings` 仅清理旧连接路径/凭据配置；当前服务地址由部署同源入口决定，不提供独立 Analysis Base 或 Data Base。

## 2. Root Server 基础与 Owner Session API

- `GET /healthz`：匿名 Liveness。
- `GET /api/readyz`：浏览器同源 Readiness 入口，按 Server 路由策略认证。
- Owner Session API 由 [SRV-CTR-002](../../server/contracts/SRV-CTR-002-owner-session-http-api.md) 定义，包括首次设置/重设、登录、Session 状态、CSRF 恢复、登出、轮换和密码修改。
- Server 是唯一对外 HTTP 入口；Data、Researchflow 和其他领域模块不单独暴露 HTTP 服务。

## 3. Data API

WebUI 当前封装的 Data 能力包括：

- Provider：清单、诊断、主动 Probe 和 Probe History。
- 市场：报价、指数、市场行情、板块、广度、情绪、资金流、交易日历、涨跌停池和龙虎榜。
- 证券：搜索、档案、日线、组合行情、公告、财务、交易状态、涨跌幅规则、筹码、板块和个股资金流。

路径与参数以 `internal/marketdata/httpapi/openapi.yaml` 为准，Root Server 的认证路由以 `internal/server/bootstrap/router.go` 为准。WebUI 封装不代表 Provider 已启用或目标环境可用；真实数据和权限逐 Provider 验收。

## 4. Researchflow API

Researchflow 负责内部 Run/Stage/Attempt 编排；Server 注册并承载对外 API。当前 WebUI 封装：

- `POST /api/v1/researchflow/runs`：创建 Run。
- `GET /api/v1/researchflow/runs/{run_ref}`：读取 Run/Stage 聚合状态。
- `POST /api/v1/researchflow/runs/{run_ref}/cancel`：提交取消意图。
- `GET /api/v1/researchflow/runs/{run_ref}/results`：读取已授权领域结果的受限投影，不是完整研究报告。

认证和 DTO 以 [SRV-CTR-001](../../server/contracts/SRV-CTR-001-researchflow-http-api.md) 为准。Run/Stage 聚合状态、领域结果和完整报告是不同资源语义；没有真实报告资源时，UI 不得拼造完整报告。

## 5. 页面与 API 的事实边界

1. API helper 存在不代表 Server 已注册；Handler 注册不代表部署可达；部署可达不代表真实 Provider 有权限或返回完整数据。
2. Run/Stage 终态以 Researchflow 为准；Web 不复制状态机。
3. RiskDecision 的硬拒绝不能被评分、LLM 或 UI 覆盖；Run 成功与 RiskDecision allow 是不同语义。
4. unknown 不等于 0；缺失、跳过、未配置、不支持、降级和失败分别表达。
5. 浏览器本地自选、观察、笔记和最近 Run 引用不等于服务端持久化或服务端历史列表。
6. 不为展示提前设计服务端 API，不用 Mock/Fixture 冒充真实数据或部署验收。
