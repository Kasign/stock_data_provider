## 2026-12-18 feat/quant：QSR-003 因子研究应用用例推进

- 代码基线：`cbb6fdfc82b4211a42e965e838993bb174a6ae14`。
- 横截面 Snapshot 契约已从 `internal/quant/contract` 移至独立 `internal/quant/researchdata`，避免 `application -> contract -> application` 循环依赖；旧聚合契约的 `QuantPurposeCode` 引用新包常量。
- 新增 `application.CreateFactorResearchService`：因子代码预校验 → Data Snapshot Creator → 授权 Reader → PIT Rank IC 输入构建 → Rank IC → FactorResearch Payload → 现有 Quant Result Repository。
- 请求参数指纹包含因子、Universe、决策时间、研究截止、历史窗口、未来收益窗口、复权口径、字段和 Provider allowlist。
- 样本少于 3 只时持久化 `insufficient_sample` 且 RankIC=null；不支持因子在调用 Data 前拒绝；Data 失败和 Snapshot 身份不匹配不落结果。
- 应用用例测试覆盖成功持久化、样本不足、Data Reader 失败、SnapshotRef 不匹配、无效请求、取消 Context、空依赖、不支持因子预校验及 Snapshot 创建失败。
- Quant workflow run `50305086962` 在本记录时已通过 Go 格式、Quant 单测、MariaDB 集成和不可变结果持久化检查；Manifest Fuzz、Race、Vet 仍执行中。
- Go Test Suite run `50305086886` 的根模块 Go Test 仍执行中，Race/Vet 尚未开始；不可提前宣布全仓通过。
- 当前未完成：MarketData Snapshot 实现、Server Data Adapter、Researchflow Stage/Template/Output/Validation/Projector、研究定义服务端持久化与跨浏览器恢复、真实历史 PIT 数据验收。
- 下一步：完成 CI 后，跨模块接入需先获授权；本轮不修改 Data、Server、Researchflow 或 WebUI。


# Quant 模块卡点

## 2026-12-11 Risk 三类事实 Run 前预准备（代码已提交，自动验证通过）

- 真实 Run 中三个日线 Stage 成功，Risk 因涨跌停池采集发生在 Run `SystemAsOf` 之后约 0.97 秒而失败。
- 原因：`PrepareRunInputs` 只预准备交易状态，盘口和涨跌停池仍由 Worker 在 Stage 内首次采集。
- 现将订单簿和涨跌停池预准备 Port 接入 Quant Bootstrap；Server 的 Data Adapter 调用 Data 已有的 `PersistOrderBookFactsSnapshot` / `PersistLimitPoolFactsSnapshot`，只固化事实、不提前签发授权。Run 创建后，Stage Creator 按固定 `SystemAsOf` 复用快照并签发授权。
- 盘口是日内数据，Run 前预准备每次重新抓取；涨跌停池是交易日事实，按证券/交易日复用。普通来源错误只影响对应 Risk 事实，继续创建 Run。
- SHA `9c3a1a97573838003a5fe3978656785a784d306a`；自动化验证已通过，真实部署 Run 待复验。

- 最后核验：2026-12-11
- 代码基线：`1e6da9e4a738e8441d5b756fab5e9c1ab254ae66`
- 模块当前状态：[Quant 当前任务状态](../../quant/当前任务状态和进度.md)
- 模块任务范围：[Quant 模块总规划](../../quant/模块总任务规划和进度.md)

## 2026-12-10 Quant Result 读取链路简化（已完成）

- Quant Result 策略版本、策略快照、Owner 发布/撤销接口及策略管理审计已取消。
- Researchflow 先通过 Owner GetRun 完成 Run 资源归属检查，再由 Quant 校验该 Run 的 Stage Output 是否明确引用目标 result_id。
- Quant 读取并校验不可变结果记录的 Manifest、Fingerprint 和 Payload；不再查询策略表或生成策略授权证明。
- 保留精简的读取诊断；Risk 事实质量门禁不变。
- Quant 数据库按新 V1 基线清空重建，不兼容旧策略表。
- SHA `f4fb657d2174cc741c00e36894b49ca100dbea12` 的 Quant module validation、Required checks、Go test suite、Integration CI 全部 success；L3 真库 Run 关联结果读取通过。


