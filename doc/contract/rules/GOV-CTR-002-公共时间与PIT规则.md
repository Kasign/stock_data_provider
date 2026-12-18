# GOV-CTR-002 公共时间与 PIT 规则

- 契约编号：GOV-CTR-002
- 规则版本：1.2.0
- 状态：`frozen`
- 适用范围：所有跨模块时间字段、历史事实查询、研究 Run、事件和结果 DTO
- 权威性：本文件是 GOV-CTR-002 公共时间与 PIT 语义的唯一权威来源。各领域 DTO/Schema/Registry 负责字段级适用映射，不得复制或重新解释本规则。

## 1. 时间表示

- 跨模块绝对时间统一使用 RFC3339Nano UTC，并以 `Z` 结尾。
- 必须保留来源可证明的时间精度；不得补造小数位，不得将未知时区假设为 UTC 或 `Asia/Shanghai`。
- 来源时间带有明确 UTC offset 时，可转换为 UTC 表示；来源时区/offset 不明或精度不可验证时，保留原始来源证据，规范化值置 null/unknown。
- 交易日/业务日期使用 `YYYY-MM-DD`，按对应市场的权威交易日历解释；A 股交易日使用 `Asia/Shanghai` 交易日历。
- 日期不是 UTC 午夜时间戳，不得与绝对时间隐式互转。

## 1.1 输入解析与规范化

- 本规则中的“跨模块绝对时间统一使用 RFC3339Nano UTC、以 `Z` 结尾”，约束的是跨模块公开 DTO/Event 等规范化后的时间表示，不要求外部来源或用户输入的原始时间文本必须原本以 `Z` 结尾。
- 在外部输入边界（包括用户明确提供的时间、外部 Provider 原始时间）可接受 RFC 3339 时间戳中的 `Z` 或明确的数字 UTC offset（例如 `+08:00`、`-05:00`）；必须存在明确时区信息。不得接受无时区时间后再猜测其时区。
- 输入解析后立即转换为 UTC Instant；在跨模块 DTO/Event 输出前，统一序列化为 RFC3339Nano UTC `Z`。原始来源文本及来源时区/offset 证据按领域需要保留，不得因规范化而丢失可追溯证据。
- 外部输入契约可以进一步收紧格式，但必须在对应输入契约中明确；不得把跨模块输出的 canonical `Z` 要求误读为所有入口原始文本的统一限制。跨模块 DTO 若直接作为输入/输出契约，仍遵守其已发布 Schema 的明确验证范围。
- Platform `time.Service` 负责当前时刻读取、UTC 规范化和 IANA 时区转换，不是 RFC3339 原始字符串解析器，也不负责推断来源时间。Provider Adapter/入口 Adapter 负责解析外部时间并规范化。
- 当前时刻来源按用例选择：普通进程内当前时间使用 Platform SystemClock；Run 创建、Deadline、Lease 等跨实例协调使用数据库权威 UTC 时钟。两者都通过 Platform 时间抽象接入；不得用当前时钟替代用户指定的历史 PIT 时点或 Provider 来源时间。

## 2. 公共时间字段语义

| 字段 | 语义 | 不得替代 |
|---|---|---|
| `occurred_at` | 现实事件实际发生时间 | 发布时间、抓取时间、系统观察时间 |
| `published_at` | 来源声明的发布时间 | 外部实际可获得时间、系统观察时间 |
| `available_at` | 有可验证证据证明内容对外可获得的时间 | published_at、fetched_at、system_observed_at |
| `system_observed_at` | 系统首次观察某个具体不可变来源版本的时间 | 主体聚合 first/last observed 时间、抓取开始时间 |
| `research_cutoff_time` | 研究业务截止时间；限定目标时点之前已产生或公开的事实 | 采集时间、入库时间、观察时间、执行截止 |
| `valid_time_start/end` | 业务事实在现实世界中的有效区间 | 系统知识时间、发布时间 |
| `fetched_at` | Adapter/系统从来源抓取或读取的处理时间 | available_at、system_observed_at |
| `normalized_at` | 系统完成标准化处理的时间 | source time、system_as_of |
| `created_at/updated_at` | 记录创建/更新的审计时间 | 业务有效时间或知识截止 |
| `deadline_at` | 某次执行允许继续运行的截止时间 | system_as_of |
| `trade_date` | 按市场交易日历解释的日期 | UTC 时间戳 |

`provider_time` 属于来源特定时间，必须由生产方显式映射到准确的公共时间语义后才能跨模块暴露；不得将 Provider 字段原样命名为公共时间语义。

## 3. research_cutoff_time 与 Run 传播

- `research_cutoff_time` 是研究业务截止时间，不等于当前时间、交易日、抓取时间或执行截止时间。对 2026-12-11 收盘后的研究，截止时间可明确为 2026-12-11 23:59:59（Asia/Shanghai）。
- Researchflow 在 CreateRun 时确定并持久化唯一 `research_cutoff_time`；所有下游请求、查询、Stage、Attempt、Evidence/Context、结果和重试必须继承同一值。
- Stage/Attempt 重试不得刷新或放宽 `research_cutoff_time`。下游返回的事实/结果不得突破所属 Run 的业务时间边界。
- 旧字段 `system_as_of`、`as_of` 不得仅凭名称自动映射为 `research_cutoff_time`；必须确认其业务语义后显式映射。旧严格系统知识 PIT 不再作为历史研究的默认准入规则。
- `deadline_at` 只约束执行生命周期，与知识截止分离；不得用 deadline 替代 system_as_of。

