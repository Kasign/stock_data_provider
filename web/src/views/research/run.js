// 研究中心 · 研究任务：Run 状态、阶段事件、结果加载与轮询控制。
// 全局任务状态由主入口持有，这里只读写同一个 state 对象；历史引用与视图跳转由主入口注入。

import { $, setText } from "../../lib/dom.js";
import { formatDateTime, isRetryableApiError, normalizeAnalysisSymbol, parseAnalysisSymbols, runStatusLabel, sanitizeFailureCode, taskStatusLabel } from "../../format.js";
import {
  cancelResearchflowRun,
  createQuantResearchRun,
  createReportResearchRun,
  getLatestTradingDay,
  getResearchflowTemplates,
  getQuantResearchReportView,
  getQuantResearchResultsView,
  getQuantResearchStrategyEvaluationView,
  getQuantResearchRunView,
  getResearchflowRunAttempts
} from "../../api.js";
import { projectTemplateCatalog } from "../../researchflow-flow.js";
import { buildTaskEventListViewModel } from "../../task-event-list-view-model.js";
import { buildTaskFlowSummaryViewModel } from "../../task-flow-summary-view-model.js";
import { buildTaskEventNode } from "../../task-event-node.js";
import { taskEventStatusKey, taskEventStatusLabel, taskEventStatusTone } from "../../task-event-format.js";
import { renderRunStatusView, renderSelectedTaskEventView } from "../../task-event-view.js";
import { renderTaskResultView } from "../../task-result-view.js";
import { mapRunStatusToTaskStatus, researchSymbol, runStageToTaskEvent, summarizeRunStages } from "../../researchflow-flow-adapters.js";
import { renderResearchflowResultsView, renderStrategyEvaluationView } from "../../researchflow-result-view.js";
import { renderRunReportView } from "../../run-report-view.js";

// 结果读取失败后的重试退避，只用于 Run 结果加载。
const RUN_RESULT_RETRY_DELAYS_MS = [1000, 2500, 5000];

// 终态集合：进入这些状态后停止轮询。
const TERMINAL_TASK_STATUSES = new Set(["succeeded", "partial", "failed"]);

// 任务状态全集：创建响应与轮询结果都按此校验，非法状态不接管界面。
const TASK_STATUSES = new Set(["queued", "running", "succeeded", "partial", "failed"]);

/**
 * @param {{
 *   state: object,
 *   errorMessage: (error: unknown) => string,
 *   persistTaskReference: () => void,
 *   responseIdentityError: (payload: unknown, label: string) => string,
 *   setQualityPill: (node: HTMLElement | null, quality: string, label?: string) => void,
 *   refreshWatchlist: () => void
 * }} ctx
 */
export function createResearchRunView(ctx) {
  const { state, errorMessage, persistTaskReference, responseIdentityError, setQualityPill, refreshWatchlist, refreshHistoryAfterRunCreate, setRecentTasksFeedback } = ctx;
  // 当前 Run 的策略 Stage Output 仅在相同 RunRef 下展示，切换 Run 时不会串用旧结果。
  let currentStrategyEvaluation = null;

// 完整报告是否可创建由服务端模板清单决定，不在前端猜测模板是否注册。
const TEMPLATE_BLOCKER_TEXT = Object.freeze({
  researchflow_capacity_not_configured: "服务端未配置 Researchflow Capacity",
  complete_report_projector_unavailable: "服务端未装配完整报告投影器"
});
let templateCatalog = { completeReportAvailable: false, blocker: "", loaded: false, failed: false };

// 分析时点默认值：后端返回的上一个 A 股交易日。
// 周末/节假日发起的分析必须回退到最近交易日，否则 PIT 门禁会因窗口上界落在非交易日而拒绝。
let previousTradingDay = "";
let previousTradingDayLoaded = false;

function updateSystemAsOfHint() {
  const input = $("#task-asof-date");
  const hint = $("#task-system-asof-hint");
  if (!hint) return;
  const date = typeof input?.value === "string" ? input.value.trim() : "";
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    hint.textContent = "信息截止时间：选择交易日后固定为该日 23:59:59（北京时间）。";
    return;
  }
  const utc = new Date(date + "T23:59:59+08:00").toISOString().replace(".000Z", "Z");
  hint.textContent = "信息截止时间：" + date + " 23:59:59（北京时间；UTC " + utc + "）。";
}

async function loadPreviousTradingDay() {
  const input = $("#task-asof-date");
  if (!input) return;
  const hint = $("#task-asof-date-hint");
  input.oninput = updateSystemAsOfHint;
  input.onchange = updateSystemAsOfHint;
  try {
    const response = await getLatestTradingDay(state.settings);
    const day = typeof response?.trading_day === "string" ? response.trading_day.trim() : "";
    if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) {
      throw new Error("服务端未返回有效交易日");
    }
    previousTradingDay = day;
    // 保留用户选择的历史交易日，但清理浏览器保存的未来日期。
    if (!input.value || input.value > day) input.value = day;
    input.max = day;
    updateSystemAsOfHint();
    if (hint) hint.textContent = "默认分析上一个交易日（" + day + "）；可选择更早的交易日。";
  } catch {
    previousTradingDay = "";
    updateSystemAsOfHint();
    if (hint) hint.textContent = "上一个交易日暂不可用，请手动选择分析时点（交易日）。";
  }
  previousTradingDayLoaded = true;
}

function renderOutputKindState() {
  const select = $("#task-output-kind");
  const hint = $("#task-output-kind-hint");
  if (!select) return;
  const option = select.querySelector('option[value="complete_report"]');
  if (option) option.disabled = !templateCatalog.completeReportAvailable;
  if (!templateCatalog.completeReportAvailable && select.value === "complete_report") {
    select.value = "summary_only";
  }
  if (!hint) return;
  if (!templateCatalog.loaded) {
    hint.textContent = "正在读取服务端模板清单…";
  } else if (templateCatalog.completeReportAvailable) {
    hint.textContent = "完整报告会调用已配置的 LLM 生成非权威解释，并在终态产出报告。";
  } else if (templateCatalog.failed) {
    hint.textContent = "模板清单读取失败，已锁定为量化摘要。";
  } else {
    hint.textContent = "完整报告当前不可用：" +
      (TEMPLATE_BLOCKER_TEXT[templateCatalog.blocker] || "服务端未注册完整报告模板");
  }
}

async function refreshTemplateCatalog() {
  try {
    const response = await getResearchflowTemplates(state.settings);
    templateCatalog = { ...projectTemplateCatalog(response), loaded: true, failed: false };
  } catch {
    templateCatalog = { completeReportAvailable: false, blocker: "", loaded: true, failed: true };
  }
  renderOutputKindState();
}

function renderRunStatus(status = "") {
  renderRunStatusView({
    target: $("#task-run-status-pill"),
    status,
    runId: state.runId,
    runStatusLabel
  });
}

function openRunFlowDrawer() {
  const dialog = $("#run-flow-dialog");
  if (!dialog.open) dialog.show();
}