## 已形成的代码能力

SMA20、Factor、Trend、Risk Stage 已进入 Server/Researchflow 生产组合装配。SMA20 与首批 Close-only Factor 复用已授权 Close Series Snapshot。RiskDecision 是独立领域风险判断，不等于 Run 状态；当前 `quant.risk` 尚未注册为 `gate_type=hard_risk`，Run 级硬门禁执行仍未启用。未来启用时不得被评分、LLM 或 UI 覆盖。

## 2026-12-09 分析任务日线准备缺口（代码与自动验证完成，真实 Run 待验证）

- 根因链路：Run 创建前原先只准备 Risk 交易事实；SMA20/Factor/Trend Worker 使用固定 `SystemAsOf` 做 PIT 读取，而 PIT Reader 不会触发 Provider 采集。行情页面当前 K 线不能证明对应历史版本已在 Run 的 `SystemAsOf` 前持久化。
- 当前修复：`PrepareRunInputs` 在 `CreateRun` 采样 `SystemAsOf` 前，按 Stage 参数合并同证券日线窗口，调用 Data 当前视图 Application Port 准备未复权日线；Risk 准备独立执行。普通准备失败不阻断 Run，最终由各 Stage PIT/质量/覆盖率检查给出自己的结果。
- 已增加针对窗口合并、不同证券、普通错误、超时及无效参数的测试；SHA `1e6da9e4` 的 Required Checks、Go Test Suite、Integration CI、Quant Module Validation 全部通过。真实 Run 仍未提供，不能把自动验证当作生产数据验收。
- 真实验收目标仍是：至少一个独立 Quant Stage 成功产出可读结果；不能以 Run 创建成功、预准备请求成功或某个 CI 通过替代。

## 2026-12-11 ARCH-008 AR-01：Run 内日线快照复用（第一阶段）

- SMA20、Factor、Trend 已通过同一个 Quant Bootstrap Run-scoped Creator 创建/复用 Close Series Snapshot；Stage Executor 将 `RunRef` 注入 Context。
- 同 Run、证券、SystemAsOf、Provider 集合相同，且已有快照的日期范围和 Limit 覆盖新请求时复用；不跨 Run 共享授权引用。并发兼容请求去重，缓存 3 小时过期、最多 256 个 Run。
- 测试覆盖覆盖范围复用、跨 Run/PIT 隔离、请求超范围、TTL 过期和并发去重；SHA `1e6da9e4` Quant Module Validation、Required Checks、Go Test Suite、Integration CI 全部通过。
- 当前仍未完成最大窗口预规划：窄请求先创建、宽请求后到仍会另建快照。后续需在 RunRef、SystemAsOf 和全部 Stage 参数同时可用的 Researchflow/Quant Run 边界增加窄化准备入口；不能以错误复用小窗口快照换取去重。

## 2026-12-10 覆盖率与 Risk 事实口径复核

