# Stage Output 不可变资源与 Worker 原子提交设计

- 当前状态：通用 Stage Output 持久化机制已实现；业务 Stage 是否生产装配，以 [Researchflow 当前任务状态](./当前任务状态和进度.md) 为准。
- 设计实施记录日期：2026-11-16
- 原始验收基线：`7392caaba59aa4d322d4b91e1d34a7294d2f6505`（历史 SHA，不代表当前分支 CI 状态）
- 契约依据：FLOW-CTR-004
- 范围：Provider Result Envelope 校验后的结果资源持久化、引用生成及 Attempt/Stage 原子提交。

本文记录 Researchflow 的通用执行与持久化机制。文中的“非目标”仅表示该机制首次实施时不负责注册业务 Stage；当前生产 Stage 的注册和消费者以 Server Bootstrap 与模块当前状态文档为准，不沿用本文早期阶段的“尚无业务 Entry”判断。

## 1. 设计结论

Provider 只返回领域输出内容；Orchestrator 负责执行身份、完成时间、结果引用和持久化。Worker 使用模板快照中的 `OutputRegistryVersion` 精确选择 Registry，并完成 Envelope 校验。通过校验的 Payload 与 QualitySummary 必须和 Attempt、Stage 状态在同一个 MariaDB 事务中提交。

Provider 不得自报 `output_ref` 或 `quality_summary_ref`。引用由 Researchflow Storage 在事务提交路径生成。

## 2. 持久化模型

`researchflow_stage_output_resources` 为每个 Provider 输出保存两条不可变资源记录：

| 字段 | 语义 |
|---|---|
| resource_ref | Storage 生成的全局唯一不透明引用，分别供 Stage.output_ref / Stage.quality_summary_ref 使用 |
| run_ref / stage_ref / attempt_ref | 资源归属 |
| resource_kind | 固定为 `payload` 或 `quality_summary` |
| stage_code | 从已持久化 Stage 读取，不信任 Provider |
| template_version | 从 Run 快照读取 |
| registry_version / registry_fingerprint | 使用的精确 Registry 版本及指纹 |
| output_type / schema_version | Provider discriminator，经 Registry 精确匹配 |
| schema_ref | 对应 Payload 或 QualitySummary 的注册 Schema 引用 |
| content | 已通过对应 Validator 的 JSON object 原文 |
| created_at | 数据库 UTC 时间 |

约束：

- `resource_ref` 为主键；同一 Attempt 的 `resource_kind` 唯一，防止重复提交生成第二份结果。
- 资源行与 Attempt、Stage 使用 Run/Stage/Attempt 复合外键约束归属。
- 资源记录没有 UPDATE/DELETE 业务路径；修正结果必须创建新的 Attempt，不覆盖旧内容。
- 不为 Payload 或 QualitySummary 推导领域含义，不规范化或改写 JSON 内容。
- Stage/Attempt 的输出引用由 Storage 生成并在同一事务中写入。

## 3. Worker 提交边界

1. LoadStageExecutionSnapshot 返回 Run.TemplateVersion 和 ResolvedTemplate.OutputRegistryVersion；两者来自持久化快照。
2. StageExecutor 的成功/降级结果只允许携带 ProviderResult：`output_type`、`schema_version`、`payload`、`quality_summary`、`diagnostic_refs`。不得携带结果引用、身份字段或 completed_at。
3. Worker 从 Run/Stage/Attempt 和已解析模板构造 ExecutionIdentity；以数据库时钟读取 completed_at。
4. Registry 版本必须与模板快照精确相等；按 `stage_code + output_type + schema_version` 查找唯一 Entry，并分别验证 Payload、QualitySummary。
5. 成功/降级结果缺少 ProviderResult、Registry 未注入、Registry 版本不符、Entry 未注册或任一 Validator 失败，均不得调用 CommitWorkerResult。
6. RetryWait/Failed/TimedOut/Cancelled 等无输出结果不要求 ProviderResult，维持状态机和 RetryPolicy 语义。
7. 未注册的 Stage/Output/Schema 组合必须 fail-closed；已注册的生产 Stage 由 Server 组合根提供 Executor、Registry 和真实消费者。

## 4. 原子提交与读取

Storage 保持 Run → Stage → Attempt 锁顺序及 Lease/Fencing 校验：

1. 开启事务并锁定 Run、Stage、Attempt。
2. 校验 Run deadline、Stage version/attempt_no、Attempt owner/fencing_token/lease。
3. 成功/降级结果必须携带已校验的 Envelope 与注册项元数据；失败类结果不得携带输出资源。
4. 在事务内生成两个不透明资源引用，插入 Payload 与 QualitySummary 两条不可变资源记录。
5. 使用 Storage 生成的引用更新 Attempt、Stage 输出引用，并提交状态、诊断、原因及数据库完成时间。
6. 任一步骤失败均回滚资源行、Attempt 和 Stage 更新；过期 Worker 不会留下孤立资源或成功状态。

资源引用使用密码学随机字节生成，不使用时间戳、Run/Stage 编号或 Provider 内容作为引用。下游按不透明 resource_ref 精确读取资源，并依据自身契约完成领域映射，不直接依赖 Researchflow 数据表结构。

## 5. 失败边界

- 不因 Registry 缺失而回退到 Provider 自报引用路径。
- 不允许在 Worker 外先写资源，再尝试提交 Attempt/Stage。
- 校验失败属于提交前契约拒绝，不伪装成 Provider 业务失败或消耗 RetryPolicy 次数。
- 不改变 Heartbeat、超时、取消确认、RetryPolicy、数据库 Deadline 和 Fencing 语义。
- 不保留绕过已校验结果资源的生产提交旁路。

## 6. 实施结果与历史验收证据

- Migration v6 新增 `researchflow_stage_output_resources`，按 Attempt / resource_kind 唯一，保存 Payload 与 QualitySummary 原始 JSON 及 Schema / Registry 元数据。
- `StageExecutionSnapshot` 从持久化 ResolvedTemplate 传播 OutputRegistryVersion；Worker 通过注入的 StageOutputRegistry 构造 Envelope 并验证。
- `StageExecutionResult` 成功/降级结果使用 ProviderResult；Provider 自报引用被拒绝。
- `CommitAttemptResult` 在原有 Run → Stage → Attempt 锁定和 Lease/Fencing 检查后，在同一事务插入两条资源、生成引用并更新 Attempt / Stage。
- MariaDB 集成用例覆盖成功提交、资源引用生成及 Payload / QualitySummary 读取；Worker 单测覆盖缺少 Registry 与 Provider 引用越权拒绝。
- 原始验收 SHA：`7392caaba59aa4d322d4b91e1d34a7294d2f6505`；历史 Integration CI Run [43837079196](https://github.com/Kasign/stock_data_provider/actions/runs/43837079196) 曾全量 success。该结果只属于该 SHA，不代表当前分支或当前生产部署验收。

## 7. 当前生产边界

- 当前生产 Stage 清单、Executor/Registry 装配和未闭环消费者见 [Researchflow 当前任务状态和进度](./当前任务状态和进度.md)。
- 通用 Stage Output 机制通过测试，不等于每个业务 Stage 的真实 Provider、Schema、质量语义和目标环境均已验收。
- ResultSummary、完整 RunResult Projector 和报告型 Template 的输出要求属于独立结果契约；不能从 Stage Output 原子提交机制推断报告能力已闭环。
- MariaDB 集成、精确 SHA CI、真实 Provider、目标部署和完整 E2E 分别验收，不相互替代。
