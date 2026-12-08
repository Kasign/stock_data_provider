# Researchflow 部署启用与数据预采集操作清单（逐步执行版）

> 适用环境：部署机 `192.168.3.101` 上的 Root Server 单入口（docker-compose，web:8093 → server:8092）。
> 责任边界：本文所有步骤由**用户在部署机执行**；代码侧旧 Analysis 删除与 WebUI Researchflow 迁移已完成并通过 CI，无需再改代码。
> 更新日期：2026-12-07。部署地址和容器名按当前目标环境确认；配置项以当前分支的 `.env.example`、Compose 文件和 Server Config Loader 为准。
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

注意：当前契约**没有 Run 列表路由**（`GET /api/v1/researchflow/runs`）。支持创建、按 Run Ref 查询、取消和条件注册的授权结果读取。这里使用未认证 POST 探测，避免把不存在的列表操作当作服务探针。登录态请用第 5 步的 `GET /api/v1/owner/session` 判断。

## 5. 浏览器登录 Owner Session（首次需设置密码）

Owner Session **没有默认用户名/密码**，身份固定为 `owner`。首次部署流程：

1. 浏览器打开 `http://127.0.0.1:8093`（必须与你配置的 `OWNER_SESSION_PUBLIC_ORIGIN` 完全一致）。
2. 进入页面「设置 → 安全与备份」，首次访问会引导设置 owner 密码；对应端点 `POST /api/v1/owner/setup`，服务端用 Argon2id 存储（参数即第 3.2 节三项）。
3. 用刚设置的密码登录，对应端点 `POST /api/v1/owner/session`。成功后写入 HttpOnly Cookie（默认名 `__Secure-owner_session`，Path `/api`）；CSRF token 只驻留 JS 内存，写请求带 `X-CSRF-Token`。
4. 验证登录态：

```bash
# 部署机执行，把 Cookie 名/值换成浏览器实际值（HTTP 环境按第 3.2 节改名后为 owner_session）
curl -s -o /dev/null -w '%{http_code}\n' \
  -H 'Cookie: owner_session=<浏览器中的 Cookie 值>' \
  http://127.0.0.1:8092/api/v1/owner/session
```

返回 `200` 表示 Cookie 有效。若登录后仍 401，按此顺序排查：

- `OWNER_SESSION_PUBLIC_ORIGIN` 与浏览器地址栏是否**完全一致**（含协议、端口）。
- **HTTP 访问必须改 Cookie 配置**：见第 3.2 节末尾的 `OWNER_SESSION_COOKIE_SECURE` / `OWNER_SESSION_COOKIE_NAME`；默认的 `__Secure-owner_session` + Secure=true 在 HTTP 下会被浏览器拒绝，表现为“登录成功但一刷新就掉线”。
- 若设了 `OWNER_SESSION_RESET_REQUIRED=true`，会强制重置密码，按页面提示重设。

## 6. 准备真实 PIT 事实数据

Data Migration V3 会为尚无当前策略的四类 Quant 内部数据访问能力建立基础策略（日线、交易状态、盘口、涨跌停池），无需再通过 Owner 页面手工发布；已有策略（包括自定义版本和已撤销版本）保持原样，不会被基础策略覆盖。基础策略仅允许 `quant` 服务主体且要求 `data:read`；日线用途为 `quant_analysis` / `risk_review`，其余三类仅允许 `risk_review`。后续 Owner 发布的新版本或撤销状态不会被服务重启覆盖；只有清空数据库并重新执行完整 Migration 时，才会为缺失策略重新建立初始基线。

当前代码已把两类关键事实准备收进 Run 创建链路，避免依赖用户手工先点某个数据查询页面：

### 6.1 交易日历与日线

- WebUI 加载最近已收盘交易日时，Data 会查询覆盖最近 180 个自然日的交易日历，并将不可变 PIT 版本写入 MariaDB。180 天覆盖 `quant.research` Trend 最长 120 自然日窗口。
- Data 日线读取采用「先读 MariaDB、只补缺失交易日」：库内完整覆盖时不请求 Provider；部分覆盖时只请求缺失交易日区间并合并落库。库内数据不自洽、日历不可用或增量补齐失败时，才回退原 Provider 全量读取路径。
- Run 的 `SystemAsOf` 必须晚于本次日历版本的 `SystemObservedAt`；PIT 读取不会改用实时日历补洞。若数据库未配置、迁移未完成或不可变日历写入失败，Quant Stage 会按 PIT 缺失/质量门禁阻断，不会用工作日估算伪造有效交易日历。

