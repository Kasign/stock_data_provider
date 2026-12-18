# LLM → Server 生产装配依赖

## 1. 职责分工

LLM 提供 `Provider`、`ResponsesAdapter`、`ProviderConfig`、`CapabilityState` 和窄传输接口。Server 是组合根，负责将这些能力装配成可运行 Provider。

## 2. Server 必须提供

1. 真实 Gateway 的部署版本、实际模型 ID 和逐项能力验证结果。
2. 与 Provider/Model/Gateway 版本绑定的 CapabilityState：`verified_at`、`valid_until`、`verification_method`、`evidence_ref` 和能力状态。
3. 解析 `api_key_secret_ref` 并注入 `platform/config.Secret`；不得混用 Web Session、Admin Key、上游 Provider Key。
4. 通过共享 Platform HTTP Client 创建固定 Gateway DestinationPolicy/BoundDoer；HTTPS、Host/Port、禁止重定向、禁止传输层自动重试。
5. 将 BoundDoer 的 OpenStream 返回值薄包装为 LLM HTTPStreamResponse，保留原始错误和 Body 所有权。
6. 构造 ResponsesAdapter 并注入 Researchflow 消费入口。
7. 生命周期关闭时，先停止并等待 LLM 消费者，再关闭共享 Platform Client。

## 3. 当前代码与接入状态

- `internal/server/config/llm.go` 的 `LoadLLM` 已负责读取并严格校验 Provider/Capability JSON、SecretRef、能力证据和固定 DestinationPolicy；未配置时不合成默认 Provider。
- `internal/server/llmtransport/transport.go` 已提供 Platform BoundDoer 到 LLM HTTPDoer/HTTPStreamDoer 的薄适配，以及 `NewResponsesAdapter` 构造函数。
- `internal/server/bootstrap/researchflow_execution_composition.go` 已在配置启用时调用 `llmtransport.NewResponsesAdapter`，并将 Provider、默认 Model 和 CapabilityState 保存到 Researchflow Execution Composition。
- 这表示 Server 已完成配置加载、受控传输和 Provider Adapter 的生产组合构造；但当前代码仍未发现 `llm.Provider.Generate` / `ModelRequest` 的真实调用点。**Provider 已构造不等于模型请求已经发生，也不等于 Researchflow 真实 LLM 消费者已接通。**
- Server/Researchflow 当前剩余阻塞应准确表述为真实 ModelRequest/Generate 消费者、调用预算/Deadline/取消传播和真实 Gateway Run 证据，不再将 Provider Adapter 构造本身列为未实现。
- 本模块不越权修改 `internal/server/**` 或 `doc/server/**`。

## 4. 阻塞解除条件

Researchflow 增加真实且有业务场景的 ModelRequest/Generate 消费用例，明确 Run.SystemAsOf、Deadline、模型选择、预算、取消、重试和结果归档；Server 已有的 Provider/Capability/Secret/BoundDoer 组合必须被该用例实际调用。随后使用真实 Gateway 版本与能力 Evidence 执行 Generate/SSE/取消/超时/超限联调。

## 5. 验收状态

当前：BLOCKED（Researchflow 真实消费者未接通；真实 Gateway/部署环境验收另行待执行）。

- PASS：Server 真实构造 Provider，固定目标策略生效，Secret 与能力证据正确注入；Researchflow 实际调用、Run/Stage/Attempt 关联和生命周期可追踪。
- DEGRADED：仅部分模型/能力通过真实验证，未通过能力明确禁用。
- FAIL：凭据混用、目标可被请求覆盖、无证据启用能力、Body 未释放或消费者关闭顺序错误。
- NOT_COMPARABLE：只有静态接口或 Mock，未执行真实 Gateway 请求。
