# RepairAll 当前主控

- 仓库：`Kasign/stock_data_provider`
- 工作分支：`repair_all`
- 用途：个人 A 股研究工具。按根目录 `AGENTS.md` 的个人使用标准执行。
- 最近已知业务代码基线：`d23c550b756a425dd890ac8374e90c4704986baa`；本轮后续提交均为文档整理，没有改变业务代码。
- 本文只维护当前真实分析闭环的阻塞和下一步，不重复记录模块历史、Owner 矩阵或每次 CI 结果。

## 当前目标

让真实 Run 至少完成一个日线分析 Stage，并能正常结束、保存结果、由 WebUI 读取。可选 News 或非关键 Stage 缺失不能拖垮无关分析；Risk 必要事实缺失必须明确诊断，不能绕过 Risk 门槛。

## 已完成的治理整理

1. 重写根目录 `AGENTS.md`：已按个人使用规模明确规则。
2. 联调收尾文档：README 已移除强制阅读顺序和重复状态同步要求；主控已收缩为当前阻塞和真实 Run 目标。
3. GOV-005：
   - 删除过期的《GOV-005分支PR与集成治理方案》，其中 `feat/*`、`integration`、PR、Owner 和聚合 CI 规则不再适用。
   - 将《GOV-005模块独立开发与集成治理规范》改为模块职责与协作约定，保留有用的职责边界，移除强制目录门禁、L1/L2/L3 状态、形式化验收和多文档同步要求。
4. 文档治理规范已简化，不再要求为每个问题建立 Owner、状态编号或独立验收文件。

## 模块审查进度

### Platform

<text>结论：以保留为主，认证和治理流程有待按真实消费者简化。</text>

- 保留 Fault/Request ID、Config/Secret、受控 HTTP/TCP 出站、DB/Redis 基础能力、Diagnostics、时间基础能力，以及 WebUI 必需的登录、Session 和基础 CSRF 保护。
- 简化：逐条核对 Bearer 身份、Service Scope 和安全审计是否有真实消费者；不建设动态凭据平台或企业级审计流程。
- 删除/不建设：无消费者的 Metrics 平台、通用业务队列、万能 Repository 和预留插件体系。
- 目前没有确认 Platform 公共原语直接阻断真实分析的问题，暂不改 Platform 业务代码。

### 其他模块

尚未完成源码级审查。按真实 Run 阻塞优先，后续逐个模块审查，不为完成表格而强行改造。

## 当前真实分析问题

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
   - 不新增复杂 writer 补齐形式化流程。需要先确认当前授权绑定、策略读取和原子内容读取的实际职责，再用更简单的当前来源策略完成 News Evidence 读取。

2. **真实 Run 复验**
   - 部署当前代码后，确认 Run 能结束并生成可读取结果。
   - 检查 News Evidence 降级原因是否符合预期。
   - 检查 Availability warning 是否消失；若仍存在，依据新增的具体子错误修复。
   - 确认至少一个日线 Stage 独立成功，非关键 Stage 失败不影响无关 Stage。
   - 确认 Risk 缺失事实有清晰原因，且不影响无关分析。

## 下一步执行顺序

1. 完成 News Evidence 授权快照硬依赖的调用链审查，确认可安全删除/简化的部分，再改代码和测试。
2. 复验 News、Availability、Run Finalization 和日线 Stage。
3. 按模块审查 Server、Data、Quant、Research、Researchflow、LLM、Notification、WebUI；每项只给“保留、简化、删除”结论和源码依据。
4. 优先处理阻断真实分析的问题，其他模块按需逐步简化。
5. 整组代码修改完成后统一执行相关 Test、Race、Vet、CI，再部署做真实 Run 验证。

## 验收口径

- 代码修改、相关测试通过、CI 通过、部署成功、真实 Run 成功是不同事实，分别记录。
- 旧 SHA 的 CI 结果只作历史参考，不代表当前代码通过。
- 不为完成文档流程而增加 Owner、审批、重复状态、重复验收表或新抽象。
- 不通过清库、吞错或降低真实数据/Risk 门槛掩盖代码问题。
