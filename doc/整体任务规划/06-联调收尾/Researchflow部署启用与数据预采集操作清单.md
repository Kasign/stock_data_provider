## 2026-12-25 按当前代码修正部署清单

- 修正 Run 历史列表路由说明：当前 Server 已注册 Owner Session 保护的 `GET /api/v1/researchflow/runs`，支持游标分页，不再写成“没有列表接口”。
- 修正首次 Owner 密码初始化路径：现在由全屏登录页按 `setup_required` 模式直接引导设置密码；Cookie 的 HTTP/HTTPS 配置按当前 `.env.example` 说明。
- 修正 Risk 预准备语义：Quant 预准备发生在 Run `SystemAsOf` 采样前；失败记录日志并继续创建 Run，Worker Stage 再执行正式授权读取与 PIT/质量判断。交易状态、涨跌停池会自动尝试准备；历史日期跳过只有实时接口的盘口。手工 CLI 不再是必经步骤。
- 修正结果验收：区分授权领域结果 `/results` 与完整报告 `/result`，不再把 `results[]` 必须非空作为通用 Run 成功条件。

## 2026-12-28 横截面因子研究、策略与回测部署验收补充

以下步骤必须在目标 NAS 的当前 `repair_all` 镜像和真实 Provider 配置下执行；CI 的合成 PIT 夹具不替代这些现场步骤。

1. **核对部署版本与登录态**：记录部署代码 SHA、镜像标识、MariaDB/Redis 状态；使用 Owner Session 登录，确认策略与回测页面不再显示旧的整体 Pending 文案。
2. **策略定义**：创建一份简单策略，至少配置一条入场规则和一条退出规则；刷新页面后确认列表可读，再追加一个不可变版本，确认旧版本仍可读取。
3. **单日横截面因子研究**：选择最近一个已收盘交易日，输入明确的 A 股代码列表（当前契约只承诺 `explicit_symbols`），执行单日研究。核对 Run/Stage 终态、Rank IC、分层收益、样本数量、质量状态和缺失原因；样本不足应保留降级结果，不应伪造 Rank IC。
4. **多日期因子研究**：输入至少两个有序决策日，执行 Series 研究。核对批量快照与 IC 序列、每个日期的样本覆盖和分层收益汇总；不要把单日结果拼接成多日期结果。
5. **日频回测**：选择固定策略版本、证券代码、回测区间和显式成本假设后提交独立回测 Run。核对授权 OHLC 快照、模拟成交、每日现金/持仓/权益、最终资金与已实现损益；结果应明确标注未复权原始价格、未完整计入公司行动、不代表真实成交。
6. **跨浏览器回读**：在第二个浏览器完成 Owner 登录，读取同一策略定义及历史版本，并通过 Researchflow 历史 Run 重新打开因子研究与回测结果；不得依赖第一个浏览器内存中的临时状态。
7. **记录真实数据边界**：保存 Provider 名称、实际数据日期、来源/覆盖质量和 Stage reason codes。若 Provider 未启用或真实样本不足，按页面给出的降级状态记录，不以 CI fixture 或本地缓存样本冒充实时数据验收。

现场未执行的项目保持 `NOT_RUN`；不得因 Required Checks、Browser Smoke 或 MariaDB/Redis L3 通过而标记 NAS 验收完成。

---

# Researchflow 部署启用与数据预采集操作清单（逐步执行版）

> 适用环境：部署机 `192.168.3.101` 上的 Root Server 单入口（docker-compose，web:8093 → server:8092）。
> 责任边界：本文所有步骤由**用户在部署机执行**；代码侧旧 Analysis 删除与 WebUI Researchflow 迁移已完成并通过 CI，无需再改代码。
> 更新日期：2026-12-25。部署地址和容器名按当前目标环境确认；配置项以当前分支的 `.env.example`、Compose 文件和 Server Config Loader 为准。
> 关键提醒：预采集和 Run 必须使用目标市场最近一个**已收盘交易日**。不要固定沿用本文示例日期；执行前先从当前交易日历/数据源确认日期。

## 0. 先确认四个地址/路径

