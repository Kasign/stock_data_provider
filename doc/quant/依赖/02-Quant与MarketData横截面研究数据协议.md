# Quant 与 MarketData 横截面研究数据交互协议

## 1. 协议目标与依赖方向

本协议服务于 QSR-003 因子研究数据用例，并作为后续 QSR-005 策略 Evaluator 的横截面输入基础。

依赖方向固定为：

```text
Researchflow Run / Stage
        |
        v
Quant Research Application
        |
        | Quant ResearchData Port
        v
Server Data Adapter
        |
        | MarketData Application Port
        v
internal/marketdata
```

- 横截面研究 Snapshot 的低层 DTO/Port 定义在 `internal/quant/researchdata`，不依赖聚合别名包 `internal/quant/contract`；Quant 不 import `internal/marketdata/**`。
- MarketData 不 import Quant，不感知因子、策略、Rank IC、Top N 或回测规则。
- Server 负责适配器实现、依赖注入、可信调用方身份传递和模块装配。
- Researchflow 负责 Run/Stage 生命周期和调度；Quant 不建立第二套任务状态机。
- Provider、Repository、缓存、HTTP DTO 均不得穿透 MarketData Application Port。

## 2. 一次研究对应一个一致的横截面 Snapshot

Quant 通过 `researchdata.ResearchDataSnapshotCreator` 创建快照，再通过 `researchdata.ResearchDataSnapshotReader` 读取授权快照。创建和读取分离，沿用当前 SMA/Factor 的 Data Snapshot 模式。

一次横截面研究请求必须只创建一份逻辑一致的数据面板，不能在 Quant 中循环逐证券调用 Data 并拼接结果。否则可能出现证券池版本、Provider 版本、交易日历和数据截止时间不一致。

请求 DTO：`researchdata.ResearchDataSnapshotRequest`。

单决策日使用上述单日 Port。因子 IC 序列等多决策日研究必须使用 `researchdata.ResearchDataSnapshotBatchCreator/Reader`，不能在 Quant 中循环调用单日 Creator/Reader 并把多次读取拼成一个批次。

批次请求 `ResearchDataSnapshotBatchRequest.Requests` 包含按 DecisionDate 严格升序排列的 2–500 个单日请求。各子请求可以有不同 DecisionDate/DecisionAsOf，但 Universe、HistoryStartDate、ResearchSystemAsOf、ForwardReturnTradingDays、复权口径、RequiredFields 和 AllowedProviderCodes 必须完全一致。批次不是多次单日请求的客户端聚合，而是 Data 一次性冻结的原子输入。

Data 创建成功返回一个父级 `BatchSnapshotRef + AuthorizationRef`。父级 Manifest 必须固定有序的子 SnapshotRef 清单、统一 ResearchSystemAsOf 和同一 TradingCalendarRef；授权必须覆盖整个批次及所有子快照。授权读取一次返回 `ResearchDataSnapshotBatch`，其 Snapshots 数量、顺序必须与请求一一对应，所有子快照必须共享 CallerRef、PurposeCode、ResearchSystemAsOf 和 TradingCalendarRef。任何一个子快照身份、历史证券池或日历版本不匹配，整个批次拒绝；单个证券的缺失行情仍按子快照 MissingReasons 表达。

Quant 只在批次读取成功后，才在内存中逐日构建因子观测和 IC/分组收益；Manifest.InputSnapshotRefs 只记录父级 BatchSnapshotRef，不把子快照伪装成多次独立输入。单日研究仍使用单日 Port。

核心字段：

- `Universe`：历史全 A 股、指定指数历史成分或显式证券清单三种范围。
- `DecisionDate`：北京时间交易日。
- `DecisionAsOf`：该决策时点，UTC 时间戳；其上海本地日期必须等于 DecisionDate。
- `ResearchSystemAsOf`：本次研究允许使用未来结果标签的知识上界，UTC 时间戳，不能早于 DecisionAsOf。
- `HistoryStartDate`：特征计算所需历史区间起点。
- `ForwardReturnTradingDays`：本次 Snapshot 对应的单个未来收益交易日窗口；Data 按同一交易日历确定 OutcomeEndDate。第一版一个 Snapshot 只对应一个 forward horizon；多窗口研究分别创建独立 Snapshot/研究输入，避免不同终点公司行动调整基准混用。
- `FeatureAdjustmentBasis` / `OutcomeAdjustmentBasis`：分别明确特征价格和未来标签价格口径，不允许不同证券或不同日期静默混用。OutcomeBaseClose 与 OutcomeBars 必须使用相同 OutcomeAdjustmentBasis。
- `RequiredFields`：明确需要的 OHLCV/成交额字段，字段集合规范排序。
- `AllowedProviderCodes`：可选来源限制。非空时 Data 只允许从指定来源取数；为空时由 Data 按自身配置和 fallback 选择来源。Quant 不硬编码 Provider 名单；无论是否指定限制，Data 返回的每条行情都必须保留真实 ProviderCode 和 SourceRef。

