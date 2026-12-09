import { taskEventDurationLabel, taskEventReasonCodes, taskEventStageLabel, taskEventDiagnosticLines } from "./task-event-format.js";

export function renderRunStatusView({ target, status = "", runId = "", runStatusLabel }) {
  const normalized = String(status || "").toLowerCase();
  const label = normalized ? runStatusLabel(normalized) : runId ? "等待 Run 结果" : "尚未关联 Run";
  const tone = normalized === "completed"
    ? "is-local"
    : ["partial", "blocked_data_quality", "rejected_request", "failed"].includes(normalized)
      ? "is-unavailable"
      : "is-readonly";
  target.className = "availability-pill " + tone;
  target.textContent = label;
  target.title = normalized || "Run 尚未返回状态";
  target.dataset.runStatus = normalized || "unknown";
}

export function renderSelectedTaskEventView({
  panel,
  detailLayout,
  title,
  message,
  status,
  fieldsRoot,
  json,
  item,
  formatDateTime,
  taskEventStatusKey,
  taskEventStatusLabel,
  taskEventStatusTone
}) {
  if (!panel) return;
  if (!item) {
    panel.hidden = true;
    detailLayout?.classList.remove("has-selected-event");
    return;
  }

  const event = item.event && typeof item.event === "object" ? item.event : item;
  panel.hidden = false;
  detailLayout?.classList.add("has-selected-event");
  const sequence = Number(item.sequence);
  const label = event.stage || event.name || taskEventStageLabel(event.stage_code) || "阶段事件";
  title.textContent = label + " · #" + (Number.isFinite(sequence) ? sequence : "未报告");
  message.textContent = event.message || "该步骤状态：" + taskEventStatusLabel(event.status, taskEventStatusKey(event.status));

  const statusKey = taskEventStatusKey(event.status);
  const statusText = taskEventStatusLabel(event.status, statusKey);
  status.textContent = statusText;
  status.className = "availability-pill " + taskEventStatusTone(statusKey);
  status.title = event.status || "服务端未报告状态";
  status.dataset.eventStatus = statusKey;

  const reasonCodes = taskEventReasonCodes(event);
  const fields = [
    ["服务端序号", Number.isFinite(sequence) ? sequence : null],
    ["阶段名称", event.stage || event.name || taskEventStageLabel(event.stage_code)],
    ["阶段代码", event.stage_code],
    ["事件状态", statusText],
    ["服务端时间", event.at ? formatDateTime(event.at) : null],
    ["原因代码", reasonCodes.join("、")]
  ];
  if (typeof event.started_at === "string" && event.started_at) fields.push(["开始时间", formatDateTime(event.started_at)]);
  if (typeof event.finished_at === "string" && event.finished_at) fields.push(["结束时间", formatDateTime(event.finished_at)]);
  let duration = event.duration_ms;
  if ((duration === undefined || duration === null || duration === "") && event.started_at && event.finished_at) {
    const started = Date.parse(event.started_at);
    const finished = Date.parse(event.finished_at);
    if (Number.isFinite(started) && Number.isFinite(finished) && finished >= started) duration = finished - started;
  }
  const durationLabel = taskEventDurationLabel(duration);
  if (durationLabel) fields.push(["服务端耗时", durationLabel]);

  const diagnosticLines = taskEventDiagnosticLines(event);
  if (diagnosticLines.length) fields.push(["诊断详情", diagnosticLines.join("\n")]);

  const document = fieldsRoot.ownerDocument;
  fieldsRoot.replaceChildren();
  fields.forEach(([labelText, value]) => {
    if (value === undefined || value === null || value === "") return;
    const field = document.createElement("div");
    field.className = "event-detail-field";
    const caption = document.createElement("small");
    caption.textContent = labelText;
    const content = document.createElement("strong");
    content.textContent = String(value);
    field.append(caption, content);
    fieldsRoot.append(field);
  });
  json.textContent = JSON.stringify(item, null, 2);
}