### 6.2 Risk 交易状态事实

- 创建包含 `quant.risk` 的 Run 时，Server 在调用 Researchflow CreateRun、固定 `SystemAsOf` 之前，调用 Quant Bootstrap 的 Run 输入预采集 Port；由 Data 采集并持久化交易状态事实。
- 已结束的历史交易日优先复用 MariaDB 中已持久化、核心事实完整且 `SystemObservedAt` 不晚于当前时点的 PIT 版本；不完整版本不会被当作完整缓存，才继续请求 Provider。
- 当前仓库只有 Tushare 实现完整的 `SecurityTradingStatusProvider`（历史简称、ST、停复牌、上市/退市和交易日事实）。默认 Provider 配置关闭 Tushare；要启用 Risk 事实预采集，部署环境必须配置 Tushare Token，并开启以下能力：

```dotenv
MARKET_DATA_TUSHARE_ENABLED=true
MARKET_DATA_TUSHARE_STOCK_BASIC_ENABLED=true
MARKET_DATA_TUSHARE_TRADING_CALENDAR_ENABLED=true
MARKET_DATA_TUSHARE_SECURITY_TRADING_STATUS_ENABLED=true
MARKET_DATA_TUSHARE_TOKEN=<你的 Tushare Token>
```

- 不要把 Token 写入仓库或提交到 Git。缺少 Token、未启用能力或 Provider 返回不完整事实时，Run 创建预采集会明确失败；不会伪造正常状态，也不会创建一个注定因 Risk 事实缺失而 partial 的 Run。
- Tushare 同时提供完整日期覆盖的交易日历。若只启用默认 BaoStock 日历，BaoStock 日历虽覆盖完整自然日，但质量仍带有上游时间戳未暴露的降级证据；在没有可用 Tushare 日历时，不能据此保证 Quant 的严格日历质量门禁通过。

### 6.3 仍需手工准备的 Risk 输入

涨跌停池与五档盘口仍需确认目标日期/实时窗口有真实数据。当前相关 Worker 默认关闭，部署验收仍按 CLI 采集：

```bash
TRADE_DATE="YYYY-MM-DD"  # 最近已收盘交易日
cd <SRC_DIR>
make limit-pool-collect ARGS="-symbol 600519.SH -trade-date $TRADE_DATE"
make order-book-collect ARGS="-symbol 600519.SH"
```

执行前确认 Server Migration 已完成、`DB_DSN` 指向目标 MariaDB，且 Eastmoney/BaoStock 等相应 Provider 能正常访问。命令只采集真实数据，不生成授权快照；Risk Stage 仍通过 Data Snapshot Creator 和授权 PIT Reader 消费数据。

## 7. 端到端验收（按顺序，问题会逐层暴露）

1. **服务存活**：`curl -s http://127.0.0.1:8092/healthz` → 200。
2. **路由注册**：`curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{}' http://127.0.0.1:8092/api/v1/researchflow/runs` → 401。
3. **浏览器登录**：打开 WebUI，确认页面无报错、无旧 Analysis 请求（浏览器 DevTools Network 中不应出现 `/api/v1/analysis/`）。
4. **创建 Run**：输入标的 `600519.SH`，`asOfDate` 选择前面确认的最近已收盘交易日，提交后观察 Run 状态到终态。
5. **读取结果**：状态为 `succeeded` / `partial` 后，结果区应显示授权领域结果，并明确标注“非完整研究报告”；`results[]` 不应为空。
6. **取消路径**：另建一个 Run，在排队/运行中取消，确认状态变为 cancelled。

判定：

- 第 2 步仍 404 → 回第 2、3 步（镜像版本或 `.env` 容量未生效）。
- 路由 401 但页面无数据 → 确认 WebUI 已部署含 Researchflow 迁移的代码（本次部署记录的精确 `repair_all` SHA）。
- 能创建 Run 但 `results[]` 为空 → 回第 6 步检查预采集与 PIT 数据。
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
