# Quant 与 Researchflow 因子研究交互协议

## 1. 目标与边界

本协议定义 QSR-003 单日因子研究、QSR-004 多日期因子研究接入 Researchflow 时的消费边界。本文区分 Quant 已实现的应用能力与尚未完成的跨模块生产接线；自动化测试通过不代表真实 Data/Researchflow 闭环已完成。

职责固定：

- Researchflow：Run/Attempt/Stage 生命周期、调度、参数输入、Stage Output 关联和报告投影。
- Quant：横截面输入校验、因子计算、Rank IC/分组收益统计、强类型 Payload/Manifest 和 Quant Result 持久化。
- MarketData：历史证券池、PIT 行情、交易日历、复权事实、Snapshot/BatchSnapshot 持久化及授权读取。
- Server：组合根，负责 MarketData→Quant Adapter、Researchflow/Quant/MarketData 依赖注入及 API 暴露。
- WebUI：提交研究参数并查询服务端 Run/Result，不保存权威研究状态。

Quant 不建立第二套 Run/Attempt 状态机或结果仓储；Researchflow 不复制 Quant 计算结果作为权威数据；MarketData 不依赖 Rank IC、分组收益等因子研究语义。

## 2. 当前实现状态

### 2.1 单日研究

Quant Application 已实现：

- 用例：`application.NewCreateFactorResearchService`。
- 结果类型：`factor_research`。
- Payload Schema：`3.0.0`。
- Go 定义：`internal/quant/result/factor_research_payload.go`。
- JSON Schema：`doc/quant/schema/QNT-CTR-007-factor-research-payload-3.0.0.schema.json`。
- Golden：`doc/quant/golden/result/factor-research-group-returns-3.0.0.golden.json`。

单日结果包含 RankICStatus、Rank IC、分组收益、TopBottomSpread、样本数和排除证券原因。RankICStatus 明确区分 `completed`、`undefined`、`insufficient_sample`；常量因子值/收益导致的数学不可定义不视为输入错误，保留样本及可计算的分组结果。分组数由请求显式提供，范围为 2–20，并参与参数指纹。TopBottomSpread 固定为高因子值组收益减低因子值组收益，不根据因子名称推断方向；相同因子值不拆组；空组收益为 null；收益使用十进制 12 位 half-even。

单日执行顺序：

1. 校验因子代码、分组数和 Snapshot 请求；不支持的因子在调用 Data 前拒绝。
2. 调用单日 Snapshot Creator 创建 PIT 快照。
3. 使用 Creator 返回的 SnapshotRef/AuthorizationRef 调用授权 Reader。
4. 校验快照身份及 PIT 输入，构建 Rank IC 与分组收益观察值。
5. 计算结果并通过现有 Quant Result Repository 持久化一条不可变结果。

单日结果状态综合 Rank IC 与分组收益两项：两项均完成才为 `completed`；两项均因样本不足而无法计算才为 `insufficient_sample`；一项完成而另一项不足、Rank IC 数学上不可定义或存在其他部分缺失时为 `insufficient_data`。Rank IC 样本数少于 3 时 RankICStatus 为 `insufficient_sample`、Rank IC 为 null；样本数达到 3 但 Rank IC 数学上不可定义时，RankICStatus 为 `undefined`，仍保存有效样本及可计算的分组结果。分组样本不足时保留固定分组结构，空组收益为 null。Data 创建或授权读取失败时不写入 Quant Result。

### 2.2 多日期研究

Quant Application 已实现：

- 用例：`application.NewCreateFactorResearchSeriesService`。
- 结果类型：`factor_research_series`。
- Payload Schema：`1.0.0`。
- Go 定义：`internal/quant/result/factor_research_series_payload.go`。
- JSON Schema：`doc/quant/schema/QNT-CTR-007-factor-research-series-payload-1.0.0.schema.json`。
- Golden：`doc/quant/golden/` 下对应 1.0.0 样例。

批次输入约束：

- 2–500 个严格升序的决策日期。
- 所有日期使用一致的 Universe、HistoryStartDate、ResearchSystemAsOf、未来收益窗口、复权口径、必需字段和 Provider allowlist。
- Data 原子创建一个父级 BatchSnapshotRef；父级授权覆盖全部子快照。
- Quant 对批次只调用一次 Creator、一次授权 Reader；禁止循环调用单日 Port 拼接批次。
- Reader 必须返回完整且有序的子快照；子快照必须与请求日期、Caller、Purpose、ResearchSystemAsOf 和 TradingCalendarRef 对应。批次身份、授权或子快照绑定不合法时，整个批次失败关闭。

