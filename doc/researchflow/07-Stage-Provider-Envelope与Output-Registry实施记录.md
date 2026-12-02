# Stage Provider Envelope 与 Output Registry 实施记录

## 范围

本阶段只实现 FLOW-CTR-004 已冻结字段的通用机器契约与注册框架，不改变冻结契约、不注册虚构 Stage，也不定义尚未决议的领域质量枚举或 ResultSummary coverage 口径。

## 已落地能力

- Stage Provider Result Envelope 使用独立公开结构，不复用 Domain JSON Tags。
- Provider 只能返回 `output_type`、`schema_version`、`payload`、`quality_summary`、`diagnostic_refs`；Run/Stage/Attempt/StageCode/TemplateVersion/CompletedAt 由 Orchestrator 注入。
- Envelope Schema 固定 Draft 2020-12、拒绝额外字段；payload 与 quality_summary 必须为 JSON object，且分别交给注册项对应的强类型 Validator。
- Registry 版本必须与执行模板快照中的版本精确匹配；注册项精确绑定 stage_code、output_type、schema_version、payload_schema_ref、quality_summary_schema_ref。未知组合不回退。
- Registry 注册内容排序后生成稳定 SHA-256 fingerprint；重复项、缺失 Schema 引用或 Validator 均拒绝。
- JSON 对象递归拒绝重复键，避免不同解析器对同一 Envelope 得出不同语义。
- 初始通用框架实施时没有注册业务 Entry；该阶段性状态已被后续 Server Bootstrap 的生产 Stage 装配取代。当前实际注册以本文件“已装配的 Output Registry 实例”表和 Researchflow 当前状态为准。
- quality_summary 的字段语义继续由领域 Provider 定义；本框架不定义 quality_status 枚举、coverage 分母或 ResultSummary 资源身份绑定。

## 验收

- `go test ./internal/researchflow/stageoutput`
- `go test -race ./internal/researchflow/stageoutput`
- 全仓 gofmt / test / vet 与 Integration CI 应在提交后按精确 SHA 记录。
- Golden 是通用 Envelope 形状示例，不代表任何业务 Stage 已获准注册或可生产执行。

## 已装配的 Output Registry 实例（2026-11-30）

| Registry 版本 | Stage | 主要 Output | 装配位置 |
|---|---|---|---|
| 1.0.0 | News Search Candidates | News Search Stage 输出 | `news_search_stage.go` |
| 1.2.0 | News Feed Collection | News Feed Stage 输出 | `news_feed_stage.go` |
| 1.1.0 | `quant.sma20` | `quant.sma20_result` 1.0.0 | `quant_sma20_stage.go` |
| 1.3.0 | `quant.factor` | QNT-CTR-003 Factor Stage Output 1.0.0 | `quant_factor_stage.go` |
| 1.4.0 | `quant.trend` | QNT-CTR-003 Trend Stage Output 1.0.0 | `quant_trend_stage.go` |
| 1.9.0 | `quant.risk` | QNT-CTR-003 Risk Stage Output 3.0.0 | `quant_risk_stage.go` |

`NewStageOutputRegistrySet` 以 Registry version 为唯一键，新增 Registry 必须使用尚未占用的版本。`quant.factor` 使用 `1.3.0` 正是该约束的结果：`1.0.0`/`1.2.0` 已属 News、`1.1.0` 已属 SMA20。`quant.factor` 的参数 Schema 为 `doc/researchflow/schema/quant-factor-parameters-1.0.0.schema.json`，`factor_code` 只做 Stage 层封闭分派，不透传给 Quant Facade。

## 后续

1. 新增 Stage 仍须由领域 Owner 提供真实 Provider Port、payload Schema/Golden 和质量摘要 Schema/Validator；不得因为已有 Registry 而放宽准入。
2. 契约 Owner 对 ResultSummary 质量枚举、coverage 分子/分母和 Summary 资源身份/版本绑定形成独立决议。
3. 完整 RunResult Projector/报告输出与 Stage Output Registry 是不同资源契约；不得把已注册 Stage 或 Stage.output_ref 误认为完整报告已生成。
