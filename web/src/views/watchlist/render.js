// 自选股与研究标的列表的渲染层：列表构建、分组筛选、批量行情快照与空态。
// 跨页依赖（股票详情摘要、最近任务读取、证券代码比较）由主入口注入。

import { $, makeCell, setText } from "../../lib/dom.js";
import { comparableMarketSymbol, describeApiError, finiteNumberOrNull, formatCompact, formatDateTime, formatPercent, formatPrice, normalizeSymbol, qualityLabel, runStatusLabel, taskStatusLabel } from "../../format.js";
import { getMarketQuotes } from "../../api.js";
import { readPreferences, WATCHLIST_DISPLAY_FIELDS } from "../../preferences.js";
import { MAX_WATCHLIST_ITEMS, readWatchlistState } from "../../watchlist.js";
import { DEFAULT_WATCHLIST_GROUP, readWatchlistGroups, safeWatchlistGroupStorage } from "../../watchlist-groups.js";
import { buildWatchlistItemNode } from "../../watchlist-item-view.js";
import { buildWatchlistListViewModel } from "../../watchlist-list-view-model.js";
import { buildWatchlistTrackingFields } from "../../watchlist-tracking-view-model.js";

/**
 * @param {{
 *   state: object,
 *   renderResearchOverview: () => void,
 *   sameMarketSymbol: (left: string, right: string) => boolean,
 *   safeReadRecentTasks: () => unknown[],
 *   onRendered: () => void
 * }} ctx
 */