| 名称 | 值 | 用途 |
|---|---|---|
| 浏览器访问 | `http://127.0.0.1:8093`（本机 SSH 转发）或 `http://192.168.3.101:8093` | 打开 WebUI、登录 Owner Session |
| Server 直连 | `http://127.0.0.1:8092`（**部署机上**执行 curl） | 验证路由是否注册，不经过浏览器 |
| `<DEPLOY_DIR>` | `docker-compose.yml` 所在目录 | 执行 `docker compose` 与编辑 `.env` |
| `<SRC_DIR>` | 仓库源码目录（含 `Makefile`） | 执行预采集命令 |

后文所有 `<DEPLOY_DIR>` / `<SRC_DIR>` 请替换为实际绝对路径。若不确定，在部署机执行：

```bash
ls -la ~ /opt /srv 2>/dev/null
find / -maxdepth 4 -name docker-compose.yml 2>/dev/null | head
```

## 1. 确认当前服务状态

以下端点用于当前部署核验，不把旧部署的历史响应当作当前基线：

```bash
curl -i http://127.0.0.1:8092/healthz
curl -i http://127.0.0.1:8092/api/readyz
```

- `/healthz` 应返回成功，证明 Root Server HTTP 服务存活。
- `/api/readyz` 受 Owner 身份保护；未登录返回 401 属于预期，登录后再验证就绪状态。
- 不再探测旧 `/api/v1/analysis/**` 路由作为健康检查。旧路由已从当前代码删除，旧镜像/代理缓存响应不能作为代码侧退役证据。

## 2. 确认部署镜像包含新代码

**必须在部署机执行**。若镜像早于本轮提交，即使 `.env` 配好也仍是 404（旧二进制没有 Researchflow 路由）。

```bash
cd <SRC_DIR>
git rev-parse --abbrev-ref HEAD          # 期望 repair_all
git pull origin repair_all
git rev-parse HEAD                      # 记录本次部署使用的精确 SHA
```

期望输出示例：

```text
repair_all
<本次部署记录的 repair_all 完整 SHA>
```

然后重建并启动 server：

```bash
cd <DEPLOY_DIR>
docker compose build stock-analysis-server
docker compose up -d --force-recreate stock-analysis-server
docker compose ps                        # 确认 server 状态为 Up
```

若部署机没有源码目录、只消费已构建镜像，跳过 `git pull`/`build`，改为拉取由当前 `repair_all` 目标 SHA 构建并明确标记的镜像，再执行 `docker compose up -d --force-recreate`；记录镜像 tag 与对应代码 SHA。

## 3. 配置 `.env`（解 404 的核心步骤）

### 3.1 先生成两个独立凭据

在部署机任意目录执行**两次**，分别记下两个输出：

```bash
# 第一次：平台运维 Bearer Token（启动必需，管理员/probe 用）
openssl rand -hex 32
# 第二次：Quant 服务 Token（Worker 读数据用）
openssl rand -hex 32
```

两个值**不得相同**；`QUANT_SERVICE_TOKEN` 不得复用 `PLATFORM_ADMIN_TOKEN`。每次部署可重新生成。

### 3.2 编辑 `.env`

```bash
cd <DEPLOY_DIR>
cp .env .env.bak.$(date +%Y%m%d)          # 先备份
vi .env
```

在文件中**按 `.env.example` 原样填入**以下整块。注意：`PLATFORM_SERVICE_CREDENTIALS` 与 `PLATFORM_ADMIN_TOKEN` 都是**裸值、不加外层引号**（`deploy-go.sh` 会直接读取这两行）。如已有同名项，覆盖为这里的值：

```dotenv
# 平台运维 Bearer Token；deploy-go.sh 与受保护 readiness 检查必需；不加引号
PLATFORM_ADMIN_TOKEN=<粘贴 3.1 第一次生成的 64 位十六进制值>

# Researchflow 容量：两项必须同时显式配置且为正整数，否则 Server fail-closed
RESEARCHFLOW_MAX_QUEUED_RUNS=100
RESEARCHFLOW_MAX_WORKERS=8
RESEARCHFLOW_RUN_DEADLINE=45m
RESEARCHFLOW_LOCAL_WORKERS=2

# 服务凭据：裸 JSON 数组，不加外层引号；token_env 指向独立变量
PLATFORM_SERVICE_CREDENTIALS=[{"name":"quant","token_env":"QUANT_SERVICE_TOKEN","scopes":["data:read"]}]
QUANT_SERVICE_TOKEN=<粘贴 3.1 第二次生成的 64 位十六进制值>

# Owner Session：OWNER_SESSION_ENABLED 由 docker-compose.yml 硬编码为 true，
# 写进 .env 无效；以下四项由 compose 的 ${...:?} 强制要求，缺一项容器起不来
OWNER_SESSION_PUBLIC_ORIGIN=http://192.168.3.101:8093
OWNER_SESSION_ARGON2_MEMORY_KIB=65536
OWNER_SESSION_ARGON2_ITERATIONS=3
OWNER_SESSION_ARGON2_PARALLELISM=1
```