- Data 日线准备门槛为 `ceil(min(ExpectedTradingDays, RequestedLimit) × 65%)`；Quant SMA20/Factor Registry 的 `MinimumCoverage=1.0`，要求完整覆盖 `min(ExpectedTradingDays, RequestedLimit)`。两者职责不同，不通过降低 Quant 门槛解决。
- `quant.risk` 当前实现的是**可交易性判断**，不是综合投资风险分析。普通 SMA20、Factor、Trend 只消费日线输入，不依赖停牌或退市状态；`quant.research` 中 Risk 是独立可选 Stage，失败/降级只影响自身结果，不阻止其他 Stage。
- 可交易性门禁的四项必需事实是风险警示、停牌、涨跌停和可成交量。停牌 unknown 不能判定为无停牌，也不能得到可交易 pass；它只影响 RiskDecision。退市 unknown 不是四项必需事实，不单独阻断；只有明确 `delisting_risk`/`delisting_period` 才进入 BlockingFacts。
- `report.research` 当前仍要求存在 Risk 结论，但接受 degraded Risk Stage 输出，因此交易状态事实不完整时可以明确输出降级/拒绝结论，而不是把 Data 输入缺口伪装成执行故障。盘口和涨跌停池仍需单独验证其真实来源与可用性。
- BaoStock 日线 `tradestatus=0` 可确认全天停牌；`tradestatus=1` 只表示当日发生过交易，不能证明盘中没有停牌。DATA-014 保持该语义，不猜测补值。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | Risk 事实输入的交易状态、涨跌停、可交易量及其 PIT 证据仍需完整验证 | Data / Quant / Researchflow | 真实数据、精确 system_as_of、来源版本和授权读取链通过 |
| P1 | Risk 规则目录、版本绑定和生产加载/发布边界需核实 | Quant | 明确权威规则源、缺失规则的 fail-closed 行为和审计证据 |
| P1 | Risk Provider 请求失败仍需区分事实缺失与执行故障 | Data / Quant | 保留原始依赖故障；按 Risk 规则 fail-closed，不伪装为正常结果 |
| P1 | Trend 算法语义、输入对齐和结果解释需闭环 | Quant | 完成 Trend 专项决议及契约/Schema/Golden/生产消费者核验 |
| P2 | Indicator Registry、生产 Facade 和消费者接线需逐项确认 | Quant / Researchflow | 每个能力具备真实输入、强类型结果、Registry、Schema/Golden 和调用方 |
| P2 | 通用 OHLC Decimal 能力受 DATA-CTR-005/007 等 deferred 契约约束 | Data / Quant | 按 PLAT-002 重新进入条件定点复核；不把 Close-only 路径扩张为通用能力 |

## 不可突破的规则

- Risk Gate 的拒绝/阻断不得被分数、LLM、报告 Projector 或 UI 覆盖。
- Run succeeded 不代表 RiskDecision allow。
- 缺少可信交易事实时按规则 fail-closed，不使用猜测值补齐。
- 未注册的 Payload 不得进入结果 Envelope。

## 证据入口

- [Risk 可交易性规则与 Run 级硬门禁边界](../../quant/09-risk-tradability硬门禁切片与前置.md)
- [Price Limit 事实闭环历史方案](../../quant/12-price_limit事实闭环方案与前置核实.md)
- [事实快照 as-of 历史决策分析](../../quant/18-事实快照as-of读取语义影响分析.md)
- [项目级契约登记簿](../../contract/PLAT-002-项目级契约冻结登记簿.md)

## Researchflow Stage Capability 迁移（2026-12-01）

- Quant Bootstrap 已新增统一 Researchflow 能力集合工厂，内部组装 SMA20、Factor、Trend、Risk 四类 Stage Adapter/Executor，并声明输出描述符、DailyBars Provider 资源清单及统一 `quant` / `data:read` 身份要求。
- Root 仍负责创建 Data→Quant 的 Snapshot/Facts DTO 桥、提供共享 Result Repository、时钟和 Risk Decision ID Generator；Quant Bootstrap 不直接依赖 Data Bootstrap 或 Platform Principal 类型。
- 无 Data 声明的 DailyBars Provider 时不返回 Quant 能力集合，维持原先四类 Stage 一起启用/一起不启用的行为。
- Quant 不维护自己的 Provider 支持清单（2026-12-06，DATA-010）：Data inventory 原样作为 ResourcePolicy 值暴露，任何在 Data 启用的 DailyBars Provider 都无需改 Quant 代码即可消费。
- 当前 Server 尚未切换消费该能力集合；四类 Stage 生产装配和 Runtime 身份 allowlist 仍在 Server，不能视为模块自包含已完成。能力集合测试尚未运行。

### Server 消费能力集合（2026-12-01 第二轮）

- Server Dispatcher 的 Quant Executor registrations 已改为消费 `quantbootstrap.ResearchflowCapabilities.Declaration()`；Quant Provider Inventory 也从声明读取。
- Server Runtime 不再维护 `isQuantStageCode` / `requiresQuantServiceIdentity` 白名单，而是按模块声明的 `ServiceIdentityRequirement` 对 PrincipalRef 和 RequiredScopes 做统一验证，并仅对声明了服务身份的 Stage 注入可信 Principal。
- Root 仍负责 Data→Quant Snapshot/Facts DTO 桥接和共享资源创建；Quant Bootstrap 内部组装 Stage Adapter/Executor。
- 尚未完成：Server 当前仍执行旧四个 Stage Composition 构造函数，重复创建一套未被 Dispatcher 使用的 Adapter/Executor，并从旧对象获取模板 Registry。必须继续移除这些重复装配并改为消费能力声明中的 OutputRegistry descriptors；之后补齐真实集成测试。
- 尚未执行任何 Go 格式化或测试验证，不能标记通过。

