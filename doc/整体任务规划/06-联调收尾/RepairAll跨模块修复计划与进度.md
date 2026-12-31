## 2026-12-31 Chip SourceVersion、Readyz 与部署提示清理

- Eastmoney 筹码快照的 `SourceVersion` 改为日 K 真实来源 `eastmoney-stock-api-v1`，不再把内部算法版本 `eastmoney-cyq-go-v3` 包装成来源版本。筹码计算、Provider fallback 和 `source_version` 必填校验保持不变。
- `/readyz` 依赖状态直接返回诊断值 `healthy`，删除旧的 `ok` 映射。`/healthz` 仍返回存活状态 `ok`。
- `scripts/deploy-go.sh` 在 `/readyz` 失败时改为提示检查当前 Schema 初始化、Data 物理 Schema 和 Redis 连接。
- Browser Smoke 按当前 `/api/market/...` 路径记录被取消的市场请求。Quant Factor Research Stage 改为先组装返回值再返回，使本地 gofmt 与 CI 的 Go 1.23.0 gofmt 结果一致。
- 相关单元测试已通过。MariaDB 集成测试、完整 Test/Race/Vet/CI 和真实部署/Run 仍待执行。

## 2026-12-31 News 授权策略改为当前定义

- News 的 Source、Endpoint、Provider Output 策略只保存一份当前定义；保存直接覆盖，不再保留策略历史版本或 current pointer。
- Schema 使用单表 `news_policies`。Observation 记录采集时载荷哈希；入库核对采集哈希与当前哈希，读取按当前策略重新判定。
- 相关 News、Server bootstrap、Notification、Data 授权和 Web 管理配置单元测试已通过。MariaDB 集成测试、完整 Test/Race/Vet/CI 和真实部署/Run 仍待执行。
- 继续保留：Provider `source_version`、News 内容修订、Research 事件/主张/上下文版本、Run/Stage/Delivery CAS、LLM `model_version`、MarketData `rule_version`。

## 2026-12-31 Data 授权策略改为当前定义

- Data 每个数据类只保存一份当前策略；保存直接覆盖，不再保留策略历史版本、current pointer 或发布审计表。
- HTTP 改为 `PUT /api/owner/data/*-access-policy`，请求体只提交 `policy`。
- 授权决策冻结当前策略的 `policy_snapshot_ref` 与 `policy_hash`；读取时按当前策略重新判定。
- GOV-CTR-006 的 AuthorizationRef / PolicySnapshot 改为 `policy_snapshot_ref`、`policy_hash` 和 `payload_hash`。
- 继续保留：Provider `source_version`、News 内容修订、Run/Stage/Delivery CAS、Research `event_version`、LLM `model_version`、MarketData `rule_version`。

## 2026-12-31 Notification 模板/订阅/渠道改为当前定义

- 模板、订阅和渠道配置只保存当前定义；数据库允许清空重建，编辑直接覆盖，不做历史版本兼容。
- Delivery 唯一键改为 `(source_module, event_id, subscription_id, channel_ref, template_id)`；发送时读取当前模板和渠道配置。
- 配置管理 HTTP 改为 PUT 当前资源，去掉 `/versions` 和 `expected_current_version`。
- 当前 Notification、Quant DTO、Researchflow 契约文档已按最新代码去掉内部技术版本字段。
- 旧分析结果页和导出不再展示已删除的策略/风险/质量配置版本。
- 继续保留：Provider `source_version`、News 内容修订、Run/Stage/Delivery CAS、Research `event_version`、LLM `model_version`、MarketData `rule_version`。

## 2026-12-31 当前契约文档与测试身份清理

- Notification 当前契约文档改为按 `event_type` 注册 Envelope/Payload，指纹不再覆盖 `schema_version`；Subscription 不再要求 `filter_schema_version`。
- Stage Output 测试夹具改为当前无版本 Schema 路径；Researchflow Stage Output 设计/实施记录改为按 Registry 内容指纹匹配。
- Scenario Schema 的 QuantResultRef `$ref` 改为当前 `quant-result-ref.schema.json`。
- Server 卡点中的 Owner 路径改为当前 `/api/owner/...`；模板目录回显当前 `template_ref/output_kind`。
- Research Event 当前 DTO 不再要求已删除的 `time_normalization_rule_version`。
- 继续保留：Provider `source_version`、News 内容修订、Run/Stage CAS。

## 2026-12-31 RiskDecision 消费者与当前文档路径清理

- 当前 RiskDecision 已不再输出 `rule_set_version`。完整报告页面、Markdown 导出、Registry 测试夹具和风险通知模板已改为读取当前字段。
- Signal 当前契约删除 `strategy_rule_set_version`。
- Notification 配置管理文档、Researchflow 迁移盘点和部署清单改为当前 `/api/...` 路径，并去掉请求体中的 `schema_version`。
- 跨市场 live golden 夹具删除仅用于夹具格式识别的 `schema_version`。
- 继续保留：Provider `source_version`、News 内容修订、Run/Stage CAS。

## 2026-12-31 内部技术版本清理续扫

- 根路径健康信息不再返回 `api_version`，Researchflow 入口改为当前 `/api/researchflow/runs`。
- Worker 启动集成测试的 Data Probe 超限请求改为当前 `/api/data-sources/probe`。
- Owner Session Golden 路径去掉 `/api/v1` 前缀；浏览器登录夹具不再携带 `schema_version`。
- Quant Result 关联契约删除未再读取的 `SchemaVersion` 字段；Indicator/Trend 测试夹具去掉已删除的 `calculation_version` / `algorithm_version`。
- WebUI 完整报告、领域结果和旧分析导出不再展示算法版本、计算版本、因子版本和策略版本。
- 继续保留：Provider `source_version`、News 内容修订、Run/Stage CAS。

---

## 2026-12-31 内部技术版本清理复核与集成验收

本轮清理只移除内部实现版本，不删除真实业务修订、安全策略身份或外部数据源版本。

- Quant：移除策略算法/计算内部版本字段，策略定义只保留当前结构；测试夹具不再携带 `strategy_version`。
- Data：移除标准化实现版本与复权算法内部版本；DailyBars 统一使用当前 Reader、Snapshot 和 Schema。
- Researchflow：移除模板内部版本字段，使用当前模板定义与 Output Registry 内容指纹；报告 L3 测试统一读取无版本名称的 `quant-research-parameters.golden.json`。
- API：当前路由不使用 `/api/vN` 兼容前缀；OpenAPI 描述不再称 DailyBars 为 v2。
- 数据库：未保留 Migration Runner、Migration History 或版本化 SQL 文件；服务启动时直接执行当前模块 Schema。并发 Worker 初始化使用 MariaDB advisory lock 串行化 DDL。
- 保留的版本语义：Provider `source_version`、DailyBars/Fundamental 的真实数据修订、News 内容修订、Owner 凭据撤销版本。这些分别用于外部来源识别、PIT 数据事实、内容修订和安全撤销身份，不属于内部软件兼容版本。授权策略只保存当前定义，决策冻结载荷哈希。

### 本轮集成验收

- Required Checks：通过。
- Integration CI：通过，包括根模块 MariaDB 测试、StockQA、Data PIT fallback、Quant Storage、News/Research/Researchflow、Worker Bootstrap 双进程并发启动、Quant Research L3、WebUI 单测与 Docker 构建。
- Go Test Suite：通过，包括根模块与 Market Data Race Detector、Research/Researchflow 单测、Race、Vet 及 MariaDB 生命周期测试。

本轮验证提交：`d023878c15be931866127f295918913607d04353`。

---

## 2026-12-30 Data 日线接口单一化补充

- **DailyBars 双轨接口清理**：将 Data 的 `DailyBarsV2Reader` / `DailyBarsV2Snapshot` 收敛为唯一的 `DailyBarsReader` / `DailyBarsSnapshot`；删除 Bootstrap 独立 V2 Reader 字段，横截面研究、回测快照、Close Series 与 StockQA 统一通过当前 Reader。保留 PIT 截止、覆盖率证据、同次评估的交易日历引用和复权方法信息。
- **授权引用收敛**：日线授权引用从 `dailybars-v2-access` 改为 `dailybars-access`，与当前唯一日线读取契约一致；横截面研究继续使用独立的 `cross-sectional-research-access`。
- **当前状态**：代码已合并接口和消费者改名，CI 曾发现 gofmt 格式问题，已按 CI 输出修正；当前提交的 Required Checks / Go Test Suite / Integration CI 尚待本轮提交后重新确认。

---

## 2026-12-30 内部技术版本清理续进度（Data）

- **代码基线**：Data 清理代码提交：`ab2156137628912b183b00fc86ce6c2bd4dc4b9e`、`20db19c95afe7d12c7b58b77c87d5f32308b2b08`、`1b87ce9e01e1153bc1c35daf0d923a959685fae1`。
- **OpenAPI 当前结构收敛**：修复 Data Owner Policy、News Evidence、Owner Session、Researchflow 四份 OpenAPI 中仍指向已删除版本化 JSON Schema 的引用；全部改为当前无版本文件名。Researchflow CreateRun 删除旧请求 Schema 的 `oneOf` 双版本入口，OpenAPI 说明不再宣称保留历史 DTO 版本。
- **Research Schema 收敛**：RSC-CTR-001 以当前 Evidence 结构（包含 discovery_provider、publisher_name、publisher_domain、published_date）作为唯一 Schema/Golden；RSC-CTR-002 的 Claim/Hypothesis、ResearchEvent、Scenario 也改为稳定无版本文件名和 `$id`。删除旧 Evidence Schema/Golden 及旧版文件名；当前 Golden 与当前 Schema 的必填字段已核对。
- **业务版本保留**：Evidence 的 source_version、ClaimVersion、EventVersion、ScenarioVersion 等实际来源/领域记录身份保留；Run/Stage.version 继续作为 CAS 并发状态版本。它们不是 Schema 版本。
- **数据库/API 基线核对**：Server 只有一个 `bootstrapDatabase` 初始化入口，按模块当前 `SchemaStatements()` 顺序初始化并校验；未发现 Migration Runner、Migration History 表或 SQL Migration 文件。HTTP Router 当前注册无版本前缀的 `/api/...` 路径。
- **提交**：`3913284130012b20e228ae1a81c550d34de96d76`（修复 OpenAPI 引用）；`33ae3153f9708b67155b5c5a63f6dec8ad27acba`（收敛 Research 当前 Schema/Golden）。
- **Data 内部版本清理完成**：从 Quote、DailyBar、StockBasic 模型、所有 Provider 适配器、DataService 校验/缓存/历史序列分组及 HTTP/OpenAPI 中删除 `NormalizationVer` / `normalization_version`；删除 `normalize.Version`。删除内部 `AdjustmentAlgorithmVersion` / `adjustment_algorithm_version`，复权方法名改为稳定的语义标识（如 `cumulative_affine_adjustment`、`tushare_adj_factor_qfq/hfq`）。
- **缓存处理**：MarketData 缓存键从 `md:vN:*` 收敛为无版本的 `md:*`；旧命名空间不再读取，遗留 Redis 键由 TTL 自然过期，不做双轨兼容。缓存有效性继续由来源、来源版本、证券、复权口径、质量和时间戳校验。
- **业务事实保留**：Provider `source_version`、复权因子来源/来源版本、因子 revision/set/reference Hash、复权口径与参考日期、PIT 时间、采集/入库时间、Run/Stage CAS 均保留。数据库无新增迁移；不再用内部标准化版本拒绝历史记录。

- **待验收**：`1b87ce9` 已补齐 Provider 和 Repository 测试中的残留字段，并修复首轮 CI 暴露的 gofmt 问题；该 SHA 的 Required Checks、Integration CI、Go Test Suite 仍需重新确认。未完成前不宣称通过。数据库结构可清空重建；本轮未做 NAS 部署。CI 通过不代表真实 Provider、LLM 或真实 Run 已完成现场验收。

---

## 2026-12-29 Report Evidence UTC 修复与完整 CI 验证

- **代码基线**：当前 `repair_all` HEAD 为 `c110ee100926f22c1ae9fcca030d71e5381b8f16`。
- **Report Evidence UTC 判断修复**：`internal/server/bootstrap/report_projection.go` 不再通过 `time.Location()` 对象身份判断 UTC，而是读取 `Zone()` 的实际 UTC offset；零偏移时区均可作为合法 cutoff，非零偏移仍拒绝进入 Evidence 读取链路。
- **回归测试**：`report_projection_test.go` 覆盖 `time.FixedZone("zero-offset", 0)` 的等价零偏移时区接受路径，以及非零偏移 cutoff 的拒绝路径；拒绝路径同时断言不会调用 News read/import/ledger。
- **CI 验证**：当前 SHA 的 Required Checks Run `52437800656`、Integration CI Run `52437800765`、Go Test Suite Run `52437800651` 均已完成且成功。覆盖 Root Go tests/race/vet、模块依赖边界、Research/Researchflow/MarketData tests/race/vet、News/Research/Researchflow/Notification/MarketData MariaDB 集成、WorkerStore、Compose 校验、Docker 镜像构建及 WebUI 检查。
- **验证边界**：以上证明代码和自动化集成范围通过，不代表 NAS 部署、真实 Provider 数据、真实 LLM Gateway 或真实 Run 已验收。
- **下一步**：继续对 Research/News/Report Evidence 及 StockQA 等模块做消费者导向的跨模块审查；只修复能从代码证明且影响实际行为的问题，避免重复协议和过度校验。

---

## 2026-12-29 跨模块边界复核续记与 CI 验证收口

