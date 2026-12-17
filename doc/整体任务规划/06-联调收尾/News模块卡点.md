# News 模块卡点

- 最后核验：2026-12-17
- 代码基线：`e77d23f69fcbb26f4687b5cb7cfba89af3f2a061`（具体内容版本绑定门禁；测试与 L3 fixture 后续提交见整体进度）
- 模块当前状态：[News 当前任务状态](../../news/当前任务状态和进度.md)
- 模块任务范围：[News 模块总规划](../../news/模块总任务规划和进度.md)

## 已形成的代码能力

NEWS-POST-08 的数据模型收敛、正式入库事务、Repository/Migration/Schema 校验，以及 RSS/Atom Feed 自动采集的代码和 Server/Researchflow 装配已完成代码级验收。News 不独立暴露 HTTP API；Researchflow 通过公开 Application Port 消费 News 能力。

## 模块装配边界现状\n\n- News Bootstrap 已负责 Repository、Retention Worker、Feed Policy 发布和 Feed Collection 应用装配。\n- Server 对 News 的 Feed Collection Application/Adapter 具体构造依赖已收敛；Feed Source Catalog Factory 也由 News Bootstrap 统一提供，Server 不再直接导入 News Source Adapter。Server 仍持有 Researchflow Stage Executor、Workflow Template、Output Registry 及跨模块 Run↔Evidence 关联读取装配。\n- News 不直接暴露 HTTP API，也不依赖 Researchflow。\n\n## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 目标部署环境真实 Feed 持续采集尚未验收 | News / Server / 部署 | 使用已配置 Source/Endpoint 执行真实 Feed Run，验证调度、失败恢复和持久化 |
| P1 | 新闻首次可用时间的源端语义仍有缺口 | News / 来源证据 | 逐来源确认字段语义、精度和可用边界；无法证明时不产生可信 available_at |
| P1 | Evidence 的 PIT/授权读取必须与来源、内容版本和策略版本绑定 | News / Research / Researchflow | 使用真实响应、授权决策和可追溯版本完成端到端验证 |
| P2 | 持续运行后的保留清理、Diagnostics 和资源行为需要部署观察 | News / Server | 在目标环境验证 Worker 周期、MariaDB 状态、清理幂等和诊断摘要 |

## 当前规则

- 本项目为个人非公开用途；不将商业授权/外部合同作为本项目的默认技术准入门禁。
- 个人用途声明不等于数据来源时间语义可信；available_at 仍必须有源端证据。
- 一篇文章不自动聚合成事件；News 不恢复已删除的证券/行业关系表和旧 Analysis 逻辑。
- Search Candidates 不自动成为正式 News Item/Evidence；正式入库必须走 News Application 事务。

## 证据入口

- [News 数据模型与质量契约](../../news/新闻数据模型与质量契约.md)
- [News API/Application 契约](../../news/新闻API契约.md)
- [来源授权矩阵](../../news/新闻来源授权矩阵.md)
- [News 数据模型与自动采集闭环实施计划](../../news/News数据模型与自动采集闭环收敛实施计划.md)


## Stage Capability 实施进度（2026-12-01）

- News Bootstrap 新增统一 Researchflow 能力集合出口，内部封装 Search ProviderSet、Feed Adapter/Executor、输出描述符和资源清单。
- Server Researchflow Execution Composition 已改为消费 News 能力声明；不再在该装配路径逐个创建 Search/Feed Stage Executor 或直接持有 Feed Adapter。
- Feed 策略发布入口已收敛到 News 能力对象，Server 仅触发发布；发布时机仍位于 Researchflow 组合与模板预检之后。
- 本轮仍需清理 Server 中已废弃的 News Stage Composition 源码和旧测试，并补齐回归测试。尚未运行 Go 格式化、Build/Test/Race/Vet/CI，不能标记已验证。
- ARCH-001/005 暂不关闭；ARCH-002/004 继续按既定阶段处理。

## News Stage Capability 第二轮（2026-12-01）

- 已移除 Server 生产构建中的 News Search/Feed Stage Composition、Executor wrapper 和 Workflow Template 转发源码；对应旧测试辅助代码暂时放在 _test.go，不进入生产二进制。
- Feed ingest ID generator 单独保留为 Root 注入的生成器，不再与 Feed Adapter Composition 混放。
- 新增 researchflow_capabilities_test.go，覆盖 Search-only/Feed-enabled 能力声明、资源清单、输出 Registry 版本、防御性拷贝和缺失依赖拒绝。
- 尚需将 Server 包中测试辅助代码及 News Stage 行为测试进一步迁回 News Bootstrap；尚未运行格式化和任何 Go 测试/CI。
- ARCH-001/005 暂不关闭；能力集合代码尚未通过整体验证。

### 2026-12-01 Evidence Association 解析归属

- News Bootstrap 新增 Evidence-bearing Stage 输出契约投影和 Feed Payload NewsID 提取入口；Search Candidates 明确不属于 Evidence 身份来源。
- Server 不再解码 FeedCollectionOutput 或自行维护 Feed 输出 Schema/Validator；Run↔Evidence 关联仍由 Server 做跨模块编排，最终读取继续委托 News GetEvidence 既有授权/PIT 用例。
- 本轮新增 Bootstrap 测试，尚未执行。真实来源 `available_at`、内容版本与 PIT 证据链仍是独立 P1，不因解析迁移而关闭。


