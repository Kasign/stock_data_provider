import test from "node:test";
import assert from "node:assert/strict";
import { projectReportView, renderRunReportView } from "../src/run-report-view.js";

class FakeElement {
  constructor(tagName) {
    this.tagName = tagName;
    this.children = [];
    this._textContent = "";
    this.className = "";
    this.hidden = false;
  }
  get textContent() { return this._textContent + this.children.map(node => node.textContent || "").join(""); }
  set textContent(value) { this._textContent = String(value ?? ""); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
}

class FakeDocument {
  constructor() {
    this.elements = new Map();
    for (const selector of ["#task-result-metrics", "#task-result-structured", "#task-result-note"]) {
      this.elements.set(selector, new FakeElement("root"));
    }
  }
  querySelector(selector) { return this.elements.get(selector); }
  createElement(tagName) { return new FakeElement(tagName); }
}

function validReport(overrides = {}) {
  const report = {
    schema_version: "2.5.0",
    report_status: "complete",
    run_ref: "run_report",
    system_as_of: "2026-12-05T06:00:00Z",
    sources: {
      context_id: "ctx_1",
      context_version: 1,
      context_source_refs: [],
      context_evidence_refs: ["ev_1"],
      quant_result_refs: ["quant_1"],
      quant_snapshot_refs: [],
      evidence_refs: ["ev_1"],
      claim_refs: ["clm_1"]
    },
    conclusion: {
      text: "本次任务覆盖新闻与量化四步，风险结论为通过。",
      actionability: "actionable",
      data_status: "complete",
      degrade_reasons: [],
      news_conclusion_refs: ["clm_1"],
      generator_version: "research-report-conclusion/1.0.0"
    },
    explanation_status: "complete",
    explanation: {
      text: "指标整体平稳。",
      provider_id: "provider_a",
      model_requested: "model_a",
      model_actual: "model_a-2026",
      model_version: "2026-11",
      response_id: "resp_1",
      authority: "non_authoritative"
    },
    risk_decision: {
      decision_id: "risk_1",
      status: "pass",
      rule_set_version: "risk-rules/1.0.0",
      evaluated_at: "2026-12-05T05:59:00Z",
      system_as_of: "2026-12-05T06:00:00Z",
      reasons: [{ code: "risk_ok", severity: "info", status: "not_triggered", safe_message: "风险通过", evidence_refs: ["ev_1"], observed_value: 12.5, expected_range: "0-20" }],
      input_refs: ["quant_1"]
    },
    news_items: [{
      evidence_id: "ev_1", news_id: "news_1", source_ref: "source_1", canonical_url: "https://publisher.example/article/1",
      title: "示例新闻", publisher_name: "示例来源", publisher_domain: "example.com",
      published_at: "2026-12-05T05:00:00Z", available_at: "2026-12-05T05:01:00Z",
      content_level: "summary", content_excerpt: "", quality_status: "valid",
      availability_status: "verified", limitations: []
    }],
    news_claims: [{
      claim_id: "clm_1", statement: "新闻陈述", epistemic_type: "reported_fact",
      supporting_evidence_refs: ["ev_1"], contradicting_evidence_refs: [], limitations: []
    }],
    quant_details: [{
      result_id: "quant_1", result_type: "sma20", security_id: "600519.SH", trade_date: "2026-12-04", period: "20d",
      quality_status: "valid", result_status: "completed", payload: { value: 12.5 },
      input_snapshot_refs: []
    }],
    limitations: [],
    ...overrides
  };
  return report;
}

function validEnvelope(overrides = {}) {
  return {
    schema_version: "1.0.0",
    run_ref: "run_report",
    result_ref: "run_result_01",
    result_schema_version: "2.5.0",
    report: validReport(),
    ...overrides
  };
}

function expectContractError(fn, label) {
  assert.throws(fn, (error) => {
    assert.equal(error.responseContractError, true, label + " 必须标记为契约错误");
    return true;
  }, label);
}

test("projectReportView 投影完整报告字段", () => {
  const view = projectReportView(validEnvelope());
  assert.equal(view.isFullReport, true);
  assert.equal(view.runRef, "run_report");
  assert.equal(view.resultRef, "run_result_01");
  assert.equal(view.resultSchemaVersion, "2.5.0");
  assert.equal(view.conclusion.actionability, "actionable");
  assert.equal(view.conclusion.dataStatus, "complete");
  assert.deepEqual(view.conclusion.degradeReasons, []);
  assert.equal(view.explanation.authority, "non_authoritative");
  assert.equal(view.explanationFailure, null);
  assert.equal(view.risk.status, "pass");
  assert.deepEqual(view.risk.reasons, [{ code: "risk_ok", severity: "info", status: "not_triggered", safeMessage: "风险通过", ruleRef: "", evidenceRefs: ["ev_1"], observedValue: 12.5, expectedRange: "0-20", remediationCode: "" }]);
  assert.deepEqual(view.sources.evidenceRefs, ["ev_1"]);
  assert.deepEqual(view.limitations, []);
  assert.equal(view.newsItems[0].title, "示例新闻");
  assert.equal(view.newsItems[0].canonical_url, "https://publisher.example/article/1");
  assert.equal(view.newsClaims[0].statement, "新闻陈述");
  assert.equal(view.quantDetails[0].payload.value, 12.5);
});


test("诊断报告展示真实 Run 状态与 Stage 摘要，不生成 Risk 结论", () => {
  const report = {
    schema_version: "2.5.0", report_status: "diagnostic", run_ref: "run_report",
    run_status: "cancelled", termination_reason: "user_cancelled",
    report_diagnostic: { reason_code: "run_cancelled", message: "Run 已由用户取消" },
    result_summary: {
      stage_outcomes: { "news.collect": "succeeded", "quant.risk": "cancelled" },
      excluded_stages: [], missing_stage_codes: ["quant.risk"], degraded_stage_codes: [],
      blocked_stage_codes: [], reason_codes: ["user_cancelled"], coverage: 0.5,
      quality_status: "degraded", actionability_status: "blocked", risk_gate_decisions: {}
    }
  };
  const envelope = { run_ref: "run_report", result_ref: "run_result_01", result_schema_version: "2.5.0", report };
  const view = projectReportView(envelope);
  assert.equal(view.isDiagnosticReport, true);
  assert.equal(view.runStatus, "cancelled");
  const document = new FakeDocument();
  renderRunReportView({ document, view, runStatusLabel: value => value });
  const rendered = document.querySelector("#task-result-structured").textContent;
  assert.match(rendered, /run_cancelled/);
  assert.match(rendered, /quant.risk/);
  assert.match(rendered, /cancelled/);
  assert.match(document.querySelector("#task-result-note").textContent, /不代表通过/);
});

test("projectReportView 不按包络、结果或报告版本号拒绝结构有效的报告", () => {
  const futureVersion = projectReportView(validEnvelope({
    schema_version: "9.8.7",
    result_schema_version: "12.0.0",
    report: validReport({ schema_version: "2036.1.0" })
  }));
  assert.equal(futureVersion.isFullReport, true);
  assert.equal(futureVersion.resultSchemaVersion, "12.0.0");

  const withoutVersions = validEnvelope({ report: validReport() });
  delete withoutVersions.schema_version;
  delete withoutVersions.result_schema_version;
  delete withoutVersions.report.schema_version;
  const versionless = projectReportView(withoutVersions);
  assert.equal(versionless.isFullReport, true);
  assert.equal(versionless.resultSchemaVersion, null);
});


test("projectReportView 不要求 LLM 模型身份元数据", () => {
  const report = validReport();
  report.explanation = { text: "有效解释正文", authority: "non_authoritative" };
  const view = projectReportView(validEnvelope({ report }));
  assert.equal(view.explanation.text, "有效解释正文");
  assert.equal(view.explanation.providerId, "");
  assert.equal(view.explanation.modelActual, "");
});

test("projectReportView 接受未配置大模型的降级报告", () => {
  const view = projectReportView(validEnvelope({
    report: validReport({
      conclusion: {
        ...validReport().conclusion,
        actionability: "research_only",
        data_status: "degraded",
        degrade_reasons: ["news_available_at_unverified"]
      },
      explanation_status: "unconfigured",
      explanation: null
    })
  }));
  assert.equal(view.explanation, null);
  assert.equal(view.explanationStatus, "unconfigured");
  assert.deepEqual(view.conclusion.degradeReasons, ["news_available_at_unverified"]);
});

test("projectReportView 拒绝伪造或自相矛盾的报告", () => {
  const cases = [
    ["缺少 result_ref", () => projectReportView(validEnvelope({ result_ref: "" }))],
    ["run_ref 不一致", () => projectReportView(validEnvelope({ report: validReport({ run_ref: "run_other" }) }))],
    ["缺少结论", () => projectReportView(validEnvelope({ report: validReport({ conclusion: undefined }) }))],
    ["可执行但数据降级", () => projectReportView(validEnvelope({
      report: validReport({
        conclusion: { ...validReport().conclusion, actionability: "actionable", data_status: "degraded", degrade_reasons: ["x"] }
      })
    }))],
    ["完整却带降级原因", () => projectReportView(validEnvelope({
      report: validReport({ conclusion: { ...validReport().conclusion, degrade_reasons: ["x"] } })
    }))],
    ["降级却无原因", () => projectReportView(validEnvelope({
      report: validReport({
        conclusion: { ...validReport().conclusion, actionability: "research_only", data_status: "degraded", degrade_reasons: [] }
      })
    }))],
    ["解释完整但正文为空", () => projectReportView(validEnvelope({
      report: validReport({ explanation: { ...validReport().explanation, text: "" } })
    }))],
    ["解释未配置却携带正文", () => projectReportView(validEnvelope({
      report: validReport({ explanation_status: "unconfigured" })
    }))],
    ["解释状态非法", () => projectReportView(validEnvelope({
      report: validReport({ explanation_status: "partial", explanation: null })
    }))],
    ["风险状态非法", () => projectReportView(validEnvelope({
      report: validReport({ risk_decision: { ...validReport().risk_decision, status: "maybe" } })
    }))],
    ["风险原因为空数组元素", () => projectReportView(validEnvelope({
      report: validReport({ risk_decision: { ...validReport().risk_decision, reasons: [{ code: "" }] } })
    }))],
    ["限制清单含空白", () => projectReportView(validEnvelope({ report: validReport({ limitations: ["  "] }) }))]
  ];
  for (const [label, run] of cases) expectContractError(run, label);
});

test("renderRunReportView 渲染结论、风险与限制", () => {
  const document = new FakeDocument();
  const view = projectReportView(validEnvelope());
  renderRunReportView({
    document, view, runStatusLabel: (value) => value,
    runSummary: {
      coverage: 1, qualityStatus: "complete", actionabilityStatus: "research_only",
      missingStageCodes: [], degradedStageCodes: [], blockedStageCodes: [],
      excludedStages: [], reasonCodes: [], stageOutcomes: { "quant.sma20": "succeeded" },
      riskGateDecisions: { "quant.risk": "pass" }
    }
  });

  const metrics = document.querySelector("#task-result-metrics");
  assert.equal(metrics.children.length, 5);
  const metricText = metrics.children.map((card) => card.children.map((node) => node.textContent).join("="));
  assert.ok(metricText.some((text) => text.includes("报告性质=完整研究报告")), metricText.join("|"));
  assert.ok(metricText.some((text) => text.includes("模板门禁状态=当前模板门禁通过")), metricText.join("|"));

  const root = document.querySelector("#task-result-structured");
  const headings = root.children.map((section) => section.children[0].textContent);
  assert.deepEqual(headings, ["研究结论", "执行覆盖与质量摘要", "大模型解释（非权威）", "风险结论与触发依据", "新闻事实与原始证据", "新闻结论与证据关联", "量化结果明细", "来源与引用索引", "报告限制"]);
  assert.match(document.querySelector("#task-result-note").textContent, /不代表已完成全面投资研究/);
  const rendered = root.children.flatMap(section => section.children).map(node => node.textContent).join("\\n");
  assert.match(rendered, /观测值/);
  assert.match(rendered, /12.5/);
  assert.match(rendered, /证据引用/);
  assert.match(rendered, /ev_1/);
  assert.match(rendered, /available_at/);
  const newsSection = root.children.find(section => section.children[0].textContent === "新闻事实与原始证据");
  const sourceLink = newsSection.children.find(child => child.tagName === "a");
  assert.ok(sourceLink, "新闻原文链接应展示为可点击链接");
  assert.equal(sourceLink.href, "https://publisher.example/article/1");
  assert.equal(sourceLink.target, "_blank");
  assert.equal(sourceLink.rel, "noopener noreferrer");
  assert.match(rendered, /600519.SH/);
  assert.match(rendered, /计算周期/);
  assert.match(rendered, /20d/);
  assert.match(rendered, /数值/);
});

test("renderRunReportView 拒绝降级视图混入", () => {
  const document = new FakeDocument();
  expectContractError(
    () => renderRunReportView({ document, view: { isFullReport: false, runRef: "run_report", items: [] } }),
    "降级视图"
  );
  assert.equal(document.querySelector("#task-result-metrics").children.length, 0);
});

test("projectReportView 展示安全的 LLM 失败诊断", () => {
  const failure = {
    reason_code: "model_request_timeout", safe_message: "模型请求超过本次允许的等待时间",
    provider_id: "provider_a", model_id: "model_a", request_id: "req_1",
    gateway_request_id: "gw_1", upstream_request_id: "up_1",
    response_status: "failed", error_kind: "timeout", error_code: "upstream_timeout",
    http_status: 504, retryable: true, retry_after_seconds: 5,
    context_status: "deadline_exceeded", duration_ms: 60001, timeout_budget_ms: 60000
  };
  const view = projectReportView(validEnvelope({report: validReport({
    explanation_status: "failed", explanation: null, explanation_failure: failure
  })}));
  assert.equal(view.explanation, null);
  assert.equal(view.explanationFailure.reasonCode, "model_request_timeout");
  assert.equal(view.explanationFailure.httpStatus, 504);
  const document = new FakeDocument();
  const root = document.querySelector("#task-result-structured");
  renderRunReportView({document, view, runStatusLabel: "已完成"});
  const section = root.children.find(item => item.children[0].textContent === "LLM 解释失败诊断");
  assert.ok(section);
  assert.ok(section.children.some(item => item.textContent.includes("模型请求超过本次允许的等待时间")));
  assert.ok(section.children.some(item => item.textContent.includes("60000 ms")));
});



test("renderRunReportView 将结论、时间、新闻证据和引用按阅读层级展示", () => {
  const document = new FakeDocument();
  const view = projectReportView(validEnvelope());
  renderRunReportView({ document, view, runStatusLabel: "已完成" });
  const root = document.querySelector("#task-result-structured");
  const conclusion = root.children.find(section => section.className.includes("report-conclusion"));
  assert.ok(conclusion);
  assert.match(conclusion.textContent, /2026-12-05T06:00:00Z/);
  assert.match(conclusion.textContent, /run_result_01/);
  const news = root.children.find(section => section.className.includes("report-news"));
  assert.ok(news);
  assert.match(news.textContent, /发布时间（UTC）/);
  assert.match(news.textContent, /可见时间 available_at（UTC）/);
  assert.match(news.textContent, /ev_1/);
  const sources = root.children.find(section => section.className.includes("report-sources"));
  assert.match(sources.textContent, /新闻结论（1）/);
  assert.match(sources.textContent, /量化结果（1）/);
  const quant = root.children.find(section => section.className.includes("report-quant"));
  assert.match(quant.textContent, /600519.SH/);
  assert.match(quant.textContent, /12.5/);
});

test("日期级新闻发布时间在报告中按原始精度展示", () => {
  const report = validReport({
    news_items: [{
      evidence_id: "ev_date", news_id: "news_date", source_ref: "source_date",
      canonical_url: "", title: "日期级新闻", publisher_name: "示例来源", publisher_domain: "example.com",
      published_at: null, published_date: "2026-12-03", available_at: "2026-12-04T00:00:00Z",
      content_level: "summary", content_excerpt: "仅提供发布日期。", quality_status: "valid",
      availability_status: "verified", limitations: []
    }]
  });
  const view = projectReportView(validEnvelope({ report }));
  assert.equal(view.newsItems[0].published_at, null);
  assert.equal(view.newsItems[0].published_date, "2026-12-03");
  const document = new FakeDocument();
  renderRunReportView({ document, view, runStatusLabel: "已完成" });
  const news = document.querySelector("#task-result-structured").children
    .find(section => section.className.includes("report-news"));
  assert.match(news.textContent, /发布时间（仅日期）/);
  assert.match(news.textContent, /2026-12-03（未提供具体时刻）/);
  assert.doesNotMatch(news.textContent, /2026-12-03 00:00:00/);
});

test("报告模型拒绝缺失或冲突的新闻发布时间字段", () => {
  for (const item of [
    { published_at: null, published_date: "" },
    { published_at: "2026-12-03T00:00:00Z", published_date: "2026-12-03" },
    { published_at: null, published_date: "2026-02-30" }
  ]) {
    const report = validReport({
      news_items: [{ ...validReport().news_items[0], ...item }]
    });
    assert.throws(() => projectReportView(validEnvelope({ report })), /published_at 或 published_date|有效日期/);
  }
});

test("完整报告投影保留全部来源字段", () => {
  const view = projectReportView(validEnvelope());
  assert.equal(view.sources.contextId, "ctx_1");
  assert.equal(view.sources.contextVersion, 1);
  assert.deepEqual(view.sources.contextEvidenceRefs, ["ev_1"]);
  assert.deepEqual(view.sources.claimRefs, ["clm_1"]);
  assert.deepEqual(view.sources.quantSnapshotRefs, []);
});

test("完整报告渲染原始 Payload 和真实 Evidence 交叉引用", () => {
  const document = new FakeDocument();
  const base = validReport();
  const report = {
    ...base,
    quant_details: [{ ...base.quant_details[0], payload: { value: 12.5, unit: "CNY", provider_time: "2026-12-05T05:00:00Z", custom_metric: { score: 7 } } }]
  };
  renderRunReportView({ document, view: projectReportView({ ...validEnvelope(), report }) });
  const rendered = document.querySelector("#task-result-structured").children.flatMap(section => section.children).map(node => node.textContent).join("\\n");
  assert.match(rendered, /Context Version/);
  assert.match(rendered, /Quant Snapshot/);
  assert.match(rendered, /查看完整原始 Payload/);
  assert.match(rendered, /custom_metric/);
  assert.match(rendered, /关联新闻/);
  assert.match(rendered, /关联 Claim/);
});
