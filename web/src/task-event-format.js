const TASK_EVENT_STATUS_LABELS = Object.freeze({
  succeeded: "已完成", success: "已完成", completed: "已完成",
  failed: "失败", error: "异常", blocked: "已阻断", rejected: "已拒绝",
  degraded: "已降级", partial: "部分完成", running: "运行中", started: "已启动",
  "in-progress": "运行中", in_progress: "运行中", processing: "处理中",
  queued: "排队中", pending: "等待中", skipped: "已跳过",
  unknown: "状态未报告", other: "其他状态"
});

export function taskEventStatusKey(status) {
  const normalized = String(status || "").trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "-");
  return Object.prototype.hasOwnProperty.call(TASK_EVENT_STATUS_LABELS, normalized)
    ? normalized
    : normalized ? "other" : "unknown";
}

export function taskEventStatusLabel(status, statusKey = taskEventStatusKey(status)) {
  return statusKey === "other" ? String(status) : TASK_EVENT_STATUS_LABELS[statusKey];
}

export function taskEventStatusTone(statusKey) {
  if (["succeeded", "success", "completed"].includes(statusKey)) return "is-local";
  if (["failed", "error", "blocked", "rejected"].includes(statusKey)) return "is-error";
  if (["degraded", "partial"].includes(statusKey)) return "is-warning";
  return "is-readonly";
}


// Stage Code 只是展示映射；未登记的业务码原样回显，避免把未知阶段伪装成已知阶段。
const STAGE_DISPLAY_NAMES = Object.freeze({
  "quant.sma20": "SMA20 均线",
  "quant.factor": "因子计算",
  "quant.trend": "趋势判断",
  "quant.risk": "风险决策",
  "news.collect_feeds": "新闻采集",
  "news.search": "新闻检索"
});

export function taskEventStageLabel(stageCode) {
  const code = String(stageCode ?? "").trim();
  if (!code) return "";
  return STAGE_DISPLAY_NAMES[code] || code;
}

// 研究流的 Stage 投影只给 reason_codes；旧 Analysis 事件给 error_code。
// 两者都按"每个步骤自己的原因"呈现，不在此处做跨步骤聚合。
export function taskEventReasonCodes(event) {
  if (!event || typeof event !== "object") return [];
  const codes = [];
  if (Array.isArray(event.reason_codes)) {
    for (const code of event.reason_codes) {
      const value = String(code ?? "").trim();
      if (value && !codes.includes(value)) codes.push(value);
    }
  }
  if (typeof event.error_code === "string") {
    const value = event.error_code.trim();
    if (value && !codes.includes(value)) codes.push(value);
  }
  return codes;
}

export function taskEventDiagnosticLines(event) {
  return taskEventReasonCodes(event).map((code) => "原因代码：" + code);
}

export function taskEventDurationLabel(value) {
  if (value === undefined || value === null || value === "") return "";
  const duration = Number(value);
  if (!Number.isFinite(duration) || duration < 0) return "";
  return duration >= 1000 ? (duration / 1000).toFixed(2) + " 秒" : duration + " 毫秒";
}
