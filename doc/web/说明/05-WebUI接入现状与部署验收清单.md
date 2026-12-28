# WebUI 接入现状与部署验收清单

- 版本：2026-12-28 更新。
- 基线：`repair_all @ e6256e5772dfd9ff9989bfdd8a40bc6573ad13aa`（与 `origin/repair_all` 同步）。
- 目的：区分部署后页面上看到的"未接入"是**设计内 Pending**还是**真实接入缺口**，作为部署验收的对照表。
- 方法：前端 `web/src/api.js` 导出的请求 helper 与请求路径、后端 `internal/marketdata/httpapi/openapi.yaml` 与 `internal/server/bootstrap/router.go` 注册路由逐条核对；前端能力状态解析函数与写死值逐处核对。
- 注意：本清单描述当前代码事实，不等于真实数据或部署验收通过。CI/真机证据不与本清单互相替代。

## 2026-12-28 策略、回测与横截面因子研究接入状态

- 策略定义 API 支持 Owner Session 创建、列表、读取及追加不可变版本；Researchflow 可固定 `strategy_ref/strategy_version` 执行策略评估。
- 单证券日线回测通过独立 `quant.backtest` 模板创建 Run；成本假设显式提交，服务端从 Data 授权日线 Snapshot 读取 OHLC，输出成交、每日资金/持仓/权益账本和限制说明。
- 横截面因子研究提供单日与多日期两种 Researchflow 模板，WebUI 展示 Rank IC、分层收益、样本覆盖和质量降级信息。
- Browser Smoke Run `52292801190`、WebUI Checks Run `52292801244`、Required Checks Run `52292801231` 在代码 HEAD `3f42216` 均成功；后端 MariaDB/Redis Worker L3 与 Go Test Suite 分别由 Runs `52292144424`、`52292144431` 验证成功。
- 以上自动化不替代 NAS 真实 Provider 配置、实际账户操作和双浏览器历史回读；这些现场项仍待部署执行。

## 1. 结论摘要

1. 页面上的"未接入 / 待接入"**不是部署失败或 API 报错**，而是前端主动把对应能力状态置为 `supported:false` 后渲染的 Pending 文案。
2. 策略与回测已接入服务端能力：策略定义/不可变版本管理、固定策略版本评估、单证券日线回测及持久化结果读取均有真实 API/Run 链路；横截面因子研究支持单日与多日期模式。选股、问股、学习中心等未实现能力仍保持 Pending，不得通过改状态值伪装接入。
3. 逐路径核对结果：前端 `api.js` 发出的每个请求路径，后端都注册了对应路由；**没有发现"前端调用了但后端不存在"的漂移**。
4. 真正需要部署前提的是数据类 API：字段值依赖 DB/Redis、Provider 凭据与 Provider 实际可用；缺凭据时页面会显示质量状态或未支持，而不是"未接入"。
5. 2026-12-05 追加改造：把"后端已注册、前端未消费"的通知渠道/订阅查询与四类授权策略只读查看接入设置页（详见第 5.1 节）。
6. 2026-12-05 续：Quant 结果授权策略的发布/撤销已接入设置页，采用"先 GET 当前版本、再以 `expected_version` 乐观锁提交"的方式（详见第 5.2 节）。Data 策略发布与通知渠道/订阅版本发布仍为受控预留（详见第 5.3 节）。
7. 路由全集复核结论：后端全部生产路由（Data 全部路径、healthz/readyz、Owner Session、Researchflow、通知/策略管理）在前端 `api.js` 中均有对应 helper，包括模板字符串拼接出的路径；**无"后端有路由、前端无 helper"的遗漏**。

## 2. 判定口径

| 分类 | 含义 | 页面表现 |
|---|---|---|
| 已接入 | 前端有请求 helper，后端有注册路由，返回真实服务端数据 | 正常渲染；缺数据时显示质量状态/`—`，不补造 |
| 设计内 Pending | 产品基线明确不做服务端能力，前端有意写死 `supported:false` | 显示"XX API 尚未接入"，不生成模拟数据 |
| 后端有能力、前端未消费 | 后端存在路由，但前端没有对应请求 helper | 本清单标记为"未消费"，不算报错，需产品决策是否接入 |

