// 一次性把旧的一级页面收拢到新的页内横向 Tab 里。
// 只移动节点，不重建内容：所有 id 与事件绑定保持不变，避免影响既有逻辑。

const MIGRATIONS = Object.freeze([
  {
    target: "#stock-panel-overview",
    sources: ["#research-view #research-overview-panel", "#research-view .research-evidence-boundary"]
  },
  {
    target: "#stock-panel-chart",
    sources: ["#research-view #daily-chart-panel", "#research-view #historical-bars-panel"]
  },
  {
    target: "#stock-panel-technical",
    sources: ["#research-view #technical-indicators-panel"]
  },
  {
    target: "#stock-panel-financial",
    sources: ["#research-view #stock-research-panel", "#research-view .existing-api-panel"]
  },
  {
    target: "#research-panel-tracking",
    sources: ["#research-view .research-list-panel"]
  },
  {
    target: "#research-panel-notes",
    sources: ["#research-view .research-notes-panel"]
  },
  {
    target: "#research-panel-report",
    sources: ["#research-view .research-reports-panel"]
  },
  {
    target: "#research-panel-run",
    sources: ["#tasks-view"]
  },
  {
    target: "#system-panel-notifications",
    sources: ["#notifications-view"]
  },
  {
    target: "#system-panel-alerts",
    sources: ["#alerts-view"]
  },
  {
    target: "#system-panel-data",
    sources: ["#data-view", "#diagnostics-view"]
  }
]);

let migrated = false;

/**
 * 把旧的一级 section 移进新的横向 Tab 面板。
 * 迁移后这些 section 不再参与一级视图切换，由所属 Tab 控制显示。
 */
export function migrateLegacyPanels(root = document) {
  if (migrated) return;
  migrated = true;

  for (const { target, sources } of MIGRATIONS) {
    const panel = root.querySelector(target);
    if (!panel) continue;
    for (const selector of sources) {
      const node = root.querySelector(selector);
      if (!node || panel.contains(node)) continue;
      panel.appendChild(node);
      node.hidden = false;
      // 标记后不再被一级 Tab 的显隐逻辑接管，但保留 .view 的布局样式。
      node.dataset.subviewBody = "";
    }
  }

  // 详情页里的旧锚点导航与新横向 Tab 重复，隐藏但保留 DOM，避免既有绑定报错。
  const legacyDetailNav = root.querySelector("#stock-panel-overview .research-detail-nav");
  if (legacyDetailNav) legacyDetailNav.hidden = true;

  // Run 详情弹窗必须脱离可能被隐藏的面板，否则 showModal 后不可见。
  const runFlowDialog = root.querySelector("#run-flow-dialog");
  if (runFlowDialog && runFlowDialog.parentElement !== document.body) {
    document.body.appendChild(runFlowDialog);
  }
}

/** 旧一级入口到新 Tab / 子 Tab 的映射，供 setView 兼容调用。 */
export const LEGACY_VIEW_TARGETS = Object.freeze({
  tasks: { view: "research", sub: "run" },
  data: { view: "system", sub: "data" },
  diagnostics: { view: "system", sub: "data" },
  alerts: { view: "system", sub: "alerts" },
  notifications: { view: "system", sub: "notifications" }
});