function renderTaskFlowSummary() {
  const eventsCount = $("#task-summary-event-count");
  const latestEvent = $("#task-summary-latest-event");
  const quality = $("#task-summary-quality");
  const warningCount = $("#task-summary-warning-count");
  if (!eventsCount || !latestEvent || !quality || !warningCount) return;
  const viewModel = buildTaskFlowSummaryViewModel({
    taskLoaded: state.taskEventsLoaded,
    taskId: state.taskId,
    taskEvents: [...state.taskEvents.values()],
    taskEventsError: state.taskEventsError,
    runResult: state.runResult,
    formatDateTime
  });
  eventsCount.textContent = viewModel.eventsCount;
  latestEvent.textContent = viewModel.latestEvent;
  quality.textContent = viewModel.quality;
  quality.className = "run-flow-summary-value " + viewModel.qualityClass;
  warningCount.textContent = viewModel.warningCount;
}

function renderSelectedTaskEvent(item) {
  const inspector = $(".run-flow-event-inspector");
  if (inspector) {
    const sequence = item ? String(item.sequence) : "";
    const selectionChanged = inspector.dataset.selectedSequence !== sequence;
    if (selectionChanged) {
      inspector.open = Boolean(item);
      if (item) inspector.scrollIntoView({ block: "nearest" });
    }
    inspector.dataset.selectedSequence = sequence;
  }
  renderSelectedTaskEventView({
    panel: $("#task-event-detail"),
    detailLayout: $("#task-detail"),
    title: $("#task-event-detail-title"),
    message: $("#task-event-detail-message"),
    status: $("#task-event-detail-status"),
    fieldsRoot: $("#task-event-detail-fields"),
    json: $("#task-event-json"),
    item,
    formatDateTime,
    taskEventStatusKey,
    taskEventStatusLabel,
    taskEventStatusTone
  });
}
function renderTask(task) {
  state.taskStatus = task.status || state.taskStatus;
  state.taskFailureCode = sanitizeFailureCode(task.failure_code);
  state.taskErrorMessage = typeof task.error_message === "string" ? task.error_message.replace(/[\u0000-\u001f\u007f]/g, " ").trim().slice(0, 240) : "";
  if (typeof task.created_at === "string" && task.created_at) state.taskCreatedAt = task.created_at;
  if (task.run_id) state.runId = task.run_id;
  if (task.task_type) state.taskType = task.task_type;
  if (Array.isArray(task.symbols)) state.taskSymbols = task.symbols;
  persistTaskReference();
  setQualityPill($("#task-status-pill"), task.status === "succeeded" ? "valid" : task.status === "partial" ? "degraded" : task.status === "failed" ? "invalid" : "unknown", taskStatusLabel(task.status));
  renderRunStatus(state.runResult?.status || "");
  $("#task-empty").hidden = true;
  $("#task-detail").hidden = false;
  setText("#task-id-value", task.task_id || state.taskId);
  setText("#task-symbols-value", (state.taskSymbols.length ? state.taskSymbols.join(", ") : "标的未报告") + " · " + (state.taskType || "任务类型未报告"));
  setText("#task-run-id", task.run_id || state.runId);
  setText("#task-current-stage", task.current_stage || (task.status === "queued" ? "等待 Worker" : "未报告"));
  setText("#task-completed", task.completed_stages ?? "未报告");
  setText("#task-created", formatDateTime(task.created_at));
  setText("#task-started", formatDateTime(task.started_at));
  setText("#task-finished", formatDateTime(task.finished_at));
  const failureCode = state.taskFailureCode;
  const message = state.taskErrorMessage;
  const errorRoot = $("#task-error");
  errorRoot.hidden = !message && !failureCode;
  $("#task-error-title").textContent = task.status === "failed" ? "任务执行失败" : "任务异常信息";
  const errorMessage = $("#task-error-message");
  errorMessage.hidden = !message;
  errorMessage.textContent = message;
  const errorCode = $("#task-error-code");
  errorCode.hidden = !failureCode;
  errorCode.textContent = failureCode ? "错误代码：" + failureCode : "";
  syncCancelButton(task.status);
  $("#task-poll-label").textContent = TERMINAL_TASK_STATUSES.has(task.status)
    ? "任务已结束"
    : state.taskEventsUnavailable
      ? "任务状态每 2.5 秒刷新；阶段事件接口暂不可用，点击“立即刷新状态”可重新尝试。"
      : "每 2.5 秒轮询服务端状态";
  renderTaskFlowSummary();
  // 自选股页可能在后台继续跟踪任务；同步最新的 Task 状态。
  if (state.view === "watchlist") refreshWatchlist();
}

function renderTaskEvents() {
  const readStatus = $("#task-events-read-status");
  if (readStatus) {
    const messages = [];
    if (state.taskEventsError) messages.push("阶段状态读取提示：" + state.taskEventsError);
    if (state.runAttemptsError) messages.push("Attempt 历史读取提示：" + state.runAttemptsError);
    readStatus.hidden = messages.length === 0;
    readStatus.textContent = messages.length ? messages.join("；") + "。已保留当前可用事件；Run 状态仍可独立刷新。" : "";
  }
  const list = $("#task-events");
  list.replaceChildren();
  const viewModel = buildTaskEventListViewModel({
    items: [...state.taskEvents.values()],
    filter: state.taskEventFilter,
    selectedSequence: state.selectedTaskEventSequence
  });
  state.taskEventFilter = viewModel.filter;
  const { allEvents, events, filterCounts, filterLabels } = viewModel;
  document.querySelectorAll("[data-task-event-filter]").forEach((button) => {
    const key = button.dataset.taskEventFilter || "all";
    button.setAttribute("aria-pressed", String(key === state.taskEventFilter));
    const count = button.querySelector("[data-filter-count]");
    if (count) count.textContent = String(filterCounts[key] ?? 0);
  });
  const summary = $("#task-event-filter-summary");
  if (summary) summary.textContent = "筛选：" + filterLabels[state.taskEventFilter] + " · 显示 " + events.length + "/" + allEvents.length + " 条阶段事件";
  if (!allEvents.length) {
    const empty = document.createElement("div");
    empty.className = "empty-row";
    empty.textContent = state.taskEventsError
      ? "当前没有可显示的阶段事件。请查看上方读取提示；任务状态仍可独立刷新，点击“立即刷新状态”可重试。"
      : state.taskEventsLoaded
        ? "服务端目前没有持久化阶段事件。排队期间事件数组可以为空。"
        : "等待服务端阶段事件读取。";
    list.append(empty);
    renderSelectedTaskEvent(null);
    renderTaskFlowSummary();
    return;
  }
  if (!events.length) {
    const empty = document.createElement("div");
    empty.className = "empty-row";
    empty.textContent = "当前筛选条件下没有匹配事件（已读取 " + allEvents.length + " 条）。选择“全部”查看所有阶段。";
    list.append(empty);
    renderSelectedTaskEvent(null);
    renderTaskFlowSummary();
    return;
  }

  state.selectedTaskEventSequence = viewModel.selectedSequence;

  events.forEach((item) => {
    const sequence = Number(item.sequence);
    const selected = sequence === Number(state.selectedTaskEventSequence);
    const node = buildTaskEventNode({
      document,
      item,
      selected,
      expanded: state.expandedTaskEventSequences.has(sequence),
      formatDateTime,
      taskEventStatusKey,
      taskEventStatusLabel
    });
    node.addEventListener("toggle", () => {
      if (node.open) state.expandedTaskEventSequences.add(sequence);
      else state.expandedTaskEventSequences.delete(sequence);
    });
    list.append(node);
  });

  const selected = events.find((item) => Number(item.sequence) === Number(state.selectedTaskEventSequence));
  renderSelectedTaskEvent(selected || null);
  renderTaskFlowSummary();
}

