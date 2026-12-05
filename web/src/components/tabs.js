// 页内横向 Tab：只做一层，不嵌套；与 URL 同步由调用方通过 onSelect 完成。
// 结构约定：
//   <div data-subview-tabs="research" role="tablist">
//     <button role="tab" data-subview="run" aria-controls="research-panel-run">
//   </div>
//   <section data-subview-panel="run" id="research-panel-run" role="tabpanel">

const TAB_SELECTOR = '[role="tab"][data-subview]';
const PANEL_SELECTOR = "[data-subview-panel]";

function findPanels(tablist) {
  const scope = tablist.parentElement || document;
  return Array.from(scope.querySelectorAll(PANEL_SELECTOR)).filter((panel) => {
    // 只取与本 tablist 同级的 panel，避免嵌套 Tab 互相影响。
    return panel.closest("[data-subview-tabs]") === null;
  });
}

/**
 * @param {HTMLElement} tablist 带 data-subview-tabs 的容器
 * @param {{ onSelect?: (sub: string) => void, initial?: string | null }} options
 */
export function installSubviewTabs(tablist, options = {}) {
  if (!tablist) return null;
  const tabs = Array.from(tablist.querySelectorAll(TAB_SELECTOR));
  if (tabs.length === 0) return null;
  const panels = findPanels(tablist);
  const onSelect = typeof options.onSelect === "function" ? options.onSelect : null;
  let active = null;

  function setActive(sub, { notify = false } = {}) {
    const next = tabs.some((tab) => tab.dataset.subview === sub) ? sub : tabs[0].dataset.subview;
    active = next;
    for (const tab of tabs) {
      const selected = tab.dataset.subview === next;
      tab.setAttribute("aria-selected", String(selected));
      tab.classList.toggle("is-active", selected);
      tab.tabIndex = selected ? 0 : -1;
    }
    for (const panel of panels) {
      panel.hidden = panel.dataset.subviewPanel !== next;
    }
    if (notify && onSelect) onSelect(next);
    return next;
  }

  function handleClick(event) {
    const tab = event.target.closest(TAB_SELECTOR);
    if (!tab || !tablist.contains(tab)) return;
    setActive(tab.dataset.subview, { notify: true });
  }

  function handleKeydown(event) {
    const index = tabs.findIndex((tab) => tab.dataset.subview === active);
    if (index < 0) return;
    let nextIndex = null;
    if (event.key === "ArrowRight") nextIndex = (index + 1) % tabs.length;
    else if (event.key === "ArrowLeft") nextIndex = (index - 1 + tabs.length) % tabs.length;
    else if (event.key === "Home") nextIndex = 0;
    else if (event.key === "End") nextIndex = tabs.length - 1;
    if (nextIndex === null) return;
    event.preventDefault();
    const nextTab = tabs[nextIndex];
    setActive(nextTab.dataset.subview, { notify: true });
    nextTab.focus();
  }

  tablist.addEventListener("click", handleClick);
  tablist.addEventListener("keydown", handleKeydown);
  setActive(options.initial || tabs[0].dataset.subview);

  return {
    setActive,
    get active() {
      return active;
    },
    destroy() {
      tablist.removeEventListener("click", handleClick);
      tablist.removeEventListener("keydown", handleKeydown);
    }
  };
}

/** 页内 Tab 里承载旧面板时，用来把节点搬进目标 panel。 */
export function adoptInto(panel, source) {
  if (!panel || !source || panel.contains(source)) return;
  while (source.firstChild) panel.appendChild(source.firstChild);
  source.remove();
}