## 2026-12-02 News Evidence 关联收尾核验

- News Bootstrap 的 `EvidenceAssociationOutputEntries` 和 `ExtractEvidenceIDs` 是 News 领域输出关联契约的权威来源；Server 只适配 Researchflow Run/Stage 与 Stage Output 读取 Port，并在 Owner Run 授权之后调用 News Application 验证。
- 最新 Required Checks 暴露的 News 未使用导入已在提交 `a1afcac2c002067a4b661c0173478fea4bdcef1d` 删除；News 关联行为没有因此改变。
- News MariaDB 基础集成在 `a1afcac` 对应 CI 中通过；Server 生产组合链的完整验证仍以最新 HEAD 的 Integration CI 结果为准。
- 当前不将 News Evidence 正例的真实 PIT 授权闭环标记为已验收；仍需真实 Feed Run 与 Evidence PIT 授权 fixture。


## 2026-12-02 本轮验证

- News MariaDB Repository、Migration、Feed Application 与 Server Composition 集成在此前 SHA `31d17ac8161d6572e65f52779e4171b5c41b68cb` 的 Go test suite 中通过。
- News Search Stage Researchflow MariaDB 集成在该轮暴露 Runtime 构造前置过度依赖：测试只提供 Runtime 执行所需能力，却被要求提供 OwnerStore/NewsCapabilities。现已移除 Runtime 对这两项非必要依赖，并在测试夹具中只提供 RuntimeStore。
- 当前 HEAD 的完整验证仍在执行；News 真实 Feed Run 与 PIT 授权正例仍未验收。


### 2026-12-02 News 测试迁移续记

- News Search：6 个 Executor 行为测试迁入 News Bootstrap，Server 保留 Root 组合/输出契约测试。
- News Feed：3 个执行行为测试迁入 News Bootstrap；相关模板和 MariaDB Root 集成测试仍保留。
- 下一步复核 News Search/Feed 的 Workflow Template、参数 Schema、Applicability 和 Output Registry 测试：业务模块只提供能力和输出描述；Researchflow 应拥有通用模板规则与参数校验机制；Server 只验证组合结果，不重复持有模板规则。
- 最新 HEAD 8101acf 的 CI 结果待确认。


## 2026-12-17 News PIT 当前验收

- News 功能代码基线：`53e516782b1051c6dd0f5183a75a7f8da064032c`；最新仓库 HEAD：`20a5afca6cb2ad03ebe2d193e8340c938c7cd803`。
- 当前 HEAD 的 Required Checks、Go Test Suite、Integration CI、Live Provider Probe 均通过；Go Test Suite 中 News MariaDB Repository/Migration 集成通过，Integration CI 中 News/Research/Researchflow 跨模块测试通过。
- 历史读取按具体内容版本的已核验 `available_at` 判断；`retention_until` 只用于清理到期载荷，实际载荷已清理才拒绝读取。
- CNINFO 只提供公告披露日，不能证明后续内容修订版的公开时间；VersionNo 大于 1 且缺少修订时间的版本继续不可用。搜索 Provider 的当前观察结果不能伪装成历史发布证据。
- 尚未完成目标 NAS 部署、真实 CNINFO 采集验证和一笔含正向 News Evidence 的真实报告 Run。CI 通过不等于新闻历史证据链验收通过。


## 2026-12-17 CNINFO 首次本地观察版本边界

- `VersionNo` 是本地 Repository 版本序号，不是 CNINFO 源端修订号。`VersionNo=1` 只代表本地首次保存，不能证明该内容是源端首次公开版本。
- `announcementTime` 只证明公告披露日；若公告正文/附件在本系统首次采集前已被源端修改，当前内容仍可能被本地记为 VersionNo=1。没有源端修订时间或公告 ID/附件不可变性证明时，无法证明这个具体内容版本在披露日已经公开。
- 现已将版本绑定证明变成明确的 Source-bound Review 门禁：`AvailabilitySourceQualification.VersionBindingVerified` 必须为 true 才能进入 eligible。CNINFO 生产资格默认 false，解析出的披露日候选仍会留下不可用原因 `news.available_at.content_version_first_public_time_unproven`，不会进入历史 Evidence。
- 需要取得 CNINFO 官方不可变性依据，或绑定具体内容版本的源端发布时间/修订时间。验证完成前，CNINFO 首次本地观察版本的历史可用性仍是未关闭卡点；不得仅凭本地 VersionNo=1 放行严格历史 News Evidence。


### 2026-12-17 具体内容版本绑定门禁

- `VersionBindingVerified` 是独立于字段时间语义的第二道门槛。来源字段语义可信，并不自动证明它对应的正文/附件版本在该时点已公开。
- CNINFO 默认未通过该门槛；只有取得源端不可变版本或修订时间的官方证明后，才可将对应资格显式置为 true。当前 CNINFO 所有版本保持历史 PIT 不可用。
- 新增回归覆盖 CNINFO 无版本绑定证明时拒绝 eligible；正向 L3 集成 fixture 显式模拟已验证的合成版本绑定，只证明下游报告链，不代表 CNINFO 真实来源通过。
- 代码：`e77d23f`、`971a9c7`、`09c244e`；测试：`ebb2c5c`、`e4ce334`、`016260d`、`39e869e`、`4b4a168`、`fef380f`、`361b101`、`bcbd577`、`af371f1`；CI 待最新 HEAD 完整验收。
