import test from "node:test";
import assert from "node:assert/strict";
import { buildRunResultFilename, buildRunResultMarkdown } from "../src/report.js";
import { runResultFixtures } from "./fixtures/run-results.mjs";

test("exports every modeled Go RunResult state from deterministic fixtures", () => {
  const missingCollections = { ...runResultFixtures.emptyCompleted, run_id: "run-fixture-missing-collections" };
  for (const key of ["factors", "signals", "tradability", "risk", "plans", "planning_rejections"]) {
    delete missingCollections[key];
  }
  const malformedCollections = {
    ...runResultFixtures.emptyCompleted,
    run_id: "run-fixture-malformed-collections",
    factors: { invalid: true },
    signals: null
  };
  const scenarios = [
    ["completed", runResultFixtures.completed],
    ["empty completed", runResultFixtures.emptyCompleted],
    ["missing collections", missingCollections],
    ["malformed collections", malformedCollections],
    ["partial", runResultFixtures.partial],
    ["blocked quality", runResultFixtures.blockedDataQuality],
    ["rejected request", runResultFixtures.rejectedRequest],
    ["failed", runResultFixtures.failed]
  ];

  for (const [label, result] of scenarios) {
    const markdown = buildRunResultMarkdown(result);
    assert.ok(markdown.includes("- Run ID：" + result.run_id), label + " should retain its Run ID");
    assert.ok(markdown.includes("- 运行状态：" + result.status.replace(/_/g, "\\_")), label + " should retain the server status");
    assert.match(markdown, /数据质量与策略门禁/, label + " should include the quality section");
    assert.match(markdown, /不构成交易建议/, label + " should retain the disclaimer");
  }
});

test("completed results preserve actual structured fields including gates, rules and execution quantities", () => {
  const markdown = buildRunResultMarkdown(runResultFixtures.completed);

  assert.match(markdown, /核心门禁：是/);
  assert.ok(markdown.includes('- 策略资格：`{"trend_following":true}`'));
  assert.ok(markdown.includes("- 策略阻断原因：`{}`"));
  assert.ok(markdown.includes("- 因子 ID：ma\\_distance"));
  assert.match(markdown, /入场规则：合成测试规则：条件 A 成立/);
  assert.match(markdown, /可交易性检查/);
  assert.match(markdown, /风险检查/);
  assert.match(markdown, /参考价格：1326/);
  assert.match(markdown, /已成交数量：0/);
  assert.match(markdown, /没有连接或执行真实交易/);
});

test("empty and partial results distinguish empty collections from missing fields", () => {
  const emptyMarkdown = buildRunResultMarkdown(runResultFixtures.emptyCompleted);
  assert.match(emptyMarkdown, /本次 Run 明确返回空集合/);
  assert.doesNotMatch(emptyMarkdown, /策略资格：.*false/);
  assert.match(emptyMarkdown, /候选信号数：0/);

  const partialMarkdown = buildRunResultMarkdown(runResultFixtures.partial);
  assert.match(partialMarkdown, /运行状态：partial/);
  assert.match(partialMarkdown, /是否部分数据：是/);
  assert.match(partialMarkdown, /质量问题：.*optional_dataset_missing/);
  assert.match(partialMarkdown, /因子值：未报告/);
  assert.match(partialMarkdown, /缺失原因：上游未提供成交量字段/);
  assert.match(partialMarkdown, /策略阻断原因：.*可选数据不完整/);
  assert.match(partialMarkdown, /未生成计划/);
});

