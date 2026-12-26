// Quant 策略管理页面：只编辑并读取服务端保存的策略定义，不在浏览器计算指标或评估结果。
import { $ } from "./lib/dom.js";
import { getQuantStrategies, createQuantStrategy, appendQuantStrategyVersion } from "./api.js";

const METRICS = Object.freeze({
  sma: { label: "20 日均线（元/股）", schemaVersion: "1.0.0", algorithmVersion: "sma20-decimal-exact-v1", maxFractionDigits: 128 },
  ma20_distance: { label: "均线偏离（比例）", schemaVersion: "1.0.0", algorithmVersion: "1.0.0", maxFractionDigits: 12 },
  momentum_5d: { label: "5 日动量（比例）", schemaVersion: "1.0.0", algorithmVersion: "1.0.0", maxFractionDigits: 12 },
  momentum_20d: { label: "20 日动量（比例）", schemaVersion: "1.0.0", algorithmVersion: "1.0.0", maxFractionDigits: 12 }
});
const DECIMAL_PATTERN = /^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$/;

const OPERATORS = new Set(["gt", "gte", "lt", "lte", "eq", "neq"]);

// 纯函数：把入场和退出编辑器转换成 Quant 固定的双规则组定义。
export function buildQuantStrategyDefinition({
  name, description = "", entryCombination = "all", entryRules = [],
  exitCombination = "all", exitRules = []
}) {
  const normalizedName = typeof name === "string" ? name.trim() : "";
  if (!normalizedName) throw new Error("请填写策略名称。");
  const normalizedDescription = typeof description === "string" ? description.trim() : "";
  const encoder = new TextEncoder();
  if (encoder.encode(normalizedName).length > 120) throw new Error("策略名称不能超过 120 个 UTF-8 字节。");
  if (encoder.encode(normalizedDescription).length > 2000) throw new Error("策略说明不能超过 2000 个 UTF-8 字节。");
  const usedRuleIds = new Set();
  const normalizeGroup = (name, combination, rules) => {
    if (!["all", "any"].includes(combination)) throw new Error(name + "规则组合方式不受支持。");
    if (!Array.isArray(rules) || rules.length === 0) throw new Error(name + "规则至少需要一条。");
    const normalizedRules = rules.map((rule, index) => {
      const metricCode = String(rule?.metricCode || "");
      const metric = Object.hasOwn(METRICS, metricCode) ? METRICS[metricCode] : null;
      const operator = String(rule?.operator || "");
      const threshold = String(rule?.threshold ?? "").trim();
      const ruleId = typeof rule?.ruleId === "string" && rule.ruleId.trim()
        ? rule.ruleId.trim() : name + "_rule_" + (index + 1);
      if (!metric) throw new Error(name + "第 " + (index + 1) + " 条规则的指标不受支持。");
      if (!OPERATORS.has(operator)) throw new Error(name + "第 " + (index + 1) + " 条规则的比较方式不受支持。");
      if (!DECIMAL_PATTERN.test(threshold)) throw new Error(name + "第 " + (index + 1) + " 条规则的阈值必须使用普通十进制写法。");
      const [integerPart, fractionPart = ""] = threshold.replace(/^-/, "").split(".");
      if (integerPart.length > 128 || fractionPart.length > metric.maxFractionDigits) {
        throw new Error(name + "第 " + (index + 1) + " 条规则的阈值精度超过 Registry 限制，不能自动舍入。");
      }
      if (usedRuleIds.has(ruleId)) throw new Error("规则编号重复：" + ruleId);
      usedRuleIds.add(ruleId);
      return { rule_id: ruleId, metric_code: metricCode, schema_version: metric.schemaVersion,
        algorithm_version: metric.algorithmVersion, operator, threshold };
    });
    return { combination, rules: normalizedRules };
  };
  return {
    name: normalizedName, description: normalizedDescription,
    rule_set_version: "rules.v2", algorithm_version: "strategy-evaluator.v2",
    rules: {
      entry: normalizeGroup("入场", entryCombination, entryRules),
      exit: normalizeGroup("退出", exitCombination, exitRules)
    },
    parameter_schema: { type: "object" }, default_parameters: {}
  };
}

