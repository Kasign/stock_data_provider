# Stage Provider Envelope 与 Output Registry 实施记录

## 范围

本阶段只实现 FLOW-CTR-004 已冻结字段的通用机器契约与注册框架，不改变冻结契约、不注册虚构 Stage，也不定义尚未决议的领域质量枚举或 ResultSummary coverage 口径。

## 已落地能力

- Stage Provider Result Envelope 使用独立公开结构，不复用 Domain JSON Tags。
- Provider 只能返回 `output_type`、`payload`、`quality_summary`、`diagnostic_refs`；Run/Stage/Attempt/StageCode/CompletedAt 由 Orchestrator 注入。
- Envelope Schema 固定 Draft 2020-12、拒绝额外字段；payload 与 quality_summary 必须为 JSON object，且分别交给注册项对应的强类型 Validator。
- Registry 内容指纹必须与执行模板快照中的指纹精确匹配；注册项精确绑定 stage_code、output_type、payload_schema_ref、quality_summary_schema_ref。未知组合不回退。
- Registry 注册内容排序后生成稳定 SHA-256 fingerprint；重复项、缺失 Schema 引用或 Validator 均拒绝。
- JSON 对象递归拒绝重复键，避免不同解析器对同一 Envelope 得出不同语义。
- 初始通用框架实施时没有注册业务 Entry；该阶段性状态已被后续 Server Bootstrap 的生产 Stage 装配取代。当前实际注册以本文件“已装配的 Output Registry 实例”表和 Researchflow 当前状态为准。
- quality_summary 的字段语义继续由领域 Provider 定义；本框架不定义 quality_status 枚举、coverage 分母或 ResultSummary 资源身份绑定。

## 验收

- `go test ./internal/researchflow/stageoutput`
- `go test -race ./internal/researchflow/stageoutput`
- 全仓 gofmt / test / vet 与 Integration CI 应在提交后按精确 SHA 记录。
- Golden 是通用 Envelope 形状示例，不代表任何业务 Stage 已获准注册或可生产执行。

## 已装配的 Output Registry 实例

当前 Registry 按内容指纹索引，不再使用内部 Registry 版本号。生产 Stage 由 Researchflow Bootstrap 按模块能力装配；当前实际注册以 [Researchflow 当前任务状态和进度](./当前任务状态和进度.md) 为准。

当前 Quant Stage 输出 Schema 使用无版本文件名，例如：

- `doc/quant/schema/QNT-CTR-005-sma20-stage-output.schema.json`
- `doc/quant/schema/QNT-CTR-003-factor-stage-output.schema.json`
- `doc/quant/schema/QNT-CTR-003-trend-stage-output.schema.json`
- `doc/quant/schema/quant-risk-stage-output.schema.json`

`NewStageOutputRegistrySet` 以 Registry 内容指纹为唯一键。`quant.factor` 的参数 Schema 为 `doc/researchflow/schema/quant-factor-parameters.schema.json`，`factor_code` 只做 Stage 层封闭分派，不透传给 Quant Facade。

## 后续

1. 新增 Stage 仍须由领域 Owner 提供真实 Provider Port、payload Schema/Golden 和质量摘要 Schema/Validator；不得因为已有 Registry 而放宽准入。
2. 契约 Owner 对 ResultSummary 质量枚举、coverage 分子/分母和 Summary 资源身份/版本绑定形成独立决议。
3. 完整 RunResult Projector/报告输出与 Stage Output Registry 是不同资源契约；不得把已注册 Stage 或 Stage.output_ref 误认为完整报告已生成。
