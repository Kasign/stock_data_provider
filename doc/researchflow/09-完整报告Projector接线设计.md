# 完整报告生产闭环设计与实施计划（v2）

> **2026-12-08 执行语义更新（以当前代码为准，覆盖本文早期 fail-closed 模板描述）**
>
> - `report.research` 当前正式版本为 `1.0.0`；开发期间的中间版本不作为生产兼容版本，Projector 只接受当前正式基线 `report.research@1.0.0`，Output Registry 仍为 `2.0.0`。
> - News、SMA、Factor、Trend 是相互独立的分析阶段。各自 degraded/skipped/failed/timed_out/blocked 均按 `partial` 传播；某个阶段失败不取消同批其他阶段，也不直接判定整个 Run 失败。
> - Risk 是报告必需输入：跳过按 fail 处理；失败/超时/阻塞时，若其他阶段已有可用输出则 Run 为 partial，否则 Run 为 failed；Projector 不得生成完整报告。Risk Stage 必须有成功或降级终态，且必须读到唯一、可验证的 Quant Risk Envelope。
> - Run 至少有一个 succeeded/degraded 阶段才可为 partial；所有阶段均未产出可用结果时 Run 为 failed。必需阶段被适用性规则排除时 Run 为 partial，并保留 excluded 记录。
> - Finalizer 将 StageOutcomes/ExcludedStages 交给 Projector。缺失 Quant 结果以不可用阶段摘要进入 Research 报告结论；阶段显示 succeeded/degraded 却缺少对应 Envelope 时 fail-closed。失败阶段即使留下诊断 Envelope，也不能被投影成成功阶段。
> - SMA20/Factor/Trend 任一缺失或降级，在 Risk 有效且至少有一项 Quant 结果时仍可生成降级报告，标记 `data_status=degraded`、`actionability=research_only`；Risk 缺失则不生成报告。Risk reject 是有效业务结论，不是执行失败；它不能被其他指标或评分覆盖。
> - Stage Code → Quant Envelope ResultType 映射由 Quant Bootstrap 发布（SMA20 → `indicator`）；Researchflow 只消费映射，不自行推断或复制 Quant 的结果身份。
>
> 2026-12-11 News Feed PIT 边界补充：`news.collect_feeds` 在 Run 创建后执行，而 Run 的 `system_as_of` 已固定。Feed 本轮新观察到的新闻不能因此被回填成 Run 截止时已知的事实。报告只导入在该 Run cutoff 下真实 PIT 可见的 News Evidence；单条 News 返回 `news.evidence.pit_not_found` 时，跳过该条并增加 `news_evidence_not_pit_visible` 降级原因，其他可见新闻继续使用。News 缺失仍允许 Quant+Risk 生成降级报告；授权失败、存储故障和其他非 PIT 错误仍阻断投影。不得放宽 `system_observed_at <= system_as_of` 或伪造观察时间。
>
> 这次更新只改变 `report.research` 的执行与报告完整性规则，不放宽 Evidence PIT、Owner 授权、Quant Envelope 校验或 RiskDecision 来源校验。


- 状态：P1 实施设计 v2（2026-12-05）。**替代同日上午 v1 中"LLM 必选、单层结论、Claim 双向闭环"的设计口径。**
- 决策来源：项目负责人 2026-12-05 确认的十项对齐（LLM 可选、两层结论、结论归 Research、结论→证据单向关联、降级报告、News+Quant 同 Run 并行、放宽新闻超时、拆分并发参数、口径 A：不做新闻内容摘要）。
- 代码基线：`82c8148aa33204f392cec6aec9a4004e57d1872b`（含 v1 Projector 骨架，尚未装配）。
- 约束：不新增占位 Stage、不伪造 Evidence/Claim/时间、不放宽授权、LLM 不得参与结论。

## 现行终态报告规则（2026-12-20，覆盖本文早期 summary-only / 无报告 404 设计）