export function createWatchlistRender(ctx) {
  const { state, renderResearchOverview, sameMarketSymbol, safeReadRecentTasks, onRendered } = ctx;

function renderResearchStockList() {
  const root = $("#research-stock-list-body");
  if (!root) return;
  root.replaceChildren();
  const watchlistState = safeReadWatchlistState();
  const records = watchlistState.items;
  const quote = state.quote && typeof state.quote === "object" ? state.quote : null;
  let currentSymbol = "";
  try { currentSymbol = quote ? normalizeSymbol(quote.symbol || "") : ""; } catch { currentSymbol = ""; }
  const items = records.map((record) => {
    let symbol = String(record.symbol || "");
    try { symbol = normalizeSymbol(symbol); } catch { /* 不规范本地条目保留原始值并显示未加载。 */ }
    return { symbol, name: record.name || symbol };
  });
  if (currentSymbol && !items.some((item) => sameMarketSymbol(item.symbol, currentSymbol))) {
    items.unshift({ symbol: currentSymbol, name: quote.name || currentSymbol });
  }
  if (!items.length) {
    const tr = document.createElement("tr"), td = document.createElement("td");
    td.colSpan = 10; td.className = "table-empty";
    td.textContent = !watchlistState.storageReadable
      ? "无法读取当前浏览器的自选股存储。为避免误报为空，请检查浏览器存储权限后重新载入。"
      : !watchlistState.storageValid
        ? "本地自选数据格式异常。为避免覆盖原始数据，当前未修改列表；请先检查或备份浏览器存储。"
        : "当前没有自选股或已查询标的。可以先搜索股票，再回到本页查看研究详情。";
    tr.append(td); root.append(tr);
    setText("#research-list-scope", !watchlistState.storageReadable
      ? "本地自选不可读取"
      : !watchlistState.storageValid
        ? "本地自选格式异常"
        : "当前浏览器 · 无标的");
    renderResearchOverview();
    return;
  }
  const technicalSymbol = state.technicalSymbol;
  const latest = technicalSymbol && sameMarketSymbol(technicalSymbol, currentSymbol)
    ? [...state.technicalRows].reverse().find((row) => row && row.close !== null && row.close !== undefined) || null
    : null;
  const formatResearchMA = (period, isCurrent) => {
    if (!isCurrent) return "未加载";
    if (!technicalSymbol || !sameMarketSymbol(technicalSymbol, currentSymbol)) return state.isQuerying ? "读取中…" : "未加载";
    if (!latest) return "数据不足";
    const value = latest["ma" + period];
    return Number.isFinite(value) ? value.toFixed(2) : "数据不足";
  };
  items.forEach((item) => {
    const isCurrent = Boolean(currentSymbol) && sameMarketSymbol(item.symbol, currentSymbol) && Boolean(quote);
    const batchRecord = isCurrent ? null : state.watchlistQuotes.get(normalizeWatchlistQuoteSymbol(item.symbol));
    const itemQuote = isCurrent ? quote : batchRecord?.quote || null;
    const hasQuote = Boolean(itemQuote);
    const batchQuoteFailed = Boolean(batchRecord && !batchRecord.quote);
    const tr = document.createElement("tr"), nameCell = document.createElement("td");
    const name = document.createElement("strong"), symbol = document.createElement("small");
    name.className = "research-list-stock-name"; name.textContent = item.name || item.symbol;
    symbol.className = "research-list-symbol"; symbol.textContent = item.symbol; nameCell.append(name, symbol); tr.append(nameCell);
    const quoteValue = (value, formatter) => hasQuote
      ? (value === null || value === undefined || value === "" ? "—" : formatter(value))
      : (batchQuoteFailed ? "行情失败" : "未加载");
    const changePercent = hasQuote ? finiteNumberOrNull(itemQuote.change_percent) : null;
    const volumeRatio = hasQuote ? finiteNumberOrNull(itemQuote.volume_ratio) : null;
    const changeClass = changePercent !== null && changePercent > 0 ? "positive" : changePercent !== null && changePercent < 0 ? "negative" : "";
    tr.append(
      makeCell(quoteValue(itemQuote?.current_price, formatPrice)),
      makeCell(quoteValue(itemQuote?.change_percent, formatPercent), changeClass),
      makeCell(quoteValue(itemQuote?.amount, formatCompact)),
      makeCell(quoteValue(itemQuote?.turnover_rate, formatPercent)),
      makeCell(hasQuote ? (volumeRatio === null ? "—" : volumeRatio.toFixed(2)) : (batchQuoteFailed ? "行情失败" : "未加载")),
      makeCell(formatResearchMA(5, isCurrent)),
      makeCell(formatResearchMA(20, isCurrent)),
      (() => {
        const cell = document.createElement("td");
        const qualityStatus = isCurrent ? itemQuote.quality_status : (batchRecord?.qualityStatus || itemQuote?.quality_status || "unknown");
        const pill = document.createElement("span");
        pill.className = "mini-quality mini-quality-" + String(qualityStatus || "unknown").toLowerCase();
        const stale = Boolean(batchRecord?.quote && ["loading", "error"].includes(state.watchlistQuoteStatus));
        const staleLabel = state.watchlistQuoteStatus === "loading" ? "旧快照 · 刷新中" : "旧快照 · 刷新失败";
        pill.textContent = stale ? staleLabel + " · " + qualityLabel(qualityStatus) : (batchRecord && !batchRecord.quote ? "行情失败" : hasQuote ? qualityLabel(qualityStatus) : "未加载");
        const detail = [
          batchRecord?.errorCode || "",
          batchRecord?.fetchedAt ? "批量快照 " + formatDateTime(batchRecord.fetchedAt) : "",
          stale ? (state.watchlistQuoteStatus === "loading" ? "批量行情正在刷新，当前暂时保留此前成功快照。" : "最近一次批量刷新失败，当前保留此前成功快照。") : ""
        ].filter(Boolean);
        pill.title = [
          ...detail,
          ...(Array.isArray(batchRecord?.qualityReasons) ? batchRecord.qualityReasons : []),
          ...(Array.isArray(itemQuote?.quality_reasons) ? itemQuote.quality_reasons : []),
          itemQuote?.quote_time ? "行情时间 " + formatDateTime(itemQuote.quote_time) : ""
        ].filter(Boolean).join("；") || "未加载行情";
        cell.append(pill);
        return cell;
      })()
    );
    const actionCell = document.createElement("td"), action = document.createElement("button");
    action.type = "button"; action.className = "button button-secondary research-list-action";
    action.dataset.researchOpenSymbol = item.symbol;
    action.dataset.researchOpenName = item.name || item.symbol;
    action.textContent = "查看详情";
    actionCell.append(action); tr.append(action); root.append(tr);
  });
  const quoteScope = state.watchlistQuoteStatus === "loaded"
    ? " · 已读取自选股批量行情"
    : state.watchlistQuoteStatus === "error" && state.watchlistQuotes.size
      ? " · 批量刷新失败，显示旧快照"
      : "";
  setText("#research-list-scope", !watchlistState.storageReadable
    ? items.length + " 只当前标的 · 自选不可读取" + quoteScope
    : !watchlistState.storageValid
      ? items.length + " 只当前标的 · 自选格式异常" + quoteScope
      : items.length + " 只 · 当前浏览器列表" + quoteScope);
  renderResearchOverview();
}
function safeReadWatchlistState() {
  try {
    return readWatchlistState(localStorage);
  } catch {
    return { items: [], storageReadable: false, storageValid: false, reason: "unavailable" };
  }
}


function localCalendarDateKey(value) {
  const date = value instanceof Date ? value : new Date(String(value || ""));
  if (!Number.isFinite(date.getTime())) return "";
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, "0"), String(date.getDate()).padStart(2, "0")].join("-");
}

