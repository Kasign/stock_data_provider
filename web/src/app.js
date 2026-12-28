import { applyTheme, persistTheme, readTheme, THEME_STORAGE_KEY } from "./theme.js";
import { bindTaskPollingLifecycle } from "./task-poll-lifecycle.js";
import { DEFAULT_PREFERENCES, PREFERENCES_KEY, WATCHLIST_DISPLAY_FIELDS, normalizeImportedPreferences, readPreferences, readPreferencesState, resetPreferences, savePreferences } from "./preferences.js";
import { connectionDraftChanged, mergeConnectionDraft } from "./settings-draft.js";
import { setupSettingsNavigation } from "./settings-navigation.js";
import { setupSectionNavigation } from "./section-navigation.js";
import { LEGACY_VIEW_TARGETS, SUBVIEWS, TAB_TITLES, parseRoute, resolveSub, routeToHash } from "./shell/router.js";
import { installSubviewTabs } from "./components/tabs.js";
import { syncRefreshButtonContext } from "./shell/refresh-context.js";
import { createWatchlistBulk } from "./views/watchlist/bulk.js";
import { $, makeCell, setText } from "./lib/dom.js";
import { installMockBanner } from "./mock/index.js";
import { addCurrentSymbolToWatchlist, handleWatchlistAction } from "./views/watchlist/actions.js";
import { createWatchlistRender } from "./views/watchlist/render.js";
import { createScreeningView } from "./views/screening/index.js";
import { bindStockSectors } from "./views/stocks/sectors.js";
import { createResearchRunView } from "./views/research/run.js";
import { bindQuantStrategies } from "./quant-strategies.js";
import { bindQuantFactorResearch } from "./quant-factor-research.js";
import { normalizeStockSearchItems, renderStockSearchResultsView, updateStockSearchActiveOptionView } from "./stock-search-view.js";
import { syncPreferencesControls } from "./settings-preferences-view.js";
import { resolveNotificationViewState } from "./notification-state.js";
import { resolveChatViewState } from "./chat-state.js";
import { bindStockQAChat } from "./stockqa-chat.js";
import { resolveScreeningCapability, resolveScreeningTaskState, resolveScreeningCollectionState } from "./screening-state.js";
import { buildScreeningDraftSummary, createScreeningCondition, deleteScreeningPlan, evaluateScreeningConditions, formatScreeningCondition, readScreeningPlans, saveScreeningPlan, screeningPlanSnapshot, selectScreeningResultRows } from "./screening-draft.js";
import { buildScreeningCSV } from "./screening-export.js";
import { resolveAlertCapability, resolveAlertEvaluationState, resolveAlertCollectionState } from "./alert-state.js";
import {
  listStockQAConversations,
  createStockQAConversation,
  getStockQAConversation,
  listStockQAMessages,
  askStockQAQuestion,
  deleteStockQAConversation,
  analysisHealth,
  clearSettings,
  clearOwnerSessionMemory,
  changeOwnerPassword,
  createQuantResearchRun,
  getQuantResearchRunView,
  getQuantResearchResultsView,
  listResearchflowRuns,
  getOwnerSetupStatus,
  createAnonymousOwnerSession,
  setOwnerPasswordLogin,
  loginOwnerSession,
  setupOwnerPassword,
  logoutOwnerSession,
  restoreOwnerSession,
  getDailyBars,
  getDataSources,
  getStockProfile,
  getMarketBundle,
  getMarketQuotes,
  getQuote,
  searchStocks,
  loadSettings,
  analysisLiveness,
  saveSettings,
  SETTINGS_KEY
} from "./api.js";
import { calculateTechnicalIndicators, normalizeDailyBars, renderCandlestickVolumeChart, renderCloseChart, renderMACDChart, renderRSIChart } from "./chart.js";
import { bindMarketOverview } from "./market-overview.js";
import { bindMarketStocks } from "./market-stocks.js";
import { buildTaskEventListViewModel } from "./task-event-list-view-model.js";
import { validateTaskEventPage, TASK_EVENT_PAGE_SIZE } from "./task-workflow.js";
import { bindStockResearch } from "./stock-research.js";
import { bindDataCenter } from "./data-center.js";
import { bindDataDiagnostics } from "./data-diagnostics.js";
import { bindLocalAlertDrafts } from "./local-alert-drafts.js";
import { bindResearchNotes, RESEARCH_NOTES_KEY } from "./research-notes.js";
import { bindResearchReports, RESEARCH_REPORTS_KEY } from "./research-reports.js";
import { bindResearchThesis } from "./research-thesis-view.js";
import { bindNotificationPreferences } from "./notification-preferences.js";
import { bindAdminConfig } from "./admin-config-bindings.js";
import { runHealthCheck } from "./health-check.js";
import { bindMarketActivity } from "./market-activity.js";
import { bindExistingApiTools } from "./existing-api-tools.js";
import { readRecentTasks, readRecentTasksState, recentTaskIdentity, mergeRecentTaskReferences, RECENT_TASKS_KEY, MAX_RECENT_TASKS } from "./recent-tasks.js";
import { addWatchlistSymbol, importWatchlistSymbols, MAX_WATCHLIST_ITEMS, readWatchlistState, removeWatchlistSymbol, removeWatchlistSymbols, WATCHLIST_KEY } from "./watchlist.js";
import { addScreeningResultsToWatchlist } from "./watchlist-batch.js";
import { buildWatchlistItemNode } from "./watchlist-item-view.js";
import { buildWatchlistListViewModel } from "./watchlist-list-view-model.js";
import { buildWatchlistImportPreview } from "./watchlist-import-preview.js";
import { buildWatchlistImportPreviewView } from "./watchlist-import-preview-view.js";
import { buildWatchlistTrackingFields } from "./watchlist-tracking-view-model.js";
import { assignWatchlistGroup, assignWatchlistGroups, createWatchlistGroup, normalizeWatchlistGroups, readWatchlistGroups, removeWatchlistGroup, safeWatchlistGroupStorage, DEFAULT_WATCHLIST_GROUP, WATCHLIST_GROUPS_KEY } from "./watchlist-groups.js";
import { buildRunResultFilename, buildRunResultMarkdown } from "./report.js";
import {
  comparableMarketSymbol,
  describeApiError,
  formatCompact,
  formatDate,
  formatDateTime,
  finiteNumberOrNull,
  formatPercent,
  formatPrice,
  isRetryableApiError,
  normalizeAnalysisSymbol,
  normalizeBasePath,
  parseAnalysisSymbols,
  normalizeSymbol,
  qualityLabel,
  runStatusLabel,
  taskStatusLabel
} from "./format.js";
import { taskEventStatusKey, taskEventStatusLabel, taskEventStatusTone } from "./task-event-format.js";
import { buildTaskFlowSummaryViewModel } from "./task-flow-summary-view-model.js";
import { normalizeResearchflowHistoryResponse, validateResearchflowHistoryProgress, filterResearchflowHistory, researchflowHistoryToTaskReference } from "./researchflow-history.js";
import { renderResearchflowHistoryList } from "./researchflow-history-view.js";
import { renderRunStatusView, renderSelectedTaskEventView } from "./task-event-view.js";
import { buildTaskEventNode } from "./task-event-node.js";
import { renderTaskResultView } from "./task-result-view.js";
import { renderResearchflowResultsView } from "./researchflow-result-view.js";
import { researchSymbol, mapRunStatusToTaskStatus, runStageToTaskEvent } from "./researchflow-flow-adapters.js";
import { renderScreeningLocalResultRowsView } from "./screening-result-view.js";


const RUN_REFERENCE_KEY = "stock-provider-webui.last-run.v1";
const BROWSER_DATA_FORMAT = "stock-provider-webui-browser-data";
const BROWSER_DATA_VERSION = 3;
function responseContractError(message) {
  const error = new Error(message);
  error.responseContractError = true;
  return error;
}

function responseIdentityError(message) {
  const error = responseContractError(message);
  error.responseIdentityMismatch = true;
  return error;
}


let initialConnectionDraft = null;
let serviceRefreshGeneration = 0;
let sourceRefreshGeneration = 0;
let sourceRefreshController = null;
let savedConnectionCheckGeneration = 0;
let savedConnectionCheckController = null;
let draftConnectionCheckGeneration = 0;
let draftConnectionCheckController = null;
let pendingBrowserImport = null;

const state = {
  settings: loadSettings(),
  ownerSessionAuthenticated: false,
  ownerPasswordLoginEnabled: true,
  // 复选框只修改待保存值，服务端状态必须由明确的保存操作更新。
  ownerPasswordLoginDraftEnabled: true,
  view: "market",
  sub: null,
  stockSymbol: "",
  stockName: "",
  stockReturnView: "stocks",
  quote: null,
  bundleSnapshot: null,
  bars: [],
  chartView: "close",
  movingAverages: [5, 20],
  technicalRows: [],
  technicalSymbol: "",
  chartMeta: { adjustmentBasis: "unknown", volumeUnit: "", amountUnit: "", qualityStatus: "unknown" },
  // 当前任务选择代际与最近任务历史代际分别隔离不同来源的晚到响应。
  taskContextGeneration: 0,
  // Run 历史来自服务端；代际号用于丢弃切换服务地址或重新登录前发出的旧请求。
  runHistoryItems: [],
  runHistoryNextCursor: null,
  runHistoryConsumedCursors: new Set(),
  runHistoryLoading: false,
  runHistoryError: "登录 Owner Session 后才能读取服务端研究历史。",
  runHistoryGeneration: 0,
  // 工作区导入后不自动重写被替换的活动 Run 引用；用户重新选择 Run 后恢复保存。
  activeTaskReferencePersistenceDisabled: false,
  taskId: "",
  runId: "",
  runBase: "",
  taskCreatedAt: "",
  analysisConnectionGeneration: 0,
  taskSymbols: [],
  taskType: "post_market_scan",
  taskStatus: "",
  taskFailureCode: "",
  taskErrorMessage: "",
  taskStatusLoading: false,
  taskStatusError: "",
  taskStatusErrorRetrying: false,
  isCreatingTask: false,
  runResult: null,
  // 完整报告视图（含 rawReport）。与 runResult 分开保存：runResult 仍是
  // 降级/旧版结果，供既有摘要、诊断与归档逻辑使用。
  runReport: null,
  runResultReadStatus: "",
  runResultReadError: "",
  runResultGeneration: 0,
  taskSequence: 0,
  taskEventCursor: 0,
  taskEvents: new Map(),
  taskEventsLoaded: false,
  taskEventsUnavailable: false,
  taskEventsError: "",
  runView: null,
  selectedTaskEventSequence: null,
  expandedTaskEventSequences: new Set(),
  taskEventFilter: "all",
  pollTimer: null,
  pollGeneration: 0,
  pollController: null,
  pollPausedForVisibility: false,
  runResultController: null,
  isQuerying: false,
  quoteQueryGeneration: 0,
  quoteQueryController: null,
  quoteQueryKey: "",
  quoteQueryInput: "",
  lastQueryInput: "",
  stockSearchTimer: null,
  stockSearchController: null,
  stockSearchGeneration: 0,
  stockSearchComposing: false,
  stockSearchResults: [],
  stockSearchActiveIndex: -1,
  selectedStockSearchItem: null,
  sourceCount: 0,
  watchlistQuotes: new Map(),
  watchlistQuoteSymbols: new Set(),
  watchlistQuoteRequestSymbols: new Set(),
  watchlistQuoteStatus: "idle",
  watchlistQuoteMessage: "进入自选股时自动读取行情；可随时手动刷新。",
  watchlistQuoteGeneration: 0,
  watchlistQuoteController: null,
  watchlistImportPreview: null
};

const stockQAChat = bindStockQAChat({
  root: document.querySelector("#chat-view"),
  getSettings: () => state.settings,
  api: {
    listConversations: listStockQAConversations,
    createConversation: createStockQAConversation,
    getConversation: getStockQAConversation,
    listMessages: listStockQAMessages,
    askQuestion: askStockQAQuestion,
    deleteConversation: deleteStockQAConversation
  }
});
const marketOverview = bindMarketOverview(() => state.settings, (item, source, targetView) => selectStockFromMarket(item, source, targetView));
const stockResearch = bindStockResearch(() => state.settings, () => getQuerySymbol());
const dataCenter = bindDataCenter(() => state.settings);
const dataDiagnostics = bindDataDiagnostics({ root: document, getSettings: () => state.settings });
const localAlertDrafts = bindLocalAlertDrafts({ root: document.querySelector("#alerts-view"), getContext: () => ({ symbol: state.quote?.symbol || state.selectedStockSearchItem?.symbol || "", name: state.quote?.name || state.selectedStockSearchItem?.name || "" }) });
const researchThesis = bindResearchThesis({ root: document.querySelector("#research-view") });
const researchNotes = bindResearchNotes({ root: document.querySelector("#research-view"), getContext: () => ({ symbol: state.quote?.symbol || state.selectedStockSearchItem?.symbol || "", name: state.quote?.name || state.selectedStockSearchItem?.name || "", taskId: state.taskId, runId: state.runId }) });
const researchReports = bindResearchReports({ root: document.querySelector("#research-view"), onCreateNote: (item) => { setView("research", { sub: "notes" }); researchNotes.createFromReport(item); }, onOpenTask: (item) => { if (!item.taskId) { setView("research", { sub: "run" }); setText("#task-create-feedback", "该报告未保存 Task ID，无法恢复关联任务；报告内容仍可查看。"); return; } const record = { task_id: item.taskId, run_id: item.runId, created_at: "", symbols: item.symbols, task_type: "post_market_scan", status: item.status, baseRef: item.analysisBase || state.settings.analysisBase }; if (!activateTaskReference(record)) { setView("research", { sub: "run" }); setText("#task-create-feedback", "关联任务未能打开。请检查报告保存的分析服务地址是否与当前连接一致；报告内容仍可查看。"); } } });
const notificationPreferences = bindNotificationPreferences({ root: document.querySelector("#settings-notification-section") });
const adminConfig = bindAdminConfig({ document, settings: () => state.settings });
bindExistingApiTools(() => state.settings);
const marketActivity = bindMarketActivity(
  () => state.settings,
  (item, source, targetView) => selectStockFromMarket(item, source || "龙虎榜", targetView)
);
const stockSectors = bindStockSectors(() => state.settings);
const marketStocks = bindMarketStocks(
  () => state.settings,
  (item, source, targetView) => selectStockFromMarket(item, source, targetView)
);

function selectStockFromMarket(item, source = "市场榜单", targetView = "stocks") {
  let symbol = "";
  try {
    symbol = normalizeSymbol(item?.symbol || "");
  } catch {
    setNotice("市场入口未返回有效 A 股证券代码，未执行跳转。", "danger");
    return;
  }
  const name = String(item?.name || "").trim() || symbol;
  const origin = String(source || "市场榜单").trim() || "市场榜单";
  setView("stock", { symbol, name, sub: targetView === "research" ? "research" : "overview" });
  $("#symbol-input").value = symbol;
  state.selectedStockSearchItem = { symbol, name };
  cancelStockSearchRequest();
  hideStockSearch();
  stockResearch.syncSymbol();
  setText("#query-hint", "已从" + origin + "选择 " + name + "，正在加载实时行情与日 K。");
  void runQuoteQuery();
}

function syncThemeControl(theme, persistenceWarning = false) {
  const current = theme === "light" ? "light" : "dark";
  const target = current === "dark" ? "light" : "dark";
  const targetLabel = target === "light" ? "浅色" : "深色";
  const warning = persistenceWarning ? "；当前页面已切换，但未能确认主题偏好已保存" : "";
  $("#theme-toggle-icon").textContent = target === "light" ? "☼" : "☾";
  $("#theme-toggle-label").textContent = targetLabel;
  $("#theme-toggle").setAttribute("aria-label", persistenceWarning ? "切换主题；当前主题未能保存" : "切换主题");
  $("#theme-toggle").setAttribute("aria-pressed", String(current === "light"));
  $("#theme-toggle").title = "当前" + (current === "light" ? "浅色" : "深色") + "主题；点击切换至" + targetLabel + "主题" + warning;
}

function setMobileNavigationOpen(open, { restoreFocus = false } = {}) {
  const wasOpen = $(".sidebar").classList.contains("is-open");
  const isOpen = Boolean(open) && window.innerWidth <= 700;
  $(".sidebar").classList.toggle("is-open", isOpen);
  $("#mobile-nav-overlay").hidden = !isOpen;
  document.body.classList.toggle("mobile-nav-open", isOpen);
  $("#mobile-menu-toggle").setAttribute("aria-expanded", String(isOpen));
  $("#mobile-menu-toggle").setAttribute("aria-label", isOpen ? "关闭导航" : "打开导航");
  $("#mobile-menu-toggle").title = isOpen ? "关闭导航" : "打开导航";
  if (!wasOpen && isOpen) $(".sidebar").querySelector(".nav-link:not([disabled])")?.focus();
  if (wasOpen && !isOpen && restoreFocus) $("#mobile-menu-toggle").focus();
}

function persistTaskReference() {
  // 这里只保存当前页面正在查看的 Run 引用，便于同一浏览器刷新后继续查看；完整历史始终以 Server 为准。
  if (!state.taskId || state.activeTaskReferencePersistenceDisabled) return;
  const taskRunBase = state.runBase || state.settings.analysisBase;
  const record = {
    task_id: state.taskId,
    run_id: state.runId || "",
    created_at: state.taskCreatedAt || "",
    symbols: state.taskSymbols,
    task_type: state.taskType,
    status: state.taskStatus,
    failure_code: state.taskFailureCode,
    error_message: state.taskErrorMessage,
    baseRef: taskRunBase,
    updated_at: new Date().toISOString()
  };
  try {
    const serializedReference = JSON.stringify(record);
    localStorage.setItem(RUN_REFERENCE_KEY, serializedReference);
    if (localStorage.getItem(RUN_REFERENCE_KEY) !== serializedReference) {
      throw new Error("活动 Run 引用回读不一致");
    }
  } catch {
    // 活动引用只是当前浏览器的便捷入口；失败不影响服务端历史和结果持久化。
    setRecentTasksFeedback(
      "Run 已由服务端保存，但当前浏览器未能保存活动 Run 引用；更换浏览器后仍可从服务端研究历史找回。",
      "warning"
    );
  }
}

function renderRecentTasks() {
  const filteredItems = filterResearchflowHistory(state.runHistoryItems, {
    search: $("#recent-runs-search").value,
    status: $("#recent-runs-status").value,
    templateRef: $("#recent-runs-type").value,
    from: $("#recent-runs-from").value,
    to: $("#recent-runs-to").value
  });
  renderResearchflowHistoryList({
    root: $("#recent-runs-list"),
    countElement: $("#recent-runs-count"),
    items: filteredItems,
    totalCount: state.runHistoryItems.length,
    loading: state.runHistoryLoading,
    error: state.runHistoryError,
    hasMore: Boolean(state.runHistoryNextCursor),
    formatDateTime,
    runStatusLabel
  });
  const loadMore = $("#load-more-researchflow-runs");
  if (loadMore) {
    loadMore.hidden = !state.runHistoryNextCursor;
    loadMore.disabled = state.runHistoryLoading;
    loadMore.textContent = state.runHistoryLoading ? "正在读取…" : "加载更多";
  }
  const refresh = $("#refresh-researchflow-runs");
  if (refresh) refresh.disabled = state.runHistoryLoading;
}

async function refreshResearchflowHistory({ append = false } = {}) {
  if (!state.ownerSessionAuthenticated) {
    state.runHistoryItems = [];
    state.runHistoryNextCursor = null;
    state.runHistoryConsumedCursors = new Set();
    state.runHistoryError = "登录 Owner Session 后才能读取服务端研究历史。";
    renderRecentTasks();
    return false;
  }
  const cursor = append ? state.runHistoryNextCursor : null;
  if (append && !cursor) return false;

  const generation = ++state.runHistoryGeneration;
  const connectionGeneration = state.analysisConnectionGeneration;
  // 切换服务地址或主动刷新时先清掉旧页面数据，避免短暂展示上一服务的历史。
  if (!append) {
    state.runHistoryItems = [];
    state.runHistoryNextCursor = null;
    state.runHistoryConsumedCursors = new Set();
  }
  state.runHistoryLoading = true;
  state.runHistoryError = "";
  renderRecentTasks();
  try {
    const response = await listResearchflowRuns(state.settings, { limit: 20, cursor });
    if (generation !== state.runHistoryGeneration ||
        connectionGeneration !== state.analysisConnectionGeneration ||
        !state.ownerSessionAuthenticated) return false;
    const page = normalizeResearchflowHistoryResponse(response);
    validateResearchflowHistoryProgress(cursor, page.next_cursor, page.items, state.runHistoryConsumedCursors);
    if (cursor !== null) state.runHistoryConsumedCursors.add(cursor);
    const merged = append ? [...state.runHistoryItems, ...page.items] : page.items;
    const seen = new Set();
    state.runHistoryItems = merged.filter((item) => {
      if (seen.has(item.run_ref)) return false;
      seen.add(item.run_ref);
      return true;
    });
    state.runHistoryNextCursor = page.next_cursor;
    return true;
  } catch (error) {
    if (generation !== state.runHistoryGeneration ||
        connectionGeneration !== state.analysisConnectionGeneration) return false;
    state.runHistoryError = errorMessage(error);
    return false;
  } finally {
    if (generation === state.runHistoryGeneration) {
      state.runHistoryLoading = false;
      renderRecentTasks();
    }
  }
}

function safeReadRecentTasksState() {
  try {
    return readRecentTasksState(localStorage);
  } catch {
    return { items: [], storageReadable: false, storageValid: false, reason: "unavailable" };
  }
}

function safeReadRecentTasks() {
  return safeReadRecentTasksState().items;
}

// Run 创建或切换后重新读取服务端历史；浏览器不再写入本地历史副本。
function refreshHistoryAfterRunCreate(record) {
  // 只有当前仍连接到创建 Run 的服务地址时，才刷新该服务的历史列表。
  if (record?.baseRef && record.baseRef !== state.settings.analysisBase) return false;
  void refreshResearchflowHistory();
  return true;
}

function setRecentTasksFeedback(message, kind = "info") {
  const target = $("#recent-runs-feedback");
  target.hidden = !message;
  target.className = "recent-runs-feedback" + (message ? " is-" + kind : "");
  target.textContent = message;
}

function setWatchlistFeedback(message, kind = "info") {
  const target = $("#watchlist-feedback");
  target.hidden = !message;
  target.textContent = message;
  target.className = "watchlist-feedback" + (message ? " watchlist-feedback-" + kind : "");
}

const watchlistRender = createWatchlistRender({
  state,
  renderResearchOverview,
  sameMarketSymbol,
  safeReadRecentTasks,
  // 渲染完成后再同步批量选择状态，避免渲染模块反向依赖批量模块。
  onRendered: () => { watchlistBulk.updateControls(); updateWatchlistGroupChipCounts(); }
});

function renderWatchlistImportPreview(preview) {
  const root = $("#watchlist-import-preview");
  const confirm = $("#watchlist-import-confirm");
  if (!root || !confirm) return;
  state.watchlistImportPreview = preview;
  const view = buildWatchlistImportPreviewView({ document, preview });
  root.replaceChildren(...view.nodes);
  setText("#watchlist-import-summary", view.summary);
  confirm.disabled = view.confirmDisabled;
}

function previewWatchlistImport() {
  const preview = buildWatchlistImportPreview($("#watchlist-import-text").value, watchlistRender.safeReadWatchlistState());
  renderWatchlistImportPreview(preview);
}

function confirmWatchlistImport() {
  const preview = state.watchlistImportPreview;
  if (!preview || !Array.isArray(preview.accepted) || !preview.accepted.length) return;
  const result = importWatchlistSymbols(preview.accepted, localStorage);
  if (!result.storageReadable || !result.storageValid || !result.persisted) {
    setWatchlistFeedback("导入未能确认完整写入浏览器存储，请检查存储空间；不会报告导入成功。", "error");
    return;
  }
  $("#watchlist-import-text").value = "";
  $("#watchlist-import-preview").replaceChildren();
  $("#watchlist-import-confirm").disabled = true;
  setText("#watchlist-import-summary", "已导入 " + result.imported.length + " 只股票。");
  state.watchlistImportPreview = null;
  watchlistRender.renderWatchlist();
  setWatchlistFeedback("已导入 " + result.imported.length + " 只股票；重复、无效及超出上限的记录未写入。");
}