- 每个已经成功完成 Finalization 的终态 Run 都必须有 `result_ref` 和持久化 RunResult；ResultSummary 不能替代 RunResult。
- RunResult 2.5.0 分为 `report_status=complete` 与 `report_status=diagnostic`。完整报告继续执行本文的 PIT、授权、Quant Envelope、规则结论和 RiskDecision 门槛；诊断报告只记录真实 Run 状态、终止原因、报告生成失败原因和 ResultSummary，不包含虚构的研究结论或 Risk 通过结果。
- `summary-only` 模板不生成完整研究报告，但终态必须生成诊断 RunResult；不能再以“summary-only”为由省略 `result_ref`。
- complete-report 模板的 Projector 缺失、投影失败、完整报告数据不足、LLM 解释无效等情况，不能让 Finalizer 只保存 ResultSummary；在 Run 摘要可信且 Storage 可用时，应生成诊断报告并保持真实的 succeeded/partial/failed 状态。生产 Runtime 对 complete-report 模板仍执行 Projector 装配检查。
- Deadline 与用户取消 Finalizer 必须生成对应 failed/partial/cancelled 诊断报告。Storage 在同一事务内写入 ResultSummary、RunResult、Run 终态和 Outbox，并校验报告 RunRef、SchemaVersion、终态状态及摘要一致性。
- `GET /runs/{ref}/result` 对任何已终结且有 `result_ref` 的 Run 提供读取；仅未终结或尚未完成持久化时返回 404。读取仍必须通过 Run 资源授权与报告身份校验。
- LLM 的 ProviderID、ModelRequested、ModelActual、ModelVersion、ResponseID 等响应追踪字段均为可选诊断信息；缺失不阻断完整报告。解释正文仍须有效且明确标记为 non-authoritative，不能参与结论或 RiskDecision。
- 本节为现行规则；下文 P1 历史进度和旧设计表中“summary-only 不产 result_ref”“无报告 404”等内容仅保留为历史记录，不再作为当前契约。

## 1. 取证结论（2026-12-05 复核）

1. `internal/researchflow/bootstrap/runtime.go:155-161` 构造 `RunFinalizer` 时传入 `nil` Projector；`RunFinalizer.Finalize` 仅在 Projector 非 nil 且终态可出报告时投影 RunResult。
2. `resultvalidation.ComposeResult` 允许 `LLMResponse == nil`（`composer.go:116-122`），但 `RunResultFromComposed` 的 `persistableExplanation` 拒绝缺失（`run_result.go:218-221`），`run-result-1.0.0` Schema 的 `required` 含 `explanation`。**"LLM 可选"必须改契约，不是改调用。**
3. `reportprojector` 已创建 Context/Claim，但 `NewProjector` 拒绝 `nil Model`、`ProjectRunResult` 无条件调用 `Generate`；且**无成功路径测试**（`projector_test.go` 8 个用例全部为 fail-closed）。
4. `composer.validateAuthoritativeClaimRefs` 要求每条 Evidence 的 `ClaimRef` 非空并指回 Claim（`composer.go:289`）；而 News→Research 证据导入器写死 `ClaimRef: nil`（`internal/research/adapters/news/evidence.go:181`）。当前成功路径必然失败。
5. `composer.validateResearchEvidence` 要求每条 Evidence 的 `available_at` 非空且不晚于其 `system_as_of`，明确无"非严格 PIT"模式（`composer.go:432-437`）；NEWS-CTR-001 规定现阶段 `available_at` 保持 NULL 且不得回填。真实新闻证据一条也进不了组合。
6. Research Service 已具备 CreateContext/CreateClaim/GetContext/GetClaim 与授权器，但 Server 未注入；`research/bootstrap` 目前只向 Server 导出 Migration 与 Outbox。
7. LLM Provider 已由 Server 装配进 `researchflowComposition`，全仓唯一 `Generate` 调用点在未装配的 Projector 内。
8. 当前 5 类模板（News Search/Feed、Quant 四 Stage、Quant Research）均为单领域模板，**不存在 News+Quant 混合模板**；`quant.research` 不含 News Stage。
9. `publicdto.Run` 无 `result_ref`，Run 聚合为 1.0.0；`/results` 是 Quant 领域结果读取，不是报告。
10. 数据库防重复执行由行锁、租约+心跳、Fencing 令牌、唯一索引四层保证；并发数参数只做限流（`mysql_attempt_claim.go:328`），与防重复无关。

## 2. 设计决策