多日期结果规则：

- 每个决策日独立保留 RankICStatus、GroupReturnStatus、样本数、分组结果和排除原因。
- 逐日状态保留 `completed`、`undefined`、`insufficient_sample`、`insufficient_data`，不删除失败日期、不补零。
- IC 至少有两个有效决策日才生成序列汇总；汇总包括均值、样本标准差、正值比例和 ICIR。样本标准差为零时 ICIR 为 null。
- 分组收益先计算每个决策日内部的等权收益，再对有效决策日等权平均；不把所有证券-日期观测合并池化。每组和 TopBottomSpread 均保留有效日期数。
- Payload 保存逐日结果和可从逐日结果重新计算验证的汇总，不复制行情面板。
- Manifest 只引用父级 BatchSnapshotRef，不逐一暴露子快照引用。

### 2.3 生产接线状态

上述单日/多日期 Application、Payload、Schema、Golden、Manifest 和现有 Repository 持久化能力已在 Quant 模块实现。当前仍未完成的跨模块事项：

- MarketData 单日与批次 Snapshot 的真实 Adapter、持久化及授权读取。
- Server 对应依赖注入与组合。
- Researchflow Template 参数 Schema、Stage Executor、Result Validation、Stage Output Registry 和 Report Projector 接线。
- 真实历史 PIT 数据验收。
- WebUI/Server 查询入口及跨浏览器、跨设备的服务端恢复验收。

因此，本文中的交互流程是接入协议，不代表当前已有可运行的因子研究 Stage。Stage Code 可采用 `quant.factor_research` 与 `quant.factor_research_series`，但在 Researchflow Template/Registry/Executor/Projector 完成注册前，不得宣称已生产接入。

## 3. Run 输入与 PIT 时间语义

单日请求参数：

- `factor_code`：当前只允许已发布的 `ma20_distance`、`momentum_5d`、`momentum_20d`。
- `group_count`：分组数，2–20。
- `universe`：历史全 A、历史指数成分或显式证券清单；Universe 的历史完整性由 Data 证明。
- `decision_date`、`decision_as_of`：历史决策日期及决策时点。
- `research_system_as_of`：本次研究可使用的标签知识上界，不等于采集时间。
- `history_start_date`、`forward_return_trading_days`。
- `feature_adjustment_basis`、`outcome_adjustment_basis`。
- `required_fields`、`allowed_provider_codes`。

多日期请求使用相同研究参数，并将多个单日 Snapshot Request 作为一个 Batch Request 提交；不允许不同日期各自指定不同的研究截止时间或数据口径。

时间规则：

1. 因子特征只能来自 `TradeDate <= DecisionDate` 且 `BusinessAvailableAt <= DecisionAsOf` 的 FeatureBars。
2. 未来收益标签必须来自决策日之后的 OutcomeBars，且 `DecisionAsOf < BusinessAvailableAt <= ResearchSystemAsOf`。
3. 后采集的历史事实，只要其业务事实在 DecisionAsOf 前已产生/公开，仍可用于历史研究；FetchedAt、RecordedAt、SystemObservedAt 只作采集与审计记录，不能充当历史业务有效性门槛。
4. Outcome 数据绝不进入特征计算；未来窗口未完整结束或标签缺失时，不补零、不向前填充。
5. ResearchSystemAsOf 的北京时间日期不得早于 ForwardReturnEndDate；Data Snapshot 仍须逐条验证未来标签的 BusinessAvailableAt 不晚于 ResearchSystemAsOf。
6. 时间边界不明确、业务可用时间缺失或来源证据不足时，不得伪造时间或将采集时间替代业务时间；按输入缺失/不可验证处理。

## 4. Quant 执行与结果持久化协议

单日流程：

1. Researchflow 将 Run 时间边界和 Stage 参数交给 Quant 单日 Application。
2. Quant 调用单日 Snapshot Creator 创建一致的横截面 Snapshot，再调用授权 Reader 读取。
3. Quant 校验 Snapshot 身份、Purpose、证券池完整性、PIT、复权、Decimal Evidence 和质量。
4. Quant 计算 Rank IC 与分组收益，构造 `factor_research/3.0.0` Payload。
5. Quant 通过现有 Repository 持久化不可变 Manifest/Record。
6. Quant 返回 Result Manifest/ResultID；Researchflow 将 ResultID 写入对应 Stage Output。