- **代码基线**：本轮开始时 `repair_all` HEAD 为 `c538cb4f312df73a0780b2d5cad536cd38148fd0`。
- **CI 收口**：该 HEAD 的 Required Checks Run `52435801312`、Integration CI Run `52435801485`、Go Test Suite Run `52435801472` 均已完成且成功。Root Go module 的 gofmt、依赖下载、测试、race detector、go vet 全部成功；Research / Researchflow、MarketData、News、Notification、WorkerStore 的相关测试和 MariaDB 集成任务成功；Compose 校验及镜像构建成功。
- **Quant ↔ Researchflow 结果读取复核**：确认 Owner 结果读取先经 Researchflow `GetRun` 完成 Owner 身份和 Run 归属授权，再进入 Quant `GetResultsForRun`；Quant 从持久化 Run/Stage 集合发现已登记的 Quant Output，校验 Run/Stage/Output/Attempt 身份、Output 类型和 Schema，再经带内部 Worker 身份的 `GetResult` 读取不可变结果。Server 的 ResultType 白名单和 Risk Payload 隐藏投影仍独立执行。当前未发现可证明的越权或重复协议问题，不修改这条链。
- **Researchflow Stage Output 复核**：Bootstrap Reader 负责重新读取 Run/Stage、核对预期 Stage/Output/Quality 引用、验证 payload 与 quality schema，并核对 Attempt 状态、编号、FencingToken 和 OutputRef。Server 不直接读取 Storage；Owner GetRun 授权与 Stage Output 读取分层明确。当前未发现应删除的必要关联校验。
- **Data → Quant 复核**：Data 的公开 Application Port 不暴露 Provider/Repository；Quant Snapshot Adapter 通过 Data Bootstrap 能力创建并授权读取快照，校验 Snapshot 内容、引用、Purpose 和 PayloadKind 后显式映射 DTO。横截面研究的单日/批次扩展保持可选接口，未把批次能力强加给单日 Port。当前未发现应新增统一 Snapshot Contract 或重复 Data 校验的理由。
- **StockQA → Data / LLM 复核**：StockQA 通过 Data Quote、DailyBars、Security Search 和 Platform Time Port 读取数据；问股 Application 串联准备、受控读取、回答生成和消息持久化。LLM Provider 由 Server 组合根创建一次，解释器和回答生成器共享 Provider，但用途、提示词、超时和请求参数各自独立；回答生成不开放工具调用。HTTP Handler 不直接访问 Conversation Repository。
- **本轮修改判断**：上述边界均有实际消费者和明确职责，未发现值得为“统一接口”而改造的具体问题；因此没有改动生产代码，也没有增加重复校验。此前测试装配修复已包含在 `c538cb4f` 并由完整 CI 验证。
- **下一步**：继续检查 Research、News、Report 的 Evidence 读取/授权链与 Server 的 Run-bound 适配器，随后检查各模块 Bootstrap 是否有未被消费的 Port、重复装配或 Server 越界调用。只对可复现、影响实际行为的问题修改；真实 NAS 部署和真实 Provider/LLM/Run 验收仍单独记录，不能由 CI 替代。

---

## 2026-12-29 模块间调用边界第一轮审查与收敛

- **基线**：开始时 `repair_all` HEAD 为 `e7381ce76ecd826fb09c3caa0919974bcecfb3b8`；当前代码 HEAD 以分支引用为准。
- **审查范围**：重新读取根 `AGENTS.md`，检查 Data、Quant、Researchflow、News、StockQA、Server 的模块公开接口、Bootstrap Capabilities、关键 Adapter 和实际消费者。
- **重要纠偏**：Quant SMA20/Factor/Trend 已有 Run-scoped DailyBars Snapshot 复用；Data→Quant 事实 Adapter 已有公共引用、Verify 和身份校验函数；Researchflow StagePort/ModuleCapabilities 已形成稳定执行协议。这些现有成果保留，不重复建设。
- **确认的边界问题**：StockQA 会话 HTTP Handler 原先直接调用 `ConversationRepository` 完成创建、列表、详情、删除和消息分页，而提问提交走 `QuestionApplication`。这使同一模块的应用用例分散在 Server 与 StockQA 两处。
- **已实施：StockQA**：新增 `internal/stockqa/conversation_application.go`，将会话创建、列表、详情、删除和消息分页收回 StockQA Application；会话 ID、创建时间和默认标题由 StockQA 负责。Server Handler 只保留认证、HTTP 参数校验、游标编解码和响应投影；Owner 身份仍由认证上下文注入，Repository 继续执行 Owner 条件查询。
- **已实施：News → Researchflow**：News `ResearchflowCapabilities` 新增 `EvidenceReader()`，返回 News 已装配的授权读取 Port；Server 报告装配复用该 Reader，不再对同一 News Repository 重复创建第二个 GetEvidence Application Service。Run↔Evidence 关联验证仍由 Server 适配器负责，News 授权和 PIT 读取仍由 News 执行。
- **测试**：新增 StockQA ConversationApplication 单元测试，调整 StockQA HTTP 测试使用 Application 装配；News Researchflow Capabilities 测试增加 EvidenceReader 可用性及 nil 接收者断言。未改变 HTTP 契约、数据库 Schema、分页顺序、消息持久化、News 授权或 PIT 语义。
- **Research 契约清理**：删除未发现包外生产/集成消费者的 `internal/research/contract` 转发包及其自引用测试。该包只把 News Adapter 的具体 `Authorizer` 类型再次转发，真正的跨模块入口由 `research/bootstrap.Service`、`EvidenceImporter` 和 `NewServiceWithClaims` 承担。
- **Research→News 协议收敛**：Research Adapter、Research Bootstrap 统一直接消费 News 的公开 `newscontract.EvidenceReader`，不再定义 `EvidenceQuery/NewsEvidenceQuery` 近似接口。`NewServiceWithClaims` 与 `NewEvidenceImporter` 均接收同一 News Contract；Server 的 `runBoundEvidenceQuery` 实现同一个 `Execute` 方法并保留 Run 身份约束。Server 删除仅改方法名的 `researchEvidenceQuery`，Research 内部直接把 News Reader 注入 Authorizer/Importer。
- **组合根清理**：删除 Researchflow Owner Composition 中没有消费者的重复 `newsStage` 字段，以及 Quant DailyBars Adapter 中没有调用方的 `valueOrEmpty` 辅助函数；不改动仍被 HTTP 历史回读使用的 Backtest Adapter 和 StageOutput Reader。
- **验证状态**：SHA `b2a45f5822d4313df639a2f1433a299fcd5e4645` 的 Go Test Suite 首次在 gofmt 检查发现三个格式问题（Research 测试多余空行、StockQA Handler 文件尾空行、StockQA 测试结构体字段对齐），均已修正。当前代码 HEAD `f19806c95a46d232bbbd640c12f2f0656eeff66b` 已触发 Go Test Suite Run `52434429502`、Integration CI Run `52434429533`、Required Checks Run `52434429543`；查询时仍在运行，未宣称通过。
- **下一步**：完成 Data→Quant 的协议所有权与事实快照适配复核，再对 Researchflow→Quant/News 结果读取和关联验证做最后一轮消费者核对。对已成熟的 StagePort、Capabilities、Run-scoped Snapshot 复用和事实快照公共校验保持现状，不重复建设。只修改源码能够证明存在的问题。

---

## 2026-12-28 横截面因子研究生产闭环与策略/回测回归验收

- **阶段 1 完成：** QSR-003 单日研究与 QSR-004 多日期研究已接通 Data Snapshot/Batch Snapshot、Quant Stage Adapter、Researchflow Template、Output Registry/Schema、Server 组合根及授权结果读取；复用既有 Rank IC、分层收益和 IC 序列 Application，不重复建设算法。
- **阶段 2 完成：** WebUI 已支持单日与多日期研究并展示 Rank IC、分层收益、样本覆盖和质量状态。Browser Smoke 使用确定性 API fixture，后端 MariaDB/Redis Worker L3 独立验证真实持久化链路。
- **阶段 3 已收尾：** 个股/市场资金流及筹码功能此前已完成代码和自动化验收；真实 NAS Provider 配置与持续运行仍属于部署现场验收。
- **阶段 4 自动化回归：** 策略定义、固定版本评估、输入准备、日频回测引擎、交易/资金账本及结果读取已完成代码实现。当前回测 L3 通过真实 MariaDB/Redis Worker 验证独立 `quant.backtest` Run、Data 授权快照、模拟成交、每日账本、Stage Output 持久化及 Owner 授权读取。策略 API 的历史版本与策略 Stage 仍有 NAS 跨浏览器现场验收待办。
- **自动化证据：** Integration CI Run `52292144424`、Go Test Suite Run `52292144431` 全部成功；最新 HEAD `3f42216` 的 Required Checks `52292801231`、WebUI Checks `52292801244`、Browser Smoke `52292801190` 全部成功。
- **剩余工作集中到阶段 5 的真实部署验收：** 当前 GitHub 工具连接不提供 NAS Shell/部署入口，不能从 CI 推断 NAS 已部署。后续需在 NAS 上验证 Provider 配置、真实行情样本、Owner Session、策略历史读取、回测结果跨浏览器恢复和持续运行；未执行前保持 NOT_RUN。
- QSR-008（绩效/样本外/敏感性评估）与更广泛的 QSR-009 仍按原规划 deferred，不为追求任务数量重复建设现有 Run/Stage/Result 机制。

---

## 2026-12-28 当前执行顺序确认：资金流与筹码收尾后恢复策略/回测主线

- 当前先完成资金流与筹码专项收尾：个股 20 日资金流历史、市场级独立资金流、四类订单金额/比例、筹码价格分布、加权平均/中位成本和独立 WebUI 分区均已实现并通过当前 HEAD 的 WebUI checks、Chromium Browser Smoke、Required Checks。
- 该专项属于 MarketData / Stock Research，不占用 QSR 编号。Quant 规划中的 QSR-005 仍是策略定义与 Evaluator，不能再把资金流/筹码写成 QSR-005。
- 资金流与筹码代码收尾后，恢复原主任务：逐项完成策略与回测内部 API 的缺失项，重点对照 QSR-003/QSR-004 的因子研究跨模块闭环、QSR-005 策略 API、QSR-006 回测输入、QSR-007 回测执行以及 QSR-009 Researchflow/WebUI 集成文档核验；按实际缺口推进，不重复已完成的引擎和 DTO。
- 本专项功能代码验证基线 `54e5c4bcc56580b56d65966bb18668c96a0960d5` 的 WebUI checks、Browser Smoke、Required Checks 均通过；后续提交 `5ea9ebf2c747774119b79f29506b674c68782da6` 仅同步进度文档。Eastmoney 市场资金流 Live Provider Probe 已通过；NAS 真实部署与真实账户样本验收仍需单独执行。
- 后续状态必须区分代码实现、自动化验证、真实 Provider Probe 和 NAS 真实环境验收，不以其中一项替代其他项。

---

## 2026-12-25 Browser Smoke 收口与部署验收文档校正

- **当前分支**：`repair_all`；本节更新前 HEAD 为 `67e881ff54d958d2537ec9357c2fb4a4be2f45d5`，未切换或修改其他分支。
- **Owner Session 浏览器验收**：Browser Smoke Run `51772315511`（源码 SHA `7f23e39cffc1a24e04be2aa1debb80f9a34d1692`）全部 22 个步骤成功，包括行情分页生命周期；Required Checks Run `51772344717`（SHA `423ad161c6467c7cbcac11edb9be1073a5049d13`）全部成功。对应失败根因是各 Browser Context 的 Owner Session fixture 不完整，已全量检查 14 个脚本并补齐最后一处行情分页夹具，没有放宽业务断言。
- **WEB-004 复核**：Stage 结构化诊断和时间已展示；Attempt 通过独立 Owner Session API 读取，失败不阻断 Run/Stage 刷新。Run 创建前 Quant 预准备是无独立 Run 身份的数据预热，失败会记录 Server 日志并继续创建，Worker Stage 再执行权威读取和 PIT 校验；不再为预热增加第二套持久化事件流。项目问题台账已按此结论更新。
- **时间语义注释**：校正 Quant 预准备、Researchflow CreateRun 和 WebUI Attempt API 的过期注释，明确 Quant 预准备先于 Run `SystemAsOf` 采样；未改变业务执行逻辑。
- **部署清单同步**：修正 Run 历史分页接口、首次设置密码后自动签发 Session、Owner Cookie HTTP/HTTPS 配置、Risk 自动预准备及历史盘口边界，以及 `/results` 与完整报告 `/result` 的验收区别。
- **验证边界**：本轮后续提交仅改中文注释和文档，没有修改业务逻辑；未为这些注释/文档改动重复运行 CI。最新完整自动化成功证据仍以上述两个 Run 为准。真实 NAS 部署、真实 Provider/Risk 数据、真实 LLM Gateway、RunResult 持久化回读及双浏览器恢复仍未验收；不能把 Browser Smoke 或 Required Checks 通过等同于生产闭环完成。
- **下一步**：以部署清单和当前 `repair_all` HEAD 核对目标环境配置，完成部署后的 Owner Session、真实行情/Risk Run、完整报告及跨浏览器回读验收；没有真实凭据或环境访问时保持 `NOT_RUN`，不使用合成数据替代。

## 2026-12-25 完整报告 PIT 与跨进程回读修复