| 编号 | 决策 | 说明 |
|---|---|---|
| D1 | 两层结论 | 新闻结论只依据单条新闻；报告结论依据全部数据（新闻结论 + Quant + 风险 + 降级原因） |
| D2 | 结论归 Research | 两层结论的生成规则与落库均归 Research；Researchflow 只收集输入、调用、组装、持久化报告 |
| D3 | LLM 可选 | 新闻结论与报告结论均为规则生成，不依赖 LLM；`explanation` 为可选附加文字，未配置或失败不阻断报告 |
| D4 | 结论→证据单向权威 | 新闻结论的 `supporting_evidence_refs` 是唯一权威关联；`Evidence.claim_ref` 降为可选缓存，不再作为完整性要求 |
| D5 | 降级报告 | 新闻时间不可证、Quant 部分降级、新闻条数少 → 允许出报告并标注；无风险结论 → 不出报告 |
| D6 | 同 Run 并行 | 报告型模板 = News Feed + 4 个 Quant Stage，无依赖并行；新闻抓取单独放宽超时 |
| D7 | 报告格式 2.0.0 | `conclusion` 必填、`explanation` 可选且可 null、`explanation_status` 必填、`risk_decision` 保持必填；按 GOV-CTR-004 必填性/类型变化属 MAJOR，故发布 2.0.0（不采用 1.1.0）；1.0.0 字节不动 |
| D8 | 可执行性 | 仅"全部步骤严格通过 + 风险结论为 pass"标 `actionable`；其余 `research_only` |
| D9 | 并发与超时 | 全局 Worker 数与单 Run 并行度拆成两个配置；新闻 Stage 超时 10–15 分钟；Run 总时限 60–90 分钟 |
| D10 | 不越界 | LLM 文本不得进入 conclusion/claim/risk；不得伪造 `available_at`；不新增占位 Stage |
| D11 | 报告量化覆盖 | 报告可组合 `indicator`、`factor`、`trend`、`risk` 四类 Quant 结果：Researchflow 白名单与 Owner Registry 对齐 Quant 已注册的 `indicator/1.0.0`、`factor/1.0.0`、`trend/1.0.0`、`risk/1.0.0|2.0.0`；不修改 QNT-CTR-004 或任何 Schema/Golden |

### 2.1 两层结论的边界

- **新闻结论**（落 Claim 表，可审计）：输入只有该条证据的新闻字段（来源、时间、标的、类型、质量、限制）。内容为可核实的事实陈述，不含涨跌判断与预测。一条新闻对应一条结论（一对一）。
- **报告结论**（作为 RunResult 字段，不落 Claim 表）：输入为新闻结论列表、Quant 结果摘要、风险结论、降级原因。输出为一段确定性文本 + 结构化的可执行性/降级原因。属"本次任务的汇总"，生命周期随报告。
- 报告结论**引用新闻结论**，新闻结论**引用证据**；链路为 `报告结论 → 新闻结论 → 证据`，逐层可反查。

### 2.2 关联方式

关联不依赖数据库外键或关联列：两张表的业务字段都序列化在 `payload` JSON 中。

- 权威方向：新闻结论的 `supporting_evidence_refs` 列出证据 ID；校验时要求每条引用存在、属于本 Run、时点一致。
- `Evidence.claim_ref` 保留为可选反向缓存，可为空；不再要求"每条证据必须有 claim_ref"。
- "某条证据被哪些结论引用"通过查询结论侧引用集合得到，不在证据上回填。

## 3. 数据流（终态）

1. Run 进入终态，Finalizer 读取模板 `output_kind`；`summary-only` 跳过完整报告 Projector、生成诊断 RunResult；`complete-report` 调用已装配 Projector，失败时回退诊断 RunResult。
2. Projector 读取本 Run 关联的 Quant 结果、风险结论、已授权证据（含时间缺失标记）。
3. 对每条证据调用 Research `BuildNewsConclusion`，生成并落库新闻结论，返回 Claim 引用。
4. 汇总新闻结论、Quant 摘要、风险结论、降级原因，调用 Research `BuildReportConclusion` 得到报告结论文本与可执行性。
5. 若配置 LLM：调用 `Generate` 一次生成解释；失败/超时/未配置 → 记为 `absent`，不阻断。
6. `ComposeResult` 组装事实、证据、结论、可选解释、风险与 Limitations。
7. `RunResultFromComposed` 校验：conclusion 非空且为规则产物、引用闭合、风险结论存在、`system_as_of` 与 Run 一致。
8. Finalizer 生成 `run_result` ref，原子写入 RunResult + `Run.result_ref` + Outbox，Run Version CAS 收尾。
9. `GetRunResultService` 先做 Run 资源级授权，再按 `result_ref` 读取完整或诊断 RunResult。
10. 前端读取报告；`/results` 领域结果读取保留为降级视图。

## 4. Fail-closed 条件