### Quant Server 重复 Adapter 清理（2026-12-01 第三轮）

- 四个 Server `newQuant*StageComposition` 构造函数不再创建 Adapter/Executor，只生成模板视图所需的 Output Registry/Provider 元数据；Dispatcher 执行路径只使用 Quant Bootstrap 能力集合里的 Executor。
- Owner Composition 的 News Stage 旧字段已改为 News ResearchflowCapabilities，清理 News 迁移后的旧字段引用。
- 待办：将模板元数据视图也改为消费 Quant 能力声明的 OutputRegistry descriptors，删除 Server 四类 Stage Composition 生产文件和未使用的 Executor wrapper，并把相应 Stage 行为测试迁入 Quant Bootstrap。当前未执行任何 Go 验证。

### Output Registry 统一消费（2026-12-01 第四轮）

- Quant Output Registry 现从 `ResearchflowCapabilities.Declaration().OutputRegistries` 统一构建，Server 不再通过四个独立 Descriptor 函数创建 Registry。
- 四个 Server Stage Composition 构造函数只生成模板视图，不再装配 Adapter/Executor/Registry。
- 下一步应把模板视图和四个单 Stage 模板及 quant.research 组合模板迁入 Researchflow Bootstrap 的模块能力消费路径，删除 Server Stage 专用生产文件；测试行为需迁至 Quant Bootstrap，保留 Server Root 装配集成测试。未运行测试/CI。

### Researchflow 能力投影统一入口（2026-12-01 第五轮）

- Researchflow Bootstrap 新增 `BuildModuleOutputRegistries` 和 `BuildModuleStageExecutorDispatcher`，Server 对 News/Quant 的 Registry 构建与 Stage Port Executor 适配不再各自实现。
- Quant Registry 查找改为显式错误处理，避免能力声明与模板视图不一致时静默传入 nil。
- 待办：模板集合、ResourcePolicy Inventory 的聚合与模板 preflight 仍留在 Server；需迁入 Researchflow Bootstrap 的统一构建流程。不能把当前状态认定为 Quant/Researchflow 解耦完成。
- 新增投影测试但未运行；所有 Go 验证仍待统一执行。

### 2026-12-01 Result Association 解析归属

- Quant Bootstrap 新增四类 Result-bearing Stage 的输出契约集合和 `ExtractResultID`，输出 DTO 解析回归 Quant 所有。
- Server Association 只读取 Quant 声明的 OutputEntry 并委托 Quant 解码 ResultID，不再复制四类 Stage Schema/Validator/Output DTO 解码规则。
- Run Owner 授权先行和 Quant GetResult 的当前策略复核未改变；本轮新增 Bootstrap Parser/Descriptor 测试，尚未执行。

### 2026-12-01 Stage 生产装配归属收敛

- Server 生产路径不再逐个创建 Quant Stage composition/Executor wrapper；Quant Adapter/Executor 仍由 Quant Bootstrap 能力工厂内部组装。
- Server 提供完整 Data DailyBars Provider inventory，Quant Bootstrap 原样暴露为 ResourcePolicy 值（2026-12-06 起不再筛选"支持的 Provider"），避免 Root 与 Quant 各自维护一份 allowlist。
- 原 Server Stage 文件现仅保留为测试辅助文件；Quant Stage 行为测试尚未整体迁入 Quant Bootstrap，仍需迁移并验证。
- Data Snapshot/Facts Port 与 Root DTO bridge 保留，属于合法跨模块连接，不列为实现泄漏。

### 2026-12-01 Result Association 归属完成（待验证）

