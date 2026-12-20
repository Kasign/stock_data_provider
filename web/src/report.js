function escapeMarkdownText(value) {
  return String(value)
    .replace(/\r?\n/g, " / ")
    .replace(/\\/g, "\\\\")
    .replace(/([\x60*_{}\[\]|<>~])/g, "\\$1");
}

function inlineJson(value) {
  const serialized = JSON.stringify(value);
  if (serialized === undefined) return "未报告";
  const longestTicks = [...serialized.matchAll(/\x60+/g)]
    .reduce((longest, match) => Math.max(longest, match[0].length), 0);
  const fence = "\x60".repeat(longestTicks + 1);
  return fence + serialized + fence;
}

function valueText(value) {
  if (value === null || value === undefined || value === "") return "未报告";
  if (typeof value === "boolean") return value ? "是" : "否";
  if (typeof value === "object") {
    try {
      return inlineJson(value);
    } catch {
      return escapeMarkdownText(String(value));
    }
  }
  return escapeMarkdownText(value);
}

function collectionCount(value) {
  return Array.isArray(value) ? String(value.length) : "未报告";
}

function pushFields(lines, record, fields) {
  fields.forEach(([label, key]) => lines.push("- " + label + "：" + valueText(record ? record[key] : undefined)));
}

function pushCollection(lines, title, values, fields, getTitle) {
  lines.push("", "## " + title, "");
  if (values === null || values === undefined) {
    lines.push("本次 Run 未报告相关数据（字段缺失或 null）。");
    return;
  }
  if (!Array.isArray(values)) {
    lines.push("本次 Run 返回的集合格式无效，未展示。");
    return;
  }
  if (values.length === 0) {
    lines.push("本次 Run 明确返回空集合。");
    return;
  }
  values.forEach((item, index) => {
    const itemTitle = typeof getTitle === "function" ? getTitle(item, index) : title + " " + (index + 1);
    lines.push("### " + valueText(itemTitle));
    pushFields(lines, item, fields);
    lines.push("");
  });
}

function pushResearchflowCollection(lines, title, values, fields, getTitle) {
  lines.push("", "## " + title, "");
  if (!Array.isArray(values)) {
    lines.push("服务端未返回有效集合。");
    return;
  }
  if (!values.length) {
    lines.push("本次 Run 明确返回空集合。");
    return;
  }
  values.forEach((item, index) => {
    const itemTitle = typeof getTitle === "function" ? getTitle(item, index) : title + " " + (index + 1);
    lines.push("### " + valueText(itemTitle));
    pushFields(lines, item, fields);
    lines.push("");
  });
}


function buildResearchflowDiagnosticMarkdown(report) {
  const summary = report.result_summary || {};
  const lines = [
    "# A 股研究执行诊断报告", "",
    "- Run ID：" + valueText(report.run_ref),
    "- Run 状态：" + valueText(report.run_status),
    "- 终止原因：" + valueText(report.termination_reason),
    "- 报告版本：" + valueText(report.schema_version),
    "- 原因代码：" + valueText(report.report_diagnostic?.reason_code),
    "- 诊断说明：" + valueText(report.report_diagnostic?.message),
    "",
    "> 这是执行诊断报告，不是完整研究报告。未生成的研究结论和 RiskDecision 不代表通过，也不构成交易建议。",
    "", "## 执行摘要", ""
  ];
  pushFields(lines, summary, [
    ["Stage 覆盖率", "coverage"], ["质量状态", "quality_status"],
    ["可操作性状态", "actionability_status"], ["Stage Outcomes", "stage_outcomes"],
    ["缺失 Stage", "missing_stage_codes"], ["降级 Stage", "degraded_stage_codes"],
    ["阻断 Stage", "blocked_stage_codes"], ["排除 Stage", "excluded_stages"],
    ["Risk Gate Decisions", "risk_gate_decisions"], ["汇总原因", "reason_codes"]
  ]);
  return lines.join("\\n") + "\\n";
}