// readAllQuantStrategies 按服务端不透明游标读取全部策略，避免只显示第一页。
export async function readAllQuantStrategies(listPage, settings) {
  if (typeof listPage !== "function") throw new Error("策略列表读取接口不可用。");
  const items = [];
  const seenCursors = new Set();
  const seenRefs = new Set();
  let cursor;
  for (;;) {
    const response = await listPage(settings, { limit: 50, ...(cursor === undefined ? {} : { cursor }) });
    if (response?.schema_version !== "1.0.0" || !Array.isArray(response.items) ||
        !(response.next_cursor === null || (typeof response.next_cursor === "string" && response.next_cursor.length > 0 && response.next_cursor.length <= 1024))) {
      throw new Error("策略列表响应结构与 1.0.0 契约不一致。");
    }
    if (response.next_cursor !== null && seenCursors.has(response.next_cursor)) {
      throw new Error("策略列表分页游标没有推进，已停止读取以避免遗漏或循环。");
    }
    for (const item of response.items) {
      if (!item || typeof item.strategy_ref !== "string" || !item.strategy_ref ||
          !Number.isSafeInteger(item.current_version) || item.current_version < 1 ||
          typeof item.name !== "string" || !item.name || !item.rules || typeof item.rules !== "object" ||
          seenRefs.has(item.strategy_ref)) {
        throw new Error("策略列表包含无效或重复定义，已拒绝部分展示。");
      }
      seenRefs.add(item.strategy_ref);
      items.push(item);
    }
    if (response.next_cursor === null) return items;
    if (response.items.length === 0) {
      throw new Error("策略列表分页游标没有推进，已停止读取以避免遗漏或循环。");
    }
    seenCursors.add(response.next_cursor);
    cursor = response.next_cursor;
  }
}