## 4. 历史研究准入规则

- 历史研究只允许使用在 `research_cutoff_time` 之前或当时已经产生、公开或在业务上生效的真实事实；截止时间之后才产生或公开的信息必须排除。
- 历史事实允许事后采集。例如 12 月 16 日采集到的 12 月 11 日及之前真实日线，可以用于 12 月 11 日研究；不得因为 `fetched_at`、`recorded_at`、`normalized_at` 或 `system_observed_at` 晚于研究截止时间而拒绝。
- `fetched_at`、`recorded_at`、`normalized_at`、`system_observed_at` 必须保留为采集、入库、处理和观察审计信息，但不得充当历史业务事实的有效性门槛。
- DTO 中的 `observed_at` 必须按来源契约明确语义：若它是事实本身的来源业务时刻（例如盘口快照的行情时刻），可用于判断事实是否晚于研究截止点；若它表示系统何时观察/采集，则必须映射为 `system_observed_at`，不得作为历史准入门槛。
- 允许在截止日之后采集截止日前的历史事实；是否可用按领域业务时间判断，`fetched_at`、`recorded_at`、`normalized_at`、`system_observed_at` 晚于截止点本身不构成拒绝理由。只有业务语义确实依赖发布时间/公开时间的事实，才要求对应的来源时间证据。
- 业务准入必须使用对应领域可证明的业务时间：行情按 `trade_date`；新闻/公告按真实发布时间或可验证的对外可用时间；财务数据按实际披露/公开时间，而不是报告期；公司行动和复权数据按其真实业务生效或来源可证明的公开时间。
- 普通日线以 `trade_date` 作为行情业务日期；完整日 K 只属于对应交易日，不要求每根 K 线另有 Provider 发布时间。事后采集的历史日 K 可以用于该交易日之后的研究。若同一来源、同一交易日出现不同业务内容，且没有独立可信的修订版本证据，不得用 `fetched_at`、`recorded_at` 或 Provider 发布时间推断先后，应标记该日期修订歧义并排除。
- `available_at` 缺少可验证来源证据时必须为 null/unknown；不得从 `fetched_at`、`recorded_at`、`normalized_at` 或 `system_observed_at` 推导。若该类事实必须依赖公开时间才能判断，而公开时间无法证明，则标记为不可用/不可还原，不得猜测。
- 对已观测到多个来源版本的内容，必须区分原始版本与后续修订的业务生效/可见时间；同一来源、同一交易日内容冲突且没有独立版本顺序证据时，标记歧义并排除。普通日线必须是完整日 K（`is_partial=false`），按 `trade_date` 作为业务日期使用；只有一个已记录业务内容版本时，不因事后采集而拒绝；如果来源端发生了未被采集到的静默修订，系统无法仅凭当前单一版本识别，不能伪造版本证据，也不能宣称已还原该修订历史。
- 无历史查询能力的数据源不得用当前实时数据冒充历史事实；必须明确输出历史不可用及原因。

## 5. 业务有效时间与系统知识时间

- `valid_time_start/end` 表达事实在业务世界中的有效区间，与 system_as_of/system_observed_at 是不同时间轴。
- valid_time 两端必须同时为 null，或同时提供且满足 start <= end；字段是否 nullable/required 由领域 Schema 明确。
- 历史查询必须按业务有效时间和研究截止时间筛选；系统观察/采集时间仅用于审计，不得把“系统当时未采集”解释为“历史事实无效”。
- ResearchEvent 等领域可另有来源时间选择/规范化规则版本；该版本解释来源时间如何选取，不替代本规则的 UTC 表示、PIT 边界或 DTO schema_version。

## 6. 字段级责任边界

本规则不定义每个领域字段的 Provider 来源优先级、时间冲突处理、时区识别算法、交易日历版本选择或字段 required/nullable。各生产方必须在 DTO/Schema/Registry 中明确：
- 时间字段具体含义及其映射到本规则哪一种公共时间语义；
- 来源字段、可信时区/offset、精度和缺失证据；
- 是否允许 null、是否必需，以及 PIT 使用条件；
- 交易日字段使用的市场和日历版本；
- 对历史数据无法证明时间边界时的 fail/degrade/unknown 行为。

例如 News 的单次版本观察时间应映射为 `system_observed_at`；主体级 first/last observed 聚合时间不能替代具体版本观察时间。此类模块字段映射由 NEWS-CTR-001/003 等契约负责，不在公共规则重复定义。

## 7. Golden 最小覆盖要求

各时间字段生产方的 Golden/Contract Test 按适用情况覆盖：
- UTC `Z`、明确非零 offset 转 UTC、秒级和纳秒级精度保留；
- 未知时区、缺少来源证据、规范化值为 null；
- available_at 缺失、晚于 cutoff、等于 cutoff、早于 cutoff；
- system_observed_at 晚于 cutoff；
- valid_time_start/end 成对、反向区间和 null；
- research_cutoff_time 在 Run 创建、Stage、Attempt、重试和结果间保持不变；
- 研究截止时间之后才产生/公开的信息被排除；截止后补采的截止日前真实历史事实被允许；采集时间晚于截止时间仍保留审计字段；
- trade_date 按对应市场交易日历解释，不与 UTC 午夜互换。

不适用的情况由字段 Schema 明确排除，不要求所有字段机械覆盖所有类别。
