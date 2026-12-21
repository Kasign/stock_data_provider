# News / Research / Researchflow 新闻候选准入与 Run 输入准备收敛方案

- 状态：代码修改与跨模块 Review 已完成；自动化验收和真实部署验收待完成
- 最近代码基线：`cda363500d57f1601eeb8c0c95bb408e1fb9fd05`
- 已完成：Research 候选准入 Application、News Search/Feed DTO 与 Search 正式入库入口、Researchflow Run 输入准备器、Server 依赖装配。
- 已删除：News Bootstrap 原 Run 输入准备器及其旧测试；News 不再承担证券关联和 Run NewsID 冻结。
- 已完成：CreateRun 在输入准备前冻结 SystemAsOf，并将同一值传给准备器；Feed/Search 截止统一为 `min(TradeDateEnd, SystemAsOf)`。
- 已完成：Feed 候选改走 News 正式 Evidence Reader，当前授权不通过的候选不会进入 Run；摘要权限不足时只退回元数据。
- 已补充：Research 准入、Feed 授权、Search 超窗、Provider 部分失败、历史 SystemAsOf 和幂等重放相关回归测试。
- Review 未发现需要增加第二套新闻处理链或新建通用规则引擎的问题；修复了 Feed 候选读取绕过 News 当前授权的问题。
- CI：`16963b2f` 的 Required checks 因两个 gofmt 字段对齐失败，已在 `cda3635` 修正；cda3635 尚无新 Actions 运行。该 HEAD 的 Go Test Suite/Integration 不能作为最终通过结论。
- 未执行：本地 gofmt、go test、race、vet；不能将其记录为通过。NAS 真实 Provider/Run/报告回读未验收。
- 分支：`repair_all`
- 制定基线：`69647c2f8f7fb17615736f3f14198b950d70eeec`
- 目标：统一 Feed/Search 新闻进入 Run 的正式证据链，恢复 Research 对证券关联的准入职责，并将 Run 输入准备迁回 Researchflow。

## 1. 原始问题（本轮已解决）

制定本方案时，上一轮修复已经删除 News 根据目标证券代码/名称推断 Search 候选关联的逻辑，避免 News 越权；但当时的过渡实现仍由 News 的 `ResearchflowCapabilities.PrepareCreateRunParameters` 负责完整 Run 输入准备，并且 Search 候选只要发布时间落入窗口就会被正式入库。

这会产生两个问题：

1. Research 尚未执行关联准入，无关 Search 新闻可能被写入正式 News 数据。
2. News 同时承担参数解析、证券目标解析、历史窗口、Feed 关联、Search 编排、NewsID 合并和 Run 参数冻结，超出 News 职责。

本次调整不是建立第二套新闻体系，而是把现有能力放回正确模块，并让 Feed/Search 通过同一 Research 准入用例。

## 2. 模块职责

### News

News 是新闻事实、来源身份、内容版本和授权读取的唯一权威模块。

负责：
- Feed 与 Search Provider 的候选获取和规范化。
- 提供不暴露 News Domain 类型的候选查询 DTO。
- Feed 已正式入库新闻的候选元数据读取；必须复用 News 正式 Evidence Reader 复核当前策略，摘要只在当前策略允许时提供，元数据权限不足的候选不得进入 Run。
- Search 通过 Research 准入后执行正式入库。
- 正式入库返回本次写入对应的准确 News 身份，不按 NewsID、指纹或“最新版本”猜测。
- 保留逐 Provider 搜索结果、失败原因、耗时、观察时间和逐 Provider 入库诊断。

不负责：
- 判断新闻是否与 Run 目标证券相关。
- 解析 Researchflow Run 参数或计算研究时间窗口。
- 合并和冻结 Run 的 NewsID。
- 根据股票名称/代码为新闻写入 SubjectRefs。

### Research

Research 负责新闻候选是否允许作为目标证券研究输入的业务判断。

负责：
- 提供单一候选准入 Application 用例，供 Feed/Search 共用。
- 根据候选来源、目标证券、显式 SubjectRefs、Search 查询范围和新闻标题/摘要判断关联。
- 使用候选的 `PublishedAt` 校验研究时间窗口。
- 返回明确的接受/拒绝结果和稳定原因码。

不负责：
- 获取 Feed/Search 候选、调用 Provider 或正式入库。
- 访问 News Repository/数据库。
- 解析 Researchflow 模板参数或创建 Run。
- 依赖 Researchflow。

### Researchflow

Researchflow 负责 Run 创建前的输入准备与编排。

