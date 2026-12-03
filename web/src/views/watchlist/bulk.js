// 自选股的批量选择、批量移除与批量分组。
// 只负责这一组交互，渲染与反馈由调用方注入，避免和主入口互相依赖。

import { removeWatchlistSymbols } from "../../watchlist.js";
import { assignWatchlistGroups, safeWatchlistGroupStorage } from "../../watchlist-groups.js";

/**
 * @param {{
 *   doc?: Document,
 *   setText: (selector: string, text: string) => void,
 *   feedback: (message: string, kind?: string) => void,
 *   render: (items?: unknown[], storageReadable?: boolean, storageValid?: boolean) => void
 * }} deps
 */
export function createWatchlistBulk({ doc = document, setText, feedback, render }) {
  const $ = (selector) => doc.querySelector(selector);

  function selectedSymbols() {
    return [...doc.querySelectorAll("#watchlist-list [data-watchlist-select-symbol]:checked")].map((input) => input.value);
  }

  function updateControls() {
    const inputs = [...doc.querySelectorAll("#watchlist-list [data-watchlist-select-symbol]")];
    const count = inputs.filter((input) => input.checked).length;
    const bulkBar = $("#watchlist-bulk-bar");
    if (bulkBar) bulkBar.hidden = count === 0;
    const selectVisible = $("#watchlist-select-visible");
    if (selectVisible) {
      selectVisible.checked = inputs.length > 0 && count === inputs.length;
      selectVisible.indeterminate = count > 0 && count < inputs.length;
      selectVisible.disabled = inputs.length === 0;
    }
    setText("#watchlist-bulk-count", "已选择 " + count + " 只");
    for (const selector of ["#watchlist-bulk-remove", "#watchlist-bulk-assign"]) {
      const button = $(selector);
      if (button) button.disabled = count === 0;
    }
  }

  function removeSelected() {
    const symbols = selectedSymbols();
    if (!symbols.length) return;
    const result = removeWatchlistSymbols(symbols, localStorage);
    if (!result.storageReadable || !result.storageValid || !result.persisted) {
      feedback("批量移除未能确认保存；请检查浏览器存储状态，未确认写入任何部分结果。", "error");
      return;
    }
    render(result.items, true, true);
    feedback("已批量移除 " + result.removed.length + " 只自选股。");
  }

  function assignSelected() {
    const symbols = selectedSymbols();
    const group = $("#watchlist-bulk-group").value;
    if (!symbols.length) return;
    const result = assignWatchlistGroups(symbols, group, safeWatchlistGroupStorage());
    if (!result.changed || !result.persisted) {
      feedback("批量调整分组失败；请检查分组存储状态。", "error");
      return;
    }
    render();
    feedback("已将 " + result.assignedCount + " 只股票调整至“" + group + "”。");
  }

  return { selectedSymbols, updateControls, removeSelected, assignSelected };
}
