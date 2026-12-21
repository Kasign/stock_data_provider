# News Feed 与主动搜索闭环实施计划

更新时间：2026-12-14
执行分支：`repair_all`
状态：代码实现已完成，当前自动化验收和真实 Run 验收分开记录。

本文替代旧版“Search 候选仅留在 StageOutput、人工选中后才入库”的流程说明。当前规则以[新闻数据模型与质量契约](./新闻数据模型与质量契约.md)为准。

## 1. 目标

保证单只股票分析 Run 创建时拥有足够、可追溯的新闻证据，同时不让 Feed 或 Search 的网络故障阻断无关分析步骤。

最终链路：

`Feed Worker`（独立刷新） + `Run Create Input Preparer`（Feed 查询 + 主动 Search + 统一入库） → 冻结 `NewsIDs` → `news.prepare_evidence` → Research Evidence → Claim/Report。

## 2. 关键决议

- Feed Worker 独立刷新，不参加分析 Run 的 Stage 流程。
- 每次 `report.research` Run 创建前主动搜索一次，不能只依赖 Feed。
- 搜索查询包含证券代码、Data Quote 返回的证券名称和由 `TradeDate` 计算的日期范围。
- 名称查询最多等待 5 秒；失败时回退到代码查询并记录诊断。
- 新闻窗口以用户选定 `TradeDate` 为基准，覆盖交易日前 3 天至交易日当日结束（上海时区）；不把交易日之后的新闻纳入历史研究。
- `SystemAsOf` 在新闻准备完成后采样，保持真实当前系统时点；不等于分析交易日。报告证据查询另传 `PublishedAtTo`，其值为 `TradeDate` 日末，实际可见截止取 `SystemAsOf` 与 `PublishedAtTo` 的较早者。
- Feed/Search 候选统一进入现有 News 身份体系。规范 URL 全局去重，Feed 和 Search 复用 NewsID。
- Search Provider 的摘要只作为 Observation 候选元数据；不能伪装为 Publisher 的 SourceSummary 或正文。
- Search 发现已有 Feed News 时，保留现有发布者内容和元数据，不允许空搜索内容覆盖正文。
- 精确证券代码命中可以建立 SubjectRefs；公司名称只用于搜索和候选筛选，不单独作为直接关系证明。
- 搜索结果 URL 只做 HTTP(S) 基础校验和规范化，不主动抓取任意发布者站点。
- Provider Output Policy 控制搜索结果处理用途、内容类型、持久化方式和保留期限；不要求每个发布者 Host 单独登记 Feed Source。

## 3. Run 创建前准备

1. 幂等重放检查先于输入准备；Replay 不重复搜索和入库。
2. Fresh Run 从 `quant.risk` 等 Quant 参数读取目标证券和 `TradeDate`，并验证 Quant Stage 证券一致。
3. 查询 Data Quote 取得证券名称；失败只降级查询词，不阻断 Run。
4. 从已有 Feed Source 查询 PIT 可见的新闻，按目标证券代码/名称和发布时间窗口筛选。
5. 对配置的 Search Provider 发起一次主动搜索，保留每个 Provider 的状态、候选数、耗时和错误码。
6. 按发布时间窗口过滤候选；发布时间缺失或非法的候选排除并添加数据质量诊断，不能用采集时间补齐。
7. 通过专用 Search 入库适配器持久化允许保存的候选，得到 NewsID；Feed 与 Search NewsID 去重。
8. 将 NewsIDs、Feed/Search 数量、Provider 搜索与入库 Outcome、诊断写入 CreateRun 参数。
9. CreateRun 之后采样 `SystemAsOf` 并冻结 Run。

## 4. Run 内 Stage

`news.prepare_evidence` 是轻量输出 Stage，只负责验证和输出已冻结的 NewsIDs、准备状态和质量摘要。

它不执行网络请求，不重新抓取 Feed，不再次搜索，也不重新决定 NewsID。Feed/Search 失败时仍可输出 partial/empty 状态和诊断。

`report.research` 移除 `news.collect_feeds` 和 `news.search_candidates` 作为 Run 内新闻准备步骤。Feed Worker 和独立 Feed Collection 能力保留，供后台刷新复用。

## 5. 身份、内容与证据

- 同一规范 URL 跨 Feed/Search 全局复用 NewsID。
- 来源原生 ID 按发现渠道隔离；冲突不自动合并。
- Search SourceRef 表示发现渠道，PublisherName/PublisherDomain 表示文章实际发布者。
- ProviderSummary 留在 Observation Candidate；NewsItemVersion.Content 只保存来源侧授权内容。
- 搜索重复候选不能清空已存在 Feed 摘要、正文、作者、发布者或发布时间。
- Run Evidence 通过准备 Stage 输出的 NewsID 关联；报告导入时按 Run 的 `SystemAsOf` 和研究日 `PublishedAtTo` 双重限制新闻版本，Research Evidence 保存实际 VersionID，后续读取仍按该 VersionID 回到 News 复核授权。

## 6. 降级和诊断

以下情况不阻断无关 Quant/Risk Stage：

- Feed 查询失败或无 Feed 来源；
- Search Provider 未配置、跳过、超时、限流或失败；
- 搜索没有候选；
- 发布时间缺失或候选超出时间窗口；
- Provider Output Policy 不允许持久化；
- 单条候选入库失败；
- 新闻主体关联不足。

这些情况必须通过准备 Stage 的状态、Provider Outcome、入库 Outcome 和诊断码展示，不能吞错或伪造新闻证据。

## 7. 验收状态

- 代码单测：覆盖 Run 输入准备、TradeDate 窗口、Provider 诊断、NewsID 去重、搜索候选主体标记和 Stage 契约。
- MariaDB：覆盖 News Repository/Migration 和统一正式入库；Feed/Search 共用身份路径。
- Researchflow：覆盖模板、Stage Output、Evidence Association、Search 幂等重放版本绑定、TradeDate 发布时间截止和报告消费。
- 当前代码基线和 GitHub Actions 状态以[当前任务状态和进度](./当前任务状态和进度.md)为准。
- 真实 NAS 部署和真实 Run 尚未完成；不得将 CI 通过等同于真实新闻源可用。