- 报告 Evidence Materializer 原先误用 Quant Risk 的 `trade_date` 作为新闻发布时间上限，排除了晚于交易日、但早于 Run 冻结 `SystemAsOf` 的事后背景新闻。现统一改为 Run `SystemAsOf`；Risk 交易日只用于报告解释新闻时间位置。
- Ledger 复用时校验 Research Evidence 的 `SystemAsOf` 与当前 Run 一致；不匹配时作为数据完整性错误处理，不静默拼接其他截止时点的证据。
- MariaDB/Redis L3 正向 Feed Evidence 测试恢复，验证晚于 Risk 交易日但早于 Run 截止时间的新闻可作为背景证据进入报告。
- 增加全新 MySQL Run Repository 的持久化回读断言：报告的 RunRef、ResultRef、SchemaVersion 与 JSON 正文必须与授权读回结果完全一致。
- WebUI 另已修复历史 Run 切换、服务地址切换、新建 Run 时旧 `runReport` 残留问题；测试覆盖两处活动 Run 重置和新建 Run 重置。
- 当前业务代码基线：`9f0b491e79cb11f5ed5c0a5c05219773db1c3cc2`；代码验证基线：`1d9fc35a0b80e9a33a3814254f33c6ca9b2dbe5d`；其后仅追加本进度记录的文档同步提交，未改动业务代码。当前分支 HEAD 以 GitHub `repair_all` 引用为准。该 HEAD 的 Go Test Suite（Run `51728763199`）、Integration CI（Run `51728763271`）和 Required Checks（Run `51728763204`）均已成功，所有列出的 Jobs 均为 success。
- 代码与自动化状态已核实到当前 HEAD；真实 NAS 双浏览器登录、历史 Run 恢复、真实 Provider 新闻时间精度、真实行情/Risk 数据和真实 LLM Gateway 仍需现场验收。自动化 L3 使用合成来源，不能代替真实 Provider 证据。



---

## 2026-12-25 WebUI 日期级新闻展示修正与自动化结果

- 新增测试第一次失败的原因是测试误把报告视图的原始 `published_at` 字段写成 camelCase 断言；已修正测试字段，未改动服务端 DTO 或报告数据。
- 修正提交：`e3868f21`。
- 该代码提交的 WebUI checks 已通过（Run `51720123144`，包含 JS 语法检查与 760 项单元测试）；Browser Smoke 仍运行中，Required Checks / Integration CI 尚未完成。
- `d00e0cd9` 的 WebUI 单测 759/760 通过，唯一失败为测试字段断言，后续已修正。不得把旧提交失败套用到修正提交，也不得提前宣称整个仓库 CI 通过。

---

## 2026-12-25 WebUI 日期级新闻报告展示修复

- **问题**：后端 RunResult 的 `PersistedNewsItem` 已包含 `published_date`，但 WebUI 完整报告模型仅校验 `published_at`，渲染器也只展示 UTC 精确时间，日期级新闻在页面丢失发布日期。
- **修复**：报告模型现在要求 `published_at` 与 `published_date` 必须且只能提供一个；日期字段按真实日历日期校验。页面精确时间仍展示 UTC，日期级新闻显示“发布时间（仅日期）”和“未提供具体时刻”，不伪造午夜时间。
- **回归测试**：增加日期级新闻展示测试，以及双字段缺失、双字段冲突、非法日期的拒绝测试。
- **代码提交**：`92932d30`（模型校验）、`601b245a`（页面展示）、`e2fcd93f`（测试）、`c20de856`（日期格式校正）、`d00e0cd9`（修正测试字段断言）。
- **验证边界**：尚未执行本地 WebUI Test/Check/Browser Smoke；本轮最新 HEAD 的 CI 结果待确认。真实 NAS 报告回读和跨浏览器验收仍未完成。

---

## 2026-12-25 当前分支继续推进：问股历史顺序与日期级新闻报告

- **分支与基线**：仅在 `repair_all` 工作；开始时 HEAD 为 `94dd86b15bc3a8d3244a89969b0d0acc1dfeb1ea`。本轮没有使用其他分支上的提交。
- **StockQA 生产消息顺序已核实**：`internal/stockqa/storage/repository.go` 的 `ListRecentMessages` 先按 `sequence_no DESC LIMIT ?` 取最近消息，再在 Repository 内反转为旧到新；符合 `ConversationRepository` 契约。MariaDB 集成测试也断言最近两条按正确顺序返回，并覆盖 Owner 隔离。此项没有发现生产缺陷，不做无意义改动。
- **News → Research → Report 日期字段复核**：Candidate、News 版本、Research Evidence 和 Report Projector 均保留 `PublishedAt` / `PublishedDate` 两种精度；报告输入对日期级新闻明确标注“仅日期，未提供具体时刻”，时间分类不会把同日日期级新闻说成盘中已知。日期级 PIT 仍要求发布日期早于 cutoff 所在上海自然日。
- **补充报告层回归测试**：新增 `TestExplanationInputPreservesDateOnlyNewsPublication`，验证日期级发布时间进入报告模型输入时保持原始日期精度、不补造零点，并明确提示无法确认盘中发布时间。提交：`26bdbe6324ae03346ea261612f6eb86ce848ac0c`。
- **Quant 策略 Run 关联复核**：策略评估从指定 Run 的授权结果读取 Indicator/Factor，只允许同一证券、交易日和冻结 SystemAsOf；拒绝混合身份、混合 PIT、错误 Run 或非终态普通评估。当前未发现需修改的确定性问题。
- **验证边界**：本轮未执行本地 Go Test、Race、Vet 或 CI；新增测试需由本轮最新 HEAD 的自动化验证。NAS、真实 Provider、真实 Run 和跨浏览器恢复仍未验收。

---

## 2026-12-25 日期级发布时间贯通改造（最新进展）

- **当前基线**：`repair_all`，代码与文档当前基线 `343415cfc365fcb60e72f6215d2b68bbf57498b4`。
- **News 数据模型**：Candidate 区分精确 `PublishedAt` 和日期级 `PublishedDate`；NewsItem、NewsItemVersion、MariaDB 当前记录与版本记录均持久化日期级字段。日期不会补成零点或日末时间，观察/采集/入库时间不替代业务发布时间。
- **News Evidence**：Get/List、授权复核、Feed/Search 准入和分页快照均已传递日期字段。日期级新闻只有在上海自然日结束后才可见；同一上海自然日内日期级版本与精确时间版本内容冲突时，按不可比较歧义处理，不猜测顺序。
- **Research 与报告**：Research Evidence DTO、严格 PIT 校验、指纹、MariaDB 持久化、News 导入/授权复核、Report Projection/Projector 和 RunResult 均已接入日期字段。RunResult 契约升至 2.6.0；News Search Stage 升至 1.1.0；Server News Evidence HTTP 读/分页响应升至 1.1.0。
- **测试补充**：已增加日期解析、指纹变化、上海自然日边界、Research 导入、候选准入、报告时间分类、HTTP 响应和 MariaDB PIT 集成测试。MariaDB 集成用例覆盖同一上海日期内 date-only 与精确时间版本的歧义排除。
- **契约校验**：Research Evidence 2.1.0 Schema 已修正 News `published_at`/`published_date` 二选一约束；增加真实 Schema 编译与正反例验证。
- **自动化状态**：本轮 CI 曾发现 gofmt、重复 Schema ID、Research Evidence 测试夹具缺失业务时间、RunResult 版本夹具过期、Evidence 查询未使用导入等问题，已按日志修复。代码提交 `8f0d5a90` 的 Integration CI 与 Go Test Suite 在后续文档提交时被取消；当前 HEAD `343415c` 仅包含后续进度文档更新，没有新的完整 CI 结果。不能把旧 HEAD 结果套用到当前代码。
- **真实验收缺口**：真实 NAS 部署、真实 Provider 对日期精度的输出、真实 Run 报告和跨浏览器回读仍未完成。自动化通过也不能替代这些验收。News/Research 初始迁移结构已调整，现有开发库需清空并重新执行迁移。

**PIT 规则**：精确时间按 UTC 截止点判断；日期级新闻要求 `PublishedDate < cutoff(Asia/Shanghai).Date`。发布日期等于截止点所在上海自然日时不可见。日期级与精确时间版本落在同一上海自然日且内容不同，无法证明先后时整体排除。

---

## 2026-12-25 StockQA General 参数归一化

- 当前基线：`repair_all`，HEAD `cace21a2954e4dc01e70860e7b809b056db41d9c`。
- 修复问股解释器对 General 意图返回多余证券/时间/日线参数时造成的无必要准备失败：只在 LLM 解释器边界清空不参与 General 检索的字段，Quote/DailyBars 参数和 PrepareQuestion 的业务校验保持不变。
- 新增回归测试覆盖模型误带多余字段的情况；没有扩大数据域、放宽证券确认或 PIT 规则。详细记录见 `doc/stockqa/当前任务状态和进度.md`。
- 代码提交 `8f0d5a90` 的 Integration CI 与 Go Test Suite 因后续进度文档提交被取消，未取得完整测试结果；当前 HEAD 仅追加进度文档，没有新的自动化运行。真实 LLM Gateway、NAS 部署及跨浏览器验收仍未完成。

## 2026-12-25 Feed 日期级发布时间采集链回归覆盖

- 当前基线：`repair_all`，HEAD `efc26d909fc5c7fc9fe35bd992bed7e8a62dd088`。
- 对 Feed 采集路径补充日期级发布时间端到端单测：从 RSS `pubDate=YYYY-MM-DD` 经 CollectSource 转为 Candidate，验证保留 PublishedDate、不生成 PublishedAt，且不再标记发布时间缺失。
- 本次仅增加测试与同步进度文档，没有改动生产逻辑；具体 News 规则与提交记录见 `doc/news/当前任务状态和进度.md`。
- 前一代码基线 `b63ef225` 的 Required Checks、Go Test Suite 和 Integration CI 在完成前被取消；新 HEAD 尚无自动化运行记录，不能将前一基线已完成的模块 Job 视为新 HEAD 全量通过。

## 2026-12-25 Feed L3 失败定位与修复

- 当前工作基线：`repair_all`，News 测试修复提交 `31c32d7036e3652ae40c1ed7f9d9a15a1be51fe8`，清理未使用导入提交 `caba2d356d74d5673357c4b8d8397d288dc11450`，固定同一时钟采样点提交 `88ac2a173d38ad56e91920bad9dd8b66d6d2497b`。
- 复查 Integration CI 日志，失败仅发生在正向历史 Feed Evidence 子用例，Prepare Evidence 输出为 `empty`、`FeedNewsCount=0`；其他相关 Quant Stage 已正常产出。
- 根因是集成夹具仍按 Risk 的固定历史 `trade_date=2026-12-15` 构造新闻，而当前 News 窗口已按 Run 的 `SystemAsOf` 所在上海自然日向前取三天。夹具新闻超出当前窗口，测试数据与现行规则不一致。
- 已将夹具调整为相对执行时点生成窗口内的最近完整上海自然日新闻，并保留一条更早四天的窗口外新闻；Risk 历史日期与事实不变。未修改生产 PIT 规则、未放宽断言。
- News 模块进度文档已同步记录根因和修改边界。新 HEAD 尚未取得 CI 结果。
- 日期级发布时间待办已由本文档顶部的 2026-12-25 贯通改造记录替代；此前仅保存精确 `PublishedAt` 的状态已过期。

## 2026-12-24 CI 失败修复与个人使用流程复核

- **当前代码基线**：`repair_all`，业务代码提交 `999e1f892ee1e51f49cdc419f06ce4d2800d5632`。
- **上一 HEAD 的确定失败**：`6b1c48dc` 的 Required Checks / Go Test Suite 暴露两处旧测试仍期待整秒日终：Server 报告新闻 cutoff 测试仍期待 `23:59:59`；StockQA 日线查询测试仍使用整秒日期边界。生产代码返回完整的 `23:59:59.999999999` 是预期行为，不应回退。
- **已修复**：同步两处测试 Fixture 到当天最后一个纳秒。没有改动生产时间逻辑，没有放宽校验。
- **问股澄清提示优化**：PrepareQuestion 的通用澄清文案原先举例要求证券/公司名称、比较对象或时间范围；一般知识问题并不需要这些字段。现改为只要求补充当前问题真正缺少的必要信息，并明确不必拆分复合问题，也不必补充无关证券或时间条件；增加回归断言。
- **Researchflow 可选 Stage 复核**：`quant.research` 的 SMA20、Factor、Trend、Risk 独立执行，失败/降级只影响 Run 汇总状态，不阻断其他指标；未选策略时 Strategy Stage 跳过且不产生影响。策略 Stage 对 SMA20/Factor 使用 `DependencyFailureContinue`，缺少指标时由 Evaluator 给出 `not_evaluable`，不伪造数值。Report Research 的 News/SMA20/Factor/Trend/Risk Stage 也互不依赖；但完整报告仍要求有效 Risk 结果，保留风险底线。
- **StockQA 首版边界复核**：当前只支持 Quote、DailyBars、General。News/Research/Quant 读取尚未接入属于已记录的首版边界，不应在 StockQA 中伪造读取能力；常见财务、估值、新闻、公告、策略、量化、多证券比较问题应走 General 自然语言分析，并明确本轮没有项目证据，不应因缺少专用接口而直接拒绝。
- **验证状态**：`999e1f89` 的 Required Checks、Go Test Suite、Integration CI 均已触发，当前为 pending；没有把上一 HEAD 的失败或其他 HEAD 的通过结果套用到新提交。NAS 和真实 LLM Gateway 验收仍未执行。

---

## 2026-12-24 日线 PIT 测试修复与跨模块时间复核续记