function buildResearchflowReportMarkdown(report) {
  if (report.report_status === "diagnostic") return buildResearchflowDiagnosticMarkdown(report);
  const conclusion = report.conclusion || {};
  const risk = report.risk_decision || {};
  const explanation = report.explanation || {};
  const sources = report.sources || {};
  const lines = [
    "# A 股研究报告", "",
    "- Run ID：" + valueText(report.run_ref),
    "- 分析时点：" + valueText(report.system_as_of),
    "- 报告版本：" + valueText(report.schema_version),
    "- 解释状态：" + valueText(report.explanation_status),
    "",
    "> 本报告根据服务端持久化的 Researchflow 结构化报告生成。LLM 解释为非权威内容；Risk 与规则结论以服务端确定性结果为准。本报告不构成交易建议。",
    "", "## 核心结论", "",
    "- 结论：" + valueText(conclusion.text),
    "- 可操作性：" + valueText(conclusion.actionability),
    "- 数据状态：" + valueText(conclusion.data_status),
    "- 生成规则：" + valueText(conclusion.generator_version),
    "- 降级原因：" + valueText(conclusion.degrade_reasons),
    "", "## 大模型综合解释", ""
  ];
  if (report.explanation_status === "complete" && explanation.text) {
    lines.push(valueText(explanation.text));
    lines.push("", "- Provider：" + valueText(explanation.provider_id));
    lines.push("- 请求模型：" + valueText(explanation.model_requested));
    lines.push("- 实际模型：" + valueText(explanation.model_actual));
    lines.push("- 模型版本：" + valueText(explanation.model_version));
    lines.push("- 响应引用：" + valueText(explanation.response_id));
  } else {
    lines.push("本次没有可用的模型解释正文。状态：" + valueText(report.explanation_status) + "。");
  }
  if (report.explanation_failure) {
    lines.push("", "### LLM 解释失败诊断", "");
    pushFields(lines, report.explanation_failure, [
      ["原因代码", "reason_code"], ["说明", "safe_message"], ["Provider", "provider_id"],
      ["模型", "model_id"], ["请求 ID", "request_id"], ["Gateway 请求 ID", "gateway_request_id"],
      ["上游请求 ID", "upstream_request_id"], ["HTTP 状态", "http_status"],
      ["响应状态", "response_status"], ["错误类型", "error_kind"], ["错误代码", "error_code"],
      ["是否可重试", "retryable"], ["重试等待秒数", "retry_after_seconds"],
      ["上下文状态", "context_status"], ["耗时毫秒", "duration_ms"], ["超时预算毫秒", "timeout_budget_ms"]
    ]);
  }
  lines.push("", "## 风险结论", "");
  lines.push("- 决策：" + valueText(risk.status));
  lines.push("- 决策 ID：" + valueText(risk.decision_id));
  lines.push("- 规则集版本：" + valueText(risk.rule_set_version));
  lines.push("- 分析时点：" + valueText(risk.system_as_of));
  lines.push("- 评估时间：" + valueText(risk.evaluated_at));
  lines.push("- 输入引用：" + valueText(risk.input_refs));
  pushResearchflowCollection(lines, "风险原因", risk.reasons, [
    ["原因代码", "code"], ["严重程度", "severity"], ["状态", "status"], ["说明", "safe_message"],
    ["观测值", "observed_value"], ["预期范围", "expected_range"], ["规则引用", "rule_ref"],
    ["证据引用", "evidence_refs"], ["处理建议代码", "remediation_code"], ["缺失事实", "missing_facts"]
  ], (item, index) => item.code || ("风险原因 " + (index + 1)));
  pushResearchflowCollection(lines, "新闻事实与证据", report.news_items, [
    ["Evidence ID", "evidence_id"], ["标题", "title"], ["来源", "publisher_name"],
    ["News ID", "news_id"], ["Source Ref", "source_ref"],
    ["来源域名", "publisher_domain"], ["发布时间", "published_at"], ["可见时间", "available_at"],
    ["原文链接", "canonical_url"],
    ["内容级别", "content_level"], ["摘要/正文摘录", "content_excerpt"],
    ["质量状态", "quality_status"], ["时间可验证性", "availability_status"],
    ["限制", "limitations"]
  ], (item, index) => item.title || ("新闻 " + (index + 1)));
  pushResearchflowCollection(lines, "新闻分析结论", report.news_claims, [
    ["Claim ID", "claim_id"], ["结论性质", "epistemic_type"], ["事实陈述", "statement"],
    ["支持证据", "supporting_evidence_refs"], ["反向证据", "contradicting_evidence_refs"],
    ["限制", "limitations"]
  ], (item, index) => item.claim_id || ("新闻结论 " + (index + 1)));
  pushResearchflowCollection(lines, "量化分析结果", report.quant_details, [
    ["结果 ID", "result_id"], ["结果类型", "result_type"], ["证券", "security_id"], ["交易日期", "trade_date"],
    ["周期", "period"], ["质量状态", "quality_status"], ["结果状态", "result_status"],
    ["输入快照引用", "input_snapshot_refs"], ["指标与数值", "payload"]
  ], (item, index) => item.result_type || ("量化结果 " + (index + 1)));
  lines.push("", "## 数据来源与引用", "");
  pushFields(lines, sources, [
    ["上下文 ID", "context_id"], ["上下文版本", "context_version"],
    ["上下文来源", "context_source_refs"], ["上下文 Evidence 引用", "context_evidence_refs"],
    ["Evidence 引用", "evidence_refs"], ["Claim 引用", "claim_refs"],
    ["Quant 结果引用", "quant_result_refs"], ["Quant 快照引用", "quant_snapshot_refs"]
  ]);
  lines.push("", "## 数据限制", "");
  if (Array.isArray(report.limitations) && report.limitations.length) {
    report.limitations.forEach((item) => lines.push("- " + valueText(item)));
  } else {
    lines.push("服务端未报告额外限制。");
  }
  return lines.join("\n") + "\n";
}

