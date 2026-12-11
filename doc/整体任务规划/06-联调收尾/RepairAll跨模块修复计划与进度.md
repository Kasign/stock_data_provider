# RepairAll 项目整体任务进度

- 仓库：`Kasign/stock_data_provider`
- 分支：`repair_all`
- 用途：个人 A 股研究工具，按根目录 `AGENTS.md` 执行。
- 本文是当前项目整体进度入口；模块细节以各模块当前状态文档为补充。
- 当前目标不是完成单个模块重构，而是打通真实分析闭环：WebUI 发起 Run → Server 调度 → Data/News 数据准备 → Quant 分析与 Risk → Research 上下文 → Researchflow 报告编排 → LLM 解释 → 报告持久化 → WebUI 回读。

## 一、项目整体结论

项目处于跨模块联调收尾阶段，尚未达到可验收、稳定可用状态。

目前已有大量模块代码、接口、自动化测试和局部集成能力；但不能将模块测试通过等同于真实 Run 可用。当前最主要的缺口不是继续增加模块或抽象，而是把现有生产能力接到同一条 Run 链路，并在真实部署中验证。

当前三个最高优先级问题：

1. **Run 完整闭环**：至少一个日线分析 Stage 独立成功，Run 正常终态，报告保存且 WebUI 可读。
2. **Research / LLM 内容闭环**：Report Projector 已在 Run 终态生产路径创建并读取 Research Context，且已调用 LLM Generate；但 Research Evidence 正文摘录未进入 Research 存储/模型输入，当前 LLM 输入主要只有资源引用 ID。还需补齐授权内容、Quant Payload、Research Claim 和确定性结论的输入组装，并处理调用幂等/恢复。
3. **当前代码收尾与真实验收**：News 授权快照退役的上下游清理及 CI 修复完成后，部署最新代码做真实 Run，而不是继续用旧 CI 或单测代替验收。

## 二、整体任务状态

| 主线 | 当前状态 | 说明 |
|---|---|---|
| 1. 个人使用规则与治理简化 | 主要完成 | `AGENTS.md` 已明确个人使用标准；避免企业级权限、审批、兼容和重复文档流程。 |
| 2. 架构与模块职责收敛 | 部分完成 | 已完成多轮 Bootstrap、Port、Adapter、Stage 能力边界调整；仍有 Server 对模板/Stage 组合的部分认知及公开接口收窄工作。 |
| 3. Data 行情数据链路 | 部分完成 | 本地/缓存复用、缺失日线准备、PIT 快照和 Provider 处理已有实现；真实数据缺口补齐、覆盖率和部署后读取仍需 Run 验证。 |
| 4. News 采集与 Evidence | 整改中 | 可用性证据失败不再清空已入库新闻；授权快照正在退役，最新 CI 曾暴露旧测试字段和表清单残留，已开始修复。 |
| 5. Quant 指标与 Risk | 部分完成 | SMA20/Factor/Trend 的独立执行和日线快照复用已有代码及自动化覆盖；Risk 三类事实预准备已补，仍需真实 Run 验证结果和缺失原因。 |
| 6. Research Evidence / Context | 部分完成 | Report Projector 已创建并读取 Run 绑定 Context，News Evidence 也经 Run 关联和当前授权读取；但 News ContentExcerpt 在导入 Research 时被丢弃，内容未完整进入报告输入。 |
| 7. Researchflow Run / Stage / Worker | 部分完成 | Run 生命周期、独立 Stage、诊断和完整报告 Projector 已生产装配；仍需验证恢复/重试幂等、内容输入和真实 Worker 故障场景。 |
| 8. LLM 报告生成 | 部分接通 | Projector 已调用 `Provider.Generate`，Run Ref/SystemAsOf/Deadline 已绑定；但当前输入主要是 Context/Evidence/Quant ID，缺少实际研究内容，真实 Gateway 和调用恢复幂等未验收。 |
| 9. 报告持久化与 WebUI 回读 | 部分完成 | DTO、投影和页面展示已有实现；必须通过真实 Run 验证报告落库、查询 API 和页面读取一致。 |
| 10. Notification | 非主链，部分完成 | Outbox Relay/接收能力已有；Fanout/Delivery Worker 与 RecipientDirectory 生产装配未闭环，不应阻断分析报告。 |
| 11. 部署与整体验收 | 未完成 | 最新代码的 Test/Race/Vet/CI 需统一通过；MariaDB、Redis、真实 Provider、部署和 WebUI E2E 需分别验收。 |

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
- 授权依据统一使用 Observation 记录的 Source、Endpoint、Provider 策略版本。
- Evidence 读取在事务内锁定当前策略、核对 Observation 策略版本并复核用途/内容级别，再读取正文。
- 移除授权快照 DAO、写入/读取入口、Research 授权引用字段及对应表；保留策略版本表和分页用 `news_evidence_snapshots`。

**状态：主体代码已迁移，最新 CI 暴露的残留测试/Schema 检查正在修复；不能标记完成。**