- Quant Application 新增 `ResultAssociationVerifier` 和 `GetResultsForRun`；Stage 清单过滤、OutputRef/QualitySummaryRef 检查、ResultID 提取后读取结果等业务规则不再由 Server 实现。
- Quant Bootstrap 根据四类 Stage Output Descriptor 注入 ResultOutputContract 和 ResultID extractor；ResultID DTO 解析仍在 Quant 模块内部。
- Server 只提供 RunStageReader、StageOutputAssociationReader 适配器，并通过 Quant Bootstrap 构建 Application 用例。
- GetResultsForRun 只接收已通过 Researchflow Owner `GetRun` 授权的 Stage 集合；每个 Result 读取仍经过 Quant GetResult 的服务身份、当前策略和关联复核。
- 新增 Application 测试覆盖多 Stage、非成功 Stage 跳过、未知 Stage 跳过、重复 Stage、跨 Run、缺少引用、Output 读取和 Result 读取失败。未执行验证。


## 2026-12-02 Quant Result Association 收尾核验

- Quant Bootstrap 继续提供 Result Association Output Entries 与 ResultID 强类型解析；Quant Application 拥有 Run/Stage 关联验证和 Run 结果发现。
- 本轮修复了结构完整性校验顺序：必须先完整校验全部受支持 Stage，再读取任何 Output，避免重复 Stage Code、跨 Run Stage 等损坏聚合导致部分 Output 读取先发生。
- Server 的 Researchflow Run/Stage Adapter 对聚合身份不一致返回 Quant 公共契约中的 `ErrInvalidStoredRecord`；Server 不直接导入 Quant Application。
- 代码提交：`0d43084c1b844356ba03fe8e90c106a80356eec2`、`79aa239cf4b736eee06878c944b296edf3a77b2f`。最新验证仍在运行，ARCH-004 不关闭。


## 2026-12-02 Result Association 复审

- Quant Application 的关联发现现分成“完整 Stage 集合结构校验”和“逐项 Output 读取”两阶段；损坏的 Run/Stage 集合必须在任何 Output 读取前失败。
- Server 适配保留持久化 Stage 自身的 RunRef，不再把 Run 聚合的 Ref 覆盖到所有 Stage；跨 Run Stage 回归测试曾捕获该错误。
- Quant 公共 `contract` 暴露 `ErrInvalidStoredRecord`，Server 不直接依赖 Quant Application。
- 当前 HEAD `c4e329d86fec655d1283ad4f891e418715088c38` 的 gofmt、依赖边界、Vet 已通过；全量测试仍在执行。ARCH-004 不关闭，等待最新 SHA 完整验证。


### 2026-12-02 Quant Stage 行为测试迁移续记

- 已迁入 Quant Bootstrap：Factor 5 项、SMA20 4 项、Trend 4 项、Risk 5 项 Stage Executor 行为测试。
- 迁移后这些测试直接构造模块 Stage Executor，并使用 Researchflow Stage Port 请求/结果；不再经 Server 的测试包装器执行。
- Server 仍保留 Quant Workflow Template、参数 Schema、Dispatcher、Output Registry 全局版本和 Result Association 测试。下一步逐项判断：模板/Schema/Applicability 归 Researchflow；Quant Result Output DTO、身份提取和 Stage 清单归 Quant；Root 注册与跨模块访问顺序归 Server。
- 最新 HEAD 8101acf 的 Required checks、Go test suite、Integration CI、Quant module validation 尚待最终结果。


## 2026-12-05 QNT-FAIL-001：失败原因可诊断化（已修复，待环境复验）

