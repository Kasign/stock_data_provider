// 自选股的动作层：加入自选、行内移除、查看详情、发起研究。
// 由主入口注入 DOM、状态与跨页跳转，模块本身不反向依赖主入口。

import { removeWatchlistSymbol } from "../../watchlist.js";

export function addCurrentSymbolToWatchlist(ctx) {
  const { $, state, feedback: setWatchlistFeedback, render: renderWatchlist, addSymbol: addWatchlistSymbol, normalizeSymbol, sameMarketSymbol } = ctx;
  let symbol;
  try {
    symbol = normalizeSymbol($("#symbol-input").value);
  } catch (error) {
    setWatchlistFeedback(error.message, "error");
    return;
  }

  let defaultName = symbol;
  if (state.selectedStockSearchItem?.symbol === symbol && state.selectedStockSearchItem.name) {
    defaultName = state.selectedStockSearchItem.name;
  }
  if (state.quote?.name && state.quote?.symbol && sameMarketSymbol(state.quote.symbol, symbol)) {
    defaultName = state.quote.name;
  }

  try {
    const result = addWatchlistSymbol(symbol, defaultName, localStorage);
    if (!result.valid) {
      setWatchlistFeedback("股票代码格式无效，未加入自选。", "error");
      return;
    }
    renderWatchlist(result.items, result.storageReadable, result.storageValid);
    if (!result.storageReadable || !result.storageValid) {
      setWatchlistFeedback(!result.storageReadable
        ? "无法读取浏览器自选股存储，未添加或覆盖任何数据。请检查浏览器存储权限后重试。"
        : "本地自选数据格式异常，未添加或覆盖任何数据；请先检查或备份浏览器数据。", "error");
      return;
    }
    if (!result.persisted) {
      setWatchlistFeedback(symbol + " 已在当前页面临时加入自选，但浏览器存储不可用，刷新后可能丢失。", "warning");
      return;
    }
    setWatchlistFeedback(result.added ? "已将 " + symbol + " 加入本地自选。" : symbol + " 已在自选列表中，已更新时间。");
  } catch {
    setWatchlistFeedback("浏览器本地存储不可用，无法保存自选股。", "error");
  }
}

export function handleWatchlistAction(ctx, event) {
  const { $, state, feedback: setWatchlistFeedback, render: renderWatchlist, openStock, startAnalysis, syncResearch, runQuoteQuery } = ctx;
  const button = event.target.closest("button[data-watchlist-action]");
  if (!button) return;
  const symbol = button.dataset.symbol;
  const action = button.dataset.watchlistAction;

  if (action === "remove") {
    try {
      const result = removeWatchlistSymbol(symbol, localStorage);
      renderWatchlist(result.items, result.storageReadable, result.storageValid);
      if (!result.storageReadable || !result.storageValid) {
        setWatchlistFeedback(!result.storageReadable
          ? "无法读取浏览器自选股存储，未移除或覆盖任何数据。请检查浏览器存储权限后重试。"
          : "本地自选数据格式异常，未移除或覆盖任何数据；请先检查或备份浏览器数据。", "error");
      } else if (!result.valid) {
        setWatchlistFeedback("股票代码无效，未修改自选列表。", "error");
      } else if (!result.removed) {
        setWatchlistFeedback(symbol + " 已不在当前自选列表中。");
      } else if (result.persisted) {
        setWatchlistFeedback("已从本地自选中移除 " + symbol + "。");
      } else {
        setWatchlistFeedback(symbol + " 已在当前页面临时移除，但浏览器存储不可用，刷新后可能恢复。", "warning");
      }
    } catch {
      setWatchlistFeedback("自选股移除失败，浏览器存储不可用。", "error");
    }
    return;
  }

  if (action === "query" || action === "research") {
    $("#symbol-input").value = symbol;
    state.selectedStockSearchItem = { symbol, name: button.dataset.name || symbol };
    openStock(symbol, button.dataset.name || symbol, action === "research" ? "research" : "overview");
    syncResearch();
    void runQuoteQuery();
    return;
  }

  if (action === "analyze") startAnalysis(symbol);
}