## 3. 逐页面接入现状

| 一级 Tab | 状态 | 前端请求来源 | 后端路由 | 部署前提 |
|---|---|---|---|---|
| 市场总览 | 已接入 | `market-overview.js`：指数、广度、板块、涨跌停、人气榜、情绪历史、资金流 | `/api/v1/market/*`（indices、breadth、sectors、limit-pools、hot-stocks、sentiment/history、capital-flow） | DB/Redis；东方财富/同花顺/TickFlow 等 Provider 开关与凭据 |
| 行情 | 已接入 | `market-stocks.js` → `getMarketStocks` | `/api/v1/market/stocks` | 同上；分页/近 5 日字段以服务端回包为准 |
| 自选股 | 已接入（列表本地，行情真实） | 列表存浏览器；`views/watchlist/render.js` → `getMarketQuotes` | `/api/v1/market/quotes` | 浏览器 localStorage + 行情 Provider |
| 研究中心 | 已接入 | `views/research/run.js`：Run 创建/查询/取消、授权结果、完整报告 | `/api/v1/researchflow/runs`、`/runs/{ref}`、`/runs/{ref}/cancel`、`/runs/{ref}/results`、`/runs/{ref}/result` | Owner Session；DB/Redis；Quant 结果链；报告型模板与 Projector 装配 |
| 股票详情 | 已接入 | `stock-research.js`、`data-diagnostics.js`、`existing-api-tools.js`：报价、日 K、档案、板块、财务、公告、资金流、筹码、估值、交易状态 | `/api/v1/quotes/{symbol}`、`/api/v1/bars/{symbol}/daily`、`/api/v1/stocks/{symbol}/*`、`/api/v1/bundles/{symbol}` | 各 Provider 能力与凭据；个股公告走东方财富 announcements 开关 |
| 选股 | 设计内 Pending | `screening-state.js` 要求 `supported===true`，初始化写死 `false` | 无服务端选股 API（本地筛选，非全市场扫描） | 无；页面只做已加载分页的本地筛选/导出 |
| 策略与回测 | 已接入 | `quant-strategies.js`：策略创建/列表/版本追加、Researchflow 策略评估与独立日线回测 Run；`quant-factor-research.js`：单日/多日期横截面因子研究 | Owner Quant Strategy API、Researchflow Run/Result/Stage Output API | Owner Session；MariaDB/Redis Worker；Data 授权日线 Snapshot；Provider 配置与真实数据质量 |
| 问股 | 设计内 Pending | `chat-state.js` + `app.js` 写死 `supported:false` | 无 Agent 会话/模型消费者路由 | 无；页面只展示入口与待接入状态 |
| 学习中心 | 设计内 Pending | `REFRESH_BUTTON_CONTEXT.learn` 明示"知识接口待接入" | 无内容接口 | 无；不内置示例文章或虚构进度 |
| 系统状态 | 已接入（部分子能力 Pending） | `app.js` → `analysisLiveness`(healthz)、`analysisHealth`(readyz)、`getDataSources`、`getDataSourcesDiagnostics`、探针与历史 | `/healthz`、`/api/readyz`、`/api/v1/data-sources{,/diagnostics,/probe,/probe/history}` | Owner Session；Provider 配置；健康/就绪检查对 DB/Redis 的依赖 |
| 设置 | 已接入 | Owner Session helper（setup/login/refresh/rotate/password） | `/api/v1/owner/setup|session|session/csrf|session/rotate|password` | 精确 `OWNER_SESSION_PUBLIC_ORIGIN`、Argon2 参数、Redis；通知偏好为浏览器本地存储 |

股票详情不是一级 Tab，入口在行情列表、自选股、选股结果、榜单或搜索，地址形如 `#stock/600519.SH`。

## 4. "未接入"文案逐处对照