- 现象：一次 Run 同时出现 `quant_sma20/factor/trend/risk_execution_failed`。`internal/quant/bootstrap/researchflow_executor.go` 的兜底分支只产出该码，底层 error 既不落日志也不进结果，无法区分输入缺口与基础设施故障。
- 输入原因精确化：Data `marketdata/app` 新增 `CloseSeriesInputError`（pit / quality / calendar / coverage / bars_below_minimum），`BuildDailyBarsCloseSeriesInput` 按缺口返回并经 `marketdata/contract` alias 公开；`quant/stage` 新增 `closeSeriesInputNotApplicable()`，SMA20/Factor/Trend 在 Data 快照创建失败处映射为 `application.InputNotApplicableError`，Executor 因此投影出 `quant_*_input_*` 精确码。
- 可观测性：四个 Executor 的失败统一经 `quantStageFailed()`，把 `stage_code/reason_code/run_ref/stage_ref/attempt_ref/correlation_id/error` 写入 `slog`；对外 reason code 仍限定在冻结枚举内，不泄漏内部错误文本。
- 未覆盖：risk 的 trading-status / order-book / limit-pool 快照创建失败仍投 `quant_risk_execution_failed`，本轮只补日志；非输入原因（DB、契约不一致、provider 不支持）保持原错误，不做猜测归类。
- 验证：新增 Data 分类表测试、Quant 映射测试、Executor 日志与 reason 不泄漏测试；变异绕过映射可使测试全红。`go test ./internal/quant/... ./internal/marketdata/... ./internal/server/...` 通过；CI 记 `not_run`。

## 2026-12-05 QNT-FAIL-002：PIT 读取缺口分类（已修复，待环境复验）

- 现象：QNT-FAIL-001 的日志改造生效后，四个 Stage 仍失败，但底层 error 已可见。日线三 Stage 为 `read PIT daily bars … no coherent daily-bar revisions / stored bars do not contain a source-coherent normalized series`，risk 为 `read PIT trading status … no usable security-trading-status revision`。
- 归因：错误在 Snapshot Creator 的 PIT 读取阶段产生，上一轮在 `BuildDailyBarsCloseSeriesInput` 的分类未被触达；同时 Provider 日志报 `netease … DNS resolution failed`，说明行情未落库是上游主因。
- 修复：PIT 缺口哨兵下沉 `marketdata/app`（`ErrDailyBarsPITNotFound` / `ErrTradingStatusPITNotFound`），`service` 哨兵改别名；`application` 分类为 `CloseSeriesInputError` / 新增 `TradingFactsInputError`；Quant 新增 `ReasonInputTradingFactsUnavailable`，Risk Stage 接入，Risk Executor 增加 `quant_risk_` 映射分支。
- 未覆盖：order-book / limit-pool facts 的 PIT 缺口仍走 `quant_risk_execution_failed`（无现场证据）；DNS/网络/DB 故障不算输入缺口。
- 验证：`go test ./internal/...` 全绿；变异验证（绕过分类、移除 risk 分支）均先红后绿；CI 记 `not_run`。


## Quant Research 前置卡点（QSR）

- QSR-002 是 Quant 内部纯算法任务，可独立完成，不需要 Data、Researchflow 或 WebUI 接入。
- QSR-003 的 Quant 消费协议已在 `internal/quant/contract/research_snapshot.go` 和 `doc/quant/依赖/02-Quant与MarketData横截面研究数据协议.md` 定义。当前按用户要求，Quant 侧先假定 MarketData 后续提供历史证券池/成分及横截面 PIT 能力；Data 实现和真实数据验收由后续 MarketData 专项完成。在 Data 能力真实落地前，不得将 Quant 研究链路标记为生产可用。
- QSR-006 在进入真实回测前，必须核实 OHLC Decimal、复权、交易日历、停牌、涨跌停、历史证券状态和交易制度事实。现有 Close-only 因子输入不能替代这些回测事实。
- QSR 任务状态和完成条件只以 `doc/quant/模块总任务规划和进度.md` 为准。


## QSR 研究数据持久化约束（新增）

- 研究定义、策略版本、研究运行记录、研究结果和回测账本必须由服务端持久化；浏览器只负责编辑和展示，localStorage/IndexedDB/缓存不能作为唯一数据源。
- QSR-003/004/005/007/008 必须复用现有 Quant Storage、Quant Result Repository/Manifest/Envelope 和 Researchflow Run/Stage Output 关联；如发现现有链路无法承载某项数据，再提出最小必要扩展，不新建第二套结果仓库或运行状态机。
- 策略定义版本 append-only；单次参数实验作为 Run 输入保存，不因参数变化无意义地创建策略版本。
- 结果需保留 SnapshotRef、历史证券池/数据版本引用、策略/规则/算法版本和质量状态。行情与财务原始事实继续归 Data 管理，不在策略定义中复制。
- 更换浏览器、清理缓存或更换设备后，必须能从服务端恢复研究定义、历史运行及结果；持久化失败不得显示为研究成功。
- 本约束已纳入 `doc/quant/策略与因子研究规划.md` 和 Quant 总任务表；具体数据库 Schema/Migration 仍按真实消费者在 Quant 范围内定点设计，跨模块修改需先确认授权。