function renderTaskResult(result, report = null) {
  $("#run-flow-result-empty")?.setAttribute("hidden", "");
  state.runResult = result || null;
  state.runReport = report || null;
  state.runResultReadStatus = "";
  state.runResultReadError = "";
  const isReport = Boolean(report) && report.isFullReport === true;
  const isDowngraded = result && result.isFullReport === false;
  const resolvedRunRef = isReport ? report.runRef : isDowngraded ? result.runRef : result?.run_id;
  state.runId = resolvedRunRef || state.runId;
  renderRunStatus((isReport || isDowngraded) ? state.taskStatus : (result?.status || ""));
  renderTaskFlowSummary();
  persistTaskReference();
  if (isReport) {
    // RunResult（SRV-CTR-001 run-report-response-1.0.0）可能是完整研究报告或执行诊断报告；
    // 两种视图都来自持久化内容，页面不自行补造研究结论或 Risk 状态。
    renderRunReportView({ document, view: report, runStatusLabel: taskStatusLabel, runSummary: state.runView?.resultSummary || null });
  } else if (isDowngraded) {
    // 授权领域结果（SRV-CTR-001 1.1.0）：明确非完整研究报告，risk 无 payload。
    renderResearchflowResultsView({
      document, view: result, runStatusLabel: taskStatusLabel,
      runStatus: state.taskStatus, runSummary: state.runView?.resultSummary || null
    });
  } else {
    renderTaskResultView({ document, result, runStatusLabel, fallbackRunId: state.runId });
  }
  if (currentStrategyEvaluation?.runRef === state.runId) {
    renderStrategyEvaluationView({ document, evaluation: currentStrategyEvaluation });
  }
  // Run 结果可能在用户停留自选股页面时到达，刷新卡片中的结果摘要。
  if (state.view === "watchlist") refreshWatchlist();
}

function setTaskRefreshBusy(busy) {
  const button = $("#refresh-task");
  if (!button) return;
  button.disabled = Boolean(busy);
  if (busy) {
    button.setAttribute("aria-busy", "true");
    button.textContent = "刷新中…";
  } else {
    button.removeAttribute("aria-busy");
    button.textContent = "立即刷新状态";
  }
}

function setRunResultReloadBusy(busy) {
  const button = $("#reload-run-result");
  if (!button) return;
  button.disabled = Boolean(busy);
  if (busy) {
    button.setAttribute("aria-busy", "true");
    button.textContent = "读取中…";
  } else {
    button.removeAttribute("aria-busy");
    button.textContent = "重新读取结果";
  }
}

function releaseRunResultReloadBusy() {
  try {
    setRunResultReloadBusy(false);
  } catch (error) {
    // 结果按钮的 DOM 更新失败不能中断任务/连接上下文的状态清理。
    try {
      const message = typeof error?.message === "string" ? error.message : "未知异常";
      state.runResultReadError = [
        state.runResultReadError,
        "恢复结果读取按钮失败：" + message
      ].filter(Boolean).join("；");
    } catch {
      // 状态记录也失败时仍必须继续完成上下文切换。
    }
  }
}

