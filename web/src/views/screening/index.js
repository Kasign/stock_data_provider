// 选股页：条件构建、本地筛选、方案保存、扫描状态与候选展示。
// 仅消费已加载的行情分页，不声称全市场扫描；跨页跳转与全局状态由主入口注入。

import { $, setText } from "../../lib/dom.js";
import { finiteNumberOrNull, formatCompact, formatDateTime, formatPercent, formatPrice, qualityLabel } from "../../format.js";
import { addScreeningResultsToWatchlist } from "../../watchlist-batch.js";
import { buildScreeningCSV } from "../../screening-export.js";
import {
  buildScreeningDraftSummary,
  createScreeningCondition,
  deleteScreeningPlan,
  evaluateScreeningConditions,
  readScreeningPlans,
  saveScreeningPlan,
  screeningPlanSnapshot,
  selectScreeningResultRows
} from "../../screening-draft.js";
import { readWatchlistGroups, safeWatchlistGroupStorage } from "../../watchlist-groups.js";
import { renderScreeningLocalResultRowsView } from "../../screening-result-view.js";
import { resolveScreeningCapability, resolveScreeningCollectionState, resolveScreeningTaskState } from "../../screening-state.js";

const SCREENING_PLANS_KEY = "stock-provider-webui.screening-plans.v1";