function normalizeWatchlistQuoteSymbol(value) {
  try { return comparableMarketSymbol(value); } catch { return String(value || "").trim().toUpperCase(); }
}

function invalidateWatchlistQuotes() {
  state.watchlistQuoteGeneration += 1;
  try { state.watchlistQuoteController?.abort(); } catch {}
  state.watchlistQuoteController = null;
  state.watchlistQuoteRequestSymbols.clear();
  state.watchlistQuotes.clear();
  state.watchlistQuoteSymbols.clear();
  state.watchlistQuoteStatus = "idle";
  state.watchlistQuoteMessage = "行情连接配置已变更，旧批量快照已清除，请重新刷新。";
  const button = $("#refresh-watchlist-quotes");
  if (button) {
    button.disabled = false;
    button.textContent = "刷新批量行情";
    button.removeAttribute("aria-busy");
  }
  if (state.view === "watchlist") renderWatchlist();
}

async function refreshWatchlistQuotes() {
  const button = $("#refresh-watchlist-quotes");
  const watchlistState = safeReadWatchlistState();
  if (!watchlistState.storageReadable || !watchlistState.storageValid) {
    state.watchlistQuoteStatus = "error";
    state.watchlistQuoteMessage = "本地自选清单不可读取或格式异常，未发送批量行情请求。";
    renderWatchlist();
    return;
  }
  const symbols = watchlistState.items.map((item) => item.symbol);
  if (!symbols.length) {
    state.watchlistQuoteStatus = "empty";
    state.watchlistQuoteMessage = "当前没有自选股，无需请求批量行情。";
    renderWatchlist();
    return;
  }

  try { state.watchlistQuoteController?.abort(); } catch {}
  const controller = new AbortController();
  const generation = ++state.watchlistQuoteGeneration;
  state.watchlistQuoteController = controller;
  state.watchlistQuoteRequestSymbols = new Set(symbols.map(normalizeWatchlistQuoteSymbol));
  state.watchlistQuoteStatus = "loading";
  state.watchlistQuoteMessage = "正在请求 " + symbols.length + " 只自选股的批量行情…";
  if (button) {
    button.disabled = true;
    button.textContent = "刷新中…";
    button.setAttribute("aria-busy", "true");
  }
  renderWatchlist();

  try {
    const payload = await getMarketQuotes(state.settings, symbols, controller.signal);
    if (controller.signal.aborted || generation !== state.watchlistQuoteGeneration) return;

    // 自选股成员可能在请求期间增删；旧请求响应不能覆盖当前清单的行情快照。
    const latestWatchlistState = safeReadWatchlistState();
    if (!latestWatchlistState.storageReadable || !latestWatchlistState.storageValid) {
      state.watchlistQuotes.clear();
      state.watchlistQuoteSymbols.clear();
      state.watchlistQuoteStatus = "error";
      state.watchlistQuoteMessage = "批量行情请求期间自选清单变为不可读取或格式异常，本次响应已丢弃。";
      return;
    }
    const requestedSymbols = new Set(symbols.map(normalizeWatchlistQuoteSymbol));
    const latestSymbols = new Set(latestWatchlistState.items.map((item) => normalizeWatchlistQuoteSymbol(item.symbol)));
    const membershipUnchanged = requestedSymbols.size === latestSymbols.size
      && [...requestedSymbols].every((symbol) => latestSymbols.has(symbol));
    if (!membershipUnchanged) {
      state.watchlistQuotes.clear();
      state.watchlistQuoteSymbols.clear();
      state.watchlistQuoteStatus = "idle";
      state.watchlistQuoteMessage = "自选股列表在批量行情请求期间发生变化，本次响应已丢弃，请按当前清单重新刷新。";
      return;
    }

    const nextQuotes = new Map();
    const items = Array.isArray(payload?.items) ? payload.items : [];
    const responseBySymbol = new Map();
    items.forEach((item) => {
      const key = normalizeWatchlistQuoteSymbol(item?.symbol);
      if (!key || !requestedSymbols.has(key)) return;
      responseBySymbol.set(key, item);
    });
    // 部分成功或空 items 时，也为每个请求标的建立明确记录；不把缺失项误显示成“未加载”。
    requestedSymbols.forEach((key) => {
      const item = responseBySymbol.get(key);
      nextQuotes.set(key, {
        quote: item?.quote && typeof item.quote === "object" ? item.quote : null,
        errorCode: item?.quote && typeof item.quote === "object" ? "" : String(item?.error_code || (item ? "quote_unavailable" : "missing_response_item")),
        qualityStatus: String(item?.quality_status || item?.quote?.quality_status || "unknown"),
        qualityReasons: [
          ...(Array.isArray(item?.quality_reasons) ? item.quality_reasons : []),
          ...(Array.isArray(item?.quote?.quality_reasons) ? item.quote.quality_reasons : [])
        ].filter(Boolean),
        fetchedAt: String(payload.fetched_at || "")
      });
    });
    state.watchlistQuotes = nextQuotes;
    state.watchlistQuoteSymbols = new Set(requestedSymbols);
    state.watchlistQuoteStatus = "loaded";
    state.watchlistQuoteMessage = "批量行情已返回 " + Number(payload.succeeded ?? [...nextQuotes.values()].filter((record) => record.quote).length)
      + " / " + Number(payload.total ?? requestedSymbols.size) + " 只；失败 "
      + Number(payload.failed ?? [...nextQuotes.values()].filter((record) => !record.quote).length) + " 只"
      + " · 整体质量 " + qualityLabel(payload.quality_status)
      + " · 快照 " + (payload.fetched_at ? formatDateTime(payload.fetched_at) : "时间未报告");
  } catch (error) {
    if (controller.signal.aborted || generation !== state.watchlistQuoteGeneration) return;
    state.watchlistQuoteStatus = "error";
    state.watchlistQuoteMessage = "批量行情读取失败：" + describeApiError(error, "请求失败。")
      + (state.watchlistQuotes.size ? "；保留上次成功快照并标记为旧数据。" : "");
  } finally {
    if (generation === state.watchlistQuoteGeneration) {
      state.watchlistQuoteController = null;
      state.watchlistQuoteRequestSymbols.clear();
      if (button) {
        button.disabled = false;
        button.textContent = "刷新批量行情";
        button.removeAttribute("aria-busy");
      }
      renderWatchlist();
    }
  }
}