const watchlistBulk = createWatchlistBulk({
  doc: document,
  setText,
  feedback: setWatchlistFeedback,
  render: (...args) => watchlistRender.renderWatchlist(...args)
});

const watchlistActionsCtx = {
  $,
  state,
  feedback: setWatchlistFeedback,
  render: (...args) => watchlistRender.renderWatchlist(...args),
  addSymbol: addWatchlistSymbol,
  normalizeSymbol,
  sameMarketSymbol,
  openStock: (symbol, name, sub) => setView("stock", { symbol, name, sub }),
  startAnalysis: startAnalysisForSymbol,
  syncResearch: () => stockResearch.syncSymbol(),
  runQuoteQuery
};

function fillTaskSymbolsFromWatchlist() {
  const help = $("#task-symbol-help");
  const watchlistState = watchlistRender.safeReadWatchlistState();
  const records = watchlistState.items;
  if (!watchlistState.storageReadable || !watchlistState.storageValid) {
    help.textContent = !watchlistState.storageReadable
      ? "无法读取浏览器自选股存储，未载入任何股票。请检查浏览器存储权限后重试。"
      : "本地自选数据格式异常，未载入任何股票。请先检查或备份浏览器数据。";
    return;
  }
  if (!records.length) {
    help.textContent = "当前没有可载入的本地自选股，请先在自选股页添加股票。";
    return;
  }

  try {
    const symbols = parseAnalysisSymbols(records.map((record) => record.symbol).join(","));
    $("#task-symbols").value = symbols.join(", ");
    $("#task-type").value = "watchlist_scan";
    help.textContent = "已载入 " + symbols.length + " 只本地自选股到输入框；任务尚未提交。";
  } catch (error) {
    help.textContent = "无法载入本地自选股：" + error.message;
  }
}

function setNotice(message, kind = "info") {
  const notice = $("#market-notice");
  notice.textContent = message;
  notice.className = `notice notice-${kind}`;
  notice.hidden = !message;
}


function cancelStockSearchRequest() {
  if (state.stockSearchTimer) {
    clearTimeout(state.stockSearchTimer);
    state.stockSearchTimer = null;
  }
  if (state.stockSearchController) {
    state.stockSearchController.abort();
    state.stockSearchController = null;
  }
  state.stockSearchGeneration += 1;
}

function hideStockSearch() {
  const dropdown = $("#stock-search-dropdown");
  const input = $("#symbol-input");
  if (dropdown) dropdown.hidden = true;
  if (input) {
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
  }
  state.stockSearchActiveIndex = -1;
}

function setStockSearchMessage(message, { show = true } = {}) {
  const dropdown = $("#stock-search-dropdown");
  const status = $("#stock-search-status");
  const results = $("#stock-search-results");
  if (!dropdown || !status || !results) return;
  status.textContent = message;
  dropdown.hidden = !show;
  $("#symbol-input").setAttribute("aria-expanded", String(show));
}

function updateStockSearchActiveOption() {
  updateStockSearchActiveOptionView({
    input: $("#symbol-input"),
    root: $("#stock-search-results"),
    activeIndex: state.stockSearchActiveIndex
  });
}

function renderStockSearchResults(items, stale = false) {
  const root = $("#stock-search-results");
  if (!root) return;
  state.stockSearchResults = normalizeStockSearchItems(items);
  state.stockSearchActiveIndex = -1;
  renderStockSearchResultsView({
    document,
    root,
    items: state.stockSearchResults,
    generation: state.stockSearchGeneration
  });
  const status = stale
    ? "证券目录刷新暂时失败，以下为缓存目录结果，请留意数据时效。"
    : "找到 " + state.stockSearchResults.length + " 条匹配结果。";
  setStockSearchMessage(status, { show: true });
  updateStockSearchActiveOption();
}

async function loadStockSearch(query, generation) {
  const controller = new AbortController();
  state.stockSearchController = controller;
  try {
    const snapshot = await searchStocks(state.settings, query, { limit: 10, signal: controller.signal });
    if (generation !== state.stockSearchGeneration || $("#symbol-input").value.trim() !== query) return;
    const items = Array.isArray(snapshot?.items) ? snapshot.items : [];
    if (!items.length) {
      state.stockSearchResults = [];
      $("#stock-search-results").replaceChildren();
      setStockSearchMessage("没有匹配的股票，请检查名称或代码。", { show: true });
      return;
    }
    renderStockSearchResults(items, snapshot.quality_status === "stale");
  } catch (error) {
    if (controller.signal.aborted || generation !== state.stockSearchGeneration) return;
    state.stockSearchResults = [];
    $("#stock-search-results").replaceChildren();
    const message = error.status === 404
      ? "当前部署的行情服务尚未提供股票搜索接口，请更新 market-data 服务后再使用。"
      : error.status === 401 || error.status === 403
        ? "Owner Session 已失效或当前账号无权访问，请重新登录。"
        : "股票搜索失败：" + errorMessage(error);
    setStockSearchMessage(message, { show: true });
  } finally {
    if (generation === state.stockSearchGeneration) state.stockSearchController = null;
  }
}

function scheduleStockSearch() {
  if (state.stockSearchTimer) clearTimeout(state.stockSearchTimer);
  if (state.stockSearchController) {
    state.stockSearchController.abort();
    state.stockSearchController = null;
  }
  const generation = ++state.stockSearchGeneration;
  state.stockSearchResults = [];
  state.stockSearchActiveIndex = -1;
  $("#stock-search-results").replaceChildren();

  const query = $("#symbol-input").value.trim();
  if (!query) {
    setStockSearchMessage("", { show: false });
    return;
  }
  setStockSearchMessage("正在搜索证券目录…", { show: true });
  state.stockSearchTimer = setTimeout(() => {
    state.stockSearchTimer = null;
    void loadStockSearch(query, generation);
  }, 260);
}

function openStockDetailFromSelection(item) {
  if (!item?.symbol) return;
  cancelStockSearchRequest();
  hideStockSearch();
  const name = String(item.name || item.symbol);
  state.selectedStockSearchItem = { symbol: item.symbol, name };
  $("#symbol-input").value = item.symbol;
  setView("stock", { symbol: item.symbol, name, sub: "overview" });
  stockResearch.syncSymbol();
  setText("#query-hint", "已选择 " + name + "（" + item.symbol + "），正在进入个股详情。");
}

function openStockDetailFromQuery() {
  const raw = $("#symbol-input").value.trim();
  try {
    const symbol = normalizeSymbol(raw);
    const selected = state.selectedStockSearchItem?.symbol === symbol ? state.selectedStockSearchItem : null;
    openStockDetailFromSelection({ symbol, name: selected?.name || symbol });
  } catch (error) {
    setNotice(error.message, "danger");
    scheduleStockSearch();
  }
}

function chooseStockSearchResult(item) {
  openStockDetailFromSelection(item);
}

function handleStockSearchKeydown(event) {
  if (event.key === "Escape") {
    if (!$("#stock-search-dropdown").hidden) {
      event.preventDefault();
      cancelStockSearchRequest();
      hideStockSearch();
    }
    return;
  }
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    if ($("#stock-search-dropdown").hidden || !state.stockSearchResults.length) return;
    event.preventDefault();
    const delta = event.key === "ArrowDown" ? 1 : -1;
    const length = state.stockSearchResults.length;
    state.stockSearchActiveIndex = state.stockSearchActiveIndex < 0
      ? (delta > 0 ? 0 : length - 1)
      : (state.stockSearchActiveIndex + delta + length) % length;
    updateStockSearchActiveOption();
    return;
  }
  if (event.key === "Enter" && !$("#stock-search-dropdown").hidden) {
    if (state.stockSearchResults.length === 1) {
      event.preventDefault();
      chooseStockSearchResult(state.stockSearchResults[0]);
    } else if (state.stockSearchActiveIndex >= 0) {
      event.preventDefault();
      chooseStockSearchResult(state.stockSearchResults[state.stockSearchActiveIndex]);
    } else if (state.stockSearchResults.length > 1) {
      event.preventDefault();
      setStockSearchMessage("找到多条匹配结果，请先用方向键选择一只股票。", { show: true });
    }
    return;
  }
  if (event.key === "Enter" && $("#stock-search-dropdown").hidden) {
    if (event.isComposing) return;
    event.preventDefault();
    openStockDetailFromQuery();
  }
}

function handleQuoteFormSubmit(event) {
  event.preventDefault();
  openStockDetailFromQuery();
}

function serviceHealthState(result) {
  if (!result?.ok) return "failed";
  const status = String(result.data?.status || "").trim().toLowerCase();
  if (["ok", "ready", "healthy", "alive", "running"].includes(status)) return "healthy";
  if (["failed", "unhealthy", "unavailable", "error", "down"].includes(status)) return "failed";
  if (["degraded", "partial"].includes(status)) return "degraded";
  return "unknown";
}

function setQualityPill(target, status, customText = "") {
  target.className = `quality-pill quality-${String(status || "unknown").toLowerCase()}`;
  target.textContent = customText || qualityLabel(status);
}

function renderNotificationState(snapshot) {
  const current = resolveNotificationViewState(snapshot);
  document.querySelectorAll("[data-notification-state]").forEach((node) => {
    node.hidden = node.dataset.notificationState !== current;
  });
  const status = $("#notification-list-status");
  status.textContent = current === "unavailable" ? "接口尚未接入"
    : current === "loading" ? "正在加载"
    : current === "error" ? "读取失败"
    : current === "empty" ? "无匹配记录" : "已加载";
  status.className = "availability-pill " + (current === "loaded" || current === "empty" ? "is-readonly" : "is-unavailable");
  return current;
}

function renderChatState(snapshot) {
  const current = resolveChatViewState(snapshot);
  document.querySelectorAll("[data-chat-state]").forEach((node) => {
    node.hidden = node.dataset.chatState !== current;
  });
  const status = $("#chat-capability-status");
  status.textContent = current === "unavailable" ? "Agent API 待接入"
    : current === "loading" ? "正在载入"
    : current === "error" ? "会话读取失败"
    : current === "empty" ? "空会话" : "会话已载入";
  status.className = "availability-pill " + (current === "loaded" || current === "empty" ? "is-readonly" : "is-unavailable");
  return current;
}

const screeningView = createScreeningView({
  state,
  openStock: (item, source) => selectStockFromMarket(item, source, "stocks"),
  getMarketStocksSnapshot: () => marketStocks.getCurrentPageSnapshot(),
  renderWatchlistItems: (...args) => watchlistRender.renderWatchlist(...args)
});

function renderAlertCapability(snapshot) {
  const current = resolveAlertCapability(snapshot);
  const labels = { enabled: "告警能力已启用", disabled: "告警功能已关闭", unknown: "告警能力未知", unavailable: "告警 API 尚未接入", loading: "正在检查告警能力", error: "告警能力检查失败" };
  const pill = $("#alert-capability-pill");
  pill.textContent = labels[current] || labels.unknown;
  pill.className = "availability-pill " + (current === "enabled" ? "is-local" : current === "disabled" ? "is-readonly" : "is-unavailable");
  setText("#alert-capability-title", labels[current] || labels.unknown);
  const descriptions = {
    enabled: "服务端报告告警能力已启用；具体规则类型、写权限和评估能力仍需分别确认。",
    disabled: "服务端明确报告告警功能已关闭；请求错误不能被解释为已关闭。",
    unknown: "服务端没有返回可识别的告警能力状态。",
    unavailable: "当前后端没有规则 CRUD、后台评估调度、触发记录或通知投递尝试查询 API。此页面不会假保存规则、显示模拟触发记录或虚构通知成功状态。",
    loading: "正在请求服务端告警能力声明。",
    error: "告警能力检查发生错误；错误不代表功能已经关闭。"
  };
  setText("#alert-capability-description", descriptions[current] || descriptions.unknown);
  return current;
}

function renderAlertEvaluation(snapshot) {
  const current = resolveAlertEvaluationState(snapshot);
  document.querySelectorAll("[data-alert-evaluation-state]").forEach((node) => {
    node.hidden = node.dataset.alertEvaluationState !== current;
  });
  const labels = {
    idle: "尚未执行评估", loading: "正在评估", triggered: "规则已触发",
    "not-triggered": "规则未触发", "evaluation-error": "评估执行错误",
    degraded: "评估结果降级", skipped: "本次评估已跳过", error: "评估请求失败",
    unavailable: "评估 API 待接入", unknown: "评估状态未知"
  };
  const pill = $("#alert-evaluation-status-pill");
  pill.textContent = labels[current] || labels.unknown;
  pill.className = "availability-pill " + (current === "triggered" ? "is-unavailable" : current === "not-triggered" ? "is-local" : "is-readonly");
  return current;
}

function renderAlertCollection(snapshot, field, selector, pillSelector, summarySelector, label) {
  const current = resolveAlertCollectionState(snapshot, field);
  document.querySelectorAll(selector).forEach((node) => {
    const stateKey = node.getAttribute("data-alert-" + label + "-state");
    node.hidden = stateKey !== current;
  });
  const pill = $(pillSelector);
  pill.textContent = current === "loaded" ? "记录已加载" : current === "empty" ? "无匹配记录" : current === "loading" ? "正在加载" : current === "error" ? "读取失败" : "API 待接入";
  pill.className = "availability-pill " + (current === "loaded" || current === "empty" ? "is-readonly" : "is-unavailable");
  if (summarySelector) setText(summarySelector, current === "loaded" ? String(snapshot[field].length) : current === "empty" ? "0" : "—");
  return current;
}

function errorMessage(error) {
  return describeApiError(error, "请求失败，请检查服务状态与浏览器网络面板。");
}

function getQuerySymbol() {
  return normalizeSymbol($("#symbol-input").value);
}

const VIEW_META = Object.freeze({
  ...Object.fromEntries(Object.entries(TAB_TITLES).map(([key, title]) => [key, { title }])),
  // 股票详情不是一级入口，只在从列表 / 搜索进入时激活。
  stock: { title: "股票详情" }
});
function refreshMarketWorkspace() {
  const startModule = (label, operation) => {
    try {
      return Promise.resolve(operation()).then(
        (value) => ({ label, ok: true, value }),
        (error) => ({ label, ok: false, error })
      );
    } catch (error) {
      // 捕获模块启动阶段同步异常，和 Promise rejection 使用同一结果结构。
      return Promise.resolve({ label, ok: false, error });
    }
  };
  const requests = [
    startModule("市场总览", () =>
      marketOverview.refresh(["indices", "breadth", "sectors", "pool", "hot", "news"], "#market-data-updated")),
    startModule("资金与活跃度", () => marketActivity.refresh())
  ];

  // allSettled 语义：单个模块失败不取消等待其他模块，也不让 void 调用产生未处理 rejection。
  return Promise.all(requests).then((results) => {
    const failures = results.filter((result) => !result.ok);
    if (failures.length) {
      const details = failures.map((result) =>
        result.label + "：" + settingsCheckErrorMessage(result.error));
      try {
        setText("#market-data-updated", "市场工作台部分模块刷新失败：" + details.join("；"));
      } catch {
        // 元信息节点不可用时，保留逐模块捕获结果并避免再次抛错。
      }
    }
    return results;
  }).catch((error) => {
    // 最终汇总防线：异常只返回诊断，不向页面初始化或切换流程传播 rejection。
    try {
      setText("#market-data-updated", "市场工作台刷新汇总异常：" + settingsCheckErrorMessage(error));
    } catch {}
    return [];
  });
}

const subviewControllers = new Map();

function installSubviewNavigation() {
  for (const tablist of document.querySelectorAll("[data-subview-tabs]")) {
    const tabName = tablist.dataset.subviewTabs;
    if (!tabName) continue;
    const controller = installSubviewTabs(tablist, {
      onSelect: (nextSub) => {
        if (state.view !== tabName) return;
        state.sub = nextSub;
        const target = tabName === "stock"
          ? routeToHash({ kind: "stock", symbol: state.stockSymbol, sub: nextSub })
          : routeToHash({ kind: "tab", tab: tabName, sub: nextSub });
        if (window.location.hash !== target) window.history.replaceState(null, "", target);
      }
    });
    if (controller) subviewControllers.set(tabName, controller);
  }
}