请求校验在 `internal/quant/researchdata` 内完成；Server Adapter 不得替 Quant 修改请求时间、股票池或数据字段。

## 3. 双时间边界：特征与未来标签严格分离

Data 返回的 `researchdata.ResearchDataSnapshot` 将数据分为两个独立数组：

### FeatureBars

- `TradeDate <= DecisionDate`，且只能读取到决策日已经完成的日线。
- Feature 日线与复权因子按 `DecisionAsOf` 做 PIT 读取；调整参考日固定为 DecisionDate（由 `FeatureAdjustmentReferenceDate` 回显）。不得用 DecisionAsOf 之后才可用的公司行动修订重算特征历史价格。
- 日线事实以交易日和收盘完成边界表达业务时间。当前 DailyBar 来源模型没有独立、可信的逐条发布时间字段，因此不伪造 `BusinessAvailableAt`，也不以 FetchedAt、RecordedAt、NormalizedAt 或 SystemObservedAt 代替业务时间。
- 只允许进入因子计算、策略规则和决策日横截面排名。事后补采不等于事后业务事实；只要日线交易日早于决策日且该日收盘在 DecisionAsOf 前已完成，后续补采仍可用于历史研究。
- FeatureBars 不得使用 ResearchSystemAsOf 读取，否则可能把决策之后出现的公司行动修订带入特征。

### OutcomeBars

- `TradeDate > DecisionDate` 且不晚于 Data 根据完整交易日历计算的 `OutcomeEndDate`。
- Outcome 日线与复权因子按 `ResearchSystemAsOf` 做 PIT 读取；只有完整交易日线可进入标签。ResearchSystemAsOf 必须晚于完整收益窗口结束，否则拒绝创建快照。
- 使用独立的 `OutcomeAdjustmentBasis`，调整参考日固定为 OutcomeEndDate（由 `OutcomeAdjustmentReferenceDate` 回显）；OutcomeBaseClose 必须是 DecisionDate 的收盘价按同一 OutcomeAdjustmentBasis、同一 OutcomeEndDate 重表达后的值，二者使用同一调整算法版本。
- 当前日线模型没有逐条业务发布时间字段；Data 以 TradeDate、完整日线准入规则和 ResearchSystemAsOf 截止范围证明标签不晚于研究知识边界，不得虚构秒级可用时间。
- OutcomeBars 与 OutcomeBaseClose 只允许 Quant 用于计算未来收益标签、分组收益和 Rank IC，不得进入特征值或策略决策输入。
- 如果未来窗口尚未完整结束、价格缺失或标签尚不可用，必须明确标记标签缺失/样本不足，不得补零或向前填充。

Feature 与 Outcome 在 DTO 层分离。身份 PIT 使用 DecisionAsOf；Feature 行情/复权使用 DecisionAsOf；Outcome 行情/复权使用 ResearchSystemAsOf。交易日历在 ResearchSystemAsOf 下对完整 Feature/Outcome 日期范围读取一次，用于冻结两段交易日列表。DailyBarsV2 每次读取内部返回的覆盖日历可能因 PIT 截止点不同而有不同 CalendarRef，不应错误要求这些内部覆盖引用彼此相等；Creator 应以完整范围的独立 TradingCalendarRef 作为面板日期依据，并检查每次日线覆盖证据有效、返回日期属于相应日期集合。Quant 仍须校验日期、身份和窗口边界；Data 的筛选不能替代 Quant 的输入门禁。

## 4. 历史证券池语义

Data 必须按 DecisionDate 返回当日有效的成员资格，而不是当前证券目录：

- 全 A 股范围包含 DecisionDate 当日已上市且属于 A 股范围的证券；后来退市的证券仍须保留。
- 指数范围按 DecisionDate 当时的成分关系确定，不能使用当前成分回填历史。
- 显式证券清单必须逐个返回；不属于该证券池、证券身份无法解析或无历史成员资格时，必须明确失败/拒绝原因，不能静默删除。
- 每个证券成员记录包含 SecurityID、Symbol、决策日成员状态和来源引用；历史证券池快照本身必须绑定 DecisionDate。无需为成员资格再强制上市/退市日期或额外的多层业务时间戳。响应证券按 Symbol 规范升序排列，SecurityID 与 Symbol 均不得重复；指数范围必须回显并匹配 IndexCode。
- 每只证券必须有一条 `ResearchSecurityPanel`。行情缺失、停牌或质量不合格时保留证券成员，使用空 Bars 和 MissingReasons 表达，不能从横截面分母中悄悄剔除。
- 全 A 股与指数成分研究要求 `UniverseComplete=true`。不完整股票池不得标记为全市场研究。
- 显式证券清单是用户主动限定的样本范围，不得在报告中表述为全市场或无幸存者偏差。

