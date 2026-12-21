# News 模块卡点

- 最后核验：2026-12-21
- 核验分支：`repair_all`
- 核验 HEAD：`973cab8943180accca39c11d930f8d2f974c71a7`
- 模块当前状态：[News 当前任务状态](../../news/当前任务状态和进度.md)
- 模块任务范围：[News 模块总规划](../../news/模块总任务规划和进度.md)

## 当前规则：发布时间是唯一新闻业务时间

1. News 只使用 `PublishedAt` 作为业务时间。
2. 按本项目业务约定，新闻发布时间 = 有效时间 = 可获取时间；历史 Run 以 `PublishedAt <= SystemAsOf` 做 PIT。
3. `FetchedAt`、`ObservedAt`、`StoredAt` 只用于采集、观察和存储诊断，不参与历史业务准入。
4. Feed 与 Search 走统一的正式入库和证据读取流程；Search 结果成功入库后与 Feed NewsID 合并去重，进入 Run 的 Prepare Evidence 参数。
5. 发布时间缺失或解析失败时，保留质量诊断，不允许用抓取时间补值，也不进入历史正式证据。
6. 这是项目对来源发布时间的采信规则，不代表独立证明源端首次公开时间或内容版本不可变性；不再为此建立额外的 Availability Evidence、Decision 或资格审核体系。

## 当前代码与自动化状态

- News Repository/Migration、Feed Stage、Researchflow News Evidence 读取及 Search 入库代码已迁移到 PublishedAt 语义。
- Search 成功入库时，News Application 返回精确 Observation/Version；Run 只冻结合并去重后的 NewsID。报告导入时由 News 按 PublishedAt + SystemAsOf 选择唯一 PIT 可见版本，Research Evidence 保存该 VersionID；后续报告读取按同一 VersionID 回到 News，News 根据版本记录定位关联 Observation 并复核授权。ObservationID 不需要在 Research 中重复保存，也不需要再次冻结到 Run 参数。
- 当前 HEAD `973cab89` 的 Required checks 已通过；Go Test Suite 在父提交 `93b98d74` 通过，Integration CI 在代码修复提交 `0b4facd1` 通过。HEAD `973cab89` 只改文档，没有新的 Integration CI 运行。

## 仍需完成的收尾

| 优先级 | 项目 | 完成条件 |
|---|---|---|
| 已完成 | Integration CI 门禁修复 | PublishedAt 测试名称已更新，关键集成步骤已纳入最终汇总；对应 Integration CI 通过 |
| 已完成 | News / Research 证据链 Review | 已确认 Run 只冻结 NewsID、Research Evidence 保存实际 VersionID、后续读取复用该版本；不增加重复的 Run 级版本绑定 |
| P1 | 真实部署与历史 Run | 在目标环境执行真实 Feed/Search、Research Context/Claim、报告持久化与授权回读 |
| P2 | 文档与 Schema 最终扫尾 | 继续检查当前有效文档、Schema、Golden 是否残留已废弃的 News AvailableAt 规则 |

## 模块职责边界

- News 负责新闻采集、规范化、去重、版本/Observation 保存、正式证据读取和来源级诊断。
- News 不负责新闻与股票的关联关系；Run 准备阶段按研究目标筛选结果。
- Search 和 Feed 不建立两套新闻体系；Search 候选必须经过同一 News Application 入库流程，才能成为正式 News 记录。
- News 不独立暴露 HTTP API；Server 负责 Researchflow Run 与 News Evidence 的跨模块编排，最终读取委托 News Application 的授权/PIT 用例。

## 本轮验证边界

- CI 通过仅证明自动化覆盖范围，不代表真实 Provider 的发布时间质量、NAS 部署或真实 Run 已通过。
- 合成测试数据只验证代码链路，不得写成真实来源验收结论。
