// Researchflow 降级结果渲染器（SRV-CTR-001 1.3.0 authorized_domain_results）。
//
// 严格边界：输入必须是 researchflow-flow.js 的 projectResultsView 输出（降级视图）。
// 本渲染器绝不把授权领域结果伪装成完整研究报告：显式标注“非完整研究报告”，
// risk 项只渲染状态、不渲染 payload。任何完整报告视图都 fail-closed 拒绝。

const RESULT_LABELS = Object.freeze({
  indicator: "指标",
  factor: "因子",
  trend: "趋势",
  risk: "风险",
  factor_research: "单日横截面因子研究",
  factor_research_series: "多日期因子研究"
});

function fail(message) {
  const error = new Error(message);
  error.responseContractError = true;
  return error;
}

function displayValue(value) {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "boolean") return value ? "是" : "否";
  if (Array.isArray(value)) return value.length ? value.map(displayValue).join("、") : "无";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function validateView(view) {
  if (!view || typeof view !== "object" || Array.isArray(view)) throw fail("降级结果视图无效");
  if (view.isFullReport !== false) throw fail("拒绝完整报告视图：本渲染器只接受降级领域结果");
  if (view.resourceKind !== "authorized_domain_results") throw fail("resource_kind 必须是 authorized_domain_results");
  if (typeof view.runRef !== "string" || !view.runRef.trim()) throw fail("降级结果视图缺少 runRef");
  if (!Array.isArray(view.items)) throw fail("降级结果视图缺少 items");
  for (const item of view.items) {
    if (!item || typeof item !== "object") throw fail("结果项结构无效");
    if (!(item.resultType in RESULT_LABELS)) throw fail("结果项类型不受支持");
    if (item.resultType === "risk") {
      if (item.hasPayload === true || item.payload !== undefined) throw fail("risk 项不得携带 payload");
    } else {
      if (item.hasPayload !== true) throw fail("因子研究结果项缺少 payload");
      if (!item.payload || typeof item.payload !== "object" || Array.isArray(item.payload)) {
        throw fail("payload 必须是对象");
      }
    }
  }
}

function resultSummary(item) {
  if (item.resultType === "risk") return "仅状态（无明细）";
  const payload = item.payload;
  if (item.resultType === "factor_research") {
    return payload.factor_code + " · Rank IC " + displayValue(payload.rank_ic) +
      " · 样本 " + displayValue(payload.sample_count) +
      " · 分层 " + displayValue(payload.group_return_status);
  }
  if (item.resultType === "factor_research_series") {
    return payload.factor_code + " · 决策日 " + displayValue(payload.decision_count) +
      " · 有效 IC " + displayValue(payload.ic_series?.sample_count);
  }
  const code = payload.indicator_code ?? payload.factor_code ?? payload.direction ?? payload.result_code;
  const value = payload.value ?? payload.strength ?? payload.score ?? payload.signal;
  if (code !== undefined && value !== undefined) return code + " = " + displayValue(value);
  if (code !== undefined) return displayValue(code);
  if (value !== undefined) return displayValue(value);
  return "已授权";
}

function appendCard(document, parent, item) {
  const card = document.createElement("article");
  card.className = "analysis-result-card";
  const heading = document.createElement("div");
  heading.className = "analysis-result-card-heading";
  const title = document.createElement("strong");
  title.textContent = RESULT_LABELS[item.resultType] + "结果";
  heading.append(title);
  const badge = document.createElement("span");
  badge.className = "analysis-result-badge";
  badge.textContent = item.resultStatus || "未报告";
  heading.append(badge);
  card.append(heading);
  const fields = document.createElement("dl");
  fields.className = "analysis-result-fields";
  const pairs = [
    ["摘要", resultSummary(item)],
    ["质量状态", displayValue(item.qualityStatus)],
    ["分析时点", displayValue(item.systemAsOf)],
    ["授权引用", displayValue(item.authorizationRef)],
    ["结果 ID", displayValue(item.resultId)]
  ];
  for (const [label, value] of pairs) {
    const term = document.createElement("dt");
    term.textContent = label;
    const description = document.createElement("dd");
    description.textContent = displayValue(value);
    fields.append(term, description);
  }
  card.append(fields);
  parent.append(card);
}