- **当前代码基线**：`3297141f2442b59e358e5348a1a83ebf1415eb74`，分支 `repair_all`。
- **本轮 CI 失败根因**：最新 HEAD `d4441f5b` 的 Required Checks、Go Test Suite、Integration CI 均失败。Required Checks 与 Go Test Suite 的 gofmt 检查只指出 `internal/marketdata/service/daily_bars_pit_test.go` 多余空行；MarketData 构建失败则是日线完整性辅助函数改名后，`data_test.go` 仍引用旧的 `isCurrentIncompleteSessionBar*` 名称。Integration CI 在 Data MariaDB PIT 任务中也因同一编译错误失败，并非数据库行为失败。
- **已修复**：将 `data_test.go` 的测试调用统一改为当前 `isDailyBarIncompleteAt` / `isDailyBarIncompleteAtOnTradingDay`，并移除 PIT 测试文件多余空行；提交 `3297141f`。没有改动生产逻辑、放宽断言或调整 CI。
- **News 复核**：Evidence 的 Get/List PIT 均按 PublishedAt 与 Run SystemAsOf 筛选；`ListEvidenceRequest.Validate` 不再把 Run cutoff 与当前进程时间比较。分页快照创建/过期时间只管理 TTL，版本观察时间只作审计和排序。当前未发现需要增加额外时间限制的理由。
- **Researchflow 复核**：CreateRun 先通过数据库时钟冻结 SystemAsOf，再以同一值准备 Feed/Search 输入；输入准备完成后另读数据库时间生成 CreatedAt/DeadlineAt，不覆盖研究截止时间。News 窗口按 cutoff 的上海自然日向前三天，最终 PublishedAt 截止直接使用 SystemAsOf。
- **Risk 复核**：盘口来源 ObservedAt 必须不晚于 cutoff；Quant 消费端进一步核对盘口所属上海交易日、收盘后盘口不能早于当日收盘，盘中盘口不能超过 15 分钟；涨跌停池按请求 TradeDate 精确绑定；交易状态与盘口证券身份必须一致。未发现可以通过删除门禁简化的错误限制。
- **当前验证边界**：修复提交后尚未等待新 CI；本轮未执行 NAS 部署或真实 Provider/Run 验收。`d4441f5b` 的失败结果不能套用到新 HEAD，但也不能提前宣称修复后通过。

## 2026-12-24 时间约束整体 Review 与修复

- **最新代码基线**：`repair_all` 分支最新业务代码提交 `977c0815f602bb2347edd94ad8a9958e3745f1b6`。本轮只修改 `repair_all`，未切换分支。
- **Researchflow**：Run 研究截止时间在输入准备前由数据库时钟冻结；Risk `trade_date` 不再覆盖 Run cutoff，也不再决定 News 窗口。
- **MarketData / Quant**：日线 PIT 按实际 `trade_date` 判断，不再用请求 `EndDate` 代替实际行情日期；删除 Data 历史读取与应用当前时钟的重复比较；Quant Close Series 不再用 `trustedNow` 做第二次时钟校验；Risk 交易日期按上海日期判断。Data `DailyBarsAsOf` 排除 `IsPartial` 记录，并按研究截止时点执行 15:05 日线收盘完成边界，避免后采集的完整日线倒灌到当天盘中历史研究；Close Series Builder 再次拒绝 partial bar。
- **横截面研究日线**：Feature/Outcome 日线不再要求 Provider 提供 `BusinessAvailableAt`，只按 `TradeDate` 和交易日历窗口判断；决策日基准收盘价也不再要求秒级可用时间。历史证券池成员资格仍保留 `BusinessAvailableAt` PIT，避免未来成分股信息泄漏。
- **Research Context / StockQA**：UTC 时间按实际零偏移判断，不再依赖 Go `Location` 对象身份；Research Data 时间字符串接受等价的 `Z` / `+00:00` 表示。
- **News**：`published_at` 是唯一业务时间。Researchflow News 窗口按 Run cutoff 所在上海自然日向前三天，截止点直接使用 Run cutoff；Get/List Evidence、分页快照和 Cursor 不再因应用时钟与 DB cutoff 有轻微偏差而拒绝请求。`system_observed_at` 只作审计/排序，快照 CreatedAt/ExpiresAt 和 Cursor IssuedAt/ExpiresAt 只负责 TTL。
- **保留的业务门禁**：新闻发布时间不能晚于研究 cutoff；日线交易日期不能晚于 cutoff 日期；Risk 的盘口、涨跌停池、交易状态来源事实必须在 cutoff 前可用；同一事实的身份、版本、快照绑定和真实质量仍须成立。
- **Risk 日期与 UTC 校验续查**：Risk Stage 的 `TradeDate` 必须按 `Asia/Shanghai` 日期与 `SystemAsOf` 比较，不能截取 UTC 日期；UTC 合法性按实际零偏移判断，不比较 Go `Location` 对象身份。已补充上海跨日边界和零偏移时区回归测试。
- **StockQA 时间窗口简化**：原先“近 N 天”被硬限制为 365 天，但 Data 日线读取已有最多 2000 条的实际数据量上限；一年上限没有对应的业务门槛。现将自然日窗口上限调整为 9999 天，长窗口的实际返回量仍由日线条数限制和 Data 覆盖证据控制，避免用户查询近两年/多年时被无故拒绝。
- **历史日期日终精度**：`EndOfDayUTC` 原先只返回 `23:59:59.000000000`，会漏掉当天最后一秒内的微秒/纳秒数据。现改为北京时间当日最后一个纳秒 `23:59:59.999999999`，StockQA 的日期模式校验和回归测试同步使用完整日终边界；当前时点和明确 RFC3339 时点语义不变。
- **盘中日线 PIT 边界**：发现历史读取若只按 `TradeDate`，会让 15:05 后采集的完整当日日线出现在 15:05 前的历史截止点。现复用 Data 已有的 15:05 收盘完成规则，按查询的 `asOf` 而非当前采集时刻排除尚未完成的当日 K 线，并增加 15:04:59 / 15:05:00 / 16:00 边界测试。
- **Required checks 失败处理**：`95eaa4c7` 的 Required checks 失败原因为 `internal/quant/stage/risk.go` 的 `err` 在同一作用域重复声明（前序增加上海时区加载时已声明）。已删除重复声明，保留已有 `err` 变量供后续 Creator 调用复用，提交 `977c0815`；修复后的新 HEAD 尚待自动化重新验证。
- **准备顺序注释校正**：实际调用顺序为先冻结 Run `SystemAsOf`，再执行输入预准备，最后读取数据库时间生成 `CreatedAt`/`DeadlineAt`。已同步修正 Quant 预准备与盘口适配器注释，避免把三种时间用途混为一谈。
- **UTC 处理**：不再比较 Go `Location` 对象身份；绝对时间校验按零 UTC offset，写入数据库或 Manifest 前规范化为 UTC。Data/Quant Repository 的快照复用、审计和策略游标入口也已同步修正。横截面研究的 DecisionAsOf/ResearchSystemAsOf 仍分开表达决策时点和研究结果截止时点。
- **Risk/盘口续查修复**：发现 Data OrderBook Collector 错误要求盘口来源日期等于 Run `SystemAsOf` 日期，导致历史交易日盘口无法用于当前创建的历史研究 Run。现 Collector 只检查来源 `ObservedAt` 不晚于 cutoff；实际 `TradeDate` 绑定继续由 Quant Risk 消费端校验。新增回归测试覆盖跨日期复用。
- **Rank IC**：Observation 移除 `FactorAvailableAt` / `ForwardReturnAvailableAt`，不再从日线交易日拼接伪精确时间；Feature/Outcome 由 Data Snapshot 按 TradeDate 校验，OutcomeEndDate 不能晚于研究截止日。
- **纯日线计算 Facade**：SMA20、Factor、Trend 不再注入应用进程时钟；`CalculationContext.Validate`、Indicator/Factor Context API 也移除无效 `trustedNow` 参数。Run cutoff 与 Data Snapshot 的绑定已足够，Risk 仍保留实际评估时钟。
- **Run-scoped 快照缓存**：保留当前时钟只用于三小时缓存 TTL 和清理，不参与日线 PIT 或计算结果判断。
- **验证状态**：前一代码 HEAD `8e7df003c52fed852f48ffffd946c44387a03ddf` 的 Required checks、Go test suite 成功；Integration CI 失败，根因是 `quant.risk` 因历史盘口被 Collector 的错误日期相等检查拒绝而降级。随后 `4b103936`、`9e09b869` 修复历史盘口复用和 Risk 日期/UTC 校验；`999b4991` 放宽 StockQA 自然日窗口，`19989f65` 校正时间表达式正则声明。最新业务代码 HEAD `1f7ebbd9e72706b05975bf05b9837aa40b10ec8f` 尚未执行对应 Go Test、Race、Vet、CI，也未做 NAS 真实数据 Run 验收；历史日期日终精度和盘中日线 PIT 边界修复均包含在该待验证代码中。不能把前一 HEAD 的成功结果套用到新代码。
## 2026-12-24 Research Context 质量映射修复

- **代码基线**：`repair_all` 分支，提交 `2708e232dab69e2a66bb58910aa6332dd6e26506`。
- **发现的问题**：Report Projector 在有新闻 Evidence 时，无论 Evidence 的实际质量如何，都将 Context Section 和 QualitySummary 固定标为 `degraded`；全部有效的新闻 Evidence 因此被错误降级。
- **修复内容**：全部 Evidence 的 `QualityStatus` 均为 `valid` 时，Context Section 与 QualitySummary 标为 `valid`；存在任一非 `valid` Evidence 时保守标为 `degraded` 并记录 `news_evidence_quality_not_valid`；无新闻 Evidence 仍按可选缺失标为 degraded。
- **回归覆盖**：有效 Evidence 不再被错误降级；非 valid Evidence 仍会降级。测试已补充，但本轮按用户要求未运行 Go Test、Race、Vet 或 CI。
- **未改变**：News 授权、PublishedAt/PIT 检查、Run 关联、Risk 必要输入和 LLM 非权威边界。

---
## 2026-12-24 RepairAll 最新核验节点

- **代码核验基线**：本轮业务代码提交 `2708e232dab69e2a66bb58910aa6332dd6e26506`；文档同步提交后，`repair_all` 当前分支 HEAD 为 `ad96bf424857556a927c6a22a0ae565bff5b9398`。本轮只在 `repair_all` 工作。该业务代码 HEAD 的 CI 尚未核实完成；最近一次整组自动化通过基线仍是历史 SHA，不能把旧结果套用到当前代码。
- **StockQA 主线**：SQA-006 回答生成、SQA-007 会话/消息持久化、SQA-008 Owner API、SQA-009 WebUI 接入和服务端历史恢复代码均已具备。最近 8 条历史消息在提交开始时读取；只把完整成功的 user/assistant 轮次加入上下文，失败轮次、未完成轮次和并发交错后无法确认归属的消息不进入上下文。当前仍待真实 LLM Gateway 追问和 NAS 跨浏览器恢复验收。
- **StockQA 历史读取**：会话列表已使用服务端复合游标分页，WebUI 逐页读取；消息历史按序号游标逐页读取并校验连续性。此前“最多 100 个会话且无游标分页”的记录已过期。
- **QSR-005 策略主线**：策略定义/不可变版本、精确 Decimal 规则求值、可信 Run 结果读取、可选策略 Stage、Owner API、多规则 WebUI 和服务端历史恢复链已接入。MariaDB/Redis Worker L3 已覆盖同一 Run 的多指标 Factor 结果及独立 ResultID；真实 NAS Owner Session 历史读取和跨浏览器策略结果回读仍待完成。完成前不启动 QSR-006 回测。
- **当前模板身份**：`quant.research@1.4.0` / 合并 Output Registry `1.10.0`；`report.research@1.4.0` / 合并 Output Registry `3.2.0`。
- **HTTP 契约**：Quant 策略 Owner API（SRV-CTR-003）和 StockQA 会话/问股 API（SRV-CTR-004）已有 OpenAPI 与中文接口说明；请求体超限统一映射为 413；Owner Session 默认 Cookie 名为 `owner_session`。
- **News Evidence**：无新闻降级报告 L3 已通过；正向 News Evidence→Report 的合成来源 MariaDB/Redis L3 也已有通过记录。合成来源和显式版本绑定只证明内部报告链路，不证明真实 Provider 的正文版本首次公开时间或 PIT 资格；CNINFO 真实版本时间证据仍待核验。
- **其他真实环境边界**：NAS 部署、真实 Owner Session 跨浏览器验证、真实外部 Provider 和真实 LLM Gateway 调用不能由 CI 代替。
- **旧 Analysis 链**：当前树中已无 `internal/analysis` 业务包，也没有旧 `/api/v1/analysis` HTTP 路由；`cmd/analysis-api/main.go` 只是历史命名的启动入口，实际调用 `internal/server/bootstrap.Run`。
- **当前剩余主线**：真实行情与 Risk Run、真实 News Provider PIT、真实 LLM 报告 Generate/持久化/WebUI 回读、StockQA 和 QSR-005 的 NAS 跨浏览器验收。Notification Worker/RecipientDirectory 属可选支线，不阻断分析主链。
- **执行约束**：当前优先推进不依赖 CI 的源码 Review、调用链核对和文档对齐；不等待 CI 才继续。任何代码/文档状态均区分“已实现”“自动化通过”“真实部署/数据验收”。

---

## 2026-12-22 Researchflow Run 历史跨浏览器恢复

