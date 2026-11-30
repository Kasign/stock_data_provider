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

## 验收边界

- 单测/Fixture 只证明协议适配机制。
- Server 装配只证明依赖注入，不代表模型已被真实调用。
- 没有真实 Gateway 响应时保持 NOT_RUN/NOT_COMPARABLE，不用 Mock 冒充生产能力。

## 证据入口

- [LLM 当前状态](../../llm/当前任务状态和进度.md)
- [Gateway 协议盘点](../../llm/说明/01-Gateway协议盘点.md)
- [LLM 生产装配依赖](../../llm/依赖/02-Server生产装配依赖.md)