export function renderResearchflowResultsView({ document, view, runStatusLabel, runStatus = "", runSummary = null }) {
  validateView(view);

  const metricRoot = document.querySelector("#task-result-metrics");
  const root = document.querySelector("#task-result-structured");
  const note = document.querySelector("#task-result-note");
  metricRoot.replaceChildren();
  root.replaceChildren();

  if (note) {
    note.textContent = "授权领域结果（非完整研究报告）。完整报告需另行授权与生成。";
  }

  const metrics = [
    ["运行状态", typeof runStatusLabel === "function" ? runStatusLabel(runStatus) : displayValue(runStatus)],
    ["结果项数", String(view.items.length)],
    ["资源类型", view.resourceKind],
    ["报告性质", "非完整研究报告"]
  ];
  for (const [label, value] of metrics) {
    const card = document.createElement("div");
    card.className = "task-result-metric";
    const caption = document.createElement("small");
    caption.textContent = label;
    const amount = document.createElement("strong");
    amount.textContent = displayValue(value);
    card.append(caption, amount);
    metricRoot.append(card);
  }

  const overview = document.createElement("section");
  overview.className = "analysis-result-block";
  const heading = document.createElement("h3");
  heading.textContent = "授权领域结果 · 非完整研究报告";
  overview.append(heading);
  const meta = document.createElement("p");
  meta.textContent = "Run 引用 " + view.runRef + " · 资源类型 " + view.resourceKind;
  overview.append(meta);
  const grid = document.createElement("div");
  grid.className = "analysis-result-grid";
  overview.append(grid);

  if (!view.items.length) {
    const empty = document.createElement("div");
    empty.className = "analysis-result-empty";
    empty.textContent = "暂无已授权的领域结果。Run 可能尚未完成，或结果未通过当前授权策略。";
    grid.append(empty);
  } else {
    for (const item of view.items) appendCard(document, grid, item);
  }
  root.append(overview);
  if (runSummary) {
    const summary = document.createElement("section");
    summary.className = "analysis-result-block";
    const summaryHeading = document.createElement("h3");
    summaryHeading.textContent = "Run 执行覆盖与质量摘要";
    summary.append(summaryHeading);
    const lines = [
      ["模板 Stage 覆盖率", (runSummary.coverage * 100).toFixed(1) + "%"],
      ["质量状态", displayValue(runSummary.qualityStatus)],
      ["可操作性状态", displayValue(runSummary.actionabilityStatus)],
      ["缺失 Stage", displayValue(runSummary.missingStageCodes)],
      ["降级 Stage", displayValue(runSummary.degradedStageCodes)],
      ["阻断 Stage", displayValue(runSummary.blockedStageCodes)],
      ["风险门禁", displayValue(Object.entries(runSummary.riskGateDecisions || {}).map(([key, value]) => key + "=" + value))],
      ["汇总原因", displayValue(runSummary.reasonCodes)]
    ];
    for (const [label, value] of lines) {
      const line = document.createElement("p");
      line.textContent = label + "：" + value;
      summary.append(line);
    }
    root.append(summary);
  }
}


// 策略评估是独立的 Researchflow Stage Output，不属于 authorized_domain_results。

