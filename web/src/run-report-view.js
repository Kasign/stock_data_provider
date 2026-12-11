// 完整报告视图（SRV-CTR-001 run-report-response-1.0.0 + FLOW-CTR-005 run-result-2.1.0）。
//
// 边界：本模块只接受 /runs/{ref}/result 返回的完整报告包络，且 `report` 必须是
// 2.1.0 形态。它与 researchflow-result-view.js 的降级视图互斥：降级视图只渲染
// 受限领域结果，完整报告视图才渲染结论、风险与限制。任何结构不合约的响应一律
// fail-closed 拒绝，不做“尽力渲染”。

const ACTIONABILITY = Object.freeze({ actionable: "可用于决策", research_only: "仅供研究参考" });
const DATA_STATUS = Object.freeze({ complete: "完整", degraded: "降级" });
const RISK_STATUS = Object.freeze({ pass: "通过", reject: "拒绝", unknown: "未知" });
const EXPLANATION_STATUS = Object.freeze({
  complete: "完整",
  absent: "缺失",
  failed: "生成失败",
  unconfigured: "未配置大模型"
});

function fail(message) {
  const error = new Error(message);
  error.responseContractError = true;
  return error;
}

function nonEmptyString(value) {
  return typeof value === "string" && value.trim().length > 0 && value === value.trim();
}

function stringList(value, label, { allowEmpty = true } = {}) {
  if (!Array.isArray(value)) throw fail(label + " 必须是数组");
  if (!allowEmpty && value.length === 0) throw fail(label + " 不得为空");
  for (const item of value) {
    if (!nonEmptyString(item)) throw fail(label + " 含非法条目");
  }
  return value.slice();
}

function requireObject(value, label) {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw fail(label + " 必须是对象");
  return value;
}

function parseISO(value, label) {
  if (!nonEmptyString(value) || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$/.test(value)) {
    throw fail(label + " 必须是 UTC RFC3339 时间");
  }
  return value;
}

function projectConclusion(value) {
  const conclusion = requireObject(value, "conclusion");
  if (!nonEmptyString(conclusion.text)) throw fail("conclusion.text 必须是非空文本");
  if (!(conclusion.actionability in ACTIONABILITY)) throw fail("conclusion.actionability 不受支持");
  if (!(conclusion.data_status in DATA_STATUS)) throw fail("conclusion.data_status 不受支持");
  const degradeReasons = stringList(conclusion.degrade_reasons, "conclusion.degrade_reasons");
  const newsConclusionRefs = stringList(conclusion.news_conclusion_refs, "conclusion.news_conclusion_refs");
  if (!nonEmptyString(conclusion.generator_version)) throw fail("conclusion.generator_version 必须非空");
  // 与后端一致：完整数据不得携带降级原因，降级必须写明原因。
  if (conclusion.data_status === "complete" && degradeReasons.length > 0) {
    throw fail("完整数据不得携带降级原因");
  }
  if (conclusion.data_status === "degraded" && degradeReasons.length === 0) {
    throw fail("降级数据必须写明降级原因");
  }
  if (conclusion.actionability === "actionable" && conclusion.data_status !== "complete") {
    throw fail("降级报告不得标注为可用于决策");
  }
  return {
    text: conclusion.text,
    actionability: conclusion.actionability,
    dataStatus: conclusion.data_status,
    degradeReasons,
    newsConclusionRefs,
    generatorVersion: conclusion.generator_version
  };
}

function projectExplanation(status, value) {
  if (!(status in EXPLANATION_STATUS)) throw fail("explanation_status 不受支持");
  const present = value !== undefined && value !== null;
  if (status === "complete") {
    const explanation = requireObject(value, "explanation");
    if (!nonEmptyString(explanation.text)) throw fail("explanation.text 必须是非空文本");
    if (!nonEmptyString(explanation.authority)) throw fail("explanation.authority 必须非空");
    return {
      text: explanation.text,
      providerId: explanation.provider_id,
      modelRequested: explanation.model_requested,
      modelActual: explanation.model_actual,
      authority: explanation.authority
    };
  }
  if (present) throw fail("解释状态为 " + status + " 时不得携带解释正文");
  return null;
}

