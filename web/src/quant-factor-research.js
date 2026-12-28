// 横截面因子研究 UI：创建独立 Researchflow Run，并读取已授权的 Quant Result。
import {
  createResearchflowRun, getQuantResearchRunView, getQuantResearchResultsView,
  getResearchflowTemplates, getLatestTradingDay
} from "./api.js";
import {
  FACTOR_RESEARCH_TEMPLATE, FACTOR_RESEARCH_SERIES_TEMPLATE,
  buildFactorResearchCommand, buildFactorResearchSeriesCommand, projectTemplateCatalog
} from "./researchflow-flow.js";

const DATE_PATTERN = /^\\d{4}-\\d{2}-\\d{2}$/;
const $ = selector => document.querySelector(selector);

function shiftDate(value, days) {
  if (!DATE_PATTERN.test(value)) return "";
  const date = new Date(value + "T00:00:00Z");
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

function parseSymbols(value) {
  const symbols = String(value || "").split(/[\\s,，;；]+/).map(item => item.trim()).filter(Boolean);
  if (!symbols.length) throw new Error("请填写证券代码，使用逗号或换行分隔。");
  return symbols;
}

function parseDates(value) {
  return String(value || "").split(/[\\s,，;；]+/).map(item => item.trim()).filter(Boolean);
}

export function factorResearchTemplateAvailability(catalog) {
  const refs = new Set((catalog?.templates || []).map(item =>
    item.templateRef + "@" + item.templateVersion
  ));
  return {
    single: refs.has(FACTOR_RESEARCH_TEMPLATE.ref + "@" + FACTOR_RESEARCH_TEMPLATE.version),
    series: refs.has(FACTOR_RESEARCH_SERIES_TEMPLATE.ref + "@" + FACTOR_RESEARCH_SERIES_TEMPLATE.version)
  };
}

function createIdempotencyKey() {
  if (globalThis.crypto && typeof globalThis.crypto.randomUUID === "function") {
    return globalThis.crypto.randomUUID();
  }
  return "factor-research-" + Date.now() + "-" + Math.random().toString(36).slice(2);
}

function appendMetric(document, root, label, value) {
  const card = document.createElement("article");
  card.className = "analysis-result-card";
  const heading = document.createElement("div");
  heading.className = "analysis-result-card-heading";
  const caption = document.createElement("strong");
  caption.textContent = label;
  const amount = document.createElement("span");
  amount.textContent = value === null || value === undefined || value === "" ? "—" : String(value);
  heading.append(caption, amount);
  card.append(heading);
  root.append(card);
}

function appendTable(document, root, title, headers, rows, emptyText) {
  const section = document.createElement("section");
  section.className = "analysis-result-block";
  const heading = document.createElement("h3");
  heading.textContent = title;
  section.append(heading);
  const wrapper = document.createElement("div");
  wrapper.className = "table-scroll";
  const table = document.createElement("table");
  const head = document.createElement("thead");
  const headerRow = document.createElement("tr");
  for (const value of headers) {
    const cell = document.createElement("th");
    cell.textContent = value;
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
        cell.textContent = value === null || value === undefined ? "—" : String(value);
        row.append(cell);
      }
      body.append(row);
    }
  }
  table.append(body);
  wrapper.append(table);
  section.append(wrapper);
  root.append(section);
}