function setView(view, { updateHash = true, refreshData = true, sub = null, symbol = null, name = null } = {}) {
  const legacyMarketView = view === "market-data";
  let requestedView = legacyMarketView ? "market" : view;
  let requestedSub = sub;
  const legacyTarget = LEGACY_VIEW_TARGETS[requestedView];
  if (legacyTarget) {
    requestedView = legacyTarget.view;
    requestedSub = requestedSub || legacyTarget.sub;
  }
  const nextView = Object.hasOwn(VIEW_META, requestedView) ? requestedView : "market";
  const previousView = state.view;
  const previousSub = state.sub;

  if (nextView === "stock") {
    const nextSymbol = String(symbol || state.stockSymbol || "").toUpperCase();
    if (!nextSymbol) {
      setView("stocks", { updateHash, refreshData });
      return;
    }
    state.stockSymbol = nextSymbol;
    if (name) state.stockName = String(name).trim();
    if (previousView !== "stock" && previousView) state.stockReturnView = previousView;
    setText("#stock-detail-name", state.stockName && state.stockName !== nextSymbol ? state.stockName + " · " + nextSymbol : nextSymbol);
    // 直接打开详情深链时没有名称，补一次档案请求，失败就保持代码。
    if (!state.stockName || state.stockName === nextSymbol) {
      void (async () => {
        try {
          const profile = await getStockProfile(state.settings, nextSymbol);
          if (!profile?.name) return;
          if (state.view !== "stock" || state.stockSymbol !== nextSymbol) return;
          state.stockName = String(profile.name);
          setText("#stock-detail-name", state.stockName + " · " + nextSymbol);
        } catch {
          // 档案接口不可用时保留代码作为标题。
        }
      })();
    }
    setText("#stock-detail-meta", "数据来自行情服务真实回包；未请求的分区保持未加载，不做估算。");
  }

  state.view = nextView;
  state.sub = resolveSub({ kind: "tab", tab: nextView, sub: requestedSub });
  syncWatchlistGroupControls();
  syncRefreshButtonContext($("#refresh-button"), state.view);
  if (nextView === "settings" && previousView !== nextView) {
    openSettings();
    // 授权策略、通知配置与运行配置是服务端资源；进入设置页时按当前 Owner Session 读取真实状态。
    if (state.ownerSessionAuthenticated) {
      void adminConfig.refreshRuntimeConfig();
    }
  }
  if (refreshData && previousView !== nextView && state.ownerSessionAuthenticated) {
    if (nextView === "market") void refreshMarketWorkspace();
    else if (nextView === "quant") void quantStrategies.refresh();
    else if (nextView === "stocks") void refreshSources();
    else if (nextView === "watchlist") { watchlistRender.renderWatchlist(); void watchlistRender.ensureWatchlistQuotes(); }
    else if (nextView === "research") {
      stockResearch.syncSymbol();
      watchlistRender.renderResearchStockList();
      // 完整报告是否可选由服务端真实注册的模板决定，进入研究页时读取一次。
      void researchRun.refreshTemplateCatalog();
      // 分析时点默认值取后端最近交易日，进入研究页时读取一次。
      void researchRun.loadPreviousTradingDay();
    }
    else if (nextView === "system" && state.sub === "data") { void dataCenter.refresh(); dataDiagnostics.ensureDefaults(); }
  }
  if (nextView === "stocks" && state.ownerSessionAuthenticated) stockSectors.loadAll();
  // 服务健康在进入系统状态的「服务健康」分区时读取一次；同一视图内切分区也要刷新。
  if (nextView === "system" && state.sub === "health" && state.ownerSessionAuthenticated &&
      (previousView !== nextView || previousSub !== state.sub)) {
    void refreshServices();
  }
  if (nextView === "chat" && previousView !== "chat" && state.ownerSessionAuthenticated) void stockQAChat.refresh();
  const runFlowDialog = $("#run-flow-dialog");
  const onRunTab = nextView === "research" && state.sub === "run";
  if (!onRunTab && runFlowDialog?.open) runFlowDialog.close();
  document.querySelectorAll(".view").forEach((section) => {
    // 已被收进横向 Tab 面板的旧页面不参与一级切换。
    if (section.dataset.subviewBody !== undefined) return;
    section.hidden = section.id !== nextView + "-view";
  });
  document.querySelectorAll(".nav-link").forEach((button) => {
    // 详情页不是一级 Tab：保持进入前的 Tab 高亮，避免看起来跳到了行情。
    const activeView = nextView === "stock" ? (state.stockReturnView || "stocks") : nextView;
    const active = button.dataset.view === activeView;
    button.classList.toggle("active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  });
  subviewControllers.get(nextView)?.setActive(state.sub);
  const title = VIEW_META[nextView].title;
  setText("#breadcrumb-current", title);
  document.title = title + " · Stock Data Console";
  if (previousView !== nextView || previousSub !== state.sub) {
    window.scrollTo(0, 0);
    const heading = document.querySelector("#" + nextView + "-view h1");
    if (heading) {
      heading.setAttribute("tabindex", "-1");
      heading.focus({ preventScroll: true });
    }
  }
  if (updateHash) {
    // 未显式指定子 Tab 时不写进 URL，保持 #research 这类短地址；点击横 Tab 时才带子路径。
    const hashSub = requestedSub || null;
    const target = nextView === "stock"
      ? routeToHash({ kind: "stock", symbol: state.stockSymbol, sub: hashSub })
      : routeToHash({ kind: "tab", tab: nextView, sub: hashSub });
    if (window.location.hash !== target) window.history.replaceState(null, "", target);
  }
}

function syncSettingsThemeButtons(theme = readTheme()) {
  document.querySelectorAll("[data-theme-value]").forEach((button) => {
    const active = button.dataset.themeValue === theme;
    button.setAttribute("aria-pressed", String(active));
    button.classList.toggle("is-selected", active);
  });
}


function renderResearchOverview() {
  if (!$("#research-overview-symbol")) return;
  let symbol = "";
  try { symbol = getQuerySymbol(); } catch {}
  const quote = symbol && state.quote && sameMarketSymbol(state.quote.symbol || "", symbol) ? state.quote : null;
  const matched = Boolean(quote);
  const quality = String(quote?.quality_status || "unknown").toLowerCase();
  const qualityNode = $("#research-overview-quality");
  qualityNode.className = "supplement-quality supplement-quality-" + (["valid","degraded","stale","invalid","unknown"].includes(quality) ? quality : "unknown");
  qualityNode.textContent = matched ? qualityLabel(quality) : (symbol ? (state.isQuerying ? "查询中" : "未加载") : "未选择");
  setText("#research-overview-symbol", symbol ? ((matched && quote.name ? quote.name + " · " : "") + symbol) : "尚未选择标的");
  const meta = [];
  if (matched) {
    meta.push(quote.quote_time ? "行情时间 " + formatDateTime(quote.quote_time) : "行情时间未报告");
    meta.push(quote.fetched_at ? "获取时间 " + formatDateTime(quote.fetched_at) : "获取时间未报告");
    meta.push("质量 " + qualityLabel(quality));
  } else meta.push(symbol ? (state.isQuerying ? "正在读取当前标的行情" : "尚无匹配报价") : "请先选择有效股票代码");
  setText("#research-overview-meta", meta.join(" · "));
  const display = (value, formatter) => !matched ? (symbol && state.isQuerying ? "读取中…" : "未加载") : (value == null || value === "" ? "未报告" : formatter(value));
  setText("#research-overview-price", display(quote?.current_price, formatPrice));
  const changeValue = matched ? finiteNumberOrNull(quote.change) : null;
  const changePercentValue = matched ? finiteNumberOrNull(quote.change_percent) : null;
  const change = changeValue === null ? "未报告" : formatPrice(changeValue);
  const percent = changePercentValue === null ? "未报告" : formatPercent(changePercentValue);
  setText("#research-overview-change", matched ? change + " / " + percent : (symbol && state.isQuerying ? "读取中…" : "未加载"));
  $("#research-overview-change").classList.toggle("positive", changePercentValue !== null && changePercentValue > 0);
  $("#research-overview-change").classList.toggle("negative", changePercentValue !== null && changePercentValue < 0);
  setText("#research-overview-amount", display(quote?.amount, formatCompact));
  setText("#research-overview-turnover", display(quote?.turnover_rate, formatPercent));
  setText("#research-overview-volume-ratio", display(quote?.volume_ratio, v => {
    const ratio = finiteNumberOrNull(v);
    return ratio === null ? "未报告" : ratio.toFixed(2);
  }));
  setText("#research-overview-source", matched ? (quote.source || "未报告") : (symbol && state.isQuerying ? "读取中…" : "未加载"));
  let barsSymbol = "";
  try { barsSymbol = normalizeSymbol(state.technicalSymbol || ""); } catch {}
  const hasBars = Boolean(symbol && barsSymbol && sameMarketSymbol(barsSymbol, symbol));
  const latest = hasBars ? [...state.technicalRows].reverse().find(row => row && row.close != null) : null;
  const technical = key => !hasBars ? (symbol && state.isQuerying ? "读取中…" : "未加载") : (Number.isFinite(latest?.[key]) ? latest[key].toFixed(2) : "数据不足");
  setText("#research-overview-ma5", technical("ma5"));
  setText("#research-overview-ma20", technical("ma20"));
  const note = $("#research-overview-note");
  const reasons = matched && Array.isArray(quote.quality_reasons) ? quote.quality_reasons.filter(Boolean) : [];
  note.classList.toggle("is-warning", reasons.length > 0 || (matched && quality !== "valid"));
  if (!symbol) note.textContent = "请先选择有效股票；未选择标的时不会展示上一只股票的快照。";
  else if (!matched && state.isQuerying) note.textContent = "正在读取 " + symbol + " 的实时行情与日 K。";
  else if (!matched) note.textContent = "当前标的尚无匹配行情。可从列表点击“查看详情”加载，或打开图表与日 K 页面查询。";
  else if (reasons.length) note.textContent = "行情质量提示：" + reasons.join("；");
  else if (quality !== "valid") note.textContent = "服务端未提供详细质量原因；当前质量为“" + qualityLabel(quality) + "”，请结合来源与时间判断。";
  else note.textContent = "当前报价与所选股票匹配。MA5/MA20 仅基于当前股票有效日 K 计算；历史数据不足时不估算。";
  ["research-open-chart","research-add-watchlist","research-start-analysis"].forEach(id => { const b = $("#"+id); if (b) b.disabled = !symbol; });
}
function openResearchStock(symbol, name = "") {
  let normalized;
  try { normalized = normalizeSymbol(symbol); } catch (error) { setNotice(error.message, "danger"); return; }
  let q = "", bars = "";
  try { q = state.quote ? normalizeSymbol(state.quote.symbol || "") : ""; } catch {}
  try { bars = state.technicalSymbol ? normalizeSymbol(state.technicalSymbol) : ""; } catch {}
  const quoteMatches = q === normalized && Boolean(state.quote), barsMatch = bars === normalized;
  $("#symbol-input").value = normalized;
  state.selectedStockSearchItem = {symbol:normalized,name:name || normalized};
  setView("stock", { symbol: normalized, sub: "overview" });
  if (!quoteMatches || !barsMatch) void runQuoteQuery();
}
function openResearchChartView() {
  let symbol;
  try { symbol = getQuerySymbol(); } catch (error) { setNotice(error.message, "danger"); return; }
  let q = "", bars = "";
  try { q = state.quote ? normalizeSymbol(state.quote.symbol || "") : ""; } catch {}
  try { bars = state.technicalSymbol ? normalizeSymbol(state.technicalSymbol) : ""; } catch {}
  const quoteMatches = q === symbol && Boolean(state.quote), barsMatch = bars === symbol;
  setView("stock", { symbol, sub: "chart" });
  $("#daily-chart-panel")?.scrollIntoView({ behavior: "smooth", block: "start" });
  if (!quoteMatches || !barsMatch) void runQuoteQuery();
}

function clearBundleSnapshotMetadata() {
  state.bundleSnapshot = null;
  const root = $("#bundle-snapshot-strip");
  if (root) root.hidden = true;
  const feedback = $("#bundle-snapshot-feedback");
  if (feedback) {
    feedback.hidden = true;
    feedback.textContent = "";
  }
  const sources = $("#bundle-snapshot-sources");
  if (sources) sources.replaceChildren();
}

function renderBundleSnapshotMetadata(snapshot) {
  state.bundleSnapshot = snapshot && typeof snapshot === "object" ? snapshot : null;
  const root = $("#bundle-snapshot-strip");
  if (!root) return;
  if (!state.bundleSnapshot) {
    clearBundleSnapshotMetadata();
    return;
  }
  root.hidden = false;
  setText("#bundle-snapshot-id", state.bundleSnapshot.snapshot_id || "未报告");
  setText("#bundle-analysis-reference-time", state.bundleSnapshot.analysis_reference_time ? formatDateTime(state.bundleSnapshot.analysis_reference_time) : "未报告");
  setText("#bundle-fetched-at", state.bundleSnapshot.fetched_at ? formatDateTime(state.bundleSnapshot.fetched_at) : "未报告");
  setText("#bundle-quality-status", state.bundleSnapshot.quality_status ? qualityLabel(state.bundleSnapshot.quality_status) : "未报告");

  const sourceRoot = $("#bundle-snapshot-sources");
  sourceRoot.replaceChildren();
  const sources = state.bundleSnapshot.sources && typeof state.bundleSnapshot.sources === "object"
    ? Object.entries(state.bundleSnapshot.sources).filter(([key, value]) => key && value !== null && value !== undefined && String(value).trim())
    : [];
  if (!sources.length) {
    const empty = document.createElement("span");
    empty.className = "bundle-snapshot-source-empty";
    empty.textContent = "服务端未报告组件来源明细。";
    sourceRoot.append(empty);
  } else {
    const title = document.createElement("strong");
    title.textContent = "组件来源";
    sourceRoot.append(title);
    sources.slice(0, 8).forEach(([key, value]) => {
      const item = document.createElement("span");
      item.className = "bundle-snapshot-source";
      const label = document.createElement("small");
      label.textContent = String(key);
      const content = document.createElement("strong");
      content.textContent = String(value);
      item.append(label, content);
      sourceRoot.append(item);
    });
    if (sources.length > 8) {
      const more = document.createElement("span");
      more.className = "bundle-snapshot-source-empty";
      more.textContent = "另有 " + (sources.length - 8) + " 项来源，完整列表可通过复制元数据查看。";
      sourceRoot.append(more);
    }
  }
  const feedback = $("#bundle-snapshot-feedback");
  feedback.hidden = true;
  feedback.textContent = "";
}

function renderQuote(quote) {
  state.quote = quote;

  const symbol = quote.symbol || getQuerySymbol();
  setText("#quote-title", `${quote.name || symbol}  ${symbol}`);
  setText("#quote-subtitle", `来源：${quote.source || "未知"} · 标准化版本：${quote.normalization_version || "—"}`);
  setQualityPill($("#quote-quality"), quote.quality_status);
  setText("#metric-price", formatPrice(quote.current_price));
  const change = formatPrice(quote.change);
  const changePct = formatPercent(quote.change_percent);
  const changeValue = finiteNumberOrNull(quote.change);
  const changePercentValue = finiteNumberOrNull(quote.change_percent);
  setText("#metric-change", changeValue === null && changePercentValue === null ? "暂无涨跌数据" : `${change}（${changePct}）`);
  $("#metric-change").classList.toggle("positive", changeValue !== null && changeValue > 0);
  $("#metric-change").classList.toggle("negative", changeValue !== null && changeValue < 0);
  setText("#metric-amount", formatCompact(quote.amount));
  setText("#metric-volume", formatCompact(quote.volume));
  setText("#metric-turnover", quote.turnover_rate == null ? "—" : formatPercent(quote.turnover_rate));
  const volumeRatio = finiteNumberOrNull(quote.volume_ratio);
  setText("#metric-volume-ratio", `量比 ${volumeRatio === null ? "—" : volumeRatio.toFixed(2)}`);
  setText("#metric-source", quote.source || "未知");
  setText("#metric-quote-time", `行情时间 ${formatDateTime(quote.quote_time)}`);
  watchlistRender.renderResearchStockList();

  const reasons = Array.isArray(quote.quality_reasons) ? quote.quality_reasons : [];
  if (reasons.length) {
    setNotice(`行情质量已降级：${reasons.join("、")}`, "warning");
  }
}

function clearQuoteDisplay(symbol, phase = "failed") {
  state.quote = null;

  const isLoading = phase === "loading";
  setText("#quote-title", `${symbol} · ${isLoading ? "正在查询行情" : "实时行情不可用"}`);
  setText("#quote-subtitle", isLoading
    ? "正在读取当前标的的实时快照。"
    : "本次请求未取得实时报价；不会沿用之前标的的价格数据。");
  setQualityPill($("#quote-quality"), "unknown", isLoading ? "查询中" : "未取得报价");
  setText("#metric-price", "—");
  setText("#metric-change", isLoading ? "等待本次行情" : "本次报价不可用");
  $("#metric-change").classList.remove("positive", "negative");
  setText("#metric-amount", "—");
  setText("#metric-volume", "—");
  setText("#metric-turnover", "—");
  setText("#metric-volume-ratio", "量比 —");
  setText("#metric-source", "—");
  setText("#metric-quote-time", "行情时间未报告");
  watchlistRender.renderResearchStockList();
}

function renderTechnicalSummary(snapshot = calculateTechnicalIndicators(state.bars)) {
  state.technicalRows = snapshot.rows;
  const latest = snapshot.latest;
  const close = latest?.close;
  [5,20,60,120,250].forEach((period)=>{
    const value=latest?.["ma"+period],valueNode=$("#technical-ma-"+period),deltaNode=$("#technical-ma-"+period+"-change");
    valueNode.textContent=Number.isFinite(value)?value.toFixed(2):"样本不足";
    deltaNode.classList.remove("positive","negative");
    if(Number.isFinite(value)&&Number.isFinite(close)&&value!==0){
      const delta=(close/value-1)*100;
      deltaNode.textContent="收盘价距均线 "+(delta>0?"+":"")+delta.toFixed(2)+"%";
      if(delta>0)deltaNode.classList.add("positive");
      if(delta<0)deltaNode.classList.add("negative");
    } else deltaNode.textContent="至少需要 "+period+" 个有效收盘价";
  });
  const rsi=latest?.rsi14;
  $("#technical-rsi-value").textContent=Number.isFinite(rsi)?rsi.toFixed(2):"样本不足";
  $("#technical-rsi-state").textContent=!Number.isFinite(rsi)?"RSI(14) 至少需要 15 个有效收盘价":rsi>=70?"处于 70 参考线上方":rsi<=30?"处于 30 参考线下方":"位于 30–70 参考区间";
  $("#technical-rsi-state").classList.toggle("is-emphasis",Number.isFinite(rsi)&&(rsi>=70||rsi<=30));
  [["dif",latest?.macdDif],["signal",latest?.macdSignal],["histogram",latest?.macdHistogram]].forEach(([key,value])=>{
    $("#technical-macd-"+key).textContent=Number.isFinite(value)?value.toFixed(3):"—";
  });
  $("#technical-macd-state").textContent=Number.isFinite(latest?.macdHistogram)?"DIF / DEA / 柱值均已形成":"MACD 柱值通常需要至少 34 个有效收盘价";
  setText("#technical-sample-note",snapshot.validCloseCount+" 根有效收盘价 · 当前页面本地计算 · 不构成买卖信号");
  const hasRsi=renderRSIChart($("#technical-rsi-chart"),snapshot.rows);
  const hasMacd=renderMACDChart($("#technical-macd-chart"),snapshot.rows);
  $("#technical-rsi-chart-empty").hidden=hasRsi;
  $("#technical-macd-chart-empty").hidden=hasMacd;
  $("#technical-rsi-chart-empty").textContent=snapshot.validCloseCount<15?"有效收盘价不足 15 个，暂不能计算 RSI(14)。":"RSI 有效点不足，暂不能绘制曲线。";
  $("#technical-macd-chart-empty").textContent=snapshot.validCloseCount<34?"有效收盘价不足 34 个，暂不能形成完整 MACD(12,26,9)。":"MACD 有效点不足，暂不能绘制曲线。";
  $("#technical-indicator-status").textContent=snapshot.validCloseCount?snapshot.validCloseCount+" 根有效收盘价":"暂无日 K 数据";
}

function renderChartView() {
  const isCandles = state.chartView === "candles";
  $("#chart-view-close").classList.toggle("is-active", !isCandles);
  $("#chart-view-close").setAttribute("aria-pressed", String(!isCandles));
  $("#chart-view-candles").classList.toggle("is-active", isCandles);
  $("#chart-view-candles").setAttribute("aria-pressed", String(isCandles));
  $("#chart-title").textContent = isCandles ? "OHLC K 线与成交量" : "收盘价走势";
  $("#chart-legend").classList.toggle("chart-legend-candles", isCandles);
  setText("#chart-legend-label", isCandles ? "涨跌 K 线 · 成交量" : "收盘价");
  $("#close-chart").setAttribute("aria-label", isCandles ? "OHLC K 线与成交量" : "收盘价走势");
  setText("#chart-caption", `${state.chartMeta.adjustmentBasis} · ${state.bars.length} 根 · 按交易日期升序`);

  const chartOptions={...state.chartMeta,movingAverages:state.movingAverages,indicatorRows:state.technicalRows};
  const drawn=isCandles
    ? renderCandlestickVolumeChart($("#close-chart"),state.bars,chartOptions)
    : renderCloseChart($("#close-chart"),state.bars,chartOptions);
  $("#chart-empty").hidden = drawn;
  if (!drawn) {
    $("#chart-empty").textContent = !state.bars.length
      ? "查询行情后显示历史走势"
      : isCandles ? "没有可绘制的完整 OHLC K 线。" : "至少需要两根有效收盘价数据。";
  }

  const validBars = normalizeDailyBars(state.bars).filter((bar) => bar.close !== null);
  const latest = validBars[validBars.length - 1];
  setText("#chart-last-close", latest ? formatPrice(latest.close) : "—");
  setText("#chart-last-date", latest ? `截至 ${formatDate(latest.date)} · ${validBars.length} 根有效收盘数据` : "暂无有效收盘价");
  setText("#chart-quality-note", qualityLabel(state.chartMeta.qualityStatus));
}

function setChartView(view) {
  if (view !== "close" && view !== "candles") return;
  state.chartView = view;
  renderChartView();
}

function renderBars(response) {
  state.bars = Array.isArray(response.bars) ? response.bars : [];
  state.technicalSymbol = "";
  try {
    state.technicalSymbol = normalizeSymbol(response.symbol || getQuerySymbol());
  } catch {
    // 响应标识无法规范化时不关联任何个股均线，避免将错误标识当作当前股票。
  }
  state.chartMeta = {
    adjustmentBasis: String(response.adjustment_basis || "unknown"),
    volumeUnit: String(response.volume_unit || ""),
    amountUnit: String(response.amount_unit || ""),
    qualityStatus: response.quality_status || "unknown"
  };
  const bars = state.bars;
  const tbody = $("#bars-body");
  tbody.replaceChildren();
  setText("#bars-meta", `${bars.length} 根`);
  setText("#bars-caption", `标准化 OHLC · ${response.symbol || getQuerySymbol()} · ${qualityLabel(response.quality_status)}`);
  setText("#bars-adjustment", `复权口径 ${response.adjustment_basis || "unknown"}`);
  setText("#bars-warning", Array.isArray(response.warnings) && response.warnings.length ? response.warnings.join("；") : "显示最近交易日，最新日期在前");

  if (!bars.length) {
    const row = document.createElement("tr");
    const cell = makeCell("服务返回成功，但没有可展示的日 K 数据。");
    cell.colSpan = 9;
    cell.className = "table-empty";
    row.append(cell);
    tbody.append(row);
  } else {
    [...bars].reverse().slice(0, 40).forEach((bar) => {
      const row = document.createElement("tr");
      const changePercent = finiteNumberOrNull(bar.change_percent);
      row.append(
        makeCell(formatDate(bar.trade_date), "date-cell"),
        makeCell(formatPrice(bar.open)),
        makeCell(formatPrice(bar.high)),
        makeCell(formatPrice(bar.low)),
        makeCell(formatPrice(bar.close), "close-cell"),
        makeCell(formatPercent(bar.change_percent), changePercent !== null && changePercent > 0 ? "positive" : changePercent !== null && changePercent < 0 ? "negative" : ""),
        makeCell(formatCompact(bar.volume)),
        makeCell(bar.source || "—"),
      );
      const qualityCell = document.createElement("td");
      const pill = document.createElement("span");
      pill.className = `mini-quality mini-quality-${String(bar.quality_status || "unknown").toLowerCase()}`;
      pill.textContent = qualityLabel(bar.quality_status);
      qualityCell.append(pill);
      row.append(qualityCell);
      tbody.append(row);
    });
  }
  renderTechnicalSummary(calculateTechnicalIndicators(state.bars));
  watchlistRender.renderResearchStockList();
  renderChartView();
}

function renderSources(payload) {
  const sources = Array.isArray(payload.sources) ? payload.sources : [];
  state.sourceCount = sources.length;
  setText("#source-count", sources.length);
  setText("#normalization-version", `归一化版本 ${payload.normalization_version || "—"}`);
  const list = $("#data-source-list");
  list.replaceChildren();

  if (!sources.length) {
    const empty = document.createElement("div");
    empty.className = "empty-row";
    empty.textContent = "服务未返回已注册的数据源。";
    list.append(empty);
    return;
  }

  const capabilityDefinitions = [
    ["quote_capable", "实时行情"],
    ["daily_bar_capable", "日 K"],
    ["stock_basic_capable", "证券档案"],
    ["sector_ranking_capable", "行业/概念排行"],
    ["index_quote_capable", "核心指数"],
    ["market_breadth_capable", "市场涨跌分布"],
    ["limit_pool_capable", "涨跌停池"],
    ["stock_boards_capable", "个股所属板块"],
    ["fundamentals_capable", "季度财务指标"],
    ["valuation_capable", "个股估值指标"],
    ["hot_ranking_capable", "个股人气榜/飙升榜"],
    ["chip_capable", "筹码分布"],
    ["capital_flow_capable", "个股资金流"],
    ["announcements_capable", "个股公告"],
    ["dragon_tiger_capable", "龙虎榜"],
    ["trading_calendar_capable", "交易日历"]
  ];

  sources.forEach((source) => {
    const row = document.createElement("div");
    row.className = "source-row";
    const main = document.createElement("div");
    main.className = "source-main";
    const indicator = document.createElement("span");
    indicator.className = `source-indicator ${source.enabled ? "enabled" : "disabled"}`;
    const name = document.createElement("strong");
    name.textContent = source.name || "unknown";
    const capabilities = capabilityDefinitions.filter(([key]) => source[key] === true);
    const detail = document.createElement("small");
    detail.textContent = capabilities.length ? `${capabilities.length} 项已声明能力` : "未声明查询能力";
    const disclosure = document.createElement("details");
    disclosure.className = "source-capabilities";
    const summary = document.createElement("summary");
    summary.textContent = "查看能力明细";
    const listOfCapabilities = document.createElement("div");
    listOfCapabilities.className = "source-capability-list";
    if (capabilities.length) {
      capabilities.forEach(([, label]) => {
        const tag = document.createElement("span");
        tag.className = "source-capability-tag";
        tag.textContent = label;
        listOfCapabilities.append(tag);
      });
    } else {
      const emptyCapability = document.createElement("span");
      emptyCapability.className = "source-capability-empty";
      emptyCapability.textContent = "当前 API 未声明能力；不代表服务整体不可用。";
      listOfCapabilities.append(emptyCapability);
    }
    disclosure.append(summary, listOfCapabilities);
    main.append(indicator, name, detail, disclosure);
    const badge = document.createElement("span");
    badge.className = `source-state ${source.enabled ? "source-state-on" : "source-state-off"}`;
    badge.textContent = source.enabled ? "已注册" : "已禁用";
    row.append(main, badge);
    list.append(row);
  });
}

function renderSystemHealthTable(results) {
  const body = $("#system-health-body");
  if (!body) return;
  const checkedAt = formatDateTime(new Date().toISOString());
  const rows = [
    {
      name: "行情与分析服务",
      result: results?.liveness,
      detail: results?.readyz?.ok === false
        ? "就绪检查未通过：" + (results.readyz.error?.message || "服务端未报告原因")
        : "存活与就绪检查通过；依赖状态以服务端报告为准。"
    },
    {
      name: "数据源注册",
      result: results?.sources,
      detail: results?.sourceNames?.length
        ? "已注册：" + results.sourceNames.join("、")
        : "服务端未返回已注册数据源。"
    },
    {
      name: "当前页面",
      result: { ok: true, durationMs: 0 },
      detail: "浏览器已加载工作台外壳；此行的状态不代表服务端健康。"
    }
  ];
  body.replaceChildren();
  rows.forEach((row) => {
    const tr = document.createElement("tr");
    const nameCell = document.createElement("td");
    nameCell.textContent = row.name;
    const stateCell = document.createElement("td");
    const pill = document.createElement("span");
    const ok = row.result?.ok !== false;
    pill.className = "availability-pill " + (ok ? "is-local" : "is-error");
    pill.textContent = ok ? "正常" : "异常";
    stateCell.append(pill);
    const costCell = document.createElement("td");
    costCell.textContent = Number.isFinite(row.result?.durationMs) && row.result.durationMs > 0
      ? row.result.durationMs + " ms" : "—";
    const timeCell = document.createElement("td");
    timeCell.textContent = checkedAt;
    const detailCell = document.createElement("td");
    detailCell.textContent = row.detail;
    tr.append(nameCell, stateCell, costCell, timeCell, detailCell);
    body.append(tr);
  });
}

async function refreshServices() {
  const generation = ++serviceRefreshGeneration;
  const settings = state.settings;
  const staleResult = {
    marketOK: false,
    analysisOK: false,
    marketState: "unknown",
    analysisState: "unknown",
    stale: true
  };

  try {
    const checks = await Promise.all([
      runHealthCheck(analysisLiveness, settings),
      runHealthCheck(analysisHealth, settings)
    ]);
    const marketState = serviceHealthState(checks[0]);
    const analysisState = serviceHealthState(checks[1]);
    // 服务健康面板需要逐项结果与数据源清单；失败不影响顶栏连接状态。
    void (async () => {
      const sourcesCheck = await runHealthCheck(getDataSources, settings);
      if (generation !== serviceRefreshGeneration) return;
      renderSystemHealthTable({
        liveness: checks[0],
        readyz: checks[1],
        sources: sourcesCheck,
        sourceNames: Array.isArray(sourcesCheck.data?.sources)
          ? sourcesCheck.data.sources.map((item) => item.name || item.id || "未命名数据源").slice(0, 6)
          : []
      });
    })();
    const marketOK = marketState === "healthy";
    const analysisOK = analysisState === "healthy";
    if (generation !== serviceRefreshGeneration) {
      return { marketOK, analysisOK, marketState, analysisState, stale: true };
    }

    try {
      const connectionDot = $("#connection-dot");
      connectionDot.classList.toggle("is-online", marketOK && analysisOK);
      connectionDot.classList.toggle("is-offline", marketState === "failed" && analysisState === "failed");
      connectionDot.classList.toggle("is-unknown",
        ["unknown", "degraded"].includes(marketState) || ["unknown", "degraded"].includes(analysisState));
      const connectionLabel = marketOK && analysisOK ? "服务已连接"
        : marketState === "failed" && analysisState === "failed" ? "连接异常"
          : marketOK || analysisOK ? "部分连接"
            : marketState === "failed" || analysisState === "failed" ? "连接异常或状态未知" : "服务状态未知";
      setText("#connection-label", connectionLabel);
    } catch (renderError) {
      if (generation !== serviceRefreshGeneration) return staleResult;
      const message = "服务健康结果已获取，但状态显示更新失败：" + settingsCheckErrorMessage(renderError);
      try {
        const label = $("#connection-label");
        if (label) {
          label.textContent = "服务状态显示异常";
          label.title = message;
        }
      } catch {}
      return { marketOK, analysisOK, marketState, analysisState, stale: false, renderError: message };
    }
    return { marketOK, analysisOK, marketState, analysisState, stale: false };
  } catch (error) {
    if (generation !== serviceRefreshGeneration) return staleResult;
    const message = "服务健康检查流程异常：" + settingsCheckErrorMessage(error);
    // 即使健康请求或状态渲染意外失败，也将错误转换为结果，避免 void 调用产生未处理 rejection。
    try {
      const connectionDot = $("#connection-dot");
      connectionDot.classList.remove("is-online", "is-offline");
      connectionDot.classList.add("is-unknown");
    } catch {}
    try {
      const label = $("#connection-label");
      if (label) {
        label.textContent = "服务状态未知";
        label.title = message;
      }
    } catch {}
    return { ...staleResult, stale: false, error: message };
  }
}


function describeConnectionHealthResults(marketResult, analysisResult) {
  const marketState = serviceHealthState(marketResult);
  const analysisState = serviceHealthState(analysisResult);
  const describe = (name, result, status) => {
    if (status === "healthy") return name + " 检查通过";
    if (status === "failed") return name + " API 不可用（" + errorMessage(result.error) + "）";
    if (status === "unknown") return name + " API 状态未知（回包未提供可识别的健康状态）";
    return name + " API 返回需关注的状态（" + String(result.data?.status || "未知") + "）";
  };
  return {
    text: describe("Root Server 存活", marketResult, marketState) + "；" + describe("Root Server 就绪", analysisResult, analysisState),
    className: marketState === "healthy" && analysisState === "healthy"
      ? "settings-inline-status is-success"
      : "settings-inline-status is-warning"
  };
}

function settingsCheckErrorMessage(error) {
  try {
    return errorMessage(error);
  } catch {
    return "未知异常";
  }
}

function writeSettingsCheckOutputSafely(output, message, className = "settings-inline-status is-warning") {
  try {
    if (!output) return false;
    output.textContent = message;
    output.className = className;
    return true;
  } catch {
    return false;
  }
}

function releaseSettingsCheckButtonSafely(button, label) {
  try {
    if (!button) return;
    button.disabled = false;
    button.removeAttribute("aria-busy");
    button.textContent = label;
  } catch {
    // 控件不可写时也不能让检查流程的 finally 再次抛错。
  }
}

async function checkConnectionFromSettings() {
  try { savedConnectionCheckController?.abort(); } catch {}
  const generation = ++savedConnectionCheckGeneration;
  const controller = new AbortController();
  savedConnectionCheckController = controller;
  let button = null;
  let output = null;
  let settingsToCheck = null;
  try {
    button = $("#settings-check-connection");
    output = $("#settings-connection-check");
    settingsToCheck = { ...state.settings };
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    button.textContent = "检查中…";
    writeSettingsCheckOutputSafely(output, "正在检查 Root Server 存活与就绪状态…", "settings-inline-status");

    const [marketResult, analysisResult] = await Promise.all([
      runHealthCheck(analysisLiveness, settingsToCheck, 6000, controller.signal),
      runHealthCheck(analysisHealth, settingsToCheck, 6000, controller.signal)
    ]);
    if (generation !== savedConnectionCheckGeneration) return;
    const currentSettings = state.settings;
    if (
      currentSettings.marketBase !== settingsToCheck.marketBase ||
      currentSettings.analysisBase !== settingsToCheck.analysisBase
    ) {
      writeSettingsCheckOutputSafely(
        output,
        "检查期间已保存的连接配置发生变化，旧结果已忽略，请使用当前配置重新检查。",
        "settings-inline-status is-warning"
      );
      return;
    }
    const summary = describeConnectionHealthResults(marketResult, analysisResult);
    writeSettingsCheckOutputSafely(
      output,
      "Root Server 检查结果：" + summary.text +
        "。健康检查不验证 Provider 的每次真实请求，也不会更改全局连接状态。",
      summary.className
    );
  } catch (error) {
    if (generation !== savedConnectionCheckGeneration) return;
    const currentSettings = state.settings;
    const configurationChanged = settingsToCheck && (
      currentSettings.marketBase !== settingsToCheck.marketBase ||
      currentSettings.analysisBase !== settingsToCheck.analysisBase
    );
    let message = "连接检查失败：" + settingsCheckErrorMessage(error);
    if (!settingsToCheck) message = "连接检查未能启动：" + settingsCheckErrorMessage(error);
    else if (configurationChanged) {
      message = "检查期间已保存的连接配置发生变化，旧错误已忽略，请使用当前配置重新检查。";
    }
    if (!output) {
      try { output = $("#settings-connection-check"); } catch {}
    }
    writeSettingsCheckOutputSafely(output, message, "settings-inline-status is-warning");
  } finally {
    if (savedConnectionCheckController === controller) savedConnectionCheckController = null;
    if (generation === savedConnectionCheckGeneration) {
      if (!button) {
        try { button = $("#settings-check-connection"); } catch {}
      }
      releaseSettingsCheckButtonSafely(button, "检查连接");
    }
  }
}

async function checkDraftConnectionFromSettings() {
  try { draftConnectionCheckController?.abort(); } catch {}
  const generation = ++draftConnectionCheckGeneration;
  const controller = new AbortController();
  draftConnectionCheckController = controller;
  let button = null;
  let output = null;
  let testedDraft = null;
  let settingsToCheck = null;
  try {
    button = $("#settings-check-draft-connection");
    output = $("#settings-draft-connection-check");
    testedDraft = readConnectionDraft();
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    button.textContent = "检查中…";
    writeSettingsCheckOutputSafely(
      output,
      "正在测试表单中的行情与研究 API 地址；本次检查不会保存配置…",
      "settings-inline-status"
    );

    // 草稿检查只验证设置页中的未保存配置，不写入全局设置。
    settingsToCheck = mergeConnectionDraft(testedDraft, state.settings);
    const [marketResult, analysisResult] = await Promise.all([
      runHealthCheck(analysisLiveness, settingsToCheck, 6000, controller.signal),
      runHealthCheck(analysisHealth, settingsToCheck, 6000, controller.signal)
    ]);
    if (generation !== draftConnectionCheckGeneration) return;
    const currentDraft = readConnectionDraft();
    const currentSettingsToCheck = mergeConnectionDraft(currentDraft, state.settings);
    if (
      connectionDraftChanged(testedDraft, currentDraft) ||
      currentSettingsToCheck.marketBase !== settingsToCheck.marketBase ||
      currentSettingsToCheck.analysisBase !== settingsToCheck.analysisBase
    ) {
      writeSettingsCheckOutputSafely(
        output,
        "检查期间连接草稿或已保存配置发生变化，已忽略旧结果，请重新检查当前草稿。",
        "settings-inline-status is-warning"
      );
      return;
    }
    const summary = describeConnectionHealthResults(marketResult, analysisResult);
    writeSettingsCheckOutputSafely(
      output,
      "Root Server 检查结果：" + summary.text +
        "。健康检查不验证 Provider 的每次真实请求，也不会更改全局连接状态。",
      summary.className
    );
  } catch (error) {
    if (generation !== draftConnectionCheckGeneration) return;
    let configurationChanged = false;
    let currentDraft = null;
    if (testedDraft) {
      try {
        currentDraft = readConnectionDraft();
        configurationChanged = connectionDraftChanged(testedDraft, currentDraft);
      } catch {
        configurationChanged = true;
      }
    }
    if (!configurationChanged && settingsToCheck && currentDraft) {
      try {
        const currentSettingsToCheck = mergeConnectionDraft(currentDraft, state.settings);
        configurationChanged = currentSettingsToCheck.marketBase !== settingsToCheck.marketBase ||
          currentSettingsToCheck.analysisBase !== settingsToCheck.analysisBase ||
          false;
      } catch {
        configurationChanged = true;
      }
    }
    let message = testedDraft
      ? "连接检查失败：" + settingsCheckErrorMessage(error)
      : "草稿连接检查未能启动：" + settingsCheckErrorMessage(error);
    if (configurationChanged) {
      message = "检查期间连接草稿或已保存配置发生变化，旧错误已忽略，请重新检查当前草稿。";
    }
    if (!output) {
      try { output = $("#settings-draft-connection-check"); } catch {}
    }
    writeSettingsCheckOutputSafely(output, message, "settings-inline-status is-warning");
  } finally {
    if (draftConnectionCheckController === controller) draftConnectionCheckController = null;
    if (generation === draftConnectionCheckGeneration) {
      if (!button) {
        try { button = $("#settings-check-draft-connection"); } catch {}
      }
      releaseSettingsCheckButtonSafely(button, "检查未保存配置");
    }
  }
}


function invalidateSourceRefresh(message = "连接配置已变更，旧的数据源能力结果已作废，请重新读取。") {
  sourceRefreshGeneration += 1;
  const controller = sourceRefreshController;
  sourceRefreshController = null;
  try { controller?.abort(); } catch {}
  try {
    const list = $("#data-source-list");
    if (list) {
      const hint = document.createElement("div");
      hint.className = "empty-row";
      hint.textContent = message;
      list.replaceChildren(hint);
    }
    setText("#source-count", "—");
    setText("#normalization-version", "归一化版本 —");
    state.sourceCount = 0;
  } catch {
    // 连接代际先失效；局部 DOM 不可用不能让旧响应重新生效。
  }
  try {
    const button = $("#reload-sources");
    if (button) {
      button.disabled = false;
      button.removeAttribute("aria-busy");
      button.textContent = "刷新 ↻";
    }
  } catch {}
}

async function refreshSources() {
  const generation = ++sourceRefreshGeneration;
  try { sourceRefreshController?.abort(); } catch {}
  const controller = new AbortController();
  sourceRefreshController = controller;
  const settings = state.settings;
  let button = null;
  let list = null;

  const showMessage = (message, className = "empty-row") => {
    try {
      if (!list) list = $("#data-source-list");
      if (!list) return false;
      list.replaceChildren();
      const hint = document.createElement("div");
      hint.className = className;
      hint.textContent = message;
      list.append(hint);
      return true;
    } catch {
      return false;
    }
  };
  const setSourceTextSafely = (selector, value) => {
    try {
      setText(selector, value);
    } catch {
      // 列表或摘要节点更新失败时，仍应让请求和按钮收尾继续。
    }
  };

  try {
    try { button = $("#reload-sources"); } catch {}
    try { list = $("#data-source-list"); } catch {}

    // 初始化 UI 独立保护；局部 DOM 故障不能阻止读取当前配置能力。
    showMessage("正在读取当前连接配置对应的数据源能力…");
    setSourceTextSafely("#source-count", "—");
    setSourceTextSafely("#normalization-version", "归一化版本 —");
    state.sourceCount = 0;
    try {
      if (button) {
        button.disabled = true;
        button.textContent = "读取中…";
        button.setAttribute("aria-busy", "true");
      }
    } catch {
      // 若按钮无法更新，仍继续执行能力读取。
    }


    const payload = await getDataSources(settings, controller.signal);
    if (controller.signal.aborted || generation !== sourceRefreshGeneration) return;
    try {
      renderSources(payload);
    } catch (error) {
      let message = "未知异常";
      try { message = errorMessage(error); } catch {}
      showMessage("数据源能力已读取，但页面渲染失败：" + message, "empty-row error-text");
    }
  } catch (error) {
    if (controller.signal.aborted || generation !== sourceRefreshGeneration) return;
    let message = "未知异常";
    try { message = errorMessage(error); } catch {}
    showMessage(message, "empty-row error-text");
    setSourceTextSafely("#source-count", "—");
    setSourceTextSafely("#normalization-version", "归一化版本 —");
    state.sourceCount = 0;
  } finally {
    if (generation === sourceRefreshGeneration && sourceRefreshController === controller) {
      sourceRefreshController = null;
      try {
        if (!button) button = $("#reload-sources");
        if (button) {
          button.disabled = false;
          button.removeAttribute("aria-busy");
          button.textContent = "刷新 ↻";
        }
      } catch {
        // 刷新按钮 DOM 不可用时，finally 不能再制造未处理的 Promise rejection。
      }
    }
  }
}


function shanghaiDateKey(value = new Date()) {
  const parts = new Intl.DateTimeFormat("en", {
    timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit"
  }).formatToParts(value);
  const fields = Object.fromEntries(parts.map((part) => [part.type, part.value]));
  return fields.year + "-" + fields.month + "-" + fields.day;
}

function configureDateInputs() {
  const today = shanghaiDateKey();
  $("#bar-start-date").max = today;
  $("#bar-end-date").max = today;
}

function clearBarsDisplay(symbol, message = "当前条件尚无日 K 结果。") {
  state.bars = [];
  state.technicalSymbol = "";
  state.chartMeta = { adjustmentBasis: "unknown", volumeUnit: "", amountUnit: "", qualityStatus: "unknown" };
  const tbody = $("#bars-body");
  tbody.replaceChildren();
  const row = document.createElement("tr");
  const cell = makeCell(message);
  cell.colSpan = 9;
  cell.className = "table-empty";
  row.append(cell);
  tbody.append(row);
  setText("#bars-meta", "未加载");
  setText("#bars-caption", `标准化 OHLC · ${symbol || "尚未选择"} · 未加载`);
  setText("#bars-adjustment", "复权口径 —");
  setText("#bars-warning", message);
  renderTechnicalSummary(calculateTechnicalIndicators([]));
  renderChartView();
  $("#chart-empty").textContent = message;
  $("#chart-empty").hidden = false;
  watchlistRender.renderResearchStockList();
}

function clearMarketQueryResults(symbol, message) {
  const label = String(symbol || "").trim() || "当前标的";
  clearQuoteDisplay(label, "failed");
  clearBarsDisplay(label, message || "当前查询条件已变化，尚未读取新数据。");
  clearBundleSnapshotMetadata();
  setText("#last-updated", "—");
  setText("#query-hint", message || "当前查询条件已变化，旧行情快照已清除。");
  setNotice("", "info");
  stockResearch.invalidate(message || "当前查询条件已变化，请重新加载个股研究资料。");
}

function releaseQuoteQueryControls() {
  $("#quote-form").classList.remove("is-loading");
  $("#quote-form button[type='submit']").disabled = false;
}

function cancelQuoteQuery({ clearResults = false, symbol = "", message = "当前行情查询已取消。" } = {}) {
  const wasActive = state.isQuerying || Boolean(state.quoteQueryController);
  if (wasActive) state.quoteQueryGeneration += 1;
  const controller = state.quoteQueryController;
  state.quoteQueryController = null;
  state.quoteQueryKey = "";
  state.isQuerying = false;
  if (controller) controller.abort();
  releaseQuoteQueryControls();
  if (clearResults) {
    clearMarketQueryResults(symbol || $("#symbol-input").value.trim(), message);
    state.lastQueryInput = "";
  }
}

function quoteQueryKey(symbol, startDate, endDate, limit, adjustment) {
  return JSON.stringify([symbol, startDate, endDate, limit, adjustment, normalizeBasePath(state.settings.marketBase, "/")]);
}

function responseSymbolMismatch(payload, requestedSymbol, label) {
  const responseSymbol = String(payload?.symbol ?? "").trim();
  if (!responseSymbol) return "";
  try {
    if (comparableMarketSymbol(responseSymbol) === comparableMarketSymbol(requestedSymbol)) return "";
  } catch {
    // 无法规范化的响应标识必须按不匹配处理，不将其显示为当前标的数据。
  }
  return label + "返回的证券代码 " + responseSymbol + " 与请求标的 " + requestedSymbol + " 不匹配，已忽略结果。";
}

function sameMarketSymbol(left, right) {
  try {
    return comparableMarketSymbol(left) === comparableMarketSymbol(right);
  } catch {
    return false;
  }
}


function handleQuoteCriteriaChange(message = "查询条件已变化，旧行情与日 K 已清除，请重新查询。") {
  cancelQuoteQuery({ clearResults: true, symbol: $("#symbol-input").value.trim(), message });
}

function handleSymbolInputChange() {
  const current = $("#symbol-input").value.trim();
  const activeInputChanged = state.isQuerying && current !== state.quoteQueryInput;
  const displayedResultChanged = Boolean(state.lastQueryInput) && current !== state.lastQueryInput;
  if (activeInputChanged || displayedResultChanged) {
    cancelQuoteQuery({
      clearResults: true,
      symbol: current,
      message: "标的输入已变化，旧行情、日 K 和相关研究快照已清除。请选择/确认新股票后重新查询。"
    });
  }
}

async function runQuoteQuery(event) {
  event?.preventDefault();
  let symbol;
  let startDate;
  let endDate;
  let limit;
  let adjustment;
  try {
    symbol = getQuerySymbol();
    state.settings.marketBase = normalizeBasePath(state.settings.marketBase, "/");
    startDate = $("#bar-start-date").value;
    endDate = $("#bar-end-date").value;
    limit = Number($("#bar-limit").value) || 120;
    adjustment = $("#adjustment").value;
    const today = shanghaiDateKey();
    if (startDate && endDate && startDate > endDate) throw new Error("开始日期不能晚于结束日期。");
    if (startDate && startDate > today) throw new Error("开始日期不能晚于上海时区的今天。");
    if (endDate && endDate > today) throw new Error("结束日期不能晚于上海时区的今天。");
  } catch (error) {
    cancelQuoteQuery({ clearResults: true, symbol: $("#symbol-input").value.trim(), message: error.message });
    setNotice(error.message, "danger");
    return;
  }
  const requestKey = quoteQueryKey(symbol, startDate, endDate, limit, adjustment);
  if (state.isQuerying && state.quoteQueryKey === requestKey) return;
  if (state.isQuerying) cancelQuoteQuery();

  // 新的用户行情查询允许后续成功回包建立新的临时问股上下文。
  const generation = ++state.quoteQueryGeneration;
  const controller = new AbortController();
  let bundleResponse = null;
  let quoteResult;
  let barsResult;
  let usedLegacyBundleFallback = false;

  try {

    state.quoteQueryController = controller;
    state.quoteQueryKey = requestKey;
    state.quoteQueryInput = $("#symbol-input").value.trim();
    state.lastQueryInput = state.quoteQueryInput;
    state.isQuerying = true;
    $("#quote-form").classList.add("is-loading");
    $("#quote-form button[type='submit']").disabled = true;
    setNotice("", "info");
    setText("#query-hint", `正在查询 ${symbol} 的实时行情与日 K…`);

    clearQuoteDisplay(symbol, "loading");
    clearBarsDisplay(symbol, "正在读取本次日 K，尚无新结果。");
    clearBundleSnapshotMetadata();
    if (!startDate && !endDate) {
      // No custom date range: prefer one backend snapshot for a consistent quote + daily-bar view.
      try {
        bundleResponse = await getMarketBundle(state.settings, symbol, {
          lookbackDays: Math.min(2000, Math.max(20, limit)),
          adjustment
        }, controller.signal);
      } catch (error) {
      if (controller.signal.aborted || generation !== state.quoteQueryGeneration) return;
      if (error.status === 404) {
        // Older deployed servers may not expose Bundle yet. Only this case falls back to two requests.
        usedLegacyBundleFallback = true;
        [quoteResult, barsResult] = await Promise.allSettled([
          getQuote(state.settings, symbol, controller.signal),
          getDailyBars(state.settings, symbol, { limit, adjustment }, controller.signal)
        ]);
      } else {
        // Avoid retrying all providers through two endpoints after an aggregate Bundle failure.
        quoteResult = { status: "rejected", reason: error };
        barsResult = { status: "rejected", reason: error };
      }
    }
    if (bundleResponse) {
      const bundleMismatch = responseSymbolMismatch(bundleResponse, symbol, "统一行情快照");
      if (bundleMismatch) {
        bundleResponse = null;
        quoteResult = { status: "rejected", reason: new Error(bundleMismatch) };
        barsResult = { status: "rejected", reason: new Error(bundleMismatch) };
      } else if (bundleResponse.quote && typeof bundleResponse.quote === "object") {
        const quoteMismatch = responseSymbolMismatch(bundleResponse.quote, symbol, "统一快照中的实时行情");
        if (quoteMismatch) {
          bundleResponse = {
            ...bundleResponse,
            quote: null,
            warnings: [...(Array.isArray(bundleResponse.warnings) ? bundleResponse.warnings : []), quoteMismatch]
          };
        }
      }
    }
  } else {
    // Bundle has no start/end query parameters; honor explicit date ranges with the existing daily-bars API.
    [quoteResult, barsResult] = await Promise.allSettled([
      getQuote(state.settings, symbol, controller.signal),
      getDailyBars(state.settings, symbol, { limit, adjustment, start: startDate, end: endDate }, controller.signal)
    ]);
  }

  if (controller.signal.aborted || generation !== state.quoteQueryGeneration) return;
  if (!bundleResponse) {
    if (quoteResult?.status === "fulfilled") {
      const mismatch = responseSymbolMismatch(quoteResult.value, symbol, "实时行情");
      if (mismatch) quoteResult = { status: "rejected", reason: new Error(mismatch) };
    }
    if (barsResult?.status === "fulfilled") {
      const mismatch = responseSymbolMismatch(barsResult.value, symbol, "日 K");
      if (mismatch) barsResult = { status: "rejected", reason: new Error(mismatch) };
    }
  }
  if (bundleResponse) {
    renderBundleSnapshotMetadata(bundleResponse);
    const bundleBars = Array.isArray(bundleResponse.daily_bars) ? bundleResponse.daily_bars : [];
    if (bundleResponse.quote && typeof bundleResponse.quote === "object") {
      renderQuote(bundleResponse.quote);
    } else {
      clearQuoteDisplay(symbol, "failed");
    }

    const actualAdjustment = bundleBars.find((bar) => bar.adjustment_basis)?.adjustment_basis
      || (bundleBars.length ? adjustment : "unknown");
    renderBars({
      symbol: bundleResponse.symbol || symbol,
      bars: bundleBars,
      adjustment_basis: actualAdjustment,
      volume_unit: bundleBars[0]?.volume_unit || (bundleBars.length ? "shares" : ""),
      amount_unit: bundleBars[0]?.amount_unit || (bundleBars.length ? "CNY" : ""),
      quality_status: bundleResponse.quality_status || "unknown",
      warnings: Array.isArray(bundleResponse.warnings) ? bundleResponse.warnings : []
    });

    const warnings = Array.isArray(bundleResponse.warnings) ? bundleResponse.warnings : [];
    const quoteMissing = !(bundleResponse.quote && typeof bundleResponse.quote === "object");
    const needsWarning = warnings.length > 0
      || bundleResponse.quality_status !== "valid"
      || (bundleResponse.quote?.quality_status && bundleResponse.quote.quality_status !== "valid");
    if (quoteMissing) {
      setNotice(`统一快照已返回 ${bundleBars.length} 根日 K，但没有返回实时行情。${warnings.length ? "提示：" + warnings.join("；") : ""}`, "warning");
    } else if (needsWarning) {
      setNotice(`统一行情快照质量状态：${qualityLabel(bundleResponse.quality_status)}。${warnings.length ? "提示：" + warnings.join("；") : ""}`, "warning");
    }
  } else {
    if (quoteResult.status === "fulfilled") {
      renderQuote(quoteResult.value);
      if (quoteResult.value.quality_status && quoteResult.value.quality_status !== "valid") {
        setNotice(`行情接口已返回数据，但质量状态为“${qualityLabel(quoteResult.value.quality_status)}”。请同时查看质量原因及数据源验收记录。`, "warning");
      }
    } else {
      clearQuoteDisplay(symbol, "failed");
      setNotice(`实时行情查询失败：${errorMessage(quoteResult.reason)}`, "danger");
    }

    if (barsResult.status === "fulfilled") {
      renderBars(barsResult.value);
      const warnings = barsResult.value.warnings || [];
      if (warnings.length || barsResult.value.quality_status !== "valid") {
        setNotice(`日 K 已返回 ${(barsResult.value.bars || []).length} 根，质量状态：${qualityLabel(barsResult.value.quality_status)}。${warnings.length ? `提示：${warnings.join("；")}` : ""}`, "warning");
      }
    } else {
      renderBars({ symbol, bars: [], adjustment_basis: adjustment, quality_status: "unknown", warnings: ["日 K 查询失败：" + errorMessage(barsResult.reason)] });
      setText("#bars-meta", "查询失败");
      $("#chart-empty").textContent = "日 K 查询失败，旧标的图表已清除。";
      $("#chart-empty").hidden = false;
      if (quoteResult.status === "fulfilled") setNotice(`实时行情已返回，日 K 查询失败：${errorMessage(barsResult.reason)}`, "warning");
    }
  }

  setText("#last-updated", new Intl.DateTimeFormat("zh-CN", { timeZone: "Asia/Shanghai", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false }).format(new Date()));
  const compatibilityHint = usedLegacyBundleFallback
    ? " · 当前服务未提供 Bundle 接口，已回退为两次独立请求"
    : "";
  setText("#query-hint", `请求标的：${symbol} · 日 K 上限：${limit} · 复权口径：${adjustment} · 日期：${startDate || "起始不限"} 至 ${endDate || "截至今天"}${compatibilityHint}`);
  } catch (error) {
    if (!controller.signal.aborted && generation === state.quoteQueryGeneration) {
      let message = "未知异常";
      try { message = errorMessage(error); } catch {}
      try {
        clearMarketQueryResults(symbol, "本次行情结果无法展示，旧快照已清除。");
      } catch (renderError) {
        try {
          message += "；清理旧行情显示失败：" + errorMessage(renderError);
        } catch {}
      }
      try {
        setNotice("行情查询结果处理失败：" + message, "danger");
      } catch {
        try { setText("#query-hint", "行情查询失败，且错误提示更新失败：" + message); } catch {}
      }
    }
  } finally {
    if (generation === state.quoteQueryGeneration) {
      // 先释放逻辑锁，再分别尽力更新摘要和表单控件，避免任一渲染失败跳过按钮解锁。
      state.isQuerying = false;
      state.quoteQueryController = null;
      state.quoteQueryKey = "";
      try {
        renderResearchOverview();
      } catch (renderError) {
        try {
          setText("#query-hint", "行情请求已结束，但个股研究摘要刷新失败：" + errorMessage(renderError));
        } catch {}
      }
      try {
        releaseQuoteQueryControls();
      } catch (unlockError) {
        try {
          setNotice("行情请求已结束，但查询按钮状态恢复失败：" + errorMessage(unlockError), "warning");
        } catch {
          try { setText("#query-hint", "行情请求已结束，请重新载入页面恢复查询控件。"); } catch {}
        }
      }
    }
  }
}
// 策略管理与研究任务共用同一份服务端策略清单；浏览器不缓存策略定义作为事实源。
const quantStrategies = bindQuantStrategies({ getSettings: () => state.settings });
bindQuantFactorResearch({ getSettings: () => state.settings });

const researchRun = createResearchRunView({
  state,
  errorMessage,
  persistTaskReference,
  responseIdentityError,
  setQualityPill,
  refreshHistoryAfterRunCreate,
  setRecentTasksFeedback,
  // 研究结果可能改变自选股卡片的最近任务信息，渲染完成后刷新一次。
  refreshWatchlist: () => watchlistRender.renderWatchlist()
});
// 主入口仍按原名调度任务动作，实现统一在 views/research/run.js。
const {
  renderTask, renderTaskEvents, renderTaskResult, renderRunStatus,
  renderTaskFlowSummary, renderSelectedTaskEvent, loadTaskRunResult,
  createTask, pollTask, pollTaskSafely, stopTaskPolling, abortRunResultRequest,
  releaseRunResultReloadBusy, openRunFlowDrawer,
  pauseTaskPollingForHiddenPage, resumeTaskPollingAfterVisiblePage
} = researchRun;

async function startAnalysisForSymbol(input) {
  let symbol;
  try {
    symbol = normalizeAnalysisSymbol(input);
  } catch (error) {
    setNotice(error.message, "danger");
    return;
  }
  $("#task-symbols").value = symbol;
  $("#task-type").value = "post_market_scan";
  setView("research", { sub: "run" });
  // 直接从股票详情发起时，setView 会异步读取最近交易日；必须等日期就绪再提交。
  // loadPreviousTradingDay 保留用户已选的历史日期，读取失败时由表单给出手动选择提示。
  await researchRun.loadPreviousTradingDay();
  $("#task-form").requestSubmit();
}

function startQuoteAnalysis() {
  startAnalysisForSymbol(state.quote?.symbol || $("#symbol-input").value);
}

function activateTaskReference(record) {
  if (!record || typeof record.task_id !== "string" || !record.task_id.trim()) return false;
  const requestedBase = String(record.baseRef || state.settings.analysisBase);
  if (requestedBase !== state.settings.analysisBase) {
    setRecentTasksFeedback(
      "该任务属于研究 API 地址 " + requestedBase + "，当前地址是 " + state.settings.analysisBase +
      "。已阻止向新地址读取旧 task_id；切回原地址后可以恢复此任务。",
      "warning"
    );
    return false;
  }
  state.activeTaskReferencePersistenceDisabled = false;
  state.taskContextGeneration += 1;
  abortRunResultRequest();
  state.runResultGeneration += 1;
  releaseRunResultReloadBusy();
  stopTaskPolling();
  state.taskId = record.task_id;
  state.taskCreatedAt = typeof record.created_at === "string" ? record.created_at : "";
  state.runId = typeof record.run_id === "string" ? record.run_id : "";
  state.runBase = requestedBase;
  state.taskSymbols = Array.isArray(record.symbols) ? record.symbols : [];
  state.taskType = record.task_type || "post_market_scan";
  state.taskStatus = record.status || "";
  state.taskFailureCode = record.failure_code || "";
  state.taskErrorMessage = record.error_message || "";
  state.taskStatusLoading = true;
  state.taskStatusError = "";
  state.taskStatusErrorRetrying = false;
  state.runResult = null;
  // 切换 Run 或服务地址时，必须同步清空完整报告，避免旧 Run 内容残留。
  state.runReport = null;
  state.runResultReadStatus = "";
  state.runResultReadError = "";
  state.runView = null;
  state.runAttemptsLoaded = false;
  state.runAttemptsError = "";
  state.taskSequence = 0;
  state.taskEventCursor = 0;
  state.taskEvents.clear();
  state.taskEventFilter = "all";
  state.taskEventsLoaded = false;
  state.taskEventsUnavailable = false;
  state.taskEventsError = "";
  state.selectedTaskEventSequence = null;
  state.expandedTaskEventSequences.clear();
  try {
    $("#task-symbols").value = state.taskSymbols.join(", ") || "600519";
    if (["post_market_scan", "watchlist_scan", "position_review"].includes(state.taskType)) {
      $("#task-type").value = state.taskType;
    }
    $("#task-empty").hidden = true;
    $("#task-detail").hidden = false;
    $("#task-result-section").hidden = true;
    $("#run-flow-result-empty")?.removeAttribute("hidden");
    $("#task-result-metrics").replaceChildren();
    $("#task-result-structured").replaceChildren();
    $("#task-result-warnings").replaceChildren();
    setText("#task-id-value", state.taskId);
    setText("#task-run-id", state.runId);
    setText("#task-current-stage", "正在恢复任务");
    setQualityPill($("#task-status-pill"), "unknown", "正在恢复");
    $("#task-poll-label").textContent = "正在从服务端恢复状态与阶段事件…";
    setView("research", { sub: "run" });
    renderRunStatus("");
    openRunFlowDrawer();
    renderTaskEvents();
    persistTaskReference();
  } catch (error) {
    let message = "未知异常";
    try {
      message = errorMessage(error);
    } catch {
      // 恢复视图自身发生异常时，仍必须启动当前任务的权威状态读取。
    }
    try {
      state.taskStatusError = "恢复任务界面时发生错误：" + message;
    } catch {}
    try {
      const pollLabel = $("#task-poll-label");
      if (pollLabel) {
        pollLabel.textContent =
          "任务引用已切换，但部分界面更新失败；正在继续读取服务端状态。详情：" + message;
      }
    } catch {
      // 诊断节点不可用时仍继续发起安全轮询。
    }
  }
  void pollTaskSafely(state.pollGeneration);
  return true;
}
function restoreLastTask() {
  let record;
  try {
    record = JSON.parse(localStorage.getItem(RUN_REFERENCE_KEY) || "null");
  } catch {
    return false;
  }
  return activateTaskReference(record);
}

async function copyText(text) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Fall through when the clipboard API exists without permission.
    }
  }
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.append(textarea);
  textarea.select();
  const copied = document.execCommand("copy");
  textarea.remove();
  if (!copied) throw new Error("浏览器未允许复制，请手动展开原始 JSON 后复制。");
}