function ensureWatchlistQuotes() {
  // 进入自选股页时自动读取一次批量行情，避免列表只有代码、没有价格。
  // 已加载/加载中/失败后不重复请求；成员变化、配置变更会把状态重置为 idle 后再自动读取。
  if (state.watchlistQuoteStatus !== "idle") return;
  // 测试可用 ?autoQuotes=0 关闭自动读取，保留手动刷新的确定性时序。
  try { if (new URLSearchParams(globalThis.location?.search || "").get("autoQuotes") === "0") return; } catch {}
  const watchlistState = safeReadWatchlistState();
  if (!watchlistState.storageReadable || !watchlistState.storageValid) return;
  if (!watchlistState.items.length) return;
  void refreshWatchlistQuotes();
}

function syncWatchlistQuoteMembership(records) {
  const currentSymbols = new Set((Array.isArray(records) ? records : [])
    .map((item) => normalizeWatchlistQuoteSymbol(item?.symbol)).filter(Boolean));
  const matches = (expected) => expected.size === currentSymbols.size
    && [...expected].every((symbol) => currentSymbols.has(symbol));
  const requestChanged = Boolean(state.watchlistQuoteController)
    && !matches(state.watchlistQuoteRequestSymbols);
  const snapshotChanged = state.watchlistQuoteSymbols.size > 0
    && !matches(state.watchlistQuoteSymbols);
  if (!requestChanged && !snapshotChanged) return;

  // 成员变化时立即使请求代际失效并中止在途请求，不能等待旧响应返回后再判断。
  state.watchlistQuoteGeneration += 1;
  try { state.watchlistQuoteController?.abort(); } catch {}
  state.watchlistQuoteController = null;
  state.watchlistQuoteRequestSymbols.clear();
  state.watchlistQuotes.clear();
  state.watchlistQuoteSymbols.clear();
  state.watchlistQuoteStatus = "idle";
  state.watchlistQuoteMessage = "自选股成员已变化，旧批量行情快照及在途请求已失效，请重新刷新。";
  const button = $("#refresh-watchlist-quotes");
  if (button) {
    button.disabled = false;
    button.textContent = "刷新批量行情";
    button.removeAttribute("aria-busy");
  }
}

