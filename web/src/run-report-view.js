// 完整报告视图（SRV-CTR-001 run-report-response-1.0.0 + FLOW-CTR-005 run-result-2.2.0）。
import { buildReportReferenceIndex } from "./report-reference-index.js";
//
// 边界：本模块只接受 /runs/{ref}/result 返回的完整报告包络，且 `report` 必须是
// 2.2.0 形态。它与 researchflow-result-view.js 的降级视图互斥：降级视图只渲染
// 受限领域结果，完整报告视图才渲染结论、风险与限制。任何结构不合约的响应一律
// fail-closed 拒绝，不做“尽力渲染”。

const ACTIONABILITY = Object.freeze({ actionable: "当前模板门禁通过", research_only: "仅供研究参考" });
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
    for (const field of ["provider_id", "model_requested", "model_actual", "model_version", "response_id"]) {
      if (!nonEmptyString(explanation[field])) throw fail("explanation." + field + " 必须非空");
    }
    if (explanation.authority !== "non_authoritative") throw fail("explanation.authority 必须是 non_authoritative");
    return {
      text: explanation.text,
      providerId: explanation.provider_id,
      modelRequested: explanation.model_requested,
      modelActual: explanation.model_actual,
      modelVersion: explanation.model_version,
      responseId: explanation.response_id,
      authority: explanation.authority
    };
  }
  if (present) throw fail("解释状态为 " + status + " 时不得携带解释正文");
  return null;
}

function projectExplanationFailure(status, value) {
  const present = value !== undefined && value !== null;
  if (status !== "failed") {
    if (present) throw fail("非失败解释状态不得携带 explanation_failure");
    return null;
  }
  const failure = requireObject(value, "explanation_failure");
  for (const field of ["reason_code", "safe_message"]) {
    if (!nonEmptyString(failure[field])) throw fail("explanation_failure." + field + " 必须非空");
  }
  for (const field of ["duration_ms", "timeout_budget_ms"]) {
    if (!Number.isInteger(failure[field]) || failure[field] < 0) throw fail("explanation_failure." + field + " 必须是非负整数");
  }
  for (const field of ["provider_id", "model_id", "request_id", "gateway_request_id", "upstream_request_id", "response_status", "error_kind", "error_code", "context_status"]) {
    if (failure[field] !== undefined && failure[field] !== null && typeof failure[field] !== "string") throw fail("explanation_failure." + field + " 类型无效");
  }
  if (failure.http_status !== undefined && (!Number.isInteger(failure.http_status) || failure.http_status < 100 || failure.http_status > 599)) throw fail("explanation_failure.http_status 无效");
  if (failure.retryable !== undefined && typeof failure.retryable !== "boolean") throw fail("explanation_failure.retryable 类型无效");
  if (failure.retry_after_seconds !== undefined && (!Number.isInteger(failure.retry_after_seconds) || failure.retry_after_seconds < 0)) throw fail("explanation_failure.retry_after_seconds 无效");
  return {
    reasonCode: failure.reason_code, safeMessage: failure.safe_message,
    providerId: failure.provider_id || "", modelId: failure.model_id || "", requestId: failure.request_id || "",
    gatewayRequestId: failure.gateway_request_id || "", upstreamRequestId: failure.upstream_request_id || "",
    responseStatus: failure.response_status || "", errorKind: failure.error_kind || "", errorCode: failure.error_code || "",
    httpStatus: failure.http_status ?? null, retryable: failure.retryable ?? null,
    retryAfterSeconds: failure.retry_after_seconds ?? null, contextStatus: failure.context_status || "",
    durationMs: failure.duration_ms, timeoutBudgetMs: failure.timeout_budget_ms
  };
}