export function createScreeningView({ state, openStock, getMarketStocksSnapshot, renderWatchlistItems }) {

const screeningDraftConditions = [];
let screeningDraftLogic = "and";
let selectedScreeningPlanId = "";
let selectedScreeningPlanSnapshot = null;
let screeningLocalEvaluation = null;
let screeningSelectedSymbols = new Set();

function invalidateScreeningLocalResults(message = "筛选条件已变化，请重新应用到当前页。") {
  screeningLocalEvaluation = null;
  screeningSelectedSymbols.clear();
  const exportButton = $("#screening-local-export-csv");
  if (exportButton) exportButton.disabled = true;
  const summary = $("#screening-local-results-summary"), body = $("#screening-local-results-body");
  if (summary) summary.textContent = message;
  if (body) {
    body.replaceChildren();
    const row = document.createElement("tr"), cell = document.createElement("td");
    cell.className = "table-empty"; cell.colSpan = 9; cell.textContent = "尚未执行当前页筛选。";
    row.append(cell); body.append(row);
  }
  updateScreeningBatchControls();
}

function renderScreeningDraftConditions() {
  const root = $("#screening-condition-list"), summary = buildScreeningDraftSummary(screeningDraftConditions, screeningDraftLogic);
  root.replaceChildren();
  if (!summary.count) {
    const empty = document.createElement("li"); empty.className = "empty-row"; empty.textContent = "尚未添加条件"; root.append(empty);
  } else {
    summary.conditions.forEach((label, index) => {
      const item = document.createElement("li"); item.className = "screening-condition-item";
      const text = document.createElement("span"); text.textContent = (index ? summary.logic.toUpperCase() + " · " : "") + label;
      const remove = document.createElement("button"); remove.type = "button"; remove.className = "button button-secondary";
      remove.dataset.screeningConditionRemove = String(index); remove.textContent = "移除"; remove.setAttribute("aria-label", "移除条件：" + label);
      item.append(text, remove); root.append(item);
    });
  }
  const paragraph = $("#screening-request-summary")?.querySelector("p");
  if (paragraph) paragraph.textContent = summary.description;
}
function renderScreeningPlans() {
  const root = $("#screening-saved-plan-list"); if (!root) return;
  root.replaceChildren();
  const state = readScreeningPlans();
  if (!state.readable || !state.valid) {
    const message = document.createElement("li"); message.className = "empty-row";
    message.textContent = !state.readable ? "浏览器本地存储不可用，无法读取筛选方案。" : "本地筛选方案格式异常，已暂停修改；请先检查或备份浏览器数据。";
    root.append(message); return;
  }
  if (!state.plans.length) {
    const empty = document.createElement("li"); empty.className = "empty-row"; empty.textContent = "暂无已保存方案。保存后仅在当前浏览器可用。"; root.append(empty); return;
  }
  state.plans.forEach((plan) => {
    const item = document.createElement("li"); item.className = "screening-saved-plan" + (plan.id === selectedScreeningPlanId ? " is-selected" : "");
    const detail = document.createElement("div"), title = document.createElement("strong"), meta = document.createElement("small");
    title.textContent = plan.name; meta.textContent = plan.conditions.length + " 条条件 · " + plan.logic.toUpperCase() + " · 更新于 " + formatDateTime(plan.updated_at);
    detail.append(title, meta);
    const actions = document.createElement("div"); actions.className = "screening-saved-plan-actions";
    const load = document.createElement("button"); load.type = "button"; load.className = "button button-secondary"; load.dataset.screeningPlanLoad = plan.id; load.textContent = "载入";
    const remove = document.createElement("button"); remove.type = "button"; remove.className = "button button-secondary"; remove.dataset.screeningPlanDelete = plan.id; remove.textContent = "删除";
    actions.append(load, remove); item.append(detail, actions); root.append(item);
  });
}
function loadScreeningPlan(id) {
  const state = readScreeningPlans(), plan = state.plans.find((item) => item.id === id);
  if (!state.readable || !state.valid || !plan) return false;
  screeningDraftConditions.splice(0, screeningDraftConditions.length, ...plan.conditions);
  screeningDraftLogic = plan.logic; selectedScreeningPlanId = plan.id;
  selectedScreeningPlanSnapshot = screeningPlanSnapshot(plan);
  invalidateScreeningLocalResults("已载入新方案，请重新应用条件到当前页。");
  $("#screening-condition-logic").value = plan.logic; $("#screening-plan-name").value = plan.name;
  $("#screening-condition-feedback").textContent = "已载入本地方案“" + plan.name + "”；编辑后需点击保存才会更新方案。";
  $("#screening-condition-feedback").dataset.state = "success";
  renderScreeningDraftConditions(); renderScreeningPlans(); return true;
}
function saveCurrentScreeningPlan(asNew = false) {
  const result = saveScreeningPlan({ id: asNew ? "" : selectedScreeningPlanId, name: $("#screening-plan-name").value, conditions: screeningDraftConditions, logic: screeningDraftLogic, expectedSnapshot: asNew ? null : selectedScreeningPlanSnapshot });
  const feedback = $("#screening-condition-feedback");
  if (!result.saved) {
    const messages = { "storage-invalid": "本地筛选方案存储不可用或格式异常，未保存。", "invalid-name": "请输入方案名称，最多 40 个字符。", "empty-conditions": "至少添加一条有效条件后才能保存方案。", "invalid-conditions": "条件中包含无效指标或超出范围的数值，请检查后再保存。", "invalid-logic": "请选择 AND 或 OR 组合关系。", "duplicate-name": "已有同名方案；请修改名称或载入原方案后更新。", limit: "本地最多保存 30 个筛选方案。", "persistence-failed": "保存失败，浏览器未能确认方案写入。", "conflict-modified": "方案已在其他标签页修改，当前草稿未覆盖远端版本。请重新载入或另存为新方案。", "conflict-deleted": "方案已在其他标签页删除，当前草稿未复活原方案；可另存为新方案。" };
    feedback.textContent = messages[result.reason] || "保存筛选方案失败。"; feedback.dataset.state = "error"; return;
  }
  selectedScreeningPlanId = result.plan.id;
  selectedScreeningPlanSnapshot = screeningPlanSnapshot(result.plan);
  feedback.textContent = (asNew ? "已另存为新方案：" : "已保存方案：") + result.plan.name + "。仅保存在当前浏览器。";
  feedback.dataset.state = "success"; renderScreeningPlans();
}
function removeScreeningPlan(id) {
  const current = readScreeningPlans();
  const expected = id === selectedScreeningPlanId ? selectedScreeningPlanSnapshot : screeningPlanSnapshot(current.plans.find((item) => item.id === id));
  const result = deleteScreeningPlan(id, undefined, expected || null);
  if (!result.deleted) { $("#screening-condition-feedback").textContent = result.reason === "conflict-modified" ? "方案已在其他标签页修改，未删除远端新版本。请刷新方案列表后重试。" : result.reason === "conflict-deleted" ? "方案已在其他标签页删除。" : "删除方案失败；请检查本地存储状态。"; $("#screening-condition-feedback").dataset.state = "error"; renderScreeningPlans(); return; }
  if (selectedScreeningPlanId === id) { selectedScreeningPlanId = ""; selectedScreeningPlanSnapshot = null; $("#screening-plan-name").value = ""; }
  $("#screening-condition-feedback").textContent = "已删除本地筛选方案。"; $("#screening-condition-feedback").dataset.state = "success"; renderScreeningPlans();
}
$("#screening-condition-logic").addEventListener("change", (event) => {
  screeningDraftLogic = event.target.value === "or" ? "or" : "and";
  invalidateScreeningLocalResults(); renderScreeningDraftConditions();
});
$("#screening-condition-add").addEventListener("click", () => {
  const result = createScreeningCondition($("#screening-condition-field").value, $("#screening-condition-operator").value, $("#screening-condition-value").value);
  const feedback = $("#screening-condition-feedback");
  if (!result.valid) { feedback.textContent = result.reason === "range" ? "数值超出该指标允许范围，请调整后重试。" : "请选择有效指标并输入有效数值。"; feedback.dataset.state = "error"; return; }
  screeningDraftConditions.push(result.condition); $("#screening-condition-value").value = "";
  invalidateScreeningLocalResults();
  feedback.textContent = "已添加条件。当前为本地条件草稿，不会执行扫描。"; feedback.dataset.state = "success"; renderScreeningDraftConditions();
});
$("#screening-condition-list").addEventListener("click", (event) => {
  const button = event.target.closest("[data-screening-condition-remove]"); if (!button) return;
  const index = Number(button.dataset.screeningConditionRemove); if (!Number.isInteger(index) || index < 0 || index >= screeningDraftConditions.length) return;
  screeningDraftConditions.splice(index, 1); invalidateScreeningLocalResults();
  $("#screening-condition-feedback").textContent = "已移除条件。"; renderScreeningDraftConditions();
});
$("#screening-condition-clear")?.addEventListener("click", () => {
  screeningDraftConditions.splice(0, screeningDraftConditions.length);
  screeningDraftLogic = "and"; selectedScreeningPlanId = ""; selectedScreeningPlanSnapshot = null;
  $("#screening-condition-logic").value = "and"; $("#screening-plan-name").value = "";
  invalidateScreeningLocalResults("条件已清空。添加新条件后，可重新应用到当前页。");
  $("#screening-condition-feedback").textContent = "已清空当前条件草稿；已保存的本地方案不会被删除。";
  $("#screening-condition-feedback").dataset.state = "success";
  renderScreeningDraftConditions(); renderScreeningPlans();
});
$("#screening-plan-save").addEventListener("click", () => saveCurrentScreeningPlan(false));
$("#screening-plan-save-as").addEventListener("click", () => saveCurrentScreeningPlan(true));
$("#screening-saved-plan-list").addEventListener("click", (event) => {
  const load = event.target.closest("[data-screening-plan-load]"); if (load) { loadScreeningPlan(load.dataset.screeningPlanLoad); return; }
  const remove = event.target.closest("[data-screening-plan-delete]"); if (remove) removeScreeningPlan(remove.dataset.screeningPlanDelete);
});
renderScreeningDraftConditions(); renderScreeningPlans();

function screeningSnapshotMismatch(snapshot) {
  const current = getMarketStocksSnapshot();
  if (!current.hasResult || !snapshot.hasResult) return "行情快照已失效：当前没有成功加载的分页数据。";
  if (current.busy || snapshot.busy) return "行情快照已失效：分页行情正在刷新。";
  if (current.generation !== snapshot.generation) return "行情快照已失效：行情请求已更新（generation 不一致）。";
  if (current.page !== snapshot.page || current.pageSize !== snapshot.pageSize) return "行情快照已失效：当前页码或每页条数已变化。";
  if (current.adjustment !== snapshot.adjustment) return "行情快照已失效：复权方式已变化。";
  if (current.items.length !== snapshot.items.length) return "行情快照已失效：当前页数据条数已变化。";
  if (!current.items.every((item, index) => item === snapshot.items[index])) return "行情快照已失效：当前页数据已被替换。";
  return "";
}
function isCurrentScreeningSnapshot(snapshot) {
  return !screeningSnapshotMismatch(snapshot);
}

function renderScreeningLocalResultRows() {
  const body = $("#screening-local-results-body"), summary = $("#screening-local-results-summary");
  if (!body || !summary || !screeningLocalEvaluation) return;
  const { snapshot, result } = screeningLocalEvaluation;
  const mismatch = screeningSnapshotMismatch(snapshot);
  if (mismatch) {
    invalidateScreeningLocalResults(mismatch + " 请重新应用条件，避免查看旧页结果。");
    return;
  }
  const filter = $("#screening-local-result-filter")?.value || "matched";
  const rows = selectScreeningResultRows(result, filter);
  const exportButton = $("#screening-local-export-csv");
  if (exportButton) exportButton.disabled = rows.length === 0;
  const filterLabels = { matched: "命中", unmatched: "未命中", unknown: "待判断", all: "全部判断" };
  summary.textContent = "当前页范围：第 " + snapshot.page + " 页 / 每页 " + snapshot.pageSize + " 条 / 复权 " + snapshot.adjustment +
    "；检查 " + result.examinedCount + " 条，命中 " + result.matchedItems.length + " 条，未命中 " +
    result.unmatchedItems.length + " 条，因字段缺失无法判断 " + result.unknownItems.length + " 条；当前显示" +
    filterLabels[filter] + " " + rows.length + " 条。结果仅限本页，不代表全市场扫描。";
  screeningSelectedSymbols.clear();
  renderScreeningLocalResultRowsView({
    document, body, rows, filter, snapshot,
    formatPercent, formatCompact, formatPrice, finiteNumberOrNull, qualityLabel
  });
  updateScreeningBatchControls();
}

function renderScreeningLocalResults() {
  const body = $("#screening-local-results-body"), summary = $("#screening-local-results-summary");
  if (!body || !summary) return;
  const snapshot = getMarketStocksSnapshot();
  if (snapshot.busy) {
    invalidateScreeningLocalResults("全市场行情正在刷新，暂不能应用筛选条件；请等待刷新完成后重新应用。");
    return;
  }
  if (!snapshot.hasResult) {
    invalidateScreeningLocalResults("尚未加载全市场分页行情。请先在“个股行情”页加载一页真实数据，再返回应用条件。");
    return;
  }
  const result = evaluateScreeningConditions(snapshot.items, screeningDraftConditions, screeningDraftLogic, { expectedAdjustment: snapshot.adjustment });
  if (!result.valid) {
    invalidateScreeningLocalResults("请先添加至少一条有效条件；当前页 " + snapshot.items.length + " 条数据尚未筛选。");
    return;
  }
  screeningLocalEvaluation = { snapshot, result };
  renderScreeningLocalResultRows();
}
$("#screening-apply-current-page")?.addEventListener("click", renderScreeningLocalResults);
$("#screening-local-result-filter")?.addEventListener("change", () => { screeningSelectedSymbols.clear(); renderScreeningLocalResultRows(); });
$("#screening-local-export-csv")?.addEventListener("click", () => {
  if (!screeningLocalEvaluation || !isCurrentScreeningSnapshot(screeningLocalEvaluation.snapshot)) {
    invalidateScreeningLocalResults("行情分页已变化，请重新筛选后再导出。"); return;
  }
  const { snapshot, result } = screeningLocalEvaluation;
  const filter = $("#screening-local-result-filter")?.value || "matched";
  const rows = selectScreeningResultRows(result, filter);
  if (!rows.length) return;
  const csv = buildScreeningCSV({ rows, page: snapshot.page, pageSize: snapshot.pageSize,
    adjustment: snapshot.adjustment, logic: result.logic, conditions: screeningDraftConditions });
  const blob = new Blob(["\uFEFF", csv], { type: "text/csv;charset=utf-8" });
  const url = URL.createObjectURL(blob), anchor = document.createElement("a");
  const timestamp = new Date(), pad = value => String(value).padStart(2, "0");
  const stamp = timestamp.getFullYear() + pad(timestamp.getMonth() + 1) + pad(timestamp.getDate()) + "-" +
    pad(timestamp.getHours()) + pad(timestamp.getMinutes()) + pad(timestamp.getSeconds());
  const labels = { matched: "命中", unmatched: "未命中", unknown: "待判断", all: "全部" };
  anchor.href = url; anchor.download = "当前页筛选-" + labels[filter] + "-" + stamp + ".csv";
  document.body.append(anchor); anchor.click(); anchor.remove(); URL.revokeObjectURL(url);
  setText("#screening-local-export-feedback", "已导出 " + rows.length + " 条当前页" + labels[filter] + "结果；缺失字段保持为空。");
});
$("#screening-local-results-body")?.addEventListener("change", (event) => {
  const checkbox = event.target.closest("input[data-screening-local-select-symbol]"); if (!checkbox) return;
  if (checkbox.checked) screeningSelectedSymbols.add(checkbox.value); else screeningSelectedSymbols.delete(checkbox.value);
  updateScreeningBatchControls();
});
$("#screening-local-select-visible")?.addEventListener("change", (event) => {
  document.querySelectorAll("#screening-local-results-body input[data-screening-local-select-symbol]:not(:disabled)").forEach((checkbox) => {
    checkbox.checked = event.target.checked;
    if (event.target.checked) screeningSelectedSymbols.add(checkbox.value); else screeningSelectedSymbols.delete(checkbox.value);
  });
  updateScreeningBatchControls();
});
$("#screening-local-group")?.addEventListener("focus", syncScreeningBatchGroupOptions);
$("#screening-local-add-watchlist")?.addEventListener("click", addSelectedScreeningResultsToWatchlist);
document.querySelectorAll('.nav-link[data-view="screening"]').forEach((button) => {
  button.addEventListener("click", () => {
    if (screeningLocalEvaluation && !isCurrentScreeningSnapshot(screeningLocalEvaluation.snapshot)) {
      invalidateScreeningLocalResults("全市场行情分页已变化或重新加载，请重新应用条件，避免查看旧页结果。");
    }
  });
});
function syncScreeningBatchGroupOptions() {
  const select = $("#screening-local-group"); if (!select) return;
  const previous = select.value || "preserve", groups = readWatchlistGroups(safeWatchlistGroupStorage());
  select.replaceChildren();
  const preserve = document.createElement("option"); preserve.value = "preserve"; preserve.textContent = "保留已有分组（新股归入未分组）"; select.append(preserve);
  if (groups.valid) groups.groups.forEach((group) => { const option = document.createElement("option"); option.value = group; option.textContent = "统一调整至：" + group; select.append(option); });
  select.value = [...select.options].some((option) => option.value === previous) ? previous : "preserve";
  select.disabled = !groups.valid;
}
function updateScreeningBatchControls() {
  const boxes = [...document.querySelectorAll("#screening-local-results-body input[data-screening-local-select-symbol]:not(:disabled)")];
  const selected = boxes.filter((box) => screeningSelectedSymbols.has(box.value)).length, all = $("#screening-local-select-visible");
  if (all) { all.checked = boxes.length > 0 && selected === boxes.length; all.indeterminate = selected > 0 && selected < boxes.length; all.disabled = boxes.length === 0; }
  setText("#screening-local-select-count", "已选择 " + selected + " 只");
  const button = $("#screening-local-add-watchlist"); if (button) button.disabled = selected === 0;
  syncScreeningBatchGroupOptions();
}
function addSelectedScreeningResultsToWatchlist() {
  if (!screeningLocalEvaluation) {
    setText("#screening-local-batch-feedback", "当前没有可用的筛选结果，请重新应用条件。"); return;
  }
  const mismatch = screeningSnapshotMismatch(screeningLocalEvaluation.snapshot);
  if (mismatch) {
    setText("#screening-local-batch-feedback", mismatch + " 未执行批量添加。");
    invalidateScreeningLocalResults(mismatch + " 请重新应用条件。"); return;
  }
  const filter = $("#screening-local-result-filter")?.value || "matched";
  const rows = selectScreeningResultRows(screeningLocalEvaluation.result, filter), selected = new Set(screeningSelectedSymbols);
  const records = rows.map(({ item }) => {
    const quote = item?.quote || {};
    return { symbol: String(item?.symbol || item?.code || quote.symbol || "").trim().toUpperCase(),
      name: String(item?.name || quote.name || item?.symbol || item?.code || "未报告").trim() };
  }).filter((record) => selected.has(record.symbol));
  if (!records.length) {
    setText("#screening-local-batch-feedback", "当前结果范围内没有可添加的已选股票；请重新选择后重试。"); return;
  }
  const group = $("#screening-local-group")?.value || "preserve";
  let storage;
  try { storage = window.localStorage; } catch { setText("#screening-local-batch-feedback", "浏览器本地存储不可用，未执行批量添加。"); return; }
  const result = addScreeningResultsToWatchlist(records, storage, group === "preserve" ? null : group);
  if (!result.persisted) {
    setText("#screening-local-batch-feedback", result.rollbackSucceeded === false
      ? "批量操作未能完整保存，且回滚未能确认；请立即检查自选股与分组数据。未报告成功。"
      : result.reason === "invalid-group" ? "目标分组不存在或分组存储异常，未修改自选股。"
      : "批量添加未能确认保存；已尝试回滚，请检查浏览器存储状态。");
    return;
  }
  renderWatchlistItems(result.items, true, true);
  setText("#screening-local-batch-feedback", "新增 " + result.added.length + " 只，重复跳过 " + result.duplicates.length +
    " 只，无效 " + result.invalid.length + " 只，容量不足跳过 " + result.capacitySkipped + " 只" +
    (result.assignedCount ? "；调整分组 " + result.assignedCount + " 只" : "") + "。");
  screeningSelectedSymbols.clear(); renderScreeningLocalResultRows();
}

$("#screening-local-results-body")?.addEventListener("click", event => {
  const button = event.target.closest("button[data-screening-local-symbol]");
  if (!button || !button.dataset.screeningLocalSymbol) return;
  openStock({ symbol: button.dataset.screeningLocalSymbol, name: button.dataset.screeningLocalName || button.dataset.screeningLocalSymbol }, "当前页本地筛选");
});

function renderScreeningCapability(snapshot) {
  const current = resolveScreeningCapability(snapshot);
  const labels = {
    enabled: "选股能力已启用", disabled: "选股功能已关闭", unknown: "选股能力未知",
    unavailable: "选股 API 尚未接入", loading: "正在检查选股能力", error: "选股能力检查失败"
  };
  const pill = $("#screening-capability-pill");
  pill.textContent = labels[current] || labels.unknown;
  pill.className = "availability-pill " + (current === "enabled" ? "is-local" : current === "disabled" ? "is-readonly" : "is-unavailable");
  setText("#screening-summary-capability", current === "enabled" ? "已启用" : current === "disabled" ? "已关闭" : current === "unknown" ? "未知" : current === "loading" ? "检查中" : current === "error" ? "检查失败" : "不可用");
  setText("#screening-capability-title", labels[current] || labels.unknown);
  const descriptions = {
    enabled: "服务端报告选股能力已启用。策略、表单 schema 和提交端点仍需分别确认。",
    disabled: "服务端明确报告选股功能已关闭；不会将请求错误当作功能关闭。",
    unknown: "服务端尚未返回选股能力状态。",
    unavailable: "当前 Go 服务没有策略列表、筛选配置、扫描任务、候选结果或选股历史 API。不能提交扫描，也不会用普通分析任务伪装成选股。",
    loading: "正在读取服务端选股能力声明。",
    error: "选股能力检查发生错误；错误不代表功能已关闭。"
  };
  setText("#screening-capability-description", descriptions[current] || descriptions.unknown);
  return current;
}

function renderScreeningTask(snapshot) {
  const current = resolveScreeningTaskState(snapshot);
  const labels = {
    idle: "尚未发起扫描", queued: "扫描已排队", running: "扫描运行中",
    completed: "扫描已完成", partial: "扫描部分完成", failed: "扫描失败",
    unavailable: "任务 API 尚未接入", loading: "正在读取任务", error: "读取失败", unknown: "状态未知"
  };
  document.querySelectorAll("[data-screening-run-state]").forEach((node) => {
    node.hidden = node.dataset.screeningRunState !== current;
  });
  const pill = $("#screening-run-status-pill");
  pill.textContent = labels[current] || labels.unknown;
  pill.className = "availability-pill " + (current === "completed" ? "is-local" : ["partial", "failed", "error"].includes(current) ? "is-unavailable" : "is-readonly");
  setText("#screening-summary-run", current === "idle" ? "未开始" : labels[current] || "未知");
  return current;
}

function renderScreeningCandidates(snapshot) {
  const current = resolveScreeningCollectionState(snapshot, "candidates");
  document.querySelectorAll("[data-screening-results-state]").forEach((node) => {
    node.hidden = node.dataset.screeningResultsState !== current;
  });
  const pill = $("#screening-results-status-pill");
  pill.textContent = current === "loaded" ? "候选已加载" : current === "empty" ? "无匹配候选" : current === "loading" ? "正在加载" : current === "error" ? "读取失败" : "候选 API 待接入";
  pill.className = "availability-pill " + (current === "loaded" || current === "empty" ? "is-readonly" : "is-unavailable");
  setText("#screening-summary-candidates", current === "loaded" ? String(snapshot.candidates.length) : current === "empty" ? "0" : "—");
  return current;
}

function renderScreeningHistory(snapshot) {
  const current = resolveScreeningCollectionState(snapshot, "items");
  document.querySelectorAll("[data-screening-history-state]").forEach((node) => {
    node.hidden = node.dataset.screeningHistoryState !== current;
  });
  const pill = $("#screening-history-status-pill");
  pill.textContent = current === "loaded" ? "历史已加载" : current === "empty" ? "无匹配历史" : current === "loading" ? "正在加载" : current === "error" ? "读取失败" : "历史 API 待接入";
  pill.className = "availability-pill " + (current === "loaded" || current === "empty" ? "is-readonly" : "is-unavailable");
  return current;
}

  /**
   * 其他标签页改动筛选方案存储时同步列表并提示冲突。
   * 返回 true 表示该事件与筛选方案有关，已处理。
   */
  function handleStorageChange(event) {
    const cleared = event.key === null;
    if (!cleared && event.key !== SCREENING_PLANS_KEY) return false;
    const plansState = readScreeningPlans();
    renderScreeningPlans();
    const feedback = $("#screening-condition-feedback");
    if (!plansState.readable || !plansState.valid) {
      if (feedback) {
        feedback.textContent = "其他标签页的筛选方案存储不可读取或格式异常；当前草稿已保留，保存与删除已暂停。";
        feedback.dataset.state = "error";
      }
    } else if (selectedScreeningPlanId && selectedScreeningPlanSnapshot) {
      const remotePlan = plansState.plans.find((item) => item.id === selectedScreeningPlanId);
      if (screeningPlanSnapshot(remotePlan) !== selectedScreeningPlanSnapshot && feedback) {
        feedback.textContent = remotePlan
          ? "方案已在其他标签页修改；当前未保存草稿已保留，保存将被阻止。请重新载入或另存为新方案。"
          : "方案已在其他标签页删除；当前未保存草稿已保留，不能复活原方案，可另存为新方案。";
        feedback.dataset.state = "error";
      }
    } else if (feedback) {
      feedback.textContent = cleared ? "本地筛选方案存储已清空。" : "其他标签页已更新筛选方案列表。";
      feedback.dataset.state = "info";
    }
    return true;
  }

  return {
    renderScreeningCapability,
    renderScreeningTask,
    renderScreeningCandidates,
    renderScreeningHistory,
    renderScreeningPlans,
    invalidateScreeningLocalResults,
    handleStorageChange
  };
}