function renderWatchlist(records, storageReadable, storageValid) {
  const root = $("#watchlist-list");
  root.replaceChildren();
  onRendered();
  if (records === undefined) {
    const readState = safeReadWatchlistState();
    records = readState.items;
    storageReadable = readState.storageReadable;
    storageValid = readState.storageValid;
  }
  syncWatchlistQuoteMembership(records);
  setText("#watchlist-quote-refresh-status", state.watchlistQuoteMessage);
  const quoteOverview = state.watchlistQuoteStatus === "loaded"
    ? "已读取 " + state.watchlistQuotes.size + " 只"
    : { loading: "读取中…", error: "读取失败", empty: "无自选" }[state.watchlistQuoteStatus] || "未读取";
  setText("#watchlist-overview-quote", quoteOverview);
  const items = Array.isArray(records) ? records : [];
  const storageIsReadable = storageReadable !== false;
  const storageIsValid = storageValid !== false;
  setText("#watchlist-count", storageIsReadable && storageIsValid
    ? items.length + " / " + MAX_WATCHLIST_ITEMS
    : "不可用 / " + MAX_WATCHLIST_ITEMS);
  if (!storageIsReadable || !storageIsValid) {
    const empty = document.createElement("div");
    empty.className = "empty-row watchlist-storage-unavailable";
    empty.textContent = !storageIsReadable
      ? "无法读取浏览器自选股存储。为防止误清空数据，添加、改名和移除已暂停；恢复浏览器存储权限后请重新载入。"
      : "本地自选数据格式异常，已暂停修改以避免覆盖原始数据。请先检查或备份浏览器数据。";
    root.append(empty);
    renderResearchStockList();
    return;
  }
  if (!items.length) {
    const empty = document.createElement("div");
    empty.className = "empty-row";
    empty.textContent = "暂无自选股。可先在上方输入代码，再点击“加入自选”。";
    root.append(empty);
    renderResearchStockList();
    return;
  }

  const keyword = String($("#watchlist-search")?.value || "").trim().toLocaleLowerCase();
  const preferences = readPreferences();
  const sortMode = $("#watchlist-sort")?.value || preferences.watchlistSort;
  const groupState = readWatchlistGroups(safeWatchlistGroupStorage());
  const selectedGroup = $("#watchlist-group-filter")?.value || "all";
  const normalizeLocalSymbol = normalizeWatchlistQuoteSymbol;
  const listView = buildWatchlistListViewModel({
    items,
    keyword,
    assignments: groupState.assignments,
    selectedGroup,
    sortMode,
    sortDirection: preferences.watchlistSortDirection,
    getQuote: (record) => {
      const key = normalizeLocalSymbol(record.symbol);
      const batchQuote = state.watchlistQuotes.get(key);
      if (batchQuote?.quote) return batchQuote.quote;
      return state.quote?.symbol && normalizeLocalSymbol(state.quote.symbol) === key ? state.quote : null;
    }
  });
  const { visibleItems, sortedItems } = listView;
  setText("#watchlist-filter-count", listView.filterCountText);
  if (!visibleItems.length) {
    const empty = document.createElement("div");
    empty.className = "empty-row";
    empty.textContent = listView.emptyMessage;
    root.append(empty);
    renderResearchStockList();
    return;
  }

  const recentTasks = safeReadRecentTasks();
  sortedItems.forEach((record) => {
    const itemSymbol = normalizeLocalSymbol(record.symbol);
    const quoteMatches = Boolean(state.quote?.symbol) && normalizeLocalSymbol(state.quote.symbol) === itemSymbol;
    const batchQuote = state.watchlistQuotes.get(itemSymbol);
    const currentQuote = batchQuote?.quote || (quoteMatches ? state.quote : null);
    const trackingFields = buildWatchlistTrackingFields({
      record,
      batchQuote,
      currentQuote,
      quoteStatus: state.watchlistQuoteStatus,
      recentTasks,
      currentTask: {
        taskId: state.taskId,
        runId: state.runId,
        baseRef: state.runBase,
        symbols: state.taskSymbols,
        status: state.taskStatus,
        statusLoading: state.taskStatusLoading,
        statusError: state.taskStatusError,
        statusErrorRetrying: state.taskStatusErrorRetrying
      },
      runResult: state.runResult,
      runResultReadStatus: state.runResultReadStatus,
      runResultReadError: state.runResultReadError,
      currentBaseRef: state.settings.analysisBase,
      displayOrder: preferences.watchlistDisplayOrder || WATCHLIST_DISPLAY_FIELDS,
      displayFields: preferences.watchlistDisplayFields,
      now: new Date(),
      formatters: {
        normalizeSymbol: normalizeLocalSymbol,
        dateKey: localCalendarDateKey,
        formatDateTime,
        formatPrice,
        formatPercent,
        formatCompact,
        finiteNumberOrNull,
        qualityLabel,
        taskStatusLabel,
        runStatusLabel
      }
    });
    const selectedGroup = groupState.assignments[comparableMarketSymbol(record.symbol)]
      || groupState.assignments[record.symbol]
      || DEFAULT_WATCHLIST_GROUP;

    root.append(buildWatchlistItemNode({
      document,
      record,
      trackingFields,
      groups: groupState.groups,
      selectedGroup
    }));
  });
  renderResearchStockList();
  onRendered();
}

  return {
    renderWatchlist,
    renderResearchStockList,
    refreshWatchlistQuotes,
    ensureWatchlistQuotes,
    syncWatchlistQuoteMembership,
    normalizeWatchlistQuoteSymbol,
    invalidateWatchlistQuotes,
    safeReadWatchlistState
  };
}