function projectRisk(value) {
  const risk = requireObject(value, "risk_decision");
  if (!(risk.status in RISK_STATUS)) throw fail("risk_decision.status 不受支持");
  if (!nonEmptyString(risk.decision_id)) throw fail("risk_decision.decision_id 必须非空");
  parseISO(risk.system_as_of, "risk_decision.system_as_of");
  if (!nonEmptyString(risk.rule_set_version)) throw fail("risk_decision.rule_set_version 必须非空");
  parseISO(risk.evaluated_at, "risk_decision.evaluated_at");
  const reasons = risk.reasons;
  if (!Array.isArray(reasons) || reasons.length === 0) throw fail("risk_decision.reasons 必须是非空数组");
  const mappedReasons = reasons.map((reason) => {
    const item = requireObject(reason, "risk_decision.reasons[]");
    if (!nonEmptyString(item.code)) throw fail("风险原因缺少 code");
    if (!["block", "warn", "info"].includes(item.severity)) throw fail("风险原因 severity 不受支持");
    if (!["triggered", "not_triggered", "unknown"].includes(item.status)) throw fail("风险原因 status 不受支持");
    if (!nonEmptyString(item.safe_message)) throw fail("风险原因缺少 safe_message");
    return {
      code: item.code, severity: item.severity, status: item.status, safeMessage: item.safe_message,
      ruleRef: nonEmptyString(item.rule_ref) ? item.rule_ref : "",
      evidenceRefs: stringList(item.evidence_refs, "risk_decision.reasons[].evidence_refs"),
      observedValue: Object.prototype.hasOwnProperty.call(item, "observed_value") ? item.observed_value : null,
      expectedRange: nonEmptyString(item.expected_range) ? item.expected_range : "",
      remediationCode: nonEmptyString(item.remediation_code) ? item.remediation_code : ""
    };
  });
  return {
    status: risk.status, decisionId: risk.decision_id, ruleSetVersion: risk.rule_set_version,
    evaluatedAt: risk.evaluated_at, systemAsOf: risk.system_as_of,
    inputRefs: stringList(risk.input_refs, "risk_decision.input_refs"), reasons: mappedReasons
  };
}

function projectSources(value) {
  const sources = requireObject(value, "sources");
  const contextVersion = sources.context_version;
  if (contextVersion !== undefined && contextVersion !== null &&
      (!Number.isInteger(contextVersion) || contextVersion < 0)) throw fail("sources.context_version 必须是非负整数");
  return {
    contextId: nonEmptyString(sources.context_id) ? sources.context_id : "",
    contextVersion: contextVersion ?? null,
    contextSourceRefs: stringList(sources.context_source_refs ?? [], "sources.context_source_refs"),
    contextEvidenceRefs: stringList(sources.context_evidence_refs ?? [], "sources.context_evidence_refs"),
    evidenceRefs: stringList(sources.evidence_refs ?? [], "sources.evidence_refs"),
    claimRefs: stringList(sources.claim_refs ?? [], "sources.claim_refs"),
    quantResultRefs: stringList(sources.quant_result_refs ?? [], "sources.quant_result_refs"),
    quantSnapshotRefs: stringList(sources.quant_snapshot_refs ?? [], "sources.quant_snapshot_refs")
  };
}

