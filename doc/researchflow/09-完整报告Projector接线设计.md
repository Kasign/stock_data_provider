# 完整报告 Projector 接线设计

- 状态：P1 实施设计；当前基线 `repair_all @ 19e869e8955563deee36c16a2a6b8beaa8da1dfe`。
- 权威契约：FLOW-CTR-005 `run-result@1.0.0`；DEC-PLAT-002-068～072；SRV-CTR-001 1.0.0 响应冻结。
- 约束：不新增占位 Stage、不伪造 Evidence/Claim、不放宽校验、不解冻既有契约。

## 1. 取证结论

1. `internal/researchflow/bootstrap/runtime.go:155-161` 构造 `RunFinalizer` 时传入 `nil` Projector；`RunFinalizer.Finalize` 仅在 Projector 非 nil 且终态可出报告时投影 RunResult。
2. `resultvalidation.ComposeResult` 与 `RunResultFromComposed` 硬性要求：Context、Evidence、Claims、至少一个可用 Quant 结果、权威 Risk Envelope 和带 provider/model/version/response ID 的非权威 LLM Explanation（见 `composer.go:275`、`run_result.go:76`）。
3. 当前 Run 执行链只有 News 与 Quant Stage：`contextassembly.AssembleResearchContext`、`CreateContext`、`CreateClaim` 在全仓生产代码中无调用者；News Stage 产出 Evidence，Quant Stage 产出 Results，但没有生成 Research Context/Claims。
4. Research 生产链已具备：`research/bootstrap.Service`（CreateContext/CreateClaim/GetContext/GetEvidence）和 `EvidenceContextAuthorizer`；`GetContext` 校验可信 CallerRef、PurposeCode 与 Evidence 授权。
5. LLM Provider 已由 Server 构造并存入 `researchflowComposition.llmProvider`，但 `toolpolicy/llm_adapter.go` 只做 ToolCall→Intent 转换，未调用 `Provider.Generate`。
6. SRV-CTR-001 第 3 节把 GET Run 响应冻结在 1.0.0；`run-1.1.0.schema.json` 与 Golden 已存在但仅为内部 additive Schema，尚未进入 HTTP DTO。

## 2. 设计决策

**由唯一的报告 Projector 在终态主导 Context/Claims 的生产与读取，不新增 Stage。** 理由：Context/Claims 是报告投影所需的派生事实，不是独立的调度执行单元；新增 Stage 会引入新能力声明、模板、Output Registry 和输出关联，超出项目量级。Projector 在 Finalizer 的可信进程内边界运行，可使用 Server 注入的 Research Service 与 LLM Provider。

职责边界：

| 行为 | Owner | 说明 |
|---|---|---|
| 读取已授权 News Evidence | Researchflow Projector → News Facade | 复用 `researchflowComposition.readNewsEvidenceForRun` 的 Run↔Evidence 关联校验 |
| 读取已授权 Quant Results | Researchflow Projector → Quant Facade | 复用 `quantResultsForRun`，不得绕过授权 |
| 创建 Research Context/Claims | Research Service | Projector 以可信 CallerRef 调用 `CreateContext`/`CreateClaim`，`SystemAsOf` 取 Run 快照 |
| 读取 Research Context/Claims | Research Service | 按 `ContextReadRequest{caller,purpose}` 与 `ClaimRef` 授权读取，校验 PIT 与 Evidence 关联 |
| 生成 Explanation | LLM Provider | 只生成非权威文本；身份字段来自真实 ModelResponse；失败 fail-closed |
| 组装与持久化 RunResult | Researchflow Finalizer | `ComposeResult` + `RunResultFromComposed` + Storage 原子写入 |

## 3. 数据流

1. Finalizer 调用 Projector：`RunResultProjectionRequest{RunRef, SystemAsOf, TemplateRef, TemplateVersion}`。
2. Projector 按 RunRef 通过 Quant/News Facade 读取可用 Quant Results 与 Evidence，均带 Run↔结果关联校验。
3. Projector 构造 `CreateContextCommand`：`SystemAsOf = request.SystemAsOf`，SectionRefs 引用已授权 Evidence，IncludedSections 为实际纳入的段落；调用 Research Service `CreateContext` 形成不可变 Context 版本。
4. Projector 构造 `CreateClaimCommand`：每条 Claim 的 `SystemAsOf` 同 Run，`SupportingEvidenceRefs` 必须来自第 2 步 Evidence；调用 Research Service `CreateClaim`。
5. Projector 通过 `GetContext`（可信 CallerRef + Purpose）和 `GetClaim` 回读，确认版本/引用/PIT 一致。
6. Projector 组装 `ComposedModelInput`（contextassembly 纯函数），调用 LLM Provider `Generate` 一次；超时/取消/失败不重试、不产报告。
7. Projector 调用 `ComposeResult` + `RunResultFromComposed`，输出带 `schema_version=1.0.0`、`run_ref`、`system_as_of` 的 payload。
8. Finalizer 用新 `run_result` ref 写 RunResult + Run.result_ref + Outbox，Run Version CAS 收尾；任一失败整体回滚。
9. 授权读取：`GetRunResultService` 先做 Run 资源级授权，再按 Run.result_ref 读取完整报告。

## 4. Fail-closed 条件

- 无 News Evidence、无 Claims、无可用 Quant Result、Risk Envelope 不可投影、LLM 响应身份不完整 → 不产报告。
- 任一 Research/Quant/News Facade 返回不可用或授权拒绝 → 不产报告，Run 仍按 ResultSummary 正常终结，不伪造 result_ref。
- `SystemAsOf` 与 Run 快照不一致、Context/Claim/Evidence 的 `SystemAsOf` 不一致 → 拒绝投影。
- LLM Generate 失败/超时/取消 → 不产报告；重试不得重复调用或重复计费。
- 模板不允许报告输出（summary-only）→ 不调用 Projector、不产 result_ref。

## 5. 分阶段实施

1. **P1-a 门禁与 DTO**：WorkflowTemplate 增加输出类型字段，complete-report 必须有 Projector；Run DTO 1.1.0 投影 result_ref，先补失败测试。
2. **P1-b Projector 与注入**：实现唯一 Projector（Context/Claims 生产 + LLM + Compose），接 Research Service、Quant Results、News Evidence；Runtime 注入替代 nil。
3. **P1-c 读回与验收**：GetRunResult 授权读回测试、针对性测试与 CI；真实 L3 Run 需要 MariaDB/Redis 与 LLM 凭据，无环境写 `NOT_RUN`。

## 6. 明确不做

- 不新增通用 Stage 类型或模板 CRUD。
- 不把 Evidence 内容、Quant 原始 payload 或 RiskDecision 原始结构复制到 RunResult。
- 不伪造 `available_at`、不把 degraded/not_comparable 升级为 available。
- 不改冻结 Schema/Golden；Run 1.1.0 仅在 additive 范围内投影可选 result_ref。