- **代码基线**：分支 `repair_all`，本轮业务代码提交 `8ebbe902e2ba284a188beceac04d05e37592bc87`。本轮只修改 WebUI 与对应验收测试，没有切换分支，也没有修改其他分支。
- **服务端能力复用**：复用现有 Owner Session 保护的 `GET /api/researchflow/runs` 游标分页接口；不新增历史表、不新增第二套 Run Repository，也不改变 Run/Stage 持久化协议。
- **WebUI 改动**：新增 Run 历史 API 封装、响应契约校验、模板/状态/日期/文本筛选和游标分页；最近研究列表从服务端读取，点击 RunRef 后继续复用现有 Run 聚合、Stage、Attempt 和结果读取链。
- **浏览器状态边界**：研究历史列表不再从 localStorage 读取或写入；localStorage 只保留当前活动 Run 引用作为同一浏览器的便捷入口。切换浏览器后，使用同一 Owner 身份登录即可重新查询服务端历史。工作区导入后不会把旧活动 Run 引用重新写回本地入口。
- **真实性约束**：历史列表不自行推断证券代码、Run 级失败代码或错误消息。服务端历史摘要没有提供的字段不在 WebUI 伪造；具体 Stage 失败原因继续从对应 Stage 详情读取。
- **新增验收**：API 分页请求测试、历史响应校验/筛选测试、RunRef 恢复测试；浏览器验收使用全新 Browser Context，不预置本地历史，验证重新登录后仍能看到服务端 Run。Run Flow 的部分完成、失败、聚合恢复和迟到响应隔离继续由现有浏览器验收覆盖。
- **自动化状态（代码 HEAD 8ebbe90）**：WebUI checks success；WebUI browser smoke success；Required checks success（包含 Go Vet、Go Test 和模块依赖边界检查）。Integration CI 的 root Go tests/compile 步骤仍在运行，不能提前标记为通过。
- **历史边界说明**：截至该节记录的 2026-12-22 节点，StockQA Conversation/Message 尚未完成；后续已完成 SQA-006 回答生成、SQA-007 会话/消息持久化和 SQA-008 Server API，当前推进 SQA-009 WebUI 与真实部署跨浏览器验收。
- **真实验收**：本轮浏览器验收使用 API Fixture；尚未在 NAS/真实 Owner Session 下执行双浏览器登录、真实 Run 历史读取和真实策略结果回读。自动化通过不等于真实部署验收。
---

## 2026-12-19 Data PIT Service 边界 Review

- **代码基线**：分支 `repair_all`，起始 HEAD `138891196929b65d14b3b1fae3a3ad60ae7486b3`。
- **Fundamentals**：Repository 返回指定证券/报告期的全部本地修订；Service 合并本地曾观察到的三大报表来源版本，再按每个分区的公告日期/AvailableAt 过滤。对来源时间未知、同版本身份内容冲突的分区不回退旧版本；本地采集、观察和入库时间只作审计。
- **Valuations**：Repository 按请求证券集合指纹返回全部修订；Service 按 ProviderTimestamp、ProviderReportDate 及各指标时间的保守边界做 PIT，来源时间并列且内容冲突时返回歧义；同一来源存在有效但业务时间未知的修订时，不把旧估值当作确定结果。
- **SecurityTradingStatus**：Repository 返回指定证券/交易日的全部修订；Service 要求来源 AvailableAt，未知时间的修订会阻止同来源旧版本回退；同一业务时间内容冲突时明确不可用。FetchedAt/SystemObservedAt/RecordedAt 不参与历史准入。
- **发现并修复 nil 接收者问题**：`ValuationsAsOf` 原先在检查 `s == nil` 前调用 `s.nowUTC()`，nil DataService 会 panic。现将 nil 检查前移，返回 `ErrValuationsAsOfUnavailable`，并新增 nil 接收者回归测试。该修复不改变正常估值 PIT 选择规则。
- **尚未发现需要重构的重复实现**：三类数据的业务时间粒度不同（报表分区公告日期、估值快照/指标时间、交易状态 AvailableAt），不应强行抽成统一版本选择器。
- **验证状态**：本轮完成源码 Review 和测试代码补充；未运行 Go Test/Race/Vet/CI、MariaDB 集成、部署或真实 Run 验收。
 
## 2026-12-19 Quant Risk / News Feed / Report Output Review

- **代码基线**：分支 `repair_all`，起始 HEAD `8e4d0c246a5705048961f16fa57917c1abff3eed`。
- **Quant Risk 结论**：三类事实（交易状态、盘口、涨跌停池）按独立授权快照分别准备；单类输入不适用会收集为 MissingFactReason 并继续准备其他事实，普通基础设施/授权错误则阻止生成 Risk 决策。Quant Application 汇总三类事实并生成唯一 Decision；Researchflow 只映射该结果，不重新计算风险。Pass/Reject 是有效决策；Unknown 映射为 StageFailed，不能被当作完成评估。Risk Reject 不等于执行失败，报告必须保留 Reject。
- **News Feed 入库与增强分离**：正式 Ingest 成功后先收集已持久化 Observation 的 NewsID；后续 Availability Evidence 记录/复核失败只产生来源 Warning，不清除 NewsID、不回滚已入库记录。采集/入库状态决定 Feed 主状态，可用性证据属于增强信息。当前实现符合“已入库数据不能因增强证据失败而丢失”的要求。
- **Stage Output 到报告**：Stage Output Registry 按 StageCode + OutputType + SchemaVersion 精确匹配，并验证 Payload、QualitySummary、执行身份和诊断引用；无旧版本回退。Report Projector 只接受成功/降级 Stage 对应的 Quant 结果，且 Risk 必须存在成功/降级 Stage 结果；之后再从 Quant Risk Envelope 解码并验证 Decision 与 ResultStatus 一致。Risk 缺失或执行失败时不生成完整报告；Reject/Unknown 不允许由指标分数或 LLM 覆盖。
- **News skipped 状态复核**：News Search/Feed 模板均将 OnSkipped 和 OnFailed 配置为 PropagateFail；report.research 则把 skipped/failed 等非成功状态传播为 partial。当前 News Search 执行器将聚合后的 skipped 映射为 StageFailed，而不是 StageSkipped；在现有模板下 Run 传播结果相同，但 Stage 诊断语义会显示 failed。暂不改状态映射，避免在未确认 StageSkipped 是否可由运行中 Executor 合法产生前引入状态机变更；后续可单独核查统一语义。
- **本轮注释**：为 Quant Risk 三类事实准备、缺失与执行错误区分、权威决策边界，以及 News Feed 正式入库与可用性增强分离、Report Projector 的 Risk 必要输入补充中文注释。
- **验证状态**：本轮为注释和代码路径 Review，没有改变业务逻辑；未运行 Go Test/Race/Vet/CI，也未进行 NAS 部署或真实 Run 验证。

## 2026-12-19 Data / News / Quant Stage 执行链路 Review 续审

- **代码基线**：分支 `repair_all`，起始 HEAD `1e43a3f532a550ce888fbe3d624cb552f9be6f8f`。
- **已复核 News Search / Feed / Prepare Evidence**：Search 使用 Run 冻结的 Provider 白名单；历史快照中已授权但当前已移除的 Provider 会明确输出 skipped，不会被其他 Provider 替代。Feed 使用冻结的 Source/Endpoint 引用，并区分可重试 partial 与不可重试 partial。Prepare Evidence 只汇总已有输入，不采集数据，也不建立新闻与股票的关联关系。
- **已复核 Quant Stage 执行边界**：SMA20、Factor、Trend 使用 Data 授权 Close Series Snapshot，再调用 Quant Facade；Risk 分别准备交易状态、盘口和涨跌停池授权快照，再调用 Quant Risk Facade。输入不适用映射为 blocked，授权/执行故障保留失败原因，insufficient_data 作为 degraded，不将其伪装成成功。
- **Data PIT 约束**：Close Series Builder 要求显式 SystemAsOf、匹配的快照 cutoff、真实交易所日历、足够覆盖和可验证的精确 Close 证据；不因采集时间较晚而自动拒绝历史数据，也不以审计时间替代来源业务时间。
- **本轮发现的待核验点**：News Search 和 Prepare Evidence 将 `skipped` 业务状态映射为 `StageFailed`，而非 `StageSkipped`。目前先记录语义核验项，不擅自改变状态机映射；需对照模板的 `on_skipped`、报告状态传播和现有消费者后再决定是否修复。
- **本轮注释**：为 News Search/Feed 执行器及 Prepare Evidence 执行器补充面向 Go 初学者的中文注释，解释资源快照、历史 Provider 不替代、状态映射和输出保留边界；没有改动业务逻辑。
- **未完成**：继续核验 Quant Risk 的完整错误分类与缺失事实组合、News Feed 的部分采集/写入失败语义、Stage Output Registry 对上述结果的最终校验，以及这些状态到报告和 WebUI 的实际映射。尚未运行整体测试/CI，也未进行 NAS 部署或真实 Run 验证。

## 2026-12-19 分析主链 Review 与 Go 中文注释进展

- **当前代码基线**：分支 `repair_all`，HEAD `d58d0ca6836173fb7f2c612b46cb47a7a859810b`。本节只记录本次分析主链 Review 和注释工作，不代表真实部署或真实 Run 已验收。
- **Review 范围**：复核 Run 创建与参数冻结、模板解析与依赖排序、模块能力装配、Scheduler、Worker Pool、Stage Executor/Adapter/Dispatcher、Stage 状态汇总、Run Finalizer、Report Projector 和最终结果校验。
- **已补充 Go 初学者中文注释**：说明 Run/Stage/Attempt 的区别、幂等提交、SystemAsOf 与 Deadline 的区别、模板适用性和拓扑排序、依赖调度、并发执行、执行权/租约/Fencing Token、模块适配、输出校验、重试、Risk Gate、报告投影和 LLM 非权威边界。涉及文件包括 Researchflow 的 CreateRun、Executor、Worker、WorkerPool、Scheduler、Template、State Machine、Module Workflow、Stage Adapter、Dispatcher、Finalizer、Report Projector、Result Composer，以及 Server 组合根和 Research Context 幂等处理。
- **Review 发现并修复：Context 时间语义混用**：原 Report Projector 将 `ContextSectionRef.AssembledAt` 写成历史研究截止时间 `SystemAsOf`。现改为通过 Researchflow 数据库 UTC 时钟取得实际组装时间；`SystemAsOf` 仍独立保存研究允许使用信息的截止时间，两者不再混用。
- **幂等重试同步修复**：Context 的 `CreatedAt` 和 Section 的 `AssembledAt` 是首次写入的审计时间，不属于语义内容。Research Application 在比较同一幂等请求时忽略这两个首次写入时间，但继续严格比较研究问题、SystemAsOf、证据引用、质量和版本等内容；重试返回第一次持久化的时间，不重复创建 Context。已增加 AssembledAt 变化时仍正确幂等回读的测试。
- **当前判断**：本轮未发现需要放宽 Stage 依赖、Risk Gate 或 PIT 规则的理由。分析主链的流程边界和状态流转已有较清晰实现；本轮 Review 聚焦 Researchflow 编排及报告链路，不代表已逐一审计 Data、News、Quant 内部所有业务算法和 Provider。
- **验证状态**：最新代码提交 `d58d0ca6836173fb7f2c612b46cb47a7a859810b` 的 Go Test Suite、Integration CI 和 Required checks 已触发，核对时分别为 pending / pending / queued。尚不能标记通过；也未进行 NAS 部署或真实 Run 验证。
- **待继续**：CI 完成后统一检查 Go Test、Integration CI 和 Required checks；随后继续审查 Data/News/Quant 各 Stage 的真实执行入口与输出映射，重点确认可选输入降级、必需输入阻断、Risk 独立性和诊断字段能否从真实 Run 追溯。

## 2026-12-19 Quant 日历阻断复核与当前验证状态

- **当前代码基线**：分支 `repair_all`，HEAD `2bc2452da2539c97ac80e7f84db180cf8398a3c1`。本节状态以该提交为准。
- **CI 状态**：WebUI checks、WebUI browser smoke、Required checks、Integration CI 均 completed/success。该结果只证明当前提交通过自动化验证，不代表已部署或真实 Run 已通过。
- **Run 诊断导出**：`2bc2452` 修复了 WebUI 仍读取旧 `runResult` 结构的问题，改为读取 Researchflow 的 `runView`、`resultSummary` 和 Stage 诊断；新增 Stage Output 引用及结果读取状态。真实 Run 需重新导出，才能验证字段映射在生产数据上的表现。
- **Quant 日历阻断复核**：当前 Data/Quant 代码仍会在交易日历不可用时阻断 Close Series。具体链路是：`dailyBarCoverageEvidenceAsOf` 无法取得历史交易所日历时退回 `weekday_estimate`；Data 将该结果标记为 degraded，并把日线质量降级；Close Series Builder 和 Quant 适用性校验拒绝该输入。该门槛用于避免把估算工作日当作真实交易日历、漏掉实际交易日缺失，不能仅为提高 Stage 成功率而删除。
- **已存在的历史日历补采能力**：`TradingCalendarAsOf` 在历史日历快照不存在时，会尝试调用已启用的日历 Provider 补采并持久化。BaoStock 日历 Provider 返回完整日期覆盖，但因未提供来源发布时间而标记 degraded；如果唯一质量原因确实只是发布时间未提供，且完整日历已有不可变 `CalendarRef`，Close Series 专用逻辑允许使用，并保留时间元数据 warning。因此“晚采集”本身不是拒绝原因。
- **尚未定位的真实阻断原因**：之前的 Run `run_c962ad1ed09370553fd6e6e835fad43f` 中，`quant.factor`、`quant.sma20`、`quant.trend` 都因 `*_input_calendar_quality_invalid` 阻断。当前代码审查尚不能确定当时究竟是日历 Provider 请求失败、完整日历持久化失败、运行环境 Provider 配置与仓库样例不一致，还是日历存在发布时间缺失以外的质量原因。不得猜测归因。
- **下一步**：将当前 HEAD 部署到目标环境后，使用相同证券和研究截止时间重新执行对照 Run。重点查看 Stage 的 `InputQualityFacts.coverage_warnings`、`coverage_basis`、`calendar_quality`、`trading_calendar_ref`，以及 Data 日历 Provider 的请求/持久化日志。若只是可事后补采的真实历史日历缺失，修复 Provider/持久化链路；若日历数据本身不完整或来源冲突，继续阻断并明确原因。不得把 `weekday_estimate` 提升为真实日历。
- **范围控制**：本轮不扩建 News Provider 通用读取体系；Provider 诊断展示暂缓，先解决并验证实际 Quant 阻断。