async function loadTaskRunResult(runId, expectedTaskId) {
  const runBase = state.runBase || state.settings.analysisBase;
  if (runBase !== state.settings.analysisBase || state.taskId !== expectedTaskId) return;
  if ($("#reload-run-result")?.disabled && ["loading", "retrying"].includes(state.runResultReadStatus)) return;
  abortRunResultRequest();
  const controller = new AbortController();
  state.runResultController = controller;
  const requestSettings = { ...state.settings, analysisBase: runBase };
  const endpointGeneration = state.analysisConnectionGeneration;
  const generation = ++state.runResultGeneration;
  let retries = 0;
  const retainedPreviousResult = Boolean(state.runResult && state.runResult.runRef === runId);
  const retainedResultNotice = retainedPreviousResult
    ? "页面保留的是此前已成功读取的同一 Run 结果，本次读取尚未确认。"
    : "";
  try {
    // 忙碌锁自身也可能遇到 DOM 异常，必须处于统一 catch/finally 保护内。
    setRunResultReloadBusy(true);
    state.runResultReadStatus = "loading";
    state.runResultReadError = "";
    if (state.view === "watchlist") refreshWatchlist();
    $("#task-result-section").hidden = false;
    $("#task-result-note").textContent =
      "正在读取已保存的 Run 结果…" + (retainedResultNotice ? " " + retainedResultNotice : "");

    while (true) {
      if (generation !== state.runResultGeneration || state.taskId !== expectedTaskId ||
          endpointGeneration !== state.analysisConnectionGeneration || state.runBase !== runBase ||
          state.settings.analysisBase !== runBase) return;

      try {
        const [resultOutcome, reportOutcome, strategyOutcome] = await Promise.allSettled([
          getQuantResearchResultsView(requestSettings, runId, { signal: controller.signal }),
          getQuantResearchReportView(requestSettings, runId, { signal: controller.signal }),
          getQuantResearchStrategyEvaluationView(requestSettings, runId, controller.signal)
        ]);
        if (generation !== state.runResultGeneration || state.taskId !== expectedTaskId ||
            endpointGeneration !== state.analysisConnectionGeneration || state.runBase !== runBase ||
            state.settings.analysisBase !== runBase) return;

        let result = null;
        let resultReadError = "";
        if (resultOutcome.status === "fulfilled") {
          if (resultOutcome.value?.runRef === runId) {
            result = resultOutcome.value;
          } else {
            resultReadError = responseIdentityError(resultOutcome.value?.runRef
              ? "Run 结果接口返回了其他 Run 的结果，已忽略。"
              : "Run 结果接口未返回 run_ref，已忽略该响应。");
          }
        } else {
          resultReadError = errorMessage(resultOutcome.reason);
        }

        let strategyEvaluation = null;
        let strategyReadError = "";
        if (strategyOutcome.status === "fulfilled") {
          if (strategyOutcome.value === null || strategyOutcome.value?.runRef === runId) {
            strategyEvaluation = strategyOutcome.value;
          } else {
            strategyReadError = responseIdentityError("策略评估接口返回了其他 Run 的结果，已忽略。");
          }
        } else {
          strategyReadError = errorMessage(strategyOutcome.reason);
        }

        currentStrategyEvaluation = strategyEvaluation;
        let report = null;
        let reportReadError = "";
        if (reportOutcome.status === "fulfilled") {
          report = reportOutcome.value;
          if (report && report.runRef !== runId) {
            reportReadError = responseIdentityError("完整报告接口返回了其他 Run 的报告，已忽略。");
            report = null;
          }
        } else {
          reportReadError = errorMessage(reportOutcome.reason);
        }

        // 三个读取入口互相独立：策略 Stage Output 不冒充 Quant Result 或完整报告；
        // 任一结果可用时都先展示已读取内容。
        if (report) {
          state.runId = runId;
          persistTaskReference();
          renderTaskResult(result, report);
          if (resultReadError) {
            const note = $("#task-result-note");
            if (note) note.textContent = (note.textContent ? note.textContent + " " : "") +
              "授权领域结果接口暂不可用：" + resultReadError;
          }
          if (strategyReadError) {
            const note = $("#task-result-note");
            if (note) note.textContent = (note.textContent ? note.textContent + " " : "") +
              "策略评估结果暂不可读：" + strategyReadError;
          }
          return;
        }
        if (result) {
          state.runId = runId;
          persistTaskReference();
          renderTaskResult(result, null);
          if (reportReadError) {
            const note = $("#task-result-note");
            if (note) note.textContent = (note.textContent ? note.textContent + " " : "") +
              "完整报告暂时不可读：" + reportReadError;
          }
          if (strategyReadError) {
            const note = $("#task-result-note");
            if (note) note.textContent = (note.textContent ? note.textContent + " " : "") +
              "策略评估结果暂不可读：" + strategyReadError;
          }
          return;
        }
        if (strategyEvaluation) {
          state.runId = runId;
          persistTaskReference();
          renderTaskResult(null, null);
          return;
        }
        let error;
        if (resultOutcome.status === "rejected" && isRetryableApiError(resultOutcome.reason)) {
          error = resultOutcome.reason;
        } else if (reportOutcome.status === "rejected" && isRetryableApiError(reportOutcome.reason)) {
          error = reportOutcome.reason;
        } else if (strategyOutcome.status === "rejected" && isRetryableApiError(strategyOutcome.reason)) {
          error = strategyOutcome.reason;
        } else if (resultOutcome.status === "rejected") {
          error = resultOutcome.reason;
        } else {
          error = new Error(resultReadError || reportReadError || "Run 结果与完整报告均不可用");
        }
        if (resultReadError) error.message = resultReadError;
        if (reportReadError) error.message += "；完整报告：" + reportReadError;
        if (strategyReadError) error.message += "；策略评估：" + strategyReadError;
        throw error;
      } catch (error) {
        if (generation !== state.runResultGeneration || state.taskId !== expectedTaskId ||
            endpointGeneration !== state.analysisConnectionGeneration || state.runBase !== runBase ||
            state.settings.analysisBase !== runBase) return;
        const delay = RUN_RESULT_RETRY_DELAYS_MS[retries];
        if (delay !== undefined && !error.responseContractError && isRetryableApiError(error)) {
          retries += 1;
          state.runResultReadStatus = "retrying";
          state.runResultReadError = errorMessage(error);
          if (state.view === "watchlist") refreshWatchlist();
          $("#task-result-note").textContent =
            "Run 结果暂时不可读（" + errorMessage(error) + "），将在 " + delay / 1000 +
            " 秒后重试（" + retries + "/" + RUN_RESULT_RETRY_DELAYS_MS.length + "）…" +
            (retainedResultNotice ? " " + retainedResultNotice : "");
          await new Promise((resolve) => window.setTimeout(resolve, delay));
          continue;
        }
        $("#task-result-note").textContent =
          "读取结果失败：" + errorMessage(error) + "。可点击“重新读取结果”或“立即刷新状态”重试。" +
          (retainedPreviousResult ? " 页面保留的是此前已成功读取的同一 Run 结果，本次读取未成功，不代表结果已更新。" : "");
        state.runResultReadStatus = "error";
        state.runResultReadError = errorMessage(error);
        if (state.view === "watchlist") refreshWatchlist();
        return;
      }
    }
  } catch (error) {
    if (generation !== state.runResultGeneration || state.taskId !== expectedTaskId ||
        endpointGeneration !== state.analysisConnectionGeneration || state.runBase !== runBase ||
        state.settings.analysisBase !== runBase) return;

    const describeErrorSafely = (value) => {
      try {
        return errorMessage(value);
      } catch {
        return "未知异常";
      }
    };
    const appendReadDiagnostic = (message) => {
      try {
        state.runResultReadError = [state.runResultReadError, message].filter(Boolean).join("；");
      } catch {
        // 错误状态本身无法写入时，不再让诊断路径产生第二个异常。
      }
    };
    const message = describeErrorSafely(error);
    try {
      state.runResultReadStatus = "error";
    } catch {}
    try {
      state.runResultReadError = message;
    } catch {}

    try {
      const note = $("#task-result-note");
      if (note) {
        note.textContent =
          "读取 Run 结果时发生意外错误：" + message + "。请检查页面状态后重新读取。";
      }
    } catch (noteError) {
      appendReadDiagnostic("错误提示更新失败：" + describeErrorSafely(noteError));
    }

    if (state.view === "watchlist") {
      try {
        refreshWatchlist();
      } catch (renderError) {
        appendReadDiagnostic("自选股卡片刷新失败：" + describeErrorSafely(renderError));
      }
    }
  } finally {
    if (state.runResultController === controller) state.runResultController = null;
    // 旧任务的迟到 finally 不能解锁新任务的读取按钮；解锁异常也不得向外传播。
    if (generation === state.runResultGeneration) {
      try {
        setRunResultReloadBusy(false);
      } catch (unlockError) {
        try {
          state.runResultReadError = [
            state.runResultReadError,
            "重新启用结果读取按钮失败：" + (typeof unlockError?.message === "string" ? unlockError.message : "未知异常")
          ].filter(Boolean).join("；");
        } catch {
          // 最终收尾本身必须保持不抛错。
        }
      }
    }
  }
}
function abortRunResultRequest() {
  const controller = state.runResultController;
  state.runResultController = null;
  try {
    controller?.abort();
  } catch {
    // 取消旧结果请求失败不能阻断任务上下文切换。
  }
}

function pauseTaskPollingForHiddenPage() {
  if (!state.taskId || (!state.pollTimer && !state.pollController)) return;
  state.pollPausedForVisibility = true;
  stopTaskPolling();
}

function resumeTaskPollingAfterVisiblePage() {
  if (!state.pollPausedForVisibility) return;
  state.pollPausedForVisibility = false;
  if (!state.taskId) return;
  if (document.hidden) {
    state.pollPausedForVisibility = true;
    return;
  }
  void pollTaskSafely(state.pollGeneration);
}

function stopTaskPolling() {
  const timer = state.pollTimer;
  const controller = state.pollController;
  state.pollTimer = null;
  state.pollController = null;
  // 先失效当前代际，再取消旧请求；迟到回包仍由代际校验兜底。
  state.pollGeneration += 1;
  try {
    controller?.abort();
  } catch (error) {
    try {
      state.taskStatusError = [state.taskStatusError, "取消旧任务请求失败：" + (error?.message || "未知异常")]
        .filter(Boolean).join("；");
    } catch {}
  }
  try {
    if (timer) window.clearTimeout(timer);
  } catch (error) {
    try {
      const message = typeof error?.message === "string" ? error.message : "未知异常";
      state.taskStatusError = [state.taskStatusError, "清除任务轮询定时器失败：" + message]
        .filter(Boolean).join("；");
    } catch {}
  }
  try {
    setTaskRefreshBusy(false);
  } catch (error) {
    try {
      const message = typeof error?.message === "string" ? error.message : "未知异常";
      state.taskStatusError = [state.taskStatusError, "恢复任务刷新按钮失败：" + message]
        .filter(Boolean).join("；");
    } catch {
      // 按钮 DOM 不可用时仍保持代际已失效，不能中断调用方的上下文清理。
    }
  }
}

