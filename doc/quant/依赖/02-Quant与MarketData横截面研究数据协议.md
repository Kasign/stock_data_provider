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
        | Quant contract Port
        v
Server Data Adapter
        |
        | MarketData Application Port
        v
internal/marketdata
```

- Quant 只依赖 `internal/quant/contract` 中定义的接口和 DTO，不 import `internal/marketdata/**`。
- MarketData 不 import Quant，不感知因子、策略、Rank IC、Top N 或回测规则。
- Server 负责适配器实现、依赖注入、可信调用方身份传递和模块装配。
- Researchflow 负责 Run/Stage 生命周期和调度；Quant 不建立第二套任务状态机。
- Provider、Repository、缓存、HTTP DTO 均不得穿透 MarketData Application Port。

## 2. 一次研究对应一个一致的横截面 Snapshot

Quant 通过 `ResearchDataSnapshotCreator` 创建快照，再通过 `ResearchDataSnapshotReader` 读取授权快照。创建和读取分离，沿用当前 SMA/Factor 的 Data Snapshot 模式。

一次横截面研究请求必须只创建一份逻辑一致的数据面板，不能在 Quant 中循环逐证券调用 Data 并拼接结果。否则可能出现证券池版本、Provider 版本、交易日历和数据截止时间不一致。

请求 DTO：`contract.ResearchDataSnapshotRequest`。

核心字段：

- `Universe`：历史全 A 股、指定指数历史成分或显式证券清单三种范围。
- `DecisionDate`：北京时间交易日。
- `DecisionAsOf`：该决策时点，UTC 时间戳；其上海本地日期必须等于 DecisionDate。
- `ResearchSystemAsOf`：本次研究允许使用未来结果标签的知识上界，UTC 时间戳，不能早于 DecisionAsOf。
- `HistoryStartDate`：特征计算所需历史区间起点。
- `MaxForwardReturnTradingDays`：未来收益标签的最大交易日窗口；由 Data 按同一交易日历确定 OutcomeEndDate。
- `AdjustmentBasis`：明确复权口径，不允许不同证券或不同日期静默混用。
- `RequiredFields`：明确需要的 OHLCV/成交额字段，字段集合规范排序。
- `AllowedProviderCodes`：从 Data 当前可用来源清单传入，Quant 不硬编码 Provider 名单。

请求校验在 Quant Contract 内完成；Server Adapter 不得替 Quant 修改请求时间、股票池或数据字段。

## 3. 双时间边界：特征与未来标签严格分离

Data 返回的 `ResearchDataSnapshot` 将数据分为两个独立数组：

### FeatureBars

- `TradeDate <= DecisionDate`。
- 每条事实的 `BusinessAvailableAt <= DecisionAsOf`。
- 只允许进入因子计算、策略规则和决策日横截面排名。
- 事后采集不构成拒绝理由：只要业务事实在 DecisionAsOf 前已产生/公开，后来采集、入库的数据仍可用于历史研究。
- 采集、入库、归一化、系统观察时间只保留审计用途，不能代替 BusinessAvailableAt。

### OutcomeBars

- `TradeDate > DecisionDate` 且不晚于 Data 根据交易日历计算的 `OutcomeEndDate`。
- 每条事实的 `BusinessAvailableAt <= ResearchSystemAsOf`。
- 只允许 Quant 用于计算未来收益标签、分组收益和 Rank IC，不得进入特征值或策略决策输入。
- 如果未来窗口尚未完整结束、价格缺失或标签尚不可用，必须明确标记标签缺失/样本不足，不得补零或向前填充。

这两个集合在 DTO 层分离，防止未来数据误入特征计算。Quant 必须再次校验时间和身份绑定；Data 的筛选不能替代 Quant 的输入门禁。

## 4. 历史证券池语义

Data 必须按 DecisionDate 返回当日有效的成员资格，而不是当前证券目录：

- 全 A 股范围包含 DecisionDate 当日已上市且属于 A 股范围的证券；后来退市的证券仍须保留。
- 指数范围按 DecisionDate 当时的成分关系确定，不能使用当前成分回填历史。
- 显式证券清单必须逐个返回；不属于该证券池、证券身份无法解析或无历史成员资格时，必须明确失败/拒绝原因，不能静默删除。
- 每个证券成员记录包含 SecurityID、Symbol、上市/退市日期、决策日状态、成员资格业务可用时间和来源引用。
- 每只证券必须有一条 `ResearchSecurityPanel`。行情缺失、停牌或质量不合格时保留证券成员，使用空 Bars 和 MissingReasons 表达，不能从横截面分母中悄悄剔除。
- 全 A 股与指数成分研究要求 `UniverseComplete=true`。不完整股票池不得标记为全市场研究。
- 显式证券清单是用户主动限定的样本范围，不得在报告中表述为全市场或无幸存者偏差。

## 5. 日线事实与精度

`ResearchDailyBar` 是 Data 到 Quant 的事实 DTO：

- OHLC、Volume、Amount 使用十进制字符串或 nil，不允许 float64。
- 每个存在的精确数值都应携带对应 `ResearchDecimalEvidence`，保留原始 token、来源小数位、协议精度和单位换算证据。
- 每条日线包含 TradeDate、BusinessAvailableAt、SourceRef、ProviderCode、AdjustmentBasis、QualityStatus 和 QualityReasons。
- FetchedAt、RecordedAt、SystemObservedAt 是可选审计字段，不能作为 PIT 过滤条件。
- 缺失值使用 nil；不能用 0 代表未知。
- TradingCalendarRef、FeatureTradingDates、OutcomeTradingDates 必须来自同一快照读取和同一次日历评估，不得事后补查另一版本日历。
- Data 对来源选择、Provider fallback、来源质量和快照完整性负责；Quant 对因子输入要求和算法适用性负责。

## 6. Snapshot 身份、授权和错误语义

创建成功返回 `SnapshotRef + AuthorizationRef`。读取时必须由 Data 原子校验：

- SnapshotRef 对应的 Manifest、Payload 和指纹；
- AuthorizationRef 的调用方、Purpose、资源绑定和撤销状态；
- Purpose 固定为 Quant 研究用途；
- 返回 DTO 的 SnapshotRef、日期、时间边界、股票池范围必须与创建请求一致。

Quant 不签发 Data 授权，不绕过 Data Reader，也不自行解释授权状态。

错误处理：

- 授权无效、快照指纹不一致、DecisionAsOf/PIT 越界、全 A/指数股票池不完整、成员身份不一致：拒绝该次横截面研究输入。
- 个别证券行情缺失、停牌、字段缺失或质量降级：保留证券行和原因；由因子/策略研究规则决定该证券是否可参与具体计算，并在结果中披露样本数与缺失原因。
- OutcomeBars 不足：只影响对应未来收益窗口标签和评价样本，不得污染 FeatureBars。
- Data Snapshot 创建/读取/授权/持久化故障必须可诊断，不得伪装成“无数据”或生成成功结果。

## 7. 其他模块之间的结果协议

### Researchflow

- 每次因子研究、策略指定日评估或回测由一个 Researchflow Run 承载。
- Quant Stage 在执行时使用 Run 的 DecisionDate/DecisionAsOf/ResearchSystemAsOf 和参数创建 Data Snapshot。
- 一个横截面 Stage 内部循环证券和日期，不按每只证券创建 Stage。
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

本协议第一版覆盖横截面因子研究和策略指定日 Evaluator 的历史行情输入。它不声称已经解决完整回测的所有输入事实。

QSR-006 应在实际回测消费者确定后，补充或扩展同一 Snapshot 体系中的 OHLC Decimal、公司行动、交易状态、价格限制、成交量/流动性、交易日历和成交模拟所需事实。不得把本协议的日线输入直接等同于真实可成交的回测输入。

Data 模块后续实现时，以本文件和 `internal/quant/contract/research_snapshot.go` 为 Quant 消费协议；如需调整字段，应先同步协议和 Quant 消费者，不允许 Data 单方面改变语义。
