# Tushare 三大报表多版本采集与持久化实施计划

- 日期：2026-12-17
- 分支：`repair_all`
- 规划基线：`8a1567a77a61642dfa48fb72e0f1df93fef212fd`
- 当前 CI：Go Test Suite、Integration CI、Required Checks 在该基线均 completed/success（Run：`50044281985`、`50044282068`、`50044282053`）。
- 目标：保留 Tushare 利润表、资产负债表、现金流量表的多种报表类型和本地观察到的内容版本，按来源公告日期执行历史 PIT。

## 一、实施边界

1. 只在现有 Data / MarketData 模块实现，不增加独立财务服务。
2. 保留现有六个财务指标分区的 Provider 链路；三大报表作为独立 `FundamentalStatementsProvider` 能力接入，并合并到已选 Fundamentals 快照，不覆盖或冒充六个指标分区。
3. 复用 `FundamentalsSnapshot`、`market_data_fundamental_versions`、`SaveFundamentals`、`ListFundamentalsAsOf`。扩展字段可由现有 `metadata` JSON 表达，因此当前不增加重复版本表或 Migration。
4. Tushare 仍由现有 Provider 开关控制，不默认启用。真实接入需要用户自己的 Token 和相应接口权限。
5. 不兼容旧数据结构；如果后续证实必须改表结构，按项目规则在部署前清空数据库重建。

## 二、官方接口语义

- 利润表 `income`：<https://tushare.pro/document/2?doc_id=33>
- 资产负债表 `balancesheet`：<https://tushare.pro/document/2?doc_id=36>
- 现金流量表 `cashflow`：<https://tushare.pro/document/2?doc_id=44>

官方文档说明：
- 三个单股历史接口权限均要求至少 2000 积分。
- `ts_code` 指定证券，`period` 指报告期；`start_date/end_date` 是公告日期范围，不能当作报告期参数。
- 返回 `ann_date`（公告日期）、`f_ann_date`（实际公告日期）、`end_date`、`report_type`，以及公司/报告期类型字段。
- `report_type` 文档列出 1–12；默认类型为 1。只取默认类型不能覆盖所有报表类型。
- 官方文档没有承诺提供统一不可变版本 ID，也没有保证接口保留每一次历史修订。因此系统只能保留实际返回和本地观察到的内容版本，不能声称拥有供应商未提供的全部修订历史。
- `fina_indicator` 只有 `ann_date/end_date`，没有 `report_type/f_ann_date` 的具体版本绑定；其有数据分区继续标记 `source_revision_time_unknown`，保留诊断但不进入严格历史 PIT。

## 三、版本数据结构

每条来源记录保留：
- 报表类别：`income_statement` / `balance_sheet` / `cash_flow_statement`
- 报告期、`report_type`、`comp_type`、`end_type`
- `ann_date`、`f_ann_date`，以及 PIT 使用的 `publication_date`
- 当前适配器请求字段集合的原始 JSON 值及已映射指标。它不是 Tushare 全量字段目录；未请求字段不宣称已采集。
- 本地复合身份键 `VersionKey` 和内容指纹 `ContentHash`。二者不是 Tushare 原始版本 ID。
- 分区来源 `Source/SourceVersion`，可独立于快照主来源，避免将 Tushare 报表错误归属给 BaoStock 指标快照。
- 分区级 `FetchedAt/SystemObservedAt`，以及数据库行级 `RecordedAt`。这些本地时间只作审计，不参与 PIT 准入或来源内容指纹。
- `FetchedAt`、`SystemObservedAt`、`RecordedAt` 仅作为本地采集/观察/入库审计信息。

## 四、PIT 规则

1. 优先使用 `f_ann_date`；缺失时可用 `ann_date`，但必须保留降级原因；两个日期均缺失的版本不可用于 PIT。
2. 日期精度记录只在北京时间当日 23:59:59 的收盘后截止点纳入同日披露；盘中截止无法证明同日具体公开时刻，必须排除。
3. `FetchedAt`、`SystemObservedAt`、`RecordedAt` 不得替代来源业务时间。
4. 晚采集但来源披露日期不晚于截止点的真实历史记录可以使用；截止点后披露的版本不得进入历史研究。
5. 同一来源身份出现不同内容指纹时，不按本地入库顺序挑选；对应报表类别 PIT 失败关闭。
6. BaoStock `pubDate` 的未知修订时间门禁保持不变，不能被 Tushare 的另一报表分区掩盖。