## 2026-12-18 最新核验结论

- **当前代码基线**：分支 `repair_all`，HEAD `f9f1ed60b519669fb1454cadc6e5cca1964a7644`。本节状态以该提交为准。
- **CI 状态**：Go Test Suite Run `50219190567`、Integration CI Run `50219190459`、Required Checks Run `50219190476` 均 completed/success。Go Test Suite 已结束，不再是 in_progress。
- **Live Provider Probe 状态**：Run `50219190469` completed/success，但该次 push 触发的所有真实 Provider 探测步骤均 skipped；不能把 Job success 解释为真实 Provider 验收。此前真实探测 Run `50214163566` 已执行过，结果和未通过项沿用对应验收记录，不要求重跑整套公共探测。
- **权限与开关**：当前 `configs/marketdata/providers.json` 中 Tushare 的总开关及所有能力开关均为 false，Hithink 的总开关及所有能力开关也均为 false。两者的 Provider 实现、接口和调用逻辑继续保留；权限不足只通过配置关闭能力，不在代码逻辑中加入权限硬门禁，也不删除能力。后续取得权限后再通过配置启用并做针对性真实探测。
- **本轮 PIT 审计修复**：
  1. DailyBars PIT 仅按来源业务时间 `ProviderTime` 判断历史准入，不再要求 `FetchedAt`、`NormalizedAt`、`SystemObservedAt` 非空；MariaDB 回归覆盖晚采集和本地审计字段缺失。
  2. Fundamentals 将采集入口严格校验与 PIT 历史读取校验分离；PIT 不再要求快照 `FetchedAt`，也不使用分区采集/观察时间作为准入条件。Fundamentals MariaDB PIT 集成通过。
  3. Adjustment Factors 的 PIT 重建仅以来源 `AvailableAt` 决定历史可用性；本地审计字段缺失时保留 nil，不拒绝因子或解引用空指针。
  4. Valuations 将采集入口严格校验与 PIT 校验分离；快照级和单项 `FetchedAt` 不再作为历史准入条件，来源 `ProviderTimestamp` / `ProviderReportDate` 仍严格校验。
  5. Security Trading Status 将采集入口严格校验与 PIT 校验分离；PIT 按来源 `AvailableAt` 判断，缺少本地 `FetchedAt` 不会隐藏来源时间未知的修订。
  6. Quant 日线授权 Payload 升级为 1.4.0；`ProviderTime` 是必需来源业务时间，`FetchedAt`、`NormalizedAt`、`RecordedAt`、`SystemObservedAt` 均作为可选审计字段保留。Data App DTO → Server Adapter → Quant DTO 的传递已补齐。
  7. Quant 在消费授权快照时逐条验证 `ProviderTime <= SystemAsOf`；审计字段晚于 cutoff 或缺失不影响来源时间已证明的历史数据。对应 Builder、Schema、Adapter、Stage 回归及 Quant Fuzz/Race/Vet 已覆盖。
- **Tushare 三大报表**：三类报表多版本 Provider 已实现，遍历 report_type 1–12，保留来源日期、版本身份、内容指纹、请求字段原始 JSON 和映射指标；复用 `market_data_fundamental_versions.metadata` 追加持久化，历史读取合并已观察版本后按来源公告日期做 PIT。自动化测试和 MariaDB 历史回读通过。真实接口权限/返回语义尚未验收，但当前 Provider 开关保持关闭；这不阻止代码能力保留和其他 PIT 工作继续。
- **Risk 事实链路**：交易状态、盘口快照、涨跌停池按来源业务时间与 Run cutoff 判断；缺少/超时/未知事实保留 unavailable/reject/unknown，不使用本地采集/入库时间冒充来源可用时间。真实 2026-12-11 OrderBook/LimitPool 历史来源证据仍需在真实 Run 中核验。
- **LimitPool**：Hithink 全量涨跌停池 Provider、分页完整性校验及 PIT 截止点专项探测代码已补齐；当前 Hithink 开关关闭，新的 Hithink 专项真实探测尚未执行。Eastmoney 来源缺少可验证业务就绪时间时必须保持不可用于历史 PIT，不以本地采集时间补齐。
- **News**：CNINFO 公告披露日不能证明当前正文/附件具体版本首次公开时间，生产版本绑定资格继续默认不通过；合成正向 fixture 只验证下游链路，不代表 CNINFO 真实来源通过。
- **Researchflow 最终报告**：失败、阻断、超时、取消或排除的 Quant Stage 不作为权威结果；News Evidence 缺失保留 unavailable/degraded；Risk 是完整报告必需输入，Risk reject/unknown 不可被正向指标或 LLM 覆盖；LLM 失败不改变确定性结论；完整报告不可用时不写 `result_ref`，Run 降为 partial。
- **研究时间规则**：目标研究日为 2026-12-11 收盘后，`system_as_of` 固定北京时间 `2026-12-11 23:59:59`。12 月 12 日及以后产生或公开的信息不得进入该研究；12 月 16 日采集的历史数据只有在来源业务时间能证明不晚于 cutoff 时才可使用。FetchedAt、NormalizedAt、SystemObservedAt、RecordedAt 只保留审计，不得替代来源业务时间。
- **尚未完成**：当前尚未证明最新代码已部署到 NAS；尚未完成包含可用历史行情、正向 News Evidence、Research、Quant/Risk、Finalizer、Report、LLM 和 WebUI 持久化回读的真实 2026-12-11 Run。CI 通过不等于真实部署、Provider 或 Run 验收通过。

### 下一步执行顺序

1. 不再把 Tushare/Hithink 权限当作代码任务阻塞项：保持当前配置开关关闭，保留全部实现；有权限后再单独做真实源端验收。
2. 完成部署前代码基线核对和配置核对；用户清空数据库后部署当前通过 CI 的代码，检查 Migration、服务启动、Data/News/Researchflow 装配和授权读取。
3. 执行 `2026-12-11 23:59:59 +08:00` 历史 Run，逐项核对 DailyBars、Fundamentals、Adjustment Factors、Valuations、交易状态、OrderBook、LimitPool、News 的来源业务时间、版本身份和 unavailable 原因。
4. 验收正向 News Evidence → Research Context/Claim → Quant/Risk → Finalizer → Report → LLM → WebUI 回读。无法证明的 CNINFO 内容版本、Risk 历史事实或其他来源数据必须明确不可用；不能用实时数据冒充。
5. 只有真实 Run 与报告持久化回读通过后，才将整体状态标记为可用。

## 2026-12-15 当前核验结论

- **当前代码基线**：分支 `repair_all`，核验起点 HEAD `f613789cb5e514d4cec08e44f9b67a7216a57099`；本轮修复提交后以新提交 SHA 为准。
- **最近自动化基线**：HEAD `f613789cb5e514d4cec08e44f9b67a7216a57099` 的 Required Checks、Go Test Suite、Integration CI 均 completed/success。该结果只覆盖自动化测试和构建，不代表目标 NAS 部署或真实 Run 已验收。
- **Researchflow 参数 Schema**：9 份当前参数 Schema 已统一由 `internal/researchflow/bootstrap/schema/*.schema.json` 作为运行时嵌入源；`doc/researchflow/schema/` 是生成文档副本，并由测试校验字节一致。此结论只针对这 9 份 Researchflow 参数 Schema，不代表全仓所有 Schema 已统一。
- **News Search 取消处理**：复核发现请求取消与最后一个 Provider 结果同时就绪时，select 可能先消费结果并漏传取消状态。本轮修复为结果收齐后仍检查 `ctx.Err()`，并增加重复回归测试。
- **RiskDecision 边界**：Quant RiskDecision 仍是风险结论唯一来源，不允许 score/LLM 覆盖。当前 `report.research` 未启用 Run 级 `hard_risk` gate；因此不能把“风险结论不可覆盖”描述成“Risk reject 必然阻止 Run/报告成功”。
- **真实验收缺口**：正向 News Evidence → Research Context/Claim → Quant/Risk → Finalizer → Report → WebUI 回读的真实部署闭环仍未证明。无新闻降级报告 L3 和 CI 通过不能替代该验收。
- **文档口径**：下方较早日期和旧 SHA 的记录保留为历史记录；与本节冲突时，以本节及各模块最新状态入口为准。


## 2026-12-14 跨模块续修进展

- **WebUI 分析入口**：股票详情页直接发起分析时，先等待研究页的默认交易日读取完成再提交；保留用户已选的历史分析日期，不把交易日写死。浏览器验收覆盖了股票详情研究入口。
- **Run / Stage 展示**：Run 汇总不再根据多个 Stage reason code 拼接不存在的错误详情；失败原因仍由真实 Stage 及其 reason code 展示。失败 Run 的浏览器夹具同步为终态 Stage，避免 Run 已终态但 Stage 仍 pending 的矛盾数据。
- **选股页**：修复本地筛选结果缺少格式化函数依赖的问题；批量加入自选所需的自选股渲染能力通过组合根注入，不再跨模块裸引用。快照失效和批量添加失败均提供具体原因。
- **浏览器验收**：修复测试中的旧分区导航和股票资料入口路径。当前 Chromium smoke 已通过 Run Flow、股票研究、数据质量、选股交互、行情分页生命周期及跨标签页验收。
- **自动化基线**：HEAD `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859` 的 WebUI checks、WebUI browser smoke、Integration CI、Required checks 均 completed/success；包含 gofmt、go vet、Go tests、News/Research/Researchflow 跨模块测试、Worker Bootstrap MariaDB/Redis 集成、Quant/Research L3 集成及 WebUI 构建。
- **报告边界**：真实 MariaDB/Redis 的 `report.research` 无新闻降级报告已验证 Stage 输出、Report Projector、持久化和授权读回；它只证明无目标新闻时不伪造 Evidence 并明确降级。正向 News Evidence 被完整报告 Run 消费的真库闭环仍未验收。
- **未完成验收**：尚未将当前 HEAD 部署到目标 NAS，尚未用真实 Provider 执行新的完整股票 Run，也未核对真实 LLM 生成的 Markdown 报告。自动化通过不等于部署和真实数据闭环。


## 2026-12-14 跨模块续修进展

- **当前代码基线**：分支 `repair_all`，HEAD `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859`。当前 SHA 的 WebUI checks、WebUI browser smoke、Integration CI、Required checks 均 completed/success。
- **Researchflow / Report**：真实 MariaDB/Redis L3 集成已验证 `report.research` 无新闻场景：CreateRun 冻结空 News 输入；不伪造 Evidence/Claim；Run 明确降级；报告完成持久化并通过授权读回。该结果只证明“无新闻时正确降级”，不代表正向 News Evidence 已进入完整报告。
- **Run 汇总与诊断**：Run 汇总不再合成 API 未提供的失败详情；各 Stage 的真实状态和 reason codes 保留。终态 Run 的浏览器测试夹具已修正为所有 Stage 都处于终态。
- **WebUI 浏览器验收**：Run Flow 交互、失败/降级/恢复、Stock Research 交互和资料数据质量、Data Center Provider 探测、本地选股筛选/CSV/批量加入自选股、全市场分页生命周期均通过。验收期间修复了股票详情直接发起分析时的交易日异步竞态，以及选股模块缺失的格式化和自选股渲染依赖。
- **LLM**：报告调用为非流式 `Generate`，Server 默认单次超时 60 分钟；Gateway 仓库部署配置为 3600 秒。未发现通用超时 Header 契约，不添加猜测 Header；失败日志已增加安全错误分类。真实 Gateway 请求和部署环境覆盖值仍待验证。
- **未完成验收**：真实 Provider 数据与来源版本 PIT 证据、最新 Server 部署后的真实 Run、LLM Gateway 实际请求和 Markdown 报告价值仍未验收。正向 News Evidence→Report 的合成来源 MariaDB/Redis L3 已通过，但不等于真实 Provider 验收。自动化通过不等于真实部署可用。

## 一、项目整体结论

项目处于跨模块联调收尾阶段，尚未达到可验收、稳定可用状态。

目前已有大量模块代码、接口、自动化测试和局部集成能力；但不能将模块测试通过等同于真实 Run 可用。当前最主要的缺口不是继续增加模块或抽象，而是把现有生产能力接到同一条 Run 链路，并在真实部署中验证。

当前三个最高优先级问题：