function readConnectionDraft() {
  return {
    marketBase: $("#market-base-input").value,
    analysisBase: $("#analysis-base-input").value,
  };
}

function connectionDraftIsDirty() {
  return connectionDraftChanged(initialConnectionDraft, readConnectionDraft());
}

function syncConnectionDraftState() {
  const dirty = connectionDraftIsDirty();
  $("#connection-dirty-state").hidden = !dirty;
  $("#connection-dirty-state").textContent = dirty
    ? "存在未保存的连接配置更改。保存只会修改当前浏览器连接配置，不会更改服务器 .env。"
    : "没有未保存的连接配置更改。";
  $("#save-settings").disabled = !dirty;
  $("#cancel-settings").disabled = !dirty;
  return dirty;
}


function openSettings() {
  $("#market-base-input").value = state.settings.marketBase;
  // API base inputs are hidden and fixed to the Root Server same-origin path.
  $("#analysis-base-input").value = state.settings.analysisBase;
  initialConnectionDraft = readConnectionDraft();
  syncConnectionDraftState();
  $("#settings-check-draft-connection").disabled = false;
  $("#settings-check-draft-connection").removeAttribute("aria-busy");
  $("#settings-check-draft-connection").textContent = "检查未保存配置";
  $("#settings-draft-connection-check").textContent = "尚未检查未保存配置。";
  $("#settings-draft-connection-check").className = "settings-inline-status";

}

