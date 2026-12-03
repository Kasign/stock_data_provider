export function buildWatchlistItemNode({
  document,
  record,
  trackingFields = [],
  groups = [],
  selectedGroup = "未分组"
}) {
  const row = document.createElement("article");
  row.className = "watchlist-item";

  const main = document.createElement("div");
  main.className = "watchlist-item-main";

  const selectionLabel = document.createElement("label");
  selectionLabel.className = "watchlist-select-label";
  const selection = document.createElement("input");
  selection.type = "checkbox";
  selection.value = record.symbol;
  selection.dataset.watchlistSelectSymbol = "true";
  selection.setAttribute("aria-label", "选择 " + record.symbol);
  selectionLabel.append(selection);
  main.append(selectionLabel);

  const symbol = document.createElement("strong");
  symbol.className = "watchlist-symbol";
  symbol.textContent = record.symbol;

  const aliasLabel = document.createElement("label");
  aliasLabel.className = "watchlist-name-field";
  const aliasCaption = document.createElement("span");
  aliasCaption.textContent = "自定义名称";
  const aliasInput = document.createElement("input");
  aliasInput.type = "text";
  aliasInput.className = "watchlist-name-input";
  aliasInput.maxLength = 32;
  aliasInput.value = record.name === record.symbol ? "" : record.name;
  aliasInput.placeholder = "可选，最多 32 字";
  aliasInput.dataset.watchlistNameSymbol = record.symbol;
  aliasInput.setAttribute("aria-label", record.symbol + " 的自定义名称");
  aliasLabel.append(aliasCaption, aliasInput);
  main.append(symbol, aliasLabel);

  const detail = document.createElement("div");
  detail.className = "watchlist-item-detail";
  if (trackingFields.length) {
    const metricsField = trackingFields.find((field) => Array.isArray(field.metrics) && field.metrics.length);
    if (metricsField) {
      const metrics = document.createElement("div");
      metrics.className = "watchlist-quote-metrics";
      metricsField.metrics.forEach((metric) => {
        const cell = document.createElement("div");
        cell.className = "watchlist-metric";
        const label = document.createElement("span");
        label.className = "watchlist-metric-label";
        label.textContent = metric.label;
        const value = document.createElement("strong");
        value.className = "watchlist-metric-value" + (metric.className ? " " + metric.className : "");
        value.textContent = metric.value == null ? "—" : String(metric.value);
        cell.append(label, value);
        metrics.append(cell);
      });
      detail.append(metrics);
    }
    // 行情价格、涨跌幅、时间、质量已由指标带完整表达；研究状态由各自页面承载。
    // 只保留异常/旧快照提示，避免正常态重复信息淹没卡片。
    const alertField = trackingFields.find((field) =>
      field.key === "quote" && /不可用|读取中|上次成功快照|未包含|未加载/.test(String(field.text || ""))
    );
    if (alertField) {
      const alert = document.createElement("small");
      alert.className = "watchlist-quote-alert";
      if (alertField.title) alert.title = alertField.title;
      alert.textContent = String(alertField.text || "");
      detail.append(alert);
    }
  }

  const actions = document.createElement("div");
  actions.className = "watchlist-actions";
  for (const [action, label] of [["query", "查行情"], ["research", "研究"], ["analyze", "分析"], ["remove", "移除"]]) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "watchlist-action" + (action === "remove" ? " watchlist-action-muted" : "");
    button.dataset.watchlistAction = action;
    button.dataset.symbol = record.symbol;
    button.dataset.name = record.name || record.symbol;
    button.textContent = label;
    if (action === "remove") button.setAttribute("aria-label", "移除自选 " + record.symbol);
    if (action === "research") button.setAttribute("aria-label", "研究自选股 " + record.symbol);
    actions.append(button);
  }

  const groupSelect = document.createElement("select");
  groupSelect.className = "watchlist-item-group";
  groupSelect.dataset.watchlistGroupSymbol = record.symbol;
  groupSelect.setAttribute("aria-label", record.symbol + " 所属分组");
  groups.forEach((group) => {
    const option = document.createElement("option");
    option.value = group;
    option.textContent = group;
    groupSelect.append(option);
  });
  groupSelect.value = selectedGroup;
  actions.append(groupSelect);

  row.append(main, detail, actions);
  return row;
}
