import { taskEventDurationLabel, taskEventDiagnosticLines, taskEventStageLabel } from "./task-event-format.js";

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
  let duration = event.duration_ms;
  if ((duration === undefined || duration === null || duration === "") && event.started_at && event.finished_at) {
    const started = Date.parse(event.started_at);
    const finished = Date.parse(event.finished_at);
    if (Number.isFinite(started) && Number.isFinite(finished) && finished >= started) duration = finished - started;
  }
  const durationLabel = taskEventDurationLabel(duration);
  if (durationLabel) metaParts.push(durationLabel);
  return {
    statusKey,
    statusLabel,
    title,
    meta: metaParts.join(" · "),
    message: event.message || "该步骤状态：" + statusLabel,
    diagnostics: taskEventDiagnosticLines(event)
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
  const select = document.createElement("button");
  select.type = "button";
  select.className = "text-button run-flow-node-detail";
  select.dataset.taskEventSequence = String(item.sequence);
  select.textContent = selected ? "当前节点详情已显示" : "查看节点详情";
  content.append(select);
  node.append(content);
  return node;
}
