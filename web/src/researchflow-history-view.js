import { researchflowTemplateLabel } from "./researchflow-history.js";

export function renderResearchflowHistoryList({
  root, countElement, items, totalCount, loading, error, hasMore, formatDateTime, runStatusLabel
}) {
  root.replaceChildren();
  countElement.textContent = String(totalCount || 0) + " 条";
  const document = root.ownerDocument;
  if (error) {
    const row = document.createElement("div");
    row.className = "empty-row";
    row.textContent = "读取服务端研究历史失败：" + error;
    root.append(row);
    return;
  }
  if (!items.length) {
    const row = document.createElement("div");
    row.className = "empty-row";
    row.textContent = loading ? "正在读取服务端研究历史…" : "当前 Owner 暂无研究 Run。";
    root.append(row);
    return;
  }
  for (const record of items) {
    const item = document.createElement("article");
    item.className = "recent-runs-item";
    const open = document.createElement("button");
    open.type = "button";
    open.className = "recent-runs-open";
    open.dataset.openRunRef = record.run_ref;
    const main = document.createElement("span");
    main.className = "recent-runs-item-main";
    const title = document.createElement("strong");
    title.textContent = researchflowTemplateLabel(record.template_ref);
    const detail = document.createElement("small");
    detail.textContent = record.run_ref + " · " + record.template_ref + "@" + record.template_version;
    const timing = document.createElement("small");
    timing.textContent = "分析时点 " + formatDateTime(record.system_as_of) + " · 创建 " + formatDateTime(record.created_at);
    const result = document.createElement("small");
    result.textContent = record.result_available ? "已有持久化结果" : "暂无可读取结果";
    main.append(title, detail, timing, result);
    if (record.termination_reason) {
      const reason = document.createElement("small");
      reason.className = "recent-runs-failure";
      reason.textContent = "终止原因：" + record.termination_reason;
      main.append(reason);
    }
    const status = document.createElement("span");
    status.className = "recent-runs-item-status";
    status.textContent = runStatusLabel(record.status);
    open.append(main, status);
    item.append(open);
    root.append(item);
  }
  if (loading && hasMore) {
    const row = document.createElement("div");
    row.className = "empty-row";
    row.textContent = "正在读取下一页…";
    root.append(row);
  }
}
