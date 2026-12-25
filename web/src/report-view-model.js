// 完整报告视图模型：负责结构校验、字段投影和引用索引，不操作 DOM。
import { buildReportReferenceIndex } from "./report-reference-index.js";
//
// 边界：本模块只接受 /runs/{ref}/result 返回的完整报告包络，且 `report` 必须符合 2.5.0 的 complete 或 diagnostic 形态。它与 researchflow-result-view.js 的
// 授权领域结果视图互斥：完整报告展示结论与 Risk，诊断报告只展示真实执行摘要，不生成结论。
// 任何结构不合约的响应一律
// fail-closed 拒绝，不做“尽力渲染”。

export const ACTIONABILITY = Object.freeze({ actionable: "当前模板门禁通过", research_only: "仅供研究参考" });
export const DATA_STATUS = Object.freeze({ complete: "完整", degraded: "降级" });
export const RISK_STATUS = Object.freeze({ pass: "通过", reject: "拒绝", unknown: "未知" });
export const EXPLANATION_STATUS = Object.freeze({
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

// 日期级发布时间只保留年月日，不能转换成零点时间冒充精确时刻。
function parseDateOnly(value, label) {
  if (!nonEmptyString(value) || !/^\d{4}-\d{2}-\d{2}$/.test(value)) {
    throw fail(label + " 必须是 YYYY-MM-DD 日期");
  }
  const parsed = new Date(value + "T00:00:00Z");
  if (Number.isNaN(parsed.getTime()) || parsed.toISOString().slice(0, 10) !== value) {
    throw fail(label + " 不是有效日期");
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
      if (explanation[field] !== undefined && explanation[field] !== null && typeof explanation[field] !== "string") {
        throw fail("explanation." + field + " 类型无效");
      }
    }
    if (explanation.authority !== "non_authoritative") throw fail("explanation.authority 必须是 non_authoritative");
    return {
      text: explanation.text,
      providerId: explanation.provider_id || "",
      modelRequested: explanation.model_requested || "",
      modelActual: explanation.model_actual || "",
      modelVersion: explanation.model_version || "",
      responseId: explanation.response_id || "",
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
  if (!nonEmptyString(sources.context_id)) throw fail("sources.context_id 必须非空");
  if (!Number.isInteger(sources.context_version) || sources.context_version < 1) {
    throw fail("sources.context_version 必须是正整数");
  }
  return {
    contextId: sources.context_id,
    contextVersion: sources.context_version,
    contextSourceRefs: stringList(sources.context_source_refs, "sources.context_source_refs"),
    contextEvidenceRefs: stringList(sources.context_evidence_refs, "sources.context_evidence_refs"),
    evidenceRefs: stringList(sources.evidence_refs, "sources.evidence_refs"),
    claimRefs: stringList(sources.claim_refs, "sources.claim_refs"),
    quantResultRefs: stringList(sources.quant_result_refs, "sources.quant_result_refs"),
    quantSnapshotRefs: stringList(sources.quant_snapshot_refs, "sources.quant_snapshot_refs")
  };
}


function projectDiagnosticReport(envelope, report) {
  if (!["succeeded", "partial", "failed", "cancelled"].includes(report.run_status)) {
    throw fail("diagnostic.run_status 不受支持");
  }
  const diagnostic = requireObject(report.report_diagnostic, "report_diagnostic");
  if (!nonEmptyString(diagnostic.reason_code) || !nonEmptyString(diagnostic.message)) {
    throw fail("report_diagnostic 必须包含原因代码和说明");
  }
  const summary = requireObject(report.result_summary, "result_summary");
  if (!summary.stage_outcomes || typeof summary.stage_outcomes !== "object" || Array.isArray(summary.stage_outcomes)) {
    throw fail("result_summary.stage_outcomes 必须是对象");
  }
  if (!Array.isArray(summary.excluded_stages)) throw fail("result_summary.excluded_stages 必须是数组");
  const excludedStages = summary.excluded_stages.map((item) => {
    const stage = requireObject(item, "result_summary.excluded_stages[]");
    if (!nonEmptyString(stage.stage_code) || !nonEmptyString(stage.reason_code)) {
      throw fail("result_summary.excluded_stages[] 缺少 Stage 或原因代码");
    }
    return stage.stage_code + "（" + stage.reason_code + "）";
  });
  for (const field of ["missing_stage_codes", "degraded_stage_codes", "blocked_stage_codes", "reason_codes"]) {
    stringList(summary[field], "result_summary." + field);
  }
  if (!summary.risk_gate_decisions || typeof summary.risk_gate_decisions !== "object" || Array.isArray(summary.risk_gate_decisions)) {
    throw fail("result_summary.risk_gate_decisions 必须是对象");
  }
  if (typeof summary.coverage !== "number" || !Number.isFinite(summary.coverage) || summary.coverage < 0 || summary.coverage > 1) {
    throw fail("result_summary.coverage 必须是 0 到 1 之间的数字");
  }
  if (!nonEmptyString(summary.quality_status) || !nonEmptyString(summary.actionability_status)) {
    throw fail("result_summary 缺少质量或可操作性状态");
  }
  return {
    isFullReport: true,
    isDiagnosticReport: true,
    rawReport: report,
    runRef: envelope.run_ref,
    resultRef: envelope.result_ref,
    resultSchemaVersion: envelope.result_schema_version ?? report.schema_version ?? null,
    reportStatus: "diagnostic",
    runStatus: report.run_status,
    terminationReason: report.termination_reason || "",
    reportDiagnostic: { reasonCode: diagnostic.reason_code, message: diagnostic.message },
    resultSummary: {
      stageOutcomes: summary.stage_outcomes,
      excludedStages,
      missingStageCodes: summary.missing_stage_codes,
      degradedStageCodes: summary.degraded_stage_codes,
      blockedStageCodes: summary.blocked_stage_codes,
      reasonCodes: summary.reason_codes,
      coverage: summary.coverage,
      qualityStatus: summary.quality_status,
      riskGateDecisions: summary.risk_gate_decisions,
      actionabilityStatus: summary.actionability_status
    }
  };
}

export function projectReportView(response) {
  const envelope = requireObject(response, "完整报告响应");
  // WebUI 只连接当前部署的一个 Server；版本号作为元数据保留，不作为接收门槛。
  if (!nonEmptyString(envelope.run_ref)) throw fail("完整报告包络缺少 run_ref");
  if (!nonEmptyString(envelope.result_ref)) throw fail("完整报告包络缺少 result_ref");
  const report = requireObject(envelope.report, "report");
  if (report.run_ref !== envelope.run_ref) throw fail("report 与包络的 run_ref 不一致");
  if (report.report_status === "diagnostic") return projectDiagnosticReport(envelope, report);
  if (report.report_status !== "complete") throw fail("report.report_status 必须是 complete 或 diagnostic");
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
    const hasPublishedAt = item.published_at !== null && item.published_at !== undefined;
    const hasPublishedDate = nonEmptyString(item.published_date);
    if (hasPublishedAt === hasPublishedDate) {
      throw fail("新闻必须且只能提供 published_at 或 published_date");
    }
    if (hasPublishedAt) parseISO(item.published_at, "news_items[].published_at");
    if (hasPublishedDate) parseDateOnly(item.published_date, "news_items[].published_date");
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
    isDiagnosticReport: false,
    reportStatus: "complete",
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