export function projectReportView(response) {
  const envelope = requireObject(response, "完整报告响应");
  // WebUI 只连接当前部署的一个 Server；版本号作为元数据保留，不作为接收门槛。
  if (!nonEmptyString(envelope.run_ref)) throw fail("完整报告包络缺少 run_ref");
  if (!nonEmptyString(envelope.result_ref)) throw fail("完整报告包络缺少 result_ref");
  const report = requireObject(envelope.report, "report");
  if (report.run_ref !== envelope.run_ref) throw fail("report 与包络的 run_ref 不一致");
  parseISO(report.system_as_of, "report.system_as_of");
  const conclusion = projectConclusion(report.conclusion);
  const explanation = projectExplanation(report.explanation_status, report.explanation);
  const explanationFailure = projectExplanationFailure(report.explanation_status, report.explanation_failure);
  const risk = projectRisk(report.risk_decision);
  if (conclusion.actionability === "actionable" && risk.status !== "pass") {
    throw fail("actionable 报告必须有 RiskDecision pass");
  }
  const sources = projectSources(report.sources);
  const limitations = stringList(report.limitations, "report.limitations");
  if (!Array.isArray(report.news_items) || !Array.isArray(report.news_claims) || !Array.isArray(report.quant_details)) {
    throw fail("报告新闻、结论和量化详情必须是数组");
  }
  const newsItems = report.news_items.map(item => ({ ...requireObject(item, "news_items[]") }));
  const newsClaims = report.news_claims;
  const quantDetails = report.quant_details;
  for (const item of newsItems) {
    requireObject(item, "news_items[]");
    for (const field of ["evidence_id", "news_id", "source_ref", "content_level", "quality_status"]) {
      if (!nonEmptyString(item[field])) throw fail("新闻缺少有效字段：" + field);
    }
    if (typeof item.title !== "string" || typeof item.publisher_name !== "string" ||
        typeof item.publisher_domain !== "string" || typeof item.content_excerpt !== "string") {
      throw fail("新闻文本字段类型无效");
    }
    const rawCanonicalURL = item.canonical_url;
    item.canonical_url = "";
    if (rawCanonicalURL !== undefined && rawCanonicalURL !== null && rawCanonicalURL !== "") {
      if (typeof rawCanonicalURL !== "string") throw fail("新闻原文地址类型无效");
      let parsedURL;
      try { parsedURL = new URL(rawCanonicalURL); } catch { throw fail("新闻原文地址格式无效"); }
      if (!["http:", "https:"].includes(parsedURL.protocol) || !parsedURL.hostname || parsedURL.username || parsedURL.password) {
        throw fail("新闻原文地址协议或主机无效");
      }
      item.canonical_url = parsedURL.href;
    }
    if (item.published_at !== null) parseISO(item.published_at, "news_items[].published_at");
    if (item.available_at !== null) parseISO(item.available_at, "news_items[].available_at");
    if (!["verified", "unverified"].includes(item.availability_status)) throw fail("新闻可见时间状态不受支持");
    stringList(item.limitations, "news_items[].limitations");
  }
  for (const item of newsClaims) {
    requireObject(item, "news_claims[]");
    for (const field of ["claim_id", "statement", "epistemic_type"]) {
      if (!nonEmptyString(item[field])) throw fail("新闻 Claim 缺少有效字段：" + field);
    }
    stringList(item.supporting_evidence_refs, "news_claims[].supporting_evidence_refs");
    stringList(item.contradicting_evidence_refs, "news_claims[].contradicting_evidence_refs");
    stringList(item.limitations, "news_claims[].limitations");
  }
  for (const item of quantDetails) {
    requireObject(item, "quant_details[]");
    if (!nonEmptyString(item.result_id) || !nonEmptyString(item.result_type) ||
        typeof item.security_id !== "string" || typeof item.trade_date !== "string" ||
        typeof item.period !== "string" || !nonEmptyString(item.quality_status) ||
        !nonEmptyString(item.result_status) || !item.payload || typeof item.payload !== "object" || Array.isArray(item.payload)) {
      throw fail("量化详情缺少证券、周期、质量或有效 Payload");
    }
    stringList(item.input_snapshot_refs, "quant_details[].input_snapshot_refs");
  }
  return {
    isFullReport: true,
    // rawReport 保留已校验的原始载荷，供复制/下载使用；页面渲染只读视图字段。
    rawReport: report,
    runRef: envelope.run_ref,
    resultRef: envelope.result_ref,
    resultSchemaVersion: envelope.result_schema_version ?? report.schema_version ?? null,
    systemAsOf: report.system_as_of,
    conclusion,
    explanation,
    explanationStatus: report.explanation_status,
    explanationFailure,
    risk,
    sources,
    newsItems,
    newsClaims,
    quantDetails,
    referenceIndex: buildReportReferenceIndex({ newsItems, newsClaims, risk }),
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
    ["模板门禁状态", ACTIONABILITY[view.conclusion.actionability]],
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

function quantPayloadLines(payload) {
  const lines = [];
  const fields = [
    ["指标代码", "metric_code"], ["指标类型", "indicator_code"], ["因子代码", "factor_code"],
    ["趋势代码", "trend_code"], ["趋势方向", "direction"], ["趋势阶段", "phase"],
    ["趋势强度", "strength"], ["冲突引用", "conflict_refs"], ["下界", "lower_bound"], ["上界", "upper_bound"], ["数值", "value"], ["单位", "unit"],
    ["计算周期", "period"], ["指标状态", "metric_status"], ["样本数", "sample_count"],
    ["数据时点", "system_as_of"], ["质量状态", "quality_status"],
    ["算法版本", "algorithm_version"], ["计算版本", "calculation_version"]
  ];
  for (const [label, key] of fields) {
    if (Object.prototype.hasOwnProperty.call(payload, key)) {
      lines.push([label, payload[key] === null ? "null" : display(payload[key])]);
    }
  }
  for (const key of ["metrics", "evidence_metrics"]) {
    if (Array.isArray(payload[key])) {
      for (const metric of payload[key]) {
        if (!metric || typeof metric !== "object" || Array.isArray(metric)) continue;
        const label = key === "metrics" ? "量化指标" : "趋势依据指标";
        lines.push([label, [
          display(metric.metric_code), "数值：" + display(metric.value),
          "单位：" + display(metric.unit), "周期：" + display(metric.period),
          "状态：" + display(metric.metric_status), "质量：" + display(metric.quality_status),
          "样本数：" + display(metric.sample_count), "计算版本：" + display(metric.calculation_version),
          "下界：" + display(metric.lower_bound), "上界：" + display(metric.upper_bound)
        ].join("｜")]);
      }
    }
  }
  return lines.length ? lines : [["原始 Payload", JSON.stringify(payload, null, 2)]];
}

function appendSection(document, root, title, className = "") {
  const section = document.createElement("section");
  section.className = ["analysis-result-block", "report-section", className].filter(Boolean).join(" ");
  const heading = document.createElement("h3");
  heading.textContent = title;
  section.append(heading);
  const body = document.createElement("div");
  body.className = "report-section-body";
  section.append(body);
  root.append(section);
  return { section, body };
}

function appendField(document, parent, label, value, className = "") {
  const field = document.createElement("div");
  field.className = ["report-field", className].filter(Boolean).join(" ");
  const caption = document.createElement("span");
  caption.className = "report-field-label";
  caption.textContent = label;
  const content = document.createElement("div");
  content.className = "report-field-value";
  content.textContent = display(value);
  field.append(caption, content);
  parent.append(field);
  return field;
}

function appendBadge(document, parent, label, state = "") {
  const badge = document.createElement("span");
  badge.className = ["report-badge", state ? "is-" + state : ""].filter(Boolean).join(" ");
  badge.textContent = label;
  parent.append(badge);
  return badge;
}

function appendRefList(document, parent, label, refs) {
  const group = document.createElement("div");
  group.className = "report-ref-group";
  const heading = document.createElement("strong");
  heading.textContent = label + "（" + refs.length + "）";
  group.append(heading);
  const list = document.createElement("div");
  list.className = "report-ref-list";
  if (refs.length) {
    for (const ref of refs) {
      const item = document.createElement("code");
      item.textContent = ref;
      list.append(item);
    }
  } else {
    const empty = document.createElement("span");
    empty.className = "report-muted";
    empty.textContent = "无引用";
    list.append(empty);
  }
  group.append(list);
  parent.append(group);
}

function appendRelatedReferenceLabels(document, parent, label, values) {
  const field = document.createElement("div");
  field.className = "report-related-references";
  const heading = document.createElement("strong");
  heading.textContent = label;
  const content = document.createElement("p");
  content.className = "report-muted";
  content.textContent = values.length ? [...new Set(values)].join("；") : "未关联";
  field.append(heading, content);
  parent.append(field);
}

function appendKeyValueLines(document, parent, lines) {
  const grid = document.createElement("div");
  grid.className = "report-fields-grid";
  for (const [label, value] of lines) appendField(document, grid, label, value);
  parent.append(grid);
  return grid;
}

export function renderRunReportView({ document, view, runStatusLabel, runSummary = null }) {
  if (!view || view.isFullReport !== true) throw fail("拒绝渲染非完整报告视图");
  const metricRoot = document.querySelector("#task-result-metrics");
  const root = document.querySelector("#task-result-structured");
  const note = document.querySelector("#task-result-note");
  metricRoot.replaceChildren();
  root.replaceChildren();
  if (note) {
    note.textContent = view.conclusion.actionability === "actionable"
      ? "当前模板覆盖的数据完整，且风险门禁通过；这不代表已完成全面投资研究，也不是交易建议。"
      : "当前报告仅供研究参考；请查看数据降级原因、风险门禁和限制清单。";
    note.className = "task-result-note " + (view.conclusion.actionability === "actionable" ? "is-report-actionable" : "is-report-research-only");
  }
  appendMetrics(document, metricRoot, view);

  const conclusion = appendSection(document, root, "研究结论", "report-conclusion");
  const conclusionText = document.createElement("p");
  conclusionText.className = "report-conclusion-text";
  conclusionText.textContent = view.conclusion.text;
  conclusion.body.append(conclusionText);
  const conclusionBadges = document.createElement("div");
  conclusionBadges.className = "report-badge-row";
  appendBadge(document, conclusionBadges, ACTIONABILITY[view.conclusion.actionability],
    view.conclusion.actionability === "actionable" ? "positive" : "warning");
  appendBadge(document, conclusionBadges, "数据" + DATA_STATUS[view.conclusion.dataStatus],
    view.conclusion.dataStatus === "complete" ? "positive" : "warning");
  appendBadge(document, conclusionBadges, "风险" + RISK_STATUS[view.risk.status],
    view.risk.status === "pass" ? "positive" : view.risk.status === "reject" ? "negative" : "warning");
  conclusion.body.append(conclusionBadges);
  appendKeyValueLines(document, conclusion.body, [
    ["生成规则", view.conclusion.generatorVersion],
    ["分析时点（UTC）", view.systemAsOf],
    ["Run 引用", view.runRef],
    ["报告引用", view.resultRef],
    ["结果 Schema", display(view.resultSchemaVersion)]
  ]);

  if (runSummary) {
    const summary = appendSection(document, root, "执行覆盖与质量摘要", "report-run-summary");
    const coverage = Number.isFinite(runSummary.coverage) ? (runSummary.coverage * 100).toFixed(1) + "%" : "未知";
    appendKeyValueLines(document, summary.body, [
      ["模板 Stage 覆盖率", coverage],
      ["质量状态", runSummary.qualityStatus],
      ["可操作性状态", runSummary.actionabilityStatus],
      ["缺失 Stage", runSummary.missingStageCodes],
      ["降级 Stage", runSummary.degradedStageCodes],
      ["阻断 Stage", runSummary.blockedStageCodes],
      ["排除 Stage", (runSummary.excludedStages || []).map(item => item.stageCode + "（" + item.reasonCode + "）")],
      ["风险门禁", Object.entries(runSummary.riskGateDecisions || {}).map(([key, value]) => key + "=" + value)],
      ["汇总原因", runSummary.reasonCodes]
    ]);
    const outcomes = document.createElement("div");
    outcomes.className = "report-stage-list";
    for (const [code, status] of Object.entries(runSummary.stageOutcomes || {})) {
      const row = document.createElement("div");
      row.className = "report-stage-row";
      const name = document.createElement("strong");
      name.textContent = code;
      row.append(name);
      appendBadge(document, row, display(status), status === "succeeded" ? "positive" : status === "degraded" ? "warning" : "muted");
      outcomes.append(row);
    }
    if (outcomes.children.length) summary.body.append(outcomes);
  }

  if (view.conclusion.degradeReasons.length) {
    const degraded = appendSection(document, root, "数据降级原因", "report-degraded");
    for (const reason of view.conclusion.degradeReasons) {
      const item = document.createElement("p");
      item.className = "report-reason-item";
      item.textContent = reason;
      degraded.body.append(item);
    }
  }

  const explanation = appendSection(document, root, "大模型解释（非权威）", "report-explanation");
  if (view.explanation) {
    const text = document.createElement("p");
    text.className = "report-prose";
    text.textContent = view.explanation.text;
    explanation.body.append(text);
    appendKeyValueLines(document, explanation.body, [
      ["Provider", view.explanation.providerId],
      ["请求模型", view.explanation.modelRequested],
      ["实际模型", view.explanation.modelActual],
      ["模型版本", view.explanation.modelVersion],
      ["响应引用", view.explanation.responseId]
    ]);
  } else {
    const status = document.createElement("p");
    status.className = "report-empty-state";
    status.textContent = "本次未生成解释：" + EXPLANATION_STATUS[view.explanationStatus] + "。规则结论和风险判断不依赖这段解释。";
    explanation.body.append(status);
  }
  if (view.explanationFailure) {
    const failure = view.explanationFailure;
    const diagnostic = appendSection(document, root, "LLM 解释失败诊断", "report-diagnostic");
    appendKeyValueLines(document, diagnostic.body, [
      ["原因代码", failure.reasonCode], ["说明", failure.safeMessage],
      ["Provider / Model", [failure.providerId, failure.modelId].filter(Boolean).join(" / ")],
      ["请求 ID", failure.requestId], ["响应状态", failure.responseStatus],
      ["耗时", failure.durationMs + " ms"], ["超时预算", failure.timeoutBudgetMs + " ms"],
      ["Gateway Request ID", failure.gatewayRequestId], ["Upstream Request ID", failure.upstreamRequestId],
      ["错误类型 / 代码", [failure.errorKind, failure.errorCode].filter(Boolean).join(" / ")],
      ["HTTP 状态", failure.httpStatus], ["可重试", failure.retryable], ["Retry-After", failure.retryAfterSeconds],
      ["上下文状态", failure.contextStatus]
    ].filter(([, value]) => value !== "" && value !== null));
  }

  const risk = appendSection(document, root, "风险结论与触发依据", "report-risk");
  const riskHeader = document.createElement("div");
  riskHeader.className = "report-risk-summary";
  appendBadge(document, riskHeader, RISK_STATUS[view.risk.status],
    view.risk.status === "pass" ? "positive" : view.risk.status === "reject" ? "negative" : "warning");
  const decision = document.createElement("span");
  decision.textContent = "规则集 " + view.risk.ruleSetVersion + " · 决策 " + view.risk.decisionId;
  riskHeader.append(decision);
  risk.body.append(riskHeader);
  appendKeyValueLines(document, risk.body, [
    ["分析时点（UTC）", view.risk.systemAsOf],
    ["评估时间（UTC）", view.risk.evaluatedAt],
    ["输入引用", view.risk.inputRefs]
  ]);
  for (const reason of view.risk.reasons) {
    const card = document.createElement("article");
    card.className = "report-reason-card";
    const header = document.createElement("div");
    header.className = "report-reason-heading";
    const title = document.createElement("strong");
    title.textContent = reason.code;
    header.append(title);
    appendBadge(document, header, reason.severity + " · " + reason.status,
      reason.severity === "block" || reason.status === "triggered" ? "negative" :
        reason.severity === "warn" || reason.status === "unknown" ? "warning" : "muted");
    card.append(header);
    const message = document.createElement("p");
    message.className = "report-prose";
    message.textContent = reason.safeMessage;
    card.append(message);
    appendKeyValueLines(document, card, [
      ["观测值", reason.observedValue], ["预期范围", reason.expectedRange],
      ["规则引用", reason.ruleRef], ["证据引用", reason.evidenceRefs],
      ["处理建议代码", reason.remediationCode]
    ]);
    const relatedNews = reason.evidenceRefs.flatMap(ref => view.referenceIndex.newsByEvidenceRef.get(ref) || []);
    appendRelatedReferenceLabels(document, card, "关联新闻", relatedNews.map(item => item.title || item.evidence_id));
    risk.body.append(card);
  }

  if (view.newsItems.length) {
    const news = appendSection(document, root, "新闻事实与原始证据", "report-news");
    for (const item of view.newsItems) {
      const card = document.createElement("article");
      card.className = "report-news-card";
      const title = document.createElement("h4");
      title.textContent = item.title || "未提供新闻标题";
      card.append(title);
      const publisher = document.createElement("p");
      publisher.className = "report-news-publisher";
      publisher.textContent = [item.publisher_name, item.publisher_domain].filter(Boolean).join(" · ") || "来源未提供";
      card.append(publisher);
      const badges = document.createElement("div");
      badges.className = "report-badge-row";
      appendBadge(document, badges, "可见性 " + item.availability_status,
        item.availability_status === "verified" ? "positive" : "warning");
      appendBadge(document, badges, "内容 " + item.content_level, "muted");
      appendBadge(document, badges, "质量 " + item.quality_status,
        item.quality_status === "valid" ? "positive" : "warning");
      card.append(badges);
      appendKeyValueLines(document, card, [
        ["发布时间（UTC）", item.published_at],
        ["可见时间 available_at（UTC）", item.available_at],
        ["Evidence ID", item.evidence_id],
        ["News ID", item.news_id],
        ["Source Ref", item.source_ref]
      ]);
      const relatedClaims = view.referenceIndex.claimsByEvidenceRef.get(item.evidence_id) || [];
      appendRelatedReferenceLabels(document, card, "关联 Claim", relatedClaims.map(claim => claim.claim_id));
      const excerpt = document.createElement("p");
      excerpt.className = "report-news-excerpt";
      excerpt.textContent = item.content_excerpt || "来源未提供可用摘要或正文；当前仅展示授权元数据。";
      card.append(excerpt);
      if (item.limitations.length) {
        const limitations = document.createElement("p");
        limitations.className = "report-inline-limitations";
        limitations.textContent = "限制：" + item.limitations.join("；");
        card.append(limitations);
      }
      news.body.append(card);
      if (item.canonical_url) {
        const link = document.createElement("a");
        link.href = item.canonical_url;
        link.target = "_blank";
        link.rel = "noopener noreferrer";
        link.className = "report-source-link";
        link.textContent = "打开新闻原文";
        news.section.append(link);
      }
    }
  }

  if (view.newsClaims.length) {
    const claims = appendSection(document, root, "新闻结论与证据关联", "report-claims");
    for (const claim of view.newsClaims) {
      const card = document.createElement("article");
      card.className = "report-claim-card";
      const statement = document.createElement("p");
      statement.className = "report-prose";
      statement.textContent = claim.statement;
      card.append(statement);
      appendBadge(document, card, claim.epistemic_type, "muted");
      appendRefList(document, card, "支持证据", claim.supporting_evidence_refs);
      appendRefList(document, card, "反向证据", claim.contradicting_evidence_refs);
      const relatedNews = [...new Set([...claim.supporting_evidence_refs, ...claim.contradicting_evidence_refs])]
        .flatMap(ref => view.referenceIndex.newsByEvidenceRef.get(ref) || []);
      appendRelatedReferenceLabels(document, card, "关联新闻", relatedNews.map(item => item.title || item.evidence_id));
      if (claim.limitations.length) appendField(document, card, "限制", claim.limitations.join("；"));
      const id = document.createElement("small");
      id.className = "report-muted";
      id.textContent = "Claim ID · " + claim.claim_id;
      card.append(id);
      claims.body.append(card);
    }
  }

  if (view.quantDetails.length) {
    const quant = appendSection(document, root, "量化结果明细", "report-quant");
    for (const item of view.quantDetails) {
      const card = document.createElement("article");
      card.className = "report-quant-card";
      const header = document.createElement("div");
      header.className = "report-quant-heading";
      const title = document.createElement("strong");
      title.textContent = item.result_type + " · " + item.security_id;
      header.append(title);
      appendBadge(document, header, item.result_status, item.quality_status === "valid" ? "positive" : "warning");
      card.append(header);
      appendKeyValueLines(document, card, [
        ["结果 ID", item.result_id], ["交易日期", item.trade_date],
        ["计算周期", item.period], ["质量状态", item.quality_status],
        ["输入快照引用", item.input_snapshot_refs]
      ]);
      const payload = quantPayloadLines(item.payload);
      appendKeyValueLines(document, card, payload);
      const rawPayload = document.createElement("details");
      rawPayload.className = "report-raw-payload";
      const rawSummary = document.createElement("summary");
      rawSummary.textContent = "查看完整原始 Payload";
      const rawContent = document.createElement("pre");
      rawContent.textContent = JSON.stringify(item.payload, null, 2);
      rawPayload.append(rawSummary, rawContent);
      card.append(rawPayload);
      quant.body.append(card);
    }
  }

  const sources = appendSection(document, root, "来源与引用索引", "report-sources");
  appendKeyValueLines(document, sources.body, [["Context ID", view.sources.contextId], ["Context Version", view.sources.contextVersion]]);
  appendRefList(document, sources.body, "Context 来源", view.sources.contextSourceRefs);
  appendRefList(document, sources.body, "Context Evidence", view.sources.contextEvidenceRefs);
  appendRefList(document, sources.body, "新闻结论", view.conclusion.newsConclusionRefs);
  appendRefList(document, sources.body, "Evidence", view.sources.evidenceRefs);
  appendRefList(document, sources.body, "Claim", view.sources.claimRefs);
  appendRefList(document, sources.body, "Quant 结果", view.sources.quantResultRefs);
  appendRefList(document, sources.body, "Quant Snapshot", view.sources.quantSnapshotRefs);
  appendField(document, sources.body, "分析时点（UTC）", view.systemAsOf);
  appendField(document, sources.body, "报告引用", view.resultRef);

  const limitations = appendSection(document, root, "报告限制", "report-limitations");
  if (view.limitations.length) {
    for (const item of view.limitations) {
      const line = document.createElement("p");
      line.className = "report-reason-item";
      line.textContent = item;
      limitations.body.append(line);
    }
  } else {
    const empty = document.createElement("p");
    empty.className = "report-empty-state";
    empty.textContent = "报告未声明额外限制。";
    limitations.body.append(empty);
  }
  return view;
}
