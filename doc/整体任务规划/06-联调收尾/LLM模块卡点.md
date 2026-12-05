# LLM 模块卡点

- 最后核验：2026-12-05
- 代码基线：`4a4c2e8cab592efdb7d33b24b86e4f14b631ff02`（本次修改提交后的 SHA 见主控进度）
- 模块当前状态：[LLM 当前任务状态](../../llm/当前任务状态和进度.md)
- 模块任务范围：[LLM 模块总规划](../../llm/模块总任务规划和进度.md)

## 已形成的能力

LLM 具备 Provider Port、Responses JSON/SSE Adapter、Schema 校验、Usage/错误归一化、取消/超时和受控传输适配。Server 完成配置校验、Secret 注入、固定 DestinationPolicy 与 ResponsesAdapter 构造，并把 Provider 注入 Researchflow 的完整报告投影器。

真实调用点已存在且唯一：`internal/researchflow/reportprojector/projector.go` 的 `generateExplanation`，由 `report.research`（`output_kind=complete_report`）终态投影触发。模型解释是 non-authoritative，未配置或调用失败只记 `explanation_status=unconfigured/failed`，不阻断报告。

自检能力已统一到 `internal/server/llmtransport/probe.go`（`BuildProbeRequest` / `EvaluateProbe`）：CLI `make llm-gateway-check` 与 Owner 端点 `POST /api/v1/owner/runtime-config/llm-probe` 共用同一实现，不再各写一份。

## 当前卡点

| 优先级 | 卡点 | 责任方 | 解锁条件 |
|---|---|---|---|
| P1 | 真实 Gateway 调用尚未在目标环境验收 | LLM / 部署 | 目标环境执行 `make llm-gateway-check`，或设置页「执行网关自检」返回 `pass=true` |
| P1 | 模型调用缺少可恢复记录，Finalizer 重试可能重复调用 | LLM / Researchflow | 持久化已完成响应（request/response 身份 + payload 指纹）并在重试时复用，证明不重复计费与响应漂移 |
| P2 | Usage/成本未落库，预算无法约束 | LLM / Server | `ModelResponse.Usage` 持久化到可查询位置，并在设置页回显真实用量 |
| P2 | 流式 SSE 无业务消费者 | LLM / Researchflow | 出现需要流式输出的真实业务；当前问股能力不存在，不新增通用 LLM Stage |
| P2 | 结构化输出、tool calls、reasoning effort 仅有能力校验 | LLM / Researchflow | 业务真正需要时再接入；不得让模型改变事实、Limitations 或风险门禁 |

## 验收边界

- 单测/Fixture 只证明协议适配机制与端点契约。
- `runtime-config` 只证明装配；`llm-probe` 才证明本次真实调用通过。
- 没有真实 Gateway 响应时保持 NOT_RUN/NOT_COMPARABLE，不用 Mock 冒充生产能力。

## 证据入口

- [LLM 当前状态](../../llm/当前任务状态和进度.md)
- [Gateway 协议盘点](../../llm/说明/01-Gateway协议盘点.md)
- [LLM 生产装配依赖](../../llm/依赖/02-Server生产装配依赖.md)
- 代码：`internal/server/llmtransport/probe.go`、`internal/server/bootstrap/llm_probe_http.go`、`internal/server/bootstrap/researchflow_templates_http.go`
