// RunResult DOM 渲染器：只消费已校验的完整/诊断视图模型，不负责 API 和数据契约解析。
import { ACTIONABILITY, DATA_STATUS, RISK_STATUS, EXPLANATION_STATUS, projectReportView } from "./report-view-model.js";
export { projectReportView };

function fail(message) {
  const error = new Error(message);
  error.responseContractError = true;
  return error;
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


function renderDiagnosticReportView({ document, view, runStatusLabel }) {
  const metricRoot = document.querySelector("#task-result-metrics");
  const root = document.querySelector("#task-result-structured");
  const note = document.querySelector("#task-result-note");
  metricRoot.replaceChildren();
  root.replaceChildren();
  if (note) {
    note.textContent = "这是 Run 执行诊断报告，不是完整研究报告；未生成的研究结论和 RiskDecision 不代表通过，也不构成交易建议。";
    note.className = "task-result-note is-report-research-only";
  }
  const metrics = [
    ["报告性质", "执行诊断报告"],
    ["Run 状态", view.runStatus === "cancelled" ? "已取消" : runStatusLabel ? runStatusLabel(view.runStatus) : view.runStatus],
    ["数据质量", view.resultSummary.qualityStatus],
    ["可操作性", view.resultSummary.actionabilityStatus]
  ];
  for (const [label, value] of metrics) {
    const card = document.createElement("div");
    card.className = "task-result-metric";
    const caption = document.createElement("small");
    caption.textContent = label;
    const amount = document.createElement("strong");
    amount.textContent = display(value);
    card.append(caption, amount);
    metricRoot.append(card);
  }
  const reason = appendSection(document, root, "报告生成诊断", "report-diagnostic");
  appendKeyValueLines(document, reason.body, [
    ["原因代码", view.reportDiagnostic.reasonCode],
    ["说明", view.reportDiagnostic.message],
    ["Run 状态", view.runStatus],
    ["终止原因", view.terminationReason],
    ["Run 引用", view.runRef],
    ["报告引用", view.resultRef],
    ["结果 Schema", view.resultSchemaVersion]
  ]);
  const summary = view.resultSummary;
  const coverage = appendSection(document, root, "执行覆盖与质量摘要", "report-run-summary");
  appendKeyValueLines(document, coverage.body, [
    ["Stage 覆盖率", (summary.coverage * 100).toFixed(1) + "%"],
    ["质量状态", summary.qualityStatus],
    ["可操作性状态", summary.actionabilityStatus],
    ["缺失 Stage", summary.missingStageCodes],
    ["降级 Stage", summary.degradedStageCodes],
    ["阻断 Stage", summary.blockedStageCodes],
    ["排除 Stage", summary.excludedStages],
    ["风险门禁记录", summary.riskGateDecisions],
    ["汇总原因", summary.reasonCodes]
  ]);
  const outcomes = appendSection(document, root, "Stage 执行结果", "report-stage-outcomes");
  for (const [code, status] of Object.entries(summary.stageOutcomes)) {
    const row = document.createElement("div");
    row.className = "report-stage-row";
    const name = document.createElement("strong");
    name.textContent = code;
    row.append(name);
    appendBadge(document, row, display(status), status === "succeeded" ? "positive" : status === "degraded" ? "warning" : "muted");
    outcomes.body.append(row);
  }
  return view;
}

export function renderRunReportView({ document, view, runStatusLabel, runSummary = null }) {
  if (!view || view.isFullReport !== true) throw fail("拒绝渲染非完整报告视图");
  if (view.isDiagnosticReport === true) return renderDiagnosticReportView({ document, view, runStatusLabel });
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
        item.published_at !== null
          ? ["发布时间（UTC）", item.published_at]
          : ["发布时间（仅日期）", item.published_date + "（未提供具体时刻）"],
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
  appendRefList(document, sources.body, "量化结果", view.sources.quantResultRefs);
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