- 无任何 Quant 结果或无有效 RiskDecision → 不出完整研究报告；Run 仍必须按 ResultSummary 终结并持久化诊断 RunResult。News 缺失不阻断有 Quant+Risk 的完整报告。
- 结论引用了不存在、跨 Run、时点不一致的证据 → 拒绝。
- 结论文本或风险字段被 LLM 输出污染 → 拒绝。
- `conclusion` 为空、非规则产物、或 `system_as_of` 与 Run 不一致 → 拒绝。
- **允许并标注**：`available_at` 缺失（降级）、单项 Quant 缺失/失败/降级（前提是至少有一项 Quant 结果且 Risk 有效）、新闻缺失或条数低于预期、LLM 未配置或失败。
- 降级报告不得标 `actionable`，必须携带降级原因码。

## 5. 实施阶段

| 编号 | 工作 | 依赖 | 退出条件 |
|---|---|---|---|
| P1-01 | 契约：新增 DEC-080（两层结论、LLM 可选、结论→证据单向、降级边界）；`run-result` 升 **2.0.0**（MAJOR：`conclusion` 必填、`explanation` 可选且可 null、`explanation_status` 必填）；Schema/Golden 重签；PLAT-002 登记 | — | DEC accepted；Schema/Golden 通过；1.0.0 字节不变 |
| P1-02 | Research：新增 `BuildNewsConclusion`（单条证据→结论，落 Claim）与 `BuildReportConclusion`（全量→文本+可执行性，纯规则）；可信 CallerRef/Purpose | P1-01 | 单测覆盖：正常、时间缺失、证据不足、引用不存在 |
| P1-03 | 关联改造：Composer 改为结论→证据单向校验；`Evidence.ClaimRef` 可选；删除"每条证据必须 claim_ref"；同步变异测试 | P1-01 | 断链/跨 Run/时点漂移必须失败 |
| P1-04 | Projector 改造：Model 可空、无 LLM 跳过解释、调用 Research 两个接口、降级标注；**补成功路径测试** | P1-02,P1-03 | 有 LLM / 无 LLM / 降级三条路径通过；LLM 污染被拒 |
| P1-05 | 报告型模板：News Feed + 4 Quant 同 Run、无依赖并行；新闻 Stage 超时放宽 | P1-04 | 模板发布成功；模板形状测试 |
| P1-06 | 模板 `output_kind` 门禁：complete-report 必须绑定 Projector，summary-only 不产完整研究报告，但必须产诊断 `result_ref`；门禁落在**创建 Run 准入**而非启动期（启动期会让无法产出报告的部署整体不可启动） | P1-05 | 准入拒绝测试 + Finalizer 语义测试 |
| P1-07 | Server 装配：注入 Research Service、构造 Projector、Run→Evidence 幂等物化；**并行度配置拆分独立跟进** | P1-06 | 组合根装配测试；物化幂等与矛盾拒绝测试 |
| P1-08 | HTTP：Run DTO 暴露 `result_ref`（仅有报告时以 1.1.0 投影）；`GET /runs/{ref}/result` 走 `GetRunResultService`；仅未终结/未完成持久化时 404、授权拒绝 403 | P1-07 | 契约测试 + 路由测试 + 未授权拒绝 |
| P1-09 | WebUI：完整报告视图（结论/证据/量化/风险/降级原因）；`/results` 保留 fallback | P1-08 | 前端测试 + 手工路径 |
| P1-10 | 文档同步：本文件、主控 P1、Researchflow/Research 卡点与状态、SRV-CTR-001 版本记录 | 与 P1-01 并行 | 无冲突口径 |
| P1-11 | 三档验收：①L3 真库跑通并读回 ②真实新闻源抓到真新闻 ③真实 LLM 调一次（同时验证无 LLM 路径） | P1-09 | 每档独立证据；缺档写 `NOT_RUN` |

**进度（2026-12-05）**：P1-01 已完成（`run-result-2.0.0` 发布，提交 `e6987134`）；P1-02 已完成（Research 两层规则结论 + 降级 PIT，提交 `7d6afd26`）；P1-03 已完成（`resultvalidation` 升 2.0.0、结论必填/解释可选、结论→证据单向校验，提交 `8ef9f7a6`）；P1-04 已完成（Projector 调用 Research 两层结论、模型可选、解释三态，提交 `a24e933d`；存储层夹具对齐 `46972eb7`）；P1-05 已完成（参数 Schema 支持同 Registry `$ref`、组合 ResourcePolicy、`report.research` 五 Stage 并行模板，提交 `cb5a021e`）；P1-06 已完成（`output_kind` + 准入门禁 + Finalizer 按输出类型投影，提交 `e45495ee`）；P1-07 已完成（DEC-081 降级证据 + Run→Evidence 幂等账本 + 组合根装配 Projector，提交 `2232213e7`/`1b6ab007d`/`529b75669`）；P1-08 已完成（Run DTO 暴露 `result_ref`、`GET /runs/{ref}/result` 与 `run-report-response-1.0.0`，提交 `bd5209c81`）；P1-09 已完成（WebUI 完整报告视图 + 降级视图保留 fallback，本组提交）。P1-07 的"拆分全局 Worker 与单 Run 并行度配置"未做，单列为后续配置项。