配置约束：

- `SERVER_ROLE` 未设置时默认 `all`（同进程启动 Worker）；若拆成 api/worker 两个实例，`api` 角色**不启动** Worker。
- `OWNER_SESSION_PUBLIC_ORIGIN` 必须与浏览器地址栏的协议+主机+端口完全一致；若你通过 `http://127.0.0.1:8093` 访问，就改成那个值，否则 CSRF/Origin 校验会拒绝。
- 若配置了 `NEWS_FEED_SOURCES_JSON`，也必须同时配置 Researchflow 容量，否则启动报错。

**HTTP 访问必须额外改 Cookie 配置**（当前部署通过 SSH 转发 `http://127.0.0.1:8093` 或 `http://192.168.3.101:8093`，不是 HTTPS）：`docker-compose.yml` 默认 `OWNER_SESSION_COOKIE_SECURE=true`、Cookie 名 `__Secure-owner_session`，浏览器在 HTTP 下会拒绝该 Cookie。在 `.env` 中追加：

```dotenv
OWNER_SESSION_COOKIE_SECURE=false
OWNER_SESSION_COOKIE_NAME=owner_session
```

若你通过 HTTPS 反向代理访问（浏览器地址栏是 `https://`），**不要**改这两项，保持默认。

### 3.3 重启并确认配置生效

```bash
cd <DEPLOY_DIR>
docker compose up -d --force-recreate stock-analysis-server
docker compose config | grep -E 'RESEARCHFLOW_|PLATFORM_SERVICE_CREDENTIALS|QUANT_SERVICE_TOKEN' | head -20
docker compose logs --tail=80 stock-analysis-server
```

`docker compose config` 输出中应能看到上面配置的值（token 会显示实际值，注意不要贴到公开位置）。启动日志中若有 `fail-closed` / `invalid config` 类错误，回到 3.2 检查字段名和值。

## 4. 验证 Researchflow 路由已注册

在**部署机**执行（不要在你的本地电脑）：

```bash
curl -s -o /dev/null -w '%{http_code}\n' -X POST \\
  -H 'Content-Type: application/json' -d '{}' \\
  http://127.0.0.1:8092/api/v1/researchflow/runs
```

判定：

- 返回 `401` → **成功**。未认证请求已到达受保护路由，只差浏览器身份，继续第 5 步。
- 返回 `404` → 回到第 2、3 步：确认镜像含新代码、`.env` 容量两项都配置且重启生效。
- 返回 `000` / 连接拒绝 → 确认 server 容器 Up、端口 8092 映射正确。

注意：当前 Server 已注册 Owner Session 保护的 Run 历史列表路由 `GET /api/v1/researchflow/runs`，支持 `limit`（1–50）和 `cursor` 分页；生产组合已装配列表用例时该路由可用。此处仍使用未认证 POST 探测，返回 401 只证明创建路由受 Owner Session 保护，不代表列表查询已经验证。登录后可在 WebUI「研究中心」查看服务端历史，也可用 `GET /api/v1/researchflow/runs?limit=20` 验证列表。

## 5. 浏览器登录 Owner Session（首次需设置密码）

Owner Session **没有默认用户名/密码**，身份固定为 `owner`。首次部署流程：