## 五、实施阶段

### TFS-01：多版本 Provider 采集
- 复用现有 Tushare HTTPDoer、限流、响应体上限和错误处理。
- 三个报表接口分别遍历 report_type 1–12。
- 校验证券代码、报告期、报表类型、字段结构和日期；保留所有实际返回的版本行。
- 同身份同内容去重；同身份异内容保留并标记冲突，不能静默覆盖。
- 测试字段顺序变化、空结果、错误码、缺字段、错误证券/报告期、日期缺失、重复身份冲突和请求取消。

### TFS-02：模型和持久化
- 将三类报表的多条记录加入现有 Fundamentals 快照模型。
- 六个标准指标分区保持原有来源和含义。
- 复用现有 append-only Fundamentals 版本表；内容指纹排除本地采集/入库时间。
- 相同内容不制造重复版本；不同内容形成新的本地快照记录。
- 不另建功能重叠的财务版本表。

### TFS-03：历史 PIT 读取
- 逐条筛选三大报表来源版本，不按整个 Snapshot 的最新时间统一裁切。
- 按分区的有效来源和来源版本合并 append-only 本地快照中曾经观察到的历史版本，防止后续接口响应不再返回旧行时丢失已保存证据。
- 版本内容指纹排除分区级采集/观察时间；相同内容不会因为重复采集而制造新的内容修订。
- 日期精度只在 EOD cutoff 下准入；同一来源身份冲突时失败关闭。
- 保持 BaoStock 未知修订时间的原有失败关闭规则。

### TFS-04：自动化和真实源端验收
- 单元测试覆盖三接口、12 种 report_type、身份键、内容变化和 PIT 边界。
- MariaDB 集成测试覆盖追加保存、幂等、多个版本并存、重启读取、历史截止选择和冲突。
- 全部修改完成后统一执行 Go Test、Race、Vet、Integration CI、Required Checks。
- 使用真实 Token 核验权限、实际返回类型、字段、限流和历史覆盖；fixture 不能替代真实验收。

## 六、完成标准

- 三个接口的多种 report_type 均按来源身份保留，字段和内容指纹可追溯。
- 同一报告期可以持久化多个来源记录/内容版本；重复内容不无意义膨胀。
- 2026-12-11 23:59:59 +08:00 的历史研究只纳入该时点已公开的版本。
- 12 月 16 日采集但 12 月 11 日或之前已公开的历史记录可以纳入，采集和入库时间仍完整保留。
- 12 月 12 日及以后公开的版本排除。
- BaoStock 未知修订时间的指标分区仍排除。
- CI 通过、Provider fixture 通过、真实 Tushare 源端验收分别记录，不混为一谈。

## 七、当前执行进度（2026-12-18）

### 自动化状态

- **已验证代码基线**：`repair_all`，提交 `bfa09671344fd5db3f5c96bb47be560584f87078`。
- **Required Checks**：Run `50211019394` completed/success。
- **Go Test Suite**：Run `50211019457` completed/success，包含根模块与 Market Data 的 Go Test、Race、Vet。
- **Quant module validation**：Run `50211019473` completed/success，包含 Quant 单元测试、MariaDB、不可变结果用例、Manifest Fuzz、Race、Vet。
- **Integration CI**：Run `50211019412` completed/success，包含 Data/Quant/News/Research/Researchflow MariaDB/Redis 集成、L3、WebUI 检查与构建、Compose 校验和 Docker 镜像构建。
- 上述结果证明自动化代码路径通过，不代表真实 Tushare Token/权限/响应语义已验收。

### 已完成代码与自动化验收