### 5.1 报告型模板（P1-05 落地）

- 模板 `report.research@1.0.0`：News Feed 采集 + 四个 Quant Stage，共 5 个无依赖 Stage（并行）；News/SMA/Factor/Trend 独立降级，Risk 是报告必需输入；所有阶段统一受 Run Deadline 约束。degraded/failed/timed_out/blocked 传播为 `partial`，Risk skipped 仍 fail。
- 参数 Schema `report-research-parameters-1.0.0`：只声明 per-Stage 信封与 Stage Code 集合，各子树通过同 Registry 的 `$ref` 引用 `news-feed-collection-parameters-1.0.0` 与 `quant-research-parameters-1.0.0#/$defs/*`，不复制字段定义。
- 参数校验器只允许 `https://researchflow.invalid/parameter-schemas/<ref>` 命名空间，其他外部 URL 一律拒绝；递归 `$ref` 可编译且不联网。
- 组合资源策略 `report.research.resources@1.0.0` 同时携带 Feed Source/Endpoint 清单与 DailyBars Provider 清单；仅当两类模块清单都实际装配时才存在，缺一时 Run 创建会因 `ErrPolicyNotFound` fail-closed。
- 合并 Output Registry 版本 `2.0.0`（News Feed 1.2.0 + Quant 1.1.0/1.3.0/1.4.0/1.9.0 的入口），不替换任何既有版本。

## 8. 已知限制（实施中发现，影响 P1-05/P1-11）

1. **报告量化覆盖已扩展到四类（2026-12-05，决策 D11）**：`resultvalidation.supportedResultTypes` 与 `NewQuantOwnerPayloadRegistry` 已对齐 Quant 已注册的 `indicator/1.0.0`、`factor/1.0.0`、`trend/1.0.0`、`risk/1.0.0|2.0.0`；原"仅 trend/risk"限制解除。payload 合法性仍由 Quant `DecodePayload` 判定，Researchflow 不复制解析规则，也不修改任何 Schema/Golden。
2. **Projector 成功路径无单测**：单测覆盖依赖校验、结论编排、解释三态与全部 fail-closed 分支；完整的 Compose→RunResult 成功路径依赖合法 Quant risk payload 与 MariaDB，放在 P1-11 L3 验收。不得用 fail-closed 测试声明"报告可产出"。
3. **新闻标的可能为空**：News→Research 证据导入当前写空 `SubjectRefs` 并记 `news_subject_refs_not_provided`；新闻结论文本会写"标的未提供"。这是数据缺口，需在 P1-05 前确认 News 记录是否提供标的。

## 6. 明确不做

- 新闻内容摘要（口径 B）本轮不做；仅在新闻结论中保留"内容层级/质量"字段。
- 一条新闻对多条结论、跨 Run 证据复用。
- 通用模板 CRUD、Run 级硬风险门禁。
- 用 LLM 生成或改写 conclusion、claim、risk。
- 回填历史 `available_at` 或修改 1.0.0 的 Schema/Golden 字节。

## 7. 已定口径（2026-12-05 落定，见 DEC-PLAT-002-080）

1. **LLM 失败不阻断完整研究报告**：未配置记 `explanation_status=unconfigured`，调用失败记 `failed`，正常记 `complete`；报告照常生成，不伪造 provider/model/response 身份。
2. **无风险结论不出完整研究报告**：`risk_decision` 保持必填；缺少风险结论时按 fail-closed 处理，Run 仍必须生成诊断 RunResult 并按真实状态终结。
3. 其余降级（`available_at` 缺失、部分 Quant 降级、新闻条数少）允许出报告，但 `data_status=degraded` 且 `actionability=research_only`。


### 2026-12-08 超时策略更新

此前报告模板记录的 News/Quant Attempt 超时已移除。当前正式基线 `report.research@1.0.0` 与 `quant.research@1.0.0` 共用 Run 级绝对 Deadline，默认 120 分钟；输入准备耗时计入总预算，不能在 Run 创建时重置。旧的 P1-05 超时数值仅作为历史记录，不再代表当前执行策略。
