# News 内部 API 契约

更新时间：2026-12-14
适用范围：News 同进程 Application Port；不是独立 HTTP API。

本文描述当前 News Evidence Query 的实际请求、响应、授权、PIT、分页和运行边界。跨模块机器契约的冻结版本以项目级 PLAT-002 登记簿及 NEWS-CTR-001 Schema/Golden 为准。

## 1. 模块边界与调用方

- News 随 Root Server 进程部署，由 Server 组合根装配。
- Research/Researchflow 等内部调用方通过同进程 Application Port 调用 News，不经过内部 HTTP。
- 不注册 /api/v1/news* 路由，不建设独立 News API 服务或外部 Token。
- Researchflow 负责 Run/Stage/Worker 和 StageOutput 生命周期；News 不建设独立 Scheduler、Queue、Worker 或 Orchestrator。
- Run 创建前由 News Input Preparer 主动调用 SearchCandidates；搜索结果通过 IngestSearchProviderCandidate 按 Provider-only 策略写入 News。Feed Worker 仍独立刷新，不参与单只股票 Run。

## 2. 当前 Application 用例

| 用例 | 入口 | 职责 |
|---|---|---|
| IngestCollectedSource | Server Feed 采集装配 | RSS/Atom 结果进入统一正式入库事务 |
| IngestProviderCandidate | 已登记 Source/Endpoint 的 Provider 入口 | 按 Provider ∩ Source ∩ Endpoint 策略入库，供登记型官方 API 等来源复用 |
| IngestSearchProviderCandidate | Run 创建前 News Input Preparer | 搜索候选只按 Provider Output Policy 授权，不伪造 Publisher Source/Endpoint |
| NewsEvidenceQuery.GetEvidence | Research Adapter | 按 NewsID/VersionID 查询 PIT 证据并执行当前授权复核 |
| NewsEvidenceQuery.ListEvidence | Research Adapter | 创建/续读固定 PIT Snapshot，逐条复核当前授权 |

## 3. Evidence Query 请求与响应

### 3.1 GetEvidenceRequest

| 字段 | 要求 |
|---|---|
| caller_ref | 必填；由可信进程内调用上下文注入，不接受不可信 HTTP 请求自报身份 |
| purpose_code | 必填：research_analysis / risk_review / user_display |
| requested_content_level | 必填：metadata / summary / snippet / full |
| system_as_of | 必填 RFC3339Nano UTC；必须原样继承 Researchflow Run.SystemAsOf，不与 News 进程当前时钟比较 |
| news_id | 必填不透明 News ID |
| version_id | 可选；省略时按 system_as_of 选择当时可见版本，不得默认读取当前最新版本 |

### 3.2 ListEvidenceRequest

| 字段 | 要求 |
|---|---|
| caller_ref | 必填可信调用主体 |
| purpose_code | 必填：research_analysis / risk_review / user_display |
| requested_content_level | 必填：metadata / summary / snippet / full |
| system_as_of | 必填 RFC3339Nano UTC，沿用 Run 时点 |
| filters | 必填 typed object |
| page_size | 必填 integer，范围 1..100 |
| cursor | 首屏省略；后续页使用不透明、防篡改 Cursor |

当前 Repository 实际执行的过滤条件只有：

- news_ids：最多 100 个唯一 News ID；
- source_refs：最多 50 个唯一 Source ID；
- published_at_from / published_at_to：可选 UTC 时间范围，from 不得晚于 to。

当前 ListEvidenceRequest 2.0.0 MAJOR 仅保留 Repository 实际执行的过滤条件。以下字段已从当前 Go DTO 和 2.0.0 Schema 删除：

- canonical_symbols：News 不拥有证券/行业关系，不能按证券代码筛选；
- quality_statuses：当前查询输出的业务质量和技术质量为 unknown，没有可用于筛选的已验证质量聚合；
- business_time_from / business_time_to：当前 Repository 没有对应过滤实现。

1.0.0 Schema/Golden 作为冻结历史文件原样保留；当前 Application DTO 不再暴露这些字段，不提供运行时兼容。

### 3.3 ResearchEvidencePage

| 字段 | 语义 |
|---|---|
| items | 必填数组；无结果为空数组 |
| next_cursor | 无下一页为 null，不使用空字符串 |
| snapshot_ref | 必填不透明固定快照引用 |
| system_as_of | 必填，回显请求时点 |
| diagnostics | 必填数组；当前无诊断时为空数组 |