function safelyUpdateTaskContextUi(label, update) {
  try {
    update();
  } catch (error) {
    let message = "未知异常";
    try {
      message = errorMessage(error);
    } catch {
      // 诊断格式化失败时仍需允许设置保存流程继续。
    }
    try {
      state.taskStatusError = [state.taskStatusError, label + message].filter(Boolean).join("；");
    } catch {}
    try {
      const feedback = $("#task-create-feedback");
      if (feedback) {
        feedback.hidden = false;
        feedback.textContent =
          "研究 API 地址已变化，旧任务状态已作废；部分界面清理失败：" + label + message +
          "。请重新载入页面核对显示。";
      }
    } catch {
      // 视图与反馈节点均不可用时，不能阻断配置应用流程。
    }
  }
}

function invalidateActiveTaskForAnalysisBaseChange(previousBase, nextBase) {
  state.taskContextGeneration += 1;
  state.analysisConnectionGeneration += 1;
  abortRunResultRequest();
  state.runResultGeneration += 1;
  releaseRunResultReloadBusy();
  stopTaskPolling();
  state.taskId = "";
  state.taskCreatedAt = "";
  state.runId = "";
  state.runBase = "";
  state.taskSymbols = [];
  state.taskType = "post_market_scan";
  state.taskStatus = "";
  state.taskStatusLoading = false;
  state.taskStatusError = "";
  state.taskStatusErrorRetrying = false;
  state.runResult = null;
  // 切换 Run 或服务地址时，必须同步清空完整报告，避免旧 Run 内容残留。
  state.runReport = null;
  state.runResultReadStatus = "";
  state.runResultReadError = "";
  state.runView = null;
  state.runAttemptsLoaded = false;
  state.runAttemptsError = "";
  state.taskSequence = 0;
  state.taskEventCursor = 0;
  state.taskEvents.clear();
  state.taskEventFilter = "all";
  state.taskEventsLoaded = false;
  state.taskEventsUnavailable = false;
  state.taskEventsError = "";
  state.selectedTaskEventSequence = null;
  state.expandedTaskEventSequences.clear();
  safelyUpdateTaskContextUi("清理任务详情失败：", () => {
    $("#task-empty").hidden = false;
    $("#task-detail").hidden = true;
    $("#task-result-section").hidden = true;
  $("#run-flow-result-empty")?.removeAttribute("hidden");
    $("#task-result-metrics").replaceChildren();
    $("#task-result-structured").replaceChildren();
    $("#task-result-warnings").replaceChildren();
  });
  safelyUpdateTaskContextUi("更新 API 地址切换提示失败：", () => {
    $("#task-poll-label").textContent = "研究 API 地址已变化，旧任务不再自动轮询。";
    $("#task-create-feedback").hidden = false;
    $("#task-create-feedback").textContent = "研究 API 地址已从 " + previousBase + " 改为 " + nextBase +
      "。旧任务引用仍保留在最近研究 Run 列表；切回原地址后才能恢复，当前不会向新地址发送旧 task_id。";
  });
  safelyUpdateTaskContextUi("重绘阶段事件失败：", () => renderTaskEvents());
  safelyUpdateTaskContextUi("重绘任务流程摘要失败：", () => renderTaskFlowSummary());
  safelyUpdateTaskContextUi("重绘最近任务失败：", () => renderRecentTasks());
  safelyUpdateTaskContextUi("更新最近任务反馈失败：", () => setRecentTasksFeedback(
    "研究 API 地址已从 " + previousBase + " 改为 " + nextBase +
    "。旧任务引用仍保留并标注来源地址；切回原地址后可恢复。",
    "warning"
  ));
  // 地址切换已清空活动任务/Run；自选股卡片失败不阻断其他连接配置的失效处理。
  if (state.view === "watchlist") {
    safelyUpdateTaskContextUi("重绘自选股卡片失败：", () => watchlistRender.renderWatchlist());
  }
}
function reportSettingsApplyFailures(failures) {
  if (!failures.length) return;
  const message = "配置已保存，但部分界面/缓存刷新步骤失败：" + failures.join("；") +
    "。请重新打开设置检查，并重新载入页面复核。";
  try {
    const output = $("#settings-connection-check");
    if (output) {
      output.textContent = message;
      output.className = "settings-inline-status is-warning";
    }
  } catch {}
  try {
    const feedback = $("#settings-feedback");
    if (feedback) feedback.textContent = message;
  } catch {}
  try {
    const label = $("#connection-label");
    if (label) label.title = message;
  } catch {}
}

function runSettingsApplyStep(label, operation, failures) {
  try {
    const result = operation();
    if (result && typeof result.then === "function") {
      return result.catch((error) => {
        let message = "未知异常";
        try {
          message = errorMessage(error);
        } catch {}
        failures.push(label + message);
        reportSettingsApplyFailures(failures);
      });
    }
    return result;
  } catch (error) {
    let message = "未知异常";
    try {
      message = errorMessage(error);
    } catch {}
    failures.push(label + message);
    reportSettingsApplyFailures(failures);
    return undefined;
  }
}

function applySettings(nextSettings, { persistPreviousActiveTask = true } = {}) {
  const previousSettings = state.settings;
  const analysisBaseChanged = previousSettings.analysisBase !== nextSettings.analysisBase;
  const marketConnectionChanged = previousSettings.marketBase !== nextSettings.marketBase;
  const failures = [];

  // 保存上一任务的引用属于辅助操作；存储异常不能阻止已持久化的新连接配置生效。
  if (analysisBaseChanged && state.taskId && persistPreviousActiveTask) {
    if (!state.runBase) state.runBase = previousSettings.analysisBase;
    runSettingsApplyStep("保存旧任务引用失败：", () => persistTaskReference(), failures);
  }

  state.settings = nextSettings;

  if (analysisBaseChanged) {
    runSettingsApplyStep("清理旧分析任务失败：", () =>
      invalidateActiveTaskForAnalysisBaseChange(previousSettings.analysisBase, nextSettings.analysisBase), failures);
  }

  if (marketConnectionChanged) {
    runSettingsApplyStep("失效数据源能力读取失败：", () => invalidateSourceRefresh(), failures);
    runSettingsApplyStep("失效自选股批量行情失败：", () => watchlistRender.invalidateWatchlistQuotes(), failures);
    runSettingsApplyStep("失效市场总览请求失败：", () => marketOverview.invalidateConnection(), failures);
    runSettingsApplyStep("失效市场活动请求失败：", () => marketActivity.invalidateConnection(), failures);
    runSettingsApplyStep("失效全市场分页行情失败：", () => marketStocks.invalidate(), failures);
    runSettingsApplyStep("清理旧行情结果失败：", () => cancelQuoteQuery({
      clearResults: true,
      symbol: $("#symbol-input").value.trim(),
      message: "行情连接配置已变更，旧快照已清除，请重新加载。"
    }), failures);
    runSettingsApplyStep("取消股票搜索请求失败：", () => cancelStockSearchRequest(), failures);
    state.stockSearchResults = [];
    runSettingsApplyStep("清理股票搜索结果失败：", () => $("#stock-search-results").replaceChildren(), failures);
    runSettingsApplyStep("关闭股票搜索面板失败：", () => hideStockSearch(), failures);
    runSettingsApplyStep("失效个股研究请求失败：", () =>
      stockResearch.invalidate("行情连接配置已变更，旧研究请求已作废，请重新加载对应资料。"), failures);
    runSettingsApplyStep("刷新研究列表行情失败：", () => watchlistRender.renderResearchStockList(), failures);
  }

  if (analysisBaseChanged || marketConnectionChanged) {
    // 先让在途连接检查失效并取消底层请求，再分别恢复按钮、结果提示和数据中心状态。
    savedConnectionCheckGeneration += 1;
    try { savedConnectionCheckController?.abort(); } catch {}
    savedConnectionCheckController = null;
    draftConnectionCheckGeneration += 1;
    try { draftConnectionCheckController?.abort(); } catch {}
    draftConnectionCheckController = null;
    runSettingsApplyStep("恢复连接检查按钮失败：", () => {
      const button = $("#settings-check-connection");
      button.disabled = false;
      button.removeAttribute("aria-busy");
      button.textContent = "检查连接";
    }, failures);
    runSettingsApplyStep("恢复草稿连接检查按钮失败：", () =>
      releaseSettingsCheckButtonSafely($("#settings-check-draft-connection"), "检查未保存配置"), failures);
    runSettingsApplyStep("更新连接检查提示失败：", () => {
      const output = $("#settings-connection-check");
      output.textContent = "连接配置已变化，请重新检查当前已保存的配置。";
      output.className = "settings-inline-status is-warning";
    }, failures);
    runSettingsApplyStep("失效数据中心检查结果失败：", () =>
      dataCenter.invalidate("连接配置已变更，旧的数据中心检查结果已作废。请使用新配置重新检查服务与 Provider 能力。"), failures);
  }

  initialConnectionDraft = null;
  runSettingsApplyStep("重置连接配置表单失败：", () => {
    $("#market-base-input").value = state.settings.marketBase;
    $("#analysis-base-input").value = state.settings.analysisBase;
  }, failures);
}

function saveSettingsFromForm() {
  const form = $("#settings-form");
  if (!form.reportValidity()) return;
  if (!connectionDraftIsDirty()) {
    $("#settings-feedback").textContent = "没有待保存的更改。";
    return;
  }
  try {
    const merged = mergeConnectionDraft(readConnectionDraft(), state.settings);
    const next = saveSettings(merged);
    applySettings(next);
  } catch (error) {
    $("#settings-feedback").textContent = error.message;
  }
}


function discardConnectionDraft() {
  $("#market-base-input").value = state.settings.marketBase;
  $("#analysis-base-input").value = state.settings.analysisBase;
  initialConnectionDraft = readConnectionDraft();
  syncConnectionDraftState();
  $("#settings-draft-connection-check").textContent = "尚未检查未保存配置。";
  $("#settings-draft-connection-check").className = "settings-inline-status";
  $("#settings-feedback").textContent = "已放弃未保存的连接配置更改。";
}

function clearLocalSettings() {
  if (!window.confirm("确定清除当前浏览器保存的旧连接配置？不会修改服务器配置。")) return;
  try {
    const next = clearSettings();
    applySettings(next);
  } catch (error) {
    $("#settings-feedback").textContent = "清除本地设置失败：" + error.message;
  }
}

function handleLocalStorageChange(event) {
  try {
    if (event.storageArea && event.storageArea !== window.localStorage) return;
  } catch {
    return;
  }

  const cleared = event.key === null;

  // 告警草稿与通知偏好由各自模块处理同步和编辑冲突；不在此处复制存储逻辑。
  localAlertDrafts?.handleStorageChange(event);
  notificationPreferences?.handleStorageChange(event);

  // 筛选方案的跨标签页同步与冲突提示由选股模块处理。
  screeningView.handleStorageChange(event);

  if (cleared || event.key === THEME_STORAGE_KEY) {
    const theme = readTheme();
    applyTheme(theme);
    syncThemeControl(theme);
    syncSettingsThemeButtons(theme);
    if (!cleared) $("#settings-feedback").textContent = "主题偏好已从其他标签页同步。";
  }

  if (cleared || event.key === WATCHLIST_KEY) {
    try {
      watchlistRender.renderWatchlist();
      if (state.view === "research") renderResearchOverview();
    } catch (error) {
      setWatchlistFeedback("已同步其他标签页的自选股变更，但页面刷新失败：" + (error?.message || "未知异常"), "error");
    }
  }

  if (cleared || event.key === PREFERENCES_KEY) {
    const preferenceState = readPreferencesState();
    if (!preferenceState.readable || !preferenceState.valid) {
      $("#local-preferences-feedback").textContent = "其他标签页写入的本地偏好不可读取或格式异常；当前页面偏好未改变，原始数据未覆盖。";
      return;
    }
    const preferences = preferenceState.value;
    try {
      syncWatchlistPreferenceControls(preferences);
      watchlistRender.renderWatchlist();
      if (state.quote) renderQuote(state.quote);
      if (state.view === "research") renderResearchOverview();
      $("#local-preferences-feedback").textContent = "本地展示与查询偏好已从其他标签页同步。";
    } catch (error) {
      $("#local-preferences-feedback").textContent = "已读取其他标签页的偏好，但页面刷新失败：" + (error?.message || "未知异常");
    }
  }

  if (cleared || event.key === RESEARCH_NOTES_KEY) {
    try {
      researchNotes?.render?.();
    } catch (error) {
      const feedback = $("#research-note-feedback");
      if (feedback) {
        feedback.textContent = "已收到其他标签页的研究笔记变更，但列表刷新失败：" + (error?.message || "未知异常");
        feedback.dataset.state = "error";
      }
    }
  }

  if (cleared || event.key === RESEARCH_REPORTS_KEY) {
    try {
      researchReports?.render?.();
    } catch (error) {
      const feedback = $("#research-report-feedback");
      if (feedback) {
        feedback.textContent = "已收到其他标签页的报告归档变更，但列表刷新失败：" + (error?.message || "未知异常");
        feedback.dataset.state = "error";
      }
    }
  }

  if (cleared || event.key === SETTINGS_KEY) {
    if (!cleared && event.newValue !== null) {
      try {
        const externalSettings = JSON.parse(event.newValue);
        if (!externalSettings || typeof externalSettings !== "object" || Array.isArray(externalSettings)) {
          throw new Error("连接配置必须是对象。");
        }
      } catch (error) {
        $("#settings-feedback").textContent = "其他标签页写入的连接配置格式无效，当前配置未改变：" + (error?.message || "无法解析配置。");
        return;
      }
    }

    let draft;
    let preserveDraft = false;
    try {
      draft = readConnectionDraft();
      preserveDraft = connectionDraftIsDirty();
    } catch {
      // 设置表单尚不可用时仍同步固定的 Root Server API 入口。
    }

    const nextSettings = loadSettings();
    const changed = nextSettings.marketBase !== state.settings.marketBase ||
      nextSettings.analysisBase !== state.settings.analysisBase ||
      false;
    if (!changed) return;

    try {
      applySettings(nextSettings);
      if (preserveDraft && draft) {
        $("#market-base-input").value = draft.marketBase;
        $("#analysis-base-input").value = draft.analysisBase;
        syncConnectionDraftState();
        $("#settings-feedback").textContent = "已同步其他标签页保存的连接配置；当前未保存草稿已保留，请核对后再保存。";
      } else {
        $("#settings-feedback").textContent = "已同步其他标签页保存的连接配置。";
      }
    } catch (error) {
      $("#settings-feedback").textContent = "其他标签页的连接配置已变更，但当前页面应用失败：" + (error?.message || "未知异常");
    }
  }
}