1. **Run 完整闭环**：至少一个日线分析 Stage 独立成功，Run 正常终态，报告保存且 WebUI 可读。
2. **Research / LLM 内容闭环**：报告 Projector 已按 Run 关联的 News Evidence 做精确 VersionID、当前授权和 PIT 复核；摘录只在内存中传入，不写入 Research 长期存储。模型输入包含 Evidence 摘录/来源与 PIT 元数据、Quant Payload、Research Claim 和确定性结论。无新闻报告 L3 和正向 News Evidence 合成来源报告 L3 均已通过；真实 Provider 版本时间/PIT 资格和真实 Gateway 验收仍未完成。Tokenizer/精确 Token 预算明确不做；LLM 调用恢复/响应复用暂缓。
3. **正向证据与真实验收**：补齐正向 News Evidence 完整报告 L3，再部署最新代码执行真实 Run；不能把无新闻降级报告测试或 CI 通过当成正向证据闭环。

## 二、整体任务状态

| 主线 | 当前状态 | 说明 |
|---|---|---|
| 1. 个人使用规则与治理简化 | 主要完成 | `AGENTS.md` 已明确个人使用标准；避免企业级权限、审批、兼容和重复文档流程。 |
| 2. 架构与模块职责收敛 | 部分完成 | 已完成多轮 Bootstrap、Port、Adapter、Stage 能力边界调整；仍有 Server 对模板/Stage 组合的部分认知及公开接口收窄工作。 |
| 3. Data 行情数据链路 | 部分完成 | 本地/缓存复用、缺失日线准备、PIT 快照和 Provider 处理已有实现；真实数据缺口补齐、覆盖率和部署后读取仍需 Run 验证。 |
| 4. News 采集与 Evidence | 部分完成 | CNINFO PDF 正文摘录、授权摘要入库和规范 URL 身份已接入；无新闻降级报告及正向合成来源报告 L3 已通过，真实 Provider 正文版本时间和 PIT 资格仍待验证。 |
| 5. Quant 指标与 Risk | 部分完成 | SMA20/Factor/Trend 的独立执行和日线快照复用已有代码及自动化覆盖；Risk 三类事实预准备已补，仍需真实 Run 验证结果和缺失原因。 |
| 6. Research Evidence / Context | 代码已补齐，待验证 | 报告投影阶段按 Run 关联和精确版本再次读取 News 摘录，复核授权/PIT/来源/时间/指纹；内容只作为临时输入，不落 Research 存储。 |
| 7. Researchflow Run / Stage / Worker | 部分完成 | Run 生命周期、独立 Stage、诊断和完整报告 Projector 已生产装配；无新闻报告 L3 已通过，正向 News Evidence 报告、真实部署和故障恢复仍待验证。 |
| 8. LLM 报告生成 | 超时链已核验，真实调用待验证 | 非流式 Generate 使用 60 分钟 Context Deadline；Gateway 仓库配置为 3600 秒；失败日志已补。真实 Gateway 和部署环境覆盖值仍待验证。 |
| 9. 报告持久化与 WebUI 回读 | 部分完成 | 无新闻降级报告已通过 MariaDB/Redis 持久化和授权读回；正向新闻证据报告及部署后 WebUI 真实读取仍待验证。 |
| 10. Notification | 非主链，部分完成 | Outbox Relay/接收能力已有；Fanout/Delivery Worker 与 RecipientDirectory 生产装配未闭环，不应阻断分析报告。 |
| 11. 部署与整体验收 | 当前 HEAD 自动化状态待核实，部署未验收 | 旧基线曾通过 WebUI checks、browser smoke、Integration CI、Required checks；当前 HEAD 48a0f6a 尚不能沿用旧结果。真实 Provider、生产部署、LLM Gateway 和真实 Run 仍需验收。 |

## 三、当前主链任务拆解

### A. 数据准备与 Quant Stage

- Run 创建前按各 Stage 参数准备日线数据，优先复用本地和缓存，只补缺失区间。
- 预准备错误只影响对应 Stage；取消和 Deadline 正常传播。
- 每个 Stage 按自身 PIT、日期范围和 Limit 创建/读取快照；仅完全相同的请求允许复用，不用宽窗口快照冒充窄窗口算法输入。
- SMA20 优先作为第一个真实成功 Stage；随后确认 Factor、Trend。
- Risk 单独准备交易状态、盘口、涨跌停池事实；必要事实缺失必须形成明确 MissingFacts / reject，不伪造事实，也不阻断无关日线 Stage。

**状态：代码有进展，真实 Run 尚未完成验收。**

### B. News 采集与授权读取

- 采集成功入库后，即使可用性证据写入失败，也必须保留真实入库结果和诊断，不能把已写入记录清零。
- 授权依据统一使用 Observation 记录的 Source、Endpoint、Provider 策略身份，以及读取时的当前策略。
- Evidence 读取在事务内锁定当前策略、按当前策略复核用途/内容级别，再读取正文。
- 移除授权快照 DAO、写入/读取入口、Research 授权引用字段及对应表；策略只保存当前定义到 `news_policies`，分页继续使用 `news_evidence_snapshots`。

**状态：授权快照退役后的主体代码迁移已通过当前 CI；无新闻降级报告 L3 已通过。正向 News Evidence 报告 L3 仍未完成。**

### C. Research 与报告生成

- Researchflow Run 应创建本次研究 Context，并绑定 Run 的 `SystemAsOf`。
- Research 消费 News Evidence 时重新执行 PIT 和当前授权校验。
- 将 Quant 结果、可用 News Evidence、正反向证据和限制条件交给报告综合层。
- LLM 只负责解释和文字综合，不得成为行情事实、指标计算、数据质量或 Risk 的权威来源。
- 报告投影必须由生产 Runtime 装配；失败时保留可诊断状态，不能伪造完整报告。

**状态：Run 终态 Projector 已装配；无新闻报告已通过 MariaDB/Redis L3 持久化和授权读回。正向 News Evidence 合成来源报告 L3 已通过；真实 Provider PIT 资格和真实部署仍待验证。**

### D. 报告与 WebUI

- Run 正常结束后持久化完整报告及来源引用。
- Server 查询接口返回持久化结果，不从前端推导或补造结果。
- WebUI 显示真实 Run、Stage、诊断、Risk、报告正文和限制说明。
- 验证刷新页面、重新查询后结果仍一致。

**状态：浏览器 Smoke 已通过；无新闻报告 L3 的持久化/授权读回已通过。真实部署后的正向报告和 WebUI 回读仍未完成。**

## 四、架构与重复逻辑收敛

按实际消费者和故障点定点处理，不再进行无目标的全仓抽象重构。

- AR-01：Quant 日线快照仅对完全相同请求复用，自动化已补，真实 Run 待验证。
- AR-02：Risk 事实采集失败不提前终止其他事实准备；缺失事实进入明确 Risk 结果，代码已调整，真实 Run 待验证。
- AR-03：普通涨跌停池与 Risk 全量事实池共享 Provider 遍历/诊断步骤，同时保留普通查询与全量事实的校验差异；代码已调整，待当前 SHA 验证。
- AR-04：Data→Quant 事实快照 Adapter 仅抽取真正相同的公共步骤，Payload 映射保持显式；代码已调整，待当前 SHA 验证。
- AR-05：Run 预准备按证券合并日期范围并累加正数 Limit，当前未发现值得增加复杂算法的缺陷，保持现状。
- Server/Researchflow/News/Quant 的模块能力和 Bootstrap 边界继续按真实消费者收敛；不为零依赖而复制 DTO 或引入第二套 Registry。

## 五、当前执行顺序

1. **已完成：正向 News Evidence 报告 L3。** TestQuantResearchMariaDBRedisL3 已在 MariaDB/Redis Integration CI 中取得 PASS；正向历史 Feed 子用例验证 News Evidence、Research Claim、News Conclusion 引用进入持久化报告并可授权读回。测试使用合成来源和显式版本绑定假设，不代表真实 Provider 已具备 PIT 资格。
2. **部署前核对**：以当前 repair_all HEAD 为基线，核对 .env、Provider 开关/凭据、数据库重建要求和 Migration 配置；不把历史部署配置当成当前值。
3. **真实行情 Run**：部署后先以 SMA20 为第一目标，核对 Data 日历、日线来源业务时间、历史 PIT、快照授权、Stage 输出和诊断；随后复验 Factor/Trend。采集时间晚于研究截止点不构成拒绝理由，但来源业务时间必须能证明。
4. **真实 Risk Run**：核对交易状态、盘口、涨跌停池的来源时间、完整性、MissingFacts 和 Decision。历史盘口没有可回溯来源时必须保留缺失，不得用实时盘口替代；Risk 结论不得被指标或 LLM 覆盖。
5. **真实 News 证据**：CNINFO 当前 VersionBindingVerified=false，不得把公告披露日或本地 VersionNo=1 当作具体正文版本首次公开证明。只有取得真实来源版本时间证据后，才验收正向真实 News Evidence；合成 L3 不能代替这一项。
6. **真实报告闭环**：验证 LLM Gateway 实际 Generate、RunResult 持久化、Server 授权查询和 WebUI 刷新/重新打开后的报告回读；LLM 只解释确定性结果，不改变 Risk 或 PIT。
7. **可选支线**：Notification Worker/RecipientDirectory 生产投递不阻断分析主链。Quant Risk 能力目前随 DailyBars Provider 一起声明；Risk-only 部署是否需要独立装配，暂列设计候选，不作为当前主链阻塞，先避免无需求扩展。

本轮源码 Review 未发现需要为了通过 CI 而放宽 PIT、Risk 或 News 版本绑定的理由。真实部署和真实 Run 才是当前主要剩余验收。

## 六、验收口径

- 代码已修改：只说明实现变更已提交。
- 自动化测试/CI 通过：只说明对应自动化范围通过。
- 部署成功：只说明服务可启动和基础依赖可用。
- 真实 Run 成功：必须看到实际 Provider 数据、Stage 结果、Risk 结果和 Run 终态。
- 报告验收：必须从持久化查询接口读取，并在 WebUI 展示；不能用测试夹具或前端模拟数据代替。
- 未实际执行的测试、部署、Provider 请求和 Run，一律标记未验证。

## 七、当前基线

- 本次整体进度核对起点：`054d1e53ed388ea316591e5e6121552451fe1018`；随后修复 CI 暴露的 Server 旧测试字段、News 缺失表清单和两个测试断言。
- 本轮 Research Evidence/LLM 输入修复提交：`346ce65c`、`e620a063`、`151dd9b7`、`73da0144`、`f038c36b`、`c4fda8a0`。修复内容仅在报告投影阶段临时传递已授权 News 摘录，不改变 Research Evidence 持久化模型。
- 历史记录：该段记录的代码基线为 `d8699fa5fda987e9e41e513dc9f4d5e88c3f8859`，不代表当前 HEAD；当前状态见本文顶部 2026-12-15 核验结论。
- 真实 Gateway、部署和真实 Run：尚未验收。


## 2026-12-19 Run Finalizer / ResultSummary / 诊断与报告展示 Review

- **代码基线**：分支 `repair_all`，Review 起始 HEAD `fd6716d2163cd016ab7477f0329201c8f8796b57`。
- **Run Finalizer**：正常路径先校验 Run 仍处于可汇总状态，再通过 `AggregateRun` 汇总全部终态 Stage 和 Attempt；ResultSummary 与完整报告分开处理。模板声明 `summary_only` 时不生成完整报告；`complete_report` 投影不可用时保留 ResultSummary、将原本 succeeded 的 Run 降为 partial，并且不写 `result_ref`。报告投影受 Run Deadline 约束，迟到结果不会被保存为完整报告。
- **原子持久化**：MySQL Finalize 在同一事务内锁定 Run、Stage、Attempt，校验 ResultSummary 的 Stage 状态与数据库终态集合一致、Attempt 编号连续且全部终态，再原子写入 ResultSummary、可选 RunResult、Outbox 和 Run 终态。ResultSummary 和 RunResult 不会出现一边成功一边失败的部分提交。
- **Risk Gate**：ResultSummary 单独保留每个硬门禁 Stage 的 RiskDecision。Risk 执行未成功与业务决策 reject/unknown 分开处理；只有满足硬门禁、Risk Stage 成功且 Decision 为 pass、Run 本身 succeeded 时，Actionability 才会是 actionable。指标正向结果不能覆盖 Risk reject/unknown。
- **Stage 诊断引用链**：Storage Domain → Application Read Model → Public DTO → WebUI Run View 保留 Stage `DiagnosticRefs`；Attempt 诊断引用通过独立授权的 Attempt History 接口读取。WebUI 将可解析的结构化诊断展开，将普通引用保留原文，并在 Stage/Attempt 事件节点显示诊断内容。Attempt History 读取失败只显示读取错误，不阻断 Run/Stage 状态刷新。
- **Risk 与报告展示**：完整报告 Projector 只消费成功/降级 Stage 对应的 Quant 结果，并从权威 Quant Risk Envelope 生成风险结论；WebUI 对完整报告执行结构校验，分别展示 Risk 状态、规则原因、证据引用和处理建议。降级领域结果视图不展示 Risk 原始 Payload，避免越过公开 DTO 边界。
- **News Warning 追溯**：Feed 对可用性证据记录/复核失败保留来源级 Warning，同时不抹除已持久化 News ID。Warning reason code 进入 Stage ReasonCodes，再进入 ResultSummary.ReasonCodes；WebUI 完整报告和降级结果视图均展示 Run ResultSummary 的汇总原因，Stage/Attempt 事件也保留各自诊断。因此 Warning 不需要把正式 Feed 主状态错误降级成失败，也不会仅因报告投影器只接收 StageOutcome 而完全丢失。
- **未发现需要修改业务逻辑的缺陷**：上述链路在代码投影、持久化和页面消费者之间有明确映射；本轮没有改动业务代码，也没有为了“诊断统一”新增重复 API 或数据结构。
- **注释检查**：Finalizer、状态汇总、Report Projector 和 Feed 入库边界已有解释关键业务语义的中文注释；本轮未发现需要通过重复注释才能弥补的理解缺口。
- **验证状态**：本轮为源码链路 Review 与进度文档更新；未运行 Go Test/Race/Vet/CI，未进行 NAS 部署或真实 Run 验证。当前结论不等于生产环境验收。

