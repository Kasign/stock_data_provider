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

test("exports Researchflow 2.1.0 full reports with conclusion, evidence, claims, Quant and Risk details", () => {
  const report = {
    schema_version: "2.1.0",
    run_ref: "run_report_1",
    system_as_of: "2026-12-11T14:41:05Z",
    explanation_status: "complete",
    explanation: {
      text: "新闻披露的经营数据改善，但时间可见性仍需核实。",
      provider_id: "local",
      model_requested: "qwen",
      model_actual: "qwen-local",
      model_version: "v1"
    },
    conclusion: {
      text: "覆盖 4 个量化步骤，新闻有 2 条结论；仅供研究参考。",
      actionability: "research_only",
      data_status: "degraded",
      generator_version: "rules/1.0",
      degrade_reasons: ["news_evidence_content_unavailable"]
    },
    risk_decision: {
      decision_id: "risk_1",
      status: "reject",
      reasons: [{ code: "tradability_unverified", severity: "block", safe_message: "缺少停牌状态和可成交量" }]
    },
    news_items: [{
      evidence_id: "ev_1", title: "经营情况公告", publisher_name: "上市公司",
      published_at: "2026-12-11T08:00:00Z", content_level: "summary",
      content_excerpt: "营业收入同比增长。", quality_status: "valid"
    }],
    news_claims: [{
      claim_id: "clm_1", epistemic_type: "reported_fact", statement: "公司披露营业收入同比增长。",
      supporting_evidence_refs: ["ev_1"], contradicting_evidence_refs: []
    }],
    quant_details: [{
      result_type: "indicator", security_id: "600519.SH", trade_date: "2026-12-10",
      quality_status: "valid", result_status: "completed", payload: { sma20: 123.45 }
    }],
    sources: { evidence_refs: ["ev_1"], claim_refs: ["clm_1"], quant_result_refs: ["q_1"] },
    limitations: ["新闻正文不可用"]
  };
  const markdown = buildRunResultMarkdown(report);
  for (const value of [
    "run\\_report\\_1", "新闻披露的经营数据改善", "经营情况公告",
    "公司披露营业收入同比增长", "123.45", "tradability\\_unverified",
    "缺少停牌状态和可成交量", "新闻正文不可用"
  ]) assert.ok(markdown.includes(value), "markdown should include " + value);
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