function setBrowserDataFeedback(message, kind = "info") {
  const output = $("#browser-data-feedback");
  if (!output) return;
  output.textContent = message;
  output.className = "settings-inline-status" + (kind === "error" ? " is-error" : kind === "success" ? " is-success" : "");
}

function buildBrowserDataPayload() {
  // 仅导出明确允许的浏览器偏好与引用；不导出认证凭据、行情缓存或完整报告。
  return {
    format: BROWSER_DATA_FORMAT,
    version: BROWSER_DATA_VERSION,
    exported_at: new Date().toISOString(),
    data: {
      theme: readTheme(),
      preferences: readPreferences(),
      connection: { marketBase: state.settings.marketBase, analysisBase: state.settings.analysisBase },
      watchlist: (() => {
        const watchlistState = watchlistRender.safeReadWatchlistState();
        if (!watchlistState.storageReadable) throw new Error("无法读取浏览器自选股存储，导出已取消。");
        if (!watchlistState.storageValid) throw new Error("本地自选数据格式异常，导出已取消以避免导出为空列表覆盖备份。");
        return watchlistState.items;
      })(),
      recent_tasks: (() => {
        const recentTasksState = safeReadRecentTasksState();
        if (!recentTasksState.storageReadable) throw new Error("无法读取浏览器最近任务存储，导出已取消。");
        if (!recentTasksState.storageValid) throw new Error("本地最近任务数据格式异常，导出已取消以避免遗漏历史记录。");
        return recentTasksState.items;
      })(),
      watchlist_groups: (() => {
        const groupState = readWatchlistGroups(safeWatchlistGroupStorage());
        if (!groupState.readable) throw new Error("无法读取浏览器自选股分组存储，导出已取消。");
        if (!groupState.valid) throw new Error("本地自选股分组数据格式异常，导出已取消以避免遗漏分组归属。");
        return { groups: groupState.groups, assignments: groupState.assignments };
      })()
    }
  };
}

function downloadBrowserData() {
  try {
    const payload = buildBrowserDataPayload();
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "stock-provider-webui-local-data-" + new Date().toISOString().slice(0, 10) + ".json";
    link.hidden = true;
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
    setBrowserDataFeedback("本地工作区数据已导出，包含自选股分组与证券归属。文件不包含认证凭据、行情快照或完整分析报告；任务引用可能包含标的与任务 ID。", "success");
  } catch (error) {
    setBrowserDataFeedback("导出失败：" + (error?.message || "浏览器无法读取本地数据。"), "error");
  }
}


function syncWatchlistGroupControls() {
  const select = $("#watchlist-group-filter");
  if (!select) return;
  const previous = select.value || "all", result = readWatchlistGroups(safeWatchlistGroupStorage());
  select.replaceChildren();
  const all = document.createElement("option"); all.value = "all"; all.textContent = "全部分组"; select.append(all);
  result.groups.forEach((group) => { const option = document.createElement("option"); option.value = group; option.textContent = group; select.append(option); });
  const bulkGroup = $("#watchlist-bulk-group");
  if (bulkGroup) { const selected = bulkGroup.value; bulkGroup.replaceChildren(); result.groups.forEach((group) => { const option = document.createElement("option"); option.value = group; option.textContent = group; bulkGroup.append(option); }); bulkGroup.value = result.groups.includes(selected) ? selected : DEFAULT_WATCHLIST_GROUP; bulkGroup.disabled = !result.valid; }
  select.value = result.groups.includes(previous) ? previous : "all";
  $("#watchlist-group-remove").disabled = select.value === "all" || select.value === DEFAULT_WATCHLIST_GROUP;
  setText("#watchlist-overview-groups", result.groups.length + " 个");
  const chips = $("#watchlist-group-chips");
  if (chips) {
    const items = watchlistRender.safeReadWatchlistState().items;
    const groupOf = (record) => result.assignments[comparableMarketSymbol(record.symbol)]
      || result.assignments[record.symbol] || DEFAULT_WATCHLIST_GROUP;
    chips.replaceChildren();
    ["all", ...result.groups].forEach((group) => {
      const chip = document.createElement("button");
      chip.type = "button";
      chip.className = "watchlist-v4-group-chip";
      chip.dataset.watchlistGroupChip = group;
      chip.setAttribute("aria-pressed", String(select.value === group));
      const label = document.createElement("span");
      label.textContent = group === "all" ? "全部自选" : group;
      const count = document.createElement("b");
      count.textContent = String(group === "all"
        ? items.length
        : items.filter((record) => groupOf(record) === group).length);
      chip.append(label, count);
      chip.addEventListener("click", () => {
        select.value = group;
        syncWatchlistGroupControls();
        watchlistRender.renderWatchlist();
      });
      chips.append(chip);
    });
  }
  if (!result.valid) setWatchlistFeedback("自选分组存储不可用或格式异常；分组修改已暂停。", "error");
}

function updateWatchlistGroupChipCounts() {
  const chips = $("#watchlist-group-chips");
  if (!chips) return;
  const result = readWatchlistGroups(safeWatchlistGroupStorage());
  const items = watchlistRender.safeReadWatchlistState().items;
  const groupOf = (record) => result.assignments[comparableMarketSymbol(record.symbol)]
    || result.assignments[record.symbol] || DEFAULT_WATCHLIST_GROUP;
  chips.querySelectorAll("[data-watchlist-group-chip]").forEach((chip) => {
    const group = chip.dataset.watchlistGroupChip;
    const count = group === "all" ? items.length : items.filter((record) => groupOf(record) === group).length;
    const value = chip.querySelector("b");
    if (value) value.textContent = String(count);
  });
}

function syncWatchlistPreferenceControls(preferences = readPreferences()) {
  syncPreferencesControls(document, preferences);
}

function persistLocalPreferences() {
  try {
    const preferences = savePreferences({
      ...readPreferences(),
      watchlistSort: $("#watchlist-sort")?.value || $("#settings-watchlist-sort")?.value,
      watchlistSortDirection: $("#settings-watchlist-direction")?.value || readPreferences().watchlistSortDirection,
      watchlistDisplayFields: [...document.querySelectorAll("[data-watchlist-display-field]:checked")].map((input) => input.value),
      watchlistDisplayOrder: [...document.querySelectorAll("[data-watchlist-field-order]")].map((item) => item.dataset.watchlistFieldOrder),
      marketColorScheme: $("#settings-market-color-scheme")?.value || readPreferences().marketColorScheme,
      priceDigits: Number($("#settings-price-digits")?.value || readPreferences().priceDigits),
      percentDigits: Number($("#settings-percent-digits")?.value || readPreferences().percentDigits),
      amountDisplayUnit: $("#settings-amount-unit")?.value || readPreferences().amountDisplayUnit,
      dailyBarLimit: Number($("#settings-default-bar-limit")?.value || readPreferences().dailyBarLimit),
      dailyAdjustment: $("#settings-default-adjustment")?.value || readPreferences().dailyAdjustment
    });
    syncWatchlistPreferenceControls(preferences);
    $("#local-preferences-feedback").textContent = "本地展示与查询偏好已保存到当前浏览器。";
    return preferences;
  } catch (error) {
    const persistedState = readPreferencesState();
    const persistedPreferences = persistedState.valid ? persistedState.value : { ...DEFAULT_PREFERENCES };
    try {
      syncWatchlistPreferenceControls(persistedPreferences);
    } catch {
      // 存储失败时优先保留错误反馈；控件同步异常不能覆盖原始存储错误。
    }
    const prefix = persistedState.readable && !persistedState.valid
      ? "本地偏好格式异常，原始数据已保留；请明确执行“恢复默认值”后再修改。"
      : "偏好保存失败，控件已恢复为当前可读取的已保存值：";
    $("#local-preferences-feedback").textContent = prefix + (error?.message || "浏览器存储不可用。");
    return persistedPreferences;
  }
}

function validateBrowserDataPayload(payload) {
  if (!payload || payload.format !== BROWSER_DATA_FORMAT || ![1, 2, BROWSER_DATA_VERSION].includes(payload.version)) {
    throw new Error("文件格式或版本不受支持。请使用本 WebUI 导出的 JSON 文件。");
  }
  const data = payload.data;
  if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("缺少有效的 data 配置对象。");
  if (!["dark", "light"].includes(data.theme)) throw new Error("主题字段无效。");
  const preferences = payload.version === 1 ? { ...DEFAULT_PREFERENCES } : normalizeImportedPreferences(data.preferences);
  if (!data.connection || typeof data.connection !== "object") throw new Error("缺少连接路径配置。");
  // 仅接受同源绝对路径，避免将导入文件变成任意外部请求目标。
  const marketBase = normalizeBasePath(data.connection.marketBase, "/");
  const analysisBase = normalizeBasePath(data.connection.analysisBase, "/");

  if (!Array.isArray(data.watchlist) || data.watchlist.length > MAX_WATCHLIST_ITEMS) {
    throw new Error("自选股必须是数组，且不能超过 " + MAX_WATCHLIST_ITEMS + " 条。");
  }
  const seenSymbols = new Set();
  const symbolPattern = /^\d{6}(?:\.(?:SH|SZ|BJ))?$/;
  const watchlist = data.watchlist.map((record) => {
    if (!record || typeof record !== "object" || typeof record.symbol !== "string") throw new Error("自选股条目格式无效。");
    const symbol = record.symbol.trim().toUpperCase();
    if (!symbolPattern.test(symbol)) throw new Error("自选股代码格式无效：" + symbol);
    const symbolIdentity = comparableMarketSymbol(symbol);
    if (seenSymbols.has(symbolIdentity)) throw new Error("自选股文件包含重复证券：" + symbol + "（纯代码与交易所后缀代码按同一标的处理）");
    seenSymbols.add(symbolIdentity);
    const name = String(record.name ?? "").replace(/[\u0000-\u001f\u007f]/g, "").trim().slice(0, 32).trim() || symbol;
    return { symbol, name, updated_at: typeof record.updated_at === "string" ? record.updated_at.slice(0, 80) : "" };
  });

  if (!Array.isArray(data.recent_tasks) || data.recent_tasks.length > MAX_RECENT_TASKS) {
    throw new Error("最近任务引用必须是数组，且不能超过 " + MAX_RECENT_TASKS + " 条。");
  }
  const seenTasks = new Set();
  const recentTasks = data.recent_tasks.map((record) => {
    if (!record || typeof record !== "object" || typeof record.task_id !== "string" || !record.task_id.trim()) {
      throw new Error("最近任务引用缺少有效 task_id。");
    }
    const taskId = record.task_id.replace(/[\u0000-\u001f\u007f]/g, "").trim().slice(0, 200);
    if (!taskId) throw new Error("最近任务引用中的 task_id 无效。");
    if (record.symbols !== undefined && !Array.isArray(record.symbols)) throw new Error("任务标的必须是数组。");
    const rawSymbols = Array.isArray(record.symbols) ? record.symbols : [];
    if (rawSymbols.length > 100 || rawSymbols.some((item) => typeof item !== "string" || !item.trim())) {
      throw new Error("任务标的数量或格式无效。");
    }
    const recordBaseRef = typeof record.baseRef === "string" && record.baseRef.trim()
      ? normalizeBasePath(record.baseRef, "/")
      : "";
    // 同一 task_id 可能由不同分析服务分别生成，身份由 task_id + baseRef 共同决定。
    const taskIdentity = JSON.stringify([taskId, recordBaseRef]);
    if (seenTasks.has(taskIdentity)) throw new Error("最近任务引用包含重复的任务 ID 与服务地址：" + taskId);
    seenTasks.add(taskIdentity);
    const safeString = (value, max = 200) => typeof value === "string"
      ? value.replace(/[\u0000-\u001f\u007f]/g, "").slice(0, max)
      : "";
    return {
      task_id: taskId,
      run_id: safeString(record.run_id, 200),
      created_at: safeString(record.created_at, 80),
      symbols: rawSymbols.map((item) => item.trim().slice(0, 40)),
      task_type: safeString(record.task_type, 100) || "post_market_scan",
      status: safeString(record.status, 80),
      baseRef: recordBaseRef,
      updated_at: safeString(record.updated_at, 80)
    };
  });
  const watchlistGroups = normalizeWatchlistGroups(data.watchlist_groups);
  return { theme: data.theme, preferences, marketBase, analysisBase, watchlist, recentTasks, watchlistGroups };
}

async function importBrowserDataFile(file) {
  if (!file) return;
  if (file.size > 1024 * 1024) { setBrowserDataFeedback("导入失败：文件超过 1 MiB 上限。", "error"); return; }
  let imported;
  try { imported = validateBrowserDataPayload(JSON.parse(await file.text())); }
  catch (error) { setBrowserDataFeedback("导入失败：" + (error?.message || "文件不是有效的工作区 JSON。"), "error"); return; }
  const currentWatchlist = watchlistRender.safeReadWatchlistState();
  const currentRecentTasks = safeReadRecentTasksState();
  const currentWatchlistGroups = readWatchlistGroups(safeWatchlistGroupStorage());
  // 预览与确认之间可能有其他标签页修改本地数据；合并前必须确认参与合并的快照未变化。
  let previewStorageSnapshot;
  try {
    previewStorageSnapshot = new Map([
      [WATCHLIST_KEY, localStorage.getItem(WATCHLIST_KEY)],
      [WATCHLIST_GROUPS_KEY, localStorage.getItem(WATCHLIST_GROUPS_KEY)],
      [RECENT_TASKS_KEY, localStorage.getItem(RECENT_TASKS_KEY)]
    ]);
  } catch (error) {
    setBrowserDataFeedback("导入预览失败：无法读取当前浏览器数据快照。" + (error?.message || ""), "error");
    return;
  }
  const currentWatchlistItems = currentWatchlist.storageReadable && currentWatchlist.storageValid ? currentWatchlist.items : [];
  const currentRecentTaskItems = currentRecentTasks.storageReadable && currentRecentTasks.storageValid ? currentRecentTasks.items : [];
  const watchlistIdentity = (record) => comparableMarketSymbol(record.symbol);
  const existingSymbols = new Set(currentWatchlistItems.map(watchlistIdentity));
  const existingTaskIdentities = new Set(currentRecentTaskItems.map(recentTaskIdentity));
  const watchlistConflicts = imported.watchlist.filter((record) => existingSymbols.has(watchlistIdentity(record))).length;
  const taskConflicts = imported.recentTasks.filter((record) => existingTaskIdentities.has(recentTaskIdentity(record))).length;
  $("#browser-data-import-summary").textContent = "文件包含自选股 " + imported.watchlist.length + " 条（冲突 " + watchlistConflicts + " 条），最近任务 " + imported.recentTasks.length + " 条（冲突 " + taskConflicts + " 条）。";
  $("#browser-data-import-settings").textContent = "主题和本地偏好将采用文件中的设置；服务 API 入口固定为 Root Server 的同源 /api。";
  $("#browser-data-import-current").textContent = "当前浏览器：" + (currentWatchlist.storageReadable && currentWatchlist.storageValid ? currentWatchlistItems.length : "不可读取") + " 条自选股，" + (currentRecentTasks.storageReadable && currentRecentTasks.storageValid ? currentRecentTaskItems.length : "不可读取") + " 条最近任务。";
  const mergeDisabled = !currentWatchlist.storageReadable || !currentWatchlist.storageValid ||
    !currentRecentTasks.storageReadable || !currentRecentTasks.storageValid ||
    !currentWatchlistGroups.readable || !currentWatchlistGroups.valid;
  $("#browser-data-import-merge").disabled = mergeDisabled;
  $("#browser-data-import-merge-hint").textContent = mergeDisabled ? "当前自选股、分组或最近任务存储不可读取/格式异常，禁止合并以避免覆盖未知数据。" : "按股票代码和任务 ID 去重，导入文件中的同标识记录覆盖当前记录。";
  pendingBrowserImport = { imported, currentWatchlist, currentRecentTasks, currentWatchlistGroups, previewStorageSnapshot };
  if (!$("#browser-data-import-dialog").open) $("#browser-data-import-dialog").showModal();
}

async function applyBrowserDataImport(imported, currentWatchlist, currentRecentTasks, currentWatchlistGroups, strategy, previewStorageSnapshot) {
  if (strategy === "merge") {
    try {
      for (const [key, expectedValue] of previewStorageSnapshot || []) {
        if (localStorage.getItem(key) !== expectedValue) {
          setBrowserDataFeedback("合并已取消：预览后本地自选股、分组或任务引用发生变化，请重新选择文件并预览后再合并。当前数据未被修改。", "error");
          return;
        }
      }
    } catch (error) {
      setBrowserDataFeedback("合并已取消：无法重新确认本地数据快照。" + (error?.message || ""), "error");
      return;
    }
  }
  const currentWatchlistItems = currentWatchlist.storageReadable && currentWatchlist.storageValid ? currentWatchlist.items : [];
  const currentRecentTaskItems = currentRecentTasks.storageReadable && currentRecentTasks.storageValid ? currentRecentTasks.items : [];
  const watchlistIdentity = (record) => comparableMarketSymbol(record.symbol);
  if (strategy === "merge") {
    if (!currentWatchlist.storageReadable || !currentWatchlist.storageValid
      || !currentRecentTasks.storageReadable || !currentRecentTasks.storageValid
      || !currentWatchlistGroups.readable || !currentWatchlistGroups.valid) {
      setBrowserDataFeedback("合并失败：当前自选股、分组或最近任务存储不可读取/格式异常。为避免覆盖未知数据，请先检查本地存储。", "error");
      return;
    }
    const mergedWatchlist = new Map(currentWatchlistItems.map((record) => [watchlistIdentity(record), record]));
    imported.watchlist.forEach((record) => mergedWatchlist.set(watchlistIdentity(record), record));
    const mergedRecentTasks = mergeRecentTaskReferences(currentRecentTaskItems, imported.recentTasks);
    if (mergedWatchlist.size > MAX_WATCHLIST_ITEMS || mergedRecentTasks.size > MAX_RECENT_TASKS) {
      setBrowserDataFeedback("合并失败：合并后自选股 " + mergedWatchlist.size + " 条、最近任务 " + mergedRecentTasks.size + " 条，超过本地上限（" + MAX_WATCHLIST_ITEMS + " / " + MAX_RECENT_TASKS + "）。未写入任何数据。", "error");
      return;
    }
    const mergedGroups = [...new Set([...currentWatchlistGroups.groups, ...imported.watchlistGroups.groups])];
    if (mergedGroups.length > 12) {
      setBrowserDataFeedback("合并失败：自选股分组数量超过 12 个上限。未写入任何数据。", "error");
      return;
    }
    imported.watchlistGroups = {
      groups: mergedGroups,
      assignments: { ...currentWatchlistGroups.assignments, ...imported.watchlistGroups.assignments }
    };
    imported.watchlist = [...mergedWatchlist.values()];
    imported.recentTasks = mergedRecentTasks;
  }

  const storageKeys = [SETTINGS_KEY, THEME_STORAGE_KEY, PREFERENCES_KEY, WATCHLIST_KEY, WATCHLIST_GROUPS_KEY, RECENT_TASKS_KEY, RUN_REFERENCE_KEY];
  const previous = new Map();
  try {
    storageKeys.forEach((key) => previous.set(key, localStorage.getItem(key)));
  } catch (error) {
    setBrowserDataFeedback("导入失败：无法读取当前浏览器配置，尚未执行写入。" + (error?.message || ""), "error");
    return;
  }
  // 导入完成后允许当前任务继续在页面中跟踪，但禁止它把引用重新写回被替换的本地历史。
  let nextSettings;
  try {
    nextSettings = saveSettings({
      marketBase: imported.marketBase,
      analysisBase: imported.analysisBase,
    });
    localStorage.setItem(THEME_STORAGE_KEY, imported.theme);
    localStorage.setItem(PREFERENCES_KEY, JSON.stringify(imported.preferences));
    localStorage.setItem(WATCHLIST_KEY, JSON.stringify(imported.watchlist));
    localStorage.setItem(WATCHLIST_GROUPS_KEY, JSON.stringify(imported.watchlistGroups));
    localStorage.setItem(RECENT_TASKS_KEY, JSON.stringify(imported.recentTasks));
    localStorage.removeItem(RUN_REFERENCE_KEY);

    // 浏览器存储适配层可能静默忽略写入；应用内存状态切换前必须逐项回读确认。
    const persistedSettings = localStorage.getItem(SETTINGS_KEY);
    if (persistedSettings === null) {
      throw new Error("Root Server API 配置未能确认持久化。");
    }
    const expectedStorage = new Map([
      [SETTINGS_KEY, persistedSettings],
      [THEME_STORAGE_KEY, imported.theme],
      [PREFERENCES_KEY, JSON.stringify(imported.preferences)],
      [WATCHLIST_KEY, JSON.stringify(imported.watchlist)],
      [WATCHLIST_GROUPS_KEY, JSON.stringify(imported.watchlistGroups)],
      [RECENT_TASKS_KEY, JSON.stringify(imported.recentTasks)],
      [RUN_REFERENCE_KEY, null]
    ]);
    for (const [key, expectedValue] of expectedStorage) {
      if (localStorage.getItem(key) !== expectedValue) {
        throw new Error("浏览器存储未能确认写入：" + key);
      }
    }
  } catch (error) {
    const rollbackFailures = [];
    storageKeys.forEach((key) => {
      try {
        const value = previous.get(key);
        if (value === null || value === undefined) localStorage.removeItem(key);
        else localStorage.setItem(key, value);
        if (localStorage.getItem(key) !== (value ?? null)) {
          rollbackFailures.push(key);
        }
      } catch {
        rollbackFailures.push(key);
      }
    });
    const rollbackMessage = rollbackFailures.length
      ? "；且无法确认以下数据已恢复：" + [...new Set(rollbackFailures)].join("、") + "。请重新载入页面并检查本地数据。"
      : "；已回读确认导入前的本地存储已恢复。";
    setBrowserDataFeedback("导入失败" + rollbackMessage + " 原因：" + (error?.message || "本地存储不可用。"), "error");
    return;
  }

  // 存储事务已提交。界面刷新异常不能再回滚持久化数据，以免内存与已导入数据进一步分叉。
  try {
    applySettings(nextSettings, { persistPreviousActiveTask: false });
    // 导入后保留页面中的旧任务跟踪，但不把旧活动引用重新写回刚替换的本地入口。
    state.activeTaskReferencePersistenceDisabled = true;
    state.taskContextGeneration += 1;
    applyTheme(imported.theme);
    syncThemeControl(imported.theme);
    syncSettingsThemeButtons(imported.theme);
    syncWatchlistPreferenceControls(imported.preferences);
    syncWatchlistGroupControls();
    watchlistRender.renderWatchlist();
    if (state.quote) renderQuote(state.quote);
    if (state.view === "research") renderResearchOverview();
    renderRecentTasks();
    setBrowserDataFeedback("导入完成：主题、本地偏好、自选股、分组归属与本地任务引用已更新。服务 API 入口固定为 Root Server。", "success");
  } catch (error) {
    setBrowserDataFeedback(
      "本地数据已导入，但页面状态刷新未完成；请重新载入页面。原因：" + (error?.message || "界面更新异常。"),
      "error"
    );
  }

}