function appendDataTable(document, parent, headers, rows, emptyText) {
  const wrapper = document.createElement("div");
  wrapper.className = "table-scroll";
  const table = document.createElement("table");
  const head = document.createElement("thead");
  const headerRow = document.createElement("tr");
  for (const label of headers) {
    const cell = document.createElement("th");
    cell.textContent = label;
    headerRow.append(cell);
  }
  head.append(headerRow);
  table.append(head);
  const body = document.createElement("tbody");
  if (!rows.length) {
    const row = document.createElement("tr");
    const cell = document.createElement("td");
    cell.colSpan = headers.length;
    cell.className = "table-empty";
    cell.textContent = emptyText;
    row.append(cell);
    body.append(row);
  } else {
    for (const values of rows) {
      const row = document.createElement("tr");
      for (const value of values) {
        const cell = document.createElement("td");
        cell.textContent = displayValue(value);
        row.append(cell);
      }
      body.append(row);
    }
  }
  table.append(body);
  wrapper.append(table);
  parent.append(wrapper);
}

/** 从服务端 Stage Output 渲染可复核的日线回测结果，不推算未返回的绩效指标。 */
export function renderDailyBacktestView({ document, view }) {
  if (!view || typeof view !== "object" || !view.result || !Array.isArray(view.result.daily) ||
      !Array.isArray(view.result.trades) || !Array.isArray(view.result.decision_outcomes)) {
    throw fail("日线回测结果视图无效");
  }
  const root = document.querySelector("#task-result-structured");
  if (!root) return;
  const section = document.createElement("section");
  section.className = "analysis-result-block daily-backtest-result";
  const heading = document.createElement("h3");
  heading.textContent = "日线回测结果 · " + view.symbol;
  section.append(heading);
  const meta = document.createElement("p");
  meta.textContent = "策略 " + view.strategyRef + " v" + view.strategyVersion +
    " · " + view.startDate + " 至 " + view.endDate + " · 输入质量 " + view.qualityStatus;
  section.append(meta);
  const evidence = document.createElement("p");
  evidence.textContent = "快照 " + view.snapshotRef + " · Manifest " + view.manifestFingerprint +
    " · Payload " + view.payloadFingerprint +
    " · 来源 " + view.sources.map(source => source.source_ref + "@" + (source.provider_interface_version || "版本未知")).join("、");
  section.append(evidence);
  const coverage = view.coverageEvidence;
  const coverageText = document.createElement("p");
  coverageText.textContent = "覆盖口径 " + coverage.coverage_basis +
    " · 预期交易日 " + displayValue(coverage.expected_trading_days) +
    " · 请求上限 " + displayValue(coverage.requested_limit) +
    " · 最低样本 " + displayValue(coverage.minimum_required_bars) +
    " · 覆盖充分 " + (coverage.coverage_sufficient ? "是" : "否") +
    " · 日历质量 " + (coverage.calendar_quality_status || "未知");
  section.append(coverageText);

  const excludedHeading = document.createElement("h4");
  excludedHeading.textContent = "被排除的日线";
  section.append(excludedHeading);
  appendDataTable(document, section, ["交易日", "来源", "排除原因"],
    view.excludedBars.map(item => [item.trade_date || "—", item.source_ref || "—", item.reason]),
    "没有被排除的日线。"
  );

  const result = view.result;
  const summary = document.createElement("div");
  summary.className = "quant-metric-grid";
  for (const [label, value] of [
    ["交易次数", result.trades.length], ["最终权益（元）", result.final_equity],
    ["已实现净损益（元）", result.realized_net_pnl], ["最终持仓（股）", result.final_position]
  ]) {
    const card = document.createElement("article");
    card.className = "quant-metric";
    const caption = document.createElement("small");
    caption.textContent = label;
    const amount = document.createElement("strong");
    amount.textContent = displayValue(value);
    card.append(caption, amount);
    summary.append(card);
  }
  section.append(summary);

  const tradesHeading = document.createElement("h4");
  tradesHeading.textContent = "模拟成交";
  section.append(tradesHeading);
  appendDataTable(document, section,
    ["信号日期", "模拟成交日期", "方向", "成交价", "数量", "手续费", "印花税"],
    result.trades.map(trade => [
      trade.decision_date, trade.trade_date, trade.side === "buy" ? "买入" : "卖出",
      trade.execution_price, trade.quantity, trade.commission, trade.tax
    ]), "本次回测没有模拟成交。"
  );

  const ledgerHeading = document.createElement("h4");
  ledgerHeading.textContent = "每日权益账本";
  section.append(ledgerHeading);
  appendDataTable(document, section,
    ["交易日", "现金", "持仓", "收盘价", "持仓市值", "总权益"],
    result.daily.map(point => [
      point.trade_date, point.cash, point.position, point.close, point.market_value, point.equity
    ]), "没有可展示的每日权益记录。"
  );

  const decisionHeading = document.createElement("h4");
  decisionHeading.textContent = "每日决策记录";
  section.append(decisionHeading);
  appendDataTable(document, section,
    ["决策日期", "规则组", "动作", "状态", "模拟成交日期", "原因"],
    result.decision_outcomes.map(item => [
      item.decision_date, item.rule_group || "—", item.action, item.status, item.trade_date || "—", item.reason || "—"
    ]), "没有可展示的策略决策记录。"
  );

  const notes = [
    ...(Array.isArray(result.limitations) ? result.limitations : []),
    ...(Array.isArray(view.warnings) ? view.warnings : [])
  ];
  if (notes.length) {
    const noteHeading = document.createElement("h4");
    noteHeading.textContent = "口径与数据限制";
    const list = document.createElement("ul");
    for (const note of notes) {
      const item = document.createElement("li");
      item.textContent = String(note);
      list.append(item);
    }
    section.append(noteHeading, list);
  }
  root.append(section);
}

