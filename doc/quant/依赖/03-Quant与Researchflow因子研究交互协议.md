# Quant 与 Researchflow 因子研究交互协议

## 1. 目标与边界

本协议定义 QSR-003 的 Quant 因子研究能力如何由 Researchflow Run/Stage 调用，以及结果如何回到现有 Quant Result 持久化链路。它是待接入的消费协议，不代表当前已有生产 Stage。

职责固定：
- Researchflow：Run/Attempt/Stage 生命周期、调度、参数输入和 Stage Output 关联。
- Quant：横截面输入校验、因子计算、Rank IC 统计、FactorResearch Payload/Manifest 和 Quant Result 持久化。
- MarketData：历史证券池、PIT 行情、交易日历、复权事实、Snapshot 持久化和授权读取。
- Server：组合根，负责 MarketData→Quant Adapter、Researchflow/Quant/MarketData 依赖注入及 API 暴露。
- WebUI：只提交研究参数并查询服务端 Run/Result，不保存权威研究状态。

Quant 不建立第二套 Run/Attempt 状态机；Researchflow 不成为 Quant 结果存储 Owner；MarketData 不依赖 Rank IC 或因子研究语义。

## 2. Run 输入

建议首版 Stage 身份：
- Stage Code：`quant.factor_research`
- 结果类型：`factor_research`
- Payload Schema：`1.0.0`

上述 Stage Code 是本协议建议值，当前尚未注册到 Researchflow Template/Registry。

Run/Stage 参数应显式包含：
- `factor_code`：仅允许当前已发布的 `ma20_distance`、`momentum_5d`、`momentum_20d`。
- `universe`：历史全 A、历史指数成分或显式证券清单。
- `decision_date`、`decision_as_of`：历史决策日期和该日的决策时点。
- `research_system_as_of`：本次研究可使用的标签知识上界；不等于采集时间。
- `history_start_date`、`forward_return_trading_days`。
- `feature_adjustment_basis`、`outcome_adjustment_basis`。
- `required_fields`、`allowed_provider_codes`。

时间规则：
1. 因子特征只能来自 `TradeDate <= DecisionDate` 且 `BusinessAvailableAt <= DecisionAsOf` 的 FeatureBars。
2. 未来收益标签必须来自决策日之后的 OutcomeBars，且 `DecisionAsOf < BusinessAvailableAt <= ResearchSystemAsOf`。
3. 后采集的历史事实只要其业务事实在 DecisionAsOf 前已产生/公开，仍可用于历史研究；FetchedAt/RecordedAt/SystemObservedAt 不能作为历史业务有效性门槛。
4. Outcome 数据绝不进入特征计算；未来窗口未完整结束或标签缺失时，不补零、不向前填充。
5. ResearchSystemAsOf 的北京时间日期不得早于 ForwardReturnEndDate；Snapshot 仍须逐条验证未来标签的 BusinessAvailableAt 不晚于 ResearchSystemAsOf。

## 3. Quant 执行与持久化

预期执行顺序：
1. Researchflow 将 Run 的时间边界与 Stage 参数交给 Quant FactorResearch Application。
2. `application.CreateFactorResearchService` 调用注入的 `researchdata.ResearchDataSnapshotCreator` 创建一致的横截面 Snapshot，再调用 `ResearchDataSnapshotReader` 读取授权快照。
3. Quant 校验 Snapshot 身份、Purpose、证券池完整性、PIT、复权、Decimal Evidence 和质量。
4. 应用用例在请求 Data 前调用 `research/factor.ValidateResearchFactorCode` 拒绝不支持的因子；随后 `research/factor.BuildRankICInput` 为单因子/单未来收益窗口构建 Observation 与 Exclusions，Rank IC 算法执行统计。
5. Quant 构造 `result.FactorResearchPayload`，调用现有 `result.BuildRecord` 生成不可变 Manifest/Record，并通过既有 Repository.Save 持久化。
6. Quant 返回 Result Manifest/ResultID；Researchflow 将 ResultID 写入对应 Stage Output，建立 Run/Stage→Quant Result 的持久化关联。
7. 查询时沿用现有 Run 与 Stage Output 关联校验、Quant Manifest/Fingerprint/Payload 校验；WebUI 通过 Server API 查询。

Result Payload 不复制行情或证券面板，只保存 SnapshotRef。Manifest.InputSnapshotRefs 必须包含该 SnapshotRef。Manifest 的 SystemAsOf 必须等于 Payload.ResearchSystemAsOf；Period 必须等于 forward horizon；ResultStatus 必须与样本数及 RankIC 是否存在一致。

## 4. FactorResearch Payload 1.0.0

权威定义：
- Go：`internal/quant/result/factor_research_payload.go`
- Schema：`doc/quant/schema/QNT-CTR-007-factor-research-payload-1.0.0.schema.json`
- Result Type：`factor_research`
- Payload Schema Version：`1.0.0`

字段：
- `factor_code`、`snapshot_ref`、`forward_return_trading_days`
- `decision_date`、`decision_as_of`、`research_system_as_of`
- `forward_return_start_date`、`forward_return_end_date`
- `sample_count`、`rank_ic`、`exclusions`

统计语义：
- 样本数不少于 3 时必须有有限 RankIC，且范围为 [-1, 1]。
- 样本数少于 3 时 RankIC 必须为空，Manifest ResultStatus 使用 `insufficient_sample`。
- 排除证券必须保留 Symbol 和 reason_code，不允许静默丢弃。
- Exclusions 按 Symbol 升序且不可重复，保证 Payload 可复现。
- 当前首版只承载一个决策日、一个因子、一个 forward horizon 的 Rank IC 摘要；IC 时间序列、分组收益和稳定性指标由 QSR-004 增量扩展，不预先塞入大而全 Payload。

## 5. Stage Output 与报告投影要求

Researchflow Stage Output 应只保存稳定的关联信息：
- Quant ResultID
- ResultType / PayloadSchemaVersion
- SnapshotRef 或从 Manifest.InputSnapshotRefs 投影的输入引用
- Stage/Run 身份与执行状态

Researchflow 不应复制完整 Rank IC Payload，也不应重新计算/改写 RankIC。报告投影读取 Quant Result 后展示因子、决策日期、未来收益窗口、样本数、RankIC、排除原因和质量状态。

当前 Researchflow 的 Result Validation、Stage Output Registry 和 Report Projector 尚未注册 `factor_research/1.0.0`；接入前需核对其强类型 Payload Validator/Schema Descriptor 的既有扩展点，不能另建平行结果协议。应用用例对少于 3 只有效证券的横截面仍持久化 `insufficient_sample`，RankIC 为 null；Data 创建/授权读取失败不会写入 Quant Result。

## 6. 当前未完成项

- MarketData Creator/Reader 的真实实现和授权 Snapshot。
- Server Data Adapter 与 Quant Application 装配。
- Quant FactorResearch Application Facade（需要真实消费者后再确定，不为接口而接口）。
- Researchflow Stage Executor、Template 参数 Schema、Output Registry、Result Validation 和 Report Projector 接线。
- 研究定义的服务端持久化与跨浏览器/设备查询恢复。
- WebUI/Server 查询入口和跨浏览器恢复。
- 真实历史 PIT 数据验收。

自动化单测通过不代表上述生产接线或真实数据验收完成。
