# Data HTTP API 路由索引

更新时间：2026-11-30

本文只帮助定位 Root Server 内 Data HTTP Handler 的路由。它不是独立 Data 服务契约，不定义 Data API Key，也不替代机器 OpenAPI。

## 1. 权威实现

- OpenAPI：`internal/marketdata/httpapi/openapi.yaml`。
- Handler 与路由注册：`internal/marketdata/httpapi/server.go`。
- Root Server 路由与认证装配：`internal/server/bootstrap/router.go`。
- Root Server Owner Session 与路由认证契约：[SRV-CTR-002](../../server/contracts/SRV-CTR-002-owner-session-http-api.md)。

Data 与 Server 在同一 Root 进程内运行。浏览器只访问 Root Server 同源地址；认证、Cookie、CSRF、Origin/Host 和运维 Bearer 策略由 Server 承担，Data Application 仍负责资源级授权。已退役的独立 Data HTTP API Key 不作为兼容目标。

## 2. 当前 Data 路由

当前机器接口定义以 OpenAPI 为准，路径清单如下：

- 行情：`/api/v1/market/quotes`、`/api/v1/quotes/{symbol}`、`/api/v1/bars/{symbol}/daily`、`/api/v1/bundles/{symbol}`。
- Provider：`/api/v1/data-sources`、`/api/v1/data-sources/diagnostics`、`/api/v1/data-sources/probe`、`/api/v1/data-sources/probe/history`。
- 市场：`/api/v1/market/**`，包括指数、板块、广度、情绪、资金流、交易日历、涨跌停池和龙虎榜。
- 证券：`/api/v1/stocks/**`，包括搜索、档案、公告、财务、板块、交易状态、涨跌幅规则、筹码和个股资金流。

## 3. 边界

1. 路径存在不代表 Provider 已启用或真实数据已验收。
2. OpenAPI 声明、Handler 注册、Server 路由挂载、部署可达和真实 Provider 返回是不同验收层。
3. 不在此文复制参数、DTO、错误码或认证矩阵；变更时同步机器 OpenAPI 和测试。