export function renderStrategyEvaluationView({ document, evaluation }) {
  if (!evaluation) return;
  const root = document.querySelector("#task-result-structured");
  if (!root) return;
  const section = document.createElement("section");
  section.className = "analysis-result-block strategy-evaluation-block";
  const heading = document.createElement("h3");
  heading.textContent = "策略评估结果";
  section.append(heading);
  // 整体 matched 也可能来自 any 组合中的部分规则，不能显示成“全部规则匹配”。
  const statusLabels = {
    matched: "策略条件已满足",
    not_matched: "策略条件未满足",
    not_evaluable: "数据不足，无法完整评估"
  };
  const ruleStatusLabels = {
    matched: "规则已匹配",
    not_matched: "规则未匹配",
    not_evaluable: "规则不可评估"
  };
  const meta = document.createElement("p");
  meta.textContent = "策略 " + evaluation.strategyRef + " v" + evaluation.strategyVersion +
    " · " + (evaluation.securityId || "标的未报告") +
    " · " + (evaluation.tradeDate || "交易日未报告") +
    " · " + (evaluation.systemAsOf || "信息时点未报告");
  section.append(meta);
  const status = document.createElement("p");
  status.className = "strategy-evaluation-status";
  status.textContent = statusLabels[evaluation.status] || evaluation.status;
  section.append(status);
  const list = document.createElement("ul");
  for (const rule of evaluation.ruleResults) {
    const item = document.createElement("li");
    const ruleStatus = ruleStatusLabels[rule.status] || rule.status || "状态未报告";
    const actual = rule.actual === undefined || rule.actual === null ? "" : " · 实际值 " + String(rule.actual);
    const reason = typeof rule.reason === "string" && rule.reason ? " · " + rule.reason : "";
    // 把实际使用的 Result 身份直接显示出来，用户可以据此回查原始指标证据。
    const resultTypeLabels = { indicator: "指标", factor: "因子" };
    const source = typeof rule.result_id === "string" && rule.result_id
      ? " · 来源 " + (resultTypeLabels[rule.result_type] || rule.result_type || "未知") +
        " ResultID " + rule.result_id
      : "";
    item.textContent = (rule.rule_id || "规则") + "：" + ruleStatus + actual + reason + source;
    list.append(item);
  }
  section.append(list);
  root.append(section);
}
