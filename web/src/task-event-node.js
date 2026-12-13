import { taskEventDurationLabel, taskEventDiagnosticLines, taskEventStageLabel } from "./task-event-format.js";

function attemptDiagnosticLines(attempt) {
  const details = [];
  const rawRefs = [];
  for (const ref of Array.isArray(attempt?.diagnostic_refs) ? attempt.diagnostic_refs : []) {
    if (typeof ref !== "string" || !ref.trim()) continue;
    try {
      const value = JSON.parse(ref);
      if (value && typeof value === "object" && !Array.isArray(value)) {
        const copy = { ...value };
        if (attempt.reason_codes?.includes(copy.reason_code)) delete copy.reason_code;
        details.push(copy);
        continue;
      }
    } catch {
      // 非 JSON 诊断引用保留原值，供日志或资源定位。
    }
    rawRefs.push(ref);
  }
  const lines = taskEventDiagnosticLines({ diagnostic_details: details });
  for (const detail of details) {
    if (lines.length === 0) rawRefs.push(JSON.stringify(detail));
  }
  return [...lines, ...rawRefs.map((ref) => "诊断引用 " + ref)];
}

// 把节点要展示的内容与 DOM 构造分开：内容只来自事件本身，缺字段就不展示，
// 不为 Stage 投影补造时间戳、耗时或描述。
export function buildTaskEventNodeModel({
  item,
  formatDateTime,
  taskEventStatusKey,
  taskEventStatusLabel
}) {
  const event = item?.event && typeof item.event === "object" ? item.event : item;
  const statusKey = taskEventStatusKey(event.status);
  const statusLabel = taskEventStatusLabel(event.status, statusKey);
  const title = event.stage || event.name || taskEventStageLabel(event.stage_code) || "分析阶段";
  const metaParts = ["#" + item.sequence];
  if (typeof event.at === "string" && event.at.trim()) metaParts.push(formatDateTime(event.at));
  if (typeof event.started_at === "string" && event.started_at.trim()) metaParts.push("开始 " + formatDateTime(event.started_at));
  if (typeof event.finished_at === "string" && event.finished_at.trim()) metaParts.push("结束 " + formatDateTime(event.finished_at));
  if (event.attempt_history_loaded === true) metaParts.push("尝试 " + (Array.isArray(event.attempts) ? event.attempts.length : 0) + " 次");
  const durationLabel = taskEventDurationLabel(event.duration_ms);
  if (durationLabel) metaParts.push(durationLabel);
  return {
    statusKey,
    statusLabel,
    title,
    meta: metaParts.join(" · "),
    message: event.message || "该步骤状态：" + statusLabel,
    diagnostics: taskEventDiagnosticLines(event),
    attempts: Array.isArray(event.attempts) ? event.attempts : [],
    attemptHistoryLoaded: event.attempt_history_loaded === true,
    attemptHistoryError: typeof event.attempt_history_error === "string" ? event.attempt_history_error : "",
    attemptLines: (Array.isArray(event.attempts) ? event.attempts : []).map((attempt) => {
      const parts = ["尝试 #" + attempt.attempt_no, taskEventStatusLabel(attempt.status, taskEventStatusKey(attempt.status))];
      if (attempt.started_at) parts.push("开始 " + formatDateTime(attempt.started_at));
      if (attempt.finished_at) parts.push("结束 " + formatDateTime(attempt.finished_at));
      if (attempt.fault_ref) parts.push("Fault " + attempt.fault_ref);
      if (attempt.output_ref) parts.push("Output " + attempt.output_ref);
      if (Array.isArray(attempt.reason_codes) && attempt.reason_codes.length) parts.push("原因 " + attempt.reason_codes.join(", "));
      const diagnosticLines = attemptDiagnosticLines(attempt);
      if (diagnosticLines.length) parts.push("诊断 " + diagnosticLines.join("；"));
      return parts.join(" · ");
    })
  };
}

export function buildTaskEventNode({
  document,
  item,
  selected = false,
  expanded = false,
  formatDateTime,
  taskEventStatusKey,
  taskEventStatusLabel
}) {
  const model = buildTaskEventNodeModel({
    item,
    formatDateTime,
    taskEventStatusKey,
    taskEventStatusLabel
  });
  const statusKey = model.statusKey;
  const node = document.createElement("details");
  node.className = "run-flow-node event-row event-row-" + statusKey;
  node.dataset.eventSequence = String(item.sequence);
  node.setAttribute("aria-pressed", String(selected));
  node.open = selected || expanded;

  const heading = document.createElement("summary");
  heading.className = "run-flow-node-heading";
  const icon = document.createElement("span");
  icon.className = "event-status event-status-" + statusKey;
  icon.textContent = ["succeeded", "success", "completed"].includes(statusKey) ? "✓"
    : ["failed", "error", "blocked", "rejected"].includes(statusKey) ? "!"
      : statusKey === "skipped" ? "–"
        : ["running", "started", "in-progress", "in_progress", "processing"].includes(statusKey) ? "↻" : "·";
  const body = document.createElement("span");
  body.className = "event-body";
  const title = document.createElement("strong");
  title.textContent = model.title;
  const titleLine = document.createElement("span");
  titleLine.className = "event-row-heading";
  const badge = document.createElement("span");
  badge.className = "event-state-label";
  badge.textContent = model.statusLabel;
  titleLine.append(title, badge);
  const meta = document.createElement("small");
  meta.textContent = model.meta;
  body.append(titleLine, meta);
  heading.append(icon, body);
  node.append(heading);

  const content = document.createElement("div");
  content.className = "run-flow-node-content";
  const message = document.createElement("p");
  message.textContent = model.message;
  content.append(message);
  // 每个步骤只呈现自己的原因代码，不把其他步骤的失败拼进来。
  for (const line of model.diagnostics) {
    const diagnostic = document.createElement("span");
    diagnostic.className = "event-diagnostic";
    diagnostic.textContent = line;
    content.append(diagnostic);
  }
  if (model.attemptHistoryError) {
    const line = document.createElement("span");
    line.className = "event-diagnostic";
    line.textContent = "Attempt 历史读取失败：" + model.attemptHistoryError;
    content.append(line);
  } else if (model.attemptHistoryLoaded && model.attempts.length === 0) {
    const line = document.createElement("span");
    line.className = "event-diagnostic";
    line.textContent = "暂无 Attempt 记录";
    content.append(line);
  }
  for (const line of model.attemptLines) {
    const attempt = document.createElement("span");
    attempt.className = "event-diagnostic event-attempt";
    attempt.textContent = line;
    content.append(attempt);
  }
  const select = document.createElement("button");
  select.type = "button";
  select.className = "text-button run-flow-node-detail";
  select.dataset.taskEventSequence = String(item.sequence);
  select.textContent = selected ? "当前节点详情已显示" : "查看节点详情";
  content.append(select);
  node.append(content);
  return node;
}
