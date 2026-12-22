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

export function bindQuantStrategies({ getSettings }) {
  const listBody = $("#quant-strategy-list-body");
  const feedback = $("#quant-strategy-feedback");
  const form = $("#quant-strategy-form");
  const saveButton = $("#quant-strategy-save");
  const editState = $("#quant-strategy-edit-state");
  const taskSelect = $("#task-strategy");
  let strategies = [];
  let editing = null;
  let loading = false;
  let hasLoaded = false;

  function showFeedback(message, isError = false) {
    if (!feedback) return;
    feedback.hidden = !message;
    feedback.textContent = message || "";
    feedback.dataset.tone = isError ? "error" : "success";
  }

  function definitionFromForm() {
    const name = $("#quant-strategy-name").value.trim();
    const description = $("#quant-strategy-description").value.trim();
    const metricCode = $("#quant-strategy-metric").value;
    const metric = METRICS[metricCode];
    const operator = $("#quant-strategy-operator").value;
    const threshold = $("#quant-strategy-threshold").value.trim();
    const combination = $("#quant-strategy-combination").value;
    if (!name) throw new Error("请填写策略名称。");
    if (!metric) throw new Error("策略指标不受支持。");
    if (!DECIMAL_PATTERN.test(threshold)) throw new Error("阈值必须使用普通十进制写法，不能使用科学计数法。");
    const [integerPart, fractionPart = ""] = threshold.replace(/^-/, "").split(".");
    if (integerPart.length > 128 || fractionPart.length > metric.maxFractionDigits) {
      throw new Error("阈值精度超过该指标的 Registry 限制，不能自动舍入。");
    }
    return {
      name,
      description,
      rule_set_version: "rules.v1",
      algorithm_version: "strategy-evaluator.v1",
      rules: {
        combination,
        rules: [{
          rule_id: "rule_1",
          metric_code: metricCode,
          schema_version: metric.schemaVersion,
          algorithm_version: metric.algorithmVersion,
          operator,
          threshold
        }]
      },
      parameter_schema: { type: "object" },
      default_parameters: {}
    };
  }

  function resetForm() {
    editing = null;
    form?.reset();
    $("#quant-strategy-combination").value = "all";
    $("#quant-strategy-metric").value = "sma";
    $("#quant-strategy-operator").value = "gt";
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
      option.dataset.metricCode = Array.isArray(item.rules?.rules) && item.rules.rules.length === 1
        ? String(item.rules.rules[0]?.metric_code || "") : "";
      option.textContent = item.name + "（v" + item.current_version + "）";
      taskSelect.append(option);
    }
    if ([...taskSelect.options].some(option => option.value === selected)) {
      taskSelect.value = selected;
    }
  }

  function ruleSummary(item) {
    try {
      const rules = item.rules?.rules;
      if (!Array.isArray(rules) || !rules.length) return "规则结构不可读取";
      return rules.map(rule => {
        const metric = METRICS[rule.metric_code]?.label || rule.metric_code;
        return metric + " " + rule.operator + " " + rule.threshold;
      }).join("；");
    } catch {
      return "规则结构不可读取";
    }
  }

  function renderList() {
    if (!listBody) return;
    listBody.replaceChildren();
    if (!strategies.length) {
      const row = document.createElement("tr");
      const cell = document.createElement("td");
      cell.colSpan = 5;
      cell.className = "table-empty";
      cell.textContent = "服务端当前没有策略定义。";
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
      const response = await getQuantStrategies(getSettings(), { limit: 50 });
      if (response?.schema_version !== "1.0.0" || !Array.isArray(response.items)) {
        throw new Error("策略列表响应结构与 1.0.0 契约不一致。");
      }
      hasLoaded = true;
      const invalidItem = response.items.some(item =>
        !item || typeof item.strategy_ref !== "string" || !item.strategy_ref ||
        !Number.isSafeInteger(item.current_version) || item.current_version < 1 ||
        typeof item.name !== "string" || !item.name || !item.rules || typeof item.rules !== "object"
      );
      if (invalidItem) throw new Error("策略列表包含不符合契约的定义，已拒绝部分展示。");
      strategies = response.items;
      renderList();
      populateTaskSelect();
      showFeedback("已读取 " + strategies.length + " 个服务端策略。");
      return true;
    } catch (error) {
      strategies = [];
      renderList();
      populateTaskSelect();
      showFeedback("读取策略失败：" + (error?.message || "未知错误") + "。请确认 Owner Session 已登录后重试。", true);
      return false;
    } finally {
      loading = false;
    }
  }

  function beginEdit(strategyRef) {
    const item = strategies.find(value => value.strategy_ref === strategyRef);
    if (!item) return;
    const rules = item.rules?.rules;
    // 简单编辑器只支持单条规则；多规则策略仍可查看和用于 Run，但不允许误删其它规则后覆盖版本。
    if (!Array.isArray(rules) || rules.length !== 1 || !METRICS[rules[0]?.metric_code]) {
      showFeedback("该策略包含当前编辑器无法完整表达的规则结构。为避免追加版本时丢失规则，暂不允许在此编辑。", true);
      return;
    }
    const rule = rules[0];
    editing = { strategyRef: item.strategy_ref, expectedVersion: item.current_version };
    $("#quant-strategy-name").value = item.name;
    $("#quant-strategy-description").value = item.description || "";
    $("#quant-strategy-combination").value = item.rules.combination;
    $("#quant-strategy-metric").value = rule.metric_code;
    $("#quant-strategy-operator").value = rule.operator;
    $("#quant-strategy-threshold").value = rule.threshold;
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
  $("#quant-strategy-refresh")?.addEventListener("click", () => { void refresh(); });
  $("#refresh-task-strategies")?.addEventListener("click", () => { void refresh(); });
  $("#quant-strategy-cancel-edit")?.addEventListener("click", resetForm);
  listBody?.addEventListener("click", event => {
    const button = event.target.closest("button[data-edit-strategy-ref]");
    if (button) beginEdit(button.dataset.editStrategyRef);
  });

  void refresh();
  return { refresh };
}
