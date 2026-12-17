# Tushare 三大报表多版本采集与持久化实施计划

- 日期：2026-12-17
- 分支：`repair_all`
- 规划基线：`8a1567a77a61642dfa48fb72e0f1df93fef212fd`
- 当前 CI：Go Test Suite、Integration CI、Required Checks 均 completed/success（对应 HEAD 的 Run：`50044281985`、`50044282068`、`50044282053`）。
- 目标：为历史财务研究保留 Tushare 利润表、资产负债表、现金流量表的来源多版本记录，并按来源披露日期执行 PIT 过滤。

## 一、实施边界

1. 仅在现有 Data / MarketData 模块实现，不增加独立财务服务，不改动 Quant、Research、Researchflow 的职责。
2. 保留现有六个财务指标分区的 Provider 链路；Tushare 三大报表作为独立的财务报表能力采集，再并入现有 Fundamentals 快照，不能用报表数据覆盖或冒充六个指标分区。
3. 优先复用 `FundamentalsSnapshot`、`market_data_fundamental_versions`、`SaveFundamentals`、`ListFundamentalsAsOf`。现有版本表的 `metadata` JSON 已保存完整快照；若新增的版本载荷能在该结构中完整表达，就不另建重复表，也不增加无必要 Migration。
4. Tushare 默认保持关闭。启用仍要求用户自己的 Token 和接口权限；不因代码完成而默认启用 Provider。
5. 不兼容旧数据结构；若最终必须改变快照 Schema，按项目既定规则部署前清空数据库重建。

## 二、官方接口语义核验

使用三个单股历史接口：
- `income`：利润表，官方文档：<https://tushare.pro/document/2?doc_id=33>
- `balancesheet`：资产负债表，官方文档：<https://tushare.pro/document/2?doc_id=36>
- `cashflow`：现金流量表，官方文档：<https://tushare.pro/document/2?doc_id=44>

已核验的接口约束：
- 三个接口的历史数据权限均要求至少 2000 积分。
- 单股接口以 `ts_code` 查询；`period` 表示报告期，`start_date/end_date` 表示公告日期范围，不可混淆。
- 返回字段包含 `ann_date`、`f_ann_date`、`end_date`、`report_type`；其中 `f_ann_date` 是实际公告日期，`ann_date` 是公告日期。
- 报表类型文档列出 1–12，包含合并、单季、调整、调整前以及母公司口径。接口默认类型为 1；只请求默认值无法覆盖全部报表类型。
- Tushare 文档没有承诺返回结果等于源端全部不可变历史修订，也没有提供统一的源端版本 ID。因此系统只能忠实保存接口实际返回的每条记录及其来源字段，不能宣称覆盖 Tushare 未提供的所有历史修订。

## 三、目标数据结构

每条报表记录至少保留：
- 报表类别：`income_statement` / `balance_sheet` / `cash_flow_statement`
- 证券代码、报告期 `end_date`
- `report_type`、`comp_type`、`end_type`
- `ann_date`、`f_ann_date`
- 完整原始字段集合（保留 JSON 原值，不把未知单位转换成虚构的标准单位）
- 可重复计算的记录身份键和内容指纹
- 本地 `FetchedAt`、`SystemObservedAt`、数据库 `RecordedAt` 审计时间
- 质量状态和原因

版本身份必须区分报表类别、报告期、报表类型、公司类型及来源公告日期；内容指纹用于发现同一来源记录内容变化。不能用本地入库时间给源端版本排序，也不能将本地首次观察序号称为 Tushare 原始版本号。

## 四、PIT 规则

1. 以 `f_ann_date` 作为优先的实际公告日期；缺失时可保留 `ann_date` 并明确标记降级原因，不得伪造具体时刻。
2. 日期精度的披露记录，只能在研究截止点为北京时间当日 23:59:59 时纳入同日披露；盘中截止无法证明同日具体公开时刻，必须排除。
3. `FetchedAt`、`SystemObservedAt`、`RecordedAt` 只作采集/入库审计，不得充当业务可用时间。
4. 截止点之后公开的版本不得进入历史研究；晚采集但来源披露日期不晚于截止点的记录可以进入。
5. 同一来源、同一版本身份和来源时间出现不同内容指纹时，标记歧义，不按本地入库顺序挑选。
6. 不因 Tushare 提供了 `ann_date` 就假定它能证明该内容版本的精确首次公开时刻；只按文档支持的日期精度处理。