function applyRunAttemptHistory(view, runRef, attemptsResult) {
  const attemptsByStage = new Map();
  let attemptHistoryError = "";
  let attemptHistoryLoaded = false;
  if (attemptsResult?.status === "fulfilled") {
    const history = attemptsResult.value;
    const stageRefs = new Set(view.stages.map((stage) => stage.stageRef));
    if (history?.schema_version !== "1.1.0" || history?.run_ref !== runRef || !Array.isArray(history.attempts) || history.attempts.some((attempt) =>
      !attempt || attempt.schema_version !== "1.1.0" || attempt.run_ref !== runRef || !stageRefs.has(attempt.stage_ref) ||
      !Array.isArray(attempt.reason_codes) || attempt.reason_codes.some(value => typeof value !== "string" || !value.trim()) ||
      !Array.isArray(attempt.diagnostic_refs) || attempt.diagnostic_refs.some(value => typeof value !== "string" || !value.trim()) ||
      typeof attempt.attempt_ref !== "string" || !attempt.attempt_ref ||
      !Number.isInteger(attempt.attempt_no) || attempt.attempt_no < 1 ||
      typeof attempt.status !== "string" || typeof attempt.started_at !== "string"
    )) {
      attemptHistoryError = "服务端 Attempt 历史响应结构或 Run/Stage 身份不一致";
    } else {
      attemptHistoryLoaded = true;
      for (const attempt of history.attempts) {
        const list = attemptsByStage.get(attempt.stage_ref) || [];
        list.push(attempt);
        attemptsByStage.set(attempt.stage_ref, list);
      }
    }
  } else if (attemptsResult?.status === "rejected") {
    attemptHistoryError = errorMessage(attemptsResult.reason);
  }
  state.runAttemptsLoaded = attemptHistoryLoaded;
  state.runAttemptsError = attemptHistoryError;
  state.taskEvents.clear();
  let sequence = 0;
  for (const stage of view.stages) {
    sequence += 1;
    const event = runStageToTaskEvent(stage, sequence, {
      attempts: attemptsByStage.get(stage.stageRef) || [],
      loaded: attemptHistoryLoaded,
      error: attemptHistoryError
    });
    state.taskEvents.set(event.sequence, event);
    state.taskSequence = Math.max(state.taskSequence, event.sequence);
  }
  renderTaskEvents();
}

async function pollTask(generation = state.pollGeneration) {
  if (!state.taskId || generation !== state.pollGeneration) return;
  const runRef = state.taskId;
  const runBase = state.runBase || state.settings.analysisBase;
  if (runBase !== state.settings.analysisBase) return;
  const requestSettings = { ...state.settings, analysisBase: runBase };
  const endpointGeneration = state.analysisConnectionGeneration;

  // Attempt 是补充历史，不得阻塞 Run/Stage 状态刷新。每个 Run 同时只保留一个
  // Attempt 请求；请求完成后缓存结果并更新当前 Run 的节点，下一轮轮询再刷新。
  if (state.runAttemptsRequestRunRef !== runRef || !state.runAttemptsPromise) {
    const attemptRequest = getResearchflowRunAttempts(requestSettings, runRef)
      .then((value) => ({ status: "fulfilled", value }))
      .catch((reason) => ({ status: "rejected", reason }));
    state.runAttemptsRequestRunRef = runRef;
    state.runAttemptsPromise = attemptRequest;
    attemptRequest.then((result) => {
      if (state.runAttemptsPromise !== attemptRequest) return;
      state.runAttemptsPromise = null;
      if (state.taskId !== runRef || state.runBase !== runBase ||
          state.settings.analysisBase !== runBase ||
          state.analysisConnectionGeneration !== endpointGeneration) return;
      state.runAttemptsResult = { runRef, result };
      if (state.runView?.runRef === runRef) {
        applyRunAttemptHistory(state.runView, runRef, result);
      }
    });
  }

  const controller = new AbortController();
  state.pollController = controller;
  let viewResult;
  try {
    const view = await getQuantResearchRunView(requestSettings, runRef, controller.signal);
    viewResult = { status: "fulfilled", value: view };
  } catch (error) {
    viewResult = { status: "rejected", reason: error };
  }
  if (state.pollController === controller) state.pollController = null;
  if (generation !== state.pollGeneration || runRef !== state.taskId || endpointGeneration !== state.analysisConnectionGeneration || state.runBase !== runBase || state.settings.analysisBase !== runBase) return;

  let taskError = null;

  if (viewResult.status === "fulfilled") {
    const view = viewResult.value;
    if (view.runRef !== runRef) {
      taskError = responseIdentityError("Run 状态接口返回了其他 Run 的结果，已忽略。");
    } else {
      // 用 Stage 投影替换事件流；序号按聚合顺序生成，不伪造时间戳或 attempt。
      state.taskEventsLoaded = true;
      state.taskEventsError = "";
      state.runView = view;
      const cachedAttempts = state.runAttemptsResult?.runRef === runRef
        ? state.runAttemptsResult.result
        : null;
      applyRunAttemptHistory(view, runRef, cachedAttempts);
      const taskStatus = mapRunStatusToTaskStatus(view.status);
      // 每个 Stage 的原因只留在自己的节点上；Run 级最多给一条汇总，不再把所有
      // Stage 的 reason code 拼成一行冒充"共同失败原因"。
      const summary = summarizeRunStages(view.stages, taskStatus);
      const task = {
        task_id: runRef,
        run_id: runRef,
        status: taskStatus,
        created_at: state.taskCreatedAt,
        symbols: state.taskSymbols,
        task_type: state.taskType,
        current_stage: summary.currentStage,
        completed_stages: summary.completedStages,
        failure_code: summary.failureCode,
        error_message: summary.errorMessage
      };
      state.taskStatus = taskStatus;
      state.taskStatusLoading = false;
      state.taskStatusError = "";
      state.taskStatusErrorRetrying = false;
      renderTask(task);
      if (view.terminal) {
        stopTaskPolling();
        void loadTaskRunResult(runRef, runRef);
        return;
      }
    }
  } else {
    taskError = viewResult.reason;
  }

  if (taskError) {
    state.taskStatusLoading = false;
    state.taskStatusError = errorMessage(taskError);
    state.taskStatusErrorRetrying = isRetryableApiError(taskError) && !taskError.responseContractError;
    setQualityPill($("#task-status-pill"), "unknown", state.taskStatusErrorRetrying ? "状态刷新失败" : "状态读取失败");
    if (state.view === "watchlist") refreshWatchlist();
    if (!isRetryableApiError(taskError) || taskError.responseContractError) {
      stopTaskPolling();
      $("#task-poll-label").textContent =
        "自动刷新已暂停：Run 状态读取失败：" + errorMessage(taskError) +
        "。请检查权限、API 配置或 Run 引用，再点击“立即刷新状态”重试。";
      return;
    }
    $("#task-poll-label").textContent =
      "Run 状态刷新失败：" + errorMessage(taskError) + "，5 秒后自动重试…";
    state.pollTimer = window.setTimeout(() => pollTaskSafely(generation), 5000);
    return;
  }
  state.pollTimer = window.setTimeout(() => pollTaskSafely(generation), 2500);
}