| 页面文案 | 前端位置 | 状态来源 | 分类 |
|---|---|---|---|
| 选股 API / 任务 API 尚未接入 | `views/screening/index.js:310,334` | `screening-state.js`：`supported!==true` → `unavailable`；`app.js:3854-3857` 写死 `supported:false` | 设计内 Pending |
|（已移除）回测接口待接入 | 旧版本 `shell/refresh-context.js` 文案 | 当前策略与回测页面已提供真实提交、轮询和结果读取；不得沿用旧 Pending 判断 | 历史文案已过期 |
| Agent API 待接入 | `app.js:847`、`chat-state.js` | `app.js:3852` 写死 `supported:false` | 设计内 Pending |
| 知识接口待接入 | `shell/refresh-context.js:12` | 刷新按钮文案，无对应请求 | 设计内 Pending |
| 告警 API 尚未接入 | `app.js:885,894`、`alert-state.js` | `app.js:3858-3862` 写死 `supported:false` | 设计内 Pending |
| 接口尚未接入（通知列表） | `app.js:833`、`notification-state.js` | `app.js:3851` 写死 `supported:false`；`api.js` 无 notification 请求 helper | 设计内 Pending（前端未消费后端 notification 管理路由） |
| 板块资金净流入接口待接入 | `market-overview.js:289,293` | 该指标无服务端板块级资金流接口，明确不用成交额替代 | 设计内 Pending（能力占位） |
| 新闻线索待接入 | `01-WebUI功能与页面说明.md:20` | 市场总览新闻区未接数据来源 | 设计内 Pending |
| 接口尚未提供 N 个 | `market-overview.js:17` | 服务端返回 `unsupported` 刷新结果时的统计 | 后端能力未开，非接入缺失 |

`app.js:3851-3862` 共 11 处 `supported:false` 是这些 Pending 状态的统一初始化点；`resolve*State` 函数一律要求 `supported===true`，否则返回 `unavailable`。

## 5. 后端有能力、前端未消费的路由

### 5.1 已接入（2026-12-05 本次改造）

以下路由原为"后端已注册、前端未消费"，现已加入 `web/src/api.js` helper 并在设置页提供真实界面：

| 路由 | 前端 helper | UI 位置 | 接入方式 |
|---|---|---|---|
| `GET /api/v1/owner/notification/channels/{ref}` | `getNotificationChannel` | 设置 › 通知渠道 › 渠道配置查询 | 按 channel_ref 查询，渲染真实快照/Digest |
| `GET /api/v1/owner/notification/subscriptions/{id}` | `getNotificationSubscription` | 设置 › 通知渠道 › 订阅查询 | 按 ID 查询（无列表接口） |
| `POST /api/v1/owner/notification/subscriptions` | `createNotificationSubscription` | 设置 › 通知渠道 › 创建订阅 | 事件类型限内置白名单 |
| `GET /api/v1/owner/quant/result-access-policy` | `getQuantResultAccessPolicy` | 设置 › 数据源管理 › 授权策略 | 只读展示版本/开关/快照 |
| `GET /api/v1/owner/data/daily-bars-access-policy` | `getDailyBarsAccessPolicy` | 同上 | 只读展示三类数据类策略 |
| `GET /api/v1/owner/data/security-status-facts-access-policy` | `getSecurityStatusFactsAccessPolicy` | 同上 | 同上 |
| `GET /api/v1/owner/data/order-book-facts-access-policy` | `getOrderBookFactsAccessPolicy` | 同上 | 同上 |

API 层还新增了写 helper（`publishNotificationChannelVersion`、`appendNotificationSubscriptionVersion`、`publishQuantResultAccessPolicy`、`revokeQuantResultAccessPolicy`、`publishAccessPolicyVersion`），均带 CSRF、路径参数白名单校验。

### 5.2 写操作接入（2026-12-05 续）

| 路由 | 前端 helper | UI 位置 | 乐观锁与边界 |
|---|---|---|---|
| `PUT /api/v1/owner/quant/result-access-policy` | `publishQuantResultAccessPolicy` | 设置 › 数据源管理 › 授权策略 | 以最近一次真实 GET 的 `version` 作为 `expected_version`；未成功读取时按钮拒绝提交 |
| `POST /api/v1/owner/quant/result-access-policy/revoke` | `revokeQuantResultAccessPolicy` | 同上 | 同上；并发冲突由服务端返回，需刷新后重试 |