负责：
- 从 `report.research` 参数解析目标证券和 TradeDate。
- 沿用当前研究窗口：TradeDate 当天及此前 3 个自然日，时区为 Asia/Shanghai。
- 请求 News 获取 Feed/Search 候选。
- 调用 Research 的统一候选准入用例。
- 只将准入通过的 Search 候选交给 News 正式入库。
- 合并 Feed 已存在的 NewsID 与 Search 正式入库返回的 NewsID，去重后冻结到 Prepare Evidence 参数。
- 保留逐 Provider 搜索/入库 Outcome、部分失败状态和诊断。
- 使用单一 CreateRunInputPreparer 契约传入冻结的 SystemAsOf 和幂等键，不创建第二套 Run 输入准备入口。

不负责：
- 实现证券关联规则、新闻 PIT 规则或 News 入库逻辑。
- 根据 NewsID 推断 Observation/Version 身份。

### Server

Server 仅作为组合根：
- 装配 News 候选查询/搜索/入库能力。
- 装配 Research 候选准入用例。
- 创建 Researchflow Run 输入准备器并注入 CreateRun。
- 不复制上述模块的业务逻辑。

## 3. 候选 DTO 与接口边界

跨模块只传递各自公开的 Application/Bootstrap DTO，不传递 News Domain Candidate、Repository 或内部 Adapter。

News 对 Researchflow 提供候选 DTO，至少包含：
- 来源类型：Feed 或 Search。
- 新闻发布时间 `PublishedAt`。
- 标题、摘要。
- 来源引用。
- 显式 `SubjectRefs`（原始来源没有提供时保持空，不伪造）。
- Feed 候选的既有 NewsID；Search 候选尚未入库时不提供 NewsID。
- Search 候选保留由本次 Researchflow 查询产生的目标证券查询上下文，不能仅靠 Provider 返回的 SubjectRefs 判断。

News 候选 DTO 不增加 `AvailableAt`、`EffectiveAt`、`DiscoveredAt` 等时间字段。新闻业务时间只有 `PublishedAt`；采集/观察时间仅用于诊断。

Research 对外提供自己的候选准入 DTO，不引用 News Domain 类型。准入输入至少包含：
- 候选来源类型。
- 目标证券代码。
- 候选的 `PublishedAt`、标题、摘要和显式 `SubjectRefs`。
- Search 查询范围上下文（仅 Search 候选有值）。
准入输出包含是否接受及稳定原因码。不要引入评分、置信度等级、证据等级或通用规则引擎。

Researchflow 负责将 News DTO 映射为 Research DTO。Research 不依赖 News Bootstrap，也不依赖 Researchflow。

## 4. 证券关联准入规则

所有候选先执行统一的发布时间窗口检查，再执行来源关联规则。缺少或非法 `PublishedAt` 必须拒绝，不能使用抓取时间、观察时间或入库时间补值。

### Search

- 查询由 Researchflow 根据目标证券构造；查询目标上下文由调用方保留，不能依赖 Provider 是否回填 SubjectRefs。
- 没有 `SubjectRefs` 不等于无关；目标证券限定查询本身可以作为关联依据。
- 如果候选明确提供了 `SubjectRefs`，且其中没有目标证券，则视为显式冲突并拒绝。
- 有目标证券引用且发布时间在窗口内则接受。
- 目标证券查询范围不匹配、发布时间缺失或超窗则拒绝。

### Feed

- Feed 是通用来源，不能仅凭发布时间在窗口内就接受。
- 有明确目标证券 `SubjectRefs` 时可以接受；显式指向其他证券时拒绝。
- 没有 `SubjectRefs` 时，只能使用 Research 已有且可解释的证券代码文本匹配规则判断；不得把当前公司名称带入历史研究匹配，避免名称变更造成历史信息穿越。
- 无法确认关联时拒绝进入本次 Run，但不删除、不篡改 News 已经正式保存的 Feed 记录。

拒绝只表示该候选不进入当前 Run，不代表删除新闻或认定新闻本身无效。

## 5. 时间与身份规则

- News 唯一业务时间为 `PublishedAt`。它按本项目规则同时作为新闻有效时间和可获取时间。
- Run 历史窗口仍沿用现有 TradeDate 前 3 天至 TradeDate 当天（Asia/Shanghai）。
- 历史 PIT 同时受 Run `SystemAsOf` 和 TradeDate 对应的 `PublishedAtTo` 限制，实际截止取两者较早值。
- 缺少/非法 `PublishedAt` 的候选不进入历史 Run；禁止使用 `FetchedAt`、`ObservedAt`、`StoredAt` 回退。
- Run 创建前只冻结 Feed/Search 合并去重后的 NewsID。
- Search 正式入库必须使用 News 返回的本次准确入库身份；不能根据 NewsID 或指纹反查“最新版本”。
- 报告阶段由 News 按 Run 的 PIT 条件解析可见版本，Research 保存实际 VersionID；后续授权回读继续使用同一 VersionID。
- 幂等重放必须沿用 CreateRun 原有幂等行为，不重新采集/入库、不覆盖已冻结的参数。