function pollTaskSafely(generation = state.pollGeneration) {
  if (document.hidden) {
    if (generation === state.pollGeneration && state.taskId) {
      state.pollPausedForVisibility = true;
      stopTaskPolling();
    }
    return Promise.resolve();
  }
  return pollTask(generation).catch((error) => {
    // 将异常恢复也视为不可信路径：其中任一 UI 更新失败都不能再次拒绝 Promise。
    try {
      // 旧任务的迟到异常不能覆盖当前任务状态或暂停新任务的轮询。
      if (generation !== state.pollGeneration || !state.taskId) return;

      let message = "未知异常";
      try {
        message = errorMessage(error);
      } catch {
        // 错误对象本身不可格式化时仍继续完成轮询收尾。
      }

      const appendRecoveryError = (label, recoveryError) => {
        try {
          state.taskStatusError = [state.taskStatusError, label + errorMessage(recoveryError)]
            .filter(Boolean)
            .join("；");
        } catch {
          // 诊断记录失败不能让异常处理路径再次抛错。
        }
      };

      try {
        state.taskStatusLoading = false;
      } catch (cleanupError) {
        appendRecoveryError("清除状态加载标记失败：", cleanupError);
      }
      try {
        state.taskStatusError = message;
      } catch (cleanupError) {
        appendRecoveryError("记录任务状态错误失败：", cleanupError);
      }
      try {
        state.taskStatusErrorRetrying = false;
      } catch (cleanupError) {
        appendRecoveryError("更新状态重试标记失败：", cleanupError);
      }

      // 先停轮询，再尽力更新诊断；即使某个 DOM 节点或视图渲染异常也不再冒泡。
      try {
        stopTaskPolling();
      } catch (cleanupError) {
        appendRecoveryError("停止自动轮询失败：", cleanupError);
      }
      try {
        setQualityPill($("#task-status-pill"), "unknown", "状态处理失败");
        syncCancelButton(state.taskStatus);
      } catch (renderError) {
        appendRecoveryError("状态徽标更新失败：", renderError);
      }
      try {
        const pollLabel = $("#task-poll-label");
        if (pollLabel) {
          pollLabel.textContent =
            "自动刷新已暂停：处理任务状态时发生意外错误：" + message +
            "。请检查页面状态；问题排除后可点击“立即刷新状态”重试。";
        }
      } catch (renderError) {
        appendRecoveryError("轮询诊断更新失败：", renderError);
      }
      if (state.view === "watchlist") {
        try {
          refreshWatchlist();
        } catch (renderError) {
          appendRecoveryError("自选股卡片刷新失败：", renderError);
        }
      }
    } catch {
      // 最终兜底：异常收敛中的异常也不得形成新的未处理 Promise rejection。
      try {
        state.taskStatusLoading = false;
      } catch {}
      try {
        state.taskStatusErrorRetrying = false;
      } catch {}
      try {
        stopTaskPolling();
      } catch {}
    }
  });
}