每个 ResearchEvidenceRecord 当前返回：

- 身份与版本：news_id、observation_id、version_id、version_no、content_fingerprint；
- 来源：source_ref、可选 provider_ref（ProviderCode，即发现 Provider）；
- 新闻元数据：可选 title、publisher_name、publisher_domain、published_at、published_at_raw；
- 时间：published_at、system_observed_at、可选 fetched_at/normalized_at；
- 内容：content_level、可选 content_ref/content_excerpt；
- PIT：system_as_of；
- 关系：relation_status 根据 Observation.Candidate.SubjectRefs 是否为空返回 provided/not_provided；relation_refs 返回已明确建立的证券主体引用。

News 不拥有独立证券关系表。Run 创建前的关联只在标题或 Provider 摘要中出现精确证券代码或完整公司名称时写入目标证券 SubjectRefs；模糊部分词命中不建立关系。relation_refs 是本次候选关联结果，不代表新闻转载关系。

当前 GetEvidence 映射将 business_quality_status 和 quality_status 设为 unknown；不能将 unknown 解释为 valid，也不能用这两个字段过滤查询结果。

## 4. PIT 与发布时间

- Query 只读取已持久化新闻，不隐式搜索 Provider、不触发采集。
- Version 和 owning Observation 必须能够按身份关联并通过当前授权复核；Observation 的 `system_observed_at` 可以晚于 `system_as_of`，不作为历史准入条件。
- `published_at` 是新闻唯一业务时间：采用来源声明的发布时间，同时作为本项目历史研究的有效时间和可获取时间。
- 历史 Evidence 必须有合法 `published_at`，且 `published_at <= system_as_of`；缺失、非法或晚于截止点时，Query 排除该记录，单条查询返回 PIT not found。
- 不使用 `fetched_at`、`normalized_at`、`system_observed_at` 或当前时间填补发布时间；这些时间只用于采集诊断、审计、排序和运维，即使晚于 `system_as_of` 也不因此排除历史新闻。
- 本项目接受来源声明的发布时间作为历史研究时间依据，不额外证明它是否为具体内容版本首次公开时间；报告不得将其描述为系统已独立验证的首次公开时刻。

固定排序版本 news-evidence-v1：

system_observed_at DESC, news_id ASC, version_id ASC。

首屏按 system_as_of 创建不可变结果集 Snapshot；后续页必须沿用同一 Snapshot，不重跑 PIT 查询、不使用 OFFSET、不在 Snapshot 丢失时重建。Snapshot 的 `created_at` / `expires_at` 只管理分页 TTL，不与 `system_as_of` 做先后比较；也不拿 News 应用时钟否定 Run 冻结的研究截止时间。

## 5. 当前策略与读取一致性

News 不向 Evidence DTO 返回授权快照引用或授权状态。Research 不保存 News 授权凭据；每次读取 News Evidence 都重新调用 News 查询入口。

授权依据是 Observation 记录的策略版本：

- Source：`source_id + source_policy_version_id`；
- Endpoint：`endpoint_id + endpoint_policy_version_id`，仅在 Observation 记录时参与；
- Provider Output：`provider_output_policy_ref + provider_output_policy_version_id`，仅在 Observation 记录时参与。

Search Observation 使用 `source_id=search-<provider_code>` 作为发现渠道身份，但不记录 Source/Endpoint 策略版本；其授权组合只有 Provider Output Policy。该 source_id 不是文章发布者，也不要求在 Feed Source Catalog 注册。ProviderCode 在 Evidence DTO 中作为 discovery provider 暴露；PublisherName/PublisherDomain 仍来自文章候选/版本。

读取时在同一 MariaDB 事务内完成：

1. 按稳定顺序锁定 Observation 对应的当前策略指针；Search Observation 只锁 Provider Output Policy 指针，Feed Observation 仍按其实际记录的 Source/Endpoint/Provider 策略锁定；
2. 重新读取 Observation 和 News Item Version，确认身份、版本、观察时间及 PublishedAt 未变化；
3. 比较 Observation 记录的策略版本与当前策略版本；
4. 根据本次 purpose/content level 计算当前策略是否允许；
5. 授权通过后读取正文、裁剪内容级别并提交事务。

