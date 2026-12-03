# LLM 模块卡点

- 最后核验：2026-11-30
- 代码基线：`2b578d04a08aa5ec887ba0fdc45a4520ef02c1d5`
- 模块当前状态：[LLM 当前任务状态](../../llm/当前任务状态和进度.md)
- 模块任务范围：[LLM 模块总规划](../../llm/模块总任务规划和进度.md)

## 已形成的能力

LLM 已具备 Provider Port、Responses JSON/SSE Adapter、Schema 校验、Usage/错误归一化、取消/超时和受控传输适配。Server 已完成配置校验、Secret 注入、固定 DestinationPolicy、ResponsesAdapter 构造并保存到 Researchflow Execution Composition；但 Researchflow 尚无真实 ModelRequest/Generate 调用点。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 真实 LLM Provider 未形成完整 Researchflow 生产消费者 | LLM / Server / Researchflow | Researchflow Run Stage 实际调用 Server 已装配的 Provider，并记录 Run/Stage/Attempt 关联响应 |
| P1 | Gateway/模型版本、凭据和 Capability Evidence 尚需真实核验 | LLM / 部署 | 目标 Gateway 版本、模型 ID、有效凭据和可复核响应齐备 |
| P2 | Generate、Structured Output、SSE、Usage、取消、超时、429/5xx/认证错误需真实验收 | LLM / Researchflow | 真实请求覆盖成功、降级、失败和中断路径 |
| P2 | 模型/请求配置/Usage/响应来源需绑定 Run/Stage 证据 | LLM / Researchflow | 真实调用元数据可追溯，不记录不必要敏感 Prompt/Response |



## 2026-12-03：调用归属纠偏与实际断点

LLM 不应作为通用依赖注入所有 Stage。当前生产 News/Quant Stage 均为确定性流程；完整研究报告中的 LLM Explanation 才是实际业务消费者，且只能是 non-authoritative。

实际代码断点：
1. `resultvalidation.ComposeResult` 已接收并校验 `llm.ModelResponse`，但没有调用 Provider。
2. `application.RunFinalizer` 有 `RunResultProjector` Port；`researchflow/bootstrap.NewRuntime` 当前传入 nil。
3. Server 创建的 Provider/Model/Capability State 保存在 composition 内，未进入报告综合消费者。
4. Research Context 当前授权读取/PIT 绑定、真实 Tokenizer、Research/Quant 授权读取、模型调用状态持久化与恢复均未完成。

执行顺序：先完成 Research Context/数据 Facade 与模型调用可恢复记录契约；再由 Researchflow 报告综合能力实现并注入 Projector；Server 只注入 Provider；最后执行真实 Gateway/模型验收。不要新增通用 LLM Stage，不要让模型改变事实、Limitations 或风险门禁。

由于 Finalizer 可重试，不能在无持久化响应状态的情况下直接把 Generate 塞入 Finalize；必须证明已完成响应可复用，避免重复计费与响应漂移。

## 验收边界

- 单测/Fixture 只证明协议适配机制。
- Server 装配只证明依赖注入，不代表模型已被真实调用。
- 没有真实 Gateway 响应时保持 NOT_RUN/NOT_COMPARABLE，不用 Mock 冒充生产能力。

## 证据入口

- [LLM 当前状态](../../llm/当前任务状态和进度.md)
- [Gateway 协议盘点](../../llm/说明/01-Gateway协议盘点.md)
- [LLM 生产装配依赖](../../llm/依赖/02-Server生产装配依赖.md)