function renderFactorResearchResult({ document, view, mode, status }) {
  const summary = $("#quant-factor-result-summary");
  const tables = $("#quant-factor-result-tables");
  const meta = $("#quant-factor-run-meta");
  if (!summary || !tables || !meta) return;
  summary.replaceChildren();
  tables.replaceChildren();
  const resultType = mode === "series" ? "factor_research_series" : "factor_research";
  const item = view.items.find(value => value.resultType === resultType);
  if (!item) {
    meta.textContent = "Run " + view.runRef + " 已结束（" + status + "），但没有读取到对应的已授权因子研究结果。请检查 Stage 状态与诊断。";
    return;
  }
  const payload = item.payload;
  meta.textContent = "Run " + view.runRef + " · Result " + item.resultId +
    " · ResultType " + item.resultType + " · 研究时点 " + (payload.research_system_as_of || item.systemAsOf || "由 Run 冻结");

  if (mode === "single") {
    appendMetric(document, summary, "因子", payload.factor_code);
    appendMetric(document, summary, "质量状态", item.qualityStatus);
    appendMetric(document, summary, "结果状态", item.resultStatus);
    appendMetric(document, summary, "Rank IC", payload.rank_ic);
    appendMetric(document, summary, "Rank IC 状态", payload.rank_ic_status);
    appendMetric(document, summary, "样本数", payload.sample_count);
    appendMetric(document, summary, "分层收益状态", payload.group_return_status);
    appendMetric(document, summary, "Top-Bottom Spread", payload.top_bottom_spread);
    appendTable(document, tables, "分层收益", ["分组", "样本数", "未来收益"], (payload.groups || []).map(group => [
      group.group, group.sample_count, group.return
    ]), "当前结果没有可用分层收益。");
    appendTable(document, tables, "排除样本", ["证券", "排除原因"], (payload.exclusions || []).map(value => [
      value.symbol, value.reason_code
    ]), "没有排除样本。");
    const date = document.createElement("p");
    date.textContent = "决策日 " + payload.decision_date + " · 未来收益窗口 " + payload.forward_return_trading_days +
      " 个交易日 · 有效收益区间 " + payload.forward_return_start_date + " 至 " + payload.forward_return_end_date;
    tables.append(date);
    return;
  }

  const ic = payload.ic_series || {};
  appendMetric(document, summary, "因子", payload.factor_code);
  appendMetric(document, summary, "质量状态", item.qualityStatus);
  appendMetric(document, summary, "结果状态", item.resultStatus);
  appendMetric(document, summary, "决策日数", payload.decision_count);
  appendMetric(document, summary, "有效 IC 样本", ic.sample_count);
  appendMetric(document, summary, "平均 Rank IC", ic.mean);
  appendMetric(document, summary, "Rank IC 标准差", ic.sample_std_dev);
  appendMetric(document, summary, "Rank ICIR", ic.icir);
  appendMetric(document, summary, "正 IC 比例", ic.positive_ratio);
  appendTable(document, tables, "逐日 IC 与分层收益", [
    "决策日", "样本数", "Rank IC", "Rank IC 状态", "分层收益状态", "Top-Bottom Spread"
  ], (payload.decisions || []).map(value => [
    value.decision_date, value.sample_count, value.rank_ic, value.rank_ic_status,
    value.group_return_status, value.top_bottom_spread
  ]), "没有可展示的决策日结果。");
  const groupSeries = payload.group_return_series || {};
  appendTable(document, tables, "跨日分层收益汇总", ["分组", "有效决策日数", "平均收益"], (groupSeries.groups || []).map(value => [
    value.group, value.decision_count, value.mean_return
  ]), "没有可展示的分层收益汇总。");
}

