# LLM → Researchflow 消费者依赖

更新时间：2026-11-30  
代码核验基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`

## 1. 依赖方向

项目总规划规定 Researchflow 是跨模块流程编排与结果综合层，LLM 是模型协议适配层。允许 Researchflow 通过 LLM 公开 Provider Port 调用模型；LLM 不得 import Researchflow、Research 或 Quant。

## 2. LLM 提供的调用契约

- `llm.Provider.Generate(ctx, ModelRequest)`：单次非流式模型调用。
- `llm.Provider.Stream(ctx, ModelRequest, callback)`：单次 Responses SSE 调用，回调同步执行形成背压。
- `ModelRequest`：由调用方提供 request/correlation ID、purpose、模型、受控输入、输出 token 上限、可选 Schema/Tool definitions、deadline 和 system_as_of。
- `ModelResponse`：返回模型输出、状态、Usage、模型/响应标识、调用耗时和安全错误。
- `ModelToolCall`：只表示模型提出的工具调用意图，不代表已授权或已执行。

## 3. Researchflow 必须负责

1. 将 Run/Stage 上下文映射为 LLM 自有 ModelRequest；不得把 Research/Quant Domain 类型泄漏到 LLM。
2. 决定调用时机、调用预算、总 Deadline、模型选择和业务重试。
3. 对模型返回的结构化结果执行业务 Schema、Evidence 引用、数值来源和质量校验。
4. 对 Tool Call 使用自身 Tool Registry、白名单、权限、参数校验、预算和执行机制；禁止直接执行未经授权的模型输出。
5. 保存必要调用元数据并关联 Run/Stage/Attempt；默认不持久化完整敏感 Prompt/Response。
6. 对取消、超时、部分流输出和 incomplete 状态制定流程层结果策略。

## 4. LLM 不负责

- Run/Stage/Attempt、DAG、模板、恢复和业务状态机。
- 工具注册、工具授权、工具执行、调用预算和业务重试。
- Research Evidence/Context/Event/Hypothesis 领域语义。
- Quant 指标、概率、收益和硬风险门禁。
- 将模型输出直接升级为事实或风险结论。

## 5. 当前接入证据

项目总规划和 LLM/Researchflow 公开边界明确；当前代码树尚未发现 Researchflow 对 `llm.Provider` 的实际 `Generate` 调用接线。Server 已完成 Provider 配置校验、Secret 注入、固定 DestinationPolicy、ResponsesAdapter 构造并将其保存到 Researchflow Execution Composition。Server 任务 SRV-010 仍未关闭，剩余条件是 Researchflow 真实 ModelRequest/Generate 消费者、Run 上下文/Deadline/取消传播及真实 Gateway 验收，不再是 Provider Adapter 构造。因此当前状态是接口和 Server Provider 组合已具备、运行时消费者接入待完成；不能把静态契约核对描述成端到端模型调用已通过。



## 7. 当前生产消费者的正确归属（2026-12-03 复核）

当前 News/Quant 已注册 Stage 都是确定性采集或计算，不应为 LLM 接线而给这些 Stage 增加无业务必要的 Provider 依赖。LLM 的既定业务用途是完整研究报告中的非权威解释。

调用归属：
- Server：创建受控 Provider/BoundDoer，并通过 Researchflow Bootstrap 注入；不编写 Prompt、不拼装研究事实、不决定模型结果如何影响业务。
- Researchflow：报告综合应用能力拥有 ModelRequest 构造、Prompt、模型/预算策略、Run.SystemAsOf/Deadline/Correlation 绑定、Generate 调用、响应校验和 RunResult 投影。
- Research/Quant：分别提供已完成当前授权复核的 Context/Evidence/Claim/Result DTO；不向 LLM 暴露 Repository 或内部领域实现。
- LLM：只执行 Provider 协议适配，返回响应/Usage/模型身份，不决定事实、Limitations、风险状态或行动性。

当前 `RunFinalizer` 的 `RunResultProjector` 是报告投影入口，但 Bootstrap `NewRuntime` 仍传 nil；且远程 Generate 不得在无持久化幂等/恢复设计的情况下直接塞入可重复 Finalize 调用。必须先实现可恢复的模型调用记录（至少绑定 Run/Attempt/Request ID、请求配置摘要、模型身份、响应身份、Usage 与状态），再由报告 Projector 复用已完成响应并生成 RunResult。

## 6. 验收标准

- PASS：真实 Researchflow Stage 调用 Provider，Run/Stage/Attempt 与 Request/Correlation ID 可关联；工具授权和业务校验仍由 Researchflow 控制。
- DEGRADED：模型能力部分可用，流程明确标记 incomplete/degraded 并禁止依赖缺失能力的阶段。
- FAIL：LLM 反向依赖业务模块、LLM 执行工具、绕过预算/权限，或未经校验把模型输出作为事实。
- NOT_COMPARABLE：仅有接口编译、Mock Provider 或单元测试，未完成 Server 生产装配与真实模型调用。