### C. Research 与报告生成

- Researchflow Run 应创建本次研究 Context，并绑定 Run 的 `SystemAsOf`。
- Research 消费 News Evidence 时重新执行 PIT 和当前授权校验。
- 将 Quant 结果、可用 News Evidence、正反向证据和限制条件交给报告综合层。
- LLM 只负责解释和文字综合，不得成为行情事实、指标计算、数据质量或 Risk 的权威来源。
- 报告投影必须由生产 Runtime 装配；失败时保留可诊断状态，不能伪造完整报告。

**状态：Run 终态 Projector 已装配并创建/读取 Context；内容摘录和模型输入仍未闭环。**

### D. 报告与 WebUI

- Run 正常结束后持久化完整报告及来源引用。
- Server 查询接口返回持久化结果，不从前端推导或补造结果。
- WebUI 显示真实 Run、Stage、诊断、Risk、报告正文和限制说明。
- 验证刷新页面、重新查询后结果仍一致。

**状态：有自动化和页面能力，真实部署 E2E 未完成。**

## 四、架构与重复逻辑收敛

按实际消费者和故障点定点处理，不再进行无目标的全仓抽象重构。

- AR-01：Quant 日线快照仅对完全相同请求复用，自动化已补，真实 Run 待验证。
- AR-02：Risk 事实采集失败不提前终止其他事实准备；缺失事实进入明确 Risk 结果，代码已调整，真实 Run 待验证。
- AR-03：普通涨跌停池与 Risk 全量事实池共享 Provider 遍历/诊断步骤，同时保留普通查询与全量事实的校验差异；代码已调整，待当前 SHA 验证。
- AR-04：Data→Quant 事实快照 Adapter 仅抽取真正相同的公共步骤，Payload 映射保持显式；代码已调整，待当前 SHA 验证。
- AR-05：Run 预准备按证券合并日期范围并累加正数 Limit，当前未发现值得增加复杂算法的缺陷，保持现状。
- Server/Researchflow/News/Quant 的模块能力和 Bootstrap 边界继续按真实消费者收敛；不为零依赖而复制 DTO 或引入第二套 Registry。

## 五、当前执行顺序

1. 收尾 News 授权快照退役：清理剩余生产代码/测试/Schema/文档引用，确认当前 CI 全绿；不得恢复已退役快照机制。
2. 完成已同意的架构收敛剩余项：AUDIT-002 公开 API/alias 的实际消费者核验、Server 组合根对领域 Stage 细节的认知收敛、Notification Envelope 单一契约归属；只处理有源码证据的重复/越界项，不做全仓形式化扫描。
3. 以 SMA20 为第一目标执行真实 Run，检查本地/缓存/缺失区间补齐、PIT、Stage 输出、诊断和独立失败隔离；随后复验 Factor/Trend。
4. 验证 Risk 三类事实读取、MissingFacts 和 Decision；不得绕过 Risk 必要事实和风险门槛。
5. 补齐 Research Evidence 内容流：News 已授权 ContentExcerpt 在报告综合阶段安全传递，绑定内容级别、PIT、来源和限制；避免无必要地将全文重复存入 Research。
6. 完善 LLM 报告输入，包含已授权 Evidence 内容、Quant Payload、Research Claim 和确定性 Report Conclusion；接入现有 Tokenizer/预算能力，并处理 Finalizer 重试时的调用身份/响应复用。
7. 真实 Gateway 验证后，完成报告持久化、Server 查询和 WebUI 回读；刷新/重查仍能读取同一 RunResult。
8. 完成旧 Analysis 数据库对象清理、部署冒烟和浏览器无旧 API 请求验收。
9. Notification Worker/RecipientDirectory 生产投递作为独立可选支线，不能阻断分析主链。

## 六、验收口径

- 代码已修改：只说明实现变更已提交。
- 自动化测试/CI 通过：只说明对应自动化范围通过。
- 部署成功：只说明服务可启动和基础依赖可用。
- 真实 Run 成功：必须看到实际 Provider 数据、Stage 结果、Risk 结果和 Run 终态。
- 报告验收：必须从持久化查询接口读取，并在 WebUI 展示；不能用测试夹具或前端模拟数据代替。
- 未实际执行的测试、部署、Provider 请求和 Run，一律标记未验证。

## 七、当前基线

- 本次整体进度核对起点：`054d1e53ed388ea316591e5e6121552451fe1018`；随后修复 CI 暴露的 Server 旧测试字段、News 缺失表清单和两个测试断言。
- 本主控与 LLM、Research 当前状态文档已按 `37914aa694c7dd8e0934f48aa63759458695ccff` 源码复核结果纠正：Projector/Context/Generate 已接入，但模型输入内容不足。
- 当前主控修订后仍需继续更新精确 HEAD；最新自动化工作流是否通过以对应 SHA 的 Actions 结果为准。
- 真实 Gateway、部署和真实 Run：尚未验收。