async function createTask(event) {
  try { globalThis.__ct = (globalThis.__ct || 0) + 1; } catch {}
  event.preventDefault();
  const feedback = $("#task-create-feedback");
  if (state.isCreatingTask) {
    feedback.hidden = false;
    feedback.textContent = "分析任务正在提交，请等待本次请求完成后再创建下一项。";
    return;
  }
  state.isCreatingTask = true;

  let symbols;
  try {
    symbols = parseAnalysisSymbols($("#task-symbols").value);
  } catch (error) {
    state.isCreatingTask = false;
    feedback.hidden = false;
    feedback.textContent = error.message;
    return;
  }
  let button = null;
  let taskType = "";
  let payload = null;
  let idempotencyKey = "";
  let requestRunBase = state.settings.analysisBase;
  let requestAnalysisGeneration = state.analysisConnectionGeneration;
  let requestSettings = { ...state.settings, analysisBase: requestRunBase };
  let creationContextGeneration = state.taskContextGeneration;
  let creationHistoryGeneration = state.taskHistoryGeneration;

  try {
  feedback.hidden = true;
  feedback.textContent = "";
  button = $("#create-task-button");
  button.disabled = true;
  button.textContent = "正在写入任务队列…";
  taskType = $("#task-type").value;
  payload = { task_type: taskType, symbols };
  idempotencyKey = $("#idempotency-key").value.trim();
  requestRunBase = state.settings.analysisBase;
  requestAnalysisGeneration = state.analysisConnectionGeneration;
  requestSettings = { ...state.settings, analysisBase: requestRunBase };
  state.taskContextGeneration += 1;
  creationContextGeneration = state.taskContextGeneration;
  creationHistoryGeneration = state.taskHistoryGeneration;
  abortRunResultRequest();
  state.runResultGeneration += 1;
  releaseRunResultReloadBusy();
  stopTaskPolling();
  state.taskId = "";
  state.taskCreatedAt = "";
  state.runId = "";
  state.runBase = requestRunBase;
  state.taskSymbols = symbols;
  state.taskType = taskType;
  state.taskStatus = "";
  state.taskFailureCode = "";
  state.taskErrorMessage = "";
  state.taskStatusLoading = false;
  state.taskStatusError = "";
  state.taskStatusErrorRetrying = false;
  setQualityPill($("#task-status-pill"), "unknown", "正在创建");
  state.runResult = null;
  state.runResultReadStatus = "";
  state.runResultReadError = "";
  state.runView = null;
  state.runAttemptsLoaded = false;
  state.runAttemptsError = "";
  state.runAttemptsPromise = null;
  state.runAttemptsRequestRunRef = "";
  state.runAttemptsResult = null;
  state.taskSequence = 0;
  state.taskEventCursor = 0;
  state.taskEvents.clear();
  state.taskEventFilter = "all";
  state.taskEventsLoaded = false;
  state.taskEventsUnavailable = false;
  state.taskEventsError = "";
  state.selectedTaskEventSequence = null;
  state.expandedTaskEventSequences.clear();
  $("#task-result-section").hidden = true;
  $("#run-flow-result-empty")?.removeAttribute("hidden");
  $("#task-result-metrics").replaceChildren();
  $("#task-result-structured").replaceChildren();
  $("#task-result-warnings").replaceChildren();

    // SRV-CTR-001：首批为 quant.research 单标的。取首个标的补交易所后缀；
    // 幂等键留空时生成一个短随机键（契约层要求 1–128 字符，不能为空）。
    const primarySymbol = researchSymbol(symbols[0]);
    const effectiveIdempotencyKey = idempotencyKey || ("webui-" + Date.now() + "-" + Math.random().toString(36).slice(2, 10));
    // 输出类型只能取服务端真实注册的模板：报告模板未注册时不允许发起请求。
    const outputKind = $("#task-output-kind")?.value === "complete_report" ? "complete_report" : "summary_only";
    if (outputKind === "complete_report" && !templateCatalog.completeReportAvailable) {
      // 统一由 finally 恢复提交锁与按钮，这里只给出不可用原因。
      feedback.hidden = false;
      feedback.textContent = "完整报告当前不可用：" +
        (TEMPLATE_BLOCKER_TEXT[templateCatalog.blocker] || "服务端未注册完整报告模板");
      return;
    }
    // 分析时点：优先取用户在日期选择器里选的交易日，未选则回退到后端最近交易日。
    const asOfDateInput = $("#task-asof-date");
    const asOfDateValue = (asOfDateInput && asOfDateInput.value) ? asOfDateInput.value.trim() : "";
    if (asOfDateValue) {
      if (previousTradingDay && asOfDateValue > previousTradingDay) {
        feedback.hidden = false;
        feedback.textContent = "分析日期不能晚于上一个交易日（" + previousTradingDay + "）。";
        return;
      }
      if (!/^\d{4}-\d{2}-\d{2}$/.test(asOfDateValue)) {
        feedback.hidden = false;
        feedback.textContent = "分析时点日期格式无效，请重新选择。";
        return;
      }
      const weekday = new Date(asOfDateValue + "T00:00:00Z").getUTCDay();
      if (weekday === 0 || weekday === 6) {
        feedback.hidden = false;
        feedback.textContent = "分析时点落在周末（非交易日），请选择上一个交易日（" + (previousTradingDay || "见提示") + "）。";
        return;
      }
    }
    const runInput = {
      symbol: primarySymbol,
      idempotencyKey: effectiveIdempotencyKey,
      asOfDate: asOfDateValue || previousTradingDay || undefined
    };
    const selectedStrategy = $("#task-strategy")?.value || "";
    if (selectedStrategy) {
      if (outputKind === "complete_report") {
        feedback.hidden = false;
        feedback.textContent = "当前策略评估 Stage 只接入量化摘要模板；完整报告暂不支持同时选择策略。";
        return;
      }
      const [strategyRef, rawVersion, ...extra] = selectedStrategy.split("|");
      const strategyVersion = Number(rawVersion);
      if (extra.length || !strategyRef || !Number.isSafeInteger(strategyVersion) || strategyVersion < 1) {
        throw new Error("所选策略引用或版本无效，请刷新策略列表后重新选择。");
      }
      runInput.strategyRef = strategyRef;
      runInput.strategyVersion = strategyVersion;
      // Factor Stage 一次只计算一个因子；单规则策略选择了因子时，让本次 Run 计算同一指标。
      const selectedMetricCode = $("#task-strategy")?.selectedOptions?.[0]?.dataset?.metricCode || "";
      if (["ma20_distance", "momentum_5d", "momentum_20d"].includes(selectedMetricCode)) {
        runInput.factorCode = selectedMetricCode;
      }
    }
    if (!runInput.asOfDate) {
      throw new Error("无法确定分析日期，请选择交易日或刷新上一个交易日。");
    }
    try { globalThis.__ctReq = (globalThis.__ctReq || 0) + 1; } catch {}
    button.textContent = "正在创建研究任务…";
    const aggregate = outputKind === "complete_report"
      ? await createReportResearchRun(requestSettings, runInput)
      : await createQuantResearchRun(requestSettings, runInput);
    const run = aggregate?.run || {};
    const responseRunRef = typeof run.run_ref === "string" ? run.run_ref.trim() : "";
    // 把 Run 聚合适配成页面既有 task 结构，后续代际隔离/历史/渲染逻辑保持不变。
    const task = {
      task_id: responseRunRef,
      run_id: responseRunRef,
      status: mapRunStatusToTaskStatus(run.status),
      created_at: run.created_at || "",
      symbols: [primarySymbol],
      task_type: run.template_ref || "quant.research"
    };
    const responseSymbolsMatch = true;
    const responseStatusValid = TASK_STATUSES.has(task.status);
    const responseRunIdValid = Boolean(responseRunRef);
    const responseRunId = responseRunRef;
    const responseStatus = task.status;
    const responseCreatedAt = task.created_at;
    const creationResponseWarnings = [];
    if (symbols.length > 1) creationResponseWarnings.push("当前研究链仅支持单标的，已按首个标的 " + primarySymbol + " 创建（其余 " + (symbols.length - 1) + " 只未提交）");
    if (!responseStatusValid) creationResponseWarnings.push("状态缺失或不受支持");
    if (!responseRunIdValid) creationResponseWarnings.push("Run 引用缺失或格式无效");
    const taskHistoryWasReplaced = creationHistoryGeneration !== state.taskHistoryGeneration;
    if (requestAnalysisGeneration !== state.analysisConnectionGeneration || requestRunBase !== state.settings.analysisBase) {
      if (typeof task?.task_id === "string" && task.task_id.trim()) {
        const endpointRecord = {
          task_id: task.task_id,
          run_id: responseRunId,
          created_at: responseCreatedAt,
          symbols,
          task_type: taskType,
          status: responseStatus,
          updated_at: new Date().toISOString(),
          baseRef: requestRunBase
        };
        if (taskHistoryWasReplaced) {
          setRecentTasksFeedback(
            "任务已在其他研究服务地址创建，但服务端历史刷新状态在提交期间发生变化；本次不覆盖当前页面选择。任务 ID：" + task.task_id + "。切回原地址后可手动核实。",
            "warning"
          );
          feedback.hidden = false;
          feedback.textContent = "旧连接已返回任务 ID，但服务端历史列表状态已变化；当前页面未切换到该 Run。任务 ID：" + task.task_id + "。";
        } else {
          const historyRefreshed = refreshHistoryAfterRunCreate(endpointRecord);
          setRecentTasksFeedback(
            historyRefreshed
              ? "任务已在其他研究服务地址 " + requestRunBase + " 创建，；当前地址已改变，切回原地址后可从服务端历史读取。"
              : "任务已在其他研究服务地址创建，但当前地址未能刷新该服务的历史列表。任务 ID：" + task.task_id + "；请切回原地址核实。",
            "warning"
          );
          feedback.hidden = false;
          feedback.textContent = historyRefreshed
            ? "任务已在旧连接创建并记录；当前界面不会把它绑定到新研究服务。切回原地址后可从最近研究 Run 恢复。"
            : "任务已在旧连接创建；当前连接地址不同，未请求旧服务历史。任务 ID：" + task.task_id + "。";
        }
      } else {
        feedback.hidden = false;
        feedback.textContent = "提交期间研究 API 地址已变化，返回中没有可用 task_id。无法在当前连接确认任务状态；请核实旧服务，避免盲目重复提交。";
      }
      return;
    }
    // 创建请求等待期间可能切换到历史任务；晚到的有效结果只保留引用，不接管当前页面。
    if (creationContextGeneration !== state.taskContextGeneration) {
      if (typeof task?.task_id === "string" && task.task_id.trim()) {
        const endpointRecord = {
          task_id: task.task_id,
          run_id: responseRunId,
          created_at: responseCreatedAt,
          symbols,
          task_type: taskType,
          status: responseStatus,
          updated_at: new Date().toISOString(),
          baseRef: requestRunBase
        };
        if (taskHistoryWasReplaced) {
          setRecentTasksFeedback(
            "新建任务已创建，但服务端历史刷新状态在提交期间发生变化；本次不覆盖当前页面选择。任务 ID：" + task.task_id + "。",
            "warning"
          );
          feedback.hidden = false;
          feedback.textContent = "提交前的任务请求已返回任务 ID，但服务端历史列表状态已变化；当前页面未切换到该 Run。任务 ID：" + task.task_id + "。";
        } else {
          const historyRefreshed = refreshHistoryAfterRunCreate(endpointRecord);
          setRecentTasksFeedback(
            historyRefreshed
              ? "新建 Run 已由服务端保存；当前选中的任务不会被覆盖。"
              : "新建任务已创建，但当前地址未能刷新该服务的历史列表。任务 ID：" + task.task_id + "；当前选中的任务不会被覆盖。",
            "warning"
          );
          feedback.hidden = false;
          feedback.textContent = historyRefreshed
            ? "新建 Run " + task.task_id + " 已写入服务端历史；页面继续跟踪当前选中的任务。"
            : "新建 Run " + task.task_id + " 已创建，但服务端历史列表未能刷新。页面继续跟踪当前选中的任务。";
        }
      } else {
        feedback.hidden = false;
        feedback.textContent = "提交期间当前任务已切换，但新建任务响应没有有效 task_id，无法安全绑定或记录。请核实服务端任务记录，避免盲目重复提交。";
      }
      return;
    }
    if (!task || typeof task.task_id !== "string" || !task.task_id.trim()) {
      const error = new Error("分析服务返回成功响应，但缺少有效 task_id，无法确认任务是否已创建。请检查服务端任务记录后再决定是否重试，避免盲目重复提交。");
      error.creationOutcomeUnknown = true;
      throw error;
    }
    state.suppressedHistoryTaskId = "";
    state.suppressedHistoryRunBase = "";
    state.taskId = task.task_id;
    state.taskCreatedAt = responseCreatedAt;
    state.runId = responseRunId;
    state.runBase = requestRunBase;
    state.taskSymbols = symbols;
    state.taskType = taskType;
    state.taskStatus = responseStatus;
    state.taskStatusLoading = creationResponseWarnings.length > 0;
    persistTaskReference();
    // 新 Run 已由服务端持久化；立即刷新服务端历史，不写浏览器本地历史副本。
    refreshHistoryAfterRunCreate({ baseRef: requestRunBase });
    feedback.hidden = true;
    const normalizedTask = {
      ...task,
      task_id: task.task_id,
      run_id: responseRunId,
      status: responseStatus,
      task_type: task.task_type || taskType,
      symbols: task.symbols,
      current_stage: responseSymbolsMatch ? task.current_stage : "等待服务端确认",
      completed_stages: responseSymbolsMatch ? task.completed_stages : undefined,
      failure_code: responseSymbolsMatch ? task.failure_code : "",
      error_message: responseSymbolsMatch ? task.error_message : ""
    };
    renderTask(normalizedTask);
    if (state.taskStatusLoading) {
      setQualityPill($("#task-status-pill"), "unknown", "正在确认");
    }
    if (creationResponseWarnings.length) {
      $("#task-poll-label").textContent = "创建任务已确认；回包" + creationResponseWarnings.join("、") +
        "。已保留本次请求标的，正在通过服务端状态接口核实。";
    }
    renderTaskEvents();
    openRunFlowDrawer();
    const generation = state.pollGeneration;
    // Researchflow 聚合读取一次取全 Run/Stage；终态后由 pollTask 读取降级领域结果。
    state.pollTimer = window.setTimeout(() => pollTaskSafely(generation), 500);
  } catch (error) {
    try {
    if (creationContextGeneration !== state.taskContextGeneration) {
      feedback.hidden = false;
      feedback.textContent = requestAnalysisGeneration !== state.analysisConnectionGeneration || requestRunBase !== state.settings.analysisBase
        ? "提交期间研究 API 地址已变化且当前任务上下文已切换，无法确认旧连接是否创建了任务：" + errorMessage(error) + "。请核实旧服务后再决定是否重试。"
        : "提交期间当前任务已切换；本次创建失败或结果未知，没有覆盖当前任务界面：" + errorMessage(error);
      return;
    }
    $("#task-empty").hidden = false;
    $("#task-detail").hidden = true;
    feedback.hidden = false;
    feedback.textContent = requestAnalysisGeneration !== state.analysisConnectionGeneration || requestRunBase !== state.settings.analysisBase
      ? "研究 API 地址在提交期间已变化，无法确认旧连接是否创建了任务：" + errorMessage(error) + "。请核实旧服务后再决定是否重试。"
      : error?.creationOutcomeUnknown ? error.message : "创建任务失败：" + errorMessage(error);
    } catch (recoveryError) {
      try {
        feedback.hidden = false;
        const message = typeof recoveryError?.message === "string" ? recoveryError.message : "未知异常";
        feedback.textContent = "处理任务提交结果时发生异常，且无法更新原始错误提示：" + message;
      } catch {
        // 错误反馈不可用时，仍必须进入 finally 恢复提交锁。
      }
    }
  } finally {
    // 先释放逻辑提交锁，再尽力恢复 DOM；恢复失败也不能让 Promise 再次拒绝。
    state.isCreatingTask = false;
    try {
      if (button) {
        button.disabled = false;
        button.removeAttribute("aria-busy");
        button.replaceChildren(document.createTextNode("创建并跟踪任务 "));
        const arrow = document.createElement("span");
        arrow.textContent = "→";
        button.append(arrow);
      }
    } catch (unlockError) {
      try {
        feedback.hidden = false;
        const message = typeof unlockError?.message === "string" ? unlockError.message : "未知异常";
        feedback.textContent = "任务提交流程已结束，但创建按钮状态恢复失败：" + message + "。请重新载入页面后重试。";
      } catch {
        // finally 中的反馈或 DOM 异常不得形成未处理的 Promise rejection。
      }
    }
  }
}

  /** 取消按钮只在运行中/排队时可用；终态或取消中不可点。 */
  function syncCancelButton(status) {
    const button = $("#cancel-task");
    if (!button) return;
    const active = Boolean(state.taskId) && (status === "queued" || status === "running");
    button.disabled = !active;
    button.textContent = status === "cancelling" ? "正在取消…" : "取消任务";
  }

  /** 调用服务端取消当前 Run，成功后再拉一次状态；终态不发起取消。 */
  async function cancelTask() {
    const runRef = state.taskId;
    if (!runRef || TERMINAL_TASK_STATUSES.has(state.taskStatus)) return;
    setQualityPill($("#task-status-pill"), "unknown", "正在取消");
    syncCancelButton("cancelling");
    try {
      await cancelResearchflowRun(state.settings, runRef);
    } catch (cancelError) {
      setQualityPill($("#task-status-pill"), "unknown", "取消失败");
      syncCancelButton(state.taskStatus || "running");
      return;
    }
    void pollTaskSafely(state.pollGeneration);
  }

  return {
    createTask,
    refreshTemplateCatalog,
    loadPreviousTradingDay,
    cancelTask,
    openRunFlowDrawer,
    renderTask,
    renderTaskEvents,
    renderTaskResult,
    renderRunStatus,
    renderTaskFlowSummary,
    renderSelectedTaskEvent,
    loadTaskRunResult,
    pollTask,
    pollTaskSafely,
    stopTaskPolling,
    abortRunResultRequest,
    releaseRunResultReloadBusy,
    pauseTaskPollingForHiddenPage,
    resumeTaskPollingAfterVisiblePage
  };
}