多日期流程：

1. Researchflow 将多个决策日及统一研究边界交给 Quant Series Application。
2. Quant 调用 Data Batch Creator 原子创建批次，并使用父级 BatchSnapshotRef/AuthorizationRef 调用一次批量授权 Reader。
3. Quant 校验批次身份、子快照顺序和请求绑定，再逐日计算 Rank IC/分组收益及跨日汇总。
4. Quant 构造 `factor_research_series/1.0.0` Payload，通过同一个现有 Repository 持久化一条父级结果。
5. Quant 返回 Result Manifest/ResultID；Researchflow 将 ResultID 和必要的稳定关联信息写入对应 Stage Output。

两类结果均不复制行情或证券面板，只保存 SnapshotRef/BatchSnapshotRef。Manifest 的 SystemAsOf 必须与 Payload.ResearchSystemAsOf 一致；Period 必须等于未来收益窗口（例如 `1d`）；输入快照引用必须与 Payload 中的单个快照或父级批次引用一致。结果状态必须符合 Payload 中逐日统计状态，不能只依据 Stage 执行是否报错决定。

## 5. Stage Output、查询与报告投影

Researchflow Stage Output 只保存稳定关联信息：

- Quant ResultID。
- ResultType / PayloadSchemaVersion。
- SnapshotRef 或 BatchSnapshotRef（可从 Manifest.InputSnapshotRefs 投影）。
- Run/Stage 身份、执行状态及必要诊断引用。

Researchflow 不复制完整 Rank IC Payload，不重新计算或改写 RankIC/分组收益。报告投影读取并验证 Quant Result 后，展示因子、决策日期范围、未来收益窗口、样本数、Rank IC、IC 序列统计、分组收益、排除原因和质量状态。

结果查询沿用现有 Run 与 Stage Output 关联验证及 Quant Manifest/Fingerprint/Payload 校验；不得新增第二套 Result Repository 或 Run 状态。WebUI 通过 Server API 查询，服务端持久化是跨浏览器/设备恢复的权威来源。

## 6. 错误与降级语义

- 请求结构、因子代码、批次顺序或参数不合法：请求拒绝，不调用 Data。
- Snapshot 创建、授权读取、身份或 PIT 证明失败：该研究结果不写入 Quant Repository。
- 单个决策日样本不足、数据不足或 IC 不可定义：保留该日期及明确状态；不得伪造 Rank IC 或收益。
- 多日期批次身份、授权、交易日历或子快照绑定不一致：整个批次拒绝，不允许部分批次冒充完整结果。
- 结果 Payload/Manifest 不一致、指纹不匹配或 Schema 未注册：读取/持久化校验失败关闭。
- 可选数据缺失只能影响依赖该数据的计算项；不得为了提高成功率降低 PIT、授权或结果一致性校验。

## 7. 接入前验收清单

### Data / Server

- 单日与多日期 Snapshot Creator/Reader 均有真实持久化实现。
- 多日期批次原子创建，父级授权可完整读取有序子快照；不存在 Quant 循环创建单日快照的实现。
- 历史证券池、交易日历、复权和业务可用时间可追溯，且符合上述 PIT 规则。
- Server Adapter 不自行推导或伪造 Data 缺失的业务事实。

### Researchflow

- 为单日和多日期结果注册明确的 Template 参数 Schema、Stage Executor、Result Validator、Output Registry 和 Projector。
- Stage Output 仅保存结果关联，不复制 Quant 结果业务字段作为第二权威。
- Run/Stage 到 Quant Result 的关联可持久化、可查询、可诊断；跨浏览器查询不依赖浏览器本地存储。

### 真实验收

- 使用真实 Data 持久化快照和授权读取执行单日与多日期研究。
- 覆盖历史事实后采集但业务有效、未来标签未完整、个别证券缺失、空分组、IC 不可定义和多日期部分缺失等场景。
- 核对 Result Manifest、Payload、BatchSnapshotRef、逐日状态、跨日汇总和 Researchflow Stage Output。
- 自动化单测、MariaDB 集成和 CI 通过只证明对应自动化范围，不替代真实 Provider/PIT/Researchflow Run 验收。