function buildResearchflowResultsMarkdown(view) {
  const lines = [
    "# A 股分析结果（授权领域结果）", "",
    "- Run ID：" + valueText(view.runRef),
    "- 运行状态：" + valueText(view.runStatus),
    "- 资源类型：" + valueText(view.resourceKind),
    "",
    "> 当前内容是已授权的量化领域结果，不是完整研究报告。Risk 明细不会在此视图中展开。",
    "", "## 量化结果", ""
  ];
  if (!Array.isArray(view.items) || !view.items.length) {
    lines.push("本次 Run 没有返回已授权的领域结果。");
  } else {
    view.items.forEach((item, index) => {
      lines.push("### " + valueText(item.resultType) + " · " + (index + 1));
      pushFields(lines, item, [
        ["结果 ID", "resultId"], ["结果状态", "resultStatus"],
        ["质量状态", "qualityStatus"], ["分析时点", "systemAsOf"],
        ["授权引用", "authorizationRef"], ["指标结果", "payload"]
      ]);
      lines.push("");
    });
  }
  return lines.join("\n") + "\n";
}

export function buildRunResultMarkdown(result = {}) {
  if (result && result.isFullReport === false && Array.isArray(result.items)) {
    return buildResearchflowResultsMarkdown(result);
  }
  if (result && result.run_ref) {
    // 报告版本号仅用于展示；结构化字段由实际存在的数据决定，不按版本号拒绝导出。
    return buildResearchflowReportMarkdown(result);
  }
  const request = result.request || {};
  const quality = result.quality || {};
  const market = result.market_state || {};
  const execution = result.execution_assessment || {};
  const lines = [
    "# A 股分析结果", "",
    "- Run ID：" + valueText(result.run_id),
    "- 运行状态：" + valueText(result.status),
    "- 标的：" + valueText(request.symbols),
    "- 任务类型：" + valueText(request.task_type),
    "- 分析市场：" + valueText(request.market_id),
    "- 分析时点：" + valueText(request.as_of),
    "- 开始时间：" + valueText(result.started_at),
    "- 结束时间：" + valueText(result.finished_at), "",
    "> 本文件按服务端返回的结构化结果生成。没有返回的字段会标为“未报告”；本报告不构成交易建议。",
    "", "## 结果摘要", "",
    "- 核心质量门禁：" + valueText(quality.core_pass),
    "- 是否部分数据：" + valueText(quality.partial),
    "- 市场状态：" + valueText(market.regime),
    "- 因子记录数：" + collectionCount(result.factors),
    "- 候选信号数：" + collectionCount(result.signals),
    "- 交易计划数：" + collectionCount(result.plans),
    "- 警告条数：" + collectionCount(result.warnings),
    "", "## 市场状态", ""
  ];
  pushFields(lines, market, [
    ["状态", "regime"], ["有效时点", "as_of"], ["算法版本", "algorithm_version"],
    ["指标", "metrics"], ["证据", "evidence"]
  ]);
  lines.push("", "## 数据质量与策略门禁", "");
  pushFields(lines, quality, [
    ["核心门禁", "core_pass"], ["是否部分数据", "partial"], ["检查时间", "checked_at"],
    ["策略资格", "strategy_eligible"], ["策略阻断原因", "strategy_blockers"],
    ["质量策略版本", "policy_version"], ["质量问题", "issues"]
  ]);
  pushCollection(lines, "分析因子", result.factors, [
    ["标的", "symbol"], ["因子 ID", "factor_id"], ["因子版本", "factor_version"],
    ["因子值", "value"], ["单位", "unit"], ["有效时点", "as_of"],
    ["输入质量", "input_quality"], ["缺失原因", "missing_reason"], ["证据引用", "evidence_refs"]
  ], (item, index) => item.factor_id || ("因子 " + (index + 1)));
  pushCollection(lines, "候选信号", result.signals, [
    ["信号 ID", "id"], ["标的", "symbol"], ["方向", "direction"],
    ["策略", "strategy_id"], ["策略版本", "strategy_version"], ["信号时间", "signal_at"],
    ["参考价格", "reference_price"], ["有效截止", "valid_until"], ["预期持有天数", "expected_hold_days"],
    ["入场规则", "entry_rule"], ["退出规则", "exit_rule"], ["失效规则", "invalidation_rule"],
    ["证据引用", "evidence_refs"], ["扩展属性", "attributes"]
  ], (item, index) => (item.symbol || "标的未报告") + " · " + (item.direction || "方向未报告") + " · " + (item.strategy_id || ("信号 " + (index + 1))));
  pushCollection(lines, "可交易性检查", result.tradability, [
    ["信号 ID", "signal_id"], ["允许", "allowed"], ["原因", "reasons"],
    ["规则 ID", "rule_ids"], ["规则版本", "rule_refs"]
  ]);
  pushCollection(lines, "风险检查", result.risk, [
    ["信号 ID", "signal_id"], ["允许", "allowed"], ["原因", "reasons"],
    ["规则 ID", "rule_ids"], ["规则版本", "rule_refs"]
  ]);
  pushCollection(lines, "交易计划", result.plans, [
    ["信号 ID", "signal_id"], ["标的", "symbol"], ["方向", "side"], ["数量", "quantity"],
    ["参考价格", "reference_price"], ["止损价", "stop_price"], ["目标价", "target_price"],
    ["最早执行时间", "earliest_execute_at"], ["过期时间", "expire_at"],
    ["风险预算", "risk_budget"], ["成本估算", "cost_estimate"], ["规则版本", "rule_version"]
  ], (item, index) => (item.symbol || "标的未报告") + " · " + (item.side || ("计划 " + (index + 1))));
  pushCollection(lines, "计划拒绝原因", result.planning_rejections, [
    ["信号 ID", "signal_id"], ["拒绝原因", "reasons"]
  ]);
  lines.push("", "## 执行评估", "");
  pushFields(lines, execution, [["模型版本", "model_version"], ["执行警告", "warnings"]]);
  pushCollection(lines, "执行订单评估", execution.orders, [
    ["信号 ID", "signal_id"], ["状态", "status"], ["请求数量", "requested_quantity"],
    ["已成交数量", "filled_quantity"], ["剩余数量", "remaining_quantity"], ["原因", "reason"]
  ]);
  if (result.failure) {
    lines.push("", "## 运行失败信息", "");
    pushFields(lines, result.failure, [["错误代码", "code"], ["失败阶段", "stage"], ["消息", "message"]]);
  }
  lines.push("", "## 警告", "");
  if (Array.isArray(result.warnings) && result.warnings.length) result.warnings.forEach((warning) => lines.push("- " + valueText(warning)));
  else lines.push("本次 Run 未返回 warning。");
  return lines.join("\n") + "\n";
}