1. 浏览器打开 `http://127.0.0.1:8093`（必须与你配置的 `OWNER_SESSION_PUBLIC_ORIGIN` 完全一致）。
2. 首次部署时，全屏登录页会根据服务端返回的 `setup_required` 模式直接显示密码初始化表单；对应端点为 `POST /api/v1/owner/setup`，服务端使用 Argon2id 保存密码，并在成功响应中直接签发 Owner Session、设置 HttpOnly Cookie 和返回 CSRF Token，因此首次设置后不需要再单独登录，也不需要先进入工作台设置页。
3. 后续在新浏览器或 Session 过期后，使用设置好的密码登录，对应端点 `POST /api/v1/owner/session`。成功后同样写入 HttpOnly Cookie，Path 为 `/api`；CSRF Token 只驻留 JS 内存，写请求带 `X-CSRF-Token`。当前 `.env.example` 的 HTTP 调试值为 `OWNER_SESSION_COOKIE_NAME=owner_session`、`OWNER_SESSION_COOKIE_SECURE=false`；HTTPS 部署应配置 `__Secure_owner_session` 与 `true`。
4. 验证登录态：

```bash
# 部署机执行，把 Cookie 名和值换成浏览器实际值；Cookie 名使用 .env 中的 OWNER_SESSION_COOKIE_NAME
curl -s -o /dev/null -w '%{http_code}\n' \
  -H 'Cookie: <OWNER_SESSION_COOKIE_NAME>=<浏览器中的 Cookie 值>' \
  http://127.0.0.1:8092/api/v1/owner/session
```

返回 `200` 表示 Cookie 有效。若登录后仍 401，按此顺序排查：

- `OWNER_SESSION_PUBLIC_ORIGIN` 与浏览器地址栏是否**完全一致**（含协议、端口）。
- **HTTP 访问**：确认 `.env` 中使用 `OWNER_SESSION_COOKIE_NAME=owner_session` 和 `OWNER_SESSION_COOKIE_SECURE=false`；HTTPS 则使用 `__Secure_owner_session` 和 `true`。不要只根据 Compose 的回退默认值判断实际 Cookie，最终以部署容器环境变量为准。
- 若设了 `OWNER_SESSION_RESET_REQUIRED=true`，会强制重置密码，按页面提示重设。

## 6. 准备真实 PIT 事实数据

Data Migration V3 会为尚无当前策略的四类 Quant 内部数据访问能力建立基础策略（日线、交易状态、盘口、涨跌停池），无需再通过 Owner 页面手工发布；已有策略（包括自定义版本和已撤销版本）保持原样，不会被基础策略覆盖。基础策略仅允许 `quant` 服务主体且要求 `data:read`；日线用途为 `quant_analysis` / `risk_review`，其余三类仅允许 `risk_review`。后续 Owner 发布的新版本或撤销状态不会被服务重启覆盖；只有清空数据库并重新执行完整 Migration 时，才会为缺失策略重新建立初始基线。

当前代码已把两类关键事实准备收进 Run 创建链路，避免依赖用户手工先点某个数据查询页面：

### 6.1 交易日历与日线

- WebUI 加载最近已收盘交易日时，Data 会查询覆盖最近 180 个自然日的交易日历，并将不可变 PIT 版本写入 MariaDB。180 天覆盖 `quant.research` Trend 最长 120 自然日窗口。
- Data 日线读取采用「先读 MariaDB、只补缺失交易日」：库内完整覆盖时不请求 Provider；部分覆盖时只请求缺失交易日区间并合并落库。库内数据不自洽、日历不可用或增量补齐失败时，才回退原 Provider 全量读取路径。
- Run 的 `SystemAsOf` 必须晚于本次日历版本的 `SystemObservedAt`；PIT 读取不会改用实时日历补洞。若数据库未配置、迁移未完成或不可变日历写入失败，Quant Stage 会按 PIT 缺失/质量门禁阻断，不会用工作日估算伪造有效交易日历。

### 6.2 Risk 交易状态事实

- 创建包含 `quant.risk` 的 Run 时，Server 会在调用 Researchflow CreateRun Application、采样 Run `SystemAsOf` 之前，调用 Quant Bootstrap 的预准备入口。它会按当前配置尝试准备交易状态、涨跌停池；实时盘口只在目标交易日为当前上海日期时尝试准备，历史日期会跳过当前盘口接口。
- 预准备是数据预热，不是 Run 成功的前置条件。Provider 未启用、凭据缺失或采集失败时，Server 记录结构化警告并继续创建 Run；后续 Risk Stage 再通过正式授权读取链核验事实、来源时间和质量，并给出实际的缺失原因/风险结果。不要把预准备日志警告直接等同于 Run 创建失败，也不要把 Run 创建成功理解为 Risk 已通过。
- 已持久化事实可以复用，但最终是否可用于本次 Run 由 Stage 按冻结的 `SystemAsOf` 与事实业务时间判断；`FetchedAt`、`RecordedAt` 等本地审计时间不能替代来源业务时间。
- 当前仓库的 Tushare `SecurityTradingStatusProvider` 提供历史简称、ST、停复牌、上市/退市和交易日事实。Tushare 默认关闭；只有确认账号具有相应权限后才配置 Token 并开启以下能力：