function projectRisk(value) {
  const risk = requireObject(value, "risk_decision");
  if (!(risk.status in RISK_STATUS)) throw fail("risk_decision.status 不受支持");
  if (!nonEmptyString(risk.decision_id)) throw fail("risk_decision.decision_id 必须非空");
  parseISO(risk.system_as_of, "risk_decision.system_as_of");
  const reasons = Array.isArray(risk.reasons) ? risk.reasons : [];
  const mappedReasons = reasons.map((reason) => {
    const item = requireObject(reason, "risk_decision.reasons[]");
    if (!nonEmptyString(item.code)) throw fail("风险原因缺少 code");
    return { code: item.code, safeMessage: nonEmptyString(item.safe_message) ? item.safe_message : "" };
  });
  return { status: risk.status, decisionId: risk.decision_id, reasons: mappedReasons };
}

function projectSources(value) {
  const sources = requireObject(value, "sources");
  return {
    evidenceRefs: stringList(sources.evidence_refs, "sources.evidence_refs"),
    claimRefs: stringList(sources.claim_refs, "sources.claim_refs"),
    quantResultRefs: stringList(sources.quant_result_refs, "sources.quant_result_refs")
  };
}

export function projectReportView(response) {
  const envelope = requireObject(response, "完整报告响应");
  if (envelope.schema_version !== "1.0.0") throw fail("完整报告包络版本必须是 1.0.0");
  if (!nonEmptyString(envelope.run_ref)) throw fail("完整报告包络缺少 run_ref");
  if (!nonEmptyString(envelope.result_ref)) throw fail("完整报告包络缺少 result_ref");
  if (envelope.result_schema_version !== "2.1.0") throw fail("仅支持 run-result 2.1.0");
  const report = requireObject(envelope.report, "report");
  if (report.schema_version !== "2.1.0") throw fail("report.schema_version 必须是 2.1.0");
  if (report.run_ref !== envelope.run_ref) throw fail("report 与包络的 run_ref 不一致");
  parseISO(report.system_as_of, "report.system_as_of");
  const conclusion = projectConclusion(report.conclusion);
  const explanation = projectExplanation(report.explanation_status, report.explanation);
  const risk = projectRisk(report.risk_decision);
  const sources = projectSources(report.sources);
  const limitations = stringList(report.limitations, "report.limitations");
  const newsItems = report.news_items;
  const newsClaims = report.news_claims;
  const quantDetails = report.quant_details;
  if (!Array.isArray(newsItems) || !Array.isArray(newsClaims) || !Array.isArray(quantDetails)) {
    throw fail("报告新闻、结论和量化详情必须是数组");
  }
  return {
    isFullReport: true,
    // rawReport 保留已校验的原始载荷，供复制/下载使用；页面渲染只读视图字段。
    rawReport: report,
    runRef: envelope.run_ref,
    resultRef: envelope.result_ref,
    resultSchemaVersion: envelope.result_schema_version,
    systemAsOf: report.system_as_of,
    conclusion,
    explanation,
    explanationStatus: report.explanation_status,
    risk,
    sources,
    newsItems,
    newsClaims,
    quantDetails,
    limitations
  };
}

function display(value) {
  if (value === null || value === undefined || value === "") return "—";
  if (Array.isArray(value)) return value.length ? value.join("、") : "无";
  return String(value);
}

function appendMetrics(document, parent, view) {
  const metrics = [
    ["报告性质", "完整研究报告"],
    ["可执行性", ACTIONABILITY[view.conclusion.actionability]],
    ["数据状态", DATA_STATUS[view.conclusion.dataStatus]],
    ["风险结论", RISK_STATUS[view.risk.status]],
    ["解释状态", EXPLANATION_STATUS[view.explanationStatus]]
  ];
  for (const [label, value] of metrics) {
    const card = document.createElement("div");
    card.className = "task-result-metric";
    const caption = document.createElement("small");
    caption.textContent = label;
    const amount = document.createElement("strong");
    amount.textContent = display(value);
    card.append(caption, amount);
    parent.append(card);
  }
}