export function bindQuantFactorResearch({ getSettings }) {
  const form = $("#quant-factor-research-form");
  if (!form) return { refresh: async () => {} };
  const modeSelect = $("#quant-factor-mode");
  const singleFields = $("#quant-factor-single-date-fields");
  const seriesFields = $("#quant-factor-series-date-fields");
  const decisionInput = $("#quant-factor-decision-date");
  const decisionDatesInput = $("#quant-factor-decision-dates");
  const submit = $("#quant-factor-submit");
  const feedback = $("#quant-factor-feedback");
  const capability = $("#quant-factor-capability");
  let singleTemplateAvailable = false;
  let seriesTemplateAvailable = false;
  let activeRunRef = "";
  let generation = 0;
  let pollTimer = null;

  function showFeedback(message, error = false) {
    if (!feedback) return;
    feedback.hidden = false;
    feedback.className = error ? "notice notice-danger" : "notice notice-info";
    feedback.textContent = message || "";
  }

  function showCapability(message, available) {
    if (!capability) return;
    capability.textContent = message;
    capability.className = available ? "availability-pill is-readonly" : "availability-pill is-unavailable";
  }

  function updateMode() {
    const series = modeSelect?.value === "series";
    if (singleFields) singleFields.hidden = series;
    if (seriesFields) seriesFields.hidden = !series;
    if (decisionInput) decisionInput.required = !series;
    if (decisionDatesInput) decisionDatesInput.required = series;
  }

  function updateCapabilityState() {
    const selectedAvailable = modeSelect?.value === "series"
      ? seriesTemplateAvailable
      : singleTemplateAvailable;
    const summary = "单日：" + (singleTemplateAvailable ? "已注册" : "未注册") +
      " · 多日期：" + (seriesTemplateAvailable ? "已注册" : "未注册");
    showCapability(summary, selectedAvailable);
    if (submit) submit.disabled = !selectedAvailable;
    if (!selectedAvailable) {
      showFeedback(modeSelect?.value === "series"
        ? "当前 Server 未注册多日期因子研究模板，单日研究能力不受影响。"
        : "当前 Server 未注册单日因子研究模板，多日期研究能力不受影响。", true);
    } else if (feedback) {
      feedback.hidden = true;
    }
  }

  async function refreshTemplates() {
    try {
      const catalog = projectTemplateCatalog(await getResearchflowTemplates(getSettings()));
      const availability = factorResearchTemplateAvailability(catalog);
      singleTemplateAvailable = availability.single;
      seriesTemplateAvailable = availability.series;
      updateCapabilityState();
    } catch (error) {
      singleTemplateAvailable = false;
      seriesTemplateAvailable = false;
      showCapability("模板状态不可读取", false);
      showFeedback("读取因子研究模板清单失败：" + (error?.message || "未知错误"), true);
      if (submit) submit.disabled = true;
    }
  }

  async function fillLatestTradingDate() {
    try {
      const response = await getLatestTradingDay(getSettings());
      const date = [response?.trade_date, response?.trading_day, response?.date]
        .find(value => typeof value === "string" && DATE_PATTERN.test(value));
      if (!date) return;
      if (decisionInput && !decisionInput.value) decisionInput.value = date;
      const history = $("#quant-factor-history-start-date");
      if (history && !history.value) history.value = shiftDate(date, -90);
    } catch {
      // 最新交易日服务不可用时保留手动输入，不阻断研究表单。
    }
  }

  async function pollRun(runRef, currentGeneration, mode) {
    try {
      const run = await getQuantResearchRunView(getSettings(), runRef);
      if (currentGeneration !== generation || runRef !== activeRunRef) return;
      const stageCode = mode === "series" ? FACTOR_RESEARCH_SERIES_TEMPLATE.ref : FACTOR_RESEARCH_TEMPLATE.ref;
      const stage = run.stages.find(item => item.stageCode === stageCode);
      const meta = $("#quant-factor-run-meta");
      if (meta) meta.textContent = "Run " + runRef + " · " + run.status +
        (stage ? " · Stage " + stage.status : "");
      if (run.terminal) {
        if (pollTimer) clearTimeout(pollTimer);
        pollTimer = null;
        const view = await getQuantResearchResultsView(getSettings(), runRef);
        if (currentGeneration !== generation) return;
        renderFactorResearchResult({ document, view, mode, status: run.status });
        showFeedback("因子研究 Run 已结束：" + run.status +
          (stage?.reasonCodes?.length ? " · " + stage.reasonCodes.join("、") : ""));
        if (submit) submit.disabled = !(modeSelect?.value === "series" ? seriesTemplateAvailable : singleTemplateAvailable);
        return;
      }
      pollTimer = setTimeout(() => { void pollRun(runRef, currentGeneration, mode); }, 2500);
    } catch (error) {
      if (currentGeneration !== generation) return;
      showFeedback("读取因子研究 Run 失败：" + (error?.message || "未知错误"), true);
      if (submit) submit.disabled = !(modeSelect?.value === "series" ? seriesTemplateAvailable : singleTemplateAvailable);
    }
  }

  form.addEventListener("submit", async event => {
    event.preventDefault();
    const mode = modeSelect?.value === "series" ? "series" : "single";
    const modeAvailable = mode === "series" ? seriesTemplateAvailable : singleTemplateAvailable;
    if (!modeAvailable) {
      showFeedback(mode === "series"
        ? "多日期因子研究模板尚未注册，不能创建 Run。"
        : "单日因子研究模板尚未注册，不能创建 Run。", true);
      return;
    }
    try {
      const common = {
        idempotencyKey: createIdempotencyKey(),
        factorCode: $("#quant-factor-code")?.value || "",
        groupCount: Number($("#quant-factor-group-count")?.value || 3),
        symbols: parseSymbols($("#quant-factor-symbols")?.value),
        historyStartDate: $("#quant-factor-history-start-date")?.value || "",
        forwardReturnTradingDays: Number($("#quant-factor-forward-days")?.value || 5),
        adjustmentBasis: $("#quant-factor-adjustment")?.value || "backward_adjusted"
      };
      const command = mode === "series"
        ? buildFactorResearchSeriesCommand({ ...common, decisionDates: parseDates(decisionDatesInput?.value) })
        : buildFactorResearchCommand({ ...common, decisionDate: decisionInput?.value || "" });
      generation += 1;
      const currentGeneration = generation;
      if (pollTimer) clearTimeout(pollTimer);
      if (submit) submit.disabled = true;
      $("#quant-factor-result-summary")?.replaceChildren();
      $("#quant-factor-result-tables")?.replaceChildren();
      showFeedback("正在创建因子研究 Run……");
      const response = await createResearchflowRun(getSettings(), command);
      const runRef = typeof response?.run_ref === "string" ? response.run_ref : response?.run?.run_ref;
      if (typeof runRef !== "string" || !runRef) throw new Error("创建响应缺少 Run 引用。");
      activeRunRef = runRef;
      const meta = $("#quant-factor-run-meta");
      if (meta) meta.textContent = "Run " + runRef + " 已创建，等待 Stage 执行。";
      showFeedback("Run 已创建，正在等待研究 Stage 完成。");
      void pollRun(runRef, currentGeneration, mode);
    } catch (error) {
      showFeedback(error?.message || "创建因子研究失败。", true);
      if (submit) submit.disabled = !(modeSelect?.value === "series" ? seriesTemplateAvailable : singleTemplateAvailable);
    }
  });

  modeSelect?.addEventListener("change", () => {
    updateMode();
    updateCapabilityState();
  });
  updateMode();
  void refreshTemplates();
  void fillLatestTradingDate();

  return {
    refresh: async () => {
      await refreshTemplates();
      await fillLatestTradingDate();
    }
  };
}