```dotenv
MARKET_DATA_TUSHARE_ENABLED=true
MARKET_DATA_TUSHARE_STOCK_BASIC_ENABLED=true
MARKET_DATA_TUSHARE_TRADING_CALENDAR_ENABLED=true
MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED=true
MARKET_DATA_TUSHARE_TOKEN=<你的 Tushare Token>
```

- 不要把 Token 写入仓库或提交到 Git。没有 Tushare 权限时保持开关关闭即可；Run 仍可创建，Risk Stage 会按实际可用事实给出降级、未知或失败结果，不会把缺失事实伪装成正常。
- Tushare 同时提供交易日历。BaoStock 日历可能带有上游时间戳未暴露的质量警告；是否可用于 Close Series 由当前 Data/Quant 的完整覆盖与质量规则决定。以 Stage 的 `calendar_quality`、`coverage_basis`、`trading_calendar_ref` 和 reason codes 为准，不要仅凭 Provider 名称预判成功或失败。

### 6.4 横截面研究独立授权策略（因子研究 Run 的前置条件）

横截面研究使用独立策略引用 `cross-sectional-research-access`，不会复用日线授权策略，也不会由 Migration 自动创建默认 allow。Owner 必须显式发布后，单日和多日期因子研究 Stage 才能读取 Data 快照。

当前 Server 提供 Owner Session API；WebUI 目前只有读取 helper，没有授权策略发布表单。因此首次部署需要通过已认证的 Owner API 客户端完成一次发布：

- 查询当前策略：`GET /api/v1/owner/data/cross-sectional-research-access-policy`。返回 404 表示尚未发布；其他错误不能当作“未发布”处理。
- 发布/更新策略：`POST /api/v1/owner/data/cross-sectional-research-access-policy/versions`，必须携带 Owner Session Cookie 和 `X-CSRF-Token`。
- 首次发布时 `expected_current_version` 使用 `null`；更新时必须使用刚查询到的 `policy_version`，避免覆盖并发更新。

首次发布可采用以下最小权限请求体（将 `effective_at` 替换为当前 UTC 时间；不要扩大主体、目的或 scope）：

```json
{
  "schema_version": "1.0.0",
  "expected_current_version": null,
  "policy_version": "cross-sectional-research-v1",
  "policy": {
    "schema_version": "1.0.0",
    "status": "approved",
    "allowed_subjects": ["principal:service:quant"],
    "allowed_purposes": ["quant_analysis"],
    "required_scopes": ["data:read"],
    "effective_at": "2026-12-28T00:00:00Z",
    "expires_at": null
  }
}
```

每次发布都必须使用新的唯一 `policy_version`（不能重用历史版本 ID）。发布成功后重新 GET，确认 `policy_ref`、`policy_version`、`status=approved`、主体、目的和 scope 均与上述最小权限一致。若策略已存在，不要用 `expected_current_version=null` 覆盖；先读取当前版本，再以其 `policy_version` 作为 `expected_current_version` 并生成新的版本 ID。此授权只允许 Quant 服务主体以 `quant_analysis` 目的读取，不应加入 Owner、其他服务主体或 Risk 等无关目的。

### 6.3 Risk 事实的自动预准备与历史边界