- `FundamentalSection` 增加 `Versions`，保存 report_type、comp_type、end_type、ann_date、f_ann_date、publication_date、复合身份键、内容指纹、请求字段原始 JSON 和映射指标。
- Tushare 三个报表接口均遍历 report_type 1–12；原有季度默认类型仍作为主展示类型，其余类型作为独立版本记录。
- `f_ann_date` 优先作为实际公告日期；缺失时回退 `ann_date` 并降级；两者均缺失的行保留为未知版本但不能用于 PIT。
- 同一来源身份的重复相同内容去重；同一身份出现不同内容时保留冲突内容，PIT 不按本地时间猜测。
- 复用现有 `market_data_fundamental_versions.metadata` JSON 持久化，没有新增重复版本表或 Migration；相同内容不制造无意义新修订。
- 新增独立 `FundamentalStatementsProvider` 接口；Server/MarketData Bootstrap 注册启用的报表 Provider。
- `DataService.Fundamentals` 在选出六类指标基础快照后，把 Tushare 三大报表版本并入对应分区；每个报表分区保留自己的 `Source/SourceVersion`，不改变快照主来源。
- `FundamentalsAsOf` 按分区来源/来源版本合并 append-only 已保存报表版本，再按公告日期和 cutoff 过滤；同日日期精度仅在北京时间 23:59:59 收盘后 cutoff 准入。
- 已有 Provider 多版本测试、历史 PIT 选择测试、跨快照版本合并/冲突测试、MariaDB 持久化与历史回读集成测试；本轮完整 Go/Quant/Integration CI 全部通过。
- DailyBars PIT 的 Quant 授权 Payload 升级为 1.4.0；`ProviderTime` 是必须的来源业务可用时间，`FetchedAt`、`NormalizedAt`、`RecordedAt`、`SystemObservedAt` 是可选审计字段。字段从 Data App DTO 经 Server Adapter 传入 Quant，不再丢失入库时间。
- Quant PIT 校验按每条 bar 的 `ProviderTime <= SystemAsOf` 判断；本地审计字段即使晚于 cutoff 或缺失，也不拒绝来源时间已证明的历史数据。相应测试夹具已升级到 1.4.0 并补充 ProviderTime。
- Final Report 已复核：失败/排除的 Quant Stage 结果不会被当作权威结果；终态缺失输出明确记录 unavailable；Risk 必须存在且非 pass 时不具备 actionable；LLM 失败/未配置只标记解释状态，不覆盖确定性结论。完整报告不可用时 Finalizer 将 Run 降级为 partial、阻断 actionability 并不写入 result_ref。

### 尚未完成的真实源端验收

- 尚未使用真实 Tushare Token 验证三个接口的实际返回、权限、限流和数据完整性。
- 每个股票/报告期需要对三个接口分别请求 report_type 1–12，约 36 次报表请求（另有指标接口请求）；需要确认个人账号权限和调用成本可接受。
- 重点核验 report_type=4、9 等比较报表类型按 `period` 查询时的实际 `end_date` 语义。Fixture 证明代码处理路径，不证明 Tushare 真实响应符合预期。
- `RawFields` 只保留适配器显式请求字段，不代表 Tushare 全量接口字段。
- Tushare 文档未保证返回所有不可变历史修订；本地只能保存实际观察到的不同内容，不能声称恢复供应商未提供的完整修订历史。

### 下一步

1. 在部署环境配置真实 Tushare Token，并确认三个报表接口权限；验证 report_type 1–12 的真实响应、字段、单位、报告期和 4/9 比较报表语义。
2. 真实响应核验通过后，再决定是否需要修正字段映射或请求策略；不得用 fixture 代替源端验收。
3. 用户下次部署前清空数据库后部署已通过 CI 的代码，确认 Migration 和 Data/News/Researchflow 装配。
4. 按 `2026-12-11 23:59:59 +08:00` 执行历史 Run：12 月 12 日及以后公开的信息排除；12 月 16 日采集但 12 月 11 日或之前已公开的真实数据可用；系统审计时间只保留，不作为业务有效性门槛。
5. 逐项验收 Tushare 财务版本、DailyBars、News Evidence、Research、Quant/Risk、Finalizer、Report 持久化和 WebUI 授权回读。