syncThemeControl(readTheme());
syncSettingsThemeButtons(readTheme());
syncWatchlistPreferenceControls();
window.addEventListener("storage", handleLocalStorageChange);
$("#theme-toggle").addEventListener("click", () => {
  const nextTheme = readTheme() === "dark" ? "light" : "dark";
  const result = persistTheme(nextTheme);
  applyTheme(result.theme);
  syncThemeControl(result.theme, !result.persisted);
  syncSettingsThemeButtons(result.theme);
});
$("#mobile-menu-toggle").addEventListener("click", () => {
  setMobileNavigationOpen(!$(".sidebar").classList.contains("is-open"));
});
$("#mobile-nav-overlay").addEventListener("click", () => setMobileNavigationOpen(false, { restoreFocus: true }));
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") {
    const openDialog = document.querySelector("dialog[open]");
    if (openDialog) {
      // 其他模态对话框由浏览器自身处理 Escape。
      return;
    }
    setMobileNavigationOpen(false, { restoreFocus: true });
    return;
  }
  if (event.key !== "Tab") return;

  // 模态对话框必须先处理焦点循环，不能让焦点落到遮罩后的页面。
  const dialog = document.querySelector("dialog[open]");
  if (dialog) {
    const focusable = [...dialog.querySelectorAll(
      'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
    )].filter((element) => !element.hidden &&
      element.getAttribute("aria-hidden") !== "true" &&
      element.getClientRects().length > 0);
    if (!focusable.length) {
      event.preventDefault();
      return;
    }
    const firstFocusable = focusable[0];
    const lastFocusable = focusable[focusable.length - 1];
    if (event.shiftKey && (document.activeElement === firstFocusable || !dialog.contains(document.activeElement))) {
      event.preventDefault();
      lastFocusable.focus();
    } else if (!event.shiftKey && (document.activeElement === lastFocusable || !dialog.contains(document.activeElement))) {
      event.preventDefault();
      firstFocusable.focus();
    }
    return;
  }

  if (window.innerWidth > 700) return;
  const sidebar = $(".sidebar");
  if (!sidebar.classList.contains("is-open")) return;
  const focusable = [...sidebar.querySelectorAll(
    'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
  )].filter((element) => !element.hidden && element.getAttribute("aria-hidden") !== "true" && element.getClientRects().length > 0);
  if (!focusable.length) {
    event.preventDefault();
    return;
  }
  const firstFocusable = focusable[0];
  const lastFocusable = focusable[focusable.length - 1];
  if (event.shiftKey && (document.activeElement === firstFocusable || !sidebar.contains(document.activeElement))) {
    event.preventDefault();
    lastFocusable.focus();
  } else if (!event.shiftKey && (document.activeElement === lastFocusable || !sidebar.contains(document.activeElement))) {
    event.preventDefault();
    firstFocusable.focus();
  }
});
window.addEventListener("resize", () => {
  if (window.innerWidth > 700) setMobileNavigationOpen(false);
});
window.addEventListener("hashchange", () => {
  const route = parseRoute(window.location.hash);
  if (window.location.hash !== route.hash) {
    window.history.replaceState(null, "", window.location.pathname + window.location.search + route.hash);
  }
  if (route.kind === "stock") {
    setView("stock", { updateHash: false, symbol: route.symbol, sub: route.sub });
    return;
  }
  setView(route.tab, { updateHash: false, sub: route.sub });
});

$("#topbar-notifications").addEventListener("click", () => setView("notifications"));
$("#research-stock-list-body").addEventListener("click", (event) => {
  const button = event.target.closest("button[data-research-open-symbol]");
  if (!button) return;
  openResearchStock(button.dataset.researchOpenSymbol || "", button.dataset.researchOpenName || "");
});

$("#close-run-flow-dialog").addEventListener("click", () => $("#run-flow-dialog").close());
$("#run-flow-dialog").addEventListener("click", (event) => {
  if (event.target === event.currentTarget) event.currentTarget.close();
});
$("#research-open-chart").addEventListener("click", openResearchChartView);

// 股票详情：返回来源页，并承接研究 / 自选 / 问股三个业务入口。
function openStockBusinessAction(action) {
  if (!state.stockSymbol) {
    setNotice("尚未选择标的，无法执行该操作。", "warning");
    return;
  }
  if (action === "watchlist") {
    addWatchlistSymbol(state.stockSymbol, state.stockName || state.stockSymbol, localStorage);
    setView("watchlist");
    return;
  }
  if (action === "chat") {
    setView("chat");
    return;
  }
  // 研究与历史研究都落到研究中心的「研究任务」。
  setView("research", { sub: "run" });
}

$("#stock-back")?.addEventListener("click", () => {
  setView(state.stockReturnView || "stocks");
});
document.querySelectorAll("[data-stock-action]").forEach((button) => {
  button.addEventListener("click", () => openStockBusinessAction(button.dataset.stockAction));
});
$("#research-add-watchlist").addEventListener("click", () => {
  addCurrentSymbolToWatchlist(watchlistActionsCtx);
  const feedback = $("#watchlist-feedback");
  if (feedback?.textContent) setText("#research-overview-note", feedback.textContent);
});
$("#research-start-analysis").addEventListener("click", () => startAnalysisForSymbol($("#symbol-input").value));
$("#settings-check-connection").addEventListener("click", checkConnectionFromSettings);
$("#settings-check-draft-connection").addEventListener("click", checkDraftConnectionFromSettings);
$("#settings-view-data-sources").addEventListener("click", () => {
  setView("system", { sub: "data" });
});
$("#export-browser-data").addEventListener("click", downloadBrowserData);
$("#import-browser-data").addEventListener("click", () => $("#browser-data-file").click());
$("#browser-data-import-dialog").addEventListener("close", () => {
  if (pendingBrowserImport) { pendingBrowserImport = null; setBrowserDataFeedback("已取消导入，现有本地数据未更改。"); }
});
$("#browser-data-import-replace").addEventListener("click", async () => {
  if (!pendingBrowserImport) return;
  const pending = pendingBrowserImport; pendingBrowserImport = null; $("#browser-data-import-dialog").close();
  try { await applyBrowserDataImport(pending.imported, pending.currentWatchlist, pending.currentRecentTasks, pending.currentWatchlistGroups, "replace", pending.previewStorageSnapshot); }
  catch (error) { setBrowserDataFeedback("导入失败：" + (error?.message || "本地数据写入异常。"), "error"); }
});
$("#browser-data-import-merge").addEventListener("click", async () => {
  if (!pendingBrowserImport) return;
  const pending = pendingBrowserImport; pendingBrowserImport = null; $("#browser-data-import-dialog").close();
  try { await applyBrowserDataImport(pending.imported, pending.currentWatchlist, pending.currentRecentTasks, pending.currentWatchlistGroups, "merge", pending.previewStorageSnapshot); }
  catch (error) { setBrowserDataFeedback("合并失败：" + (error?.message || "本地数据写入异常。"), "error"); }
});
document.querySelectorAll("[data-watchlist-field-order-move]").forEach((button) => {
  button.addEventListener("click", () => {
    const item = button.closest("[data-watchlist-field-order]");
    const list = $("#watchlist-field-order-list");
    const sibling = button.dataset.watchlistFieldOrderMove === "up" ? item.previousElementSibling : item.nextElementSibling;
    if (!item || !sibling) return;
    if (button.dataset.watchlistFieldOrderMove === "up") list.insertBefore(item, sibling); else list.insertBefore(sibling, item);
    const preferences = persistLocalPreferences(); syncWatchlistPreferenceControls(preferences); watchlistRender.renderWatchlist();
  });
});
$("#browser-data-file").addEventListener("change", async (event) => {
  const input = event.currentTarget;
  try {
    await importBrowserDataFile(input.files?.[0]);
  } catch (error) {
    setBrowserDataFeedback("导入失败：" + (error?.message || "无法读取文件。"), "error");
  } finally {
    input.value = "";
  }
});
setupSectionNavigation({ document, window, IntersectionObserver: window.IntersectionObserver, linkSelector: "[data-settings-target]", dataKey: "settingsTarget" });
setupSettingsNavigation(document);
setupSectionNavigation({ document, window, IntersectionObserver: window.IntersectionObserver, linkSelector: "[data-research-detail-target]", dataKey: "researchDetailTarget" });
document.querySelectorAll("[data-theme-value]").forEach((button) => {
  button.addEventListener("click", () => {
    const result = persistTheme(button.dataset.themeValue);
    applyTheme(result.theme);
    syncThemeControl(result.theme, !result.persisted);
    syncSettingsThemeButtons(result.theme);
    $("#settings-feedback").textContent = result.persisted
      ? "主题偏好已保存。"
      : "主题已在当前页面切换，但未能确认保存；重新载入后可能恢复旧主题。";
  });
});
document.querySelectorAll(".nav-link").forEach((button) => {
  button.addEventListener("click", () => {
    setView(button.dataset.view);
    // 移动端选择页面入口后关闭导航抽屉。
    setMobileNavigationOpen(false, { restoreFocus: true });
  });
});
document.querySelectorAll("[data-open-view]").forEach((button) => {
  button.addEventListener("click", () => {
    setView(button.dataset.openView);
    setMobileNavigationOpen(false);
  });
});
document.querySelectorAll("[data-task-event-filter]").forEach((button) => {
  button.addEventListener("click", () => {
    state.taskEventFilter = button.dataset.taskEventFilter || "all";
    renderTaskEvents();
  });
});
$("#task-events").addEventListener("click", (event) => {
  const row = event.target.closest("button[data-task-event-sequence]");
  if (!row) return;
  state.selectedTaskEventSequence = Number(row.dataset.taskEventSequence);
  state.expandedTaskEventSequences.add(state.selectedTaskEventSequence);
  renderTaskEvents();
});
$("#quote-form").addEventListener("submit", handleQuoteFormSubmit);
$("#symbol-input").addEventListener("compositionstart", () => {
  state.stockSearchComposing = true;
  cancelStockSearchRequest();
});
$("#symbol-input").addEventListener("compositionend", () => {
  state.stockSearchComposing = false;
  scheduleStockSearch();
});
$("#symbol-input").addEventListener("input", () => {
  handleSymbolInputChange();
  const current = $("#symbol-input").value.trim();
  if (state.selectedStockSearchItem?.symbol !== current) state.selectedStockSearchItem = null;
  if (!state.stockSearchComposing) scheduleStockSearch();
});
["bar-start-date", "bar-end-date", "bar-limit", "adjustment"].forEach((id) => {
  $("#" + id).addEventListener("change", () => {
    handleQuoteCriteriaChange("日期范围、日 K 上限或复权口径已变化，旧行情与 K 线已清除，请重新查询。");
  });
});
$("#symbol-input").addEventListener("keydown", handleStockSearchKeydown);
$("#stock-search-results").addEventListener("mousedown", (event) => {
  if (event.target.closest("[data-stock-search-index]")) event.preventDefault();
});
$("#stock-search-results").addEventListener("click", (event) => {
  const option = event.target.closest("[data-stock-search-index]");
  if (!option) return;
  const index = Number(option.dataset.stockSearchIndex);
  chooseStockSearchResult(state.stockSearchResults[index]);
});
document.addEventListener("click", (event) => {
  if (event.target.closest(".symbol-field")) return;
  cancelStockSearchRequest();
  hideStockSearch();
});
$("#copy-bundle-snapshot").addEventListener("click", async () => {
  if (!state.bundleSnapshot) return;
  const feedback = $("#bundle-snapshot-feedback");
  const payload = {
    symbol: state.bundleSnapshot.symbol || state.quote?.symbol || "",
    snapshot_id: state.bundleSnapshot.snapshot_id || "",
    analysis_reference_time: state.bundleSnapshot.analysis_reference_time || "",
    fetched_at: state.bundleSnapshot.fetched_at || "",
    quality_status: state.bundleSnapshot.quality_status || "unknown",
    sources: state.bundleSnapshot.sources || {},
    warnings: Array.isArray(state.bundleSnapshot.warnings) ? state.bundleSnapshot.warnings : []
  };
  try {
    await copyText(JSON.stringify(payload, null, 2));
    feedback.textContent = "快照元数据已复制，可附在问题报告中。";
    feedback.hidden = false;
  } catch (error) {
    feedback.textContent = "复制失败：" + (error?.message || "浏览器未允许复制。");
    feedback.hidden = false;
  }
});
$("#chart-view-close").addEventListener("click", () => setChartView("close"));
$("#chart-view-candles").addEventListener("click", () => setChartView("candles"));
document.querySelectorAll("[data-ma-period]").forEach((control)=>{
  control.addEventListener("change",()=>{
    const period=Number(control.dataset.maPeriod);
    if(![5,20,60,120,250].includes(period))return;
    state.movingAverages=control.checked?[...new Set([...state.movingAverages,period])].sort((a,b)=>a-b):state.movingAverages.filter((item)=>item!==period);
    renderChartView();
  });
});
$("#analyze-quote-button").addEventListener("click", startQuoteAnalysis);
$("#enter-stock-detail")?.addEventListener("click", openStockDetailFromQuery);
$("#add-to-watchlist-button").addEventListener("click", () => addCurrentSymbolToWatchlist(watchlistActionsCtx));
$("#watchlist-list").addEventListener("click", (event) => handleWatchlistAction(watchlistActionsCtx, event));
$("#watchlist-select-visible").addEventListener("change", (event) => { document.querySelectorAll("#watchlist-list [data-watchlist-select-symbol]").forEach((input) => { input.checked = event.target.checked; }); watchlistBulk.updateControls(); });
$("#watchlist-bulk-remove").addEventListener("click", () => watchlistBulk.removeSelected());
$("#watchlist-bulk-assign").addEventListener("click", () => watchlistBulk.assignSelected());
$("#watchlist-bulk-cancel")?.addEventListener("click", () => {
  document.querySelectorAll("#watchlist-list [data-watchlist-select-symbol]").forEach((input) => { input.checked = false; });
  watchlistBulk.updateControls();
});
$("#watchlist-list").addEventListener("change", (event) => {
  if (event.target.closest("[data-watchlist-select-symbol]")) { watchlistBulk.updateControls(); return; }
  const select = event.target.closest("select[data-watchlist-group-symbol]");
  if (!select) return;
  const result = assignWatchlistGroup(select.dataset.watchlistGroupSymbol, select.value, safeWatchlistGroupStorage());
  if (result.persisted) { setWatchlistFeedback("已调整 " + select.dataset.watchlistGroupSymbol + " 的分组。"); watchlistRender.renderWatchlist(); }
  else setWatchlistFeedback("分组调整未能保存；请检查浏览器存储状态。", "error");
});
$("#watchlist-group-filter").addEventListener("change", () => watchlistRender.renderWatchlist());
$("#watchlist-group-create").addEventListener("click", () => {
  const input = $("#watchlist-group-name"), result = createWatchlistGroup(input.value, safeWatchlistGroupStorage());
  if (!result.changed || !result.persisted) {
    const messages = { "invalid-storage": "分组存储异常，未修改。", "invalid-name": "请输入有效分组名称（最多 20 字）。", duplicate: "分组名称已存在。", limit: "最多创建 12 个分组。" };
    setWatchlistFeedback(messages[result.reason] || "分组未能保存。", "error"); return;
  }
  input.value = ""; syncWatchlistGroupControls(); setWatchlistFeedback("已创建分组。");
});
$("#watchlist-group-remove").addEventListener("click", () => {
  const name = $("#watchlist-group-filter").value;
  if (name === "all" || name === DEFAULT_WATCHLIST_GROUP) return;
  const result = removeWatchlistGroup(name, safeWatchlistGroupStorage());
  if (!result.changed || !result.persisted) { setWatchlistFeedback("分组删除失败；请检查浏览器存储状态。", "error"); return; }
  $("#watchlist-group-filter").value = "all"; syncWatchlistGroupControls(); watchlistRender.renderWatchlist();
  setWatchlistFeedback("已删除分组，组内股票已归入“未分组”。");
});
$("#watchlist-import-preview-button").addEventListener("click", previewWatchlistImport);
$("#watchlist-import-confirm").addEventListener("click", confirmWatchlistImport);
$("#refresh-watchlist-quotes").addEventListener("click", () => { void watchlistRender.refreshWatchlistQuotes(); });
$("#watchlist-search").addEventListener("input", () => watchlistRender.renderWatchlist());
$("#watchlist-sort").addEventListener("change", () => {
  persistLocalPreferences();
  watchlistRender.renderWatchlist();
});
$("#settings-watchlist-sort").addEventListener("change", () => {
  $("#watchlist-sort").value = $("#settings-watchlist-sort").value;
  persistLocalPreferences();
  watchlistRender.renderWatchlist();
});
$("#settings-watchlist-direction").addEventListener("change", () => {
  persistLocalPreferences();
  watchlistRender.renderWatchlist();
});
document.querySelectorAll("[data-watchlist-display-field]").forEach((input) => {
  input.addEventListener("change", () => {
    persistLocalPreferences();
    watchlistRender.renderWatchlist();
  });
});
["#settings-market-color-scheme", "#settings-price-digits", "#settings-percent-digits", "#settings-amount-unit", "#settings-default-bar-limit", "#settings-default-adjustment"].forEach((selector) => {
  $(selector).addEventListener("change", () => {
    persistLocalPreferences();
    watchlistRender.renderWatchlist();
    if (state.view === "stocks" && state.quote) renderQuote(state.quote);
    if (state.view === "research") renderResearchOverview();
  });
});
$("#reset-local-preferences").addEventListener("click", () => {
  try {
    const preferences = resetPreferences();
    syncWatchlistPreferenceControls(preferences);
    watchlistRender.renderWatchlist();
    if (state.quote) renderQuote(state.quote);
    if (state.view === "research") renderResearchOverview();
    $("#local-preferences-feedback").textContent = "本地展示与查询偏好已恢复默认值；主题、连接密钥、自选股和任务引用均未修改。";
  } catch (error) {
    $("#local-preferences-feedback").textContent = "恢复默认值失败：" + (error?.message || "浏览器存储不可用。");
  }
});
$("#reload-sources").addEventListener("click", refreshSources);
$("#system-health-refresh")?.addEventListener("click", () => { void refreshServices(); });
$("#cancel-task")?.addEventListener("click", () => { void researchRun.cancelTask(); });
syncRefreshButtonContext($("#refresh-button"), state.view);
$("#refresh-button").addEventListener("click", async () => {
  let button = null;
  let ownsBusyState = false;
  const failures = [];
  const appendFailure = (label, error) => {
    let message = "未知异常";
    try { message = errorMessage(error); } catch {}
    failures.push(label + message);
  };

  try {
    button = $("#refresh-button");
    if (button?.disabled) return;
    ownsBusyState = true;

    try {
      if (button) {
        button.disabled = true;
        button.setAttribute("aria-busy", "true");
        button.title = "正在刷新当前页面…";
      }
    } catch (error) {
      appendFailure("刷新按钮状态更新失败：", error);
    }

    // 当前页面数据刷新与按钮外观相互隔离，单个视图异常不会跳过 finally。
    try {
      await refreshServices();
      if (state.view === "market") await refreshMarketWorkspace();
      else if (state.view === "stocks") {
        await refreshSources();
        await runQuoteQuery();
        stockSectors.loadAll();
      } else if (state.view === "watchlist") watchlistRender.renderWatchlist();
      else if (state.view === "research") {
        await stockResearch.refresh();
        watchlistRender.renderResearchStockList();
      } else if (state.view === "system" && state.sub === "data") {
        await dataCenter.refresh();
      } else if (state.view === "research" && state.sub === "run" && state.taskId) {
        stopTaskPolling();
        const generation = state.pollGeneration;
        await pollTaskSafely(generation);
      }
    } catch (error) {
      appendFailure("当前页面刷新失败：", error);
    }
  } catch (error) {
    appendFailure("启动当前页面刷新失败：", error);
  } finally {
    if (ownsBusyState) {
      try {
        if (!button) button = $("#refresh-button");
        if (button) {
          button.disabled = false;
          button.removeAttribute("aria-busy");
          syncRefreshButtonContext($("#refresh-button"), state.view);
          if (failures.length) {
            button.title = "刷新未完全成功：" + failures.join("；");
          }
        }
      } catch (error) {
        appendFailure("恢复刷新按钮失败：", error);
        try {
          if (button) button.title = "刷新收尾异常：" + failures.join("；");
        } catch {}
      }
    }
  }
});
$("#open-settings").addEventListener("click", () => setView("settings"));
$("#save-settings").addEventListener("click", saveSettingsFromForm);
$("#cancel-settings").addEventListener("click", discardConnectionDraft);
$("#settings-form").addEventListener("input", syncConnectionDraftState);$("#clear-settings").addEventListener("click", clearLocalSettings);
$("#task-form").addEventListener("submit", createTask);
$("#load-local-watchlist").addEventListener("click", fillTaskSymbolsFromWatchlist);
$("#task-symbols").addEventListener("input", () => {
  $("#task-symbol-help").textContent = "任务只分析输入框中的代码；载入本地自选股会替换当前输入内容。";
});
$("#refresh-task").addEventListener("click", () => {
  if (!state.taskId || $("#refresh-task").disabled) return;
  state.taskEventsUnavailable = false;
  state.taskStatusLoading = true;
  stopTaskPolling();
  const generation = state.pollGeneration;
  try {
    setTaskRefreshBusy(true);
    setQualityPill($("#task-status-pill"), "unknown", "正在刷新");
    const pollLabel = $("#task-poll-label");
    if (pollLabel) pollLabel.textContent = "正在手动刷新任务状态与阶段事件…";
    if (state.view === "watchlist") watchlistRender.renderWatchlist();
  } catch (setupError) {
    let message = "未知异常";
    try {
      message = errorMessage(setupError);
    } catch {
      // 错误对象不可格式化时，仍继续发起服务端状态读取。
    }
    try {
      state.taskStatusError = "刷新前置界面更新失败：" + message;
    } catch {
      // 前置诊断写入失败不能阻止任务状态请求。
    }
    try {
      const pollLabel = $("#task-poll-label");
      if (pollLabel) {
        pollLabel.textContent =
          "刷新前置界面更新失败：" + message + "；仍将继续读取服务端状态。";
      }
    } catch {
      // 诊断节点不可更新时仍继续请求；不能让按钮永久停留在忙碌状态。
    }
  }
  void pollTaskSafely(generation).finally(() => {
    if (generation === state.pollGeneration) {
      try {
        setTaskRefreshBusy(false);
      } catch {
        // finally 的按钮解锁不得再次形成未处理的 Promise rejection。
      }
    }
  });
});
$("#recent-runs-search").addEventListener("input", () => renderRecentTasks());
$("#recent-runs-status").addEventListener("change", () => renderRecentTasks());
$("#recent-runs-type").addEventListener("change", () => renderRecentTasks());
$("#recent-runs-from").addEventListener("change", () => renderRecentTasks());
$("#recent-runs-to").addEventListener("change", () => renderRecentTasks());
$("#refresh-researchflow-runs").addEventListener("click", () => { void refreshResearchflowHistory(); });
$("#load-more-researchflow-runs").addEventListener("click", () => { void refreshResearchflowHistory({ append: true }); });
$("#recent-runs-list").addEventListener("click", (event) => {
  const openButton = event.target.closest("button[data-open-run-ref]");
  if (!openButton) return;
  const item = state.runHistoryItems.find((record) => record.run_ref === openButton.dataset.openRunRef);
  if (item) activateTaskReference(researchflowHistoryToTaskReference(item, state.settings.analysisBase));
});
$("#reload-run-result").addEventListener("click", () => {
  if (state.taskId && state.runId) void loadTaskRunResult(state.runId, state.taskId);
});
$("#archive-run-report").addEventListener("click", () => {
  if (!state.runResult && !state.runReport) return;
  // 完整报告归档需要与旧版研究记录格式对齐，属独立改造；此处显式拒绝，
  // 不把完整报告伪装成旧版记录写入本地归档。
  if (state.runReport) {
    $("#archive-run-report").textContent = "完整报告暂不支持归档";
    return;
  }
  // 授权领域结果（SRV-CTR-001 1.3.0）不是完整研究报告，禁止作为报告归档。
  if (state.runResult.isFullReport === false) {
    $("#archive-run-report").textContent = "降级结果不可归档为报告";
    return;
  }
  const outcome = researchReports.save(state.runResult, { taskId: state.taskId, analysisBase: state.runBase || state.settings.analysisBase });
  if (outcome.ok) $("#archive-run-report").textContent = outcome.duplicate ? "已归档" : "归档成功";
});
$("#copy-run-json").addEventListener("click", async (event) => {
  const button = event.currentTarget;
  if (!state.runResult && !state.runReport) return;
  try {
    // 有完整报告时复制持久化报告正文，而不是页面视图模型。
    await copyText(JSON.stringify(state.runReport?.rawReport || state.runResult, null, 2));
    button.textContent = "已复制";
  } catch (error) {
    $("#task-result-note").textContent = error.message;
    return;
  }
  window.setTimeout(() => { button.textContent = "复制 JSON"; }, 1500);
});
$("#copy-task-diagnostic").addEventListener("click", async (event) => {
  const button = event.currentTarget;
  const result = state.runResult || {};
  const runView = state.runView || {};
  const stages = Array.isArray(runView.stages) ? runView.stages : [];
  // Researchflow 的质量与失败事实来自 RunSummary/Stage，不再读取旧版结果字段。
  const resultSummary = runView.resultSummary || null;
  const failedStages = stages.filter(stage =>
    ["failed", "blocked", "timed_out"].includes(String(stage.status || ""))
  );
  const degradedStages = stages.filter(stage => String(stage.status || "") === "degraded");
  const newsStage = stages.find(stage => stage.stageCode === "news.search_candidates");
  const diagnostic = {
    captured_at_client: new Date().toISOString(),
    task_id: state.taskId || null,
    task_status: state.taskStatus || null,
    task_error: $("#task-error").textContent.trim() || null,
    task_poll_status: $("#task-poll-label").textContent || null,
    run_id: state.runId || null,
    run_status: runView.status || null,
    run_result_read_state: state.runResultReadStatus || null,
    run_result_read_error: state.runResultReadError || null,
    run_result_read_status: $("#task-result-note").textContent || null,
    symbols: state.taskSymbols,
    task_type: state.taskType,
    system_as_of: runView.systemAsOf || null,
    run_created_at: runView.createdAt || null,
    run_started_at: runView.startedAt || null,
    run_finished_at: runView.finishedAt || null,
    input_snapshot_refs: Array.isArray(runView.inputSnapshotRefs) ? runView.inputSnapshotRefs : [],
    result_summary_ref: runView.resultSummaryRef || null,
    quality: resultSummary ? {
      status: resultSummary.qualityStatus || null,
      coverage: resultSummary.coverage ?? null,
      actionability_status: resultSummary.actionabilityStatus || null,
      missing_stage_codes: resultSummary.missingStageCodes || [],
      degraded_stage_codes: resultSummary.degradedStageCodes || [],
      blocked_stage_codes: resultSummary.blockedStageCodes || [],
      reason_codes: resultSummary.reasonCodes || []
    } : null,
    failure: failedStages.length || state.taskFailureCode ? {
      task_failure_code: state.taskFailureCode || null,
      stages: failedStages.map(stage => ({
        stage_ref: stage.stageRef,
        stage_code: stage.stageCode,
        status: stage.status,
        reason_codes: Array.isArray(stage.reasonCodes) ? stage.reasonCodes : []
      }))
    } : null,
    warnings: degradedStages.map(stage => ({
      stage_ref: stage.stageRef,
      stage_code: stage.stageCode,
      status: stage.status,
      reason_codes: Array.isArray(stage.reasonCodes) ? stage.reasonCodes : []
    })),
    stage_output_refs: stages.filter(stage => stage.outputRef).map(stage => ({
      stage_ref: stage.stageRef,
      stage_code: stage.stageCode,
      output_ref: stage.outputRef
    })),
    news_provider_output_read_status: !newsStage
      ? "news_stage_not_present"
      : newsStage.outputRef
        ? "persisted_but_not_exposed_by_run_read_api"
        : "stage_output_ref_missing",
    event_read_status: {
      loaded: state.taskEventsLoaded,
      unavailable: state.taskEventsUnavailable,
      last_error: state.taskEventsError || null,
      known_event_count: state.taskEvents.size,
      after_sequence: state.taskSequence
    },
    selected_event_sequence: state.selectedTaskEventSequence,
    events: [...state.taskEvents.values()].sort((a, b) => a.sequence - b.sequence)
  };
  try {
    await copyText(JSON.stringify(diagnostic, null, 2));
    button.textContent = "已复制";
  } catch (error) {
    $("#task-result-note").textContent = error.message;
    return;
  }
  window.setTimeout(() => { button.textContent = "复制诊断"; }, 1500);
});
function downloadTextFile(content, filename, mimeType) {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.style.display = "none";
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

$("#download-run-json").addEventListener("click", () => {
  if (!state.runResult && !state.runReport) return;
  if (state.runReport) {
    downloadTextFile(JSON.stringify(state.runReport.rawReport, null, 2),
      "researchflow-report-" + state.runReport.runRef + ".json", "application/json;charset=utf-8");
    return;
  }
  downloadTextFile(JSON.stringify(state.runResult, null, 2), buildRunResultFilename(state.runResult, "json"), "application/json;charset=utf-8");
});
$("#download-run-markdown").addEventListener("click", () => {
  const markdownSource = state.runReport?.rawReport || state.runResult;
  if (!markdownSource) return;
  downloadTextFile(buildRunResultMarkdown(markdownSource), buildRunResultFilename(markdownSource, "md"), "text/markdown;charset=utf-8");
});
$("#copy-task-id").addEventListener("click", async () => {
  if (!state.taskId) return;
  const button = $("#copy-task-id");
  try {
    await copyText(state.taskId);
    button.textContent = "已复制";
  } catch {
    button.textContent = "复制失败";
  }
  window.setTimeout(() => { button.textContent = "复制"; }, 1600);
});

bindTaskPollingLifecycle({
  documentRef: document,
  windowRef: window,
  onPause: pauseTaskPollingForHiddenPage,
  onResume: resumeTaskPollingAfterVisiblePage
});

renderNotificationState({ supported: false });
renderChatState({ supported: false });

screeningView.renderScreeningCapability({ supported: false });
screeningView.renderScreeningTask({ supported: false });
screeningView.renderScreeningCandidates({ supported: false });
screeningView.renderScreeningHistory({ supported: false });
renderAlertCapability({ supported: false });
renderAlertCollection({ supported: false }, "rules", "[data-alert-rules-state]", "#alert-rules-status-pill", "#alert-summary-rule-count", "rules");
renderAlertEvaluation({ supported: false });
renderAlertCollection({ supported: false }, "items", "[data-alert-history-state]", "#alert-history-status-pill", "#alert-summary-trigger-count", "history");
renderAlertCollection({ supported: false }, "attempts", "[data-alert-delivery-state]", "#alert-delivery-status-pill", "#alert-summary-delivery-count", "delivery");
renderRecentTasks();
watchlistRender.renderWatchlist();
configureDateInputs();
installMockBanner();

// 把旧一级页面收进新的横向 Tab，再按路由恢复深链。
installSubviewNavigation();
const initialRoute = parseRoute(window.location.hash);
if (window.location.hash !== initialRoute.hash) {
  window.history.replaceState(null, "", window.location.pathname + window.location.search + initialRoute.hash);
}
if (initialRoute.kind === "stock") {
  setView("stock", { updateHash: false, refreshData: false, symbol: initialRoute.symbol, sub: initialRoute.sub });
} else {
  setView(initialRoute.tab, { updateHash: false, refreshData: false, sub: initialRoute.sub });
}
syncSettingsThemeButtons(readTheme());



// Owner Session is scoped to its own protected APIs; it does not unlock legacy Bearer routes.
function refreshAuthenticatedWorkspace() {
  if (!state.ownerSessionAuthenticated) return;
  void refreshResearchflowHistory();
  void refreshServices();
  if (state.view === "quant") void quantStrategies.refresh();
  if (state.view === "market") {
    void refreshMarketWorkspace();
    $("#load-market-session")?.click();
  } else if (state.view === "stocks") {
    void refreshSources();
    stockSectors.loadAll();
  } else if (state.view === "system" && state.sub === "data") {
    void dataCenter.refresh();
  } else if (state.view === "watchlist") {
    watchlistRender.renderWatchlist();
    void watchlistRender.ensureWatchlistQuotes();
  } else if (state.view === "research") {
    stockResearch.syncSymbol();
    watchlistRender.renderResearchStockList();
    void researchRun.refreshTemplateCatalog();
  }
}

let ownerSessionSetupMode = "login";
const ownerLoginGate = $("#owner-login-gate");
const ownerLoginGateSlot = $("#owner-login-gate-form-slot");
const ownerLoginForm = $("#owner-login-form");
if (ownerLoginGateSlot && ownerLoginForm) ownerLoginGateSlot.append(ownerLoginForm);

ownerLoginGate?.addEventListener("keydown", (event) => {
  if (event.key !== "Tab" || ownerLoginGate.hidden) return;
  const focusable = [...ownerLoginGate.querySelectorAll('input:not([disabled]), button:not([disabled])')]
    .filter((element) => !element.hidden && element.getClientRects().length > 0);
  if (focusable.length === 0) {
    event.preventDefault();
    $("#owner-login-gate-title")?.focus();
    return;
  }
  const first = focusable[0];
  const last = focusable[focusable.length - 1];
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault();
    first.focus();
  }
});