## 5. 日线事实与精度

`researchdata.ResearchDailyBar` 是 Data 到 Quant 的事实 DTO：

- OHLC、Volume、Amount 使用十进制字符串或 nil，不允许 float64。
- 每个存在的精确数值都应携带对应 `ResearchDecimalEvidence`，保留原始 token、来源小数位、协议精度和单位换算证据。
- 复权口径不是 `none` 时，Snapshot 必须回显 FeatureAdjustmentAlgorithmVersion / OutcomeAdjustmentAlgorithmVersion；每条日线的 AdjustmentAlgorithmVersion 必须与对应 Snapshot 级版本一致，OutcomeBaseClose 的调整算法版本必须与 OutcomeBars 一致。复权口径为 `none` 时，算法版本必须为空。
- 复权后的 BusinessAvailableAt 必须是原始价格事实和所使用公司行动/调整事实的最晚业务可用时间。FeatureAdjustmentReferenceDate 必须等于 DecisionDate；OutcomeAdjustmentReferenceDate 必须等于 OutcomeEndDate。
- 每条日线包含 TradeDate、SourceRef、ProviderCode、AdjustmentBasis、TradingStatus、QualityStatus 和 QualityReasons。当前 DailyBar 不提供可信的逐条 BusinessAvailableAt，不能由采集/入库时间推导；PIT 业务边界由交易日及完整收盘准入规则表达。
- FetchedAt、RecordedAt、SystemObservedAt 是可选审计字段，不能作为 PIT 过滤条件。
- 缺失值使用 nil；不能用 0 代表未知。
- TradingCalendarRef、FeatureTradingDates、OutcomeTradingDates 来自 ResearchSystemAsOf 下对完整日期范围的一次日历读取。Feature/Outcome 的 DailyBarsV2 覆盖评估因各自 PIT 截止点不同，内部 CalendarRef 可以不同；Creator 不应将这些覆盖引用误当成横截面主日历引用。
- Data 对来源选择、Provider fallback、来源质量和快照完整性负责；Quant 对因子输入要求和算法适用性负责。因子计算只使用 TradingStatus=`traded` 且质量为 valid 的 FeatureBars。

## 6. Snapshot 身份、授权和错误语义

创建成功返回 `researchdata.ResearchDataSnapshotReferences`（`SnapshotRef + AuthorizationRef`）。读取时必须由 Data 原子校验：

- SnapshotRef 对应的 Manifest、Payload 和指纹；
- AuthorizationRef 的调用方、Purpose、资源绑定和撤销状态；
- Purpose 固定为 Quant 研究用途；
- 返回 DTO 的 SnapshotRef、日期、时间边界、股票池范围必须与创建请求一致。

Quant 不签发 Data 授权，不绕过 Data Reader，也不自行解释授权状态。横截面研究快照使用独立策略引用 `cross-sectional-research-access`，不得复用 `dailybars-v2-access`；策略未发布或仓储不支持按该引用解析时必须拒绝创建/读取，不得回退到日线策略。`internal/quant/contract` 仍是现有 Application Port 的聚合别名包，不能被 `application` 反向导入；横截面研究 Snapshot 契约独立放在 `researchdata`，避免循环依赖。

错误处理：

- 授权无效、快照指纹不一致、DecisionAsOf/PIT 越界、全 A/指数股票池不完整、成员身份不一致：拒绝该次横截面研究输入。成员资格按决策日历史证券池快照证明，不再单独要求上市日期及成员业务时间戳。
- 个别证券行情缺失、停牌、字段缺失或质量降级：保留证券行和原因；由因子/策略研究规则决定该证券是否可参与具体计算，并在结果中披露样本数与缺失原因。
- OutcomeBars 不足：只影响对应未来收益窗口标签和评价样本，不得污染 FeatureBars。
- Data Snapshot 创建/读取/授权/持久化故障必须可诊断，不得伪装成“无数据”或生成成功结果。

## 7. 其他模块之间的结果协议

### Researchflow