## 2026-12-19 Stage Capability 注释与资源清单语义复核

- **代码基线**：分支 `repair_all`，起始 HEAD `d70de48105fd9f629217f7d6627f54b592462605`。
- **复核范围**：`internal/researchflow/stageport/capabilities.go`，并对照 `resourcepolicy/policy.go`、`stageport/port.go` 与 Bootstrap 的实际消费者。
- **发现并修正注释不准确**：原 `ResourceInventory` 注释笼统描述所有资源清单都允许空 Values；实际只有 Provider 清单允许为空（表示当前没有已装配 Provider），Source/Endpoint 清单为空会被 `ModuleCapabilities.Validate` 拒绝。已修正为按资源类型说明，避免 Go 初学者误读。
- **注释补充**：为 ResourceInventory、ServiceIdentityRequirement、StageCapability、ModuleCapabilities、Validate 和字符串校验辅助函数补充中文说明，解释各结构之间的关系及校验边界。
- **重复校验判断**：`stageport.ValidateSnapshot` 与 `resourcepolicy.ValidateSnapshotInventory` 存在格式规则重复，但前者属于业务模块可依赖的公开 Stage Port 协议校验，后者属于 Researchflow 内部 Registry 的快照校验。当前两处分别处于模块边界两侧；贸然让业务模块依赖内部 Registry 或反向让策略 Registry 依赖模块协议，会改变依赖方向。暂不为消除少量重复而引入公共校验包；后续以测试保持规则一致。
- **其他结论**：`ModuleCapabilities.Validate` 的重复项检查、资源清单引用检查、输出 Registry 覆盖检查各自验证不同关系，不是同一规则的重复实现，保留。
- **验证状态**：本次只修正注释，不改变执行逻辑；未运行测试、CI 或部署。

## 2026-12-19 News / Quant Stage Adapter 复核

- **代码基线**：分支 `repair_all`，起始 HEAD `c32a30acb4fc3aeebcba56edde6eb4116eedffe1`。
- **News Search**：按 Run 冻结的 Provider 白名单执行；被当前配置移除的 Provider 保留原 Code 并生成显式 skipped Outcome，不会被其他 Provider 替代。部分成功映射 degraded；全量可重试失败映射 RetryWait；永久失败或全 Provider skipped 映射 StageFailed。对应模板将 skipped/failed 都传播为 fail，当前没有发现 Run 传播错误。
- **News Feed**：按冻结的 Source/Endpoint 白名单执行。部分结果根据 Retryable 决定 RetryWait 或 degraded；已持久化 News ID 不因后续 Availability Evidence Warning 消失。Search 注释中误写 Feed partial 处理的描述已改为 Search 自身状态规则。
- **Prepare Evidence**：只汇总上游结果，不重新计算新闻事实；failed/skipped 映射 StageFailed。已核对 News 模板对 skipped/failed 的传播规则，修正原先“需另行核验”的过时注释。
- **Quant SMA20 / Factor / Trend**：三者均按同一顺序处理 ResourcePolicy、严格参数解码、Run 身份、超时/取消、授权错误、输入不适用、输出编码和业务结果状态。错误映射结构相似，但每个 Stage 的参数类型、业务错误类型和结果状态字段不同；当前抽成通用框架会增加间接层，暂不重构。
- **Quant Risk**：单独处理三类事实的输入错误、授权错误和规则决策。Pass/Reject 才会形成正式 Risk Output；Unknown 映射执行失败；事实缺失但决策有效时通过 degraded 和结构化诊断保留结果。没有发现 Risk 决策被普通指标覆盖的路径。
- **待确认的能力边界（未修改）**：Quant 当前只有在 Data 提供至少一个 DailyBars Provider 时才声明全部四个 Stage；SMA20/Factor/Trend 确实依赖 DailyBars，但 Risk 使用交易状态、盘口、涨跌停池事实，不直接消费 DailyBars。现有测试还明确要求无 DailyBars Provider 时 Quant 整体不声明能力。这会使“DailyBars 不可用但 Risk 三类事实可用”的场景下 Risk 也不可用。它是当前显式设计约束，不是本轮 Adapter 状态映射错误；建议后续单独决定是否让 Risk 能力独立于 DailyBars。若调整，需要同步能力声明、输出 Registry 和对应测试，不能只删掉 Risk 的 ResourcePolicy 引用。
- **重复实现判断**：News 的错误/状态转换集中在 News Adapter；Quant 各 Stage 保留各自领域错误类型与输出状态映射。当前没有证据表明存在可安全合并且能减少复杂度的重复业务流程。
- **验证状态**：本轮为源码与现有测试审查，并修正两处误导性中文注释；未运行 Go Test/Race/Vet/CI，未做 NAS 部署或真实 Run 验收。

## 2026-12-19 Data → Quant 日线 Snapshot Adapter Review

- **代码基线**：分支 `repair_all`，起始 HEAD `58fcdefc41cd88338b20d6af71e3e99e716a3b3b`。
- **实际调用边界**：Quant 通过 Root Server 的 `quantDataSnapshotAdapter` 调用 Data Module；Adapter 只依赖 Data 创建/授权读取两个窄接口，不访问 Data Repository、Provider 或内部 Service。没有发现第二套 Data → Quant Snapshot 读取实现。
- **创建链路**：Adapter 将 Quant 的 `SystemAsOf` 作为 PIT cutoff 传给 Data，固定使用未复权日线和 Quant 用途；Data Creator 从可信上下文取得调用身份，只读取一次 V2 日线快照，再由同次读取结果构建 Payload/Manifest、持久化并签发授权。创建接口只返回 SnapshotRef 与 AuthorizationRef。
- **PIT 时间语义**：Data Close Series Builder 要求查询 cutoff 与 V2 Snapshot 回显 cutoff 一致；历史版本选择由 Data Reader 按来源业务可用时间完成。FetchedAt、NormalizedAt、RecordedAt、SystemObservedAt 只保留采集/处理/入库/观察审计信息，允许晚于 SystemAsOf，不作为历史业务数据的可用性门槛。
- **读取链路**：Data Authorized Reader 在一致性读取中校验授权主体、资源、用途、到期时间和当前策略；Server Adapter 再验证 Snapshot 内容完整性以及请求 SnapshotRef/PurposeCode。两层职责不同，不是重复授权实现。
- **DTO 映射**：Adapter 显式映射 Manifest 来源、精确 Close、质量状态、覆盖率和审计时间。Close 原始 Decimal Evidence、归一化版本、逐条质量原因及 Warning 不进入 Quant 计算 DTO；这些内容由 Data Builder/快照完整性校验负责，Quant 只消费算法所需字段。当前没有证据表明这些省略会导致 Quant 丢失计算必需事实，不扩展 DTO。
- **快照复用**：Quant 的 Run-scoped Creator 只复用同一 Run 内请求完全相同的快照；证券、日期范围、Limit、SystemAsOf 或 Provider allowlist 不同均重新创建，避免宽窗口输入冒充窄窗口输入。
- **Review 结论**：未发现 PIT 时间被采集时间替代、跨窗口错误复用、未授权读取或可合并的重复 Adapter。补充中文注释解释身份来源、同次读取、PIT cutoff 和审计时间边界；没有修改业务逻辑。
- **验证状态**：本轮为源码与既有测试审查及注释补充；未运行 Go Test/Race/Vet/CI，未进行 NAS 部署或真实 Run 验收。


## 2026-12-19 Data 日线 PIT 版本选择与来源一致性 Review

- **代码基线**：分支 `repair_all`，起始 HEAD `518260d8732842d9b8dbd9e709f2f12741aa4155`。
- **晚采历史数据**：`DailyBarsAsOf` 只按交易日期限制业务区间；Repository 不按 `recorded_at` 截断历史版本，Service 也不以 `FetchedAt`、`NormalizedAt`、`SystemObservedAt` 作为 PIT 准入条件。现有 MariaDB 集成测试明确覆盖 12 月 16 日采集 12 月 11 日日线、排除 12 月 12 日交易日数据，以及采集/归一化/观察时间缺失时仍保留业务历史记录；入库时间仍从数据库单独回读。
- **同来源修订**：`UpsertBars` 按证券、交易日、周期、复权口径和来源追加内容版本；内容指纹忽略采集/归一化/观察/入库时间。同内容重复采集不重复制造版本，内容从 A 变 B 再恢复 A 时会追加新观察版本。Service 对同一来源同一交易日的相同业务内容折叠；业务内容冲突且没有独立业务修订时间证据时排除该日期，不按最后抓取或入库时间猜测版本。
- **跨来源选择**：`coherentStoredSeries` 只选一个来源连续序列，不拼接不同 Provider。先比较最新业务交易日，再比较覆盖数量；两者相同才比较质量分，最终用稳定分组键决胜。质量分不会覆盖同一 Provider 内的业务修订顺序。
- **发现并修复周期混入问题**：原 Repository PIT 查询读取了版本表中的所有 `period`，而 Service 在来源组选择之后才由归一化层丢弃非 `1d` 记录。若同一来源混有其他周期，其他周期记录可能先影响最新交易日/覆盖数量，从而干扰 Provider 选择。现已在当前行情与 PIT 两条 Repository 查询中都限定 `period='1d'`，Service 候选过滤再次限定 `1d`，并将周期加入来源序列分组键；集成测试增加非日线周期记录，分别验证当前与 PIT Repository 都不返回它。
- **复权因子 PIT**：复权因子与公司行动使用来源 `AvailableAt` 判断是否在研究截止前可见；未知可用时间不推导、不补造，历史 PIT 排除该记录。Repository 通过业务可用时间筛选，`RecordedAt` 只作为审计信息。复权重建还要求因子与原始日线证券、Provider 和 SourceVersion 一致，不跨来源套用。
- **Review 结论**：日线迟采规则、同来源冲突处理和跨 Provider 不拼接边界与当前研究规则一致。本轮发现并修复了非日线周期可能干扰日线来源选择的问题；未改变 PIT 时间语义，也未引入新的通用抽象。
- **验证状态**：已补充 MariaDB 集成测试断言；本轮未运行 Go Test/Race/Vet/CI，也未执行 MariaDB 集成测试、NAS 部署或真实 Run 验收。


## 2026-12-19 整体状态核验与 L3 待办校正

- **当前分支 HEAD**：c38d60186b4a0029951657ceaaf2bdd3b32dbb6a；当前功能代码基线为 750cffdebf5aa713be068da4ed25085572eb0785，之后的提交只更新文档。分支始终为 repair_all。
- **Required Checks**：当前 HEAD 的 Run 50463253886，success。
- **Go Test Suite**：当前 HEAD 的 Run 50463253844，success；Research、Researchflow、Market Data、根模块、MariaDB/Redis 集成、Race/Vet 和 Docker/Compose jobs 均通过。
- **Integration CI**：代码测试提交 750cffdebf5aa713be068da4ed25085572eb0785 的 Run 50458918501，success。后续到当前 HEAD 的提交只改文档，没有改变代码或测试。
- **正向 News Evidence 报告 L3 已完成**：Integration CI 日志明确显示 TestQuantResearchMariaDBRedisL3、无新闻完整报告子用例和“正向历史 Feed News Evidence 完整报告生成与授权读回”子用例均 PASS；正向子用例持久化了 NewsID、EvidenceRef、ClaimRef 和 NewsConclusionRef。此前“正向 L3 待补”的主控条目已过期，现已从待办移除。
- **L3 证据边界**：正向用例使用合成历史新闻、测试专用可用时间审核和 VersionBindingVerified=true 假设；只证明 Research/Researchflow/Report 的下游链路，不证明 CNINFO 或其他真实 Provider 的具体内容版本满足 PIT。
- **Research 严格 PIT**：缺少来源 available_at 时拒绝历史 Evidence；允许事后采集但要求来源时间证明不晚于研究截止点；SystemObservedAt 仅作审计。当前 HEAD 的 Go Test Suite 与 Integration CI 已覆盖本轮修复。
- **News G4/G5 跨 Run 边界**：跨 Run 相同内容会产生新 Observation、不会创建新 Version，不能把旧 Version 绑定到新 Observation；对应边界测试已通过。当前不升级 Feed Stage 失败语义，也不增加泛化重试状态机。
- **仍未验收**：目标 NAS 部署、真实 Provider 业务时间/版本语义、真实历史行情与 Risk 事实、真实正向 News Evidence、真实 LLM Gateway 和部署后 WebUI 持久化回读。
- **新增设计观察（非当前阻塞）**：Quant Bootstrap 目前只有在 Data 声明至少一个 DailyBars Provider 时才发布全部四个 Stage；Risk Stage 本身不读取 DailyBars，却被同一 Provider ResourcePolicy 和装配条件绑定。若将来需要“没有 DailyBars Provider、但 Risk 事实 Provider 可用”的独立场景，再单独拆分能力声明与模板前置条件；当前报告主链本身需要日线能力，不为此扩大本轮改造。