## 6. 目标执行流程

1. CreateRun 先完成幂等检查，并统一冻结本次 Run 的 SystemAsOf。
2. Researchflow 输入准备器解析 `report.research` 的目标证券和 TradeDate，沿用既有 3 日新闻窗口；新闻准入截止取 `min(TradeDateEnd, SystemAsOf)`。
3. Researchflow 请求 News 获取 Feed 候选元数据和 Search 候选。
4. Researchflow 将两类候选映射为 Research DTO，调用同一个 Research 准入用例。
5. Feed：只把准入通过的既有 NewsID 加入 Run 候选集合；不重复入库。
6. Search：只把准入通过的候选交给 News 正式入库；保留准确入库结果及 Provider 诊断。
7. Researchflow 合并去重 NewsID，将 Prepare Evidence 参数注入 Run 参数。
8. CreateRun 持久化参数快照；后续 Stage 只消费冻结的 NewsID，不重新搜索或补采。
9. 报告阶段沿用现有 News 授权读取、PIT 版本选择和 Research Evidence 导入链路。

## 7. 诊断与失败处理

- 单个 Provider 失败不能丢弃其他 Provider 的成功候选。
- Search 部分失败时保留成功 Provider 的候选和逐项失败诊断。
- Research 拒绝候选应有稳定原因码和计数；不得将“无关联候选”误报为 Provider 故障。
- Research 准入失败的 Search 候选不得正式入库。
- News 入库失败必须保留逐 Provider 入库失败原因；已成功入库的其他候选仍可进入 Run。
- Feed 查询失败与 Search 失败分别诊断；可选新闻缺失按现有降级语义处理，不阻断无关 Quant Stage。
- 继续复用当前 `PreparedEvidenceParameters` 的状态、Outcome 和诊断字段；不增加重复的诊断体系。

## 8. 代码迁移范围

- 从 `internal/news/bootstrap` 移除 Run 输入准备器及其证券目标解析、研究窗口计算、Feed 关联筛选和 NewsID 合并职责。
- News Bootstrap 保留 Feed/Search Stage 能力、候选获取能力和 Search 正式入库能力。
- 在 `internal/research/application` 与 `internal/research/bootstrap` 增加最小公开候选准入用例及 DTO；Research 内部实现规则。
- 在 `internal/researchflow` 的 Bootstrap/Application 组合层实现 Run 输入准备器，通过唯一 CreateRun 输入准备接口接收 SystemAsOf 和幂等键。
- Server 组合根将 News 能力、Research 准入用例装配给 Researchflow 输入准备器；不再将 `NewsCapabilities` 直接作为 CreateRunInputPreparer。
- 同步删除/迁移旧 News preparer 测试，补充跨模块真实调用链测试。

## 9. 必须覆盖的回归场景

1. Search 无 SubjectRefs、查询目标为当前证券、发布时间合格：接受并可正式入库。
2. Search 显式 SubjectRefs 指向其他证券：拒绝，且不得正式入库。
3. Search PublishedAt 缺失/非法/超窗：拒绝，且不得正式入库。
4. Feed 发布时间合格但没有关联依据：拒绝进入 Run。
5. Feed 明确关联目标证券且发布时间合格：接受既有 NewsID。
6. Feed 显式关联其他证券：拒绝进入 Run。
7. Feed/Search 两种来源通过同一个 Research 准入入口。
8. 多 Provider 部分失败：成功候选保留，失败诊断完整。
9. Search 准入后入库成功：Run 使用 News 返回的准确 NewsID。
10. Search 入库部分失败：成功项保留，失败项有逐 Provider 原因。
11. CreateRun 幂等重放：不重复执行采集/入库，不改变原冻结参数。
12. Run 报告导入和回读：继续使用既有 PublishedAt PIT、准确 VersionID 和当前授权校验。

## 10. 验收边界

本任务完成表示代码职责和 Run 输入证据链收敛，不代表真实 Provider 的新闻来源真实性或 NAS 部署已验收。完成后统一执行相关 Go Test、Race、Vet、Integration CI；随后再进行真实 Provider、真实 Run 和部署验证。未实际执行的检查必须明确标记未执行。