function renderOwnerSessionControls(mode, { expiresAt = "", message = "" } = {}) {
  const pill = $("#owner-session-status-pill");
  const expiry = $("#owner-session-expiry");
  const loginForm = $("#owner-login-form");
  const confirmField = $("#owner-setup-confirm-field");
  const loginButton = $("#owner-login-button");
  const authenticated = $("#owner-session-authenticated");
  const feedback = $("#owner-session-feedback");
  if (!pill || !expiry || !loginForm || !authenticated || !feedback) return;
  const states = {
    checking: ["正在检查登录态", "is-readonly"],
    logged_out: ["未登录", "is-warning"],
    setup_required: ["首次设置密码", "is-warning"],
    setup_blocked: ["初始化未开放", "is-error"],
    reset_required: ["需要重设密码", "is-warning"],
    logged_in: ["已启用密码登录", "is-local"],
    open_session: ["免密访问已开启", "is-local"],
    disabled: ["服务端未启用", "is-unavailable"],
    unavailable: ["服务端不可用", "is-error"]
  };
  const [label, tone] = states[mode] || states.unavailable;
  pill.textContent = label;
  // 给浏览器验收和辅助工具提供稳定状态码，避免依赖可调整的展示文案。
  pill.dataset.sessionMode = mode;
  pill.className = `availability-pill ${tone}`;
  const setupMode = mode === "setup_required" || mode === "reset_required";
  const needsLogin = mode === "logged_out" || mode === "unavailable" || setupMode;
  const needsGate = needsLogin || mode === "setup_blocked";
  loginForm.hidden = !needsLogin;
  const gateWasHidden = ownerLoginGate?.hidden ?? true;
  if (ownerLoginGate) ownerLoginGate.hidden = !needsGate;
  if (needsGate && gateWasHidden) {
    const firstField = needsLogin ? $("#owner-login-password") : $("#owner-login-gate-title");
    firstField?.focus();
  }
  const gateDescription = $("#owner-login-gate-description");
  if (gateDescription) gateDescription.textContent = mode === "setup_blocked" ? "服务端未开放首次密码初始化，请将 OWNER_PASSWORD_SETUP_ENABLED 设置为 true 后重启服务。" : setupMode ? "首次使用需要设置 Owner 密码并确认。" : "请输入 Owner 密码继续。";
  if (confirmField) confirmField.hidden = !setupMode;
  if (loginButton) loginButton.textContent = setupMode ? "设置密码" : "登录";
  const passwordLabel = loginForm.querySelector("label.field > span");
  if (passwordLabel) passwordLabel.textContent = setupMode ? "新 Owner 密码（至少 8 个字符）" : "Owner 密码";
  const passwordInput = $("#owner-login-password");
  if (passwordInput) {
    passwordInput.autocomplete = setupMode ? "new-password" : "current-password";
    passwordInput.minLength = setupMode ? 8 : 0;
  }
  authenticated.hidden = mode !== "logged_in" && mode !== "open_session";
  const passwordToggle = $("#owner-password-login-enabled");
  const draftPasswordLoginEnabled = state.ownerPasswordLoginDraftEnabled;
  if (passwordToggle) passwordToggle.checked = draftPasswordLoginEnabled;
  const enableForm = $("#owner-password-login-enable-form");
  const needsNewPassword = draftPasswordLoginEnabled && !state.ownerPasswordLoginEnabled;
  if (enableForm) enableForm.hidden = !needsNewPassword;
  const enablePassword = $("#owner-enable-password");
  const enablePasswordConfirm = $("#owner-enable-password-confirm");
  if (enablePassword) enablePassword.required = needsNewPassword;
  if (enablePasswordConfirm) enablePasswordConfirm.required = needsNewPassword;
  const savePasswordLoginButton = $("#owner-password-login-save-button");
  if (savePasswordLoginButton) savePasswordLoginButton.hidden = draftPasswordLoginEnabled === state.ownerPasswordLoginEnabled;
  const logoutButton = $("#owner-session-logout");
  if (logoutButton) logoutButton.hidden = !state.ownerPasswordLoginEnabled;
  const changeForm = $("#owner-password-change-form");
  if (changeForm) changeForm.hidden = !state.ownerPasswordLoginEnabled;
  expiry.textContent = mode === "logged_in" || mode === "open_session"
    ? `会话有效至 ${formatDateTime(expiresAt)}`
    : mode === "disabled"
      ? "请启用 OWNER_SESSION_ENABLED 并配置公开 Origin。"
      : mode === "checking"
        ? "正在读取服务端会话状态。"
        : "登录态不会保存在浏览器本地存储中。";
  feedback.textContent = message || (mode === "logged_in"
    ? "密码登录已启用。密码只保存在服务端，浏览器仅持有 HttpOnly Session Cookie。"
    : mode === "open_session"
      ? "密码登录已关闭。任何能访问网页的人都可以使用 Owner 功能。"
      : mode === "logged_out"
        ? "请输入 Owner 密码登录。"
        : mode === "setup_required"
          ? "首次部署尚未设置 Owner 密码，请设置后继续。"
          : mode === "reset_required"
            ? "服务端要求重新设置 Owner 密码。完成后请将 OWNER_SESSION_RESET_REQUIRED 改回 false，避免下次重启再次强制重设。"
            : mode === "disabled"
              ? "当前服务端未挂载 Owner Session 接口。"
              : mode === "unavailable"
                ? "无法确认服务端登录状态，请检查连接后重试。"
                : "正在检查登录态。");
}

function ownerSessionErrorMessage(error) {
  if (error?.status === 401 && error?.code === "server.current_password_rejected") return "当前密码不正确，登录会话仍保持有效。";
  if (error?.status === 401) return "登录态或密码验证失败，请重新确认凭据。";
  if (error?.status === 403) return "请求来源或 CSRF 校验失败，请刷新页面后重试。";
  if (error?.status === 404) return "服务端尚未启用 Owner Session。";
  if (error?.status === 429) return "登录尝试过多，请等待限流窗口结束后重试。";
  if (error?.status >= 500) return "服务端暂不可用，请稍后重试。";
  return error?.message || "Owner Session 请求失败。";
}

async function initializeOwnerSessionControls() {
  renderOwnerSessionControls("checking");
  try {
    const setup = await getOwnerSetupStatus(state.settings);
    state.ownerPasswordLoginEnabled = setup?.mode !== "open";
    state.ownerPasswordLoginDraftEnabled = state.ownerPasswordLoginEnabled;
    if (setup?.mode === "setup_blocked") {
      state.ownerSessionAuthenticated = false;
      stockQAChat.setAuthenticated(false);
      clearOwnerSessionMemory();
      renderOwnerSessionControls("setup_blocked");
      return false;
    }
    if (setup?.mode === "setup_required" || setup?.mode === "reset_required") {
      state.ownerSessionAuthenticated = false;
      stockQAChat.setAuthenticated(false);
      ownerSessionSetupMode = setup.mode;
      clearOwnerSessionMemory();
      renderOwnerSessionControls(setup.mode);
      return false;
    }
    ownerSessionSetupMode = "login";
    let session;
    try {
      session = await restoreOwnerSession(state.settings);
    } catch (error) {
      if (setup?.mode !== "open" || error?.status !== 401) throw error;
      session = await createAnonymousOwnerSession(state.settings);
    }
    state.ownerSessionAuthenticated = true;
    stockQAChat.setAuthenticated(true);
    renderOwnerSessionControls(setup?.mode === "open" ? "open_session" : "logged_in", { expiresAt: session.expires_at });
    refreshAuthenticatedWorkspace();
    return true;
  } catch (error) {
    if (error?.code === "server.owner_password_login_required" || error?.code === "server.owner_password_reset_required") {
      return initializeOwnerSessionControls();
    }
    state.ownerSessionAuthenticated = false;
    stockQAChat.setAuthenticated(false);
    clearOwnerSessionMemory();
    if (error?.status === 401) {
      renderOwnerSessionControls("logged_out", { message: "当前浏览器没有有效的 Owner Session，请登录。" });
    } else if (error?.status === 404) {
      renderOwnerSessionControls("disabled", { message: ownerSessionErrorMessage(error) });
    } else {
      renderOwnerSessionControls("unavailable", { message: ownerSessionErrorMessage(error) });
    }
    return false;
  }
}

$("#owner-login-form")?.addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const button = $("#owner-login-button");
  const password = $("#owner-login-password")?.value ?? "";
  const confirmation = $("#owner-setup-confirm-password")?.value ?? "";
  if (button) button.disabled = true;
  try {
    let session;
    const setupMode = ownerSessionSetupMode === "setup_required" || ownerSessionSetupMode === "reset_required";
    if (setupMode) {
      if (password !== confirmation) throw new Error("两次输入的密码不一致。");
      session = await setupOwnerPassword(state.settings, password);
      ownerSessionSetupMode = "login";
    } else {
      session = await loginOwnerSession(state.settings, password);
    }
    form.reset();
    state.ownerSessionAuthenticated = true;
    state.ownerPasswordLoginEnabled = true;
    state.ownerPasswordLoginDraftEnabled = true;
    stockQAChat.setAuthenticated(true);
    renderOwnerSessionControls("logged_in", { expiresAt: session.expires_at, message: setupMode ? "密码设置成功，已自动登录。" : "登录成功。" });
    refreshAuthenticatedWorkspace();
  } catch (error) {
    if (error?.code === "server.owner_password_login_disabled") {
      state.ownerPasswordLoginEnabled = false;
      await initializeOwnerSessionControls();
      return;
    }
    const mode = error?.status === 404 ? "disabled" : (ownerSessionSetupMode === "setup_required" || ownerSessionSetupMode === "reset_required" ? ownerSessionSetupMode : "logged_out");
    renderOwnerSessionControls(mode, { message: ownerSessionErrorMessage(error) });
  } finally {
    if (button) button.disabled = false;
  }
});

// 密码登录开关采用“修改待保存状态 + 明确保存”，避免误触直接开放 Owner 功能。
$("#owner-password-login-enabled")?.addEventListener("change", (event) => {
  state.ownerPasswordLoginDraftEnabled = event.currentTarget.checked;
  renderOwnerSessionControls(state.ownerPasswordLoginEnabled ? "logged_in" : "open_session", {
    message: state.ownerPasswordLoginDraftEnabled === state.ownerPasswordLoginEnabled
      ? "已取消未保存的密码登录设置变更。"
      : state.ownerPasswordLoginDraftEnabled
        ? "输入并确认新密码，然后保存以开启密码登录。"
        : "密码登录将在保存后关闭；届时任何能访问网页的人都可以使用 Owner 功能。"
  });
});

$("#owner-password-login-settings-form")?.addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const button = $("#owner-password-login-save-button");
  const enabled = state.ownerPasswordLoginDraftEnabled;
  if (enabled === state.ownerPasswordLoginEnabled) return;
  const password = $("#owner-enable-password")?.value ?? "";
  const confirmation = $("#owner-enable-password-confirm")?.value ?? "";
  if (enabled && password !== confirmation) {
    renderOwnerSessionControls(state.ownerPasswordLoginEnabled ? "logged_in" : "open_session", { message: "两次输入的新密码不一致。" });
    return;
  }
  if (button) button.disabled = true;
  try {
    const result = await setOwnerPasswordLogin(state.settings, enabled, enabled ? password : "");
    state.ownerPasswordLoginEnabled = enabled;
    state.ownerPasswordLoginDraftEnabled = enabled;
    form.reset();
    if (enabled) {
      state.ownerSessionAuthenticated = true;
      stockQAChat.setAuthenticated(true);
      renderOwnerSessionControls("logged_in", { expiresAt: result.expires_at, message: "新密码设置成功，密码登录已开启。其他浏览器的旧 Session 已失效。" });
      refreshAuthenticatedWorkspace();
    } else {
      // 关闭密码登录不会删除当前 Session；后端保留当前 Cookie。
      renderOwnerSessionControls("open_session", { message: "密码登录已关闭。任何能访问网页的人都可以使用 Owner 功能。" });
    }
  } catch (error) {
    state.ownerPasswordLoginDraftEnabled = state.ownerPasswordLoginEnabled;
    renderOwnerSessionControls(state.ownerPasswordLoginEnabled ? "logged_in" : "open_session", { message: ownerSessionErrorMessage(error) });
  } finally {
    if (button) button.disabled = false;
  }
});

$("#owner-session-logout")?.addEventListener("click", async () => {
  const button = $("#owner-session-logout");
  if (button) button.disabled = true;
  try {
    await logoutOwnerSession(state.settings);
    state.ownerSessionAuthenticated = false;
    stockQAChat.setAuthenticated(false);
    quantStrategies.clear();
    state.runHistoryGeneration += 1;
    state.runHistoryItems = [];
    state.runHistoryNextCursor = null;
    state.runHistoryConsumedCursors = new Set();
    state.runHistoryLoading = false;
    state.runHistoryError = "登录后读取服务端研究历史。";
    renderRecentTasks();
    renderOwnerSessionControls("logged_out", { message: "已退出登录。" });
  } catch (error) {
    if (error?.code === "server.session_unauthenticated") {
      await initializeOwnerSessionControls();
    } else {
      renderOwnerSessionControls("logged_in", { message: ownerSessionErrorMessage(error) });
    }
  } finally {
    if (button) button.disabled = false;
  }
});

$("#owner-password-change-form")?.addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const button = $("#owner-password-change-button");
  const currentPassword = $("#owner-current-password")?.value ?? "";
  const newPassword = $("#owner-new-password")?.value ?? "";
  if (button) button.disabled = true;
  try {
    await changeOwnerPassword(state.settings, currentPassword, newPassword);
    state.ownerSessionAuthenticated = false;
    stockQAChat.setAuthenticated(false);
    form.reset();
    renderOwnerSessionControls("logged_out", { message: "密码已修改，当前会话已失效，请使用新密码重新登录。" });
  } catch (error) {
    if (error?.code === "server.session_unauthenticated") {
      await initializeOwnerSessionControls();
    } else {
      renderOwnerSessionControls("logged_in", { message: ownerSessionErrorMessage(error) });
    }
  } finally {
    if (button) button.disabled = false;
  }
});

void initializeOwnerSessionControls().then((authenticated) => {
  if (authenticated) refreshAuthenticatedWorkspace();
});