策略版本变化、策略撤销、未生效、过期、当前用途或内容级别不允许时拒绝读取。当前策略数据不可用时返回授权不可用错误。任何授权失败都不得返回部分正文。

News 不再维护 `news_authorization_snapshots`；`news_evidence_snapshots` 仅用于分页结果固定，不承载授权信息。

## 6. Cursor 与 Snapshot

- Cursor 格式为 base64url(payload).base64url(signature)，签名为 HMAC-SHA256。
- Claims 绑定 token_version、key_id、caller_ref、purpose_code、requested_content_level、filters fingerprint、page_size、system_as_of、snapshot_ref、sort_version、最后一条排序键、issued_at 和 expires_at。`issued_at` 用于固定 TTL，不要求读取实例当前时间必须晚于签发时间；有效性由签名、请求绑定和 `expires_at` 决定。
- filters fingerprint 只包含当前 ListEvidenceRequest 2.0.0 支持的 news_ids、source_refs、published_at_from、published_at_to；已移除过滤字段不进入 Cursor 身份，旧指纹 Cursor fail-closed，不做兼容解码。
- Snapshot/Cursor TTL 固定 15 分钟。
- 密钥由 Platform Secret 注入；轮换期间旧密钥至少保留到其签发的全部 Cursor 过期。
- Snapshot 只保存 news_id、version_id、observation_id 和 system_observed_at 排序键，不复制标题、摘要或正文。
- 单个 Snapshot 最多 5000 条；超过上限明确失败。
- 分页阶段逐条调用 GetEvidence，在正文读取边界重新复核当前授权；任一条失败则整页失败，不返回部分披露。

## 7. 当前错误语义

| 错误码 | 语义 |
|---|---|
| news.evidence.invalid_query | 请求结构、枚举、范围或不支持的过滤字段非法 |
| news.evidence.pit_not_found | 不存在满足 system_as_of 和 PublishedAt 条件的证据版本 |
| news.evidence.cursor_invalid | Cursor 签名、格式或查询绑定不匹配 |
| news.evidence.cursor_expired | Cursor 超过 15 分钟 TTL |
| news.evidence.snapshot_invalid | Snapshot 结构或绑定非法 |
| news.evidence.snapshot_conflict | 同一 Snapshot 引用被不同内容重复绑定 |
| news.evidence.snapshot_unavailable | 固定 Snapshot 不可用 |
| news.evidence.snapshot_page_unavailable | 分页位置、引用顺序或页内记录与固定 Snapshot 不一致 |
| news.evidence.authorization_unavailable | 当前策略读取依赖不可用 |
| news.evidence.authorization_denied | 当前策略拒绝本次读取 |

底层 MariaDB/Redis/Platform 故障必须保留依赖错误语义，不映射为空 items 或业务质量 degraded。

## 8. Schema 版本与实现状态

NEWS-CTR-001 当前已发布：

- ListEvidenceRequest 1.0.0：原始冻结版本；2.0.0 MAJOR：删除未实现过滤字段，当前 Application DTO 与 Repository 以 2.0.0 为准。
- ResearchEvidencePage 3.0.0：当前版本，要求历史 Evidence 携带 PublishedAt；旧版本仅作历史契约记录，不进入当前读取流程。

冻结 Schema/Golden 不原地修改。ListEvidenceRequest 1.0.0 保留为历史冻结契约；当前代码只实现并接受 2.0.0 过滤字段集合。

当前已实现：

- GetEvidence/ListEvidence Application Facade；
- HMAC Cursor Codec；
- 固定 Snapshot Store 和稳定排序分页；
- PIT 版本/Observation 可见性检查；
- PublishedAt 严格过滤；
- Observation 策略版本复核和正文读取原子边界；
- NewsEvidenceQuery 同进程 Facade。

尚未完成：

- 真实 Feed/Search 来源数据和 MariaDB/Run 端到端验收；
- 当前查询过滤字段与冻结 Schema 的 MAJOR 收敛；
- Researchflow 每次 Run 的可信 CallerRef/Purpose 注入、真实 Context/Evidence 消费和目标环境 E2E。

单测、MariaDB 集成、Schema/Golden 校验、真实来源和生产部署分开验收；Query 机制已实现不能替代真实 PIT 来源证明。