- 每次因子研究、策略指定日评估或回测由一个 Researchflow Run 承载。
- 单日横截面研究使用 Run 的 DecisionDate/DecisionAsOf/ResearchSystemAsOf 创建单日 Snapshot；多决策日因子分析一次提交 Snapshot Batch 请求，并一次授权读取整个批次。
- Quant 在批次读取成功后可在内存中逐日计算，但不能逐日调用单日 Data Port 拼接批次，也不按每只证券创建 Stage。
- Stage Output 关联 Quant Result ID；读取仍验证 Run 与 Stage Output 的持久化关联。

### Quant Result / Storage

- 研究运行记录由 Researchflow 保存；研究结果由 Quant Result 保存；策略定义/版本是独立领域配置，不能伪装成 Quant Result。
- Manifest 的 InputSnapshotRefs 必须包含实际使用的 Data SnapshotRef。
- Result 保存策略/因子版本、参数指纹、算法版本、决策时间、质量状态和样本统计。
- 现有 FactorPayload 是单证券因子结果，不能直接装入横截面 Rank IC/分组收益研究结果。真实消费者出现时，应新增专用强类型 FactorResearch Payload/Schema/Registry；策略信号、回测和评估也分别使用明确的强类型 Payload，不能仅依赖 Manifest 类型白名单。
- 结果不可变、内容寻址；相同身份内容相同幂等，内容冲突拒绝。服务端持久化失败不能报告成功。

### Research / LLM

- Research 消费 Quant 的结构化研究结果、质量摘要和证据引用，组织解释与报告。
- LLM 可以解释结果，不得生成或覆盖 Rank IC、收益、排名、成交和绩效数值。
- 报告必须披露 DecisionAsOf、ResearchSystemAsOf、证券池范围、样本数量、缺失数据和质量限制。

### Server / WebUI

- Server 对外提供研究定义、运行历史和结果查询 API；WebUI 不直接访问 Data/Quant 内部端口。
- 策略定义、研究记录、结果和回测账本以服务端持久化为准。换浏览器、换设备或清理缓存后必须能重新查询。
- 浏览器本地缓存仅可优化体验，不得作为唯一数据源。

## 8. 当前协议边界与后续扩展

本协议覆盖单决策日横截面因子研究、策略指定日 Evaluator，以及多决策日因子分析所需的原子 Snapshot Batch 输入。Batch 只冻结同一证券池规则、研究截止时间、复权口径和交易日历下的多个决策日面板；它不声称已经解决完整回测的所有输入事实。

QSR-006 应在实际回测消费者确定后，补充或扩展同一 Snapshot 体系中的 OHLC Decimal、公司行动、交易状态、价格限制、成交量/流动性、交易日历和成交模拟所需事实。不得把本协议的日线输入直接等同于真实可成交的回测输入。

Data 模块后续实现时，以本文件和 `internal/quant/researchdata/research_snapshot.go`、`internal/quant/researchdata/research_snapshot_batch.go` 为 Quant 消费协议；批次必须由 Data 原子创建、父级授权和一次读取，不允许 Data 通过多次单日查询临时拼接；如需调整字段，应先同步协议和 Quant 消费者，不允许 Data 单方面改变语义。


## 9. Quant 消费端 Rank IC 输入构建

Quant 使用 `research/factor.BuildRankICInput` 将已校验的 Snapshot 转换为一个因子代码/单一未来收益窗口的 Rank IC 输入：

- 仅支持当前已发布的 `ma20_distance`、`momentum_5d`、`momentum_20d` 因子；不在本协议下私自增加未注册因子。
- 按交易日历取决策日之前最后 N 根连续交易日 Close，要求对应 bar 的 TradingStatus 为 `traded` 且质量为 valid；不连续、缺失或质量不合格时排除该证券，并记录 reason code。
- 因子可用时间取本次因子计算实际使用的全部 FeatureBars 的最大 BusinessAvailableAt。
- 未来收益以 OutcomeBaseClose 为基准，使用该 Snapshot 的 OutcomeEndDate 收盘价计算 `end / base - 1`；十进制中间运算精确，输出复用 Factor scale=12、half-even 舍入。
- ForwardReturnAvailableAt 取 OutcomeBaseClose 与标签终点事实 BusinessAvailableAt 的较晚者；必须严格晚于 DecisionAsOf，且不晚于 ResearchSystemAsOf。
- 不满足某证券条件时将其放入 Exclusions，不能静默删除。少于 3 个有效样本时，Rank IC 算法按其最小样本门禁拒绝计算。
- 本构建器仍是纯 Quant 计算，不负责 Data 快照创建/授权、Researchflow Run/Stage、结果持久化或 WebUI API；这些由后续 QSR-003 生产用例接线。
