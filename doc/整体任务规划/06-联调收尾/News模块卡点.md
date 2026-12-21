# News 模块卡点

- 最后核验：2026-12-21
- 核验分支：`repair_all`
- 核验 HEAD：`4e7df52bcc13a399b0e7ec1df65d83a5867eb254`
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
- Search 成功入库时，News Application 精确返回 Observation/Version；但当前 Run 参数只冻结 NewsID，没有冻结这次入库对应的 VersionID/ObservationID。报告导入会按 NewsID + SystemAsOf 解析唯一 PIT 可见版本，并将解析后的 VersionID 写入 Research Evidence，后续授权读取会核对该版本。该行为不能替代“Run 精确绑定本次 Search 入库版本”，此项仍未完成。
- HEAD `4e7df52bcc13a399b0e7ec1df65d83a5867eb254` 的 Go Test Suite 与 Required checks 已通过。
- 同一 HEAD 的 Integration CI 失败：工作流中的逐用例校验仍使用旧的 `available_at` 子测试名；不是当前测试代码失败。修正门禁名称并补齐门禁结果汇总后重跑。
- 当前尚未完成最新 HEAD 的完整 Integration CI。

## 仍需完成的收尾

| 优先级 | 项目 | 完成条件 |
|---|---|---|
| P1 | Integration CI 门禁修复 | 使用当前 PublishedAt 子测试名称；所有 continue-on-error 的关键集成步骤都纳入最终汇总，不能漏报 |
| P1 | Search 精确版本绑定 | 将 Search 入库返回的 ObservationID/VersionID 与 NewsID 一起冻结到 Run 证据关联，并在报告导入时使用该 VersionID；补充版本变化/重试回归测试 |
| P1 | 真实部署与历史 Run | 在目标环境执行真实 Feed/Search、Research Context/Claim、报告持久化与授权回读 |
| P2 | 文档与 Schema 最终扫尾 | 确认当前有效文档、Schema、Golden 不再描述 News AvailableAt 规则 |

## 模块职责边界

- News 负责新闻采集、规范化、去重、版本/Observation 保存、正式证据读取和来源级诊断。
- News 不负责新闻与股票的关联关系；Run 准备阶段按研究目标筛选结果。
- Search 和 Feed 不建立两套新闻体系；Search 候选必须经过同一 News Application 入库流程，才能成为正式 News 记录。
- News 不独立暴露 HTTP API；Server 负责 Researchflow Run 与 News Evidence 的跨模块编排，最终读取委托 News Application 的授权/PIT 用例。

## 本轮验证边界

- CI 通过仅证明自动化覆盖范围，不代表真实 Provider 的发布时间质量、NAS 部署或真实 Run 已通过。
- 合成测试数据只验证代码链路，不得写成真实来源验收结论。