## 五、实施阶段

### TFS-01：Provider 能力与数据契约
- 增加独立的三大报表 Provider 能力，复用现有 Tushare HTTPDoer、限流、响应体上限和错误处理。
- 对每个报表接口遍历官方文档列出的 report_type 1–12，按证券和报告期请求；严格校验证券、报告期、报表类型、字段结构和日期。
- 保留接口返回的所有原始字段；同一批次出现身份重复但内容冲突时失败，不吞掉冲突。
- 补齐 HTTP fixture 测试：字段顺序变化、空结果、错误码、缺字段、错误证券、错误报告期、日期缺失、重复身份冲突、取消请求。

### TFS-02：快照合并与持久化
- 将三类报表的多条记录加入现有 Fundamentals 快照模型。
- 保持六个标准指标分区原有来源和含义，不用 Tushare 报表值替代它们。
- 复用现有 append-only Fundamentals 版本记录；内容指纹覆盖完整报表原始字段和来源版本元数据，排除本地采集/入库时间。
- 重复抓取相同内容不制造新版本；报表内容或来源版本字段变化时追加记录。
- 如果模型实际容量或现有 JSON 版本读取不能满足完整多版本保留，再基于消费者证据决定是否增加 Migration；不得预先复制建设一张近似版本表。

### TFS-03：历史 PIT 读取
- 在 `FundamentalsAsOf` 中逐条筛选三大报表版本，而不是只按整个 Snapshot 的最新时间筛选。
- 合并不同本地快照中曾经观察到的历史来源版本，避免后续接口响应缺少旧行时把已持久化的旧版本丢掉。
- 同日日期精度只在 EOD cutoff 下准入；冲突版本失败关闭。
- 保持原有 BaoStock `source_revision_time_unknown` 规则，不能通过 Tushare 的另一条报表记录掩盖 BaoStock 指标分区的未知修订时间。

### TFS-04：验证与真实源端验收
- 单元测试覆盖三接口、12 种 report_type、版本身份、内容变化和 PIT 边界。
- MariaDB 集成测试覆盖追加保存、相同内容幂等、多个公告版本并存、重启后读取、历史截止点选择和同时间冲突。
- 完整修改完成后统一执行 Go Test、Race、Vet、Integration CI、Required Checks；不要在中途频繁触发全套 CI。
- 使用真实 Token 单独验证权限、返回字段、report_type 覆盖和限流；无 Token 或权限不足时只能标记未完成，不用 fixture 代替真实验收。

## 六、完成标准

- 三个接口的原始记录按 report_type 和公告日期保留，字段可追溯。
- 同一报告期能持久化多个不同来源记录/内容版本，重复内容不会无意义膨胀。
- PIT 可在 2026-12-11 23:59:59 +08:00 选择当时已公开的记录；12 月 12 日及之后公开的版本被排除。
- 12 月 16 日采集但 12 月 11 日或之前已公开的历史记录可被纳入，采集/入库时间仍完整保留。
- BaoStock 未知修订时间的六个指标分区仍按原规则排除，不允许被 Tushare 报表记录“洗白”。
- 自动化通过与真实 Tushare 权限/数据验收分别记录。

## 七、当前风险与未确认事项

- Tushare 官方文档提供 report_type 语义和日期字段，但未承诺提供源端不可变版本 ID；本项目会保留可见的来源记录，不声称拥有供应商未提供的完整修订历史。
- `f_ann_date` / `ann_date` 只有日期精度，不提供具体披露时刻；盘中 PIT 必须保持不可用。
- 每个证券、报告期需遍历多个 report_type，调用量显著高于只取默认类型 1；真实权限、接口限流和返回覆盖需使用用户 Token 验证。
- 当前尚未接入真实 Tushare 三大报表接口；本文件是实施计划，不代表代码或真实数据验收已经完成。
