// 完整报告视图（SRV-CTR-001 run-report-response-1.0.0 + FLOW-CTR-005 run-result-2.2.0）。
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
  if (envelope.result_schema_version !== "2.4.0") throw fail("仅支持 run-result 2.4.0");
  const report = requireObject(envelope.report, "report");
  if (report.schema_version !== "2.4.0") throw fail("report.schema_version 必须是 2.4.0");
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
  const newsItems = report.news_items.map(item => ({ ...item }));
  const newsClaims = report.news_claims;
  const quantDetails = report.quant_details;
  if (!Array.isArray(newsItems) || !Array.isArray(newsClaims) || !Array.isArray(quantDetails)) {
    throw fail("报告新闻、结论和量化详情必须是数组");
  }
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
    resultSchemaVersion: envelope.result_schema_version,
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
  return section;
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
  }
  appendMetrics(document, metricRoot, view);

  appendSection(document, root, "结论", [
    ["", view.conclusion.text],
    ["生成规则", view.conclusion.generatorVersion]
  ]);
  if (runSummary) {
    const stageLines = Object.entries(runSummary.stageOutcomes || {}).map(([code, status]) => [code, status]);
    appendSection(document, root, "Run 执行覆盖与质量摘要", [
      ["模板 Stage 覆盖率", (runSummary.coverage * 100).toFixed(1) + "%"],
      ["质量状态", display(runSummary.qualityStatus)],
      ["可操作性状态", display(runSummary.actionabilityStatus)],
      ["缺失 Stage", display(runSummary.missingStageCodes)],
      ["降级 Stage", display(runSummary.degradedStageCodes)],
      ["阻断 Stage", display(runSummary.blockedStageCodes)],
      ["排除 Stage", display((runSummary.excludedStages || []).map(item =>
        item.stageCode + "（" + item.reasonCode + "）"))],
      ["风险门禁", display(Object.entries(runSummary.riskGateDecisions || {}).map(([key, value]) => key + "=" + value))],
      ["汇总原因", display(runSummary.reasonCodes)]
    ].concat(stageLines));
  }
  if (view.conclusion.degradeReasons.length) {
    appendSection(document, root, "降级原因", view.conclusion.degradeReasons.map((item) => ["", item]));
  }
  if (view.explanation) {
    appendSection(document, root, "解释（非权威）", [
      ["", view.explanation.text],
      ["模型", display(view.explanation.modelActual || view.explanation.modelRequested) + " · " + display(view.explanation.providerId)],
      ["模型版本", display(view.explanation.modelVersion)],
      ["响应引用", display(view.explanation.responseId)]
    ]);
  } else {
    appendSection(document, root, "解释（非权威）", [
      ["", "本次未生成解释：" + EXPLANATION_STATUS[view.explanationStatus]]
    ]);
  }
  if (view.explanationFailure) {
    const failure = view.explanationFailure;
    const failureLines = [["原因代码", failure.reasonCode], ["说明", failure.safeMessage],
      ["Provider / Model", [failure.providerId, failure.modelId].filter(Boolean).join(" / ")],
      ["请求 ID", failure.requestId], ["响应状态", failure.responseStatus],
      ["耗时", failure.durationMs + " ms"], ["超时预算", failure.timeoutBudgetMs + " ms"]];
    for (const [label, value] of [["Gateway Request ID", failure.gatewayRequestId], ["Upstream Request ID", failure.upstreamRequestId],
      ["错误类型", failure.errorKind], ["错误代码", failure.errorCode], ["HTTP 状态", failure.httpStatus],
      ["可重试", failure.retryable], ["Retry-After", failure.retryAfterSeconds], ["上下文状态", failure.contextStatus]]) {
      if (value !== "" && value !== null) failureLines.push([label, display(value)]);
    }
    appendSection(document, root, "LLM 解释失败诊断", failureLines);
  }
  const riskLines = [
    ["结论", RISK_STATUS[view.risk.status]], ["规则集", view.risk.ruleSetVersion],
    ["评估时间", view.risk.evaluatedAt], ["分析时点", view.risk.systemAsOf],
    ["输入引用", display(view.risk.inputRefs)]
  ];
  for (const reason of view.risk.reasons) {
    riskLines.push([
      reason.code + " · " + reason.severity + " · " + reason.status,
      reason.safeMessage + "；观测值：" + display(reason.observedValue) +
        "；预期范围：" + display(reason.expectedRange) + "；规则引用：" + display(reason.ruleRef) +
        "；证据引用：" + display(reason.evidenceRefs) + "；处理建议：" + display(reason.remediationCode)
    ]);
  }
  appendSection(document, root, "风险结论与触发依据", riskLines);
  if (view.newsItems.length) {
    const lines = [];
    for (const item of view.newsItems) {
      lines.push(["新闻", display(item.title) + "｜" + display(item.publisher_name) + "｜" + display(item.publisher_domain)]);
      lines.push(["证据", item.evidence_id + "｜来源：" + display(item.source_ref) + "｜新闻：" + display(item.news_id)]);
      lines.push(["时间", "发布时间：" + display(item.published_at) + "｜可见时间 available_at：" + display(item.available_at) + "｜可见性：" + display(item.availability_status)]);
      lines.push(["质量", "内容级别：" + display(item.content_level) + "｜质量：" + display(item.quality_status) + "｜限制：" + display(item.limitations)]);
      lines.push(["内容", item.content_excerpt || "来源未提供可用摘要或正文；当前仅展示授权元数据。"]);
    }
    const newsSection = appendSection(document, root, "新闻事实", lines);
    for (const item of view.newsItems) {
      if (!item.canonical_url) continue;
      const link = document.createElement("a");
      link.href = item.canonical_url;
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      link.textContent = "打开新闻原文：" + (item.title || item.news_id);
      newsSection.append(link);
    }
  }
  if (view.newsClaims.length) {
    appendSection(document, root, "新闻结论", view.newsClaims.map((claim) => [
      claim.claim_id + " · " + display(claim.epistemic_type),
      claim.statement + "（支持证据：" + display(claim.supporting_evidence_refs) + "；反向证据：" + display(claim.contradicting_evidence_refs) + "；限制：" + display(claim.limitations) + "）"
    ]));
  }
  if (view.quantDetails.length) {
    const lines = [];
    for (const item of view.quantDetails) {
      lines.push([item.result_type + " · " + item.result_id,
        "证券：" + display(item.security_id) + "｜日期：" + display(item.trade_date) +
        "｜周期：" + display(item.period) + "｜状态：" + display(item.result_status) +
        "｜质量：" + display(item.quality_status)]);
      lines.push(["输入快照", display(item.input_snapshot_refs)]);
      lines.push(...quantPayloadLines(item.payload));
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