辅助文件：`web/src/admin-config-view.js`（fail-closed 投影）、`web/src/admin-config-bindings.js`（DOM 绑定 + 写操作乐观锁）；测试文件 `admin-config-api.test.mjs`、`admin-config-view.test.mjs`、`admin-config-bindings.test.mjs`、`admin-config-write.test.mjs`（后者为行为测试，断言写请求体携带真实 version）。

### 5.3 仍未消费（有意为之，非遗漏）

- `POST /api/v1/owner/data/*-access-policy/versions`：Data 策略发布需构造主体/目的/scope 的完整策略对象，误操作会扩大数据授权范围。helper 已存在，UI 仅保留只读查看，待专门设计受控表单后开放。
- `POST /api/v1/owner/notification/channels/{ref}/versions`、`PUT /api/v1/owner/notification/subscriptions/{id}/versions`：渠道配置与订阅版本需完整快照 + 版本冲突处理，UI 暂不开放。
- `/api/v1/market/*`、`/api/v1/stocks/*`、`/api/v1/bundles/*`、`/api/v1/quotes/*`、`/api/v1/bars/*` 的全部 Data 路由，`api.js` 已有对应 helper（含模板拼接路径），由市场总览/行情/个股详情/数据诊断等页面消费。**经路由全集比对，无"后端有、前端无 helper"的遗漏。**

是否把这些能力接入 WebUI 属产品范围决策，不应通过把 `supported:false` 改成 `true` 来"显示已接入"——那样会展示空数据。

## 6. 部署前提对照

按 `doc/开发部署说明.md`，生产 Compose 只运行 `stock-analysis-server` 与 `stock-analysis-web`；Data 在 Root Server 进程内。

| 前提 | 当前状态 | 说明 |
|---|---|---|
| Docker 与 Compose | 本机未安装 `docker` | 无法在本机执行 `docker compose config --quiet` 或部署脚本 |
| `.env` 文件 | 不存在 | 需从 `.env.example` 复制并逐项配置，含 12 处 `replace_with`/空值占位 |
| MariaDB | 本机未确认 | 需新空库，接入同一外部网络 `1panel-network` |
| Redis | 本机未确认 | 同上；Owner Session / 缓存依赖 |
| 外部网络 `1panel-network` | 本机不存在 | `docker-compose.yml` 声明为 external |
| Owner Session | 未配置 | `OWNER_SESSION_PUBLIC_ORIGIN`、Argon2 三参数必填；`PLATFORM_ADMIN_TOKEN` 供部署脚本校验 |
| Provider 凭据/开关 | 未配置 | 市场/个股数据依赖 `MARKET_DATA_*` Provider 开关与 API Key；新闻依赖 `NEWS_*` 配置 |
| 迁移 | 启动自动执行 | `MIGRATION_TIMEOUT=2m`；不使用旧库原地升级 |

## 7. 本地验证结果（当前基线）

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go test ./...` | 通过，全包 ok |
| `go vet ./...` / `gofmt -l` | 通过 / 无输出 |
| `./scripts/check-module-deps.sh --strict` | 1028 处 import，0 违规 |
| `npm run check` / `npm test` | 通过 / 628 passed, 0 fail |
| Python 契约测试 | 13 项 OK |
| 当前 HEAD 的 GitHub Actions | 未取得对应结论，`not_run` |
| 真机部署与端到端数据 | 本机无 docker/DB/Redis，`not_run` |

## 8. 验收时如何判断"真的接上了"

1. 用浏览器登录 Owner Session 后打开各已接入页面，确认返回的是服务端数据且 `quality_status` 字段有效；缺字段显示 `—`，不补零。
2. 系统状态页运行健康检查，确认 `/healthz`、`/api/readyz`、`/api/v1/data-sources*` 均返回预期状态；`unknown` 不等于 0。
3. 研究中心创建一个 `report.research` Run，待终态后确认完整报告视图能读取到 `/runs/{ref}/result` 的 2.0.0 报告；无报告时页面应保留降级结果而非报错。
4. 未实现的选股、问股、学习中心等页面应保持"待接入"文案；策略与回测、因子研究不得再显示无依据的 Pending。若出现伪造绩效、虚构通知或伪报告，说明越过了 fail-closed 边界，属缺陷。
