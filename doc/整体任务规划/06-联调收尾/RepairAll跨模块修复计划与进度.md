# RepairAll 当前主控

- 仓库：`Kasign/stock_data_provider`
- 工作分支：`repair_all`
- 用途：个人 A 股研究工具。按根目录 `AGENTS.md` 的个人使用标准执行。
- 代码基线：`d23c550b756a425dd890ac8374e90c4704986baa`（本轮文档整理前已知的最新代码提交；后续文档提交不改变代码）。
- 本文只维护当前真实分析闭环的阻塞和下一步，不重复记录模块历史、Owner 矩阵或每次 CI 结果。

## 当前目标

让真实 Run 至少完成一个日线分析 Stage，并能正常结束、保存结果、由 WebUI 读取。可选 News 或非关键 Stage 缺失不能拖垮无关分析；Risk 必要事实缺失必须明确诊断，不能绕过 Risk 门槛。

## 当前进度

### 已有代码修复，等待真实环境确认

1. **Run Finalization 对可选 News 缺失降级**
   - News PIT 不可见时跳过对应 News Evidence，保留其他可见证据，并在报告中记录降级原因。
   - News 授权快照缺失时也跳过对应 News Evidence，避免整个 Run 卡在 Finalization。
   - 其他授权、关联完整性和基础设施错误仍按原规则返回错误。
   - 这只保证报告可降级生成，不代表缺失授权快照的新闻已经能被 Research 正常引用。

2. **Availability Evidence 输入校验**
   - 允许新闻没有原生 SourceItemID，只要 Observation 与 Qualified Candidate 的绑定一致。
   - 保留 News/Version/Observation/Source/Policy 等实际关联检查。
   - 校验失败会保留具体原因，便于从诊断定位。
   - 尚未通过部署后的真实 Run 确认原始 warning 已消失。

3. **Risk Run 前事实准备**
   - 盘口和涨跌停池准备已接入 Run 创建前流程，避免事实观测时间晚于 Run 的 SystemAsOf。
   - 单类事实准备失败不阻断其他事实准备和无关 Stage。
   - 仍需真实部署确认 Risk 能否读取这些事实并形成预期结果。

### 当前明确未闭环

1. **News Evidence 生产读取仍受授权快照硬依赖影响**
   - 生产采集链没有接入对应授权快照写入端，但 Evidence Reader 仍要求读取授权快照。
   - 当前 Finalization 已能降级跳过，不等于 News 已可正常引用。
   - 下一步应沿 News 采集入库 → Evidence Reader → Research Importer → Researchflow Association 检查真实消费者，删除没有实际用途的重复授权快照依赖；不新增复杂 writer 来补齐形式化流程。

2. **真实 Run 复验**
   - 部署当前代码后，确认 Run 能结束并生成可读取结果。
   - 检查 News Evidence 降级原因是否符合预期。
   - 检查 Availability warning 是否消失；若仍存在，依据新增的具体子错误修复。
   - 确认至少一个日线 Stage 独立成功，非关键 Stage 失败不影响无关 Stage。
   - 确认 Risk 缺失事实有清晰原因，且不影响无关分析。

3. **模块过度设计审查**
   - 按 Platform、Server、Data、News、Quant、Research、Researchflow、LLM、Notification、WebUI 逐项审查。
   - 每项只给出“保留、简化、删除”结论和源码依据。
   - 没有实际问题的模块不改；不开展全仓大规模重构。
   - 优先检查当前真实 Run 的阻断链路。

## 当前执行顺序

1. 清理与 `AGENTS.md` 冲突的 GOV-005 和联调文档治理规则；删除重复维护的当前状态。
2. 沿 News Evidence 生产链简化授权快照硬依赖，保持必要的数据关联和 PIT 正确性。
3. 在目标环境复验 Availability、News Evidence、Run Finalization 和日线 Stage。
4. 以模块为单位继续审查过度设计；只实施能证明有实际收益的简化。
5. 整组代码修改完成后统一执行相关 Test、Race、Vet、CI，再部署做真实 Run 验证。

## 验收口径

- 代码存在、自动化测试通过、CI 通过、部署成功、真实 Run 成功是不同事实，分别记录。
- 旧 SHA 的 CI 结果只作历史参考，不代表当前代码通过。
- 不为完成文档流程而增加 Owner、审批、重复状态、重复验收表或新抽象。
- 不通过清库、吞错或降低真实数据/Risk 门槛掩盖代码问题。