## QSR-003 历史证券池与横截面 PIT 能力历史核验（feat/quant @ 10682a9）

- Data 当前 StockUniverse 由 BaoStock/Eastmoney 获取最新目录，不是历史证券池快照；BaoStock 目录按最近交易日请求、进程内缓存 6 小时、排除北交所，并将 TotalIsLowerBound 标记为 true。
- MarketStocks 仅提供当前证券目录上的实时行情概览，不能作为历史 DecisionAsOf 的证券池。
- Data 已有公司行动/复权因子来源 AvailableAt 历史版本及单证券交易状态 PIT，但当前核验未发现可证明指定历史日期全市场上市/退市证券全集或历史指数成分的闭环。
- Close Series Snapshot 是单证券 Close-only 输入，不等于横截面 PIT 数据服务，也不满足完整回测 OHLC 输入。
- 当时基线缺少历史全市场证券池闭环；本轮用户明确要求先按 Data 将补齐该能力处理，因此 Quant 已转向冻结消费协议。该历史核验不等于当前 Data 实现状态已变化。
- 当前代码修改范围仍限定为 `internal/quant/**`；本轮不修改 Data。MarketData 后续按协议独立实现并在 Server 侧接入。
- Quant 现有 Quant Result Repository 可服务端保存已注册类型的不可变结果，但 strategy/backtest/evaluation 尚未注册强类型 Payload；策略定义也没有独立持久化 Repository。后续策略定义在 Quant Storage 内做最小追加式存储，不能复活旧 Owner 发布/撤销管理体系。


## QSR-003 Quant / MarketData 协议冻结（feat/quant，2026-12-18）

- Quant Contract 新增 `ResearchDataSnapshotCreator` / `ResearchDataSnapshotReader`，通过 Server Data Adapter 对接 MarketData Application Port；Quant 不 import MarketData，Data 不依赖 Quant。
- 请求统一描述历史证券池、DecisionDate、DecisionAsOf、ResearchSystemAsOf、历史特征窗口、未来标签窗口、复权口径、必需字段和 Data Provider allowlist。
- Data 返回单一不可变横截面 Snapshot，包含完整证券成员列表、每证券 FeatureBars / OutcomeBars、精确 Decimal Evidence、业务可用时间、来源引用、质量原因和同一交易日历引用。
- FeatureBars 只允许 TradeDate <= DecisionDate 且 BusinessAvailableAt <= DecisionAsOf；OutcomeBars 必须 TradeDate > DecisionDate 且 DecisionAsOf < BusinessAvailableAt <= ResearchSystemAsOf。FeatureAdjustmentBasis 与 OutcomeAdjustmentBasis 分离，调整参考日分别为 DecisionDate 和 OutcomeEndDate；OutcomeBaseClose 按 OutcomeAdjustmentBasis 与未来终点价格配对，防止未来公司行动调整泄漏进特征。非 none 复权口径必须固定 Snapshot 级算法版本。采集/入库/观察时间只作审计。
- 每个历史证券池成员都必须保留一条证券记录；缺行情不得静默删股。全 A 股/指数股票池要求 UniverseComplete=true，显式证券清单逐个返回。
- Quant 消费端 `research/factor.BuildRankICInput` 已复用三项已发布 Decimal Factor，按连续且实际交易的历史日线构建因子值，使用 OutcomeBaseClose 与未来终点价格计算收益，并保留被排除证券的 reason code；`factor.DecimalReturn` 复用 scale=12、half-even。
- 第一版一个 Data Snapshot 对应一个 forward horizon，避免不同收益终点误用相同的公司行动调整基准。多窗口研究分别创建 Snapshot/研究输入。
- Data 实现、Server Adapter、Researchflow Stage、FactorResearch 强类型 Result Payload/持久化和真实 PIT 数据验收尚未完成；Quant 侧协议与纯算法不代表生产研究已可用。