export function buildRunResultFilename(result = {}, extension = "json", now = new Date()) {
  const runRef = result.run_ref || result.runRef || "";
  if (runRef) {
    const timeValue = result.system_as_of || result.systemAsOf || now.toISOString();
    const compactTime = String(timeValue).slice(0, 19).replace(/[^0-9A-Za-z]/g, "-");
    const safeRunRef = String(runRef).replace(/[^0-9A-Za-z.-]+/g, "_").slice(0, 80);
    const suffix = String(extension).replace(/^\.+/, "").replace(/[^a-zA-Z0-9]/g, "") || "txt";
    return "researchflow-" + safeRunRef + "-" + compactTime + "." + suffix;
  }
  const symbols = Array.isArray(result.request?.symbols) ? result.request.symbols : [];
  const label = (symbols.join("-") || "analysis").replace(/[^0-9A-Za-z.-]+/g, "_").slice(0, 80);
  const timeValue = result.request?.as_of || result.started_at || now.toISOString();
  const compactTime = String(timeValue).slice(0, 19).replace(/[^0-9A-Za-z]/g, "-");
  const suffix = String(extension).replace(/^\.+/, "").replace(/[^a-zA-Z0-9]/g, "") || "txt";
  return label + "-" + compactTime + "." + suffix;
}