- 正常创建包含 `quant.risk` 的 Run 时，交易状态和涨跌停池会由 Quant 预准备入口自动尝试采集；无需先手工运行 CLI，也不需要通过页面发布授权快照。
- 盘口 Provider 当前只有实时读取能力。目标交易日是当前上海日期时才会自动尝试预采集；历史 Run 不会拿当前盘口冒充历史事实，Risk Stage 应明确报告历史盘口不可用。
- 预准备失败只写 Server 日志，不阻止 Run 创建。最终事实以 Risk Stage 的授权快照读取、PIT 校验和 Decision 为准。若 Stage 报告事实缺失，再根据 `fact_kind`、`symbol`、`trade_date`、Provider reason code 和 Data 诊断日志定位来源。
- `make limit-pool-collect` / `make order-book-collect` 仅作为人工排障或数据采集工具，不是 Run 的必经步骤；手工采集也不会自动签发授权快照，更不能证明历史 PIT 资格。

## 7. 端到端验收（按顺序，问题会逐层暴露）

1. **服务存活**：`curl -s http://127.0.0.1:8092/healthz` → 200。
2. **路由注册**：`curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{}' http://127.0.0.1:8092/api/v1/researchflow/runs` → 401。
3. **浏览器登录**：打开 WebUI，确认页面无报错、无旧 Analysis 请求（浏览器 DevTools Network 中不应出现 `/api/v1/analysis/`）。
4. **创建 Run**：输入标的 `600519.SH`，`asOfDate` 选择前面确认的最近已收盘交易日，提交后观察 Run 状态到终态。
5. **读取结果**：核对 Run、各 Stage 状态及各自 reason codes；若 Quant Stage 产生了可授权结果，再验证 `/results` 领域结果读取。`/results` 为空时先检查是否有成功/降级的 Quant 输出，不要仅凭数组是否为空判断 Run 是否创建成功。若本次使用 `complete_report` 模板且部署装配了报告投影器，再单独验证 `/result` 完整报告读取；摘要型模板不应期待完整报告。
6. **取消路径**：另建一个 Run，在排队/运行中取消，确认状态变为 cancelled。

判定：

- 第 2 步仍 404 → 回第 2、3 步（镜像版本或 `.env` 容量未生效）。
- 路由 401 但页面无数据 → 确认 WebUI 已部署含 Researchflow 迁移的代码（本次部署记录的精确 `repair_all` SHA）。
- Run 创建成功但没有预期的 Quant 结果 → 按 Stage 状态、诊断详情和 PIT/质量 reason codes 检查实际数据；不要把预准备日志或 `results[]` 空数组单独当作根因。
- 周末/节假日跑 Run 被门禁拒绝 → 检查 `asOfDate` 是否为已收盘交易日。

## 8. 停服窗口核验与清理旧数据结构

旧 Analysis 业务代码和 Migration 注册已从当前代码删除。旧表和历史 Migration 记录是否仍存在，取决于目标数据库此前应用过哪些版本；**先核验，后清理，不得直接执行未经核对的 DROP/DELETE 示例**。

先备份数据库：

```bash
mysqldump -u <user> -p <db> > before_analysis_cleanup_$(date +%Y%m%d).sql
```

在目标库执行只读核验：

```sql
SELECT TABLE_NAME
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = DATABASE()
  AND TABLE_NAME IN (
    'analysis_runs',
    'analysis_stage_events',
    'analysis_snapshots',
    'analysis_tasks'
  );

SELECT namespace, COUNT(*) AS migration_count
FROM platform_schema_migrations
WHERE namespace = 'analysis'
GROUP BY namespace;
```

若 Migration History 表不存在，先确认当前版本的 Migration 存储结构，不要直接执行第二条 SQL。核验旧表的外键和依赖后，仅清理实际存在且确认属于旧 Analysis 的对象；清理后重启 Server，并重新验证 Health、Owner Session 和 Researchflow 路由。

旧数据不迁移、不兼容。清理范围、执行时间、备份位置和结果必须记入部署验收记录。

## 9. 已知边界（非阻塞，但需知悉）

- **完整报告 Projector**：已由 Server 生产组合装配，LLM Provider 可选；无 LLM 路径也必须能产出规则结论与解释状态。代码装配完成不等于真实 Run 验收通过；仍需用目标环境的真实 PIT 数据完成完整报告生成与授权回读。
- **交易日语义**：契约层未传 `asOfDate` 时取 UTC 当天；周末/节假日跑 Run，risk 的 `trade_date` 会落在非交易日并被 Stage 门禁拒绝。页面应传入最近已收盘交易日。
- **数据可重建**：按仓库规则 16，表和数据可手动清空重建，无需保留历史逻辑数据。