export function bindQuantStrategies({ getSettings }) {
  const listBody = $("#quant-strategy-list-body");
  const feedback = $("#quant-strategy-feedback");
  const form = $("#quant-strategy-form");
  const saveButton = $("#quant-strategy-save");
  const editState = $("#quant-strategy-edit-state");
  const taskSelect = $("#task-strategy");
  const entryRulesContainer = $("#quant-strategy-entry-rules");
  const exitRulesContainer = $("#quant-strategy-exit-rules");
  const addEntryRuleButton = $("#quant-strategy-add-entry-rule");
  const addExitRuleButton = $("#quant-strategy-add-exit-rule");
  let strategies = [];
  let editing = null;
  let loading = false;
  let hasLoaded = false;
  let generation = 0;

  function showFeedback(message, isError = false) {
    if (!feedback) return;
    feedback.hidden = !message;
    feedback.textContent = message || "";
    feedback.dataset.tone = isError ? "error" : "success";
  }

  function nextRuleId() {
    const used = new Set([
      ...(entryRulesContainer?.querySelectorAll(".quant-strategy-rule-row") || []),
      ...(exitRulesContainer?.querySelectorAll(".quant-strategy-rule-row") || [])
    ].map(row => row.dataset.ruleId).filter(Boolean));
    let index = 1;
    while (used.has("rule_" + index)) index += 1;
    return "rule_" + index;
  }

  function createRuleRow(rule = {}) {
    const row = document.createElement("div");
    row.className = "quant-strategy-rule-row";
    row.dataset.ruleId = rule.ruleId || nextRuleId();

    const makeField = (labelText, control) => {
      const field = document.createElement("label");
      field.className = "field";
      const label = document.createElement("span");
      label.textContent = labelText;
      field.append(label, control);
      return field;
    };

    const metricSelect = document.createElement("select");
    metricSelect.dataset.ruleMetric = "true";
    for (const [code, metric] of Object.entries(METRICS)) {
      const option = document.createElement("option");
      option.value = code;
      option.textContent = metric.label + "（" + code + "）";
      metricSelect.append(option);
    }
    metricSelect.value = rule.metricCode || "sma";

    const operatorSelect = document.createElement("select");
    operatorSelect.dataset.ruleOperator = "true";
    for (const [value, label] of [
      ["gt", "大于（gt）"], ["gte", "大于等于（gte）"], ["lt", "小于（lt）"],
      ["lte", "小于等于（lte）"], ["eq", "等于（eq）"], ["neq", "不等于（neq）"]
    ]) {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = label;
      operatorSelect.append(option);
    }
    operatorSelect.value = rule.operator || "gt";

    const thresholdInput = document.createElement("input");
    thresholdInput.required = true;
    thresholdInput.inputMode = "decimal";
    thresholdInput.placeholder = "例如 0.05";
    thresholdInput.value = rule.threshold || "";
    thresholdInput.dataset.ruleThreshold = "true";

    const removeButton = document.createElement("button");
    removeButton.type = "button";
    removeButton.className = "button button-secondary quant-strategy-rule-remove";
    removeButton.dataset.removeRule = "true";
    removeButton.textContent = "移除规则";
    row.append(
      makeField("指标", metricSelect),
      makeField("比较方式", operatorSelect),
      makeField("阈值（普通十进制）", thresholdInput),
      removeButton
    );
    return row;
  }

  function updateRuleRemoveButtons(container) {
    const rows = [...(container?.querySelectorAll(".quant-strategy-rule-row") || [])];
    for (const row of rows) {
      const button = row.querySelector("[data-remove-rule]");
      if (button) button.disabled = rows.length <= 1;
    }
  }

  function renderRuleRows(container, rules) {
    if (!container) return;
    container.replaceChildren();
    for (const rule of rules) container.append(createRuleRow(rule));
    updateRuleRemoveButtons(container);
  }

  function readRuleRows(container) {
    return [...(container?.querySelectorAll(".quant-strategy-rule-row") || [])].map(row => ({
      ruleId: row.dataset.ruleId, metricCode: row.querySelector("[data-rule-metric]")?.value,
      operator: row.querySelector("[data-rule-operator]")?.value,
      threshold: row.querySelector("[data-rule-threshold]")?.value
    }));
  }

  function definitionFromForm() {
    return buildQuantStrategyDefinition({
      name: $("#quant-strategy-name").value,
      description: $("#quant-strategy-description").value,
      entryCombination: $("#quant-strategy-entry-combination").value,
      entryRules: readRuleRows(entryRulesContainer),
      exitCombination: $("#quant-strategy-exit-combination").value,
      exitRules: readRuleRows(exitRulesContainer)
    });
  }

  function resetForm() {
    editing = null;
    form?.reset();
    $("#quant-strategy-entry-combination").value = "all";
    $("#quant-strategy-exit-combination").value = "all";
    renderRuleRows(entryRulesContainer, [{ metricCode: "sma", operator: "gt", threshold: "" }]);
    renderRuleRows(exitRulesContainer, [{ metricCode: "sma", operator: "lt", threshold: "" }]);
    saveButton.textContent = "创建策略";
    $("#quant-strategy-cancel-edit").hidden = true;
    editState.textContent = "新建策略将创建第 1 个不可变版本。";
  }

  function populateTaskSelect() {
    if (!taskSelect) return;
    const selected = taskSelect.value;
    taskSelect.replaceChildren();
    const empty = document.createElement("option");
    empty.value = "";
    empty.textContent = "不使用策略评估";
    taskSelect.append(empty);
    for (const item of strategies) {
      const option = document.createElement("option");
      option.value = item.strategy_ref + "|" + item.current_version;
      option.textContent = item.name + "（v" + item.current_version + "）";
      taskSelect.append(option);
    }
    if ([...taskSelect.options].some(option => option.value === selected)) {
      taskSelect.value = selected;
    }
  }

  function ruleSummary(item) {
    try {
      const formatGroup = (label, group) => {
        const rules = group?.rules;
        if (!Array.isArray(rules) || !rules.length) return label + "：结构不可读取";
        return label + "（" + group.combination + "）：" + rules.map(rule => {
          const metric = METRICS[rule.metric_code]?.label || rule.metric_code;
          return metric + " " + rule.operator + " " + rule.threshold;
        }).join("、");
      };
      return [formatGroup("入场", item.rules?.entry), formatGroup("退出", item.rules?.exit)].join("；");
    } catch { return "规则结构不可读取"; }
  }

  function renderList() {
    if (!listBody) return;
    listBody.replaceChildren();
    if (!strategies.length) {
      const row = document.createElement("tr");
      const cell = document.createElement("td");
      cell.colSpan = 5;
      cell.className = "table-empty";
      cell.textContent = hasLoaded ? "服务端当前没有策略定义。" : "登录 Owner Session 后读取服务端策略列表。";
      row.append(cell);
      listBody.append(row);
      return;
    }
    for (const item of strategies) {
      const row = document.createElement("tr");
      const values = [
        item.name + "\n" + item.strategy_ref,
        "v" + item.current_version,
        ruleSummary(item),
        item.updated_at ? new Date(item.updated_at).toLocaleString("zh-CN") : "未提供"
      ];
      for (const value of values) {
        const cell = document.createElement("td");
        cell.textContent = value;
        row.append(cell);
      }
      const actionCell = document.createElement("td");
      const editButton = document.createElement("button");
      editButton.type = "button";
      editButton.className = "button button-secondary";
      editButton.textContent = "编辑并追加版本";
      editButton.dataset.editStrategyRef = item.strategy_ref;
      actionCell.append(editButton);
      row.append(actionCell);
      listBody.append(row);
    }
  }

  async function refresh() {
    if (loading) return false;
    loading = true;
    const requestGeneration = ++generation;
    if (listBody) {
      listBody.replaceChildren();
      const row = document.createElement("tr");
      const cell = document.createElement("td");
      cell.colSpan = 5;
      cell.className = "table-empty";
      cell.textContent = "正在读取服务端策略列表…";
      row.append(cell);
      listBody.append(row);
    }
    try {
      const items = await readAllQuantStrategies(getQuantStrategies, getSettings());
      if (requestGeneration !== generation) return false;
      strategies = items;
      hasLoaded = true;
      renderList();
      populateTaskSelect();
      showFeedback("已读取 " + strategies.length + " 个服务端策略。");
      return true;
    } catch (error) {
      if (requestGeneration !== generation) return false;
      strategies = [];
      hasLoaded = false;
      renderList();
      populateTaskSelect();
      showFeedback("读取策略失败：" + (error?.message || "未知错误") + "。请确认 Owner Session 已登录后重试。", true);
      return false;
    } finally {
      if (requestGeneration === generation) loading = false;
    }
  }

  function beginEdit(strategyRef) {
    const item = strategies.find(value => value.strategy_ref === strategyRef);
    if (!item) return;
    const entry = item.rules?.entry;
    const exit = item.rules?.exit;
    const canEditGroup = group => Array.isArray(group?.rules) && group.rules.length > 0 &&
      ["all", "any"].includes(group.combination) && group.rules.every(rule =>
        Object.hasOwn(METRICS, rule?.metric_code) && OPERATORS.has(rule?.operator) &&
        typeof rule?.threshold === "string" && rule.rule_id
      );
    if (!canEditGroup(entry) || !canEditGroup(exit)) {
      showFeedback("该策略包含当前编辑器无法完整表达的规则结构。为避免追加版本时丢失规则，暂不允许在此编辑。", true);
      return;
    }
    editing = { strategyRef: item.strategy_ref, expectedVersion: item.current_version };
    $("#quant-strategy-name").value = item.name;
    $("#quant-strategy-description").value = item.description || "";
    $("#quant-strategy-entry-combination").value = entry.combination;
    $("#quant-strategy-exit-combination").value = exit.combination;
    const toRows = rules => rules.map(rule => ({
      ruleId: rule.rule_id, metricCode: rule.metric_code, operator: rule.operator, threshold: rule.threshold
    }));
    renderRuleRows(entryRulesContainer, toRows(entry.rules));
    renderRuleRows(exitRulesContainer, toRows(exit.rules));
    saveButton.textContent = "追加策略新版本";
    $("#quant-strategy-cancel-edit").hidden = false;
    editState.textContent = "正在编辑 " + item.strategy_ref + " 的 v" + item.current_version + "；保存后生成 v" + (item.current_version + 1) + "，旧版本保持不变。";
    showFeedback("");
    $("#quant-strategy-name").focus();
  }

  form?.addEventListener("submit", async event => {
    event.preventDefault();
    if (loading) return;
    saveButton.disabled = true;
    try {
      const definition = definitionFromForm();
      if (editing) {
        await appendQuantStrategyVersion(getSettings(), editing.strategyRef, editing.expectedVersion, definition);
        showFeedback("策略新版本已保存；历史版本保持不变。");
      } else {
        await createQuantStrategy(getSettings(), definition);
        showFeedback("策略已创建。");
      }
      resetForm();
      await refresh();
    } catch (error) {
      showFeedback("保存策略失败：" + (error?.message || "未知错误"), true);
    } finally {
      saveButton.disabled = false;
    }
  });

  taskSelect?.addEventListener("focus", () => { if (!hasLoaded) void refresh(); });
  addEntryRuleButton?.addEventListener("click", () => {
    if (!entryRulesContainer) return;
    entryRulesContainer.append(createRuleRow());
    updateRuleRemoveButtons(entryRulesContainer);
  });
  addExitRuleButton?.addEventListener("click", () => {
    if (!exitRulesContainer) return;
    exitRulesContainer.append(createRuleRow());
    updateRuleRemoveButtons(exitRulesContainer);
  });
  for (const container of [entryRulesContainer, exitRulesContainer]) {
    container?.addEventListener("click", event => {
      const button = event.target.closest("button[data-remove-rule]");
      if (!button || container.querySelectorAll(".quant-strategy-rule-row").length <= 1) return;
      button.closest(".quant-strategy-rule-row")?.remove();
      updateRuleRemoveButtons(container);
    });
  }
  renderRuleRows(entryRulesContainer, [{ metricCode: "momentum_20d", operator: "gt", threshold: "" }]);
  renderRuleRows(exitRulesContainer, [{ metricCode: "momentum_20d", operator: "lt", threshold: "" }]);
  $("#quant-strategy-refresh")?.addEventListener("click", () => { void refresh(); });
  $("#refresh-task-strategies")?.addEventListener("click", () => { void refresh(); });
  $("#quant-strategy-cancel-edit")?.addEventListener("click", resetForm);
  listBody?.addEventListener("click", event => {
    const button = event.target.closest("button[data-edit-strategy-ref]");
    if (button) beginEdit(button.dataset.editStrategyRef);
  });

  // 不在模块初始化时请求受保护接口；等待 Owner Session 恢复后由主入口显式刷新。
  renderList();
  populateTaskSelect();
  showFeedback("请先登录 Owner Session 后读取服务端策略列表。", true);

  function clear() {
    // 让退出登录前尚未完成的请求失效，防止旧会话结果在退出后重新写回页面。
    generation += 1;
    loading = false;
    strategies = [];
    hasLoaded = false;
    renderList();
    populateTaskSelect();
    showFeedback("请先登录 Owner Session 后读取服务端策略列表。", true);
  }

  return { refresh, clear };
}