test("quality-blocked results expose the gate failure instead of suggesting a plan", () => {
  const markdown = buildRunResultMarkdown(runResultFixtures.blockedDataQuality);

  assert.ok(markdown.includes("- 运行状态：blocked\\_data\\_quality"));
  assert.match(markdown, /核心门禁：否/);
  assert.match(markdown, /required_quote_missing/);
  assert.match(markdown, /缺少必需的实时行情/);
  assert.match(markdown, /本次 Run 明确返回空集合/);
  assert.doesNotMatch(markdown, /### 600519 · buy/);
});

test("rejected and failed runs export the server failure code, stage and message", () => {
  for (const result of [runResultFixtures.rejectedRequest, runResultFixtures.failed]) {
    const markdown = buildRunResultMarkdown(result);
    assert.match(markdown, /运行失败信息/);
    assert.ok(markdown.includes("错误代码：" + result.failure.code.replace(/_/g, "\\_")));
    assert.ok(markdown.includes("失败阶段：" + result.failure.stage.replace(/_/g, "\\_")));
    assert.ok(markdown.includes("消息：" + result.failure.message));
  }
});

test("distinguishes missing, empty and malformed result collections", () => {
  const missing = { ...runResultFixtures.emptyCompleted };
  delete missing.factors;
  missing.signals = null;
  const missingMarkdown = buildRunResultMarkdown(missing);
  assert.match(missingMarkdown, /未报告相关数据（字段缺失或 null）/);

  const emptyMarkdown = buildRunResultMarkdown({ ...runResultFixtures.emptyCompleted, factors: [], signals: [] });
  assert.match(emptyMarkdown, /明确返回空集合/);

  const malformedMarkdown = buildRunResultMarkdown({ ...runResultFixtures.emptyCompleted, factors: { items: [] } });
  assert.match(malformedMarkdown, /集合格式无效，未展示/);
});

test("escapes server-provided Markdown text and renders objects as code", () => {
  const result = {
    ...runResultFixtures.completed,
    request: { ...runResultFixtures.completed.request, task_type: "__inject__ **bold**" },
    warnings: ["## Fake heading" + String.fromCharCode(10) + "<script>alert(1)</script>", "`ticks` | pipe"]
  };
  const markdown = buildRunResultMarkdown(result);
  assert.doesNotMatch(markdown, /^## Fake heading/m);
  assert.doesNotMatch(markdown, /<script>/);
  assert.match(markdown, /\\_\\_inject\\_\\_/);
  assert.ok(markdown.includes("\\| pipe"));
  assert.ok(markdown.includes('- 策略资格：`{"trend_following":true}`'));
});

test("creates safe, deterministic filenames from symbols and timestamps", () => {
  const name = buildRunResultFilename({
    request: { symbols: ["600519", "000001"], as_of: "2026-10-23T09:30:00+08:00" }
  }, ".md", new Date("2020-01-01T00:00:00Z"));
  assert.equal(name, "600519-000001-2026-10-23T09-30-00.md");
  assert.equal(buildRunResultFilename({}, "???", new Date("2026-01-02T03:04:05Z")), "analysis-2026-01-02T03-04-05.txt");
});


test("exports Researchflow 2.2.0 reports with security and period metadata", () => {
  const markdown = buildRunResultMarkdown({
    schema_version: "2.2.0", run_ref: "run-2", system_as_of: "2026-12-13T00:00:00Z",
    conclusion: { text: "研究标的：600519.SH。量化观察：趋势偏弱（20d）。", actionability: "research_only", data_status: "degraded" },
    explanation_status: "failed", risk_decision: { status: "reject", reasons: [] },
    news_items: [], news_claims: [],
    quant_details: [{ result_id: "q1", result_type: "trend", security_id: "600519.SH", trade_date: "2026-12-12", period: "20d", payload: { direction: "bearish" } }],
    sources: {}, limitations: []
  });
  assert.match(markdown, /600519\.SH/);
  assert.match(markdown, /20d/);
});

test("exports Researchflow reports without using schema version as a rejection gate", () => {
  for (const schemaVersion of ["2.1.0", "2.2.0", "9.8.7", undefined]) {
    const report = {
      run_ref: "run_report_" + (schemaVersion || "missing"),
      conclusion: { text: "服务端返回的结论。" },
      news_items: [{ title: "服务端返回的新闻" }]
    };
    if (schemaVersion !== undefined) report.schema_version = schemaVersion;
    const markdown = buildRunResultMarkdown(report);
    assert.match(markdown, /服务端返回的结论/);
    assert.match(markdown, /服务端返回的新闻/);
    assert.doesNotMatch(markdown, /不支持的报告版本/);
  }
});
test("exports authorized Researchflow result views instead of legacy empty fields", () => {
  const view = {
    isFullReport: false, runRef: "run_domain_1", runStatus: "partial",
    resourceKind: "authorized_domain_results",
    items: [{
      resultType: "indicator", resultId: "q_1", resultStatus: "completed",
      qualityStatus: "valid", systemAsOf: "2026-12-11T14:00:00Z",
      authorizationRef: "auth_1", hasPayload: true, payload: { sma20: 123.45 }
    }]
  };
  const markdown = buildRunResultMarkdown(view);
  assert.match(markdown, /run\\_domain\\_1/);
  assert.match(markdown, /authorized\\_domain\\_results/);
  assert.match(markdown, /123\.45/);
  assert.doesNotMatch(markdown, /Run ID：未报告/);
});

test("Researchflow filenames use the actual Run reference", () => {
  assert.equal(
    buildRunResultFilename({ run_ref: "run_report_1", system_as_of: "2026-12-11T14:41:05Z" }, "md"),
    "researchflow-run_report_1-2026-12-11T14-41-05.md"
  );
});

test("exports complete Researchflow report source and risk detail fields", () => {
  const markdown = buildRunResultMarkdown({
    schema_version: "2.4.0",
    run_ref: "run_report_fields",
    system_as_of: "2026-12-11T15:59:59Z",
    conclusion: { text: "研究结论" },
    explanation_status: "absent",
    risk_decision: {
      status: "reject", decision_id: "risk_1", rule_set_version: "rules/2",
      system_as_of: "2026-12-11T15:59:59Z", evaluated_at: "2026-12-11T15:58:00Z",
      input_refs: ["q_1"],
      reasons: [{
        code: "risk_limit", severity: "block", status: "triggered", safe_message: "风险触发",
        observed_value: 31, expected_range: "0-20", rule_ref: "rule_1",
        evidence_refs: ["ev_1"], remediation_code: "reduce_exposure"
      }]
    },
    news_items: [{ evidence_id: "ev_1", news_id: "news_1", source_ref: "source_1", title: "新闻标题", canonical_url: "https://example.com/news" }],
    news_claims: [], quant_details: [{
      result_id: "q_1", result_type: "indicator", security_id: "600519.SH", trade_date: "2026-12-11",
      period: "20d", quality_status: "valid", result_status: "completed",
      input_snapshot_refs: ["snap_1"], payload: { value: 12.5 }
    }],
    sources: {
      context_id: "ctx_1", context_version: 3, context_source_refs: ["source_1"],
      context_evidence_refs: ["ev_1"], evidence_refs: ["ev_1"], claim_refs: ["claim_1"],
      quant_result_refs: ["q_1"], quant_snapshot_refs: ["snap_1"]
    },
    limitations: []
  });
  for (const value of ["规则集版本：rules/2", "观测值：31", "预期范围：0-20", "规则引用：rule\\_1",
    "处理建议代码：reduce\\_exposure", "上下文版本：3", "Quant 快照引用：",
    "News ID：news\\_1", "原文链接：https://example.com/news", "结果 ID：q\\_1"]) {
    assert.ok(markdown.includes(value), "缺少导出字段 " + value + "\\n" + markdown);
  }
  assert.ok(markdown.includes('["snap_1"]'), "量化输入快照引用应保留完整数组");
});


test("exports Researchflow diagnostic RunResult without invented conclusion or Risk pass", () => {
  const markdown = buildRunResultMarkdown({
    schema_version: "2.5.0", report_status: "diagnostic", run_ref: "run_cancelled",
    run_status: "cancelled", termination_reason: "user_cancelled",
    report_diagnostic: { reason_code: "run_cancelled", message: "Run 已由用户取消" },
    result_summary: {
      stage_outcomes: { "news.collect": "succeeded", "quant.risk": "cancelled" },
      excluded_stages: [], missing_stage_codes: ["quant.risk"], degraded_stage_codes: [],
      blocked_stage_codes: [], reason_codes: ["user_cancelled"], coverage: 0.5,
      quality_status: "degraded", risk_gate_decisions: {}, actionability_status: "blocked"
    }
  });
  assert.match(markdown, /A 股研究执行诊断报告/);
  assert.match(markdown, /Run 状态：cancelled/);
  assert.match(markdown, /run\\_cancelled/);
  assert.match(markdown, /quant\.risk/);
  assert.match(markdown, /RiskDecision 不代表通过/);
  assert.doesNotMatch(markdown, /核心结论/);
  assert.doesNotMatch(markdown, /风险结论/);
});