function appendSection(document, root, title, lines) {
  const section = document.createElement("section");
  section.className = "analysis-result-block";
  const heading = document.createElement("h3");
  heading.textContent = title;
  section.append(heading);
  for (const [label, value] of lines) {
    const paragraph = document.createElement("p");
    paragraph.textContent = label ? label + "：" + value : value;
    section.append(paragraph);
  }
  root.append(section);
}

export function renderRunReportView({ document, view, runStatusLabel }) {
  if (!view || view.isFullReport !== true) throw fail("拒绝渲染非完整报告视图");
  const metricRoot = document.querySelector("#task-result-metrics");
  const root = document.querySelector("#task-result-structured");
  const note = document.querySelector("#task-result-note");
  metricRoot.replaceChildren();
  root.replaceChildren();
  if (note) {
    note.textContent = view.conclusion.actionability === "actionable"
      ? "完整研究报告：数据完整且风险结论通过，可用于决策。"
      : "完整研究报告：仅供研究参考，不得作为交易信号。";
  }
  appendMetrics(document, metricRoot, view);

  appendSection(document, root, "结论", [
    ["", view.conclusion.text],
    ["生成规则", view.conclusion.generatorVersion]
  ]);
  if (view.conclusion.degradeReasons.length) {
    appendSection(document, root, "降级原因", view.conclusion.degradeReasons.map((item) => ["", item]));
  }
  if (view.explanation) {
    appendSection(document, root, "解释（非权威）", [
      ["", view.explanation.text],
      ["模型", display(view.explanation.modelActual || view.explanation.modelRequested) + " · " + display(view.explanation.providerId)]
    ]);
  } else {
    appendSection(document, root, "解释（非权威）", [
      ["", "本次未生成解释：" + EXPLANATION_STATUS[view.explanationStatus]]
    ]);
  }
  const riskLines = [["结论", RISK_STATUS[view.risk.status]]];
  if (view.risk.reasons.length) {
    riskLines.push(["原因", view.risk.reasons.map((reason) => reason.code + (reason.safeMessage ? "（" + reason.safeMessage + "）" : "")).join("、")]);
  }
  appendSection(document, root, "风险结论", riskLines);
  if (view.newsItems.length) {
    const lines = [];
    for (const item of view.newsItems) {
      lines.push(["新闻", display(item.title) + "｜" + display(item.publisher_name) + "｜" + display(item.published_at)]);
      lines.push(["证据", item.evidence_id + "｜内容级别：" + display(item.content_level) + "｜质量：" + display(item.quality_status)]);
      lines.push(["内容", item.content_excerpt || "来源未提供可用摘要或正文；当前仅展示授权元数据。"]);
    }
    appendSection(document, root, "新闻事实", lines);
  }
  if (view.newsClaims.length) {
    appendSection(document, root, "新闻结论", view.newsClaims.map((claim) => [
      claim.claim_id + " · " + display(claim.epistemic_type),
      claim.statement + "（支持证据：" + display(claim.supporting_evidence_refs) + "；反向证据：" + display(claim.contradicting_evidence_refs) + "）"
    ]));
  }
  if (view.quantDetails.length) {
    const lines = [];
    for (const item of view.quantDetails) {
      lines.push([item.result_type + " · " + item.result_id, "日期：" + display(item.trade_date) + "｜状态：" + display(item.result_status) + "｜质量：" + display(item.quality_status)]);
      lines.push(["指标数据", JSON.stringify(item.payload, null, 2)]);
    }
    appendSection(document, root, "量化结果", lines);
  }
  appendSection(document, root, "来源引用", [
    ["新闻结论", String(view.conclusion.newsConclusionRefs.length) + " 条"],
    ["证据", String(view.sources.evidenceRefs.length) + " 条"],
    ["量化结果", String(view.sources.quantResultRefs.length) + " 条"],
    ["分析时点", view.systemAsOf],
    ["报告引用", view.resultRef]
  ]);
  appendSection(document, root, "限制清单", view.limitations.length
    ? view.limitations.map((item) => ["", item])
    : [["", "无"]]);
  return view;
}
